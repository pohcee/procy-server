package clienttunnel

import (
	"context"
	"encoding/json"
	"fmt"
	"sync/atomic"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/hashicorp/go-multierror"
	"github.com/pkg/errors"

	"github.com/pohcee/procy-server/server/metering"
	"github.com/pohcee/procy-server/server/tunnelactivity"
	"github.com/pohcee/procy-server/share/logger"
	"github.com/pohcee/procy-server/share/models"
	"github.com/pohcee/procy-server/share/tenant"
)

// ErrNotFound is the error for a tunnel its client doesn't have, or no longer has.
var ErrNotFound = errors.New("tunnel not found")

type TunnelProtocol interface {
	Start(ctx context.Context) error
	Terminate(force bool) error
	LastActive() time.Time
	SetACL(*TunnelACL)
}

type MultiProtocolTunnel struct {
	Protocols []TunnelProtocol
}

// Start starts the tunnel; when ctx ends, its byte counting ends.
func (t *Tunnel) Start(ctx context.Context) error {
	if err := t.TunnelProtocol.Start(ctx); err != nil {
		t.Bytes.Close()
		return err
	}
	if t.Bytes != nil {
		t.stopCounting = context.AfterFunc(ctx, t.Bytes.Close)
	}
	return nil
}

// SetPortUse counts the connections (TCP) and flows (UDP) the tunnel's ACL lets in with used(protocol), protocol
// "tcp" or "udp" (public-port use). Set before Start; used must never block.
func (t *Tunnel) SetPortUse(used func(protocol string)) {
	if used == nil {
		return
	}
	protocols := []TunnelProtocol{t.TunnelProtocol}
	if mt, ok := t.TunnelProtocol.(*MultiProtocolTunnel); ok {
		protocols = mt.Protocols
	}
	for _, p := range protocols {
		if u, ok := p.(interface{ setPortUse(func(string)) }); ok {
			u.setPortUse(used)
		}
	}
}

func (mt *MultiProtocolTunnel) Start(ctx context.Context) error {
	for _, tp := range mt.Protocols {
		err := tp.Start(ctx)
		if err != nil {
			return err
		}
	}
	return nil
}

func (mt *MultiProtocolTunnel) Terminate(force bool) error {
	var result error
	for _, tp := range mt.Protocols {
		err := tp.Terminate(force)
		if err != nil {
			result = multierror.Append(result, err)
		}
	}
	return result
}

func (mt *MultiProtocolTunnel) LastActive() time.Time {
	var result time.Time
	for _, tp := range mt.Protocols {
		v := tp.LastActive()
		if v.After(result) {
			result = v
		}
	}
	return result
}

func (mt *MultiProtocolTunnel) SetACL(acl *TunnelACL) {
	for _, tp := range mt.Protocols {
		tp.SetACL(acl)
	}
}

// Why the server ended a tunnel's connections (tunnel activity's reason).
const (
	EndPublicPorts = "public_ports" // the organization's public ports no longer allow the tunnel
	EndACLChanged  = "acl_changed"  // the tunnel's IP list no longer allows the connection's address
)

// protocols are the tunnel's protocols (both of a tcp+udp tunnel).
func (t *Tunnel) protocols() []TunnelProtocol {
	if mt, ok := t.TunnelProtocol.(*MultiProtocolTunnel); ok {
		return mt.Protocols
	}
	return []TunnelProtocol{t.TunnelProtocol}
}

// OpenConnections counts the tunnel's open connections (TCP connections, UDP flows when tracked; those to its
// HTTP proxy when it has one).
func (t *Tunnel) OpenConnections() int {
	if t.InternalTunnelProxy != nil {
		return t.InternalTunnelProxy.openConnections()
	}
	n := 0
	for _, p := range t.protocols() {
		if c, ok := p.(interface{ openConnections() int }); ok {
			n += c.openConnections()
		}
	}
	return n
}

// EndBecause makes the connections that Terminate (and its proxy's Stop) end from now on record reason (one of the
// End constants) in the tunnel activity. Set before Terminate.
func (t *Tunnel) EndBecause(reason string) {
	for _, p := range t.protocols() {
		if c, ok := p.(interface{ setEndReason(string) }); ok {
			c.setEndReason(reason)
		}
	}
	if t.InternalTunnelProxy != nil {
		t.InternalTunnelProxy.setEndReason(reason)
	}
}

// TODO(m-terel): Refactor to use separate models for representation and business logic.
// Tunnel represents active remote proxy connection
type Tunnel struct {
	ID string `json:"id"`

	models.Remote

	TunnelProtocol      `json:"-"`
	InternalTunnelProxy *InternalTunnelProxy `json:"-"`
	CreatedAt           time.Time            `json:"created_at"`
	// TunnelHost is the host name of the server holding the tunnel, set only when several servers share the
	// clients (a cluster); links to the tunnel use it instead of the API's tunnel_host.
	TunnelHost string `json:"tunnel_host,omitempty"`
	// Bytes counts what the tunnel carried, only when usage metering is on (it is omitted otherwise).
	Bytes *metering.TunnelBytes `json:"bytes,omitempty"`
	// LastActivityAt is when the tunnel was last in use as far as it is known (LastActivity), written with the
	// client's state: a tunnel started again after the device reconnects counts its idle timeout from it. Absent in
	// what servers of 0.41 and earlier wrote.
	LastActivityAt *time.Time `json:"last_activity_at,omitempty"`
	// Tenant is the organization the tunnel was opened in (absent in what servers of 0.41 and earlier wrote): a tunnel
	// is never started again in another one.
	Tenant tenant.ID `json:"tenant,omitempty"`
	// stopCounting releases the context hook that ends the counting (set by Start when metered)
	stopCounting func() bool
	// activeSince is the earliest time its activity counts from (LastActivity); zero: its creation
	activeSince time.Time
	// stopProxy (nil: no proxy) stops the tunnel's HTTPS proxy, then releases the tunnel's own port (SetStopProxy)
	stopProxy func()
	// proxyCut makes the proxy's stop cut its open connections at once instead of letting them finish (CutProxy)
	// (an int32, not an atomic.Bool: tunnels are copied as values, as stored)
	proxyCut int32
}

// CutProxy makes the stop of the tunnel's HTTPS proxy that follows cut its open connections at once, instead of
// waiting for requests under way to finish: for a tunnel of a connection that a newer one replaced, whose requests
// can't finish anyway.
func (t *Tunnel) CutProxy() { atomic.StoreInt32(&t.proxyCut, 1) }

// ProxyCut tells whether CutProxy was called.
func (t *Tunnel) ProxyCut() bool { return atomic.LoadInt32(&t.proxyCut) == 1 }

// SetStopProxy makes Terminate call stop first: the HTTPS proxy in front of the tunnel stops accepting, and closes
// its connections, before the tunnel's port goes back to the pool (another device's tunnel may get it).
func (t *Tunnel) SetStopProxy(stop func()) { t.stopProxy = stop }

// StopProxy stops the tunnel's HTTPS proxy and releases the tunnel's port (see SetStopProxy); nothing without a proxy.
func (t *Tunnel) StopProxy() {
	if t.stopProxy != nil {
		t.stopProxy()
	}
}

// SetActiveSince makes at the tunnel's last activity until a connection comes: a tunnel started again keeps the
// activity it had before.
func (t *Tunnel) SetActiveSince(at time.Time) { t.activeSince = at }

// LastActivity is when the tunnel was last in use: now while a connection is open, else the later of its last
// connection's end, the start of its activity (SetActiveSince, else its creation) and the stored LastActivityAt.
// It never goes back.
func (t *Tunnel) LastActivity() time.Time {
	last := t.activeSince
	if last.IsZero() {
		last = t.CreatedAt
	}
	if t.LastActivityAt != nil && t.LastActivityAt.After(last) {
		last = *t.LastActivityAt
	}
	if t.TunnelProtocol != nil {
		if at := t.TunnelProtocol.LastActive(); at.After(last) {
			last = at
		}
	}
	return last
}

// MarshalJSON writes the tunnel with its LastActivity as last_activity_at, once it was started.
func (t *Tunnel) MarshalJSON() ([]byte, error) {
	type plain Tunnel
	p := plain(*t)
	if t.TunnelProtocol != nil {
		at := t.LastActivity().UTC()
		p.LastActivityAt = &at
	}
	return json.Marshal(&p)
}

// Terminate stops the tunnel; once it is stopped its byte counting ends. Its HTTPS proxy, if any, stops first.
func (t *Tunnel) Terminate(force bool) error {
	if t.stopProxy != nil {
		if oc, ok := t.TunnelProtocol.(interface{ openConnections() int }); ok && !force {
			if n := oc.openConnections(); n > 0 {
				return fmt.Errorf("tunnel has %d active connection(s)", n)
			}
		}
		t.stopProxy()
	}
	if err := t.TunnelProtocol.Terminate(force); err != nil {
		return err
	}
	t.Bytes.Close()
	if t.stopCounting != nil {
		t.stopCounting()
	}
	return nil
}

func NewTunnel(logger *logger.Logger, ssh ssh.Conn, id string, remote models.Remote, acl *TunnelACL) (*Tunnel, error) {
	return NewMeteredTunnel(logger, ssh, id, remote, acl, nil)
}

// NewMeteredTunnel is NewTunnel counting the tunnel's bytes in bytes (nil: not counted). The counting ends when the
// tunnel is terminated or the context it was started with ends.
func NewMeteredTunnel(logger *logger.Logger, ssh ssh.Conn, id string, remote models.Remote, acl *TunnelACL, bytes *metering.TunnelBytes) (*Tunnel, error) {
	return NewLimitedTunnel(logger, ssh, id, remote, acl, bytes, nil)
}

// NewLimitedTunnel is NewMeteredTunnel limiting each connection of the tunnel to rate in each direction (nil: not
// limited; a TCP connection and the UDP datagrams each have their own token buckets).
func NewLimitedTunnel(logger *logger.Logger, ssh ssh.Conn, id string, remote models.Remote, acl *TunnelACL, bytes *metering.TunnelBytes, rate RateFunc) (*Tunnel, error) {
	return NewRecordedTunnel(logger, ssh, id, remote, acl, bytes, rate, nil)
}

// NewRecordedTunnel is NewLimitedTunnel recording each connection (TCP) and flow (UDP) of the tunnel through
// activity (nil: not recorded; tunnel activity).
func NewRecordedTunnel(logger *logger.Logger, ssh ssh.Conn, id string, remote models.Remote, acl *TunnelACL, bytes *metering.TunnelBytes, rate RateFunc, activity *tunnelactivity.Tunnel) (*Tunnel, error) {
	logger = logger.Fork("tunnel#%s:%s", id, remote)
	logger.Debugf("new tunnel with remote = %s", remote)

	var tunnelProtocol TunnelProtocol
	switch remote.Protocol {
	case models.ProtocolUDP:
		u := newTunnelUDP(logger, ssh, remote, acl)
		u.bytes, u.toUser, u.toDevice = bytes, newThrottle(rate), newThrottle(rate)
		u.activity = activity.WithProtocol(tunnelactivity.ProtocolUDP)
		tunnelProtocol = u
	case models.ProtocolTCP:
		t := newTunnelTCP(logger, ssh, remote, acl)
		t.bytes, t.rate = bytes, rate
		t.activity = activity.WithProtocol(tunnelactivity.ProtocolTCP)
		tunnelProtocol = t
	case models.ProtocolTCPUDP:
		t := newTunnelTCP(logger, ssh, remote, acl)
		t.bytes, t.rate = bytes, rate
		t.activity = activity.WithProtocol(tunnelactivity.ProtocolTCP)
		u := newTunnelUDP(logger, ssh, remote, acl)
		u.bytes, u.toUser, u.toDevice = bytes, newThrottle(rate), newThrottle(rate)
		u.activity = activity.WithProtocol(tunnelactivity.ProtocolUDP)
		tunnelProtocol = &MultiProtocolTunnel{Protocols: []TunnelProtocol{t, u}}
	default:
		bytes.Close()
		return nil, errors.Errorf("unsupported protocol %q", remote.Protocol)
	}

	return &Tunnel{
		Remote:         remote,
		ID:             id,
		TunnelProtocol: tunnelProtocol,
		CreatedAt:      time.Now(),
		Bytes:          bytes,
	}, nil
}
