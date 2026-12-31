package tunnelactivity

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"net"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/pohcee/procy-server/share/logger"
	"github.com/pohcee/procy-server/share/tenant"
)

// Defaults of Options.
const (
	DefaultFlushInterval = 2 * time.Second
	DefaultQueueSize     = 10_000
	DefaultMaxDenyGroups = 10_000
	// MaxDenyGroupsPerTunnel bounds the groups of one tunnel in a window: further sources denied by the tunnel in
	// that window are counted into one group of OverflowSource, so a flood of (spoofable, for UDP) sources against
	// one tunnel neither fills the groups of every other tunnel nor goes unseen.
	MaxDenyGroupsPerTunnel = 200
	// writeBatch is the most connections per Writer.Write (ingest_tunnel_connections takes up to 1000).
	writeBatch = 500
	// warnEvery is the least time between two warnings about drops or failed writes.
	warnEvery = time.Minute
	// maxReason caps a reason's length (the ingest function takes 200 characters).
	maxReason = 200
)

// Options configure a Recorder.
type Options struct {
	// NodeID is the node the recorded connections went through.
	NodeID string
	// Writer stores the connections.
	Writer Writer
	// FlushInterval is how often the queue is written (DefaultFlushInterval when 0).
	FlushInterval time.Duration
	// QueueSize bounds the connections waiting to be written (DefaultQueueSize when 0); when it is full, new ones
	// are dropped and counted.
	QueueSize int
	// MaxDenyGroups bounds the groups of denied attempts being counted (DefaultMaxDenyGroups when 0).
	MaxDenyGroups int
	Log           *logger.Logger
	// Now is the clock (time.Now when nil).
	Now func() time.Time
}

// Recorder records tunnel connections without ever blocking a tunnel: each opened, failed or closed connection is
// put in a bounded queue that Run writes to the Writer every FlushInterval; denied attempts are counted per tunnel,
// source address and DenyWindow, and written once their window is over. A nil *Recorder records nothing.
type Recorder struct {
	opts   Options
	queue  chan Connection
	prefix string // node id and a random part made at start: keys are unique across nodes and restarts
	seq    atomic.Uint64

	dropped atomic.Int64 // since the last warning

	mu      sync.Mutex
	denials map[denyKey]*Connection
	// perTunnel counts the groups of each tunnel and window in denials
	perTunnel map[denyKey]int

	flushMu    sync.Mutex // one flush at a time; guards the fields below
	retry      []Connection
	lastWarn   time.Time
	lastErrLog time.Time
}

type denyKey struct {
	target Target
	ip     string
	window int64
}

// New returns a Recorder; Run writes what it records.
func New(o Options) *Recorder {
	if o.FlushInterval <= 0 {
		o.FlushInterval = DefaultFlushInterval
	}
	if o.QueueSize <= 0 {
		o.QueueSize = DefaultQueueSize
	}
	if o.MaxDenyGroups <= 0 {
		o.MaxDenyGroups = DefaultMaxDenyGroups
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	b := make([]byte, 6)
	_, _ = rand.Read(b)
	node := o.NodeID
	if len(node) > 100 {
		node = node[:100]
	}
	return &Recorder{
		opts:      o,
		queue:     make(chan Connection, o.QueueSize),
		prefix:    node + ":" + hex.EncodeToString(b) + ":",
		denials:   map[denyKey]*Connection{},
		perTunnel: map[denyKey]int{},
	}
}

// NodeID is the node the recorder records for.
func (r *Recorder) NodeID() string {
	if r == nil {
		return ""
	}
	return r.opts.NodeID
}

func (r *Recorder) newKey() string {
	return r.prefix + strconv.FormatUint(r.seq.Add(1), 36)
}

// put queues c, or drops and counts it when the queue is full.
func (r *Recorder) put(c Connection) {
	select {
	case r.queue <- c:
	default:
		r.dropped.Add(1)
	}
}

// Run writes the queue every FlushInterval until ctx is done; Close writes what is left.
func (r *Recorder) Run(ctx context.Context) {
	if r == nil {
		return
	}
	tick := time.NewTicker(r.opts.FlushInterval)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
		r.Flush(ctx, false)
	}
}

// Close writes everything recorded so far, the groups of denials still counting included, waiting at most 10 s for
// the Writer. Connections recorded after Close wait for a Flush that may never come.
func (r *Recorder) Close() error {
	if r == nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	r.Flush(ctx, true)
	return nil
}

// Flush writes the queued connections and the groups of denials whose window is over (all of them with final).
// Connections the Writer failed to take are kept for the next flush, as many as the queue holds.
func (r *Recorder) Flush(ctx context.Context, final bool) {
	if r == nil {
		return
	}
	r.flushMu.Lock()
	defer r.flushMu.Unlock()

	batch := r.retry
	r.retry = nil
drain:
	for {
		select {
		case c := <-r.queue:
			batch = append(batch, c)
		default:
			break drain
		}
	}
	batch = append(batch, r.endedDenials(final)...)
	batch = coalesce(batch)
	if r.opts.Writer == nil {
		batch = nil
	}

	for len(batch) > 0 {
		n := min(len(batch), writeBatch)
		if err := r.opts.Writer.Write(ctx, batch[:n]); err != nil {
			r.keepForRetry(batch)
			if r.opts.Log != nil && (r.lastErrLog.IsZero() || r.opts.Now().Sub(r.lastErrLog) >= warnEvery || final) {
				r.lastErrLog = r.opts.Now()
				r.opts.Log.Errorf("tunnel activity: writing %d connection(s) failed, retrying: %v", len(r.retry), err)
			}
			break
		}
		batch = batch[n:]
	}

	if d := r.dropped.Load(); d > 0 && r.opts.Log != nil && (r.lastWarn.IsZero() || r.opts.Now().Sub(r.lastWarn) >= warnEvery || final) {
		r.dropped.Add(-d)
		r.lastWarn = r.opts.Now()
		r.opts.Log.Infof("warning: tunnel activity: %d connection record(s) dropped (the queue, the groups of denials or a UDP tunnel's flows were full)", d)
	}
}

// keepForRetry keeps batch for the next flush, dropping the oldest beyond the queue size.
func (r *Recorder) keepForRetry(batch []Connection) {
	if over := len(batch) - r.opts.QueueSize; over > 0 {
		r.dropped.Add(int64(over))
		batch = batch[over:]
	}
	r.retry = append([]Connection(nil), batch...)
}

// coalesce keeps one write per key: the last one, unless an earlier one has ended it (a write that ended a
// connection is never replaced by one that didn't). Order follows each key's first write.
func coalesce(batch []Connection) []Connection {
	if len(batch) < 2 {
		return batch
	}
	at := make(map[string]int, len(batch))
	out := batch[:0:0]
	for _, c := range batch {
		i, ok := at[c.Key]
		if !ok {
			at[c.Key] = len(out)
			out = append(out, c)
			continue
		}
		if out[i].EndedAt == nil || c.EndedAt != nil {
			out[i] = c
		}
	}
	return out
}

// endedDenials takes the groups of denials whose window is over (all with final).
func (r *Recorder) endedDenials(final bool) []Connection {
	now := r.opts.Now()
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []Connection
	for k, c := range r.denials {
		if final || !now.Before(time.Unix(0, k.window).Add(DenyWindow)) {
			out = append(out, *c)
			delete(r.denials, k)
			delete(r.perTunnel, denyKey{target: k.target, window: k.window})
		}
	}
	return out
}

// Target is the tunnel a connection reaches.
type Target struct {
	TenantID  tenant.ID
	ClientID  string
	TunnelID  string
	Protocol  Protocol
	Scheme    string
	LocalPort int
	Remote    string
	// Username and Encryption: a person's connection through a sign-in (ProtocolConnect), a browser terminal or a
	// drive; "" for a public port.
	Username   string
	Encryption string
}

// Tunnel is the handle a tunnel records its connections through. A nil *Tunnel records nothing.
type Tunnel struct {
	r *Recorder
	t Target
}

// Tunnel returns the handle of the tunnel t; nil when r is nil.
func (r *Recorder) Tunnel(t Target) *Tunnel {
	if r == nil {
		return nil
	}
	if t.TenantID == "" {
		t.TenantID = tenant.Default
	}
	if t.Protocol == "" {
		t.Protocol = ProtocolTCP
	}
	return &Tunnel{r: r, t: t}
}

// WithProtocol returns the handle of the same tunnel for connections over p (a tunnel with TCP and UDP).
func (t *Tunnel) WithProtocol(p Protocol) *Tunnel {
	if t == nil {
		return nil
	}
	c := *t
	c.t.Protocol = p
	return &c
}

// WithPerson returns the handle for connections a person opened through a sign-in, with their encryption
// (EncryptionDevice or EncryptionServer).
func (t *Tunnel) WithPerson(username, encryption string) *Tunnel {
	if t == nil {
		return nil
	}
	c := *t
	c.t.Username, c.t.Encryption = username, encryption
	return &c
}

func (t *Tunnel) connection(ip net.IP, port int, status Status) Connection {
	return Connection{
		Key:        t.r.newKey(),
		TenantID:   t.t.TenantID,
		NodeID:     t.r.opts.NodeID,
		ClientID:   t.t.ClientID,
		TunnelID:   t.t.TunnelID,
		Protocol:   t.t.Protocol,
		Scheme:     t.t.Scheme,
		LocalPort:  t.t.LocalPort,
		Remote:     t.t.Remote,
		SourceIP:   ip.String(),
		Username:   t.t.Username,
		Encryption: t.t.Encryption,
		SourcePort: port,
		Status:     status,
		Attempts:   1,
		StartedAt:  t.r.opts.Now().UTC(),
	}
}

// Open records an allowed connection from ip and port and returns its handle, which ends it.
func (t *Tunnel) Open(ip net.IP, port int) *Conn {
	return t.OpenKey(ip, port, "")
}

// OpenKey is Open with the connection's key given by the caller (a person's connection: the connection id the API
// process made); "" makes one as Open does. The key must be unique in the tenant.
func (t *Tunnel) OpenKey(ip net.IP, port int, key string) *Conn {
	if t == nil || ip == nil {
		return nil
	}
	c := &Conn{r: t.r, c: t.connection(ip, port, StatusAllowed)}
	if key != "" {
		c.c.Key = key
	}
	t.r.put(c.c)
	return c
}

// Deny records an attempt from ip that the ACL turned away; attempts of one address to the tunnel are counted
// into one record per DenyWindow.
func (t *Tunnel) Deny(ip net.IP, reason string) {
	if t == nil || ip == nil {
		return
	}
	r := t.r
	now := r.opts.Now().UTC()
	k := denyKey{target: t.t, ip: ip.String(), window: now.Truncate(DenyWindow).UnixNano()}
	r.mu.Lock()
	defer r.mu.Unlock()
	if c, ok := r.denials[k]; ok {
		c.Attempts++
		end := now
		c.EndedAt = &end
		return
	}
	tk := denyKey{target: t.t, window: k.window}
	if r.perTunnel[tk] >= MaxDenyGroupsPerTunnel {
		k.ip, reason = OverflowSource, "acl: more sources than recorded one by one"
		if c, ok := r.denials[k]; ok {
			c.Attempts++
			end := now
			c.EndedAt = &end
			return
		}
		ip = net.ParseIP(OverflowSource)
	}
	if len(r.denials) >= r.opts.MaxDenyGroups {
		r.dropped.Add(1)
		return
	}
	r.perTunnel[tk]++
	c := t.connection(ip, 0, StatusDenied)
	c.StartedAt = now
	c.Reason = clip(reason)
	end := now
	c.EndedAt = &end
	r.denials[k] = &c
}

// OverflowSource is the source of the group that counts a tunnel's denied sources past MaxDenyGroupsPerTunnel in
// a window.
const OverflowSource = "0.0.0.0"

// Conn is the handle of an open connection. A nil *Conn records nothing; only its first Fail or Close counts.
type Conn struct {
	r *Recorder

	mu    sync.Mutex
	c     Connection
	ended bool
	// what went directly between the two ends, beside the server
	directToDevice, directToUser int64
}

// Key is the connection's key ("" for a nil handle).
func (c *Conn) Key() string {
	if c == nil {
		return ""
	}
	return c.c.Key
}

// maxDirect bounds what a device may say that a connection carried.
const maxDirect = 1 << 58

// Direct says that the connection goes directly between its two ends, and how much did so far, as they counted it. The
// connection's end adds it to what went through the server.
func (c *Conn) Direct(bytesToDevice, bytesToUser int64) {
	if c == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.ended {
		return
	}
	c.directToDevice = min(max(bytesToDevice, c.directToDevice), maxDirect)
	c.directToUser = min(max(bytesToUser, c.directToUser), maxDirect)
	if c.c.Path == "" {
		c.c.Path = PathDirect
		c.r.put(c.c)
	}
}

// Fail ends the connection: the node couldn't reach the tunnel's target through the device.
func (c *Conn) Fail(reason string) {
	c.end(time.Time{}, StatusFailed, clip(reason), 0, 0)
}

// Close ends the connection with the bytes it carried.
func (c *Conn) Close(bytesToDevice, bytesToUser int64) {
	c.end(time.Time{}, StatusAllowed, "", bytesToDevice, bytesToUser)
}

// CloseAt is Close for a connection that ended at a time past (a UDP flow ends with its last datagram).
func (c *Conn) CloseAt(at time.Time, bytesToDevice, bytesToUser int64) {
	c.end(at, StatusAllowed, "", bytesToDevice, bytesToUser)
}

// CloseBecause is Close for a connection the server ended, with why (a reason such as "public_ports" or
// "acl_changed"); at is when it ended, zero for now.
func (c *Conn) CloseBecause(at time.Time, reason string, bytesToDevice, bytesToUser int64) {
	c.end(at, StatusAllowed, clip(reason), bytesToDevice, bytesToUser)
}

func (c *Conn) end(at time.Time, status Status, reason string, toDevice, toUser int64) {
	if c == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.ended {
		return
	}
	c.ended = true
	e := c.c
	end := at.UTC()
	if at.IsZero() {
		end = c.r.opts.Now().UTC()
	}
	if end.Before(e.StartedAt) {
		end = e.StartedAt
	}
	e.EndedAt = &end
	e.Status, e.Reason = status, reason
	e.BytesToDevice, e.BytesToUser = max(toDevice, 0)+c.directToDevice, max(toUser, 0)+c.directToUser
	c.r.put(e)
}

func clip(s string) string {
	if len(s) <= maxReason {
		return s
	}
	// keep it valid UTF-8: cut before a continuation byte
	n := maxReason
	for n > 0 && s[n]&0xC0 == 0x80 {
		n--
	}
	return s[:n]
}

// Drop counts a connection the tunnel couldn't record (it is reported with the queue's drops).
func (t *Tunnel) Drop() {
	if t != nil {
		t.r.dropped.Add(1)
	}
}

// Denied records attempts from ip that a client already counted for one minute (a door's entry client sends them
// grouped, share/doors.Denials): one row, not grouped further. Nothing is recorded without a source or attempts.
func (t *Tunnel) Denied(ip net.IP, minute time.Time, attempts int, reason string) {
	if t == nil || ip == nil || attempts <= 0 {
		return
	}
	c := t.connection(ip, 0, StatusDenied)
	c.StartedAt = minute.UTC()
	end := c.StartedAt.Add(DenyWindow)
	c.EndedAt = &end
	c.Attempts = attempts
	c.Reason = clip(reason)
	t.r.put(c)
}
