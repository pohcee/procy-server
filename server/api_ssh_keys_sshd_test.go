package chserver

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/pem"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"regexp"
	"strconv"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/ssh"

	"github.com/pohcee/procy-server/server/credentials"
)

// startOpenSSH runs a real sshd with default settings, for the user of the test only, and returns its address and a
// private key that it accepts. The test is skipped without one that locks out addresses (9.8 and newer).
func startOpenSSH(t *testing.T) (addr, username, private string) {
	t.Helper()
	path, err := exec.LookPath("sshd")
	if err != nil {
		path = "/usr/sbin/sshd"
	}
	out, _ := exec.CommandContext(t.Context(), path, "-V").CombinedOutput() //nolint:gosec // a test
	version := regexp.MustCompile(`OpenSSH_(\d+)\.(\d+)`).FindSubmatch(out)
	if version == nil {
		t.Skip("no sshd")
	}
	major, _ := strconv.Atoi(string(version[1]))
	minor, _ := strconv.Atoi(string(version[2]))
	if major*100+minor < 908 {
		t.Skipf("%s doesn't lock out addresses", version[0])
	}
	me, err := user.Current()
	require.NoError(t, err)
	dir := t.TempDir()
	write := func(name, text string) string {
		file := filepath.Join(dir, name)
		require.NoError(t, os.WriteFile(file, []byte(text), 0o600))
		return file
	}
	_, hostKey, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	block, err := ssh.MarshalPrivateKey(hostKey, "")
	require.NoError(t, err)
	public, key, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	mine, err := ssh.MarshalPrivateKey(key, "")
	require.NoError(t, err)
	authorized, err := ssh.NewPublicKey(public)
	require.NoError(t, err)

	l, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	addr = l.Addr().String()
	require.NoError(t, l.Close())
	_, port, _ := net.SplitHostPort(addr)
	config := write("config", fmt.Sprintf("ListenAddress 127.0.0.1\nPort %s\nHostKey %s\nAuthorizedKeysFile %s\nStrictModes no\nPidFile none\n",
		port, write("host", string(pem.EncodeToMemory(block))), write("authorized", string(ssh.MarshalAuthorizedKey(authorized)))))
	cmd := exec.Command(path, "-D", "-e", "-f", config) //nolint:gosec // a test
	log, err := os.Create(filepath.Join(dir, "log"))
	require.NoError(t, err)
	cmd.Stderr = log
	require.NoError(t, cmd.Start())
	t.Cleanup(func() {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		_ = log.Close()
		if t.Failed() {
			text, _ := os.ReadFile(log.Name())
			t.Logf("sshd: %s", text)
		}
	})
	require.Eventually(t, func() bool {
		c, err := net.DialTimeout("tcp", addr, time.Second)
		if err == nil {
			_ = c.Close()
		}
		return err == nil
	}, 10*time.Second, 20*time.Millisecond)
	return addr, me.Username, string(pem.EncodeToMemory(mine))
}

// OpenSSH locks out an address after some failed sign-ins, which here is the device's own: everybody's terminals.
func TestOwnKeysDoNotLockTheDeviceOut(t *testing.T) {
	for name, login := range map[string]string{"for the same username": "", "for another username": "somebody-else"} {
		t.Run(name, func(t *testing.T) {
			addr, username, private := startOpenSSH(t)
			a := newSSHKeysAPI(t)
			a.device.addr = addr
			a.create("vault", "c1", credentials.Input{Type: credentials.TypeSSH, Username: username, SecretKind: credentials.SecretPrivateKey, PrivateKey: private})
			for _, name := range []string{"laptop", "phone"} {
				k := a.addKey("tunnels", name, "long enough")
				if login != "" {
					a.setLogin("tunnels", k, login)
				}
			}
			token, _ := a.login("tunnels")
			for range 8 {
				p, status := a.dial("", token)
				require.Equal(t, http.StatusSwitchingProtocols, status)
				p.send(openC1())
				f := p.next("", "ready", "error", "auth_required")
				require.Equal(t, "ready", f["type"], f)
				assert.Equal(t, username, f["username"])
			}
		})
	}
}
