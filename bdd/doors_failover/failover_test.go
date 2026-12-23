//go:build docker_e2e

// Package doorsfailover_test measures failover of a tunnel between devices end to end, in Docker containers on one
// machine (share/doors/PROTOCOL.md, section 7): one rportd, two entry devices that share an address with keepalived
// (the configuration of the docs, docs/content/remote-access/tunnels-between-devices.md), two exit devices, each with
// its own target, and a LAN machine that keeps opening connections (probe). Each scenario breaks something, measures
// what the LAN machine saw, and repairs it.
//
// It needs Docker and pulls alpine packages once; it runs only with the build tag:
//
//	go test -tags docker_e2e -v -timeout 40m ./bdd/doors_failover/
//
// FAILOVER_RESULTS, when set, is a file that gets the measurements as JSON.
// FAILOVER_ONLY runs only the scenarios whose name has one of its comma-separated parts; FAILOVER_LOGS, when set, logs
// the entries' logs after each. FAILOVER_RPORT_SRC builds the devices' client from another checkout (to compare).
package doorsfailover_test

import (
	"bufio"
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/bdd/helpers"
)

const (
	image         = "procy-e2e-failover:1"
	adminPassword = "e2e-admin-password" //nolint:gosec // a test server's password
	clientAuth    = "e2e:e2e-client-password"
	doorPort      = 5432
	target        = "127.0.0.1:7000"
	window        = 60 * time.Second
)

const dockerfile = `FROM alpine:3
RUN apk add --no-cache keepalived socat iproute2 iptables
`

// the containers, by name suffix, and their last address byte
var hosts = map[string]int{"srv": 10, "e1": 21, "e2": 22, "x1": 31, "x2": 32, "lan": 50}

type env struct {
	t      *testing.T
	prefix string
	net    string
	subnet string // a.b.c
	keys   map[string]string
	door   string
}

func (e *env) ip(host string) string { return fmt.Sprintf("%s.%d", e.subnet, hosts[host]) }
func (e *env) vip() string           { return e.subnet + ".100" }
func (e *env) name(host string) string {
	return e.prefix + "-" + host
}
func (e *env) api() string { return "http://" + e.ip("srv") + ":3000/api/v1" }

func docker(args ...string) (string, error) {
	var out bytes.Buffer
	cmd := exec.Command("docker", args...)
	cmd.Stdout, cmd.Stderr = &out, &out
	err := cmd.Run()
	return strings.TrimSpace(out.String()), err
}

func (e *env) docker(args ...string) string {
	e.t.Helper()
	out, err := docker(args...)
	require.NoError(e.t, err, "docker %s: %s", strings.Join(args, " "), out)
	return out
}

func (e *env) exec(host, script string) string {
	e.t.Helper()
	return e.docker("exec", e.name(host), "sh", "-c", script)
}

// background runs script in host's container without waiting for it.
func (e *env) background(host, script string) {
	e.t.Helper()
	e.docker("exec", "-d", e.name(host), "sh", "-c", script)
}

func (e *env) copyTo(host, content, path string) {
	e.t.Helper()
	f := filepath.Join(e.t.TempDir(), "file")
	require.NoError(e.t, os.WriteFile(f, []byte(content), 0o600))
	e.docker("cp", f, e.name(host)+":"+path)
}

func build(t *testing.T, root, pkg, out string, static bool) string {
	t.Helper()
	path := filepath.Join(out, filepath.Base(pkg))
	args := []string{"build", "-o", path}
	cmd := exec.Command("go", args...)
	if static {
		cmd.Args = append(cmd.Args, "-tags", "osusergo netgo sqlite_omit_load_extension",
			"-ldflags", "-linkmode external -extldflags -static")
		cmd.Env = append(os.Environ(), "CGO_ENABLED=1")
	} else {
		cmd.Env = append(os.Environ(), "CGO_ENABLED=0")
	}
	cmd.Args = append(cmd.Args, "./"+pkg)
	cmd.Dir = root
	b, err := cmd.CombinedOutput()
	require.NoError(t, err, string(b))
	return path
}

func setup(t *testing.T) *env {
	if _, err := exec.LookPath("docker"); err != nil {
		t.Skip("no docker")
	}
	root := helpers.FindProjectRoot(t)
	b := make([]byte, 3)
	_, _ = rand.Read(b)
	e := &env{t: t, prefix: "procy-fo-" + hex.EncodeToString(b), keys: map[string]string{}}
	cmd := exec.Command("docker", "build", "-q", "-t", image, "-")
	cmd.Stdin = strings.NewReader(dockerfile)
	out, err := cmd.CombinedOutput()
	require.NoError(t, err, string(out))

	bin := t.TempDir()
	rportd := build(t, root, "cmd/rportd", bin, true)
	clientRoot := root
	if src := os.Getenv("FAILOVER_RPORT_SRC"); src != "" { // the devices' client from another checkout: before and after
		clientRoot = src
	}
	rport := build(t, clientRoot, "cmd/rport", bin, false)
	probe := build(t, root, "bdd/doors_failover/probe", bin, false)

	// a free /24 of 172.30.x
	for i := 0; i < 50 && e.net == ""; i++ {
		_, _ = rand.Read(b[:1])
		subnet := fmt.Sprintf("172.30.%d", 10+int(b[0])%200)
		if _, err := docker("network", "create", "--subnet", subnet+".0/24", e.prefix); err == nil {
			e.net, e.subnet = e.prefix, subnet
		}
	}
	require.NotEmpty(t, e.net, "no free subnet")
	t.Cleanup(func() {
		for h := range hosts {
			if t.Failed() && (h == "srv" || h == "e1" || h == "e2") {
				logs, _ := docker("exec", e.name(h), "sh", "-c", "tail -n 60 /var/lib/rport/*.log /tmp/*.log 2>/dev/null")
				t.Logf("%s:\n%s", h, logs)
			}
			_, _ = docker("rm", "-f", e.name(h))
		}
		_, _ = docker("network", "rm", e.net)
	})

	for h := range hosts {
		args := []string{"create", "--name", e.name(h), "--network", e.net, "--ip", e.ip(h), "--cap-add", "NET_ADMIN",
			image}
		if h == "srv" {
			args = append(args, "/usr/local/bin/rportd", "-c", "/etc/rportd.conf")
		} else {
			args = append(args, "sleep", "infinity")
		}
		e.docker(args...)
		e.docker("cp", rport, e.name(h)+":/usr/local/bin/rport")
	}
	e.docker("cp", rportd, e.name("srv")+":/usr/local/bin/rportd")
	e.copyTo("srv", e.serverConf(), "/etc/rportd.conf")
	e.docker("cp", probe, e.name("lan")+":/usr/local/bin/probe")
	e.docker("start", e.name("srv"))
	for h := range hosts {
		if h != "srv" {
			e.docker("start", e.name(h))
			// as installed: keepalived runs no script that someone other than root could change
			e.exec(h, "mkdir -p /etc/rport /var/lib/rport /etc/keepalived && chown root:root /usr/local/bin/* && chmod 755 /usr/local/bin/*")
		}
	}
	return e
}

func (e *env) clientConf(id, doors string) string {
	return fmt.Sprintf(`[client]
  server = "%s:8080"
  auth = %q
  id = %q
  name = %q
  data_dir = "/var/lib/rport"
  allow_root = true
[logging]
  log_level = "debug"
  log_file = "/var/lib/rport/rport.log"
`, e.ip("srv"), clientAuth, id, id) + doors
}

func (e *env) serverConf() string {
	return fmt.Sprintf(`[server]
  address = "0.0.0.0:8080"
  key_seed = "e2e-failover-key-seed"
  auth = %q
  data_dir = "/var/lib/rportd"
  allow_root = true
[logging]
  log_level = "debug"
  log_file = "/tmp/rportd.log"
[api]
  address = "0.0.0.0:3000"
  auth = "admin:%s"
  jwt_secret = "e2e-failover-jwt-secret-0123456789abcdef"
`, clientAuth, adminPassword)
}

// keepalivedConf is the configuration of the docs, with this network's interface and address.
func (e *env) keepalivedConf() string {
	return fmt.Sprintf(`global_defs {
  enable_script_security
  script_user root
}

vrrp_script procy_tunnels {
  script "/usr/local/bin/rport --doors-health -c /etc/rport/rport.conf"
  interval 2
  fall 2
  rise 2
  weight -50
}

vrrp_instance procy {
  state BACKUP
  interface eth0
  virtual_router_id 51
  priority 100
  advert_int 1
  virtual_ipaddress {
    %s/24
  }
  track_script {
    procy_tunnels
  }
}
`, e.vip())
}

func (e *env) startRport(h string) {
	e.background(h, "exec /usr/local/bin/rport -c /etc/rport/rport.conf >>/tmp/rport.out 2>&1")
}

func (e *env) stopRport(h string) { _, _ = docker("exec", e.name(h), "pkill", "-x", "rport") }

func (e *env) call(method, path string, in, out any) int {
	e.t.Helper()
	var body io.Reader
	if in != nil {
		b, err := json.Marshal(in)
		require.NoError(e.t, err)
		body = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, e.api()+path, body)
	require.NoError(e.t, err)
	req.SetBasicAuth("admin", adminPassword)
	req.Header.Set("Content-Type", "application/json")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return 0
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	if out != nil && res.StatusCode < 300 {
		var envl struct {
			Data json.RawMessage `json:"data"`
		}
		require.NoError(e.t, json.Unmarshal(b, &envl), string(b))
		require.NoError(e.t, json.Unmarshal(envl.Data, out), string(b))
	}
	return res.StatusCode
}

func (e *env) waitFor(what string, d time.Duration, ok func() bool) {
	e.t.Helper()
	deadline := time.Now().Add(d)
	for !ok() {
		if time.Now().After(deadline) {
			e.t.Fatalf("waiting for %s: timeout", what)
		}
		time.Sleep(500 * time.Millisecond)
	}
}

type doorView struct {
	Status       string `json:"status"`
	StatusDetail string `json:"status_detail"`
	Devices      []struct {
		ClientID string `json:"client_id"`
		Status   string `json:"status"`
		Detail   string `json:"detail"`
	} `json:"devices"`
}

func (e *env) doorStatus() doorView {
	var d doorView
	e.call(http.MethodGet, "/doors/"+e.door, nil, &d)
	return d
}

// start configures and starts everything, and waits until the door listens on every device.
func (e *env) start() {
	t := e.t
	e.waitFor("the API", 60*time.Second, func() bool { return e.call(http.MethodGet, "/status", nil, nil) == http.StatusOK })
	for _, h := range []string{"e1", "e2", "x1", "x2"} {
		e.copyTo(h, e.clientConf(h, ""), "/etc/rport/rport.conf")
		e.keys[h] = e.exec(h, "/usr/local/bin/rport --print-device-key -c /etc/rport/rport.conf")
		require.Contains(t, e.keys[h], "SHA256:")
	}
	for _, x := range []string{"x1", "x2"} {
		e.copyTo(x, e.clientConf(x, fmt.Sprintf(`
[[doors.exit]]
  target = %q
  entry_keys = [%q, %q]
`, target, e.keys["e1"], e.keys["e2"])), "/etc/rport/rport.conf")
		e.background(x, "exec socat TCP-LISTEN:7000,fork,reuseaddr EXEC:cat")
		e.startRport(x)
	}
	for _, en := range []string{"e1", "e2"} {
		e.copyTo(en, e.clientConf(en, fmt.Sprintf(`
[[doors.entry]]
  listen = '%s:%d'
  target = %q
  exit_key = %q
  exit_keys = [%q]
  shared_address = true
`, e.vip(), doorPort, target, e.keys["x1"], e.keys["x2"])), "/etc/rport/rport.conf")
		e.copyTo(en, e.keepalivedConf(), "/etc/keepalived/keepalived.conf")
		e.startRport(en)
		e.background(en, "exec keepalived -n -l -D -f /etc/keepalived/keepalived.conf >>/tmp/keepalived.log 2>&1")
	}
	for _, h := range []string{"e1", "e2", "x1", "x2"} {
		e.waitFor("client "+h, 60*time.Second, func() bool {
			var c struct {
				ConnectionState string `json:"connection_state"`
			}
			return e.call(http.MethodGet, "/clients/"+h+"?fields[clients]=connection_state", nil, &c) == http.StatusOK &&
				c.ConnectionState == "connected"
		})
	}
	var created struct {
		ID string `json:"id"`
	}
	require.Equal(t, http.StatusCreated, e.call(http.MethodPost, "/doors", map[string]any{
		"name": "failover", "entry_client_ids": []string{"e1", "e2"}, "listen": fmt.Sprintf("%s:%d", e.vip(), doorPort),
		"sources": []string{e.subnet + ".0/24"}, "exit_client_ids": []string{"x1", "x2"}, "target": target,
	}, &created))
	e.door = created.ID
	e.waitHealthy()
}

// waitHealthy waits until the door's status is listening on all devices, and a connection goes through.
func (e *env) waitHealthy() {
	e.waitFor("the door to listen on all devices", 90*time.Second, func() bool {
		d := e.doorStatus()
		if d.Status != "listening" {
			return false
		}
		_, err := docker("exec", e.name("lan"), "sh", "-c",
			fmt.Sprintf("echo hello | timeout 5 socat - TCP:%s:%d | grep -q hello", e.vip(), doorPort))
		return err == nil
	})
}

type event struct {
	T     time.Time `json:"t"`
	Kind  string    `json:"kind"`
	Conn  int       `json:"conn"`
	OK    bool      `json:"ok"`
	MS    int64     `json:"ms"`
	Error string    `json:"error"`
}

func (e *env) events(from, to time.Time) []event {
	out, _ := docker("exec", e.name("lan"), "cat", "/tmp/probe.log")
	var evs []event
	sc := bufio.NewScanner(strings.NewReader(out))
	for sc.Scan() {
		var ev event
		if json.Unmarshal(sc.Bytes(), &ev) == nil && !ev.T.Before(from) && ev.T.Before(to) {
			evs = append(evs, ev)
		}
	}
	return evs
}

// Measurement is what the LAN machine saw in one scenario.
type Measurement struct {
	Scenario   string   `json:"scenario"`
	New        int      `json:"new_connections"`
	Failed     int      `json:"failed"`
	GapSeconds float64  `json:"gap_seconds"`      // the longest time without a new connection that worked
	SlowestMS  int64    `json:"slowest_ok_ms"`    // the slowest new connection that worked
	Dropped    int      `json:"dropped_open"`     // open connections that ended
	Mismatches int      `json:"mismatches"`       // bytes twice, lost or changed: must be 0
	Errors     []string `json:"errors,omitempty"` // the kinds of failures
}

func measure(name string, evs []event, from, to time.Time) Measurement {
	m := Measurement{Scenario: name}
	var oks []time.Time
	errs := map[string]bool{}
	for _, ev := range evs {
		switch ev.Kind {
		case "new":
			m.New++
			if ev.OK {
				oks = append(oks, ev.T.Add(time.Duration(ev.MS)*time.Millisecond))
				m.SlowestMS = max(m.SlowestMS, ev.MS)
			} else {
				m.Failed++
				errs[shortErr(ev.Error)] = true
			}
		case "drop":
			m.Dropped++
		case "mismatch":
			m.Mismatches++
		}
	}
	sort.Slice(oks, func(i, j int) bool { return oks[i].Before(oks[j]) })
	prev := from
	for _, t := range append(oks, to) {
		m.GapSeconds = max(m.GapSeconds, t.Sub(prev).Seconds())
		prev = t
	}
	m.GapSeconds = float64(int(m.GapSeconds*10)) / 10
	for k := range errs {
		m.Errors = append(m.Errors, k)
	}
	sort.Strings(m.Errors)
	return m
}

func shortErr(s string) string {
	for _, k := range []string{"connection refused", "i/o timeout", "connection reset", "EOF", "no route", "mismatch"} {
		if strings.Contains(s, k) {
			return k
		}
	}
	return s
}

func TestFailover(t *testing.T) {
	e := setup(t)
	e.start()
	e.background("lan", fmt.Sprintf("exec /usr/local/bin/probe -addr %s:%d -every 200ms -long 4 >/tmp/probe.log 2>&1", e.vip(), doorPort))
	time.Sleep(5 * time.Second)

	var results []Measurement
	only := os.Getenv("FAILOVER_ONLY") // runs only the scenarios whose name has one of its comma-separated parts (and the baseline)
	run := func(name string, breakIt, repair func()) {
		if only != "" && name != "baseline" && !slices.ContainsFunc(strings.Split(only, ","), func(o string) bool { return strings.Contains(name, o) }) {
			return
		}
		from := time.Now()
		breakIt()
		time.Sleep(window)
		to := time.Now()
		m := measure(name, e.events(from, to), from, to)
		t.Logf("%-40s new %4d failed %3d gap %5.1fs slowest %6dms dropped %2d mismatches %d %v",
			m.Scenario, m.New, m.Failed, m.GapSeconds, m.SlowestMS, m.Dropped, m.Mismatches, m.Errors)
		assert.Zero(t, m.Mismatches, "%s: never a byte twice, lost or changed", name)
		results = append(results, m)
		if m.Failed > m.New/2 || t.Failed() || os.Getenv("FAILOVER_LOGS") != "" { // FAILOVER_LOGS: always
			for _, h := range []string{"e1", "e2"} {
				logs, _ := docker("exec", e.name(h), "sh", "-c", "tail -n 30 /tmp/keepalived.log; tail -n 80 /var/lib/rport/rport.log; ip -4 addr show eth0")
				t.Logf("%s after %q:\n%s", h, name, logs)
			}
		}
		repair()
		e.waitHealthy()
		time.Sleep(5 * time.Second)
	}

	run("baseline", func() {}, func() {})
	run("stop the first exit", func() { e.stopRport("x1") }, func() { e.startRport("x1") })
	run("first exit's target refuses", func() { e.exec("x1", "pkill -x socat") },
		func() { e.background("x1", "exec socat TCP-LISTEN:7000,fork,reuseaddr EXEC:cat") })
	run("first exit's target silent", func() { e.exec("x1", "iptables -A OUTPUT -o lo -p tcp --dport 7000 -j DROP") },
		func() { e.exec("x1", "iptables -D OUTPUT -o lo -p tcp --dport 7000 -j DROP") })
	run("first exit's connection frozen", func() {
		e.exec("x1", fmt.Sprintf("iptables -A INPUT -s %s -j DROP && iptables -A OUTPUT -d %s -j DROP", e.ip("srv"), e.ip("srv")))
	}, func() {
		e.exec("x1", fmt.Sprintf("iptables -D INPUT -s %s -j DROP && iptables -D OUTPUT -d %s -j DROP", e.ip("srv"), e.ip("srv")))
	})
	run("first exit frozen (paused)", func() { e.docker("pause", e.name("x1")) }, func() { e.docker("unpause", e.name("x1")) })
	holder := e.vipHolder()
	run("stop the entry with the address ("+holder+")", func() { e.stopRport(holder) }, func() { e.startRport(holder) })
	holder = e.vipHolder()
	run("entry with the address frozen ("+holder+")", func() { e.docker("pause", e.name(holder)) },
		func() { e.docker("unpause", e.name(holder)) })
	holder = e.vipHolder()
	run("entry's connection frozen ("+holder+")", func() {
		e.exec(holder, fmt.Sprintf("iptables -A INPUT -s %s -j DROP && iptables -A OUTPUT -d %s -j DROP", e.ip("srv"), e.ip("srv")))
	}, func() {
		e.exec(holder, fmt.Sprintf("iptables -D INPUT -s %s -j DROP && iptables -D OUTPUT -d %s -j DROP", e.ip("srv"), e.ip("srv")))
	})
	run("restart rportd", func() { e.docker("restart", "-t", "0", e.name("srv")) }, func() {})

	// a busy, slow link: everything rportd sends goes through a 512 kbit/s queue of up to 3000 packets, so the answer
	// to a ping waits behind the data for many seconds; one long transfer through the tunnel must still get through,
	// without the entry's connection being cut
	if only == "" || slices.ContainsFunc(strings.Split(only, ","), func(o string) bool { return strings.Contains("slow link", o) }) {
		holder := e.vipHolder()
		cuts := func() int {
			out, _ := docker("exec", e.name(holder), "sh", "-c", "grep -c 'nothing arrived from the server' /var/lib/rport/rport.log || true")
			n := 0
			_, _ = fmt.Sscan(strings.TrimSpace(out), &n)
			return n
		}
		before := cuts()
		e.exec("srv", "tc qdisc add dev eth0 root netem rate 512kbit limit 3000")
		out, err := docker("exec", e.name("lan"), "/usr/local/bin/probe", "-addr", fmt.Sprintf("%s:%d", e.vip(), doorPort),
			"-bulk", "2000000", "-wait", "240s")
		e.exec("srv", "tc qdisc del dev eth0 root")
		var ev struct {
			OK    bool   `json:"ok"`
			MS    int64  `json:"ms"`
			Error string `json:"error"`
		}
		_ = json.Unmarshal([]byte(strings.TrimSpace(out)), &ev)
		cut := cuts() - before
		t.Logf("%-40s transfer of 2 MB each way ok %v in %.1fs (%s) cuts of the entry's connection %d", "busy slow link ("+holder+")",
			ev.OK, float64(ev.MS)/1000, ev.Error, cut)
		results = append(results, Measurement{Scenario: "busy slow link", New: 1, Failed: map[bool]int{true: 0, false: 1}[ev.OK && err == nil],
			SlowestMS: ev.MS, Dropped: cut})
		e.waitHealthy()
	}

	if path := os.Getenv("FAILOVER_RESULTS"); path != "" {
		b, _ := json.MarshalIndent(results, "", "  ")
		require.NoError(t, os.WriteFile(path, b, 0o600)) //nolint:gosec // a path the person running the test chose
	}
}

// vipHolder is the entry that has the shared address now.
func (e *env) vipHolder() string {
	for _, h := range []string{"e1", "e2"} {
		out, _ := docker("exec", e.name(h), "ip", "-4", "addr", "show", "eth0")
		if strings.Contains(out, e.vip()+"/") {
			return h
		}
	}
	e.t.Fatal("no entry has the shared address")
	return ""
}
