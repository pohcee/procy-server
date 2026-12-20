package clienttunnel

import (
	"context"
	"io"
	"net"
	"net/netip"
	"sync"
	"sync/atomic"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/pohcee/procy-server/server/metering"
	"github.com/pohcee/procy-server/server/tunnelactivity"
	"github.com/pohcee/procy-server/share/comm"
	"github.com/pohcee/procy-server/share/logger"
	"github.com/pohcee/procy-server/share/models"
)

var udpReadTimeout = time.Second

// maxUDPFlows bounds the flows a UDP tunnel records at once; datagrams of further sources still pass, unrecorded.
const maxUDPFlows = 4096

// flowSweepEvery is how often flows are checked for tunnelactivity.FlowIdle.
const flowSweepEvery = 10 * time.Second

type tunnelUDP struct {
	*logger.Logger
	models.Remote
	sshConn     ssh.Conn
	acl         atomic.Pointer[TunnelACL] // parsed Remote.ACL field
	idleTimeout time.Duration
	readTimeout time.Duration         // udpReadTimeout when made
	bytes       *metering.TunnelBytes // nil: not metered
	toUser      *throttle             // nil: not limited
	toDevice    *throttle

	conn    *net.UDPConn
	channel *comm.UDPChannel
	done    chan struct{}
	cancel  func()

	mtx        sync.Mutex
	lastActive time.Time

	// activity records the flows (tunnel activity); nil: not recorded
	activity *tunnelactivity.Tunnel
	// used counts a new flow the ACL let in (public-port use); nil: not counted. It never blocks.
	used      func()
	flowIdle  time.Duration // tunnelactivity.FlowIdle (shorter in tests)
	flowSweep time.Duration // flowSweepEvery (shorter in tests)
	flowsMu   sync.Mutex
	flows     map[netip.AddrPort]*udpFlow
	// endReason is why the flows ended by Terminate end (EndPublicPorts…); nil: no reason
	endReason atomic.Pointer[string]
}

// udpFlow is the datagrams of one source address: a recorded connection that ends after flowIdle without any.
type udpFlow struct {
	addr     net.IP // its source
	rec      *tunnelactivity.Conn
	lastSeen atomic.Int64 // unix nanoseconds
	toDevice atomic.Int64
	toUser   atomic.Int64
}

func newTunnelUDP(logger *logger.Logger, ssh ssh.Conn, remote models.Remote, acl *TunnelACL) *tunnelUDP {
	t := &tunnelUDP{
		Logger:      logger,
		Remote:      remote,
		sshConn:     ssh,
		done:        make(chan struct{}),
		lastActive:  time.Now(),
		idleTimeout: time.Duration(remote.IdleTimeoutMinutes) * time.Minute,
		readTimeout: udpReadTimeout,
		flowIdle:    tunnelactivity.FlowIdle,
		flowSweep:   flowSweepEvery,
	}
	t.SetACL(acl)
	return t
}

func (t *tunnelUDP) Start(ctx context.Context) error {
	t.Logger.Debugf("Starting udp tunnel...")
	remoteAddr := t.Remote.Remote() + "/udp"
	sshChan, reqs, err := t.sshConn.OpenChannel("rport", []byte(remoteAddr))
	if err != nil {
		return err
	}
	go ssh.DiscardRequests(reqs)

	return t.start(ctx, sshChan)
}

func (t *tunnelUDP) start(ctx context.Context, sshChan io.ReadWriter) error {
	a, err := net.ResolveUDPAddr("udp", t.Local())
	if err != nil {
		return err
	}
	conn, err := net.ListenUDP("udp", a)
	if err != nil {
		return err
	}
	t.conn = conn

	ctx, t.cancel = context.WithCancel(ctx)

	t.channel = comm.NewUDPChannel(sshChan)

	go func() {
		err := t.runInbound(ctx)
		if err != nil {
			t.Errorf("Error receiving UDP: %v", err)
		}
	}()
	go func() {
		err := t.runOutbound(ctx)
		if err != nil {
			t.Errorf("Error sending UDP: %v", err)
		}
	}()

	return nil
}

func (t *tunnelUDP) runInbound(ctx context.Context) error {
	defer t.conn.Close()
	defer close(t.done)
	defer t.endFlowsBecause(t.endReasonOf(), func(*udpFlow) bool { return true })
	lastSweep := time.Now()

	const maxMTU = 9012
	buff := make([]byte, maxMTU)
	for {
		select {
		case <-ctx.Done():
			return nil
		default:
		}

		err := t.conn.SetReadDeadline(time.Now().Add(t.readTimeout))
		if err != nil {
			return err
		}

		if t.tracksFlows() && time.Since(lastSweep) >= t.flowSweep {
			lastSweep = time.Now()
			idleBefore := lastSweep.Add(-t.flowIdle).UnixNano()
			t.endFlows(func(f *udpFlow) bool { return f.lastSeen.Load() < idleBefore })
		}

		n, sourceAddr, err := t.conn.ReadFromUDP(buff)
		if e, ok := err.(net.Error); ok && (e.Timeout() || e.Temporary()) {
			continue
		}
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}

		t.setLastActive()

		acl := t.acl.Load()
		if acl != nil {
			if !acl.CheckAccess(sourceAddr.IP) {
				t.Debugf("Access rejected. Remote addr: %s", sourceAddr)
				t.activity.Deny(sourceAddr.IP, "acl")
				continue
			}
		}
		if t.tracksFlows() {
			t.flowIn(sourceAddr, n)
		}

		if err := t.toDevice.take(ctx, n); err != nil {
			return nil
		}
		t.bytes.ToDevice(int64(n))
		err = t.channel.Encode(sourceAddr, buff[:n])
		if err != nil {
			return err
		}
	}
}

func (t *tunnelUDP) runOutbound(ctx context.Context) error {
	for {
		select {
		case <-ctx.Done():
			return nil
		default:
		}

		addr, data, err := t.channel.Decode()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}

		t.setLastActive()

		// an answer to an address the list no longer allows (it changed since the address sent)
		if !t.allowed(addr) {
			continue
		}

		if err := t.toUser.take(ctx, len(data)); err != nil {
			return nil
		}
		t.bytes.ToUser(int64(len(data)))
		if t.tracksFlows() {
			t.flowOut(addr, len(data))
		}
		_, err = t.conn.WriteToUDP(data, addr)
		if err != nil {
			return err
		}
	}
}

func (t *tunnelUDP) Terminate(_ bool) error {
	t.cancel()
	<-t.done

	return nil
}

func (t *tunnelUDP) LastActive() time.Time {
	t.mtx.Lock()
	defer t.mtx.Unlock()

	return t.lastActive
}

func (t *tunnelUDP) setLastActive() {
	t.mtx.Lock()
	defer t.mtx.Unlock()

	t.lastActive = time.Now()
}

// tracksFlows: flows are kept for tunnel activity or public-port use.
func (t *tunnelUDP) tracksFlows() bool {
	return t.activity != nil || t.used != nil
}

// setPortUse counts each new flow the ACL lets in with used("udp"); set before Start.
func (t *tunnelUDP) setPortUse(used func(protocol string)) {
	t.used = func() { used(models.ProtocolUDP) }
}

// SetACL puts acl in force and ends the flows of the addresses it doesn't allow (recorded with EndACLChanged); the
// device's answers to those addresses are dropped from then on.
func (t *tunnelUDP) SetACL(acl *TunnelACL) {
	t.acl.Store(acl)
	if acl == nil {
		return
	}
	t.endFlowsBecause(func() string { return EndACLChanged }, func(f *udpFlow) bool { return !acl.CheckAccess(f.addr) })
}

// allowed says whether the list in force lets addr in (and the device's answers out to it).
func (t *tunnelUDP) allowed(addr *net.UDPAddr) bool {
	acl := t.acl.Load()
	return acl == nil || (addr != nil && acl.CheckAccess(addr.IP))
}

func flowKey(a *net.UDPAddr) netip.AddrPort {
	ap := a.AddrPort()
	return netip.AddrPortFrom(ap.Addr().Unmap(), ap.Port())
}

// flowIn counts a datagram of n bytes from src toward the device, opening src's flow when it has none.
func (t *tunnelUDP) flowIn(src *net.UDPAddr, n int) {
	k := flowKey(src)
	now := time.Now().UnixNano()
	t.flowsMu.Lock()
	f, ok := t.flows[k]
	if !ok {
		if len(t.flows) >= maxUDPFlows {
			t.flowsMu.Unlock()
			t.activity.Drop()
			return
		}
		if t.flows == nil {
			t.flows = map[netip.AddrPort]*udpFlow{}
		}
		f = &udpFlow{addr: src.IP, rec: t.activity.Open(src.IP, src.Port)}
		if t.used != nil {
			t.used()
		}
		f.lastSeen.Store(now)
		t.flows[k] = f
	}
	t.flowsMu.Unlock()
	f.lastSeen.Store(now)
	f.toDevice.Add(int64(n))
}

// flowOut counts a datagram of n bytes toward the user at dst, when dst has a flow.
func (t *tunnelUDP) flowOut(dst *net.UDPAddr, n int) {
	if dst == nil {
		return
	}
	k := flowKey(dst)
	t.flowsMu.Lock()
	f := t.flows[k]
	t.flowsMu.Unlock()
	if f != nil {
		f.lastSeen.Store(time.Now().UnixNano())
		f.toUser.Add(int64(n))
	}
}

// endFlows ends the flows for which end is true.
func (t *tunnelUDP) endFlows(end func(*udpFlow) bool) {
	t.endFlowsBecause(func() string { return "" }, end)
}

// endReasonOf is the reason of the flows Terminate ends, read when they end.
func (t *tunnelUDP) endReasonOf() func() string {
	return func() string {
		if r := t.endReason.Load(); r != nil {
			return *r
		}
		return ""
	}
}

// setEndReason makes the flows Terminate ends record reason.
func (t *tunnelUDP) setEndReason(reason string) {
	t.endReason.Store(&reason)
}

// openConnections counts the flows (when they are tracked).
func (t *tunnelUDP) openConnections() int {
	t.flowsMu.Lock()
	defer t.flowsMu.Unlock()
	return len(t.flows)
}

// endFlowsBecause ends the flows end selects, recorded with reason() as why ("" for none).
func (t *tunnelUDP) endFlowsBecause(reason func() string, end func(*udpFlow) bool) {
	if !t.tracksFlows() {
		return
	}
	var ended []*udpFlow
	t.flowsMu.Lock()
	for k, f := range t.flows {
		if end(f) {
			ended = append(ended, f)
			delete(t.flows, k)
		}
	}
	t.flowsMu.Unlock()
	why := ""
	if len(ended) > 0 {
		why = reason()
	}
	for _, f := range ended {
		if why != "" {
			f.rec.CloseBecause(time.Unix(0, f.lastSeen.Load()), why, f.toDevice.Load(), f.toUser.Load())
			continue
		}
		f.rec.CloseAt(time.Unix(0, f.lastSeen.Load()), f.toDevice.Load(), f.toUser.Load())
	}
}
