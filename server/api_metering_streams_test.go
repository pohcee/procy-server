package chserver

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/ssh"

	"github.com/pohcee/procy-server/server/clients"
	"github.com/pohcee/procy-server/server/dispatch"
	"github.com/pohcee/procy-server/server/metering"
	"github.com/pohcee/procy-server/share/tenant"
	"github.com/pohcee/procy-server/share/test"
)

// dialChannelConn is a device's connection whose channels reach addr.
type dialChannelConn struct {
	*test.ConnMock
	addr string
}

type dialedChannel struct {
	ssh.Channel
	net.Conn
}

func (c dialedChannel) Read(p []byte) (int, error)  { return c.Conn.Read(p) }
func (c dialedChannel) Write(p []byte) (int, error) { return c.Conn.Write(p) }
func (c dialedChannel) Close() error                { return c.Conn.Close() }
func (c dialedChannel) CloseWrite() error           { return c.Conn.(*net.TCPConn).CloseWrite() }

func (c *dialChannelConn) OpenChannel(string, []byte) (ssh.Channel, <-chan *ssh.Request, error) {
	conn, err := net.Dial("tcp", c.addr)
	if err != nil {
		return nil, nil, err
	}
	reqs := make(chan *ssh.Request)
	close(reqs)
	return dialedChannel{Conn: conn}, reqs, nil
}

// streamingDispatcher opens the streams through the client service, as a node holding the device does.
type streamingDispatcher struct {
	*dialingDispatcher
	open func(ctx context.Context, req dispatch.StreamRequest) (io.ReadWriteCloser, error)
}

func (d *streamingDispatcher) OpenStream(ctx context.Context, _ string, req dispatch.StreamRequest) (io.ReadWriteCloser, error) {
	return d.open(ctx, req)
}

// Release 3, checked first: a terminal on the website counts what the device sends twice, once as tunnel bytes (the
// stream from the device, which comes in) and once as API bytes (the websocket to the browser, which goes out). The
// stream's part is also counted as stream bytes, so that the egress counts it once. Desktops and drives on the website,
// procy connect and agents' HTTP tools take the same way (a stream that ends at the server, then the API).
func TestWebTerminalCountsOnceAsEgress(t *testing.T) {
	a := newTerminalAPI(t)
	target := newSSHTarget(t, map[string]string{"deploy": "s3cret-pw"})
	w := &recWriter{}
	meter := metering.New(metering.Options{Node: "n", Writer: w})
	a.al.meter = meter
	a.al.initRouter()
	srv := httptest.NewServer(a.al.router)
	t.Cleanup(srv.Close)

	svc := clients.NewClientService(nil, nil, clients.NewClientRepository(nil, nil, testLog), testLog, nil)
	svc.SetMeter(meter)
	device := clients.New(t).ID("c1").Logger(testLog).Connection(&dialChannelConn{ConnMock: test.NewConnMock(), addr: target.addr}).Build()
	device.Context = tenant.WithID(context.Background(), "default")
	a.al.dispatcher = &streamingDispatcher{dialingDispatcher: a.device, open: func(ctx context.Context, req dispatch.StreamRequest) (io.ReadWriteCloser, error) {
		return svc.OpenStream(ctx, device, req)
	}}
	a.create("vault", "c1", password("deploy", "s3cret-pw"))

	p, status := dialPage(t, srv.URL, "tunnels", "")
	require.Equal(t, http.StatusSwitchingProtocols, status)
	p.send(openC1())
	p.next("", "ready")
	p.next("ready> ")
	p.typed("some typed text to echo back exit\r")
	p.next("", "exit")
	p.conn.Close()
	a.al.CloseRemoteSessions()

	require.NoError(t, meter.Close())
	var rows []metering.TenantRow
	for _, r := range w.recs {
		require.Equal(t, tenant.ID("default"), r.Tenant)
		for _, d := range r.Deltas {
			rows = append(rows, metering.TenantRow{Tenant: "default", Metric: string(d.Metric), Value: d.Value})
		}
	}
	tot := metering.TenantTotals(rows, nil, time.Time{}, time.Time{}, time.Time{})["default"]
	assert.Positive(t, tot.TunnelBytesToUser, "the device's bytes, as tunnel bytes")
	assert.Positive(t, tot.APIBytesOut, "the browser's bytes, as API bytes")
	assert.Equal(t, tot.TunnelBytesToUser, tot.StreamBytesToUser, "all of them came by a stream that ended here")
	assert.Equal(t, tot.APIBytesOut+tot.TunnelBytesToDevice, tot.EgressBytes, "out once: to the browser and to the device")
	assert.Equal(t, tot.TransferBytes+tot.APIBytesOut-tot.TunnelBytesToUser, tot.EgressBytes,
		"transfer + API bytes would count the device's bytes a second time")
}
