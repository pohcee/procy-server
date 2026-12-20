package testbox

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"testing"
)

// Arch is the architecture name of the client archives for this machine (uname -m of the box).
func Arch() string {
	switch runtime.GOARCH {
	case "amd64":
		return "x86_64"
	case "386":
		return "i386"
	}
	return runtime.GOARCH
}

// FakeClient returns a static Linux binary standing in for the rport binary (see fakeclient). It answers
// --version and --service, and when run it behaves by mode: "good" logs a connection to its log_file (from
// the config given with -c) and keeps running, "noconnect" keeps running without connecting, "nostart"
// exits at once. A real binary, because the scripts look for it with pidof.
func FakeClient(t testing.TB, version, mode string) []byte {
	t.Helper()
	fakeMu.Lock()
	defer fakeMu.Unlock()
	key := version + "/" + mode
	if b, ok := fakeCache[key]; ok {
		return b
	}
	out := filepath.Join(t.TempDir(), "rport")
	cmd := exec.Command("go", "build", "-trimpath", "-o", out,
		"-ldflags", "-s -w -X main.version="+version+" -X main.mode="+mode,
		"github.com/pohcee/procy-server/server/pairing/testbox/fakeclient")
	cmd.Env = append(os.Environ(), "CGO_ENABLED=0", "GOOS=linux")
	if b, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("testbox: building the fake client: %v\n%s", err, b)
	}
	b, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	fakeCache[key] = b
	return b
}

var (
	fakeMu    sync.Mutex
	fakeCache = map[string][]byte{}
)

// FakeProcy is a shell script standing in for the procy program.
func FakeProcy(version string) []byte {
	return []byte(fmt.Sprintf("#!/bin/sh\n# fake procy %s\n[ \"$1\" = version ] && echo %s\nexit 0\n", version, version))
}

// File is one member of an archive.
type File struct {
	Name    string
	Content []byte
	Mode    int64
}

// TarGz builds a tar.gz with the files in the given order.
func TarGz(files ...File) []byte {
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for _, f := range files {
		mode := f.Mode
		if mode == 0 {
			mode = 0o644
		}
		_ = tw.WriteHeader(&tar.Header{Name: f.Name, Mode: mode, Size: int64(len(f.Content)), Typeflag: tar.TypeReg})
		_, _ = tw.Write(f.Content)
	}
	_ = tw.Close()
	_ = gz.Close()
	return buf.Bytes()
}

// ExampleConf returns rport.example.conf of this repository.
func ExampleConf(t testing.TB) []byte {
	t.Helper()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	for {
		b, err := os.ReadFile(filepath.Join(dir, "rport.example.conf"))
		if err == nil {
			return b
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatal("testbox: rport.example.conf not found")
		}
		dir = parent
	}
}

// ClientArchive is a client archive as the releases make it: rport, rport.example.conf, and procy and
// VERSIONS when procyVersion isn't "".
func ClientArchive(t testing.TB, version, mode, procyVersion string) []byte {
	t.Helper()
	files := []File{
		{Name: "rport", Content: FakeClient(t, version, mode), Mode: 0o755},
	}
	if procyVersion != "" {
		files = append(files, File{Name: "procy", Content: FakeProcy(procyVersion), Mode: 0o755})
	}
	files = append(files,
		File{Name: "rport.example.conf", Content: ExampleConf(t)},
		File{Name: "LICENSE", Content: []byte("license\n")},
	)
	if procyVersion != "" {
		files = append(files, File{Name: "LICENSES/procy/THIRD-PARTY.txt", Content: []byte("third party\n")})
		files = append(files, File{Name: "VERSIONS", Content: []byte(fmt.Sprintf("rport %s\nprocy %s\n", version, procyVersion))})
	}
	return TarGz(files...)
}

// Downloads is a downloads site as the client packages are published: <base>/rport/<channel>/ with the
// archives, SHA256SUMS and VERSION. Handler serves it; Mux can be given more routes.
type Downloads struct {
	t   testing.TB
	dir string
	Mux *http.ServeMux
	srv *httptest.Server
}

// NewDownloads starts a server on 127.0.0.1 (reachable from boxes). Its downloads base is URL()+"/downloads".
func NewDownloads(t testing.TB) *Downloads {
	t.Helper()
	d := &Downloads{t: t, dir: t.TempDir(), Mux: http.NewServeMux()}
	d.Mux.Handle("/downloads/", http.StripPrefix("/downloads/", http.FileServer(http.Dir(d.dir))))
	d.Mux.HandleFunc("/", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("ok\n")) })
	d.srv = httptest.NewServer(d.Mux)
	t.Cleanup(d.srv.Close)
	return d
}

// URL is the server's base URL.
func (d *Downloads) URL() string { return d.srv.URL }

// Base is the downloads base for the scripts (RPORT_DOWNLOAD_BASE).
func (d *Downloads) Base() string { return d.srv.URL + "/downloads" }

// Publish puts files into rport/<channel>/ with VERSION and SHA256SUMS over all of them, as
// publish-client-packages.sh does. It replaces what was there.
func (d *Downloads) Publish(channel, version string, files map[string][]byte) {
	d.t.Helper()
	dir := filepath.Join(d.dir, "rport", channel)
	_ = os.RemoveAll(dir)
	if err := os.MkdirAll(dir, 0o755); err != nil { //nolint:gosec // served
		d.t.Fatal(err)
	}
	names := make([]string, 0, len(files))
	for name := range files {
		names = append(names, name)
	}
	sort.Strings(names)
	var sums strings.Builder
	for _, name := range names {
		if err := os.WriteFile(filepath.Join(dir, name), files[name], 0o644); err != nil { //nolint:gosec // served
			d.t.Fatal(err)
		}
		fmt.Fprintf(&sums, "%s  %s\n", SHA256(files[name]), name)
	}
	if err := os.WriteFile(filepath.Join(dir, "SHA256SUMS"), []byte(sums.String()), 0o644); err != nil { //nolint:gosec // served
		d.t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "VERSION"), []byte(version+"\n"), 0o644); err != nil { //nolint:gosec // served
		d.t.Fatal(err)
	}
}

// Put serves a file at <base>/<path>.
func (d *Downloads) Put(path string, content []byte) {
	d.t.Helper()
	p := filepath.Join(d.dir, filepath.FromSlash(path))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil { //nolint:gosec // served
		d.t.Fatal(err)
	}
	if err := os.WriteFile(p, content, 0o644); err != nil { //nolint:gosec // served
		d.t.Fatal(err)
	}
}

// SHA256 is the hex checksum of b.
func SHA256(b []byte) string {
	s := sha256.Sum256(b)
	return hex.EncodeToString(s[:])
}
