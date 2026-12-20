//go:build one_program

// Package one_program is the compatibility job of the one-program step (Task I6): released clients,
// installed by the installer of their time, updated by this server's Client update; the new installer over
// old installs; old scripts with new archives. Each row runs in a container (testbox) against a real rportd
// built from this commit and a pairing service of this commit, which serves the downloads site too.
//
//	go test -tags one_program -v ./bdd/one_program/
//
// ONE_PROGRAM_DISTROS (default debian12; also ubuntu2404, rocky9, alpine) picks the containers.
// ONE_PROGRAM_OLDEST (default 0.9.14) is the oldest client still connected (the operator console knows it).
// Released clients are downloaded from GitHub and checked against the release's checksums.txt.
package one_program

import (
	"archive/tar"
	"bufio"
	"bytes"
	"compress/gzip"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gorilla/mux"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/server/pairing"
	"github.com/pohcee/procy-server/server/pairing/testbox"
	"github.com/pohcee/procy-server/share/logger"
)

const (
	clientAuthID = "client1"
	clientPass   = "one-program-pw"
	// the version of the client built from this commit
	newVersion = "0.99.0"
	procyNew   = "1.8.0"
)

func repoRoot(t testing.TB) string {
	t.Helper()
	dir, err := os.Getwd()
	require.NoError(t, err)
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		require.NotEqual(t, parent, dir, "no go.mod")
		dir = parent
	}
}

var (
	buildOnce sync.Map
	buildDirs sync.Map // the folders of goBuild, which TestMain removes
)

// goBuild builds a package of this repository once per test binary.
func goBuild(t testing.TB, pkg, ldflags string, env ...string) string {
	t.Helper()
	key := pkg + ldflags + strings.Join(env, " ")
	if p, ok := buildOnce.Load(key); ok {
		return p.(string)
	}
	dir, err := os.MkdirTemp("", "one-program-build")
	require.NoError(t, err)
	buildDirs.Store(dir, true)
	out := filepath.Join(dir, filepath.Base(pkg))
	if runtime.GOOS == "windows" && !strings.Contains(strings.Join(env, " "), "GOOS=") {
		out += ".exe" // Windows starts no program without it
	}
	cmd := exec.Command("go", "build", "-trimpath", "-ldflags", ldflags, "-o", out, "./"+pkg)
	cmd.Dir = repoRoot(t)
	cmd.Env = append(os.Environ(), env...)
	b, err := cmd.CombinedOutput()
	require.NoError(t, err, string(b))
	buildOnce.Store(key, out)
	return out
}

// newClientArchive is the client archive of this commit as the release builds it, with procy (a stand-in
// until the pinned procy is fetched by the release).
func newClientArchive(t testing.TB) []byte {
	t.Helper()
	const withProcy = true
	bin := goBuild(t, "cmd/rport", "-s -w -X github.com/pohcee/procy-server/share.BuildVersion="+newVersion, "CGO_ENABLED=0", "GOOS=linux")
	rport, err := os.ReadFile(bin)
	require.NoError(t, err)
	files := []testbox.File{{Name: "rport", Content: rport, Mode: 0o755}}
	if withProcy {
		files = append(files, testbox.File{Name: "procy", Content: testbox.FakeProcy(procyNew), Mode: 0o755})
	}
	files = append(files, testbox.File{Name: "rport.example.conf", Content: testbox.ExampleConf(t)}, testbox.File{Name: "LICENSE", Content: []byte("license\n")})
	if withProcy {
		files = append(files,
			testbox.File{Name: "LICENSES/procy/THIRD-PARTY.txt", Content: []byte("third party\n")},
			testbox.File{Name: "VERSIONS", Content: []byte("rport " + newVersion + "\nprocy " + procyNew + "\n")})
	}
	return testbox.TarGz(files...)
}

// brokenClientArchive is a new release whose client never connects (fault injection).
func brokenClientArchive(t testing.TB, version, procyVersion string) []byte {
	return testbox.ClientArchive(t, version, "noconnect", procyVersion)
}

// released downloads a released client archive (cached) and checks it against the release's checksums.
func released(t testing.TB, version string) []byte {
	t.Helper()
	return releasedAsset(t, version, fmt.Sprintf("rport_%s_linux_%s.tar.gz", version, testbox.Arch()))
}

// releasedAsset downloads a file of a release (cached) and checks it against the release's checksums.
func releasedAsset(t testing.TB, version, name string) []byte {
	t.Helper()
	repo := "pohcee/procy-server"
	if strings.HasPrefix(version, "0.9.") {
		repo = "openrport/openrport"
	}
	cache, err := os.UserCacheDir()
	if err != nil {
		cache = os.TempDir()
	}
	dir := filepath.Join(cache, "procy-one-program", repo, version)
	require.NoError(t, os.MkdirAll(dir, 0o755))
	get := func(file string) []byte {
		p := filepath.Join(dir, file)
		if b, err := os.ReadFile(p); err == nil {
			return b
		}
		url := fmt.Sprintf("https://github.com/%s/releases/download/%s/%s", repo, version, file)
		resp, err := http.Get(url) //nolint:gosec,noctx // a test download
		require.NoError(t, err)
		defer resp.Body.Close()
		require.Equal(t, http.StatusOK, resp.StatusCode, url)
		b, err := io.ReadAll(resp.Body)
		require.NoError(t, err)
		require.NoError(t, os.WriteFile(p, b, 0o644)) //nolint:gosec // a cache
		return b
	}
	sums := get("checksums.txt")
	archive := get(name)
	want := ""
	sc := bufio.NewScanner(bytes.NewReader(sums))
	for sc.Scan() {
		f := strings.Fields(sc.Text())
		if len(f) == 2 && strings.TrimPrefix(f[1], "*") == name {
			want = f[0]
		}
	}
	if want == "" {
		// packages aren't in checksums.txt: the release's own record of the asset's checksum
		want = assetDigest(t, repo, version, name)
	}
	require.NotEmpty(t, want, "a checksum of %s of %s", name, version)
	require.Equal(t, want, testbox.SHA256(archive), "checksum of %s", name)
	return archive
}

// archiveMember returns one file of a tar.gz.
func archiveMember(t testing.TB, archive []byte, name string) []byte {
	t.Helper()
	gz, err := gzip.NewReader(bytes.NewReader(archive))
	require.NoError(t, err)
	tr := tar.NewReader(gz)
	for {
		h, err := tr.Next()
		require.NoError(t, err, "%s in archive", name)
		if strings.TrimPrefix(h.Name, "./") == name {
			b, err := io.ReadAll(tr)
			require.NoError(t, err)
			return b
		}
	}
}

// server is rportd of this commit plus the pairing service of this commit, which also serves the
// downloads site.
type server struct {
	t           testing.TB
	dl          *testbox.Downloads
	connectURL  string
	fingerprint string
	pairing     *pairing.Service
	router      *mux.Router
	rportd      *exec.Cmd
	logPath     string
}

func freePort(t testing.TB) int {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port
}

func startServer(t testing.TB) *server {
	t.Helper()
	bin := goBuild(t, "cmd/rportd", "")
	data := t.TempDir()
	port := freePort(t)
	s := &server{t: t, connectURL: fmt.Sprintf("http://127.0.0.1:%d", port), logPath: filepath.Join(data, "rportd.log")}
	logFile, err := os.Create(s.logPath)
	require.NoError(t, err)
	s.rportd = exec.Command(bin, "--addr", fmt.Sprintf("127.0.0.1:%d", port), "--auth", clientAuthID+":"+clientPass,
		"--data-dir", data, "--log-level", "info")
	s.rportd.Stdout, s.rportd.Stderr = logFile, logFile
	require.NoError(t, s.rportd.Start())
	t.Cleanup(func() { _ = s.rportd.Process.Kill(); _, _ = s.rportd.Process.Wait(); _ = logFile.Close() })
	deadline := time.Now().Add(60 * time.Second)
	for time.Now().Before(deadline) {
		if b, err := os.ReadFile(filepath.Join(data, "rportd-fingerprint.txt")); err == nil && len(bytes.TrimSpace(b)) > 0 {
			s.fingerprint = strings.TrimSpace(string(b))
			break
		}
		time.Sleep(200 * time.Millisecond)
	}
	require.NotEmpty(t, s.fingerprint, "rportd started")

	s.dl = testbox.NewDownloads(t)
	s.pairing = pairing.NewService(pairing.Options{
		PublicURL: s.dl.URL(), DownloadsURL: s.dl.Base(), ConnectURLs: []string{s.connectURL}, AllowCodeReuse: true,
	}, logger.NewLogger("pairing", logger.LogOutput{File: os.Stderr}, logger.LogLevelError))
	s.router = mux.NewRouter()
	s.router.HandleFunc(pairing.PathPrefix, func(w http.ResponseWriter, r *http.Request) { s.pairing.HandleDeposit(w, r, "admin") }).Methods(http.MethodPost)
	s.router.HandleFunc(pairing.PathPrefix+"/update", s.pairing.HandleUpdate).Methods(http.MethodGet)
	s.router.HandleFunc(pairing.PathPrefix+"/{"+pairing.CodeVar+":[0-9A-Za-z]{1,64}}", s.pairing.HandleInstaller).Methods(http.MethodGet)
	s.dl.Mux.Handle("/pairing", s.router)
	s.dl.Mux.Handle("/pairing/", s.router)
	return s
}

// pairingCode deposits the client credentials and returns a code, as Devices → Add device does.
func (s *server) pairingCode() string {
	s.t.Helper()
	body, _ := json.Marshal(pairing.Deposit{ //nolint:gosec // G117: test credentials for the test server
		ConnectURL: s.connectURL, Fingerprint: s.fingerprint, ClientID: clientAuthID, Password: clientPass})
	req := httptest.NewRequest(http.MethodPost, pairing.PathPrefix, bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	s.router.ServeHTTP(rec, req)
	require.Equal(s.t, http.StatusOK, rec.Code, rec.Body.String())
	var resp pairing.Response
	require.NoError(s.t, json.Unmarshal(rec.Body.Bytes(), &resp))
	return resp.PairingCode
}

func (s *server) publish(version string, archive []byte) {
	s.dl.Publish("stable", version, map[string][]byte{"rport_linux_" + testbox.Arch() + ".tar.gz": archive})
}

// clientUpdateEntry is the Client update library entry as the server sends it to a device.
func (s *server) clientUpdateEntry() string {
	b, err := os.ReadFile(filepath.Join(repoRoot(s.t), "server", "library", "builtin", "client-update", "linux.sh"))
	require.NoError(s.t, err)
	return strings.ReplaceAll(string(b), "{{server_url}}", s.dl.URL())
}

// baseline returns a script of the server released before this step (server/pairing/testdata/baseline).
func (s *server) baseline(name string) string {
	b, err := os.ReadFile(filepath.Join(repoRoot(s.t), "server", "pairing", "testdata", "baseline", name))
	require.NoError(s.t, err)
	return strings.NewReplacer(
		"@@DOWNLOADS@@", s.dl.Base(), "@@PAIRING@@", s.dl.URL()+"/pairing", "@@CONNECT@@", s.connectURL,
		"@@FINGERPRINT@@", s.fingerprint, "@@CLIENTID@@", clientAuthID, "@@PASSWORD@@", clientPass,
	).Replace(string(b))
}

// device is a box with a client.
type device struct {
	t   testing.TB
	box *testbox.Box
	s   *server
}

const fast = "export HEALTH_TIMEOUT=60 STABLE_SECS=3 HANDOVER_DELAY=0 TERM=dumb\n"

func newDevice(t testing.TB, distro string, s *server) *device {
	t.Helper()
	return &device{t: t, box: testbox.Start(t, testbox.Image(t, distro)), s: s}
}

// installByLink runs the installer as the pairing link does: curl <server>/pairing/<code> | sh -s -- FLAGS,
// with an old curl's User-Agent.
func (d *device) installByLink(flags string) string {
	d.t.Helper()
	out, code := d.box.Run(fast + fmt.Sprintf("cd /root && curl -fsSL -A 'curl/7.29.0' %s/pairing/%s -o installer.sh && sh installer.sh %s",
		d.s.dl.URL(), d.s.pairingCode(), flags))
	require.Equal(d.t, 0, code, out)
	return out
}

// installBaseline runs the installer of the server released before this step.
func (d *device) installBaseline(flags string) string {
	d.t.Helper()
	d.box.Put([]byte(d.s.baseline("rport-installer.sh")), "/root/old-installer.sh", 0o700)
	out, code := d.box.Run(fast + "cd /root && sh old-installer.sh " + flags)
	require.Equal(d.t, 0, code, out)
	return out
}

// clientUpdate runs the Client update library entry.
func (d *device) clientUpdate() (string, int) {
	d.t.Helper()
	d.box.Put([]byte(d.s.clientUpdateEntry()), "/root/client-update.sh", 0o700)
	return d.box.Run(fast + "cd /root && sh client-update.sh")
}

func (d *device) status() map[string]string {
	d.t.Helper()
	b, ok := d.box.Read("/var/lib/rport-update/status.json")
	require.True(d.t, ok, "status.json")
	m := map[string]string{}
	require.NoError(d.t, json.Unmarshal([]byte(b), &m), b)
	return m
}

func (d *device) version() string {
	return strings.TrimSpace(d.box.Exec("rport=/usr/local/bin/rport; [ -e /usr/bin/rport ] && rport=/usr/bin/rport; $rport --version"))
}

var connectedRe = regexp.MustCompile(`Connected to `)

// connected waits until the client's log shows a connection after the given log size.
func (d *device) connectedSince(offset int) bool {
	deadline := time.Now().Add(60 * time.Second)
	for time.Now().Before(deadline) {
		log, _ := d.box.Read("/var/log/rport/rport.log")
		if len(log) > offset && connectedRe.MatchString(log[offset:]) {
			return true
		}
		time.Sleep(time.Second)
	}
	return false
}

func (d *device) logSize() int {
	log, _ := d.box.Read("/var/log/rport/rport.log")
	return len(log)
}

type procyJSON struct {
	V           int    `json:"v"`
	PairingURL  string `json:"pairing_url"`
	ProcyBin    string `json:"procy_bin"`
	ProcySHA256 string `json:"procy_sha256"`
	WrittenBy   string `json:"written_by"`
}

func (d *device) procyJSON() (procyJSON, bool) {
	d.t.Helper()
	b, ok := d.box.Read("/etc/rport/procy.json")
	if !ok {
		return procyJSON{}, false
	}
	var p procyJSON
	require.NoError(d.t, json.Unmarshal([]byte(b), &p), b)
	return p, true
}

// kept is what an update must not change: the user, the sudoers drop-ins, the config's owner and mode.
func (d *device) kept() string {
	return d.box.Snapshot("/etc/sudoers.d/rport-all-cmd", "/etc/sudoers.d/rport-update-status") +
		d.box.Exec("grep '^rport:' /etc/passwd /etc/group | cut -d: -f1,2,4,5; stat -c '%U:%G %a' /etc/rport/rport.conf; grep -E '^\\s*(auth|server|id|fingerprint) =' /etc/rport/rport.conf")
}

func distros() []string {
	if v := os.Getenv("ONE_PROGRAM_DISTROS"); v != "" {
		return strings.Fields(strings.ReplaceAll(v, ",", " "))
	}
	return []string{"debian12"}
}

func oldestClient() string {
	if v := os.Getenv("ONE_PROGRAM_OLDEST"); v != "" {
		return v
	}
	return "0.9.14"
}

func requireDocker(t *testing.T) {
	t.Helper()
	if !testbox.Available() {
		t.Skip("no docker")
	}
	if runtime.GOOS != "linux" {
		t.Skip("the Linux rows run on Linux")
	}
}

// diagnose returns the client's logs and service files, for a failure message.
func (d *device) diagnose() string {
	return d.box.Exec("echo '--- rport.log'; tail -n 30 /var/log/rport/rport.log; echo '--- stdout'; tail -n 30 /run/rport.stdout; " +
		"echo '--- update.log'; cat /var/lib/rport-update/update.log; echo '--- init'; ls -la /etc/init.d/rport /etc/systemd/system/rport.service 2>&1; ps -eo pid,args | grep rpor[t]")
}

// assetDigest returns the sha256 GitHub records for a release asset.
func assetDigest(t testing.TB, repo, version, name string) string {
	t.Helper()
	req, err := http.NewRequest(http.MethodGet, fmt.Sprintf("https://api.github.com/repos/%s/releases/tags/%s", repo, version), nil) //nolint:noctx // a test
	require.NoError(t, err)
	if tok := os.Getenv("GITHUB_TOKEN"); tok != "" {
		req.Header.Set("Authorization", "Bearer "+tok)
	}
	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	defer resp.Body.Close()
	var rel struct {
		Assets []struct {
			Name   string `json:"name"`
			Digest string `json:"digest"`
		} `json:"assets"`
	}
	require.NoError(t, json.NewDecoder(resp.Body).Decode(&rel))
	for _, a := range rel.Assets {
		if a.Name == name {
			return strings.TrimPrefix(a.Digest, "sha256:")
		}
	}
	return ""
}
