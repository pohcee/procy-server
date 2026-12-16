package pgserver

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/server/clients/clientdata"
	"github.com/pohcee/procy-server/server/clientsauth"
	"github.com/pohcee/procy-server/server/dispatch"
	"github.com/pohcee/procy-server/server/peer"
	pgclientauth "github.com/pohcee/procy-server/server/storage/postgres/clientauth"
	"github.com/pohcee/procy-server/server/storage/postgres/pgtest"
	"github.com/pohcee/procy-server/share/tenant"
)

type fakeRenewals struct {
	ago   time.Duration
	found bool
	err   error
	asked int
}

func (f *fakeRenewals) SinceRenewal(context.Context, string, time.Duration) (time.Duration, bool, error) {
	f.asked++
	return f.ago, f.found, f.err
}

func TestJustConnected(t *testing.T) {
	ago := func(d time.Duration) *time.Duration { return &d }
	for name, tc := range map[string]struct {
		offline *time.Duration // nil: shown connected
		r       fakeRenewals
		want    bool
		asked   int
	}{
		"its session ended, the news is on its way": {nil, fakeRenewals{}, true, 1},
		"its node died": {nil, fakeRenewals{ago: 25 * time.Second, found: true}, true, 1},
		"its node died, and others have it not back":  {nil, fakeRenewals{ago: 55 * time.Second, found: true}, false, 1},
		"its lease ran out":                           {nil, fakeRenewals{ago: 2 * time.Minute, found: true}, false, 1},
		"the registry fails":                          {nil, fakeRenewals{err: errors.New("down")}, true, 1},
		"just disconnected":                           {ago(5 * time.Second), fakeRenewals{}, true, 1},
		"just disconnected, the node's clock is fast": {ago(-5 * time.Second), fakeRenewals{}, true, 1},
		"the sweep found it lost just now":            {ago(5 * time.Second), fakeRenewals{ago: 3 * time.Minute, found: true}, false, 1},
		"long offline":                                {ago(time.Minute), fakeRenewals{}, false, 0},
	} {
		c := &clientdata.Client{ID: "c1"}
		if tc.offline != nil {
			at := clientdata.Now().Add(-*tc.offline)
			c.SetDisconnectedAt(&at)
		}
		assert.Equal(t, tc.want, justConnected(context.Background(), c, &tc.r), name)
		assert.Equal(t, tc.asked, tc.r.asked, name)
	}
}

// balancer passes connections on to one address at a time, as a load balancer in front of the nodes does.
type balancer struct {
	ln    net.Listener
	mu    sync.Mutex
	to    string
	conns []net.Conn
}

// set passes new connections on to addr and breaks the present ones, as the end of the process they led to does (a
// node stopped within the test leaves them open).
func (b *balancer) set(addr string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.to = addr
	for _, c := range b.conns {
		c.Close()
	}
	b.conns = nil
}

func newBalancer(t *testing.T, to string) *balancer {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	t.Cleanup(func() { ln.Close() })
	b := &balancer{ln: ln, to: to}
	go func() {
		for {
			in, err := ln.Accept()
			if err != nil {
				return
			}
			b.mu.Lock()
			to := b.to
			b.conns = append(b.conns, in)
			b.mu.Unlock()
			go func() {
				defer in.Close()
				out, err := net.Dial("tcp", to)
				if err != nil {
					return
				}
				defer out.Close()
				go func() {
					_, _ = io.Copy(out, in)
					out.Close()
				}()
				_, _ = io.Copy(in, out)
			}()
		}
	}()
	return b
}

// A rollout: the node holding the client stops, and the client connects to another one some seconds later. Work asked
// for in between, through the API of a third node, waits for it and is done once.
func TestWorkSurvivesTheRestartOfTheClientsNode(t *testing.T) {
	// a client takes 5 to 16 seconds to come back, which is more than the wait covers in every case
	normal := dispatch.DefaultGrace
	dispatch.DefaultGrace.For = 30 * time.Second
	t.Cleanup(func() { dispatch.DefaultGrace = normal })
	d := pgtest.New(t)
	ctx := tenant.WithID(context.Background(), tenant.Default)
	require.NoError(t, AddUser(ctx, d.App, tenant.Default, peerAdmin, testPassword, []string{"Administrators"}))
	_, err := pgclientauth.New(d.App).Add(ctx, &clientsauth.ClientAuth{ID: peerAuthID, Password: peerAuthPass})
	require.NoError(t, err)

	certs := newPeerCerts(t)
	a := startNodeOn(t, d, nodeSettings{nodeID: "node-a", cluster: certs.cluster(t, "node-a", "", peer.RoleAPI)})
	deviceNode := func(id string) (*nodeFixture, string) {
		listen := freeAddr(t)
		return startNodeOn(t, d, nodeSettings{nodeID: id, role: "all", apiOff: true, listen: listen,
			server:  `  used_ports = ["20000-30000"]`,
			cluster: certs.cluster(t, id, freeAddr(t), peer.RoleAPI, peer.RoleDevice)}), listen
	}
	b, listenB := deviceNode("node-b")
	_, listenC := deviceNode("node-c")
	token := a.login(t, peerAdmin)
	lb := newBalancer(t, listenB)
	connectClient(t, lb.ln.Addr().String())
	require.Eventually(t, func() bool { return clientState(t, a, token) == "connected" }, 20*time.Second, 100*time.Millisecond)

	b.stop()
	lb.set(listenC)

	dir := t.TempDir()
	type answer struct {
		code int
		out  map[string]any
	}
	ask := func(method, path string, body any) <-chan answer {
		ch := make(chan answer, 1)
		go func() {
			code, out := a.do(t, method, path, token, body)
			ch <- answer{code, out}
		}()
		return ch
	}
	file := func(name string) string { return filepath.Join(dir, name) }
	start := time.Now()
	single := ask(http.MethodPost, "/clients/"+peerClientID+"/commands", map[string]any{"command": "echo x >> " + file("single"), "timeout_sec": 10})
	multi := ask(http.MethodPost, "/commands", map[string]any{"client_ids": []string{peerClientID}, "command": "echo x >> " + file("multi"), "timeout_sec": 10})
	tunnel := ask(http.MethodPut, "/clients/"+peerClientID+"/tunnels?remote="+echoServer(t)+"&scheme=other", nil)
	for name, ch := range map[string]<-chan answer{"single": single, "multi": multi, "tunnel": tunnel} {
		got := <-ch
		assert.Equal(t, http.StatusOK, got.code, "%s: %v", name, got.out["_raw"])
	}
	t.Logf("answered after %s", time.Since(start))
	for _, name := range []string{"single", "multi"} {
		require.Eventually(t, func() bool { _, err := os.Stat(file(name)); return err == nil }, 20*time.Second, 50*time.Millisecond, name)
	}
	time.Sleep(time.Second)
	for _, name := range []string{"single", "multi"} {
		got, err := os.ReadFile(file(name))
		require.NoError(t, err)
		assert.Equal(t, "x\n", string(got), "%s ran once", name)
	}
	code, out := a.do(t, http.MethodGet, "/clients/"+peerClientID+"?fields[clients]=tunnels", token, nil)
	require.Equal(t, http.StatusOK, code)
	assert.Len(t, out["data"].(map[string]any)["tunnels"], 1, fmt.Sprint(out["_raw"]))
}
