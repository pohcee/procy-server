// Copyright 2026 Procy authors
// SPDX-License-Identifier: Apache-2.0

// Package gcs is a small client for the JSON API of Google Cloud Storage, written with the standard library only so
// that the device client (rport), the procy program and the server can all use it.
//
// What it guarantees:
//
//   - Put sends the content's CRC32C, so Google refuses a body that changed on the way, and the answer is checked
//     against what was sent; a resumable upload does so when PutOptions.CRC32C is given (give it).
//   - Requests that are safe to send twice are retried on 408, 429, 5xx and broken connections, with exponential
//     backoff and jitter: reads, lists, writes with a generation precondition, metadata patches, resumable upload
//     chunks. A write without a precondition is sent again only when the first attempt surely did not reach Google
//     (refused connection, 429); after a doubtful failure Put and Delete look at the object to tell whether the
//     attempt took effect, and else return the error.
//   - Answers are untrusted: their sizes and counts are bounded, and names outside the asked prefix are dropped.
//   - Contexts are honored everywhere, also while waiting to retry.
//
// The Client is safe for concurrent use.
package gcs

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"hash"
	"hash/crc32"
	"io"
	"math/rand/v2"
	"net"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unicode/utf8"
)

// ScopeReadWrite is the OAuth scope for reading and writing objects.
const ScopeReadWrite = "https://www.googleapis.com/auth/devstorage.read_write"

// DefaultEndpoint is Google's API address.
const DefaultEndpoint = "https://storage.googleapis.com"

const (
	// MaxPutSize is the largest content Put sends in one request; larger files use a resumable upload.
	MaxPutSize = 8 << 20
	// DefaultChunkSize is the size of a resumable upload's chunks.
	DefaultChunkSize = 16 << 20
	// chunkUnit: every chunk but the last is a multiple of it (Google's rule).
	chunkUnit = 256 << 10

	// MTimeKey is the custom metadata key of a file's modification time, in Unix seconds (as gcloud storage and
	// gcsfuse use it).
	MTimeKey = "goog-reserved-file-mtime"

	maxObjectJSON = 1 << 20  // one object's metadata (custom metadata is at most 8 KiB at Google)
	maxListJSON   = 32 << 20 // one page of a listing
	maxListItems  = 5000     // items and prefixes in one page (1000 asked for)
	maxErrorBody  = 8 << 10
	maxNameBytes  = 1024
)

// TokenSource returns an OAuth2 access token.
type TokenSource interface {
	Token(ctx context.Context) (string, error)
}

// StaticToken is a fixed access token.
type StaticToken string

// Token implements TokenSource.
func (s StaticToken) Token(context.Context) (string, error) {
	if s == "" {
		return "", errors.New("gcs: no access token")
	}
	return string(s), nil
}

// Options configure a Client. Zero values mean the defaults.
type Options struct {
	Bucket string
	// Endpoint is the API's address: "" = $STORAGE_EMULATOR_HOST when set (http:// added when it has no scheme;
	// Tokens are then not used), else https://storage.googleapis.com.
	Endpoint string
	// Tokens gives the access token of each request; nil = no Authorization header (an emulator).
	Tokens TokenSource
	// HTTP sends the requests; nil = a client with dial, TLS and response-header timeouts and no total timeout.
	HTTP      *http.Client
	UserAgent string // default "procy-gcs/1"

	// Attempts is how many times a retryable request is sent at most (default 6); Backoff the first wait between
	// attempts, doubled each time up to 32 s (default 1 s). Tests set small values.
	Attempts int
	Backoff  time.Duration
	// ChunkSize of resumable uploads, rounded down to a multiple of 256 KiB (default 16 MiB).
	ChunkSize int64
	// IdleTimeout: a download or upload chunk that moves no byte for this long is cut and resumed (default 2 min).
	IdleTimeout time.Duration
}

// Client talks to one bucket.
type Client struct {
	o        Options
	endpoint *url.URL
	bucket   string
	sleep    func(ctx context.Context, d time.Duration) error
}

// Errors that errors.Is finds in the errors of this package.
var (
	ErrNotFound     = errors.New("gcs: not found")           // 404 (and 410 for an upload session)
	ErrPrecondition = errors.New("gcs: precondition failed") // 412: the object's generation is not the one given
)

// Error is an answer of the API other than success.
type Error struct {
	Op      string // "stat", "list", "read", "put", "upload", "delete", "copy", "patch", "bucket"
	Name    string // object name, "" for bucket operations
	Status  int
	Message string
}

func (e *Error) Error() string {
	msg := e.Message
	switch e.Status {
	case http.StatusUnauthorized:
		msg += " (the access token is missing, wrong or expired)"
	case http.StatusForbidden:
		msg += " (the credentials lack a permission on the bucket)"
	}
	if e.Name != "" {
		return fmt.Sprintf("gcs: %s %q: %d %s", e.Op, e.Name, e.Status, msg)
	}
	return fmt.Sprintf("gcs: %s: %d %s", e.Op, e.Status, msg)
}

// Is makes 404 and 410 ErrNotFound and 412 ErrPrecondition.
func (e *Error) Is(target error) bool {
	switch target {
	case ErrNotFound:
		return e.Status == http.StatusNotFound || e.Status == http.StatusGone
	case ErrPrecondition:
		return e.Status == http.StatusPreconditionFailed
	}
	return false
}

// ValidBucket checks a bucket name: 3 to 222 characters of a-z, 0-9, '-', '_' and '.', starting and ending with a
// letter or digit, dot-separated parts of at most 63.
func ValidBucket(b string) error {
	bad := fmt.Errorf("gcs: invalid bucket name %q: 3 to 222 characters of a-z, 0-9, '-', '_' and '.'", b)
	if len(b) < 3 || len(b) > 222 {
		return bad
	}
	for i := 0; i < len(b); i++ {
		c := b[i]
		if !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '-' || c == '_' || c == '.') {
			return bad
		}
	}
	first, last := b[0], b[len(b)-1]
	alnum := func(c byte) bool { return c >= 'a' && c <= 'z' || c >= '0' && c <= '9' }
	if !alnum(first) || !alnum(last) || strings.Contains(b, "..") {
		return bad
	}
	for _, part := range strings.Split(b, ".") {
		if len(part) > 63 {
			return bad
		}
	}
	return nil
}

// ValidName checks an object name: 1 to 1024 bytes of UTF-8 without carriage return or line feed, not "." or "..".
func ValidName(name string) error {
	switch {
	case name == "" || len(name) > maxNameBytes:
		return fmt.Errorf("gcs: object name must have 1 to %d bytes, has %d", maxNameBytes, len(name))
	case !utf8.ValidString(name):
		return fmt.Errorf("gcs: object name %q is not UTF-8", name)
	case strings.ContainsAny(name, "\r\n"):
		return fmt.Errorf("gcs: object name %q has a line break", name)
	case name == "." || name == "..":
		return fmt.Errorf("gcs: object name %q is not allowed", name)
	}
	return nil
}

// New returns a client of the bucket o.Bucket.
func New(o Options) (*Client, error) {
	if err := ValidBucket(o.Bucket); err != nil {
		return nil, err
	}
	if o.Endpoint == "" {
		o.Endpoint = DefaultEndpoint
		if h := os.Getenv("STORAGE_EMULATOR_HOST"); h != "" {
			o.Tokens = nil // never send credentials to an emulator named by the environment
			o.Endpoint = h
			if !strings.Contains(h, "://") {
				o.Endpoint = "http://" + h
			}
		}
	}
	ep, err := url.Parse(strings.TrimSuffix(o.Endpoint, "/"))
	if err != nil || (ep.Scheme != "http" && ep.Scheme != "https") || ep.Host == "" || ep.RawQuery != "" {
		return nil, fmt.Errorf("gcs: invalid endpoint %q", o.Endpoint)
	}
	if o.HTTP == nil {
		o.HTTP = defaultHTTP()
	}
	if o.UserAgent == "" {
		o.UserAgent = "procy-gcs/1"
	}
	if o.Attempts <= 0 {
		o.Attempts = 6
	}
	if o.Backoff <= 0 {
		o.Backoff = time.Second
	}
	if o.ChunkSize <= 0 {
		o.ChunkSize = DefaultChunkSize
	}
	o.ChunkSize = max(o.ChunkSize/chunkUnit*chunkUnit, chunkUnit)
	if o.IdleTimeout <= 0 {
		o.IdleTimeout = 2 * time.Minute
	}
	return &Client{o: o, endpoint: ep, bucket: o.Bucket, sleep: sleepCtx}, nil
}

func defaultHTTP() *http.Client {
	t := http.DefaultTransport.(*http.Transport).Clone()
	t.DialContext = (&net.Dialer{Timeout: 30 * time.Second, KeepAlive: 30 * time.Second}).DialContext
	t.TLSHandshakeTimeout = 15 * time.Second
	t.ResponseHeaderTimeout = 2 * time.Minute
	t.ExpectContinueTimeout = time.Second
	t.MaxIdleConnsPerHost = 32
	return &http.Client{Transport: t}
}

func sleepCtx(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

// Bucket returns the bucket's name.
func (c *Client) Bucket() string { return c.bucket }

// --- checksums

var castagnoli = crc32.MakeTable(crc32.Castagnoli)

// Checksum returns the CRC32C (Castagnoli) of data.
func Checksum(data []byte) uint32 { return crc32.Checksum(data, castagnoli) }

// NewCRC32C returns a hash computing CRC32C.
func NewCRC32C() hash.Hash32 { return crc32.New(castagnoli) }

// EncodeCRC32C is the checksum as the API writes it: standard base64 of the 4 big-endian bytes.
func EncodeCRC32C(sum uint32) string {
	return base64.StdEncoding.EncodeToString(binary.BigEndian.AppendUint32(nil, sum))
}

// DecodeCRC32C reads a checksum written by EncodeCRC32C.
func DecodeCRC32C(s string) (uint32, bool) {
	b, err := base64.StdEncoding.DecodeString(s)
	if err != nil || len(b) != 4 {
		return 0, false
	}
	return binary.BigEndian.Uint32(b), true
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

// --- objects as the API writes them

// Object is what the bucket says of an object.
type Object struct {
	Name      string
	Size      int64
	CRC32C    uint32
	HasCRC32C bool
	// Generation changes with every write of the name; Metageneration with every metadata change of a generation.
	Generation, Metageneration int64
	// MTime is the file's modification time from metadata goog-reserved-file-mtime (Unix seconds), else Updated.
	MTime    time.Time
	Updated  time.Time
	Metadata map[string]string
	// SoftDeleteTime and HardDeleteTime are set for soft-deleted objects (ListSoftDeleted): when the object was
	// deleted or overwritten, and when it is gone for good.
	SoftDeleteTime, HardDeleteTime time.Time
}

// objectFields is the fields= value for one object.
const objectFields = "name,size,crc32c,generation,metageneration,updated,metadata"

type objectJSON struct {
	Name           string            `json:"name"`
	Size           string            `json:"size"`
	CRC32C         string            `json:"crc32c"`
	Generation     string            `json:"generation"`
	Metageneration string            `json:"metageneration"`
	Updated        string            `json:"updated"`
	Metadata       map[string]string `json:"metadata"`
	SoftDeleteTime string            `json:"softDeleteTime"`
	HardDeleteTime string            `json:"hardDeleteTime"`
}

func (j *objectJSON) object() (Object, error) {
	o := Object{Name: j.Name, Metadata: j.Metadata}
	var err error
	if o.Size, err = parseInt(j.Size, "size"); err != nil {
		return o, err
	}
	if o.Size < 0 {
		return o, fmt.Errorf("negative size %d", o.Size)
	}
	if o.Generation, err = parseInt(j.Generation, "generation"); err != nil {
		return o, err
	}
	if o.Metageneration, err = parseInt(j.Metageneration, "metageneration"); err != nil {
		return o, err
	}
	if j.CRC32C != "" {
		sum, ok := DecodeCRC32C(j.CRC32C)
		if !ok {
			return o, fmt.Errorf("invalid crc32c %q", j.CRC32C)
		}
		o.CRC32C, o.HasCRC32C = sum, true
	}
	if j.Updated != "" {
		if o.Updated, err = time.Parse(time.RFC3339Nano, j.Updated); err != nil {
			return o, fmt.Errorf("invalid updated %q", j.Updated)
		}
	}
	for _, t := range []struct {
		s    string
		to   *time.Time
		what string
	}{{j.SoftDeleteTime, &o.SoftDeleteTime, "softDeleteTime"}, {j.HardDeleteTime, &o.HardDeleteTime, "hardDeleteTime"}} {
		if t.s != "" {
			if *t.to, err = time.Parse(time.RFC3339Nano, t.s); err != nil {
				return o, fmt.Errorf("invalid %s %q", t.what, t.s)
			}
		}
	}
	o.MTime = o.Updated
	if s, ok := j.Metadata[MTimeKey]; ok {
		if sec, err := strconv.ParseInt(s, 10, 64); err == nil {
			o.MTime = time.Unix(sec, 0).UTC()
		}
	}
	return o, nil
}

func parseInt(s, what string) (int64, error) {
	if s == "" {
		return 0, nil
	}
	n, err := strconv.ParseInt(s, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("invalid %s %q", what, s)
	}
	return n, nil
}

// decodeObject reads one object from an answer.
func decodeObject(r io.Reader) (Object, error) {
	var j objectJSON
	if err := decodeJSON(r, maxObjectJSON, &j); err != nil {
		return Object{}, err
	}
	return j.object()
}

var errDecode = errors.New("the answer can't be read")

func decodeJSON(r io.Reader, limit int64, v any) error {
	b, err := io.ReadAll(io.LimitReader(r, limit+1))
	if err != nil {
		return err // a broken connection: retryable
	}
	if int64(len(b)) > limit {
		return fmt.Errorf("%w: more than %d bytes", errDecode, limit)
	}
	if err := json.Unmarshal(b, v); err != nil {
		return fmt.Errorf("%w: %v", errDecode, err)
	}
	return nil
}

// --- requests and retries

func (c *Client) objectsURL() string {
	return c.endpoint.String() + "/storage/v1/b/" + url.PathEscape(c.bucket) + "/o"
}

func (c *Client) objectURL(name string) string {
	return c.objectsURL() + "/" + url.PathEscape(name)
}

func (c *Client) uploadURL() string {
	return c.endpoint.String() + "/upload/storage/v1/b/" + url.PathEscape(c.bucket) + "/o"
}

// request is one HTTP request; body is sent again on each attempt.
type request struct {
	method string
	url    string
	header http.Header
	body   []byte
	noAuth bool // resumable session URIs carry their own authority
}

// send sends one attempt; it returns the response of a 2xx or 3xx status and an *Error for others.
func (c *Client) send(ctx context.Context, op, name string, rq request) (*http.Response, error) {
	var body io.Reader
	if rq.body != nil {
		body = bytes.NewReader(rq.body)
	}
	req, err := http.NewRequestWithContext(ctx, rq.method, rq.url, body)
	if err != nil {
		return nil, err
	}
	for k, v := range rq.header {
		req.Header[k] = v
	}
	if rq.body != nil {
		req.ContentLength = int64(len(rq.body))
	}
	return c.do(ctx, op, name, req, rq.noAuth)
}

func (c *Client) do(ctx context.Context, op, name string, req *http.Request, noAuth bool) (*http.Response, error) {
	if c.o.Tokens != nil && !noAuth {
		tok, err := c.o.Tokens.Token(ctx)
		if err != nil {
			return nil, &tokenError{err}
		}
		req.Header.Set("Authorization", "Bearer "+tok)
	}
	req.Header.Set("User-Agent", c.o.UserAgent)
	resp, err := c.o.HTTP.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode < 400 {
		return resp, nil
	}
	defer resp.Body.Close()
	return nil, readError(resp, op, name)
}

func readError(resp *http.Response, op, name string) error {
	b, _ := io.ReadAll(io.LimitReader(resp.Body, maxErrorBody))
	var e struct {
		Error struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	msg := http.StatusText(resp.StatusCode)
	if json.Unmarshal(b, &e) == nil && e.Error.Message != "" {
		msg = e.Error.Message
		if len(msg) > 500 {
			msg = msg[:500] + "…"
		}
	}
	return &Error{Op: op, Name: name, Status: resp.StatusCode, Message: msg}
}

type tokenError struct{ err error }

func (e *tokenError) Error() string { return "gcs: no access token: " + e.err.Error() }
func (e *tokenError) Unwrap() error { return e.err }

// retryable says whether a failed attempt may be sent again when the request is idempotent.
func retryable(err error) bool {
	if errors.Is(err, context.Canceled) || errors.Is(err, errDecode) || errors.Is(err, errFinal) {
		return false
	}
	var certErr *tls.CertificateVerificationError
	var unknownCA x509.UnknownAuthorityError
	var badHost x509.HostnameError
	var badCert x509.CertificateInvalidError
	if errors.As(err, &certErr) || errors.As(err, &unknownCA) || errors.As(err, &badHost) || errors.As(err, &badCert) {
		return false // a certificate won't become valid by asking again
	}
	var te *tokenError
	if errors.As(err, &te) {
		// a token source that says why it can't make a token (no credentials, a refused grant) won't change its
		// mind; a metadata server or token endpoint that is briefly away will
		var ae *Error
		if errors.As(te.err, &ae) {
			return ae.Status >= 500 || ae.Status == http.StatusTooManyRequests || ae.Status == http.StatusRequestTimeout
		}
		return true
	}
	var ae *Error
	if errors.As(err, &ae) {
		return ae.Status == http.StatusRequestTimeout || ae.Status == http.StatusTooManyRequests || ae.Status >= 500
	}
	return true // the connection broke, or the answer was cut short
}

// unsent says whether a failed attempt surely did not reach Google, so that even a non-idempotent request may be
// sent again: the connection could not be made, or Google refused it for the rate.
func unsent(err error) bool {
	var te *tokenError
	if errors.As(err, &te) {
		return retryable(err) // no token, so nothing was sent
	}
	var ae *Error
	if errors.As(err, &ae) {
		return ae.Status == http.StatusTooManyRequests
	}
	var oe *net.OpError
	if errors.As(err, &oe) && oe.Op == "dial" {
		return true
	}
	var dnsErr *net.DNSError
	return errors.As(err, &dnsErr) || errors.Is(err, syscall.ECONNREFUSED)
}

// errFinal marks an error of an attempt that must not be retried.
var errFinal = errors.New("final")

type finalError struct{ err error }

func (e finalError) Error() string { return e.err.Error() }
func (e finalError) Unwrap() []error {
	return []error{e.err, errFinal}
}

// final wraps err so that retry gives up and returns err.
func final(err error) error {
	if err == nil {
		return nil
	}
	return finalError{err}
}

// policy says which failures retry sends again.
type policy int

const (
	idempotent policy = iota // retryable failures
	ifUnsent                 // only failures that surely didn't reach Google
)

// retry runs try until it succeeds, fails with an error not to retry, or the attempts run out. try gets the number
// of the attempt (0 first).
func (c *Client) retry(ctx context.Context, p policy, try func(ctx context.Context, attempt int) error) error {
	return retryLoop(ctx, c.o.Attempts, c.o.Backoff, c.sleep, p, try)
}

func retryLoop(ctx context.Context, attempts int, backoff time.Duration,
	sleep func(context.Context, time.Duration) error, p policy, try func(ctx context.Context, attempt int) error,
) error {
	var err error
	for i := range attempts {
		if i > 0 {
			d := backoff/2 + rand.N(backoff/2+1) //nolint:gosec // jitter
			if serr := sleep(ctx, d); serr != nil {
				return fmt.Errorf("%w (after: %v)", serr, err)
			}
			backoff = min(backoff*2, 32*time.Second)
		}
		err = try(ctx, i)
		if err == nil {
			return nil
		}
		if ctx.Err() != nil {
			return fmt.Errorf("%w (after: %v)", ctx.Err(), err)
		}
		if p == ifUnsent && !unsent(err) || !retryable(err) {
			break
		}
	}
	var fe finalError
	if errors.As(err, &fe) {
		return fe.err
	}
	return err
}

// call sends an idempotent request with retries and decodes a JSON answer into v (when not nil).
func (c *Client) call(ctx context.Context, op, name string, rq request, v any) error {
	return c.retry(ctx, idempotent, func(ctx context.Context, _ int) error {
		resp, err := c.send(ctx, op, name, rq)
		if err != nil {
			return err
		}
		defer resp.Body.Close()
		if v == nil {
			_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, maxObjectJSON))
			return nil
		}
		return decodeJSON(resp.Body, maxObjectJSON, v)
	})
}

func genParam(q url.Values, v *int64) {
	if v != nil {
		q.Set("ifGenerationMatch", strconv.FormatInt(*v, 10))
	}
}

// jsonHeader is the header of a request with a JSON body.
func jsonHeader() http.Header {
	return http.Header{"Content-Type": {"application/json; charset=UTF-8"}}
}
