package agentaccess

import (
	"context"
	"encoding/base64"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// dialTo stands in for the device: it connects to addr, whatever the tool's host says.
func dialTo(addr string) Dialer {
	return func(ctx context.Context) (io.ReadWriteCloser, error) {
		var d net.Dialer
		return d.DialContext(ctx, "tcp", addr)
	}
}

func spec(t *testing.T, srv *httptest.Server) *HTTPSpec {
	u, err := url.Parse(srv.URL)
	require.NoError(t, err)
	port, _ := strconv.Atoi(u.Port())
	s := &HTTPSpec{Host: "service.internal", Port: port, PathPrefixes: []string{"/api/"}, TLS: srv.TLS != nil}
	require.NoError(t, s.validate())
	return s
}

func addrOf(srv *httptest.Server) string { return srv.Listener.Addr().String() }

const secret = "s3cr3t-T0ken/+value"

func TestDoHTTPGet(t *testing.T) {
	t.Setenv("HTTP_PROXY", "http://127.0.0.1:1")
	t.Setenv("HTTPS_PROXY", "http://127.0.0.1:1")
	var gotHost, gotUA, gotPath string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotHost, gotUA, gotPath = r.Host, r.UserAgent(), r.URL.RequestURI()
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Set-Cookie", "session=abc")
		_, _ = io.WriteString(w, "{\"ok\":true}\x1b[31m red\x1b[0m\r\n")
	}))
	defer srv.Close()
	s := spec(t, srv)
	res, err := DoHTTP(context.Background(), dialTo(addrOf(srv)), s, HTTPRequest{Method: "GET", URI: "/api/x?y=1"}, nil)
	require.NoError(t, err, "no proxy from the environment")
	assert.Equal(t, 200, res.Status)
	assert.Equal(t, "{\"ok\":true} red\n", res.Body, "terminal escapes and carriage returns removed")
	assert.Equal(t, "application/json", res.ContentType)
	assert.NotContains(t, res.Headers, "Set-Cookie")
	assert.Equal(t, "service.internal:"+strconv.Itoa(s.Port), gotHost, "the published host, not the agent's")
	assert.Equal(t, "procy-agent-access", gotUA)
	assert.Equal(t, "/api/x?y=1", gotPath)
}

func TestDoHTTPFollowsNoRedirect(t *testing.T) {
	other := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) {
		t.Error("the redirect was followed")
	}))
	defer other.Close()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, other.URL+"/admin", http.StatusFound)
	}))
	defer srv.Close()
	res, err := DoHTTP(context.Background(), dialTo(addrOf(srv)), spec(t, srv), HTTPRequest{Method: "GET", URI: "/api/x"}, nil)
	require.NoError(t, err)
	assert.Equal(t, http.StatusFound, res.Status)
	assert.Equal(t, other.URL+"/admin", res.Headers["Location"])
}

func TestDoHTTPCutsLargeAndEndlessBodies(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/endless" {
			chunk := []byte(strings.Repeat("y\n", 1024))
			for r.Context().Err() == nil {
				if _, err := w.Write(chunk); err != nil {
					return
				}
			}
			return
		}
		_, _ = io.WriteString(w, strings.Repeat("x", 5000))
	}))
	defer srv.Close()
	s := spec(t, srv)
	s.MaxResponseBytes = 1000
	res, err := DoHTTP(context.Background(), dialTo(addrOf(srv)), s, HTTPRequest{Method: "GET", URI: "/api/big"}, nil)
	require.NoError(t, err)
	assert.True(t, res.Truncated)
	assert.Len(t, res.Body, 1000)
	assert.Equal(t, 1000, res.Bytes)

	start := time.Now()
	res, err = DoHTTP(context.Background(), dialTo(addrOf(srv)), s, HTTPRequest{Method: "GET", URI: "/api/endless"}, nil)
	require.NoError(t, err)
	assert.True(t, res.Truncated)
	assert.LessOrEqual(t, len(res.Body), 1000)
	assert.Less(t, time.Since(start), 5*time.Second, "reading stops at the limit")
}

func TestDoHTTPTimesOut(t *testing.T) {
	block := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		select {
		case <-block:
		case <-r.Context().Done():
		}
	}))
	defer srv.Close()
	defer close(block)
	s := spec(t, srv)
	s.TimeoutSec = 1
	start := time.Now()
	_, err := DoHTTP(context.Background(), dialTo(addrOf(srv)), s, HTTPRequest{Method: "GET", URI: "/api/slow"}, nil)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "in time")
	assert.Less(t, time.Since(start), 5*time.Second)

	// a body that trickles forever is cut at the timeout too
	srv2 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		for r.Context().Err() == nil {
			_, _ = io.WriteString(w, "z")
			w.(http.Flusher).Flush()
			time.Sleep(100 * time.Millisecond)
		}
	}))
	defer srv2.Close()
	s2 := spec(t, srv2)
	s2.TimeoutSec = 1
	start = time.Now()
	res, err := DoHTTP(context.Background(), dialTo(addrOf(srv2)), s2, HTTPRequest{Method: "GET", URI: "/api/trickle"}, nil)
	if err == nil {
		assert.True(t, res.Truncated)
	}
	assert.Less(t, time.Since(start), 5*time.Second)
}

func TestDoHTTPKeepsVaultSecretsOut(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth := r.Header.Get("Authorization")
		w.Header().Set("Location", "/api/x?token="+url.QueryEscape(auth))
		w.Header().Set("Content-Type", "text/plain; echo="+auth)
		fmt.Fprintf(w, //nolint:gosec // G705: a test service that echoes on purpose
			"you sent: %s\nraw: %s\nb64: %s\nurl: %s\njson: %q\n", auth, strings.TrimPrefix(auth, "Bearer "),
			base64.StdEncoding.EncodeToString([]byte(strings.TrimPrefix(auth, "Bearer "))), url.QueryEscape(auth), auth)
	}))
	defer srv.Close()
	h := http.Header{}
	h.Set("Authorization", "Bearer "+secret)
	res, err := DoHTTP(context.Background(), dialTo(addrOf(srv)), spec(t, srv), HTTPRequest{Method: "GET", URI: "/api/echo"}, h)
	require.NoError(t, err)
	all := res.Body + fmt.Sprint(res.Headers) + res.ContentType
	assert.NotContains(t, all, secret)
	assert.NotContains(t, all, base64.StdEncoding.EncodeToString([]byte(secret)))
	assert.NotContains(t, all, url.QueryEscape(secret))
	assert.Contains(t, res.Body, "[redacted]")

	// errors don't carry it either
	_, err = DoHTTP(context.Background(), func(context.Context) (io.ReadWriteCloser, error) {
		return nil, fmt.Errorf("device said: Authorization: Bearer %s", secret)
	}, spec(t, srv), HTTPRequest{Method: "GET", URI: "/api/x"}, h)
	require.Error(t, err)
	assert.NotContains(t, err.Error(), secret)
}

func TestDoHTTPSecretAtTheLimitIsNotHalfShown(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, strings.Repeat("a", 95)+secret+strings.Repeat("b", 100))
	}))
	defer srv.Close()
	s := spec(t, srv)
	s.MaxResponseBytes = 100
	h := http.Header{"X-Key": {secret}}
	res, err := DoHTTP(context.Background(), dialTo(addrOf(srv)), s, HTTPRequest{Method: "GET", URI: "/api/x"}, h)
	require.NoError(t, err)
	assert.NotContains(t, res.Body, secret[:5])
	assert.True(t, res.Truncated)
}

func TestDoHTTPBinaryIsNotShown(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/octet-stream")
		_, _ = w.Write([]byte{0x89, 'P', 'N', 'G', 0, 0xff, 0xfe})
	}))
	defer srv.Close()
	res, err := DoHTTP(context.Background(), dialTo(addrOf(srv)), spec(t, srv), HTTPRequest{Method: "GET", URI: "/api/x"}, nil)
	require.NoError(t, err)
	assert.True(t, res.Binary)
	assert.Empty(t, res.Body)
	assert.Equal(t, 7, res.Bytes)
}

func TestDoHTTPWritesAndTLS(t *testing.T) {
	var gotBody, gotType, gotMethod string
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		gotBody, gotType, gotMethod = string(b), r.Header.Get("Content-Type"), r.Method
		w.WriteHeader(http.StatusCreated)
	}))
	defer srv.Close()
	s := spec(t, srv)
	_, err := DoHTTP(context.Background(), dialTo(addrOf(srv)), s, HTTPRequest{Method: "POST", URI: "/api/x"}, nil)
	require.Error(t, err, "an unknown certificate is refused")
	s.TLSSkipVerify = true
	res, err := DoHTTP(context.Background(), dialTo(addrOf(srv)), s, HTTPRequest{Method: "POST", URI: "/api/x",
		Body: []byte(`{"a":1}`), ContentType: "application/json"}, nil)
	require.NoError(t, err)
	assert.Equal(t, http.StatusCreated, res.Status)
	assert.Equal(t, `{"a":1}`, gotBody)
	assert.Equal(t, "application/json", gotType)
	assert.Equal(t, "POST", gotMethod)
}

func TestClean(t *testing.T) {
	assert.Equal(t, "a\tb\nc", Clean("a\tb\r\nc\x00\x07"))
	assert.Equal(t, "red", Clean("\x1b[31mred\x1b[0m"))
	assert.Equal(t, "title", Clean("\x1b]0;evil\x07title"))
	assert.Equal(t, "ab", Clean("a\u202eb"))
	assert.Equal(t, "a\uFFFDb", Clean("a\xffb"))
}
