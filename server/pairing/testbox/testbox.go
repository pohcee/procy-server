// Package testbox runs the pairing installer and update scripts in a Linux container, for tests only.
//
// A box is a container whose first process runs the shell steps a test puts in its work folder, one after
// the other. The scripts look at their parent processes (is_rport_subprocess) up to process 1, which a
// "docker exec" process doesn't have. The container shares the host's network, so the scripts reach a
// downloads site and a pairing service the test serves on 127.0.0.1. ip-api.com (the installer's geodata)
// resolves to 127.0.0.1, so a test never asks it.
//
// There is no service manager in the container (a placeholder /lib/systemd/system/rport.service keeps the
// installer from having the client register one): a stand-in "service" command (and "rc-service") starts and
// stops the installed client, which the installer and the update supervisor use when systemd is missing.
package testbox

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// Images: a name for the distribution and the setup that makes it a box. Each is built once (docker caches).
var Images = map[string]string{
	"debian12": `FROM debian:12
RUN apt-get update && apt-get install -y --no-install-recommends curl procps sudo ca-certificates iproute2 && rm -rf /var/lib/apt/lists/*`,
	"ubuntu2404": `FROM ubuntu:24.04
RUN apt-get update && apt-get install -y --no-install-recommends curl procps sudo ca-certificates iproute2 && rm -rf /var/lib/apt/lists/*`,
	"rocky9": `FROM rockylinux:9
RUN dnf install -y procps-ng sudo which tar gzip iproute && dnf clean all`,
	"alpine": `FROM alpine:3.20
RUN apk add --no-cache curl procps sudo iproute2 setpriv`,
}

// serviceShim stands in for the service manager: service rport start|stop|restart|status.
const serviceShim = `#!/bin/sh
# Test stand-in for the service manager (see testbox).
[ "$1" = rport ] || { echo "testbox service: only rport" >&2; exit 1; }
bin=/usr/local/bin/rport
[ -e /usr/bin/rport ] && bin=/usr/bin/rport
pidf=/run/rport.pid
case "$2" in
start)
    if [ -f $pidf ] && kill -0 "$(cat $pidf)" 2>/dev/null; then exit 0; fi
    # as the rport user, like the real service (the client refuses root)
    if id rport >/dev/null 2>&1; then
        nohup setpriv --reuid="$(id -u rport)" --regid="$(id -g rport)" --clear-groups "$bin" -c /etc/rport/rport.conf >>/run/rport.stdout 2>&1 </dev/null &
    else
        nohup "$bin" -c /etc/rport/rport.conf >>/run/rport.stdout 2>&1 </dev/null &
    fi
    echo $! >$pidf
    # as a service manager, return once the process runs
    i=0
    while [ $i -lt 20 ] && ! pidof rport >/dev/null 2>&1; do sleep 0.1; i=$((i + 1)); done
    ;;
stop)
    if [ -f $pidf ]; then kill "$(cat $pidf)" 2>/dev/null; fi
    rm -f $pidf
    pkill -x rport 2>/dev/null
    sleep 0.3
    ;;
restart) "$0" rport stop; "$0" rport start ;;
status) [ -f $pidf ] && kill -0 "$(cat $pidf)" 2>/dev/null ;;
*) echo "testbox service: $2?" >&2; exit 1 ;;
esac
`

// systemctlShim lets package scripts (deb/rpm postinst) and "systemctl start rport" use the stand-in.
// Without /run/systemd/system the update supervisor doesn't use it.
const systemctlShim = `#!/bin/sh
for a in "$@"; do case "$a" in -*) ;; *) set -- "$@" "$a" ;; esac; shift; done
cmd=$1
unit=${2%.service}
case "$cmd" in
start | stop | restart) [ "$unit" = rport ] && exec /usr/local/sbin/service rport "$cmd" ;;
is-active) [ "$unit" = rport ] && exec /usr/local/sbin/service rport status ;;
esac
exit 0
`

// rcServiceShim maps "rc-service rport X" and "rc-update" (OpenRC) onto the stand-in.
const rcServiceShim = `#!/bin/sh
exec /usr/local/sbin/service "$@"
`

const runner = `#!/bin/sh
# Runs /work/q/*.sh one by one as children of process 1.
mkdir -p /work/q
while :; do
    for f in /work/q/*.sh; do
        [ -e "$f" ] || continue
        mv "$f" "$f.run"
        sh "$f.run" >"$f.out" 2>&1 </dev/null
        echo $? >"$f.rc"
    done
    sleep 0.1
done
`

// Available tells whether docker can run boxes here.
func Available() bool {
	if _, err := exec.LookPath("docker"); err != nil {
		return false
	}
	return exec.Command("docker", "info").Run() == nil
}

// Image builds (or reuses) the box image of a distribution and returns its tag.
func Image(t testing.TB, distro string) string {
	t.Helper()
	base, ok := Images[distro]
	if !ok {
		t.Fatalf("testbox: no image %q", distro)
	}
	dir := t.TempDir()
	files := map[string]string{"service": serviceShim, "rc-service": rcServiceShim, "systemctl": systemctlShim}
	for name, content := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o755); err != nil { //nolint:gosec // executables in the image
			t.Fatal(err)
		}
	}
	dockerfile := base + `
RUN rm -f /usr/sbin/service /sbin/rc-service /usr/sbin/rc-service /sbin/openrc /usr/sbin/openrc /bin/systemctl /usr/bin/systemctl; mkdir -p /usr/local/sbin; ln -sf /bin/true /usr/local/sbin/rc-update
COPY service /usr/local/sbin/service
COPY rc-service /usr/local/sbin/rc-service
COPY systemctl /usr/bin/systemctl
# the stand-in is the service: the installer then doesn't have the client register one
RUN mkdir -p /lib/systemd/system && echo '# testbox: the service is the stand-in' >/lib/systemd/system/rport.service
`
	if err := os.WriteFile(filepath.Join(dir, "Dockerfile"), []byte(dockerfile), 0o600); err != nil {
		t.Fatal(err)
	}
	tag := "procy-pairing-testbox:" + distro
	cmd := exec.Command("docker", "build", "-q", "-t", tag, dir)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("testbox: building %s: %v\n%s", tag, err, out)
	}
	return tag
}

// Box is a running container.
type Box struct {
	t    testing.TB
	name string
	work string
	n    int
}

var boxes atomic.Int64

// Start starts a box from an image built by Image. The work folder is /work in the box.
func Start(t testing.TB, image string) *Box {
	t.Helper()
	work := t.TempDir()
	if err := os.WriteFile(filepath.Join(work, "runner.sh"), []byte(runner), 0o755); err != nil { //nolint:gosec // run by the box
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(work, "q"), 0o777); err != nil { //nolint:gosec // shared with root in the box
		t.Fatal(err)
	}
	name := fmt.Sprintf("procy-testbox-%d-%d", os.Getpid(), boxes.Add(1))
	args := []string{"run", "-d", "--name", name, "--network", "host", "--add-host", "ip-api.com:127.0.0.1",
		"-v", work + ":/work", image, "sh", "/work/runner.sh"}
	if out, err := exec.Command("docker", args...).CombinedOutput(); err != nil {
		t.Fatalf("testbox: starting %s: %v\n%s", image, err, out)
	}
	b := &Box{t: t, name: name, work: work}
	t.Cleanup(func() {
		// files the box made belong to root: remove them from inside
		_ = exec.Command("docker", "exec", name, "sh", "-c", "rm -rf /work/* /work/.[!.]*").Run()
		_ = exec.Command("docker", "rm", "-f", name).Run()
	})
	return b
}

// Put copies a file from the host into the box (through the work folder) with the given mode.
func (b *Box) Put(content []byte, path string, mode os.FileMode) {
	b.t.Helper()
	tmp := filepath.Join(b.work, "put-"+strconv.Itoa(b.next()))
	if err := os.WriteFile(tmp, content, 0o600); err != nil {
		b.t.Fatal(err)
	}
	b.MustRun(fmt.Sprintf("mkdir -p %q && cp /work/%s %q && chmod %o %q && rm -f /work/%s",
		filepath.Dir(path), filepath.Base(tmp), path, mode, path, filepath.Base(tmp)))
}

func (b *Box) next() int {
	b.n++
	return b.n
}

// Run runs a shell script as a child of the box's process 1 and returns its output and exit code.
func (b *Box) Run(script string) (string, int) {
	b.t.Helper()
	n := b.next()
	q := filepath.Join(b.work, "q")
	base := filepath.Join(q, fmt.Sprintf("%04d", n))
	if err := os.WriteFile(base+".tmp", []byte("set +e\n"+script+"\n"), 0o644); err != nil { //nolint:gosec // read by root in the box
		b.t.Fatal(err)
	}
	if err := os.Rename(base+".tmp", base+".sh"); err != nil {
		b.t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Minute)
	for time.Now().Before(deadline) {
		rc, err := os.ReadFile(base + ".sh.rc")
		if err == nil && bytes.HasSuffix(rc, []byte("\n")) {
			out, _ := os.ReadFile(base + ".sh.out")
			code, _ := strconv.Atoi(strings.TrimSpace(string(rc)))
			return string(out), code
		}
		time.Sleep(100 * time.Millisecond)
	}
	b.t.Fatalf("testbox: step %d did not finish:\n%s", n, script)
	return "", -1
}

// MustRun runs a script that has to succeed and returns its output.
func (b *Box) MustRun(script string) string {
	b.t.Helper()
	out, code := b.Run(script)
	if code != 0 {
		b.t.Fatalf("testbox: exit %d of\n%s\n%s", code, script, out)
	}
	return out
}

// Read returns the content of a file in the box and whether it exists.
func (b *Box) Read(path string) (string, bool) {
	b.t.Helper()
	out, err := exec.Command("docker", "exec", b.name, "cat", path).Output()
	if err != nil {
		return "", false
	}
	return string(out), true
}

// Exists tells whether a path exists in the box (without following a link).
func (b *Box) Exists(path string) bool {
	return exec.Command("docker", "exec", b.name, "sh", "-c", fmt.Sprintf("[ -e %q ] || [ -L %q ]", path, path)).Run() == nil
}

// Exec runs a short command with docker exec (not a child of process 1: for reading state only).
func (b *Box) Exec(cmd string) string {
	b.t.Helper()
	out, _ := exec.Command("docker", "exec", b.name, "sh", "-c", cmd).CombinedOutput()
	return string(out)
}

// Snapshot lists files with owner, mode and checksum, for comparing a box before and after.
func (b *Box) Snapshot(paths ...string) string {
	b.t.Helper()
	quoted := make([]string, len(paths))
	for i, p := range paths {
		quoted[i] = fmt.Sprintf("%q", p)
	}
	return b.Exec(fmt.Sprintf(`for p in %s; do
  if [ -L "$p" ]; then echo "$p link $(readlink "$p")";
  elif [ -f "$p" ]; then echo "$p $(stat -c '%%U:%%G %%a' "$p") $(sha256sum "$p" | cut -d' ' -f1)";
  elif [ -e "$p" ]; then echo "$p $(stat -c '%%U:%%G %%a' "$p") other";
  else echo "$p missing"; fi
done`, strings.Join(quoted, " ")))
}
