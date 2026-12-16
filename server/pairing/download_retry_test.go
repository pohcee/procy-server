package pairing

import (
	"crypto/sha256"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/server/library"
)

// flakyServer answers each path with its planned faults first and properly after that. Faults: "drop" closes
// the connection without an answer, "short" closes it in the middle of the body, "cut" too, without having announced
// the length (chunked), a number is an HTTP status.
type flakyServer struct {
	*httptest.Server
	mu     sync.Mutex
	files  map[string]string
	faults map[string][]string
	hits   map[string]int
}

func newFlakyServer(t *testing.T, files map[string]string, faults map[string][]string) *flakyServer {
	f := &flakyServer{files: files, faults: faults, hits: map[string]int{}}
	f.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		n, fault := f.hits[r.URL.Path], ""
		f.hits[r.URL.Path]++
		if plan := f.faults[r.URL.Path]; n < len(plan) {
			fault = plan[n]
		}
		body, found := f.files[r.URL.Path]
		f.mu.Unlock()
		if code, err := strconv.Atoi(fault); err == nil {
			http.Error(w, "echo this is an error page", code)
			return
		}
		switch {
		case fault == "drop":
			panic(http.ErrAbortHandler)
		case !found:
			http.NotFound(w, r)
		case fault == "short":
			w.Header().Set("Content-Length", strconv.Itoa(len(body)))
			_, _ = w.Write([]byte(body[:len(body)/2]))
			_ = http.NewResponseController(w).Flush()
			panic(http.ErrAbortHandler)
		case fault == "cut":
			_, _ = w.Write([]byte(body[:len(body)/2]))
			_ = http.NewResponseController(w).Flush()
			panic(http.ErrAbortHandler)
		default:
			_, _ = w.Write([]byte(body))
		}
	}))
	t.Cleanup(f.Close)
	return f
}

// runShell runs script with a sleep that only notes the pauses; it returns the output, the pauses and the error.
func runShell(t *testing.T, script string, env ...string) (string, []string, error) {
	t.Helper()
	sh, err := exec.LookPath("sh")
	if err != nil {
		t.Skip("no sh")
	}
	if _, err := exec.LookPath("curl"); err != nil {
		t.Skip("no curl")
	}
	dir := t.TempDir()
	path, pauses, tmp := filepath.Join(dir, "script.sh"), filepath.Join(dir, "pauses"), filepath.Join(dir, "tmp")
	require.NoError(t, os.Mkdir(tmp, 0700))
	require.NoError(t, os.WriteFile(path, []byte(script), 0600))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "sleep"), []byte("#!/bin/sh\necho \"$1\" >>"+pauses+"\n"), 0700)) //nolint:gosec // G306: must be executable
	cmd := exec.Command(sh, path)
	cmd.Env = append(os.Environ(), append([]string{"PATH=" + dir + ":" + os.Getenv("PATH"), "TMPDIR=" + tmp}, env...)...)
	out, runErr := cmd.CombinedOutput()
	left, err := os.ReadDir(tmp)
	require.NoError(t, err)
	assert.Empty(t, left, "temporary files are removed")
	noted, _ := os.ReadFile(pauses)
	return string(out), strings.Fields(string(noted)), runErr
}

// runFunctions runs shell code after functions.sh.
func runFunctions(t *testing.T, code string, env ...string) (string, []string, error) {
	t.Helper()
	return runShell(t, string(mustRead("templates/linux/functions.sh"))+"\nRELEASE=stable\n"+code+"\n", env...)
}

func TestDownloadTriesAgain(t *testing.T) {
	want := strings.Repeat("the whole file\n", 1000)
	for _, fault := range []string{"drop", "short", "cut", "408", "500", "502", "503", "504"} {
		t.Run(fault, func(t *testing.T) {
			srv := newFlakyServer(t, map[string]string{"/f": want}, map[string][]string{"/f": {fault, fault}})
			file := filepath.Join(t.TempDir(), "f")
			out, pauses, err := runFunctions(t, `download "$URL" "$FILE"`, "URL="+srv.URL+"/f", "FILE="+file)
			require.NoError(t, err, out)
			assert.Equal(t, 3, srv.hits["/f"])
			got, err := os.ReadFile(file)
			require.NoError(t, err)
			assert.Equal(t, want, string(got), "nothing of the failed tries is left in the file")
			assert.Contains(t, out, "trying again in")
			require.Len(t, pauses, 2)
			for i, max := range []float64{2, 4} {
				p, err := strconv.ParseFloat(pauses[i], 64)
				require.NoError(t, err)
				assert.GreaterOrEqual(t, p, max/2)
				assert.LessOrEqual(t, p, max)
			}
		})
	}
}

func TestDownloadFailsAtOnceWhenTryingAgainIsNoUse(t *testing.T) {
	for _, code := range []string{"401", "403", "404", "423", "429"} {
		t.Run(code, func(t *testing.T) {
			srv := newFlakyServer(t, map[string]string{"/f": "x"}, map[string][]string{"/f": {code}})
			file := filepath.Join(t.TempDir(), "f")
			out, pauses, err := runFunctions(t, `download "$URL" "$FILE" || { echo "code=$DOWNLOAD_HTTP_CODE error=$DOWNLOAD_ERROR"; exit 3; }`,
				"URL="+srv.URL+"/f", "FILE="+file)
			require.Error(t, err)
			assert.Empty(t, pauses)
			assert.Equal(t, 1, srv.hits["/f"])
			assert.Contains(t, out, "code="+code)
			assert.Contains(t, out, "returned error: "+code)
			assert.NoFileExists(t, file)
		})
	}
	t.Run("certificate", func(t *testing.T) {
		srv := httptest.NewTLSServer(http.NotFoundHandler())
		defer srv.Close()
		out, pauses, err := runFunctions(t, `download "$URL" "$TMPDIR/f" || { echo "$DOWNLOAD_ERROR"; exit 3; }`, "URL="+srv.URL)
		require.Error(t, err)
		assert.Empty(t, pauses)
		assert.Contains(t, out, "(60)")
	})
}

// The time for failed tries is for the whole run, so several failing downloads don't add up.
func TestDownloadGivesUpWithinItsTime(t *testing.T) {
	out, pauses, err := runFunctions(t, `download http://127.0.0.1:1/f "$TMPDIR/f" || echo "first: $DOWNLOAD_ERROR"
download http://127.0.0.1:1/f "$TMPDIR/f" || { echo "second: $DOWNLOAD_ERROR"; exit 3; }`, "DOWNLOAD_RETRY_SECS=20")
	require.Error(t, err)
	assert.Contains(t, out, "first: curl: (7)")
	assert.Contains(t, out, "second: curl: (7)")
	assert.Len(t, pauses, 4, "2, 4 and 8 seconds, then 2 for the second download; 4 more would reach the limit")
}

func TestVerifyDownload(t *testing.T) {
	const sums = "/rport/stable/SHA256SUMS"
	good := fmt.Sprintf("%x  pkg.tar.gz\n", sha256.Sum256([]byte("package")))
	for name, tc := range map[string]struct {
		sums     map[string]string
		faults   []string
		hits     int
		ok       bool
		contains string
	}{
		"good":          {sums: map[string]string{sums: good}, hits: 1, ok: true, contains: "Checksum of pkg.tar.gz verified"},
		"after faults":  {sums: map[string]string{sums: good}, faults: []string{"drop", "503", "short"}, hits: 4, ok: true, contains: "verified"},
		"mismatch":      {sums: map[string]string{sums: strings.Repeat("0", 64) + "  pkg.tar.gz\n"}, hits: 1, contains: "Checksum mismatch for pkg.tar.gz"},
		"not listed":    {sums: map[string]string{sums: strings.Repeat("0", 64) + "  other.tar.gz\n"}, hits: 1, contains: "No checksum published for pkg.tar.gz."},
		"no sums":       {hits: 1, contains: "No checksum published for pkg.tar.gz: there is no "},
		"not reachable": {faults: []string{"503", "503", "503", "503", "503", "503", "503", "503", "503"}, hits: 4, contains: "Could not fetch "},
	} {
		t.Run(name, func(t *testing.T) {
			srv := newFlakyServer(t, tc.sums, map[string][]string{sums: tc.faults})
			pkg := filepath.Join(t.TempDir(), "pkg")
			require.NoError(t, os.WriteFile(pkg, []byte("package"), 0600))
			out, _, err := runFunctions(t, `if verify_rport_download "$PKG" pkg.tar.gz; then echo GOOD; else rm -f "$TMPDIR"/*; exit 3; fi`,
				"RPORT_DOWNLOAD_BASE="+srv.URL, "PKG="+pkg, "DOWNLOAD_RETRY_SECS=30")
			assert.Equal(t, tc.ok, err == nil, out)
			assert.Equal(t, tc.ok, strings.Contains(out, "GOOD"), out)
			assert.Contains(t, out, tc.contains)
			assert.Equal(t, tc.hits, srv.hits[sums])
		})
	}
}

// The scripts of the built-in entries that fetch the update script.
func TestBuiltinsFetchTheUpdateScriptAgain(t *testing.T) {
	entries, err := library.Builtins()
	require.NoError(t, err)
	args := map[string]string{"client-update": "-n -m", "server-switch": "-S"}
	for _, e := range entries {
		want, uses := args[e.Key]
		if !uses {
			continue
		}
		for name, tc := range map[string]struct {
			files  map[string]string
			faults []string
			hits   int
			exit   int
			out    string
		}{
			"good":         {files: map[string]string{"/pairing/update": "echo \"args: $*\"\nexit 4\n"}, hits: 1, exit: 4, out: "args: " + want + "\n"},
			"after faults": {files: map[string]string{"/pairing/update": "echo \"args: $*\"\n"}, faults: []string{"drop", "503", "short"}, hits: 4, out: "args: " + want + "\n"},
			"missing":      {hits: 1, exit: 22, out: "returned error: 404"},
			"limited":      {faults: []string{"429"}, hits: 1, exit: 22, out: "returned error: 429"},
		} {
			t.Run(e.Key+" "+name, func(t *testing.T) {
				srv := newFlakyServer(t, tc.files, map[string][]string{"/pairing/update": tc.faults})
				code := strings.ReplaceAll(e.Content.Implementations[library.OSLinux].Code, "{{server_url}}", srv.URL)
				out, _, err := runShell(t, code)
				exit := 0
				if err != nil {
					ee := &exec.ExitError{}
					require.ErrorAs(t, err, &ee)
					exit = ee.ExitCode()
				}
				assert.Equal(t, tc.exit, exit, out)
				assert.Contains(t, out, tc.out)
				assert.Equal(t, tc.hits, srv.hits["/pairing/update"])
				assert.NotContains(t, out, "this is an error page")
			})
		}
	}
}

// The command from the web interface must not run an error page, nor a broken download.
func TestInstallCommandRunsOnlyACompleteDownload(t *testing.T) {
	for _, fault := range []string{"", "404", "503", "short"} {
		srv := newFlakyServer(t, map[string]string{"/x": "echo INSTALLED $*\n#" + strings.Repeat("-", 5000)}, map[string][]string{"/x": {fault}})
		_, _, r := newTestService(Options{PublicURL: srv.URL, AllowCodeReuse: true})
		resp := deposit(t, r, testDeposit)
		cmd := strings.Replace(resp.Installers.Linux, srv.URL+"/pairing/"+resp.PairingCode, srv.URL+"/x", 1)
		out, _, err := runShell(t, "cd "+t.TempDir()+"\necho 'echo STALE' >rport-installer.sh\nsudo() { \"$@\"; }\n"+cmd+" -x -s")
		if fault == "" {
			require.NoError(t, err, out)
			assert.Contains(t, out, "INSTALLED -x -s")
			continue
		}
		assert.Error(t, err, fault)
		assert.NotContains(t, out, "INSTALLED", fault)
		assert.NotContains(t, out, "STALE", fault)
		assert.NotContains(t, out, "this is an error page", fault)
	}
}
