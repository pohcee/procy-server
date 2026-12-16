package chserver

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jpillora/requestlog"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/server/api/authorization"
	"github.com/pohcee/procy-server/server/api/users"
	"github.com/pohcee/procy-server/server/auditlog"
	"github.com/pohcee/procy-server/server/metering"
	"github.com/pohcee/procy-server/server/remotesession"
	"github.com/pohcee/procy-server/share/query"
	"github.com/pohcee/procy-server/share/tenant"
)

// filesAPI is a browser with an open terminal.
type filesAPI struct {
	*terminalAPI
	dir   string // on the device
	page  *page
	id    string // of the session
	token string
}

func newFilesAPI(t *testing.T) *filesAPI { return newFilesAPIWith(t, func(*APIListener) {}) }

func newFilesAPIWith(t *testing.T, change func(*APIListener)) *filesAPI {
	a := newTerminalAPI(t)
	change(a.al)
	// all that may wrap a response
	a.al.requestLogOptions = &requestlog.Options{Writer: io.Discard}
	log, err := os.Create(filepath.Join(t.TempDir(), "access"))
	require.NoError(t, err)
	a.al.accessLogFile = log
	a.al.CloseRemoteSessions()
	a.al.remoteSessions = remotesession.New(remotesession.Options{AuthorizeEvery: 500 * time.Millisecond, Log: a.al.Logger})
	a.al.initRouter()
	a.server = httptest.NewServer(a.al.router)
	t.Cleanup(a.server.Close)
	a.device.addr = newSSHTarget(t, map[string]string{"deploy": "pw"}).addr
	a.create("vault", "c1", password("deploy", "pw"))
	dir, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	f := &filesAPI{terminalAPI: a, dir: dir}
	f.open()
	return f
}

func (f *filesAPI) open() {
	f.t.Helper()
	f.page, _ = f.dial("tunnels", "")
	f.page.send(openC1())
	ready := f.page.next("", "ready")
	f.id, f.token = ready["session_id"].(string), ready["files_token"].(string)
}

func (f *filesAPI) request(user, method, path, token string, body io.Reader) *http.Response {
	f.t.Helper()
	req, err := http.NewRequest(method, f.server.URL+"/api/v1/remote-sessions/"+f.id+"/files"+path, body)
	require.NoError(f.t, err)
	if user != "" {
		name, pw, ok := strings.Cut(user, ":")
		if !ok {
			pw = userPassword
		}
		req.SetBasicAuth(name, pw)
	}
	if token != "" {
		req.Header.Set("X-Files-Token", token)
	}
	res, err := http.DefaultClient.Do(req)
	require.NoError(f.t, err)
	f.t.Cleanup(func() { res.Body.Close() })
	return res
}

// post returns the data, or the first error.
func (f *filesAPI) post(status int, path string, body any) map[string]any {
	f.t.Helper()
	j, err := json.Marshal(body)
	require.NoError(f.t, err)
	return f.answer(status, f.request("tunnels", http.MethodPost, path, f.token, bytes.NewReader(j)))
}

func (f *filesAPI) answer(status int, res *http.Response) map[string]any {
	f.t.Helper()
	b, err := io.ReadAll(res.Body)
	require.NoError(f.t, err)
	require.Equal(f.t, status, res.StatusCode, "%s", b)
	if len(b) == 0 {
		return nil
	}
	var v struct {
		Data   map[string]any   `json:"data"`
		Errors []map[string]any `json:"errors"`
	}
	require.NoError(f.t, json.Unmarshal(b, &v), "%s", b)
	if len(v.Errors) > 0 {
		require.NotEmpty(f.t, v.Errors[0]["title"])
		return v.Errors[0]
	}
	return v.Data
}

func (f *filesAPI) prepareUpload(name string, size int) string {
	f.t.Helper()
	return f.post(http.StatusOK, "/uploads", map[string]any{"path": f.dir + "/" + name, "size": size, "overwrite": true})["id"].(string)
}

func (f *filesAPI) prepareDownload(name string) string {
	f.t.Helper()
	return f.post(http.StatusOK, "/downloads", map[string]any{"path": f.dir + "/" + name})["id"].(string)
}

func (f *filesAPI) audit() (res []string) {
	f.t.Helper()
	entries, err := f.repos.AuditLog.List(storageTestCtx(), &query.ListOptions{
		Sorts: []query.SortOption{{Column: "timestamp", IsASC: true}}, Pagination: &query.Pagination{Limit: "100", Offset: "0"}})
	require.NoError(f.t, err)
	for _, e := range entries {
		if e.Application == auditlog.ApplicationClientFile {
			assert.Equal(f.t, "tunnels", e.Username)
			assert.Equal(f.t, "127.0.0.1", e.RemoteIP)
			assert.Equal(f.t, "c1", e.ClientID)
			assert.Equal(f.t, f.id, e.ID)
			res = append(res, e.Action+" "+strings.ReplaceAll(e.Request, f.dir, "")+" "+e.Response)
		}
	}
	return res
}

func TestSessionFiles(t *testing.T) {
	f := newFilesAPI(t)
	assert.True(t, f.al.statusCapabilities().SessionFiles)
	path := func(name string) map[string]any { return map[string]any{"path": f.dir + "/" + name} }

	home := f.post(http.StatusOK, "/list", map[string]any{})
	assert.True(t, strings.HasPrefix(home["path"].(string), "/"))

	f.post(http.StatusNoContent, "/folders", path("sub"))
	content := strings.Repeat("<script>alert(1)</script>", 20_000)
	id := f.prepareUpload("a.html", len(content))
	assert.Equal(t, "waiting", f.answer(http.StatusOK, f.request("tunnels", http.MethodGet, "/uploads/"+id, "", nil))["state"])
	f.answer(http.StatusNoContent, f.request("tunnels", http.MethodPut, "/uploads/"+id, "", strings.NewReader(content)))
	assert.Equal(t, "done", f.answer(http.StatusOK, f.request("tunnels", http.MethodGet, "/uploads/"+id, "", nil))["state"])
	f.answer(http.StatusNotFound, f.request("tunnels", http.MethodPut, "/uploads/"+id, "", strings.NewReader(content)))

	e := f.post(http.StatusConflict, "/uploads", map[string]any{"path": f.dir + "/a.html", "size": 1})
	assert.Equal(t, "ERR_CODE_FILE_EXISTS", e["code"])
	f.post(http.StatusBadRequest, "/uploads", map[string]any{"path": f.dir + "/b"})

	// The names of a device can be anything.
	require.NoError(t, os.WriteFile(f.dir+"/x\xff\"\r\nSet-Cookie: a=b.html", []byte("hi"), 0o600))
	list := f.post(http.StatusOK, "/list", map[string]any{"path": f.dir})
	assert.Len(t, list["entries"], 3)
	raw := f.request("tunnels", http.MethodPost, "/list", f.token, strings.NewReader(`{"path":"`+f.dir+`"}`))
	b, _ := io.ReadAll(raw.Body)
	assert.Contains(t, string(b), `x\udcff\"\r\nSet-Cookie`)
	p := f.request("tunnels", http.MethodPost, "/downloads", f.token, strings.NewReader(`{"path":"`+f.dir+`/x\udcff\"\r\nSet-Cookie: a=b.html"}`))
	odd := f.answer(http.StatusOK, p)["id"].(string)

	for ticket, want := range map[string][2]string{
		odd:                         {"hi", `attachment; filename="x__Set-Cookie: a=b.html"; filename*=UTF-8''x_%22Set-Cookie%3A%20a%3Db.html`},
		f.prepareDownload("a.html"): {content, `attachment; filename="a.html"; filename*=UTF-8''a.html`},
	} {
		// as a browser does: no sign-in, and it takes compressed answers
		req, _ := http.NewRequest(http.MethodGet, f.server.URL+"/api/v1/remote-sessions/"+f.id+"/files/downloads/"+ticket, nil)
		req.Header.Set("Accept-Encoding", "gzip, deflate")
		res, err := http.DefaultClient.Do(req)
		require.NoError(t, err)
		b, err := io.ReadAll(res.Body)
		res.Body.Close()
		require.NoError(t, err)
		assert.Equal(t, http.StatusOK, res.StatusCode)
		assert.Equal(t, want[0], string(b))
		assert.Equal(t, want[1], res.Header.Get("Content-Disposition"))
		assert.EqualValues(t, len(want[0]), res.ContentLength)
		assert.Equal(t, "application/octet-stream", res.Header.Get("Content-Type"))
		assert.Equal(t, "nosniff", res.Header.Get("X-Content-Type-Options"))
		assert.Equal(t, "no-store", res.Header.Get("Cache-Control"))
		assert.Contains(t, res.Header.Get("Content-Security-Policy"), "sandbox")
		assert.Empty(t, res.Header.Get("Content-Encoding"))
		assert.Empty(t, res.Header.Get("Set-Cookie"))
		f.answer(http.StatusNotFound, f.request("", http.MethodGet, "/downloads/"+ticket, "", nil))
	}

	f.post(http.StatusNoContent, "/rename", map[string]any{"from": f.dir + "/a.html", "to": f.dir + "/sub/b.html"})
	f.post(http.StatusConflict, "/delete", path("sub"))
	f.post(http.StatusNoContent, "/delete", path("sub/b.html"))
	f.post(http.StatusNotFound, "/delete", path("sub/b.html"))
	f.post(http.StatusNoContent, "/delete", path("sub"))

	audit := f.audit()
	require.Len(t, audit, 7)
	assert.Equal(t, `create {"path":"/sub","kind":"folder"} `, audit[0])
	assert.Equal(t, `upload {"path":"/a.html","size":500000} {"complete":true,"bytes":500000}`, audit[1])
	assert.Contains(t, audit[2]+audit[3], `download {"path":"/a.html","size":500000} {"complete":true,"bytes":500000}`)
	assert.Contains(t, audit[2]+audit[3], `download {"path":"/x\\xff\"\r\nSet-Cookie: a=b.html","size":2} {"complete":true,"bytes":2}`)
	assert.Equal(t, `rename {"path":"/a.html","to":"/sub/b.html","kind":"file","size":500000} `, audit[4])
	assert.Equal(t, `delete {"path":"/sub/b.html","kind":"file","size":500000} `, audit[5])
	assert.Equal(t, `delete {"path":"/sub","kind":"folder","size":0} `, audit[6])
	assert.NotContains(t, strings.Join(audit, ""), "alert")
	log, err := os.ReadFile(f.log)
	require.NoError(t, err)
	for _, secret := range []string{f.token, "alert(1)"} {
		assert.NotContains(t, string(log), secret)
	}
}

// Nobody but the page with the terminal gets at the files, and all refusals look the same.
func TestSessionFilesAccess(t *testing.T) {
	f := newFilesAPI(t)
	require.NoError(t, os.WriteFile(f.dir+"/a", []byte("x"), 0o600))
	body := func() io.Reader { return strings.NewReader(`{"path":"` + f.dir + `/a"}`) }
	gone := func(res *http.Response) {
		t.Helper()
		e := f.answer(http.StatusNotFound, res)
		assert.Equal(t, remotesession.CodeSessionGone, e["code"])
		assert.Equal(t, remotesession.ErrNoSession.Message, e["title"])
	}
	for _, path := range []string{"/list", "/folders", "/rename", "/delete", "/uploads", "/downloads"} {
		f.answer(http.StatusUnauthorized, f.request("", http.MethodPost, path, f.token, body()))
		f.answer(http.StatusForbidden, f.request("vault", http.MethodPost, path, f.token, body()))
		gone(f.request("vault-tunnels", http.MethodPost, path, f.token, body())) // may open terminals, but isn't the one
		gone(f.request("root", http.MethodPost, path, f.token, body()))
		gone(f.request("tunnels", http.MethodPost, path, "", body())) // another sign-in of the same user
		gone(f.request("tunnels", http.MethodPost, path, f.token+"x", body()))
	}
	id := f.id
	f.id = "AAAAAAAAAAAAAAAAAAAAAA"
	gone(f.request("tunnels", http.MethodPost, "/list", f.token, body()))
	gone(f.request("", http.MethodGet, "/downloads/x", "", nil))
	f.id = id

	upload := f.prepareUpload("new", 1)
	f.answer(http.StatusUnauthorized, f.request("", http.MethodPut, "/uploads/"+upload, f.token, strings.NewReader("x")))
	gone(f.request("root", http.MethodPut, "/uploads/"+upload, f.token, strings.NewReader("x")))
	gone(f.request("root", http.MethodGet, "/uploads/"+upload, f.token, nil))
	f.answer(http.StatusNotFound, f.request("", http.MethodGet, "/downloads/"+upload, "", nil))
	// A ticket belongs to one session.
	ticket, first := f.prepareDownload("a"), f.id
	f.open()
	f.answer(http.StatusNotFound, f.request("", http.MethodGet, "/downloads/"+ticket, "", nil))
	f.answer(http.StatusNotFound, f.request("tunnels", http.MethodPut, "/uploads/"+upload, f.token, strings.NewReader("x")))
	f.id = first
	assert.Equal(t, http.StatusOK, f.request("", http.MethodGet, "/downloads/"+ticket, "", nil).StatusCode)

	var created struct {
		Token string `json:"token"`
	}
	require.NoError(t, json.Unmarshal(f.ok(http.StatusOK, "tunnels", http.MethodPost, "/me/tokens",
		map[string]any{"scope": authorization.APITokenRead, "name": "reader"}), &created))
	res := f.request("tunnels:"+created.Token, http.MethodPost, "/list", f.token, body())
	assert.GreaterOrEqual(t, res.StatusCode, 400)
}

// stuckBody is an upload that stops in the middle.
type stuckBody struct {
	first io.Reader
	stuck chan struct{}
}

func (b *stuckBody) Read(p []byte) (int, error) {
	if n, _ := b.first.Read(p); n > 0 {
		return n, nil
	}
	<-b.stuck
	return 0, io.ErrUnexpectedEOF
}

func TestTransfersEndWithAccess(t *testing.T) {
	t.Run("lost permission", func(t *testing.T) {
		f := newFilesAPI(t)
		require.NoError(t, os.WriteFile(f.dir+"/large", make([]byte, 64<<20), 0o600))
		body := &stuckBody{strings.NewReader(strings.Repeat("x", 100_000)), make(chan struct{})}
		defer close(body.stuck)
		id := f.prepareUpload("up", 1<<30)
		uploaded := make(chan struct{})
		go func() {
			defer close(uploaded)
			req, _ := http.NewRequestWithContext(context.Background(), http.MethodPut, f.server.URL+"/api/v1/remote-sessions/"+f.id+"/files/uploads/"+id, body)
			req.SetBasicAuth("tunnels", userPassword)
			req.ContentLength = 1 << 30
			if res, err := http.DefaultClient.Do(req); err == nil {
				res.Body.Close()
				assert.Equal(t, http.StatusConflict, res.StatusCode)
			}
		}()
		res := f.request("", http.MethodGet, "/downloads/"+f.prepareDownload("large"), "", nil) // not read
		require.Equal(t, http.StatusOK, res.StatusCode)
		require.Eventually(t, func() bool { l, _ := os.ReadDir(f.dir); return len(l) == 2 }, 10*time.Second, 10*time.Millisecond)

		f.users.mu.Lock()
		f.users.permissions["tunnels"] = []string{users.PermissionVault}
		f.users.mu.Unlock()
		start := time.Now()
		f.page.next("", "exit")
		require.Less(t, time.Since(start), 10*time.Second)
		select {
		case <-uploaded:
		case <-time.After(5 * time.Second):
			t.Fatal("the upload goes on")
		}
		n, err := io.Copy(io.Discard, res.Body)
		assert.Error(t, err)
		assert.Less(t, n, int64(64<<20))
		require.Eventually(t, func() bool { return len(f.audit()) == 2 }, 5*time.Second, 10*time.Millisecond)
		for _, e := range f.audit() {
			assert.Contains(t, e, `"complete":false`)
			assert.Contains(t, e, `"error":"The terminal session has ended."`)
		}
	})
	t.Run("server stops", func(t *testing.T) {
		f := newFilesAPI(t)
		require.NoError(t, os.WriteFile(f.dir+"/large", make([]byte, 64<<20), 0o600))
		res := f.request("", http.MethodGet, "/downloads/"+f.prepareDownload("large"), "", nil)
		start := time.Now()
		f.al.CloseRemoteSessions()
		assert.Less(t, time.Since(start), 4*time.Second)
		_, err := io.Copy(io.Discard, res.Body)
		assert.Error(t, err)
		assert.Len(t, f.audit(), 1, "saved before the audit log closes")
	})
}

// An answer without a size that ends too early must not look complete.
func TestDownloadWithoutSizeThatBreaks(t *testing.T) {
	w := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		rc := http.NewResponseController(w)
		_, _ = w.Write(make([]byte, 100_000))
		_ = rc.SetWriteDeadline(past)
	}))
	defer w.Close()
	res, err := http.Get(w.URL)
	require.NoError(t, err)
	defer res.Body.Close()
	_, err = io.Copy(io.Discard, res.Body)
	assert.Error(t, err)
}

func TestLargeSessionFile(t *testing.T) {
	f := newFilesAPI(t)
	const size = 100 << 20
	id := f.prepareUpload("large", size)
	req, _ := http.NewRequest(http.MethodPut, f.server.URL+"/api/v1/remote-sessions/"+f.id+"/files/uploads/"+id, io.LimitReader(zeros{}, size))
	req.SetBasicAuth("tunnels", userPassword)
	req.ContentLength = size
	res, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	f.answer(http.StatusNoContent, res)
	res = f.request("", http.MethodGet, "/downloads/"+f.prepareDownload("large"), "", nil)
	n, err := io.Copy(io.Discard, res.Body)
	require.NoError(t, err)
	assert.EqualValues(t, size, n)
	assert.Equal(t, strconv.Itoa(size), res.Header.Get("Content-Length"))
	f.page.typed("still quick")
	f.page.next("still quick")
}

type zeros struct{}

func (zeros) Read(p []byte) (int, error) { clear(p); return len(p), nil }

// anonymousElsewhere is a server with several organizations: without a sign-in, a request isn't of the user's.
type anonymousElsewhere struct{}

func (anonymousElsewhere) Resolve(r *http.Request) (tenant.ID, error) {
	if r.Header.Get("Authorization") == "" && !strings.Contains(r.URL.Path, "/ws/") {
		return "elsewhere", nil
	}
	return tenant.Default, nil
}

type usageRecords struct {
	mu  sync.Mutex
	out map[tenant.ID]int64
}

func (u *usageRecords) WriteUsage(_ context.Context, records []metering.Record) error {
	u.mu.Lock()
	defer u.mu.Unlock()
	for _, r := range records {
		for _, d := range r.Deltas {
			if d.Metric == metering.APIBytesOut {
				u.out[r.Tenant] += d.Value
			}
		}
	}
	return nil
}

// The address of a download is all the browser has. It must lead to the organization of the session.
func TestDownloadInAnOrganization(t *testing.T) {
	usage := &usageRecords{out: map[tenant.ID]int64{}}
	meter := metering.New(metering.Options{Node: "n", Writer: usage})
	f := newFilesAPIWith(t, func(al *APIListener) {
		al.tenantResolver = anonymousElsewhere{}
		al.meter = meter
	})
	content := strings.Repeat("x", 300_000)
	require.NoError(t, os.WriteFile(f.dir+"/f", []byte(content), 0o600))
	ticket := f.prepareDownload("f")
	require.NoError(t, meter.Flush(t.Context()))
	before := usage.out[tenant.Default]

	res := f.request("", http.MethodGet, "/downloads/"+ticket, "", nil)
	b, err := io.ReadAll(res.Body)
	require.NoError(t, err)
	require.Equal(t, http.StatusOK, res.StatusCode, "%.200s", b)
	assert.Equal(t, content, string(b))
	f.answer(http.StatusNotFound, f.request("", http.MethodGet, "/downloads/"+ticket, "", nil))

	require.Eventually(t, func() bool {
		_ = meter.Flush(t.Context())
		usage.mu.Lock()
		defer usage.mu.Unlock()
		return usage.out[tenant.Default]-before >= int64(len(content))
	}, 5*time.Second, 20*time.Millisecond, "the traffic is the session's organization's")
	usage.mu.Lock()
	defer usage.mu.Unlock()
	assert.Less(t, usage.out["elsewhere"], int64(1000))
}
