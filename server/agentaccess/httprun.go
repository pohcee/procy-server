package agentaccess

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// HTTPRequest is what an agent asks of an HTTP tool, checked.
type HTTPRequest struct {
	Method      string
	URI         string // from CheckPath
	Body        []byte
	ContentType string
}

// HTTPResult is what the service answered, cut to the tool's limit and cleaned.
type HTTPResult struct {
	Status      int
	StatusText  string
	Headers     map[string]string
	Body        string // text, cleaned; empty for a binary body
	Binary      bool
	ContentType string
	Bytes       int // read (at most the limit)
	Truncated   bool
}

// Dialer opens a connection to the tool's service through a device.
type Dialer func(ctx context.Context) (io.ReadWriteCloser, error)

// returnedHeaders are the response headers an agent sees.
var returnedHeaders = []string{"Content-Type", "Content-Length", "Location", "ETag", "Last-Modified", "Retry-After", "Allow"}

// MinSecretLength is the shortest vault value a tool may send: a shorter one couldn't be kept out of results.
const MinSecretLength = 6

// DoHTTP sends req to the service of spec through dial, with the headers set (from the vault; their values are
// secrets that never appear in the result or the error). It follows no redirect, uses no proxy, keeps no connection.
func DoHTTP(ctx context.Context, dial Dialer, spec *HTTPSpec, req HTTPRequest, headers http.Header, values ...string) (*HTTPResult, error) {
	secrets := append(secretsOf(headers), values...)
	res, err := doHTTP(ctx, dial, spec, req, headers, secrets)
	if err != nil {
		return nil, errors.New(Scrub(err.Error(), secrets))
	}
	return res, nil
}

func secretsOf(h http.Header) []string {
	var out []string
	for _, vs := range h {
		out = append(out, vs...)
	}
	return out
}

func doHTTP(ctx context.Context, dial Dialer, spec *HTTPSpec, req HTTPRequest, headers http.Header, secrets []string) (*HTTPResult, error) {
	timeout := time.Duration(spec.TimeoutSec) * time.Second
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	scheme := "http"
	if spec.TLS {
		scheme = "https"
	}
	hostPort := net.JoinHostPort(spec.Host, strconv.Itoa(spec.Port))
	serverName := spec.TLSServerName
	if serverName == "" {
		serverName = strings.Trim(spec.Host, "[]")
	}
	transport := &http.Transport{
		Proxy: nil, // never a proxy from the environment
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			rwc, err := dial(ctx)
			if err != nil {
				return nil, err
			}
			return streamConn{rwc}, nil
		},
		TLSClientConfig: &tls.Config{
			ServerName:         serverName,
			InsecureSkipVerify: spec.TLSSkipVerify, //nolint:gosec // an administrator's choice for a service with its own certificate
			MinVersion:         tls.VersionTLS12,
		},
		TLSNextProto:           map[string]func(string, *tls.Conn) http.RoundTripper{}, // HTTP/1.1 only
		DisableKeepAlives:      true,
		DisableCompression:     true,
		MaxResponseHeaderBytes: 32 << 10,
		ResponseHeaderTimeout:  timeout,
		TLSHandshakeTimeout:    timeout,
	}
	defer transport.CloseIdleConnections()
	client := &http.Client{
		Transport:     transport,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	var body io.Reader
	if len(req.Body) > 0 {
		body = bytes.NewReader(req.Body)
	}
	// the tool's own host and a checked path, dialed through the device (Transport.DialContext), never resolved here
	hr, err := http.NewRequestWithContext(ctx, req.Method, scheme+"://"+hostPort+req.URI, body) //nolint:gosec // G704: see above
	if err != nil {
		return nil, fmt.Errorf("the request isn't valid: %w", err)
	}
	// the URI was checked as sent: keep it exactly
	hr.URL.Opaque = ""
	if u, perr := url.ParseRequestURI(req.URI); perr == nil {
		hr.URL.Path, hr.URL.RawPath, hr.URL.RawQuery = u.Path, u.RawPath, u.RawQuery
	}
	hr.Host = hostPort
	if (spec.TLS && spec.Port == 443) || (!spec.TLS && spec.Port == 80) {
		hr.Host = spec.Host
	}
	hr.Header.Set("User-Agent", "procy-agent-access")
	hr.Header.Set("Accept", "*/*")
	if len(req.Body) > 0 && req.ContentType != "" {
		hr.Header.Set("Content-Type", req.ContentType)
	}
	for k, vs := range headers {
		for _, v := range vs {
			hr.Header.Add(k, v)
		}
	}
	resp, err := client.Do(hr) //nolint:gosec // G704: the tool's service, through the device
	if err != nil {
		return nil, describeHTTPError(ctx, err)
	}
	defer resp.Body.Close()
	limit := spec.MaxResponseBytes
	extra := 0
	for _, s := range secrets {
		extra = max(extra, 4*len(s)) // a secret starting before the limit is read whole, in any encoding
	}
	raw, rerr := io.ReadAll(io.LimitReader(resp.Body, int64(limit+extra+1)))
	if rerr != nil && len(raw) == 0 && ctx.Err() != nil {
		return nil, describeHTTPError(ctx, rerr)
	}
	out := &HTTPResult{Status: resp.StatusCode, StatusText: http.StatusText(resp.StatusCode), Headers: map[string]string{},
		ContentType: resp.Header.Get("Content-Type")}
	for _, h := range returnedHeaders {
		if v := resp.Header.Get(h); v != "" {
			out.Headers[h] = Scrub(Clean(v), secrets)
		}
	}
	out.ContentType = Scrub(Clean(out.ContentType), secrets)
	truncated := len(raw) > limit || (rerr != nil && ctx.Err() != nil)
	if !utf8.Valid(trimPartialRune(raw[:min(len(raw), limit)])) || bytes.IndexByte(raw, 0) >= 0 {
		out.Binary = true
	} else {
		text := Scrub(Clean(string(raw)), secrets)
		if len(text) > limit {
			text = string(trimPartialRune([]byte(text[:limit])))
		}
		out.Body = text
	}
	out.Bytes = min(len(raw), limit)
	out.Truncated = truncated
	return out, nil
}

func trimPartialRune(b []byte) []byte {
	for i := 0; i < utf8.UTFMax && len(b) > 0; i++ {
		if utf8.Valid(b) {
			return b
		}
		b = b[:len(b)-1]
	}
	return b
}

func describeHTTPError(ctx context.Context, err error) error {
	if errors.Is(ctx.Err(), context.DeadlineExceeded) || errors.Is(err, context.DeadlineExceeded) {
		return errors.New("the service didn't answer in time")
	}
	if errors.Is(err, context.Canceled) {
		return errors.New("the call was stopped")
	}
	var ue *url.Error
	if errors.As(err, &ue) {
		err = ue.Err
	}
	return fmt.Errorf("the service couldn't be reached: %v", err)
}

var ansiRE = regexp.MustCompile(`\x1b\[[0-?]*[ -/]*[@-~]|\x1b\][^\x07\x1b]*(?:\x07|\x1b\\)|\x1b[@-Z\\-_]`)

// Clean removes terminal escapes and control characters (keeping line breaks and tabs) and replaces invalid UTF-8.
func Clean(s string) string {
	s = strings.ToValidUTF8(s, "\uFFFD")
	s = ansiRE.ReplaceAllString(s, "")
	return strings.Map(func(r rune) rune {
		switch {
		case r == '\n' || r == '\t':
			return r
		case r == '\r':
			return -1
		case r < 0x20 || r == 0x7f || (r >= 0x80 && r < 0xa0):
			return -1
		case r == 0x202e || r == 0x202d || r == 0x2066 || r == 0x2067 || r == 0x2068 || r == 0x2069: // bidi overrides
			return -1
		}
		return r
	}, s)
}

// Scrub replaces every secret, and its common encodings, in s with [redacted], in any letter case. Pass the vault
// values themselves as well as the headers made of them.
func Scrub(s string, secrets []string) string {
	for _, secret := range secrets {
		bases := []string{secret}
		// a "Prefix value" header: the value alone too
		if _, v, ok := strings.Cut(secret, " "); ok {
			bases = append(bases, v)
		}
		for _, base := range bases {
			forms := []string{base, url.QueryEscape(base), url.PathEscape(base),
				base64.StdEncoding.EncodeToString([]byte(base)), base64.RawStdEncoding.EncodeToString([]byte(base)),
				base64.URLEncoding.EncodeToString([]byte(base)), base64.RawURLEncoding.EncodeToString([]byte(base))}
			if j, err := json.Marshal(base); err == nil {
				js := strings.Trim(string(j), `"`)
				forms = append(forms, js, strings.ReplaceAll(js, "/", `\/`)) // some encoders escape "/"
			}
			for _, f := range forms {
				if len(f) >= MinSecretLength {
					s = regexp.MustCompile(`(?i)`+regexp.QuoteMeta(f)).ReplaceAllLiteralString(s, "[redacted]")
				}
			}
		}
	}
	return s
}

// streamConn is a device stream as a net.Conn; the context and the client's timeout bound it.
type streamConn struct{ io.ReadWriteCloser }

func (streamConn) LocalAddr() net.Addr              { return stubAddr{} }
func (streamConn) RemoteAddr() net.Addr             { return stubAddr{} }
func (streamConn) SetDeadline(time.Time) error      { return nil }
func (streamConn) SetReadDeadline(time.Time) error  { return nil }
func (streamConn) SetWriteDeadline(time.Time) error { return nil }

type stubAddr struct{}

func (stubAddr) Network() string { return "procy-device" }
func (stubAddr) String() string  { return "device" }
