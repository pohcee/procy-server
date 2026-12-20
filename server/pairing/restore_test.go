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

// restoreScript runs the supervisor with a cp that fails for the files in FULL as on a full disk: the file it
// writes to is empty then. With EDITED=1 the update script changed the config, which is the usual case.
const restoreScript = `set -e
S=/stage C=/etc/rport/rport.conf
mkdir -p $S/new $S/previous /etc/rport /b
printf '#!/bin/sh\necho mode=good 1.0\n' >/b/rport
printf "#!/bin/sh\necho mode=$MODE 2.0\n" >$S/new/rport
echo 'server = old' >$C; chown 1234:1234 $C; chmod 640 $C; chmod 755 /b/rport
cp -p /b/rport $S/previous/rport; cp -p $C $S/previous/rport.conf
[ $EDITED = 0 ] || echo 'server = edited' >$C
ls -i $C | cut -d' ' -f1 >/inode
cat >/svc <<'EOS'
#!/bin/sh
case $1 in
start) grep -q mode=good /b/rport && [ -s /etc/rport/rport.conf ] && echo "Connected to server" >>/log && touch /running ;;
stop) rm -f /running ;;
status) [ -e /running ] ;;
esac
EOS
cat >/usr/local/bin/cp <<'EOS'
#!/bin/sh
for to; do :; done
for f in $FULL; do
    case $to in "$f" | "$f".*) : >"$to"; echo "cp: $to: No space left on device" >&2; exit 1 ;; esac
done
exec /bin/cp "$@"
EOS
chmod 755 /svc /usr/local/bin/cp; : >/log; /svc start
set +e
STAGE=$S RPORT_BIN=/b/rport CONFIG_FILE=$C LOG_FILE=/log FROM_VERSION=1.0 TO_VERSION=2.0 \
HEALTH_TIMEOUT=2 STABLE_SECS=1 HANDOVER_DELAY=0 SERVICE_CMD=/svc sh /s/supervise.sh >&2
cat $S/update.log >&2
sed 's/.*"status": "\([a-z_]*\)".*/\1/' $S/status.json
grep -o '[12]\.0' /b/rport
[ -e /running ] && echo running || echo stopped
cat $C; stat -c '%u:%g %a' $C
[ "$(ls -i $C | cut -d' ' -f1)" = "$(cat /inode)" ] && echo untouched || echo replaced
ls /b /etc/rport | grep -E 'new|rollback' || echo clean
`

// Going back never damages the config or the client: what is as it was is left alone, anything else is replaced by
// a complete copy or not at all.
func TestRestorePrevious(t *testing.T) {
	if !testbox.Available() {
		t.Skip("no docker")
	}
	dir := t.TempDir()
	require.NoError(t, os.Chmod(dir, 0o755))                                                                                      //nolint:gosec // read by the container
	require.NoError(t, os.WriteFile(filepath.Join(dir, "supervise.sh"), mustRead("templates/linux/update_supervisor.sh"), 0o644)) //nolint:gosec // read by the container
	require.NoError(t, os.WriteFile(filepath.Join(dir, "run.sh"), []byte(restoreScript), 0o644))                                  //nolint:gosec // read by the container
	const conf, bin = "/etc/rport/rport.conf", "/b/rport"
	for _, image := range []string{"debian:12", "alpine:3.20"} {
		if out, err := exec.Command("docker", "pull", "-q", image).CombinedOutput(); err != nil {
			t.Logf("docker pull %s: %v %s", image, err, out)
		}
		for _, c := range []struct{ name, mode, edited, full, want string }{
			{"install fails, config unchanged, full", "good", "0", bin + " " + conf,
				"rolled_back\n1.0\nrunning\nserver = old\n1234:1234 640\nuntouched\nclean\n"},
			{"install fails, config edited, full", "good", "1", bin + " " + conf,
				"rolled_back\n1.0\nrunning\nserver = edited\n1234:1234 640\nuntouched\nclean\n"},
			{"new client fails, config edited", "bad", "1", "",
				"rolled_back\n1.0\nrunning\nserver = old\n1234:1234 640\nreplaced\nclean\n"},
			{"new client fails, config edited, full", "bad", "1", conf,
				"rolled_back\n1.0\nrunning\nserver = edited\n1234:1234 640\nuntouched\nclean\n"},
		} {
			t.Run(image+" "+c.name, func(t *testing.T) {
				t.Parallel()
				cmd := exec.Command("docker", "run", "--rm", "-v", dir+":/s:ro", "-e", "MODE="+c.mode, "-e", "EDITED="+c.edited,
					"-e", "FULL="+c.full, image, "sh", "/s/run.sh")
				out, err := cmd.Output()
				require.NoError(t, err, string(out))
				assert.Equal(t, c.want, string(out))
			})
		}
	}
}

// winSupervisorScript runs the whole Windows supervisor in PowerShell 7 on Linux, with stand-ins for the service and
// the scheduled task. The install folder is a small tmpfs (/d); the stage is elsewhere. FULL says what finds no space:
// "install" the new client, "rollback" everything once the new client has run. DAMAGE: Copy-Item's result to a file
// of that name is cut short without an error.
const winSupervisorScript = `
$ErrorActionPreference = 'Stop'
$null = New-Item -ItemType Directory /s/new, /s/previous -Force
function Client($version, $mode, $path) { [IO.File]::WriteAllText($path, "$version mode=$mode " + ('x' * 1000000)) }
Client '1.0' 'good' '/d/rport.exe'
Client '2.0' $env:MODE '/s/new/rport.exe'
Microsoft.PowerShell.Management\Copy-Item /d/rport.exe /s/previous/rport.exe
[IO.File]::WriteAllText('/s/previous/rport.conf', 'server = old')
[IO.File]::WriteAllText('/d/rport.conf', $(if ($env:EDITED -eq '1') { 'server = edited' } else { 'server = old' }))
if ($env:NOBACKUP) { Remove-Item "/s/previous/$env:NOBACKUP" }
[IO.File]::WriteAllText('/tmp/rport.log', '')
$global:running = $true
function global:Fill { $null = bash -c 'cat /dev/zero >/d/filler 2>/dev/null' }
function global:Start-Sleep { }
function global:Get-Process { }
function global:Unregister-ScheduledTask { }
function global:Get-Service { [pscustomobject]@{ Status = $(if ($global:running) { 'Running' } else { 'Stopped' }) } }
function global:Stop-Service { $global:running = $false }
function global:Start-Service {
    if ([IO.File]::Exists('/d/rport.exe') -and [IO.File]::Exists('/d/rport.conf') -and (New-Object IO.FileInfo '/d/rport.conf').Length -gt 0 -and
            [IO.File]::ReadAllText('/d/rport.exe') -match '^\d\.0 mode=good x{1000000}$') {
        $global:running = $true
        [IO.File]::AppendAllText('/tmp/rport.log', 'Connected to server')
    } elseif ($env:FULL -eq 'rollback') { Fill }
}
if ($env:DAMAGE) {
    function global:Copy-Item {
        $p = @($args | Where-Object { $_ -is [string] -and $_ -notmatch '^-' -and $_ -ne 'Stop' })
        Microsoft.PowerShell.Management\Copy-Item $p[0] $p[1] -Force
        if ($p[1] -like "*$env:DAMAGE") { [IO.File]::WriteAllText($p[1], 'part') }
    }
}
if ($env:FULL -eq 'install') { Fill }
@{ Stage = '/s'; InstallDir = '/d'; ConfigFile = '/d/rport.conf'; LogFile = '/tmp/rport.log'; FromVersion = '1.0'; ToVersion = '2.0'
    Kind = 'exe'; Migrate = $false; HealthTimeout = 2; StableSecs = 1; TaskName = 'x' } | ConvertTo-Json | Set-Content /s/settings.json
$ErrorActionPreference = 'Continue'
$null = & /t/supervise.ps1 -Settings /s/settings.json 2>&1
Write-Output "status=$((Get-Content -Raw /s/status.json | ConvertFrom-Json).status)"
$exe = if ([IO.File]::Exists('/d/rport.exe')) { [IO.File]::ReadAllText('/d/rport.exe') } else { '' }
Write-Output "client=$(if ($exe -match '^(\d\.0) mode=\w+ x{1000000}$') { $Matches[1] } else { 'damaged' }) running=$($global:running)"
Write-Output "config=$([IO.File]::ReadAllText('/d/rport.conf'))"
Write-Output "files=$((Get-ChildItem /d | Where-Object { $_.Name -ne 'filler' } | ForEach-Object { $_.Name } | Sort-Object) -join ' ')"
$log = Get-Content -Raw /s/update.log
foreach ($w in 'installing failed', 'restoring /d/rport.exe failed', 'restoring /d/rport.conf failed') { if ($log -like "*$w*") { Write-Output $w } }
`

func TestWindowsSupervisor(t *testing.T) {
	const files = "files=rport.conf rport.exe\n"
	for _, c := range []struct {
		name string
		env  []string
		want string
	}{
		{"good client", []string{"MODE=good", "EDITED=1"},
			"status=success\nclient=2.0 running=True\nconfig=server = edited\n" + files},
		{"no space for the new client", []string{"MODE=good", "EDITED=0", "FULL=install"},
			"status=rolled_back\nclient=1.0 running=True\nconfig=server = old\n" + files + "installing failed\n"},
		{"damaged copy of the new client", []string{"MODE=good", "EDITED=1", "DAMAGE=rport.new"},
			"status=rolled_back\nclient=1.0 running=True\nconfig=server = old\n" + files + "installing failed\n"},
		{"bad client", []string{"MODE=bad", "EDITED=1"},
			"status=rolled_back\nclient=1.0 running=True\nconfig=server = old\n" + files},
		// nothing can go back: the failed client and the edited config stay whole, and the log says so
		{"bad client, no space to go back", []string{"MODE=bad", "EDITED=1", "FULL=rollback"},
			"status=rollback_failed\nclient=2.0 running=False\nconfig=server = edited\n" + files +
				"restoring /d/rport.exe failed\nrestoring /d/rport.conf failed\n"},
		{"damaged copy of the previous client", []string{"MODE=bad", "EDITED=1", "DAMAGE=rport.exe.rollback"},
			"status=rollback_failed\nclient=2.0 running=False\nconfig=server = old\n" + files + "restoring /d/rport.exe failed\n"},
		{"damaged copy of the config", []string{"MODE=bad", "EDITED=1", "DAMAGE=rport.conf.rollback"},
			"status=rolled_back\nclient=1.0 running=True\nconfig=server = edited\n" + files + "restoring /d/rport.conf failed\n"},
		{"no backup of the config", []string{"MODE=bad", "EDITED=1", "NOBACKUP=rport.conf"},
			"status=rolled_back\nclient=1.0 running=True\nconfig=server = edited\n" + files + "restoring /d/rport.conf failed\n"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			args := []string{"--tmpfs", "/d:size=4m"}
			for _, e := range c.env {
				args = append(args, "-e", e)
			}
			out := runPwshWith(t, args, map[string][]byte{"supervise.ps1": mustRead("templates/windows/update_supervisor.ps1")}, winSupervisorScript)
			assert.Equal(t, c.want, out)
		})
	}
}
