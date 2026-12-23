package chserver

import (
	"bytes"
	"compress/gzip"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/server/chconfig"
)

// uiPagePaths returns a path for each page of the UI's pages directory (Nuxt file routing): [param] becomes a sample
// value, index is its folder.
func uiPagePaths(t *testing.T, pages string) []string {
	t.Helper()
	param := regexp.MustCompile(`\[\.*[^\]]+\]`)
	var paths []string
	require.NoError(t, filepath.WalkDir(pages, func(path string, d fs.DirEntry, err error) error { //nolint:gosec // G703: a folder the test was given
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".vue") {
			return err
		}
		rel, err := filepath.Rel(pages, strings.TrimSuffix(path, ".vue"))
		if err != nil {
			return err
		}
		rel = strings.TrimSuffix(strings.TrimSuffix(filepath.ToSlash(rel), "index"), "/")
		paths = append(paths, "/"+param.ReplaceAllString(rel, "x1y2z3"))
		return nil
	}))
	sort.Strings(paths)
	return paths
}

// get answers GET path from a server whose docroot is dir, following the file server's redirects to a folder.
func getPage(t *testing.T, al *APIListener, path string) *httptest.ResponseRecorder {
	t.Helper()
	for range 3 {
		w := httptest.NewRecorder()
		al.router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
		if w.Code != http.StatusMovedPermanently {
			return w
		}
		to, err := url.Parse(w.Header().Get("Location"))
		require.NoError(t, err)
		path = (&url.URL{Path: path}).ResolveReference(to).Path
	}
	t.Fatalf("%s: too many redirects", path)
	return nil
}

// Every page with a parameter, whose HTML can't be generated ahead, is served the UI's index.html on a reload or from a
// link. The list is the UI's pages/** that have one (see TestEveryUIPageIsServed for the check against the UI itself).
func TestPagesWithAParameterServeTheUI(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "index.html"), []byte("the ui"), 0o600))
	al := newRouteSnapshotListener(&chconfig.Config{API: chconfig.APIConfig{MaxRequestBytes: 1024 * 1024, DocRoot: dir}})
	al.initRouter()
	for _, path := range []string{
		"/access-requests/x1y2z3", "/connect/x1y2z3", "/dashboard/x1y2z3", "/operator/organizations/x1y2z3",
		"/operator/servers/x1y2z3", "/recordings/x1y2z3", "/tunnels/x1y2z3",
	} {
		w := getPage(t, al, path)
		assert.Equal(t, http.StatusOK, w.Code, path)
		assert.Equal(t, "the ui", w.Body.String(), path)
	}
}

// With a built UI as the docroot (PROCY_UI_DOCROOT, e.g. procy-ui's .output/public after `nuxt generate`) and its
// pages (PROCY_UI_PAGES, procy-ui's pages folder), every page loads on a reload or from a link.
func TestEveryUIPageIsServed(t *testing.T) {
	docRoot, pages := os.Getenv("PROCY_UI_DOCROOT"), os.Getenv("PROCY_UI_PAGES")
	if docRoot == "" || pages == "" {
		t.Skip("set PROCY_UI_DOCROOT and PROCY_UI_PAGES to check a built UI")
	}
	index, err := os.ReadFile(filepath.Join(docRoot, "index.html")) //nolint:gosec // G703: a folder the test was given
	require.NoError(t, err)
	al := newRouteSnapshotListener(&chconfig.Config{API: chconfig.APIConfig{MaxRequestBytes: 1024 * 1024, DocRoot: docRoot}})
	al.initRouter()
	paths := uiPagePaths(t, pages)
	require.NotEmpty(t, paths)
	for _, path := range paths {
		w := getPage(t, al, path)
		if assert.Equal(t, http.StatusOK, w.Code, path) {
			assert.Contains(t, w.Body.String(), "<div id=\"__nuxt\"", path)
		}
	}
	t.Logf("%d pages, index.html %d bytes", len(paths), len(index))
}

// A path the UI doesn't have answers a 404 that the browser can read: compressed only with its Content-Encoding.
func TestNotFoundIsReadable(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "index.html"), []byte("the ui"), 0o600))
	al := newRouteSnapshotListener(&chconfig.Config{API: chconfig.APIConfig{MaxRequestBytes: 1024 * 1024, DocRoot: dir}})
	al.initRouter()
	for _, path := range []string{"/nonexistent/x", "/no-such-page", "/recordings/x1y2z3"} {
		for _, gz := range []bool{false, true} {
			req := httptest.NewRequest(http.MethodGet, path, nil)
			if gz {
				req.Header.Set("Accept-Encoding", "gzip")
			}
			w := httptest.NewRecorder()
			al.router.ServeHTTP(w, req)
			body := w.Body.Bytes()
			if w.Header().Get("Content-Encoding") == "gzip" {
				r, err := gzip.NewReader(bytes.NewReader(body))
				require.NoError(t, err, path)
				body, err = io.ReadAll(r)
				require.NoError(t, err, path)
			}
			if path == "/recordings/x1y2z3" {
				assert.Equal(t, "the ui", string(body), "%s gzip=%v", path, gz)
				continue
			}
			assert.Equal(t, http.StatusNotFound, w.Code, path)
			assert.Equal(t, "404 page not found\n", string(body), "%s gzip=%v", path, gz)
		}
	}
}
