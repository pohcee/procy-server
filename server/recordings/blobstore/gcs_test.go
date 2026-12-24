package blobstore

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"cloud.google.com/go/compute/metadata"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Faults the fake bucket can answer with, once each, in the order queued for an operation.
type fault int

const (
	faultNone fault = iota
	fault503
	fault429
	fault403
	// faultSlow answers only when the request is given up.
	faultSlow
	// faultCut sends half of the answer, then drops the connection; for a write, after storing the object.
	faultCut
	// faultCorrupt changes a byte of a download, keeping its checksum header.
	faultCorrupt
	// faultNoHash leaves out the checksum header of a download.
	faultNoHash
)

type fakeObject struct {
	data    []byte
	updated time.Time
}

// fakeGCS is the part of the JSON API of Cloud Storage that GCS uses, with faults on demand.
type fakeGCS struct {
	t        *testing.T
	bucket   string
	pageSize int
	mu       sync.Mutex
	objects  map[string]fakeObject
	faults   map[string][]fault // by operation: put, get, stat, delete, list
	calls    map[string]int
	now      time.Time
}

func newFakeGCS(t *testing.T) (*fakeGCS, *httptest.Server) {
	f := &fakeGCS{t: t, bucket: "rec-bucket", pageSize: 2, objects: map[string]fakeObject{}, faults: map[string][]fault{},
		calls: map[string]int{}, now: time.Date(2026, 1, 2, 12, 0, 0, 0, time.UTC)}
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	return f, srv
}

func (f *fakeGCS) queue(op string, faults ...fault) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.faults[op] = append(f.faults[op], faults...)
}

func (f *fakeGCS) count(op string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.calls[op]
}

func (f *fakeGCS) next(op string) fault {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls[op]++
	if len(f.faults[op]) == 0 {
		return faultNone
	}
	ft := f.faults[op][0]
	f.faults[op] = f.faults[op][1:]
	return ft
}

func apiErr(w http.ResponseWriter, status int, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{"error": map[string]any{"code": status, "message": msg}})
}

// cut writes half of body and drops the connection.
func cut(w http.ResponseWriter, header http.Header, body []byte) {
	hj, ok := w.(http.Hijacker)
	if !ok {
		panic("no hijacker")
	}
	conn, buf, err := hj.Hijack()
	if err != nil {
		panic(err)
	}
	defer conn.Close()
	_, _ = fmt.Fprintf(buf, "HTTP/1.1 200 OK\r\nContent-Length: %d\r\n", len(body))
	for k, vs := range header {
		for _, v := range vs {
			_, _ = fmt.Fprintf(buf, "%s: %s\r\n", k, v)
		}
	}
	_, _ = buf.WriteString("\r\n")
	_, _ = buf.Write(body[:len(body)/2])
	_ = buf.Flush()
}

func (f *fakeGCS) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("Authorization") != "Bearer test-token" {
		apiErr(w, http.StatusUnauthorized, "no token")
		return
	}
	path := r.URL.EscapedPath()
	q := r.URL.Query()
	var op, name string
	switch {
	case r.Method == http.MethodPost && path == "/upload/storage/v1/b/"+f.bucket+"/o":
		op, name = "put", q.Get("name")
	case path == "/storage/v1/b/"+f.bucket+"/o" && r.Method == http.MethodGet:
		op = "list"
	case strings.HasPrefix(path, "/storage/v1/b/"+f.bucket+"/o/"):
		n, err := url.PathUnescape(strings.TrimPrefix(path, "/storage/v1/b/"+f.bucket+"/o/"))
		require.NoError(f.t, err)
		name = n
		switch {
		case r.Method == http.MethodDelete:
			op = "delete"
		case q.Get("alt") == "media":
			op = "get"
		default:
			op = "stat"
		}
	default:
		apiErr(w, http.StatusNotFound, "no such endpoint "+r.Method+" "+path)
		return
	}
	ft := f.next(op)
	switch ft {
	case fault503:
		apiErr(w, http.StatusServiceUnavailable, "try later")
		return
	case fault429:
		apiErr(w, http.StatusTooManyRequests, "slow down")
		return
	case fault403:
		apiErr(w, http.StatusForbidden, "denied")
		return
	case faultSlow:
		<-r.Context().Done()
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.now = f.now.Add(time.Second)
	meta := func(n string, o fakeObject) map[string]any {
		return map[string]any{"name": n, "size": strconv.Itoa(len(o.data)), "crc32c": crc32c(o.data),
			"updated": o.updated.Format(time.RFC3339Nano)}
	}
	switch op {
	case "put":
		data, err := io.ReadAll(r.Body)
		require.NoError(f.t, err)
		if q.Get("uploadType") != "media" || q.Get("ifGenerationMatch") != "0" {
			apiErr(w, http.StatusBadRequest, "the test expects media uploads that never replace")
			return
		}
		if hashOf(r.Header.Values("X-Goog-Hash"), "crc32c") != crc32c(data) {
			apiErr(w, http.StatusBadRequest, "Provided CRC32C doesn't match calculated CRC32C")
			return
		}
		if _, ok := f.objects[name]; ok {
			apiErr(w, http.StatusPreconditionFailed, "At least one of the pre-conditions you specified did not hold.")
			return
		}
		o := fakeObject{data: data, updated: f.now}
		f.objects[name] = o
		body, _ := json.Marshal(meta(name, o))
		if ft == faultCut {
			cut(w, http.Header{"Content-Type": {"application/json"}}, body)
			return
		}
		_, _ = w.Write(body)
	case "get", "stat":
		o, ok := f.objects[name]
		if !ok {
			apiErr(w, http.StatusNotFound, "No such object: "+f.bucket+"/"+name)
			return
		}
		if op == "stat" {
			_ = json.NewEncoder(w).Encode(meta(name, o))
			return
		}
		h := http.Header{"X-Goog-Hash": {"crc32c=" + crc32c(o.data), "md5=AAAAAAAAAAAAAAAAAAAAAA=="}}
		body := slices.Clone(o.data)
		switch ft {
		case faultNoHash:
			h.Del("X-Goog-Hash")
		case faultCorrupt:
			body[0] ^= 0xff
		case faultCut:
			cut(w, h, body)
			return
		}
		for k, v := range h {
			w.Header()[k] = v
		}
		w.Header().Set("Content-Length", strconv.Itoa(len(body)))
		_, _ = w.Write(body)
	case "delete":
		if _, ok := f.objects[name]; !ok {
			apiErr(w, http.StatusNotFound, "No such object")
			return
		}
		delete(f.objects, name)
		if ft == faultCut {
			cut(w, nil, []byte("xx"))
			return
		}
		w.WriteHeader(http.StatusNoContent)
	case "list":
		var all []string
		for n := range f.objects {
			if strings.HasPrefix(n, q.Get("prefix")) && n > q.Get("pageToken") {
				all = append(all, n)
			}
		}
		slices.Sort(all)
		page := map[string]any{}
		var items []any
		for i, n := range all {
			if i == f.pageSize {
				page["nextPageToken"] = all[i-1]
				break
			}
			items = append(items, meta(n, f.objects[n]))
		}
		if items != nil {
			page["items"] = items
		}
		body, _ := json.Marshal(page)
		if ft == faultCut {
			cut(w, nil, body)
			return
		}
		_, _ = w.Write(body)
	}
}

type staticToken string

func (s staticToken) Token(context.Context) (string, error) { return string(s), nil }

// newTestGCS returns a store on srv that never waits between attempts, and records the waits.
func newTestGCS(t *testing.T, srv *httptest.Server, bucket string) (*GCS, *[]time.Duration) {
	var mu sync.Mutex
	var waits []time.Duration
	g, err := NewGCS(GCSOptions{Bucket: bucket, Endpoint: srv.URL, Client: srv.Client(), Token: staticToken("test-token"),
		AttemptTimeout: 300 * time.Millisecond, Attempts: 4,
		Sleep: func(ctx context.Context, d time.Duration) error {
			mu.Lock()
			defer mu.Unlock()
			waits = append(waits, d)
			return ctx.Err()
		}})
	require.NoError(t, err)
	return g, &waits
}

func TestGCSContract(t *testing.T) {
	runContract(t, func(t *testing.T) Store {
		_, srv := newFakeGCS(t)
		g, _ := newTestGCS(t, srv, "rec-bucket")
		return g
	})
}

func TestGCSRetriesTransientFailures(t *testing.T) {
	ctx := context.Background()
	f, srv := newFakeGCS(t)
	g, waits := newTestGCS(t, srv, f.bucket)

	f.queue("put", fault503, fault429)
	require.NoError(t, g.Put(ctx, "a/1", []byte("data")))
	assert.Equal(t, 3, f.count("put"))
	require.Len(t, *waits, 2)
	assert.True(t, (*waits)[0] >= 500*time.Millisecond && (*waits)[0] <= time.Second, "%v", (*waits)[0])
	assert.True(t, (*waits)[1] >= time.Second && (*waits)[1] <= 2*time.Second, "backoff doubles: %v", (*waits)[1])

	f.queue("get", faultSlow, fault503)
	got, err := g.Get(ctx, "a/1")
	require.NoError(t, err)
	assert.Equal(t, "data", string(got))

	f.queue("list", faultCut, fault503)
	var listed []string
	require.NoError(t, g.List(ctx, "a/", func(i Info) error {
		listed = append(listed, i.Name)
		return nil
	}))
	assert.Equal(t, []string{"a/1"}, listed)

	f.queue("delete", fault503)
	require.NoError(t, g.Delete(ctx, "a/1"))
}

func TestGCSWriteWhoseAnswerWasLost(t *testing.T) {
	ctx := context.Background()
	f, srv := newFakeGCS(t)
	g, _ := newTestGCS(t, srv, f.bucket)

	// the object is stored, the answer is cut: the retry finds it (412) and sees it is this blob
	f.queue("put", faultCut)
	require.NoError(t, g.Put(ctx, "a/1", []byte("the blob")))
	assert.Equal(t, 2, f.count("put"))
	assert.Equal(t, 1, f.count("stat"))

	// the same after a slow answer whose write landed: the fake stores nothing when slow, so store it first as
	// another writer would have, with other bytes
	f.queue("put", fault503)
	f.mu.Lock()
	f.objects["a/2"] = fakeObject{data: []byte("someone else"), updated: f.now}
	f.mu.Unlock()
	assert.ErrorIs(t, g.Put(ctx, "a/2", []byte("mine")), ErrExists, "a 412 after a retry with other bytes")
	got, err := g.Get(ctx, "a/2")
	require.NoError(t, err)
	assert.Equal(t, "someone else", string(got))
}

func TestGCSDownloadsAreChecked(t *testing.T) {
	ctx := context.Background()
	f, srv := newFakeGCS(t)
	g, _ := newTestGCS(t, srv, f.bucket)
	require.NoError(t, g.Put(ctx, "a/1", []byte("0123456789")))

	for _, ft := range []fault{faultCut, faultCorrupt, faultNoHash} {
		f.queue("get", ft)
		got, err := g.Get(ctx, "a/1")
		require.NoError(t, err, ft)
		assert.Equal(t, "0123456789", string(got), ft)
	}
	f.queue("get", faultCorrupt, faultCorrupt, faultCorrupt, faultCorrupt)
	_, err := g.Get(ctx, "a/1")
	assert.ErrorContains(t, err, "CRC32C", "never returns bytes that don't match")
}

func TestGCSGivesUp(t *testing.T) {
	ctx := context.Background()
	f, srv := newFakeGCS(t)
	g, waits := newTestGCS(t, srv, f.bucket)

	f.queue("put", fault503, fault503, fault503, fault503)
	err := g.Put(ctx, "a/1", []byte("x"))
	assert.ErrorContains(t, err, "503")
	assert.Equal(t, 4, f.count("put"))

	// refusals are not retried, and say what is needed
	*waits = nil
	f.queue("put", fault403)
	err = g.Put(ctx, "a/2", []byte("x"))
	assert.ErrorContains(t, err, "Storage Object User")
	assert.Empty(t, *waits)

	// nor is a wrong token
	g2, err := NewGCS(GCSOptions{Bucket: f.bucket, Endpoint: srv.URL, Token: staticToken("wrong"),
		Sleep: func(context.Context, time.Duration) error { panic("retried") }})
	require.NoError(t, err)
	assert.ErrorContains(t, g2.Put(ctx, "a/3", []byte("x")), "401")

	// a canceled context stops the retries
	cctx, cancel := context.WithCancel(ctx)
	g3, err := NewGCS(GCSOptions{Bucket: f.bucket, Endpoint: srv.URL, Token: staticToken("test-token"),
		Sleep: func(ctx context.Context, _ time.Duration) error {
			cancel()
			return ctx.Err()
		}})
	require.NoError(t, err)
	f.queue("get", fault503)
	_, err = g3.Get(cctx, "a/1")
	assert.ErrorIs(t, err, context.Canceled)
}

func TestGCSRepeatedPageToken(t *testing.T) {
	// a list whose next page token doesn't move ends instead of looping
	var calls int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls++
		_, _ = w.Write([]byte(`{"items":[{"name":"a/1","size":"1","updated":"2026-01-02T00:00:00Z"},` +
			`{"name":"../evil","size":"1"},{"name":"b/1","size":"1"}],"nextPageToken":"same"}`))
	}))
	defer srv.Close()
	g, _ := newTestGCS(t, srv, "rec-bucket")
	var listed []string
	require.NoError(t, g.List(context.Background(), "a/", func(i Info) error {
		listed = append(listed, i.Name)
		return nil
	}))
	assert.Equal(t, []string{"a/1", "a/1"}, listed, "names outside the prefix or invalid are left out")
	assert.Equal(t, 2, calls)
}

func TestGCSBucketNames(t *testing.T) {
	for _, b := range []string{"", "ab", "Upper", "-a-b", "a b", "a/b", "ab."} {
		_, err := NewGCS(GCSOptions{Bucket: b})
		assert.Error(t, err, b)
	}
	_, err := NewGCS(GCSOptions{Bucket: "my-recordings.example_1"})
	assert.NoError(t, err)
}

func TestMetadataToken(t *testing.T) {
	var calls int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Metadata-Flavor") != "Google" ||
			r.URL.Path != "/computeMetadata/v1/instance/service-accounts/default/token" {
			http.NotFound(w, r)
			return
		}
		calls++
		_, _ = fmt.Fprintf(w, `{"access_token":"tok-%d","expires_in":3599,"token_type":"Bearer"}`, calls)
	}))
	defer srv.Close()
	t.Setenv("GCE_METADATA_HOST", strings.TrimPrefix(srv.URL, "http://"))
	now := time.Date(2026, 1, 2, 12, 0, 0, 0, time.UTC)
	m := &MetadataToken{Client: metadata.NewClient(srv.Client()), Now: func() time.Time { return now }}
	ctx := context.Background()
	tok, err := m.Token(ctx)
	require.NoError(t, err)
	assert.Equal(t, "tok-1", tok)
	tok, _ = m.Token(ctx)
	assert.Equal(t, "tok-1", tok, "kept")
	now = now.Add(56 * time.Minute)
	tok, _ = m.Token(ctx)
	assert.Equal(t, "tok-2", tok, "renewed before it expires")
}
