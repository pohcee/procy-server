package connect_test

import (
	"io"
	"net"
	"path/filepath"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/bdd/helpers"
)

// lossyProxy passes connections on to the server. As a load balancer may do, it can drop the client's side of them
// while the server's side stays open.
type lossyProxy struct {
	net.Listener
	mu             sync.Mutex
	client, server []net.Conn
}

func newLossyProxy(t *testing.T, server int) *lossyProxy {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	p := &lossyProxy{Listener: l}
	t.Cleanup(func() { _ = l.Close(); p.dropClients(); p.closeServers(-1) })
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			s, err := net.Dial("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(server)))
			if err != nil {
				_ = c.Close()
				continue
			}
			p.mu.Lock()
			p.client, p.server = append(p.client, c), append(p.server, s)
			p.mu.Unlock()
			go func() { _, _ = io.Copy(s, c) }() // the server isn't told when c ends
			go func() { _, _ = io.Copy(c, s) }()
		}
	}()
	return p
}

func (p *lossyProxy) dropClients() {
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, c := range p.client {
		_ = c.(*net.TCPConn).SetLinger(0)
		_ = c.Close()
	}
}

// closeServers closes the server's side of the first n connections, or of all with -1.
func (p *lossyProxy) closeServers(n int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	for i, s := range p.server {
		if n < 0 || i < n {
			_ = s.Close()
		}
	}
}

func (p *lossyProxy) count() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return len(p.server)
}

// A client that comes back before the server noticed the end of its old connection stays connected when the server
// does notice.
func TestOldConnectionEndsAfterReconnect(t *testing.T) {
	root := helpers.FindProjectRoot(t)
	rport := helpers.Build(t, filepath.Join(root, "cmd/rport"))
	p := helpers.StartPair(t, helpers.Build(t, filepath.Join(root, "cmd/rportd")), rport)
	proxy := newLossyProxy(t, p.ServerPort)
	p.ServerPort = proxy.Addr().(*net.TCPAddr).Port
	c := p.NewClient(rport, "lossy-client")
	c.Configure("")
	c.Start()
	old := proxy.count()

	proxy.dropClients()
	const connected = "Connected to "
	p.WaitFor("the client to come back", 60*time.Second, func() bool { return c.Logged(connected) >= 2 })
	c.WaitConnected()

	state := func() string {
		var cl struct {
			ConnectionState string `json:"connection_state"`
		}
		p.Get("/clients/"+c.ID+"?fields[clients]=connection_state", &cl)
		return cl.ConnectionState
	}
	proxy.closeServers(old)
	require.Never(t, func() bool { return state() != "connected" }, 3*time.Second, 200*time.Millisecond)

	c.Stop()
	proxy.closeServers(-1)
	p.WaitFor("the client to be disconnected", 60*time.Second, func() bool { return state() == "disconnected" })
}
