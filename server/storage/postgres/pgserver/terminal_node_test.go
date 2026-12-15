package pgserver

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/ssh"

	"github.com/pohcee/procy-server/server/clientsauth"
	pgclientauth "github.com/pohcee/procy-server/server/storage/postgres/clientauth"
	"github.com/pohcee/procy-server/server/storage/postgres/pgtest"
	"github.com/pohcee/procy-server/share/tenant"
)

// echoShells is an SSH server that accepts everyone and sends back what is typed.
func echoShells(t *testing.T) int {
	_, key, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	signer, err := ssh.NewSignerFromKey(key)
	require.NoError(t, err)
	config := &ssh.ServerConfig{PasswordCallback: func(ssh.ConnMetadata, []byte) (*ssh.Permissions, error) { return nil, nil }}
	config.AddHostKey(signer)
	l, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	t.Cleanup(func() { l.Close() })
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go func() {
				_, channels, reqs, err := ssh.NewServerConn(c, config)
				if err != nil {
					return
				}
				go ssh.DiscardRequests(reqs)
				for n := range channels {
					ch, reqs, err := n.Accept()
					if err != nil {
						return
					}
					go func() {
						for r := range reqs {
							_ = r.Reply(true, nil)
						}
					}()
					go func() { _, _ = io.Copy(ch, ch) }()
				}
			}()
		}
	}()
	return l.Addr().(*net.TCPAddr).Port
}

// Suspending an organization ends its open terminals, not only its requests.
func TestSuspendedOrganizationLosesItsTerminals(t *testing.T) {
	if testing.Short() {
		t.Skip("waits for the check that runs every 30 s")
	}
	d := pgtest.New(t)
	ctx := tenant.WithID(t.Context(), "a")
	seedTenants(t, d)
	_, err := pgclientauth.New(d.App).Add(ctx, &clientsauth.ClientAuth{ID: peerAuthID, Password: peerAuthPass})
	require.NoError(t, err)
	listen := freeAddr(t)
	h := startNodeOn(t, d, nodeSettings{role: "all", listen: listen})
	connectClient(t, listen, "127.0.0.1")
	token := h.login(t, "alice")
	require.Eventually(t, func() bool { return clientState(t, h, token) == "connected" }, 20*time.Second, 100*time.Millisecond)

	conn, resp, err := websocket.DefaultDialer.Dial(strings.Replace(h.base, "http://", "ws://", 1)+"/ws/remote-sessions?access_token="+token, nil)
	require.NoError(t, err)
	resp.Body.Close()
	defer conn.Close()
	next := func(want string) map[string]any {
		t.Helper()
		require.NoError(t, conn.SetReadDeadline(time.Now().Add(time.Minute)))
		for {
			kind, data, err := conn.ReadMessage()
			require.NoError(t, err)
			if kind == websocket.BinaryMessage {
				if want == "output" {
					return map[string]any{"data": string(data)}
				}
				continue
			}
			var f map[string]any
			require.NoError(t, json.Unmarshal(data, &f))
			if f["type"] != "status" {
				require.Equal(t, want, f["type"], "%v", f)
				return f
			}
		}
	}
	require.NoError(t, conn.WriteJSON(map[string]any{"type": "open", "client_id": peerClientID, "kind": "ssh", "cols": 80, "rows": 24,
		"username": "u", "password": "p", "host": "127.0.0.1", "port": echoShells(t)}))
	next("ready")
	require.NoError(t, conn.WriteMessage(websocket.BinaryMessage, []byte(strconv.Itoa(42))))
	assert.Equal(t, "42", next("output")["data"])

	d.Owner.MustExec("UPDATE tenants SET status = 'suspended' WHERE id = 'a'")
	code, _ := h.do(t, http.MethodGet, "/clients", token, nil)
	assert.Equal(t, http.StatusUnauthorized, code)
	assert.Equal(t, "access_lost", next("exit")["reason"])
}
