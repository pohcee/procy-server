package dispatch

import (
	"context"
	"io"
	"net"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/ssh"

	errors2 "github.com/pohcee/procy-server/server/api/errors"
	"github.com/pohcee/procy-server/server/billing"
	"github.com/pohcee/procy-server/server/clients"
	"github.com/pohcee/procy-server/server/metering"
	"github.com/pohcee/procy-server/server/tunnelactivity"
	"github.com/pohcee/procy-server/share/tenant"
	"github.com/pohcee/procy-server/share/test"
)

// channelConn opens channels that greet and echo, or fail to open with openErr; it records the targets.
type channelConn struct {
	*test.ConnMock
	openErr error
	result  []byte // the device's procy-connect-result on every channel; nil: none
	targets []string
	kinds   []string
}

type pipeChannel struct {
	ssh.Channel
	net.Conn
}

func (c pipeChannel) Read(p []byte) (int, error)  { return c.Conn.Read(p) }
func (c pipeChannel) Write(p []byte) (int, error) { return c.Conn.Write(p) }
func (c pipeChannel) Close() error                { return c.Conn.Close() }

func (c *channelConn) OpenChannel(kind string, extra []byte) (ssh.Channel, <-chan *ssh.Request, error) {
	c.targets = append(c.targets, string(extra))
	c.kinds = append(c.kinds, kind)
	if c.openErr != nil {
		return nil, nil, c.openErr
	}
	a, b := net.Pipe()
	go func() {
		defer b.Close()
		_, _ = b.Write([]byte("hello"))
		_, _ = io.Copy(b, b)
	}()
	reqs := make(chan *ssh.Request, 1)
	if c.result != nil {
		reqs <- &ssh.Request{Type: "procy-connect-result", Payload: c.result}
	}
	close(reqs)
	return pipeChannel{Conn: a}, reqs, nil
}

type usageWriter struct {
	mu   sync.Mutex
	recs []metering.Record
}

func (w *usageWriter) WriteUsage(_ context.Context, recs []metering.Record) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.recs = append(w.recs, recs...)
	return nil
}

type activityWriter struct{ cs []tunnelactivity.Connection }

func (w *activityWriter) Write(_ context.Context, cs []tunnelactivity.Connection) error {
	w.cs = append(w.cs, cs...)
	return nil
}

type tenantRates struct{ asked []tenant.ID }

func (r *tenantRates) RateFunc(tid tenant.ID) func() int64 {
	r.asked = append(r.asked, tid)
	return func() int64 { return 0 }
}

var streamReq = StreamRequest{Host: "127.0.0.1", Port: 22, Scheme: "ssh", SourceIP: "203.0.113.9", SourcePort: 4711}

// A stream counts as a tunnel does: for the client's tenant, at its rate and in its activity log.
func TestLocalOpenStreamIsAccountedToTheTenant(t *testing.T) {
	conn := &channelConn{ConnMock: test.NewConnMock()}
	cl := clients.New(t).ID("c1").Logger(testLog).Connection(conn).Build()
	cl.Context = tenant.WithID(context.Background(), "org-a")
	repo := clients.NewClientRepository(nil, nil, testLog)
	ctx := tenant.WithID(context.Background(), "org-a")
	require.NoError(t, repo.Save(ctx, cl))
	svc := clients.NewClientService(nil, nil, repo, testLog, nil)
	usage, acts, rates := &usageWriter{}, &activityWriter{}, &tenantRates{}
	meter := metering.New(metering.Options{Node: "node-1", Writer: usage})
	rec := tunnelactivity.New(tunnelactivity.Options{NodeID: "node-1", Writer: acts})
	svc.SetMeter(meter)
	svc.SetTunnelActivity(rec)
	svc.SetTunnelRates(rates)
	d := NewLocal(svc, NewFileGrants(), testLog)

	s, err := d.OpenStream(ctx, "c1", streamReq)
	require.NoError(t, err)
	_, err = s.Write([]byte("abc"))
	require.NoError(t, err)
	b := make([]byte, 8)
	_, err = io.ReadFull(s, b)
	require.NoError(t, err)
	assert.Equal(t, "helloabc", string(b))
	require.NoError(t, s.Close())
	assert.Equal(t, []string{"127.0.0.1:22"}, conn.targets)
	assert.Equal(t, []tenant.ID{"org-a"}, rates.asked)

	require.NoError(t, meter.Close())
	got := map[metering.Metric]int64{}
	for _, r := range usage.recs {
		assert.Equal(t, tenant.ID("org-a"), r.Tenant)
		for _, dl := range r.Deltas {
			got[dl.Metric] += dl.Value
			if dl.Metric != metering.StreamBytesToUser {
				assert.Equal(t, "c1", dl.Client)
			}
		}
	}
	// it ends here: what it brings toward the user goes on as API bytes, so it counts as stream bytes too
	assert.Equal(t, map[metering.Metric]int64{metering.TunnelBytesToUser: 8, metering.TunnelBytesToDevice: 3,
		metering.StreamBytesToUser: 8}, got)

	rec.Flush(context.Background(), true)
	require.Len(t, acts.cs, 1)
	c := acts.cs[0]
	assert.Equal(t, tenant.ID("org-a"), c.TenantID)
	assert.Equal(t, "c1", c.ClientID)
	assert.Equal(t, tunnelactivity.ProtocolProxy, c.Protocol)
	assert.Equal(t, "ssh", c.Scheme)
	assert.Equal(t, "127.0.0.1:22", c.Remote)
	assert.Equal(t, "203.0.113.9", c.SourceIP)
	assert.Equal(t, 4711, c.SourcePort)
	assert.Empty(t, c.TunnelID)
	assert.NotNil(t, c.EndedAt)
	assert.EqualValues(t, 3, c.BytesToDevice)
	assert.EqualValues(t, 8, c.BytesToUser)

	// another tenant can't reach it
	_, err = d.OpenStream(tenant.WithID(context.Background(), "org-b"), "c1", streamReq)
	assert.ErrorIs(t, err, ErrClientNotConnected)
	assert.Len(t, conn.targets, 1)
}

func TestLocalOpenStreamErrors(t *testing.T) {
	conn := &channelConn{ConnMock: test.NewConnMock()}
	cl := clients.New(t).ID("c1").Logger(testLog).Connection(conn).Build()
	off := clients.New(t).ID("off").Logger(testLog).Build()
	off.SetConnection(nil)
	d, _ := newLocal(t, cl, off)
	ctx := defaultCtx()

	for _, id := range []string{"unknown", "off"} {
		_, err := d.OpenStream(ctx, id, streamReq)
		assert.ErrorIs(t, err, ErrClientNotConnected, id)
	}
	conn.openErr = &ssh.OpenChannelError{Reason: ssh.Prohibited, Message: `not allowed with "tunnel_allowed" config`}
	_, err := d.OpenStream(ctx, "c1", streamReq)
	assert.ErrorIs(t, err, ErrTargetNotAllowed)
	conn.openErr = &ssh.OpenChannelError{Reason: ssh.ConnectionFailed}
	_, err = d.OpenStream(ctx, "c1", streamReq)
	assert.ErrorIs(t, err, ErrTargetUnreachable)
	conn.openErr = io.EOF
	_, err = d.OpenStream(ctx, "c1", streamReq)
	assert.ErrorIs(t, err, ErrClientNotConnected, "the connection ended")

	conn.openErr, conn.targets = nil, nil
	var ae errors2.APIError
	for _, bad := range []StreamRequest{
		{Port: 22}, {Host: "a"}, {Host: "a", Port: 65536}, {Host: "a/udp", Port: 22}, {Host: "a b", Port: 22}, {Host: "[::1]", Port: 22},
		{Host: strings.Repeat("a", 256), Port: 22}, {Host: "a", Port: 22, Scheme: strings.Repeat("s", 51)},
	} {
		_, err = d.OpenStream(ctx, "c1", bad)
		require.ErrorAs(t, err, &ae, "%+v", bad)
		assert.Equal(t, http.StatusBadRequest, ae.HTTPStatus)
	}
	d.SetTransferGuard(capGuard{})
	_, err = d.OpenStream(ctx, "c1", streamReq)
	require.ErrorAs(t, err, &ae)
	assert.Equal(t, http.StatusForbidden, ae.HTTPStatus)
	assert.Equal(t, billing.ErrCodeTransferLimit, ae.ErrCode)
	assert.Empty(t, conn.targets, "nothing was opened")

	d.SetTransferGuard(nil)
	cctx, cancel := context.WithTimeout(ctx, time.Minute)
	s, err := d.OpenStream(cctx, "c1", StreamRequest{Host: "::1", Port: 22})
	require.NoError(t, err)
	assert.Equal(t, []string{"[::1]:22"}, conn.targets)
	cancel()
	require.Eventually(t, func() bool { _, err := s.Write([]byte("x")); return err != nil }, time.Second, time.Millisecond)
}
