package clients

import (
	"context"
	"crypto/tls"
	"io"
	"net"
	"net/http"
	"strconv"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/ssh"

	"github.com/pohcee/procy-server/share/models"
	"github.com/pohcee/procy-server/share/test"
)

// hangDevice is a device whose channels take what they are sent and never answer: what a dead connection looks like
// to a request under way.
type hangDevice struct{ *test.ConnMock }

func (hangDevice) OpenChannel(string, []byte) (ssh.Channel, <-chan *ssh.Request, error) {
	a, b := net.Pipe()
	go func() { _, _ = io.Copy(io.Discard, b) }()
	reqs := make(chan *ssh.Request)
	close(reqs)
	return &pipeChannel{Conn: a}, reqs, nil
}

// REVIEW4: a session resumes while a request is under way through the HTTPS proxy of a subdomain tunnel on a port a
// person chose (the usual case after a blip: the request hangs on the dead connection). Stopping the old tunnel takes
// tProxy.Stop's 5 s Shutdown, and only then is its route removed and its port released (Hold/Release); the connect
// waits replacedStopFor (3 s), restores, finds the port held and drops the tunnel for good, although the port is free
// two seconds later.
func TestReview4ResumeDropsABusySubdomainTunnel(t *testing.T) {
	env, f := subdomainEnv(t, 3)
	store := &deviceStore{}
	env.s.repo = NewClientRepositoryWithDB(nil, &hour, store, testLog)
	_ = f

	oldMock := test.NewConnMock()
	oldMock.ReturnOk = true
	oldMock.ReturnRemoteAddr = &net.TCPAddr{IP: net.IPv4(192, 0, 2, 1), Port: 2345}
	ctx1, cancel1 := context.WithCancel(ctxFor(portsOrg))
	defer cancel1()
	c, err := env.s.StartClient(ctx1, "c1-auth", "c1", hangDevice{oldMock}, "", false, resumeReq(), testLog)
	require.NoError(t, err)
	scheme := "http"
	r := remoteOn(t, env.pool[0], "", func(r *models.Remote) {
		r.Scheme, r.HTTPProxy, r.TunnelURL = &scheme, true, "https://12345678.tunnels.rport.test"
	})
	_, err = env.s.StartClientTunnels(ctx1, c, []*models.Remote{r})
	require.NoError(t, err)
	store.mu.Lock()
	store.stored = c
	store.mu.Unlock()

	// a request under way through the old proxy
	go func() {
		hc := &http.Client{Timeout: 20 * time.Second, Transport: &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: true}}} //nolint:gosec // test
		if resp, err := hc.Get("https://127.0.0.1:" + strconv.Itoa(env.pool[0]) + "/"); err == nil {
			resp.Body.Close()
		}
	}()
	time.Sleep(300 * time.Millisecond)

	ctx2, cancel2 := context.WithCancel(ctxFor(portsOrg))
	defer cancel2()
	c2, err := env.s.StartClient(ctx2, "c1-auth", "c1", resumeConn(), "", false, resumeReq(), testLog)
	require.NoError(t, err)
	closeAll(t, env.s, c2)
	assert.Contains(t, tunnelPorts(c2), strconv.Itoa(env.pool[0]), "the subdomain tunnel comes back on its port after the resume")
	time.Sleep(3 * time.Second) // the old stop ends
}
