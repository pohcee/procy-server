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
// private key that it accepts. options are more lines for its configuration. allow adds a line to authorized_keys, and
// what it returns removes that again.
// The test is skipped without one that locks out addresses (9.8 and newer).
func startOpenSSH(t *testing.T, options string) (addr, username, private string, allow func(line string) (remove func())) {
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
	keys := write("authorized", string(ssh.MarshalAuthorizedKey(authorized)))
	config := write("config", fmt.Sprintf("ListenAddress 127.0.0.1\nPort %s\nHostKey %s\nAuthorizedKeysFile %s\nStrictModes no\nPidFile none\n%s\n",
		port, write("host", string(pem.EncodeToMemory(block))), keys, options))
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
	return addr, me.Username, string(pem.EncodeToMemory(mine)), func(line string) func() {
		before, err := os.ReadFile(keys)
		require.NoError(t, err)
		f, err := os.OpenFile(keys, os.O_APPEND|os.O_WRONLY, 0)
		require.NoError(t, err)
		defer f.Close()
		_, err = f.WriteString(line + "\n")
		require.NoError(t, err)
		return func() { require.NoError(t, os.WriteFile(keys, before, 0o600)) } //nolint:gosec // a test
	}
}

// OpenSSH locks out an address after some failed sign-ins, which here is the device's own: everybody's terminals.
func TestOwnKeysDoNotLockTheDeviceOut(t *testing.T) {
	for name, login := range map[string]string{"for the same username": "", "for another username": "root"} {
		t.Run(name, func(t *testing.T) {
			addr, username, private, _ := startOpenSSH(t, "")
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

// sshdAPI is the API with a device on which a real sshd runs, and a credential for that.
func sshdAPI(t *testing.T, options string) (a *sshKeysAPI, username string, allow func(line string) (remove func())) {
	addr, username, private, allow := startOpenSSH(t, options)
	a = newSSHKeysAPI(t)
	a.device.addr = addr
	a.create("vault", "c1", credentials.Input{Type: credentials.TypeSSH, Username: username, SecretKind: credentials.SecretPrivateKey, PrivateKey: private})
	return a, username, allow
}

// openTab opens a terminal and returns the first frame of these types.
func (a *sshKeysAPI) openTab(token string, types ...string) (*page, map[string]any) {
	p, status := a.dial("", token)
	require.Equal(a.t, http.StatusSwitchingProtocols, status)
	p.send(openC1())
	return p, p.next("", append(types, "error", "auth_required", "ready")...)
}

// A server that allows so few tries that the keys use them up hangs up before it has seen the credential.
func TestServerWithFewTriesDoesNotLockTheDeviceOut(t *testing.T) {
	for keys := 1; keys <= 2; keys++ {
		t.Run(strconv.Itoa(keys), func(t *testing.T) {
			a, username, _ := sshdAPI(t, "MaxAuthTries "+strconv.Itoa(keys))
			for i := range keys {
				a.addKey("tunnels", "key "+strconv.Itoa(i), "long enough")
			}
			token, _ := a.login("tunnels")
			for range 8 {
				_, f := a.openTab(token)
				require.Equal(t, "ready", f["type"], f)
				assert.Equal(t, username, f["username"])
			}
		})
	}
}

// Several terminals at once, each with a key for an account that doesn't know it.
func TestTerminalsAtOnceDoNotLockTheDeviceOut(t *testing.T) {
	for name, users := range map[string][]string{
		"one user":      {"tunnels", "tunnels", "tunnels", "tunnels", "tunnels"},
		"several users": {"tunnels", "root", "vault-tunnels"},
	} {
		t.Run(name, func(t *testing.T) {
			a, username, _ := sshdAPI(t, "")
			tokens := map[string]string{}
			for _, u := range users {
				if tokens[u] == "" {
					for i := range 2 {
						a.setLogin(u, a.addKey(u, "key "+strconv.Itoa(i), "long enough"), []string{"root", "daemon"}[i]) // sshd counts less for unknown ones
					}
					tokens[u], _ = a.login(u)
				}
			}
			var pages []*page
			for _, u := range users {
				p, status := a.dial("", tokens[u])
				require.Equal(t, http.StatusSwitchingProtocols, status)
				pages = append(pages, p)
			}
			for _, p := range pages {
				p.send(openC1())
			}
			for _, p := range pages {
				f := p.next("", "ready", "error", "auth_required")
				require.Equal(t, "ready", f["type"], f)
				assert.Equal(t, username, f["username"])
			}
			_, f := a.openTab(tokens[users[0]])
			require.Equal(t, "ready", f["type"], f)
		})
	}
}

// A passphrase that nobody types for longer than LoginGraceTime. It takes more than two minutes.
func TestForgottenPassphraseQuestionsDoNotLockTheDeviceOut(t *testing.T) {
	if os.Getenv("RPORT_TEST_SLOW") == "" {
		t.Skip("slow: set RPORT_TEST_SLOW=1")
	}
	a, username, allow := sshdAPI(t, "")
	var pages []*page
	for _, u := range []string{"tunnels", "root"} {
		k := a.addKey(u, "key", "long enough")
		allow(k.PublicKey)
		token, _ := a.login(u)
		for range 2 {
			p, f := a.openTab(token, "prompt")
			require.Equal(t, "prompt", f["type"], f)
			pages = append(pages, p)
		}
	}
	for range 13 {
		time.Sleep(10 * time.Second)
		for _, p := range pages { // or the server would take them for gone
			p.send(map[string]any{"type": "ping"})
			p.next("", "pong")
		}
	}
	for _, p := range pages {
		p.send(map[string]any{"type": "answers", "answers": []string{"long enough"}})
		f := p.next("", "ready", "error", "auth_required")
		require.Equal(t, "ready", f["type"], f)
		assert.Equal(t, username, f["username"])
		assert.Equal(t, "key", f["key_name"])
	}
}

// letsIn fails if the address is locked out at addr.
func letsIn(t *testing.T, addr, username, private string) {
	t.Helper()
	time.Sleep(time.Second) // sshd counts a connection a moment after its end
	signer, err := ssh.ParsePrivateKey([]byte(private))
	require.NoError(t, err)
	c, err := ssh.Dial("tcp", addr, &ssh.ClientConfig{User: username, Auth: []ssh.AuthMethod{ssh.PublicKeys(signer)}, HostKeyCallback: ssh.InsecureIgnoreHostKey()}) //nolint:gosec // a test
	require.NoError(t, err)
	_ = c.Close()
}

// A key that worked here, until somebody removed it on the device. There is nothing else to sign in with.
func TestRemovedKeyDoesNotLockTheDeviceOut(t *testing.T) {
	addr, username, private, allow := startOpenSSH(t, "")
	a := newSSHKeysAPI(t)
	a.device.addr = addr
	k := a.addKey("tunnels", "laptop", "long enough")
	a.setLogin("tunnels", k, username)
	remove := allow(k.PublicKey)
	token, _ := a.login("tunnels")
	answer := map[string]any{"type": "answers", "answers": []string{"long enough"}}
	p, f := a.openTab(token, "prompt")
	require.Equal(t, "prompt", f["type"], f)
	p.send(answer)
	f = p.next("", "ready", "error", "auth_required")
	require.Equal(t, "ready", f["type"], f)
	assert.Equal(t, "laptop", f["key_name"])

	remove()
	var pages []*page
	for range 5 {
		p, f := a.openTab(token, "prompt")
		require.Equal(t, "prompt", f["type"], f)
		pages = append(pages, p)
	}
	for _, p := range pages {
		p.send(answer)
	}
	for _, p := range pages {
		f := p.next("", "ready", "error", "auth_required")
		require.Equal(t, "auth_required", f["type"], f)
	}
	letsIn(t, addr, username, private)
}

// What somebody types or picks is tried each time, however quick they are.
func TestQuickSignInsByHandDoNotLockTheDeviceOut(t *testing.T) {
	for _, name := range []string{"key", "password"} {
		for _, tabs := range []string{"one after the other", "at once"} {
			t.Run(name+" "+tabs, func(t *testing.T) {
				t.Parallel() // each waits for some seconds
				addr, username, private, _ := startOpenSSH(t, "")
				a := newSSHKeysAPI(t)
				a.device.addr = addr
				auth := map[string]any{"type": "auth", "username": "root", "password": "wrong"}
				if name == "key" {
					auth = map[string]any{"type": "auth", "username": username, "key_id": a.addKey("tunnels", "laptop", "").ID}
				}
				token, _ := a.login("tunnels")
				refused := func(p *page) {
					f := p.next("", "ready", "error", "auth_required")
					require.Equal(t, "auth_required", f["type"], f)
					require.Equal(t, "refused", f["reason"], f)
				}
				var pages []*page
				for range 5 {
					p, f := a.openTab(token)
					require.Equal(t, "auth_required", f["type"], f)
					p.send(auth)
					if tabs == "at once" {
						pages = append(pages, p)
					} else {
						refused(p)
					}
				}
				for _, p := range pages {
					refused(p)
				}
				letsIn(t, addr, username, private)
			})
		}
	}
}
