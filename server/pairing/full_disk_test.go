//go:build templates

package pairing

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/server/pairing/testbox"
)

// fullDiskScript runs the supervisor on a small tmpfs (/d) with FREE KiB left. The client is 1 MB, procy 3 MB.
// Like the real client, the fake one can't log "Connected to" when the log's disk is full.
const fullDiskScript = `set -e
D=/d B=/d/bin S=/d/stage L=/d/rport.log
[ "$LOG" = same ] || L=/tmp/rport.log
mkdir -p $B $S/new $S/previous $D/etc
client() { printf '#!/bin/sh\necho "version %s"\necho mode=%s\nexit 0\n' $1 $2; head -c 1000000 /dev/urandom; }
client 1.0 good >$B/rport; cp $B/rport $S/previous/rport
client 2.0 $MODE >$S/new/rport
head -c 3000000 /dev/urandom >$S/new/procy
[ $PROCY = 0 ] || head -c 2900000 /dev/urandom >$B/procy
[ $PROCY = 0 ] || cp $B/procy $S/previous/procy # only a deb or rpm rollback needs it
cp $S/new/procy /tmp/procy.new; [ $PROCY = 0 ] || cp $B/procy /tmp/procy.old
echo 'server = x' >$D/etc/rport.conf; cp $D/etc/rport.conf $S/previous/; : >$L; chmod 755 $B/*
cat >/svc <<EOS
#!/bin/sh
case \$1 in
start) grep -aq mode=good $B/rport && [ -s $D/etc/rport.conf ] && echo "Connected to server" >>$L && touch /running ;;
stop) rm -f /running ;;
status) [ -e /running ] ;;
esac
EOS
chmod 755 /svc; /svc start
free() { df -Pk $D | awk 'NR == 2 {print $4}'; }
head -c $((($(free) - FREE) * 1024)) /dev/zero >$D/filler
set +e
STAGE=$S RPORT_BIN=$B/rport CONFIG_FILE=$D/etc/rport.conf LOG_FILE=$L FROM_VERSION=1.0 TO_VERSION=2.0 \
HEALTH_TIMEOUT=3 STABLE_SECS=1 HANDOVER_DELAY=0 SERVICE_CMD=/svc PROCY_BIN=$B/procy PROCY_WAS_THERE=$PROCY \
PROCY_JSON=$D/etc/procy.json PAIRING_URL=https://procy.example.com/pairing sh /s/supervise.sh >&2
cat $S/update.log >&2
sed 's/.*"status": "\([a-z_]*\)".*/\1/' $S/status.json
head -n 2 $B/rport | grep -ao '[12]\.0'
[ -e /running ] && echo running || echo stopped
if [ ! -e $B/procy ]; then echo none; elif cmp -s $B/procy /tmp/procy.new; then echo new; elif cmp -s $B/procy /tmp/procy.old; then echo old; else echo damaged; fi
ls $B | grep -E 'new|rollback' || echo clean
cat $D/etc/rport.conf
`

// A nearly full disk: the client goes on as if procy didn't exist, and procy is the old one, the new one or
// missing, never a part of one.
func TestFullDisk(t *testing.T) {
	if !testbox.Available() {
		t.Skip("no docker")
	}
	dir := t.TempDir()
	require.NoError(t, os.Chmod(dir, 0o755))                                                                                      //nolint:gosec // read by the container
	require.NoError(t, os.WriteFile(filepath.Join(dir, "supervise.sh"), mustRead("templates/linux/update_supervisor.sh"), 0o644)) //nolint:gosec // read by the container
	require.NoError(t, os.WriteFile(filepath.Join(dir, "run.sh"), []byte(fullDiskScript), 0o644))                                 //nolint:gosec // read by the container
	for _, image := range []string{"debian:12", "alpine:3.20"} {
		if out, err := exec.Command("docker", "pull", "-q", image).CombinedOutput(); err != nil {
			t.Logf("docker pull %s: %v %s", image, err, out)
		}
		for _, mode := range []string{"good", "bad"} {
			for _, had := range []string{"0", "1"} {
				for _, log := range []string{"same", "other"} {
					for _, free := range []string{"2000", "9000"} {
						t.Run(image+" client "+mode+" procy "+had+" log "+log+" free "+free, func(t *testing.T) {
							t.Parallel()
							before := map[string]string{"0": "none", "1": "old"}[had]
							want := "success\n2.0\nrunning\n"
							procy := before
							if mode == "bad" {
								want = "rolled_back\n1.0\nrunning\n"
							} else if free == "9000" {
								procy = "new"
							}
							cmd := exec.Command("docker", "run", "--rm", "--tmpfs", "/d:size=32m", "-v", dir+":/s:ro",
								"-e", "MODE="+mode, "-e", "PROCY="+had, "-e", "LOG="+log, "-e", "FREE="+free, image, "sh", "/s/run.sh")
							out, err := cmd.Output()
							var logged []byte
							if ee, ok := err.(*exec.ExitError); ok { //nolint:errorlint // the direct error of Output
								logged = ee.Stderr
							}
							require.NoError(t, err, string(logged))
							assert.Equal(t, want+procy+"\nclean\nserver = x\n", string(out))
						})
					}
				}
			}
		}
	}
}
