package clients

import (
	"bufio"
	"context"
	"crypto/tls"
	"fmt"
	"io"
	"net"
	"net/http"
	"strconv"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/ssh"

	"github.com/pohcee/procy-server/server/clients/clienttunnel"
	"github.com/pohcee/procy-server/server/publicports"
	"github.com/pohcee/procy-server/share/models"
	"github.com/pohcee/procy-server/share/test"
)

// REVIEW2: when a device's connection ends, its client context ends and the tunnels stop listening, but an HTTPS
// proxy's own listener is only closed by InternalTunnelProxy.Stop, which nothing calls then (only TerminateTunnel,
// the auto-close and the idle timeout do). The proxy's public port stays taken after the device is gone, so at the
// device's next connect to this process its HTTPS tunnel is not started again ("its port ... is in use") or moves to
// another port. (The listener leak itself predates #96; restore now runs into it on every reconnect.)
func TestReview2ProxyPortStaysTakenAfterTheDeviceLeft(t *testing.T) {
	env := newPortsEnv(t, publicports.Open, 2)
	env.s.tunnelProxyConfig = &clienttunnel.InternalTunnelProxyConfig{Enabled: true,
		CertFile: "../../testdata/certs/tunnels.rport.test.crt", KeyFile: "../../testdata/certs/tunnels.rport.test.key"}
	c := connectedClient(t, "c1")
	ctx, cancel := context.WithCancel(ctxFor(portsOrg))
	c.Context = ctx
	require.NoError(t, env.s.repo.Save(ctx, c))
	scheme := "http"
	r := remoteOn(t, env.pool[0], "", func(r *models.Remote) { r.Scheme, r.HTTPProxy = &scheme, true })
	started, err := env.s.StartClientTunnels(ctx, c, []*models.Remote{r})
	require.NoError(t, err)
	inner := started[0].InternalTunnelProxy.TunnelPort
	t.Cleanup(func() { _ = started[0].InternalTunnelProxy.Stop(context.Background()) })

	cancel() // the connection ended (client_listener cancels the client's context)
	time.Sleep(300 * time.Millisecond)
	innerPort, _ := strconv.Atoi(inner)
	t.Logf("inner tunnel port %d free: %v", innerPort, portFree(innerPort))
	assert.True(t, portFree(env.pool[0]), "the HTTPS proxy's public port is free once its device left")
}

// httpDevice answers every channel with one HTTP response whose body is name.
type httpDevice struct {
	*test.ConnMock
	name string
}

func (d httpDevice) OpenChannel(string, []byte) (ssh.Channel, <-chan *ssh.Request, error) {
	a, b := net.Pipe()
	go func() {
		defer b.Close()
		br := bufio.NewReader(b)
		req, err := http.ReadRequest(br)
		if err != nil {
			return
		}
		_ = req.Body.Close()
		fmt.Fprintf(b, "HTTP/1.1 200 OK\r\nContent-Length: %d\r\nConnection: close\r\n\r\n%s", len(d.name), d.name)
	}()
	reqs := make(chan *ssh.Request)
	close(reqs)
	return &pipeChannel{Conn: a}, reqs, nil
}

// REVIEW2 (pre-existing, made reachable more often by restore): the HTTPS proxy left listening after its device
// left (above) still forwards to its inner tunnel's port on 127.0.0.1. That port went back to the pool; once a tunnel
// of another device takes it, requests to the old proxy's public port (with the old proxy's IP list) reach the other
// device.
func TestReview2LeftoverProxyReachesAnotherDevice(t *testing.T) {
	env := newPortsEnv(t, publicports.Open, 2)
	env.s.tunnelProxyConfig = &clienttunnel.InternalTunnelProxyConfig{Enabled: true,
		CertFile: "../../testdata/certs/tunnels.rport.test.crt", KeyFile: "../../testdata/certs/tunnels.rport.test.key"}
	c1 := connectedClient(t, "c1")
	ctx, cancel := context.WithCancel(ctxFor(portsOrg))
	c1.Context = ctx
	require.NoError(t, env.s.repo.Save(ctx, c1))
	scheme := "http"
	r := remoteOn(t, env.pool[0], "", func(r *models.Remote) { r.Scheme, r.HTTPProxy = &scheme, true })
	started, err := env.s.StartClientTunnels(ctx, c1, []*models.Remote{r})
	require.NoError(t, err)
	inner := started[0].InternalTunnelProxy.TunnelPort
	t.Cleanup(func() { _ = started[0].InternalTunnelProxy.Stop(context.Background()) })
	cancel() // c1's connection ended
	time.Sleep(300 * time.Millisecond)

	// another device gets a tunnel on the freed inner port
	connMock := test.NewConnMock()
	connMock.ReturnOk = true
	c2 := New(t).ID("c2").ClientAuthID("c2-auth").Logger(testLog).Build()
	c2.Connection = httpDevice{connMock, "other-device"}
	c2.Context = ctxFor(portsOrg)
	c2.Tunnels = nil
	require.NoError(t, env.s.repo.Save(c2.GetContext(), c2))
	closeAll(t, env.s, c2)
	r2, err := models.NewRemote(inner + ":127.0.0.1:80")
	require.NoError(t, err)
	_, err = env.s.StartClientTunnels(c2.GetContext(), c2, []*models.Remote{r2})
	require.NoError(t, err)

	hc := &http.Client{Timeout: 5 * time.Second, Transport: &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: true}}} //nolint:gosec // the test certificate
	resp, err := hc.Get("https://127.0.0.1:" + strconv.Itoa(env.pool[0]) + "/")
	if err != nil {
		t.Logf("old proxy port: %v", err)
		return
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	assert.NotEqual(t, "other-device", string(body), "c1's old HTTPS port must not lead to another device")
}
