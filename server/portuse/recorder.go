package portuse

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/pohcee/procy-server/share/logger"
	"github.com/pohcee/procy-server/share/tenant"
)

// Defaults of Options.
const (
	DefaultInterval   = time.Minute
	DefaultMaxPending = 10_000
	// writeTimeout bounds one write of a flush.
	writeTimeout = 30 * time.Second
	// warnEvery is the least time between two warnings about failed writes or drops.
	warnEvery = time.Hour
)

// Options configure a Counter.
type Options struct {
	// NodeID goes into the items' keys.
	NodeID string
	Writer Writer
	// Interval is how often Run writes (DefaultInterval when 0).
	Interval time.Duration
	// MaxPending bounds the ports counted between two writes (DefaultMaxPending when 0); a new port past it is
	// dropped and counted.
	MaxPending int
	Log        *logger.Logger
}

type portKey struct {
	tenant   tenant.ID
	port     int
	protocol string
}

// Counter is the Recorder of a node: it counts in memory and writes to the Writer every Interval (Run), so neither
// call ever waits for storage. Items a write failed to take are written again, with the same keys, by the next
// flush. A nil *Counter records nothing.
type Counter struct {
	opts   Options
	prefix string
	seq    atomic.Uint64

	mu      sync.Mutex
	pending map[portKey]*Item
	openers map[openerKey]*OpenerItem
	dropped int64

	flushMu     sync.Mutex // one flush at a time; guards retry, retryOpeners and lastWarn
	retry       []Item
	retryOpener []OpenerItem
	lastWarn    time.Time
}

var _ Recorder = (*Counter)(nil)

// New returns a Counter; Run writes what it counts.
func New(o Options) *Counter {
	if o.Interval <= 0 {
		o.Interval = DefaultInterval
	}
	if o.MaxPending <= 0 {
		o.MaxPending = DefaultMaxPending
	}
	b := make([]byte, 6)
	_, _ = rand.Read(b)
	node := o.NodeID
	if len(node) > 100 {
		node = node[:100]
	}
	return &Counter{opts: o, prefix: "port-use:" + node + ":" + hex.EncodeToString(b) + ":", pending: map[portKey]*Item{},
		openers: map[openerKey]*OpenerItem{}}
}

// item returns the pending item of k, nil when the counter is full (the caller holds mu).
func (c *Counter) item(k portKey) *Item {
	it, ok := c.pending[k]
	if ok {
		return it
	}
	if len(c.pending) >= c.opts.MaxPending {
		c.dropped++
		return nil
	}
	it = &Item{Tenant: k.tenant, Port: k.port, Protocol: k.protocol}
	c.pending[k] = it
	return it
}

func key(t tenant.ID, port int, protocol string) portKey {
	if t == "" {
		t = tenant.Default
	}
	return portKey{tenant: t, port: port, protocol: protocol}
}

// Opened implements Recorder.
func (c *Counter) Opened(_ context.Context, o Open) {
	if c == nil || o.Port <= 0 {
		return
	}
	at := o.At.UTC()
	c.mu.Lock()
	defer c.mu.Unlock()
	c.opener(o, at)
	if o.Refused != "" {
		return // nothing opened
	}
	it := c.item(key(o.Tenant, o.Port, o.Protocol))
	if it == nil {
		return
	}
	it.TunnelsOpened++
	if it.FirstOpenedAt == nil || at.Before(*it.FirstOpenedAt) {
		it.FirstOpenedAt = &at
	}
	if it.LastOpenedAt == nil || !at.Before(*it.LastOpenedAt) {
		it.LastOpenedAt = &at
		it.ClientID, it.Scheme, it.OpenedBy = o.ClientID, o.Scheme, validOpenedBy(o.OpenedBy)
	}
}

// opener counts o as an open of its opener (the caller holds mu); the latest open's classification wins.
func (c *Counter) opener(o Open, at time.Time) {
	t := o.Tenant
	if t == "" {
		t = tenant.Default
	}
	k := openerKey{tenant: t, username: o.Username, clientID: o.ClientID, port: o.Port, protocol: o.Protocol}
	it, ok := c.openers[k]
	if !ok {
		if len(c.openers) >= c.opts.MaxPending {
			c.dropped++
			return
		}
		it = &OpenerItem{Tenant: t, Username: o.Username, ClientID: o.ClientID, Port: o.Port, Protocol: o.Protocol}
		c.openers[k] = it
	}
	it.Times++
	if it.LastOpenedAt.IsZero() || !at.Before(it.LastOpenedAt) {
		it.LastOpenedAt = at
		it.OpenedBy, it.ACLClass, it.Refused = validOpenedBy(o.OpenedBy), o.ACLClass, o.Refused
	}
}

// Used implements Recorder.
func (c *Counter) Used(t tenant.ID, port int, protocol string, at time.Time) {
	if c == nil || port <= 0 {
		return
	}
	at = at.UTC()
	c.mu.Lock()
	defer c.mu.Unlock()
	it := c.item(key(t, port, protocol))
	if it == nil {
		return
	}
	it.Connections++
	if it.LastConnectionAt == nil || at.After(*it.LastConnectionAt) {
		it.LastConnectionAt = &at
	}
}

// Run writes what was counted every Interval until ctx is done; Close writes what is left.
func (c *Counter) Run(ctx context.Context) {
	if c == nil {
		return
	}
	tick := time.NewTicker(c.opts.Interval)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
		c.Flush(ctx)
	}
}

// Close writes what was counted, waiting at most 10 s for the Writer.
func (c *Counter) Close() error {
	if c == nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	c.Flush(ctx)
	return nil
}

// Flush writes the items a write failed to take before and what was counted since the last flush, in one write.
func (c *Counter) Flush(ctx context.Context) {
	if c == nil {
		return
	}
	c.flushMu.Lock()
	defer c.flushMu.Unlock()

	c.mu.Lock()
	batch := c.retry
	for _, it := range c.pending {
		it.Key = c.prefix + strconv.FormatUint(c.seq.Add(1), 36)
		batch = append(batch, *it)
	}
	c.pending = map[portKey]*Item{}
	openers := c.retryOpener
	for _, it := range c.openers {
		it.Key = c.prefix + "o" + strconv.FormatUint(c.seq.Add(1), 36)
		openers = append(openers, *it)
	}
	c.openers = map[openerKey]*OpenerItem{}
	dropped := c.dropped
	c.dropped = 0
	c.mu.Unlock()
	c.retry, c.retryOpener = nil, nil

	var err error
	if len(batch) > 0 && c.opts.Writer != nil {
		wctx, cancel := context.WithTimeout(ctx, writeTimeout)
		err = c.opts.Writer.Write(wctx, batch)
		cancel()
		if err != nil {
			if over := len(batch) - c.opts.MaxPending; over > 0 {
				dropped += int64(over)
				batch = batch[over:]
			}
			c.retry = batch
		}
	}
	if ow, ok := c.opts.Writer.(OpenerWriter); ok && len(openers) > 0 {
		wctx, cancel := context.WithTimeout(ctx, writeTimeout)
		oerr := ow.WriteOpeners(wctx, openers)
		cancel()
		if oerr != nil {
			if over := len(openers) - c.opts.MaxPending; over > 0 {
				dropped += int64(over)
				openers = openers[over:]
			}
			c.retryOpener = openers
			if err == nil {
				err = oerr
			}
		}
	}
	c.warn(dropped, err)
}

func (c *Counter) warn(dropped int64, err error) {
	if c.opts.Log == nil || (dropped == 0 && err == nil) {
		return
	}
	now := time.Now()
	if !c.lastWarn.IsZero() && now.Sub(c.lastWarn) < warnEvery {
		return
	}
	c.lastWarn = now
	if err != nil {
		c.opts.Log.Errorf("port use: writing %d port(s) and %d opener(s) failed, retrying: %v", len(c.retry), len(c.retryOpener), err)
	}
	if dropped > 0 {
		c.opts.Log.Infof("warning: port use: %d record(s) dropped (too many ports between two writes)", dropped)
	}
}
