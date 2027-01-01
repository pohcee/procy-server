package directconn

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"sync"
	"time"

	"github.com/pohcee/procy-server/server/cluster"
	"github.com/pohcee/procy-server/server/dispatch"
	"github.com/pohcee/procy-server/share/direct/introduce"
	"github.com/pohcee/procy-server/share/direct/probe"
	"github.com/pohcee/procy-server/share/logger"
	"github.com/pohcee/procy-server/share/tenant"
)

// Client is what the server knows of a device (connected anywhere in the cluster, or as stored).
type Client struct {
	ID, Name    string
	Connected   bool
	Version     int // introduce.DeviceVersion that its client said, or 0
	ConnectedAt time.Time
}

// Clients reads the devices of the organization of ctx.
type Clients interface {
	// Client returns nil without the device.
	Client(ctx context.Context, clientID string) (*Client, error)
	Clients(ctx context.Context) ([]Client, error)
}

// Sender reaches devices (dispatch.Dispatcher).
type Sender interface {
	PutDirect(ctx context.Context, clientID string, s introduce.Settings) (*introduce.State, error)
	DirectCheck(ctx context.Context, clientID string) (*introduce.State, error)
	DirectOffer(ctx context.Context, clientID string, offer introduce.OfferRequest) (*introduce.Answer, error)
}

// Options make a Service.
type Options struct {
	Store   Store
	Clients Clients
	Sender  Sender
	// STUN are the servers that tell a device its outside address, "host:port".
	STUN    []string
	Cluster cluster.Coordinator // nil: cluster.Standalone
	// SyncEvery is how often every device is looked at, for what was missed (default 5 minutes), CheckEvery how old the
	// last check of a device with a tunnel may be then (default 10 minutes).
	SyncEvery, CheckEvery time.Duration
	// Uses returns the devices that other tunnels connect directly, if the server has such; nil: none.
	Uses func(ctx context.Context) (map[string]bool, error)
	Log  *logger.Logger
}

const (
	pushTimeout  = 30 * time.Second
	checkTimeout = 10 * time.Second
	probeTimeout = 4 * time.Second
	retryAfter   = 5 * time.Second
	retries      = 3
	atOnce       = 16
	syncLease    = "direct_sync"
	maxDetail    = 300
	// networkEvery is CheckEvery for a device without a tunnel for web pages.
	networkEvery = time.Hour
	// A device knows that a connection can't be made after 20 seconds.
	soonAfter = 25 * time.Second
	soonEvery = 2 * time.Minute
)

// Service sends every device that takes direct connections its settings: after a connect, after a change, and what was
// missed every SyncEvery. In a cluster every api process does. That is harmless: a device takes the same settings twice
// without a change, and whoever sent settings reads them again afterwards and sends newer ones.
type Service struct {
	o    Options
	life context.Context //nolint:containedctx // the server's: sends run after the call that caused them returned

	mu      sync.Mutex
	sent    map[deviceKey]sent
	running map[deviceKey]bool      // true: once more afterwards
	soon    map[deviceKey]time.Time // when Tried's last check of the device is or was
	slots   chan struct{}

	reach func(ctx context.Context, p probe.Probe, answer string, port int) (bool, error) // tests replace it
}

type deviceKey struct {
	tid tenant.ID
	id  string
}

// sent is what a device was sent on the connection since at.
type sent struct {
	at       int64 // milliseconds: the time went through a database, or not
	settings string
}

// NewService returns a Service; life is the server's context.
func NewService(life context.Context, o Options) (*Service, error) {
	if o.Store == nil || o.Clients == nil || o.Sender == nil {
		return nil, errors.New("direct connections: Store, Clients and Sender are required")
	}
	if o.Cluster == nil {
		o.Cluster = cluster.Standalone{}
	}
	if o.SyncEvery <= 0 {
		o.SyncEvery = 5 * time.Minute
	}
	if o.CheckEvery <= 0 {
		o.CheckEvery = 10 * time.Minute
	}
	if o.Log == nil {
		o.Log = logger.NewLogger("direct", logger.LogOutput{}, logger.LogLevelError)
	}
	return &Service{o: o, life: life, sent: map[deviceKey]sent{}, running: map[deviceKey]bool{}, soon: map[deviceKey]time.Time{}, slots: make(chan struct{}, atOnce),
		reach: func(ctx context.Context, p probe.Probe, answer string, port int) (bool, error) {
			return p.Reach(ctx, answer, port)
		}}, nil
}

// Changed looks at a device now, in the background, and sends it its settings if they changed; clientID "": every device
// of the organization.
func (s *Service) Changed(tid tenant.ID, clientID string) {
	if clientID == "" {
		go s.all(tid, false)
		return
	}
	k := deviceKey{tid, clientID}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, runs := s.running[k]; runs {
		s.running[k] = true
		return
	}
	s.running[k] = false
	go s.run(k)
}

// Connected is Changed for a device that connected to this server.
func (s *Service) Connected(ctx context.Context, clientID string) {
	if tid, err := tenant.FromContext(ctx); err == nil {
		s.Changed(tid, clientID)
	}
}

func (s *Service) run(k deviceKey) {
	ctx := tenant.WithID(s.life, k.tid)
	for failed := 0; ; {
		again, err := s.look(ctx, k)
		if err != nil {
			s.o.Log.Infof("device %s of %s: its settings for direct connections weren't sent: %v", k.id, k.tid, err)
			failed++
			select {
			case <-time.After(retryAfter):
			case <-s.life.Done():
			}
		}
		s.mu.Lock()
		more := s.running[k] || again || (err != nil && failed < retries)
		if !more || s.life.Err() != nil {
			delete(s.running, k)
			s.mu.Unlock()
			return
		}
		s.running[k] = false
		s.mu.Unlock()
	}
}

// settings is what the device is to have.
func (s *Service) settings(org Setting, d Device) introduce.Settings {
	set := introduce.Settings{STUN: s.o.STUN, Forwarded: d.Forwarded}
	if target, keys := d.Target(), org.KeysOf(d); target != "" && len(keys) > 0 {
		set.Target, set.ProgramGroup, set.Keys = target, d.Web.ProgramGroup, map[string]string{}
		for _, k := range keys {
			set.Keys[k.ID] = k.Key
		}
	}
	return set
}

func (s *Service) wanted(ctx context.Context, clientID string) (introduce.Settings, Device, error) {
	org, err := s.o.Store.Get(ctx)
	if err != nil {
		return introduce.Settings{}, Device{}, err
	}
	d, err := s.o.Store.Device(ctx, clientID)
	return s.settings(org, d), d, err
}

func textOf(set introduce.Settings) string {
	b, _ := json.Marshal(set)
	return string(b)
}

// look sends a device its settings unless it has them. again: they may have changed meanwhile.
func (s *Service) look(ctx context.Context, k deviceKey) (again bool, err error) {
	select {
	case s.slots <- struct{}{}:
	case <-ctx.Done():
		return false, nil
	}
	defer func() { <-s.slots }()
	c, err := s.o.Clients.Client(ctx, k.id)
	if err != nil {
		return false, err
	}
	if c == nil || !c.Connected || c.Version < introduce.DeviceVersion {
		s.mu.Lock()
		delete(s.sent, k)
		s.mu.Unlock()
		return false, nil
	}
	set, d, err := s.wanted(ctx, k.id)
	if err != nil {
		return false, err
	}
	now := sent{c.ConnectedAt.UnixMilli(), textOf(set)}
	s.mu.Lock()
	has := s.sent[k] == now
	s.mu.Unlock()
	if has {
		return false, nil
	}
	pctx, cancel := context.WithTimeout(ctx, pushTimeout)
	defer cancel()
	st, err := s.o.Sender.PutDirect(pctx, k.id, set)
	switch {
	case errors.Is(err, dispatch.ErrDirectUnsupported), errors.Is(err, dispatch.ErrClientNotConnected):
		return false, nil // its next connect is looked at
	case err != nil:
		return false, err
	}
	s.mu.Lock()
	s.sent[k] = now
	s.mu.Unlock()
	if !d.Empty() {
		if err := s.o.Store.SaveState(ctx, k.id, bounded(*st)); err != nil {
			return true, err
		}
	}
	if s.InUse(ctx)(d) {
		go func() { _, _ = s.Check(ctx, k.id) }()
	}
	return true, nil
}

// bounded limits what a device's answer may store.
func bounded(st introduce.State) introduce.State {
	cut := func(t string) string {
		if len(t) > maxDetail {
			t = t[:maxDetail]
		}
		return t
	}
	st.State, st.Detail, st.Target, st.Fingerprint, st.ProgramFile = cut(st.State), cut(st.Detail), cut(st.Target), cut(st.Fingerprint), cut(st.ProgramFile)
	return st
}

// all looks at every device of the organization that doesn't have its settings on its connection, and with checks has
// those with a tunnel say again how they are.
func (s *Service) all(tid tenant.ID, checks bool) {
	ctx := tenant.WithID(s.life, tid)
	list, err := s.o.Clients.Clients(ctx)
	if err != nil {
		s.o.Log.Errorf("direct connections of %s: %v", tid, err)
		return
	}
	org, err := s.o.Store.Get(ctx)
	if err != nil {
		s.o.Log.Errorf("direct connections of %s: %v", tid, err)
		return
	}
	devices, err := s.o.Store.Devices(ctx)
	if err != nil {
		s.o.Log.Errorf("direct connections of %s: %v", tid, err)
		return
	}
	byID := map[string]Device{}
	for _, d := range devices {
		byID[d.ClientID] = d
	}
	var reports map[string]Report
	used := func(Device) bool { return false }
	if checks {
		used = s.InUse(ctx)
		if reports, err = s.o.Store.Reports(ctx); err != nil {
			s.o.Log.Errorf("direct connections of %s: %v", tid, err)
		}
	}
	here := map[string]bool{}
	for _, c := range list {
		if !c.Connected || c.Version < introduce.DeviceVersion {
			continue
		}
		here[c.ID] = true
		d := byID[c.ID]
		d.ClientID = c.ID
		every := networkEvery
		if d.Target() != "" {
			every = s.o.CheckEvery
		}
		k := deviceKey{tid, c.ID}
		s.mu.Lock()
		has := s.sent[k] == sent{c.ConnectedAt.UnixMilli(), textOf(s.settings(org, d))}
		s.mu.Unlock()
		switch {
		case !has:
			s.Changed(tid, c.ID)
		case time.Since(reports[c.ID].CheckedAt) > every && used(d):
			go func() {
				select {
				case s.slots <- struct{}{}:
					defer func() { <-s.slots }()
					_, _ = s.Check(ctx, c.ID)
				case <-ctx.Done():
				}
			}()
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for k := range s.sent {
		if k.tid == tid && !here[k.id] {
			delete(s.sent, k)
		}
	}
}

// known is what can be said without asking the device; ok is false when it has to be asked.
func known(c *Client, org Setting, d Device, now time.Time) (Check, bool) {
	no := func(reason string) (Check, bool) {
		return Check{Result: ResultUnavailable, Reason: reason, At: now}, true
	}
	switch {
	case d.Target() == "":
		return no(ReasonNotSetUp)
	case len(org.KeysOf(d)) == 0:
		return no(ReasonNoKeys)
	case c == nil || !c.Connected:
		return no(ReasonOffline)
	case c.Version < introduce.DeviceVersion:
		return no(ReasonUpdateNeeded)
	}
	return Check{}, false
}

// Last is the last check of the device, without waiting for anything: what is known now if that already says no.
func Last(c *Client, org Setting, d Device, r Report) Check {
	now := time.Now().UTC().Truncate(time.Second)
	if k, ok := known(c, org, d, now); ok {
		return k
	}
	if r.Checked == nil || r.Checked.Reason == ReasonNotSetUp || r.Checked.Reason == ReasonNoKeys || r.CheckedAt.Before(d.UpdatedAt.Truncate(time.Second)) {
		return Check{Result: ResultUnknown, Reason: ReasonNotChecked, At: now}
	}
	return *r.Checked
}

// InUse returns what says whether a device of the organization is connected directly, or may be.
func (s *Service) InUse(ctx context.Context) func(Device) bool {
	org, err := s.o.Store.Get(ctx)
	if err == nil && org.Prefers() {
		return func(Device) bool { return true }
	}
	var others map[string]bool
	if err == nil && s.o.Uses != nil {
		others, err = s.o.Uses(ctx)
	}
	if err != nil {
		s.o.Log.Errorf("direct connections: which devices use them: %v", err)
	}
	return func(d Device) bool { return d.Target() != "" || d.Forwarded.UDPPort != 0 || others[d.ClientID] }
}

// Tried is told that somebody tried to connect directly to the device, or went through the server instead. The device knows
// what came of it, and is asked soon, but not for every connection.
func (s *Service) Tried(ctx context.Context, clientID string) {
	tid, err := tenant.FromContext(ctx)
	if err != nil {
		return
	}
	k, now := deviceKey{tid, clientID}, time.Now()
	s.mu.Lock()
	defer s.mu.Unlock()
	last := s.soon[k]
	if last.After(now) {
		return
	}
	for o, at := range s.soon {
		if now.Sub(at) > soonEvery {
			delete(s.soon, o)
		}
	}
	at := now.Add(soonAfter)
	if next := last.Add(soonEvery); next.After(at) {
		at = next
	}
	s.soon[k] = at
	time.AfterFunc(at.Sub(now), func() {
		if s.life.Err() == nil {
			_, _ = s.Check(tenant.WithID(s.life, tid), clientID)
		}
	})
}

// Outlook is that of one device; without a report or with an error it is unknown.
func (s *Service) Outlook(ctx context.Context, clientID string) Outlook {
	c, err := s.o.Clients.Client(ctx, clientID)
	var all map[string]Report
	if err == nil {
		all, err = s.o.Store.Reports(ctx, clientID)
	}
	if err != nil {
		return Outlook{State: DirectUnknown}
	}
	return OutlookOf(c, all[clientID], time.Now())
}

// Check asks the device now, and keeps the answer. One about a device without a tunnel for web pages has what its network
// allows.
func (s *Service) Check(ctx context.Context, clientID string) (Check, error) {
	c, err := s.o.Clients.Client(ctx, clientID)
	if err != nil {
		return Check{}, err
	}
	org, err := s.o.Store.Get(ctx)
	if err != nil {
		return Check{}, err
	}
	d, err := s.o.Store.Device(ctx, clientID)
	if err != nil {
		return Check{}, err
	}
	k, ok := known(c, org, d, time.Now().UTC().Truncate(time.Second))
	// Without a tunnel for web pages, or keys for it, the device's network still matters to its other tunnels.
	network := ok && (k.Reason == ReasonNotSetUp || k.Reason == ReasonNoKeys) && c != nil && c.Connected && c.Version >= introduce.DeviceVersion
	if ok && !network {
		return k, nil
	}
	ctx, cancel := context.WithTimeout(ctx, checkTimeout)
	defer cancel()
	var reached *bool
	var wg sync.WaitGroup
	if d.Forwarded.UDPPort != 0 {
		wg.Go(func() { reached = s.probe(ctx, clientID, d.Forwarded.Outside()) })
	}
	st, err := s.o.Sender.DirectCheck(ctx, clientID)
	wg.Wait()
	out := k
	switch {
	case !network:
		out = judge(st, err, d, reached)
	case err == nil:
		out.STUN, out.SamePort, out.PortReached = st.STUN, st.SamePort, reached
	case errors.Is(err, dispatch.ErrClientNotConnected), errors.Is(err, dispatch.ErrDirectUnsupported):
		return k, nil
	default:
		out.Result, out.Reason = ResultUnknown, ReasonNoAnswer
	}
	if err == nil {
		out.LastDirect, out.LastFailed = st.LastDirect, st.LastFailed
	}
	if r, rerr := s.o.Store.Reports(ctx, clientID); rerr == nil && r[clientID].Checked != nil {
		// what the device doesn't know anymore, as after a restart
		out.LastDirect, out.LastFailed = later(out.LastDirect, r[clientID].Checked.LastDirect), later(out.LastFailed, r[clientID].Checked.LastFailed)
	}
	out.At = time.Now().UTC().Truncate(time.Second)
	if err := s.o.Store.SaveCheck(context.WithoutCancel(ctx), clientID, out); err != nil {
		return out, err
	}
	return out, nil
}

func later(a, b *time.Time) *time.Time {
	if a == nil || b != nil && b.After(*a) {
		return b
	}
	return a
}

// probe says whether the device's forwarded port can be reached from here; nil: not known.
func (s *Service) probe(ctx context.Context, clientID string, port int) *bool {
	p := probe.New()
	a, err := s.o.Sender.DirectOffer(ctx, clientID, introduce.OfferRequest{Test: true, Offers: []string{p.Offer()}})
	if err != nil || a.Status != http.StatusOK {
		return nil
	}
	var res introduce.OfferResponse
	if json.Unmarshal(a.Body, &res) != nil || len(res.Answers) != 1 {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, probeTimeout)
	defer cancel()
	ok, err := s.reach(ctx, p, res.Answers[0], port)
	if err != nil {
		return nil
	}
	return &ok
}

// judge makes a Check of the device's answer.
func judge(st *introduce.State, err error, d Device, reached *bool) Check {
	is := func(b *bool, v bool) bool { return b != nil && *b == v }
	switch {
	case errors.Is(err, dispatch.ErrDirectUnsupported):
		return Check{Result: ResultUnavailable, Reason: ReasonUpdateNeeded}
	case errors.Is(err, dispatch.ErrClientNotConnected):
		return Check{Result: ResultUnavailable, Reason: ReasonOffline}
	case err != nil:
		return Check{Result: ResultUnknown, Reason: ReasonNoAnswer}
	}
	out := Check{Program: st.Program, STUN: st.STUN, SamePort: st.SamePort, PortReached: reached}
	say := func(result, reason string) Check {
		out.Result, out.Reason, out.Detail = result, reason, bounded(*st).Detail
		return out
	}
	switch {
	case st.State == introduce.StateRefused:
		return say(ResultUnavailable, ReasonRefused)
	case st.State == introduce.StateError:
		return say(ResultUnavailable, ReasonDevice)
	case st.State != introduce.StateReady: // its settings are on their way
		return say(ResultUnknown, ReasonNotChecked)
	case is(st.Program, false):
		return say(ResultUnavailable, ReasonProgram)
	case is(reached, true):
		return say(ResultReady, "")
	case is(st.STUN, false):
		return say(ResultDepends, ReasonDeviceUDP)
	case d.Forwarded.UDPPort != 0:
		return say(ResultDepends, ReasonPort)
	case is(st.SamePort, true):
		return say(ResultReady, "")
	}
	return say(ResultDepends, ReasonNetwork)
}

// Offer passes a test's offers to the device: whether somebody's own browser can connect to it.
func (s *Service) Offer(ctx context.Context, clientID string, offers []string) (*introduce.Answer, error) {
	return s.o.Sender.DirectOffer(ctx, clientID, introduce.OfferRequest{Test: true, Offers: offers})
}

// Run looks at every device every SyncEvery, for what was missed, until ctx ends.
func (s *Service) Run(ctx context.Context) {
	t := time.NewTicker(s.o.SyncEvery)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		tenants, err := s.o.Cluster.Tenants(ctx)
		if err != nil {
			s.o.Log.Errorf("direct connections: tenants: %v", err)
			continue
		}
		for _, tid := range tenants {
			if ok, err := s.o.Cluster.Lease(ctx, syncLease, tid, s.o.SyncEvery+time.Minute); err == nil && ok {
				s.all(tid, true)
			}
		}
	}
}

// Entities of the change feed: the organizations' setting (key: the organization) and that of devices (key: the device).
const (
	EntityConnections = "direct_connections"
	EntityDevices     = "direct_devices"
)

var _ cluster.Watcher = (*Service)(nil)

// OnChanges looks at the devices that changes concern. The feed tells of every heartbeat of a device too: only a new
// connection counts.
func (s *Service) OnChanges(ctx context.Context, changes []cluster.Change) {
	for _, c := range changes {
		switch c.Entity {
		case EntityConnections:
			s.Changed(c.Tenant, "")
		case EntityDevices:
			s.Changed(c.Tenant, c.Key)
		case cluster.EntityClients:
			if c.Op == cluster.OpDelete {
				continue
			}
			d, err := s.o.Clients.Client(tenant.WithID(ctx, c.Tenant), c.Key)
			if err != nil || d == nil || !d.Connected || d.Version < introduce.DeviceVersion {
				continue
			}
			s.mu.Lock()
			has := s.sent[deviceKey{c.Tenant, c.Key}].at == d.ConnectedAt.UnixMilli()
			s.mu.Unlock()
			if !has {
				s.Changed(c.Tenant, c.Key)
			}
		}
	}
}

// OnReset looks at every device of every organization: changes may have been missed.
func (s *Service) OnReset(context.Context) {
	go func() {
		tenants, err := s.o.Cluster.Tenants(s.life)
		if err != nil {
			s.o.Log.Errorf("direct connections: tenants: %v", err)
			return
		}
		for _, tid := range tenants {
			s.all(tid, false)
		}
	}()
}

// STUN are the servers that tell devices and browsers their outside address.
func (s *Service) STUN() []string { return slices.Clone(s.o.STUN) }
