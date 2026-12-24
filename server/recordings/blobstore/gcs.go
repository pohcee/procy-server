package blobstore

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"hash/crc32"
	"io"
	"math/rand/v2"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"cloud.google.com/go/compute/metadata"
)

// GCS is a Store in a Google Cloud Storage bucket, through its JSON API. It signs in as the machine's own service
// account (from the metadata server): no key is stored.
//
// Writes are single requests with ifGenerationMatch=0, so they never replace an object and can be retried; each
// carries the CRC32C of the blob, which the bucket checks. Reads check the CRC32C the bucket returns. Requests are
// retried as Google advises: on 408, 429, 5xx and broken connections, with exponential backoff and jitter.
type GCS struct {
	o      GCSOptions
	bucket string
}

// GCSOptions configure a GCS store. Zero values mean the defaults.
type GCSOptions struct {
	Bucket string
	// Endpoint is the API's address. Default: https://storage.googleapis.com.
	Endpoint string
	// Client sends the requests. Default: an http.Client without a total timeout (AttemptTimeout bounds each try).
	Client *http.Client
	// Token returns an access token. Default: the machine's service account, from the metadata server.
	Token TokenSource
	// AttemptTimeout bounds one request, its answer included. Default: 2 minutes.
	AttemptTimeout time.Duration
	// Attempts is how many times a request is sent at most. Default: 6.
	Attempts int
	// FirstBackoff, doubled after each failed attempt up to MaxBackoff. Defaults: 1 s and 30 s.
	FirstBackoff time.Duration
	MaxBackoff   time.Duration
	// Sleep waits d or until ctx ends. Default: a timer. Tests replace it.
	Sleep func(ctx context.Context, d time.Duration) error
}

// TokenSource returns an OAuth access token for the storage API.
type TokenSource interface {
	Token(ctx context.Context) (string, error)
}

var bucketPattern = func(b string) bool {
	if len(b) < 3 || len(b) > 222 {
		return false
	}
	for i := 0; i < len(b); i++ {
		c := b[i]
		if !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '-' || c == '_' || c == '.') {
			return false
		}
	}
	return b[0] != '.' && b[0] != '-' && b[len(b)-1] != '.' && b[len(b)-1] != '-'
}

// ValidBucket checks the name of a bucket.
func ValidBucket(b string) error {
	if !bucketPattern(b) {
		return fmt.Errorf("invalid bucket name %q: 3 to 222 characters of a-z, 0-9, '-', '_' and '.'", b)
	}
	return nil
}

// NewGCS returns a store in the bucket of o.
func NewGCS(o GCSOptions) (*GCS, error) {
	if err := ValidBucket(o.Bucket); err != nil {
		return nil, fmt.Errorf("blobstore: %w", err)
	}
	if o.Endpoint == "" {
		o.Endpoint = "https://storage.googleapis.com"
	}
	o.Endpoint = strings.TrimSuffix(o.Endpoint, "/")
	if o.Client == nil {
		o.Client = &http.Client{}
	}
	if o.Token == nil {
		o.Token = &MetadataToken{}
	}
	if o.AttemptTimeout <= 0 {
		o.AttemptTimeout = 2 * time.Minute
	}
	if o.Attempts <= 0 {
		o.Attempts = 6
	}
	if o.FirstBackoff <= 0 {
		o.FirstBackoff = time.Second
	}
	if o.MaxBackoff <= 0 {
		o.MaxBackoff = 30 * time.Second
	}
	if o.Sleep == nil {
		o.Sleep = sleep
	}
	return &GCS{o: o, bucket: o.Bucket}, nil
}

func sleep(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

var castagnoli = crc32.MakeTable(crc32.Castagnoli)

// crc32c is the checksum as the API writes it: base64 of the big-endian CRC32C.
func crc32c(data []byte) string {
	return base64.StdEncoding.EncodeToString(binary.BigEndian.AppendUint32(nil, crc32.Checksum(data, castagnoli)))
}

// objectMeta is what the API says of an object, in the fields asked for.
type objectMeta struct {
	Name    string    `json:"name"`
	Size    string    `json:"size"`
	CRC32C  string    `json:"crc32c"`
	Updated time.Time `json:"updated"`
}

// apiError is an answer other than success.
type apiError struct {
	status  int
	message string
}

func (e *apiError) Error() string {
	msg := e.message
	switch e.status {
	case http.StatusUnauthorized, http.StatusForbidden:
		msg += " (the server's service account needs storage.objects.create, get, list and delete on the bucket," +
			" for example the role Storage Object User)"
	case http.StatusNotFound:
		msg += " (does the bucket exist?)"
	}
	return fmt.Sprintf("bucket answered %d: %s", e.status, msg)
}

// retryable says whether an attempt that failed with err (an *apiError, or an error of the connection) may be sent
// again.
func retryable(err error) bool {
	var ae *apiError
	if errors.As(err, &ae) {
		return ae.status == http.StatusRequestTimeout || ae.status == http.StatusTooManyRequests || ae.status >= 500
	}
	var te *tokenError
	if errors.As(err, &te) {
		return true // the metadata server can be briefly unavailable
	}
	for _, final := range []error{context.Canceled, ErrTooLarge, ErrExists, ErrNotFound, errDecode} {
		if errors.Is(err, final) {
			return false
		}
	}
	return true // the connection broke, or the answer was cut short
}

var errDecode = errors.New("the bucket's answer can't be read")

// attempt is one try of a request; first is true on the first one.
type attempt func(ctx context.Context, first bool) error

// retry runs try until it succeeds, fails with an error that must not be retried, or o.Attempts ran out.
func (g *GCS) retry(ctx context.Context, op string, try attempt) error {
	backoff := g.o.FirstBackoff
	var err error
	for i := range g.o.Attempts {
		if i > 0 {
			// full jitter over the upper half, so that nodes retrying together spread out
			d := backoff/2 + rand.N(backoff/2+1) //nolint:gosec // jitter
			if serr := g.o.Sleep(ctx, d); serr != nil {
				return fmt.Errorf("blobstore: %s: %w (after %v)", op, serr, err)
			}
			backoff = min(backoff*2, g.o.MaxBackoff)
		}
		actx, cancel := context.WithTimeout(ctx, g.o.AttemptTimeout)
		err = try(actx, i == 0)
		cancel()
		if err == nil {
			return nil
		}
		if ctx.Err() != nil || !retryable(err) {
			break
		}
	}
	if errors.Is(err, ErrExists) || errors.Is(err, ErrNotFound) || errors.Is(err, ErrTooLarge) {
		return err
	}
	return fmt.Errorf("blobstore: %s: %w", op, err)
}

// do sends one request with the token; it returns the response of a 2xx status, and an *apiError for others.
func (g *GCS) do(ctx context.Context, method, u string, body []byte, header http.Header) (*http.Response, error) {
	token, err := g.o.Token.Token(ctx)
	if err != nil {
		return nil, err
	}
	var r io.Reader
	if body != nil {
		r = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, u, r)
	if err != nil {
		return nil, err
	}
	for k, v := range header {
		req.Header[k] = v
	}
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := g.o.Client.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		return resp, nil
	}
	defer resp.Body.Close()
	return nil, readAPIError(resp)
}

func readAPIError(resp *http.Response) error {
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 8<<10))
	var e struct {
		Error struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	msg := http.StatusText(resp.StatusCode)
	if json.Unmarshal(b, &e) == nil && e.Error.Message != "" {
		msg = e.Error.Message
	}
	return &apiError{status: resp.StatusCode, message: msg}
}

func (g *GCS) objectURL(name string) string {
	return g.o.Endpoint + "/storage/v1/b/" + url.PathEscape(g.bucket) + "/o/" + url.PathEscape(name)
}

// Put uploads data unless an object of that name exists. A retry after an attempt whose answer was lost can find the
// object written by that attempt: if it has the same size and checksum, it is this blob, and Put succeeds.
func (g *GCS) Put(ctx context.Context, name string, data []byte) error {
	if err := ValidName(name); err != nil {
		return err
	}
	if len(data) > MaxBlobBytes {
		return ErrTooLarge
	}
	sum := crc32c(data)
	q := url.Values{"uploadType": {"media"}, "name": {name}, "ifGenerationMatch": {"0"},
		"fields": {"name,size,crc32c"}}
	u := g.o.Endpoint + "/upload/storage/v1/b/" + url.PathEscape(g.bucket) + "/o?" + q.Encode()
	h := http.Header{"Content-Type": {"application/octet-stream"}, "X-Goog-Hash": {"crc32c=" + sum}}
	return g.retry(ctx, "writing "+name, func(ctx context.Context, first bool) error {
		resp, err := g.do(ctx, http.MethodPost, u, data, h)
		var ae *apiError
		if errors.As(err, &ae) && ae.status == http.StatusPreconditionFailed {
			if first {
				return fmt.Errorf("%w: %s", ErrExists, name)
			}
			m, err := g.stat(ctx, name)
			if err != nil {
				return err
			}
			if m.Size == strconv.Itoa(len(data)) && m.CRC32C == sum {
				return nil // written by an earlier attempt
			}
			return fmt.Errorf("%w: %s", ErrExists, name)
		}
		if err != nil {
			return err
		}
		defer resp.Body.Close()
		var m objectMeta
		if err := json.NewDecoder(io.LimitReader(resp.Body, 64<<10)).Decode(&m); err != nil {
			// the object may well be written; the retry finds it (412) and compares
			return fmt.Errorf("reading the answer: %w", err)
		}
		if m.Size != strconv.Itoa(len(data)) || m.CRC32C != sum {
			return fmt.Errorf("%w: the bucket stored %s bytes with CRC32C %s, sent %d with %s", errDecode, m.Size,
				m.CRC32C, len(data), sum)
		}
		return nil
	})
}

// stat returns an object's size and checksum.
func (g *GCS) stat(ctx context.Context, name string) (objectMeta, error) {
	resp, err := g.do(ctx, http.MethodGet, g.objectURL(name)+"?fields=name,size,crc32c", nil, nil)
	if err != nil {
		return objectMeta{}, err
	}
	defer resp.Body.Close()
	var m objectMeta
	if err := json.NewDecoder(io.LimitReader(resp.Body, 64<<10)).Decode(&m); err != nil {
		return objectMeta{}, fmt.Errorf("reading the answer: %w", err)
	}
	return m, nil
}

// Get downloads an object and checks its CRC32C; a download that was cut short or changed on the way is tried again.
func (g *GCS) Get(ctx context.Context, name string) ([]byte, error) {
	if err := ValidName(name); err != nil {
		return nil, err
	}
	var data []byte
	// identity: a decompressed answer can't be checked against the stored checksum
	h := http.Header{"Accept-Encoding": {"identity"}}
	err := g.retry(ctx, "reading "+name, func(ctx context.Context, _ bool) error {
		resp, err := g.do(ctx, http.MethodGet, g.objectURL(name)+"?alt=media", nil, h)
		var ae *apiError
		if errors.As(err, &ae) && ae.status == http.StatusNotFound {
			return fmt.Errorf("%w: %s", ErrNotFound, name)
		}
		if err != nil {
			return err
		}
		defer resp.Body.Close()
		if resp.ContentLength > MaxBlobBytes {
			return ErrTooLarge
		}
		b, err := io.ReadAll(io.LimitReader(resp.Body, MaxBlobBytes+1))
		if err != nil {
			return err
		}
		if len(b) > MaxBlobBytes {
			return ErrTooLarge
		}
		if resp.ContentLength >= 0 && int64(len(b)) != resp.ContentLength {
			return fmt.Errorf("the answer has %d bytes of %d", len(b), resp.ContentLength)
		}
		want := hashOf(resp.Header.Values("X-Goog-Hash"), "crc32c")
		if want == "" {
			return errors.New("the answer has no CRC32C")
		}
		if got := crc32c(b); got != want {
			return fmt.Errorf("the answer's CRC32C is %s, %s expected", got, want)
		}
		data = b
		return nil
	})
	return data, err
}

// hashOf returns the value of kind in X-Goog-Hash headers ("crc32c=...,md5=...").
func hashOf(values []string, kind string) string {
	for _, v := range values {
		for _, part := range strings.Split(v, ",") {
			if k, val, ok := strings.Cut(strings.TrimSpace(part), "="); ok && k == kind {
				return val
			}
		}
	}
	return ""
}

// Delete deletes an object. Retrying a delete whose answer was lost finds nothing (404), which is success. A retry
// can't delete a newer object of the same name: blob names are not used again.
func (g *GCS) Delete(ctx context.Context, name string) error {
	if err := ValidName(name); err != nil {
		return err
	}
	return g.retry(ctx, "deleting "+name, func(ctx context.Context, _ bool) error {
		resp, err := g.do(ctx, http.MethodDelete, g.objectURL(name), nil, nil)
		var ae *apiError
		if errors.As(err, &ae) && ae.status == http.StatusNotFound {
			return nil
		}
		if err != nil {
			return err
		}
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))
		return resp.Body.Close()
	})
}

// List pages through the objects of prefix; each page is retried on its own.
func (g *GCS) List(ctx context.Context, prefix string, fn func(Info) error) error {
	if err := ValidPrefix(prefix); err != nil {
		return err
	}
	token := ""
	for {
		q := url.Values{"prefix": {prefix}, "maxResults": {"1000"},
			"fields": {"items(name,size,updated),nextPageToken"}}
		if token != "" {
			q.Set("pageToken", token)
		}
		u := g.o.Endpoint + "/storage/v1/b/" + url.PathEscape(g.bucket) + "/o?" + q.Encode()
		var page struct {
			Items         []objectMeta `json:"items"`
			NextPageToken string       `json:"nextPageToken"`
		}
		err := g.retry(ctx, "listing "+prefix, func(ctx context.Context, _ bool) error {
			resp, err := g.do(ctx, http.MethodGet, u, nil, nil)
			if err != nil {
				return err
			}
			defer resp.Body.Close()
			page.Items, page.NextPageToken = nil, ""
			if err := json.NewDecoder(io.LimitReader(resp.Body, 16<<20)).Decode(&page); err != nil {
				return fmt.Errorf("reading the answer: %w", err)
			}
			return nil
		})
		if err != nil {
			return err
		}
		for _, it := range page.Items {
			if !strings.HasPrefix(it.Name, prefix) || ValidName(it.Name) != nil {
				continue // not one of ours
			}
			size, _ := strconv.ParseInt(it.Size, 10, 64)
			if err := fn(Info{Name: it.Name, Size: size, Modified: it.Updated}); err != nil {
				return err
			}
		}
		if page.NextPageToken == "" || page.NextPageToken == token {
			return nil
		}
		token = page.NextPageToken
	}
}

// MetadataToken is the access token of the machine's default service account, from the metadata server
// (GCE_METADATA_HOST, if set, names another one). It is kept until shortly before it expires.
type MetadataToken struct {
	// Client asks the metadata server; nil: the package's default.
	Client *metadata.Client
	Now    func() time.Time

	mu      sync.Mutex
	token   string
	expires time.Time
}

type tokenError struct{ err error }

func (e *tokenError) Error() string {
	return "no access token from the metadata server (is this a Google Cloud machine with a service account?): " +
		e.err.Error()
}
func (e *tokenError) Unwrap() error { return e.err }

// Token implements TokenSource.
func (m *MetadataToken) Token(ctx context.Context) (string, error) {
	now := time.Now
	if m.Now != nil {
		now = m.Now
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.token != "" && now().Before(m.expires) {
		return m.token, nil
	}
	c := m.Client
	if c == nil {
		c = metadata.NewClient(nil)
	}
	s, err := c.GetWithContext(ctx, "instance/service-accounts/default/token")
	if err != nil {
		return "", &tokenError{err}
	}
	var t struct {
		AccessToken string `json:"access_token"`
		ExpiresIn   int64  `json:"expires_in"`
	}
	if err := json.Unmarshal([]byte(s), &t); err != nil || t.AccessToken == "" {
		return "", &tokenError{fmt.Errorf("unexpected answer: %v", err)}
	}
	m.token = t.AccessToken
	// renewed 5 minutes early; the metadata server hands out a new one well before expiry
	m.expires = now().Add(time.Duration(t.ExpiresIn)*time.Second - 5*time.Minute)
	return m.token, nil
}
