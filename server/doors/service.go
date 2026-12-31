package doors

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/pohcee/procy-server/server/clients/clientdata"
	"github.com/pohcee/procy-server/server/metering"
	"github.com/pohcee/procy-server/server/tunnelactivity"
	"github.com/pohcee/procy-server/share/direct/introduce"
	sharedoors "github.com/pohcee/procy-server/share/doors"
	"github.com/pohcee/procy-server/share/logger"
	"github.com/pohcee/procy-server/share/session"
	"github.com/pohcee/procy-server/share/tenant"
)

// Defaults of Limits (rportd.conf [doors]) and of the sync.
const (
	DefaultMaxConnections = 100
	DefaultNewPerSecond   = 20
	DefaultBurst          = 100
	DefaultMaxPerClient   = 50
	DefaultSetupTimeout   = 30 * time.Second
	// SyncEvery is how often every entry client that takes doors gets its doors again, so that a change missed on
	// the way (a peer call that failed, in a cluster) is caught.
	SyncEvery = 5 * time.Minute
	// RecheckEvery is how often the doors with open connections are read again, for the same reason: connections that
	// their door no longer allows end.
	RecheckEvery = time.Minute
	// syncsAtOnce is how many entry clients the timer syncs at the same time.
	syncsAtOnce = 16
	// A client may ask for doors it wasn't given (unknownPerSecond on average, unknownBurst at once) before it is
	// refused without reading them.
	unknownPerSecond = 1
	unknownBurst     = 30
	// syncWait bounds the wait for an entry client's answer to put_doors.
	syncWait = 30 * time.Second
	// StateWait bounds the API's question to another node for a door's state (Cluster.EntryStates).
	StateWait = 2 * time.Second
	// resultWait bounds the wait for procy-door-result after the entry's channel was closed.
	resultWait = time.Second
	// ExitOpenTimeout bounds the opening of the exit's channel, also when the exit's connection died without anybody
	// noticing yet: the entry then tries another exit of the door instead of waiting out the whole setup time.
	ExitOpenTimeout = 10 * time.Second
)

// readAgain is how long to wait before each new try to read a door that was changed.
var readAgain = []time.Duration{time.Second, 2 * time.Second, 5 * time.Second, 10 * time.Second}

// Codes of a refused or failed door connection: the reason of the entry's rejected channel and of the activity row
// (with the entry's procy-door-result codes, share/session's and share/doors.CodeNotConfigured).
const (
	CodeBadRequest    = "bad_request"       // the channel's data isn't an EntryOpen
	CodeNotAllowed    = "not_allowed"       // no such door for this client, off, or the source isn't allowed
	CodeLimit         = "limit"             // max_connections or the rate of new connections
	CodeTransferLimit = "transfer_limit"    // the organization's transfer limit
	CodeExitOffline   = "exit_offline"      // ErrExitOffline
	CodeExitOld       = "exit_needs_update" // ErrExitOld
	CodeExitNotReady  = "exit_not_ready"    // ErrExitNotReady
	CodeExitRefused   = "exit_refused"      // ErrRefused
	CodeExitUnknown   = "exit_unknown"      // the EntryOpen's ExitID isn't an exit of the door
	CodeNoResult      = "no_result"         // the entry sent no procy-door-result within the setup timeout
)

// LiveClients finds the clients connected to this node, in the tenant of ctx (clients.ClientService).
type LiveClients interface {
	GetActiveByID(ctx context.Context, id string) (*clientdata.Client, error)
	GetByID(ctx context.Context, id string) (*clientdata.Client, error)
}

// TransferGuard refuses new connections of a tenant at its hard transfer cap (billing.Enforcer).
type TransferGuard interface {
	Allow(tid tenant.ID) error
}

// ServiceOptions are what a Service needs.
type ServiceOptions struct {
	// Store is the API's store; Changed reads a door from it in the tenant of its context.
	Store Store
	// Devices is what the client listener reads; nil: the Store's doors (one server, SQLite).
	Devices DeviceStore
	// Clients finds the live clients; required.
	Clients LiveClients
	// StoredClient, when set, reads the name and the device key's fingerprint of a client that Clients doesn't know
	// (a device process knows only the clients that connected to it); "": unknown. The entry clients of a door with
	// several exits get each exit's key (share/doors.Exit).
	StoredClient func(ctx context.Context, id string) (name, key string)
	// Cluster, when set, reaches the other nodes for Changed and the status (an API process in a cluster).
	Cluster Cluster
	// Opener reaches the exit clients; nil: the local one, through Clients. In a cluster, a NodeOpener.
	Opener   ExitOpener
	Meter    *metering.Meter          // nil: not metered
	Activity *tunnelactivity.Recorder // nil: not recorded
	Transfer TransferGuard            // nil: no transfer limit
	Limits   Limits                   // zero values: the defaults
	Log      *logger.Logger
}

// Service relays doors' connections and keeps entry clients in sync with their doors. It only checks, relays,
// counts and records: it never reads a connection's contents and never learns a private key. Clients that take doors
// from the server get their targets and each other's keys (fingerprints) from it; the others use only their own configs.
type Service struct {
	opts ServiceOptions
	log  *logger.Logger

	mu      sync.Mutex
	open    map[doorKey]map[*doorConn]struct{}
	served  map[doorKey]map[*doorConn]struct{} // the streams to exit clients here, for entries on other nodes
	limits  map[doorKey]*rateLimiter
	replies map[clientKey]map[string]sharedoors.Status // the last put_doors reply of each entry client
	entries map[doorKey]map[string]struct{}            // the entry clients each door was last synced to
	retries map[retryKey]*retry                        // the LAN connections whose attempts may come again
	// retryCount is the number of retries kept per entry client
	retryCount map[clientKey]int
	offline    map[clientKey]time.Time // the exits found offline, and when
	// retryKeep is how long the attempts of a LAN connection are taken as one after the last one started; after a
	// failure, retryPause when the entry waits it out (its longest pause between rounds and a margin), else retryQuiet;
	// offlineFor how long an exit found offline is answered as offline without looking again
	retryKeep, retryPause, retryQuiet, offlineFor time.Duration
	synced                                        map[clientKey]bool           // the entry clients the timer syncs; whether they had doors
	names                                         map[clientKey]clientNameRead // what ServiceOptions.StoredName answered
	unknown                                       map[clientKey]*rateLimiter   // the doors a client asked for that aren't its own
	keys                                          exitKeys                     // exitkey.go

	// one sync of a client at a time: a client's lock is kept only while it is held or waited for
	locksMu sync.Mutex
	locks   map[clientKey]*clientLock

	// tick and recheckTick replace the timers of Run (tests); nil: every SyncEvery and every RecheckEvery.
	tick, recheckTick <-chan time.Time
	// readAgain is the variable of this name (tests: shorter)
	readAgain []time.Duration
	// noKeyAgain is the variable of this name (tests: shorter)
	noKeyAgain time.Duration
}

type doorKey struct {
	tid tenant.ID
	id  string
}

type clientKey struct {
	tid tenant.ID
	id  string
}

type clientLock struct {
	mu   sync.Mutex
	refs int // holders and waiters
}

// lockClient takes ck's sync lock; the func releases it.
func (s *Service) lockClient(ck clientKey) func() {
	s.locksMu.Lock()
	l := s.locks[ck]
	if l == nil {
		l = &clientLock{}
		s.locks[ck] = l
	}
	l.refs++
	s.locksMu.Unlock()
	l.mu.Lock()
	return func() {
		l.mu.Unlock()
		s.locksMu.Lock()
		if l.refs--; l.refs == 0 {
			delete(s.locks, ck)
		}
		s.locksMu.Unlock()
	}
}

// doorConn is an open connection through a door, as Changed needs it.
type doorConn struct {
	entryID, exitID, listen, target string
	source                          netip.Addr
	direct                          atomic.Bool // it goes directly between the two devices
	end                             func()
}

// allowedBy reports whether d, as stored now (nil: gone), still allows the connection: its entry and its exit are
// still devices of d, in their roles.
func (c *doorConn) allowedBy(d *Door) bool {
	return d != nil && d.Enabled && d.IsEntry(c.entryID) && d.IsExit(c.exitID) &&
		c.listen == d.Listen && c.target == d.Target && sourceAllowed(d.Sources, c.source)
}

// stillAllowed reads the door of c, which is registered (reserve, serve), again. A change between the first read and the
// registration found no connection to end; one after the registration ends c itself.
func (s *Service) stillAllowed(ctx context.Context, tid tenant.ID, doorID string, c *doorConn) bool {
	d, err := s.opts.Devices.Door(ctx, doorID)
	if err != nil {
		s.log.Errorf("tunnel between devices %s: reading it failed: %v", doorID, err)
		return false
	}
	if d == nil || (d.TenantID != "" && d.TenantID != tid) || !c.allowedBy(d) {
		s.log.Debugf("tunnel between devices %s: refused: it changed while the connection was set up", doorID)
		return false
	}
	return true
}

// NewService returns the service of the options.
func NewService(o ServiceOptions) (*Service, error) {
	if o.Clients == nil {
		return nil, errors.New("doors: Clients is required")
	}
	if o.Devices == nil {
		if o.Store == nil {
			return nil, errors.New("doors: Store or Devices is required")
		}
		o.Devices = StoreDevices{Store: o.Store}
	}
	if o.Opener == nil {
		o.Opener = &LocalOpener{Clients: o.Clients}
	}
	o.Limits = o.Limits.withDefaults()
	if o.Log == nil {
		return nil, errors.New("doors: Log is required")
	}
	return &Service{
		opts:       o,
		log:        o.Log,
		open:       map[doorKey]map[*doorConn]struct{}{},
		served:     map[doorKey]map[*doorConn]struct{}{},
		names:      map[clientKey]clientNameRead{},
		unknown:    map[clientKey]*rateLimiter{},
		limits:     map[doorKey]*rateLimiter{},
		replies:    map[clientKey]map[string]sharedoors.Status{},
		entries:    map[doorKey]map[string]struct{}{},
		retries:    map[retryKey]*retry{},
		retryCount: map[clientKey]int{},
		offline:    map[clientKey]time.Time{},

		retryKeep:  o.Limits.SetupTimeout + 5*time.Second,
		retryPause: 6 * time.Second, // client/doors roundMax (4 s) and a margin
		retryQuiet: 2 * time.Second,
		offlineFor: time.Second,
		synced:     map[clientKey]bool{},
		locks:      map[clientKey]*clientLock{},

		readAgain:  readAgain,
		noKeyAgain: noKeyAgain,
	}, nil
}

func (l Limits) withDefaults() Limits {
	if l.MaxConnections <= 0 {
		l.MaxConnections = DefaultMaxConnections
	}
	if l.NewPerSecond <= 0 {
		l.NewPerSecond = DefaultNewPerSecond
	}
	if l.Burst <= 0 {
		l.Burst = DefaultBurst
	}
	if l.MaxPerClient <= 0 {
		l.MaxPerClient = DefaultMaxPerClient
	}
	if l.SetupTimeout <= 0 {
		l.SetupTimeout = DefaultSetupTimeout
	}
	return l
}

// StoreDevices is a DeviceStore over a Store (one server: the client listener may read the store).
type StoreDevices struct{ Store Store }

// EntryDoors returns the doors whose entry is entryClientID.
func (d StoreDevices) EntryDoors(ctx context.Context, entryClientID string) ([]Door, error) {
	all, err := d.Store.ListByClient(ctx, entryClientID)
	if err != nil {
		return nil, err
	}
	out := make([]Door, 0, len(all))
	for _, door := range all {
		if door.IsEntry(entryClientID) {
			out = append(out, door)
		}
	}
	return out, nil
}

// Door returns the door id, nil when unknown.
func (d StoreDevices) Door(ctx context.Context, id string) (*Door, error) {
	return d.Store.Get(ctx, id)
}

// clientContext is the context of client's work: its tenant (the default one without), not canceled with it.
func clientContext(c *clientdata.Client) (context.Context, tenant.ID) {
	ctx := c.GetContext()
	if ctx == nil {
		ctx = context.Background()
	}
	tid, err := tenant.FromContext(ctx)
	if err != nil || tid == "" {
		tid = tenant.Default
		ctx = tenant.WithID(ctx, tid)
	}
	return context.WithoutCancel(ctx), tid
}

func tenantContext(ctx context.Context) (context.Context, tenant.ID) {
	tid, err := tenant.FromContext(ctx)
	if err != nil || tid == "" {
		tid = tenant.Default
		ctx = tenant.WithID(ctx, tid)
	}
	return ctx, tid
}

// sourceAllowed: ip is in one of sources (addresses or CIDRs, normalized by Door.Validate); an IPv4-mapped address
// counts as its IPv4 address. Sources that can't be read allow nothing.
func sourceAllowed(sources []string, ip netip.Addr) bool {
	p, err := sharedoors.ParseSources(sources)
	return err == nil && sharedoors.SourceAllowed(p, ip)
}

func newConnectionID() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return "door-" + hex.EncodeToString(b)
}

// activity is the handle that records d's connections, for its entry client; d is the door as one connection uses
// it (EntryClientID: its entry, ExitClientID: its exit).
func (s *Service) activity(ctx context.Context, tid tenant.ID, d *Door) *tunnelactivity.Tunnel {
	if s.opts.Activity == nil {
		return nil
	}
	return s.opts.Activity.Tunnel(tunnelactivity.Target{
		TenantID:   tid,
		ClientID:   d.EntryClientID,
		TunnelID:   d.ID,
		Protocol:   tunnelactivity.ProtocolDoor,
		Remote:     d.Target + " via " + s.clientName(ctx, d.ExitClientID),
		Encryption: tunnelactivity.EncryptionDevice,
	})
}

// clientKeyOf is the fingerprint of client id's device key as it reported it; "" when unknown.
func (s *Service) clientKeyOf(ctx context.Context, id string) string {
	if c, err := s.opts.Clients.GetByID(ctx, id); err == nil && c != nil && c.DeviceKey != "" {
		return c.DeviceKey
	}
	return s.stored(ctx, id).key
}

func (s *Service) clientName(ctx context.Context, id string) string {
	c, err := s.opts.Clients.GetByID(ctx, id)
	if err != nil || c == nil {
		return s.storedName(ctx, id)
	}
	if n := c.GetName(); n != "" {
		return n
	}
	return id
}

// clientNameRead is what ServiceOptions.StoredClient answered for a client, kept for SyncEvery.
type clientNameRead struct {
	name, key string
	at        time.Time
}

// storedName is the stored name of client id; id when unknown.
func (s *Service) storedName(ctx context.Context, id string) string {
	if n := s.stored(ctx, id).name; n != "" {
		return n
	}
	return id
}

// stored reads a client's name and key with ServiceOptions.StoredClient, at most every SyncEvery.
func (s *Service) stored(ctx context.Context, id string) clientNameRead {
	if s.opts.StoredClient == nil {
		return clientNameRead{}
	}
	ctx, tid := tenantContext(ctx)
	ck := clientKey{tid, id}
	s.mu.Lock()
	n, ok := s.names[ck]
	s.mu.Unlock()
	if !ok || time.Since(n.at) > SyncEvery || (n.key == "" && time.Since(n.at) > s.noKeyAgain) {
		n = clientNameRead{at: time.Now()}
		n.name, n.key = s.opts.StoredClient(ctx, id)
		s.mu.Lock()
		for k, old := range s.names {
			if time.Since(old.at) > SyncEvery {
				delete(s.names, k)
			}
		}
		s.names[ck] = n
		s.mu.Unlock()
	}
	return n
}

// entryRequest reads the EntryOpen of ch, or rejects ch as a bad request.
func (s *Service) entryRequest(entry *clientdata.Client, ch ssh.NewChannel) (sharedoors.EntryOpen, netip.Addr, bool) {
	var req sharedoors.EntryOpen
	if err := json.Unmarshal(ch.ExtraData(), &req); err != nil || req.DoorID == "" ||
		(req.V != sharedoors.Version && req.V != sharedoors.VersionFailover) {
		s.log.Debugf("tunnel between devices: client %s: refused a %s channel: its data can't be used", entry.GetID(), sharedoors.ChannelEntry)
		_ = ch.Reject(ssh.ConnectionFailed, CodeBadRequest)
		return req, netip.Addr{}, false
	}
	source, err := netip.ParseAddr(req.SourceIP)
	if err != nil || req.SourcePort < 0 || req.SourcePort > 65535 {
		_ = ch.Reject(ssh.ConnectionFailed, CodeBadRequest)
		return req, netip.Addr{}, false
	}
	return req, source.Unmap(), true
}

// HandleEntryChannel handles a ChannelEntry channel of the authenticated client entry; runs in its own goroutine.
// The caller has checked that entry takes doors. Nothing is sent to the exit client unless the door is enabled,
// names entry as its entry, allows the source and is within its limits; the exit's channel is opened before the
// entry's is accepted, so that an exit that can't be reached is a rejection with its reason.
func (s *Service) HandleEntryChannel(entry *clientdata.Client, ch ssh.NewChannel) {
	ctx, tid := clientContext(entry)
	req, source, ok := s.entryRequest(entry, ch)
	if !ok {
		return
	}
	d, err := s.entryDoor(ctx, clientKey{tid, entry.GetID()}, req.DoorID)
	if errors.Is(err, errTooManyUnknown) {
		_ = ch.Reject(ssh.ResourceShortage, CodeLimit)
		return
	}
	if err != nil {
		s.log.Errorf("tunnel between devices %s: reading it failed: %v", req.DoorID, err)
		_ = ch.Reject(ssh.ConnectionFailed, CodeNotAllowed)
		return
	}
	if d == nil || !d.Enabled {
		s.log.Debugf("tunnel between devices %s: refused for client %s: it has no such tunnel, or the tunnel is off", req.DoorID, entry.GetID())
		_ = ch.Reject(ssh.Prohibited, CodeNotAllowed)
		return
	}
	if v, _ := entry.GetDirectCapability(); d.Path == session.PathDirect && v < introduce.DeviceVersion {
		s.log.Debugf("tunnel between devices %s: refused for client %s: it only goes directly, which the client can't", req.DoorID, entry.GetID())
		_ = ch.Reject(ssh.Prohibited, CodeNotAllowed)
		return
	}
	// the exit: the one the entry chose (version 2), else the door's first; either way one of the door's
	exitID := d.ExitClientID
	if req.V >= sharedoors.VersionFailover && req.ExitID != "" {
		exitID = req.ExitID
	}
	if !d.IsExit(exitID) {
		s.log.Debugf("tunnel between devices %s: refused for client %s: %q isn't one of its exit devices", req.DoorID, entry.GetID(), exitID)
		_ = ch.Reject(ssh.Prohibited, CodeExitUnknown)
		return
	}
	exits := len(d.Exits())
	door := d.Via(entry.GetID(), exitID)
	d = &door
	act := s.activity(ctx, tid, d)
	ip := net.IP(source.AsSlice())
	dk := doorKey{tid, d.ID}
	if !sourceAllowed(d.Sources, source) {
		// refused sources count against the door's rate too: beyond it, they are refused as any other
		if code := s.allowNew(dk); code != "" {
			act.Deny(ip, "door limit: "+code)
			_ = ch.Reject(ssh.ResourceShortage, CodeLimit)
			return
		}
		act.Deny(ip, "source not allowed")
		_ = ch.Reject(ssh.Prohibited, CodeNotAllowed)
		return
	}
	if err := s.opts.transferAllow(tid); err != nil {
		act.Deny(ip, "the organization's transfer limit")
		_ = ch.Reject(ssh.Prohibited, CodeTransferLimit)
		return
	}
	// the attempts of one LAN connection (an entry that does failover): the first counts against the rate, and the
	// connection is recorded once, by its last attempt
	var rt *retry
	if req.V >= sharedoors.VersionFailover && req.ConnID != "" && len(req.ConnID) <= sharedoors.MaxConnID {
		rt = s.attempt(retryKey{tid, d.ID, entry.GetID(), req.ConnID}, exits)
		defer s.settle(rt)
	}
	c := &doorConn{entryID: d.EntryClientID, exitID: d.ExitClientID, listen: d.Listen, target: d.Target, source: source}
	ended := make(chan struct{})
	var endOnce sync.Once
	c.end = func() { endOnce.Do(func() { close(ended) }) }
	if code := s.reserve(dk, c, rt == nil || rt.first); code != "" {
		if rt != nil && rt.first { // not counted: the next attempt is a first one again
			s.forgetRetry(rt)
		}
		act.Deny(ip, "door limit: "+code)
		_ = ch.Reject(ssh.ResourceShortage, CodeLimit)
		return
	}
	defer s.release(dk, c)
	if !s.stillAllowed(ctx, tid, d.ID, c) {
		act.Deny(ip, "the door changed")
		_ = ch.Reject(ssh.Prohibited, CodeNotAllowed)
		return
	}

	key := newConnectionID()
	if rt != nil {
		key = rt.key
	}
	setup, cancel := context.WithTimeout(ctx, s.opts.Limits.SetupTimeout)
	defer cancel()
	go func() { // a change that ends the connection during the setup ends the setup
		select {
		case <-ended:
			cancel()
		case <-setup.Done():
		}
	}()
	exit, err := s.openExit(setup, tid, *d, source, sharedoors.ExitOpen{
		V: sharedoors.Version, DoorID: d.ID, EntryName: entry.GetName(), ConnectionID: key,
		Target: d.Target, EntryKey: entry.GetDeviceKey(),
	})
	if err != nil {
		code := exitCode(err)
		s.log.Debugf("tunnel between devices %s: the exit client %s: %v", d.ID, d.ExitClientID, err)
		s.failed(rt, act, ip, req.SourcePort, key, code)
		_ = ch.Reject(ssh.ConnectionFailed, code)
		return
	}
	stream, reqs, err := ch.Accept()
	if err != nil {
		_ = exit.Close()
		s.log.Debugf("tunnel between devices %s: accepting the entry's channel failed: %v", d.ID, err)
		return
	}
	var rec *tunnelactivity.Conn
	if rt == nil {
		rec = act.OpenKey(ip, req.SourcePort, key)
	}
	res := newEntryResult()
	res.record(rec)
	res.direct = &c.direct
	go res.serve(reqs)

	bytes := s.opts.Meter.Tunnel(tid, d.EntryClientID)
	r := newRelay(stream, exit, bytes)
	relayDone := make(chan struct{})
	go func() {
		r.run()
		close(relayDone)
	}()

	// the setup: the entry's result, within the setup timeout
	code, failed := "", false
	select {
	case <-res.got:
		code, failed = res.outcome()
	case <-relayDone:
		code, failed = res.wait(resultWait)
	case <-ended:
		code, failed = res.wait(0)
	case <-setup.Done():
		code, failed = res.wait(0)
	}
	if failed {
		r.close()
		<-relayDone
		bytes.Close()
		s.keyFailed(ctx, entry.GetID(), d.ExitClientID, code)
		if rt == nil {
			rec.Fail(code)
		} else {
			s.failed(rt, act, ip, req.SourcePort, key, code)
		}
		return
	}
	if rt != nil {
		s.forgetRetry(rt)
		rec = act.OpenKey(ip, req.SourcePort, key)
		res.record(rec)
	}
	select {
	case <-relayDone:
	case <-ended:
		r.close()
		<-relayDone
	}
	bytes.Close()
	if c.direct.Load() { // its last report came before the end
		select {
		case <-res.done:
		case <-time.After(resultWait):
		}
	}
	toExit, toEntry := r.totals()
	rec.Close(toExit, toEntry)
}

// errTooManyUnknown: a client asked for too many doors that aren't its own; this one wasn't read.
var errTooManyUnknown = errors.New("too many unknown tunnels")

// entryDoor reads the door id for its entry client ck; nil when there is no such door of ck. Every read of a door that
// isn't ck's counts against its limit of those, so that a client can't keep the database busy with made-up IDs.
func (s *Service) entryDoor(ctx context.Context, ck clientKey, id string) (*Door, error) {
	s.mu.Lock()
	_, given := s.entries[doorKey{ck.tid, id}][ck.id]
	if !given {
		rl := s.unknown[ck]
		if rl == nil {
			rl = newRateLimiter(unknownPerSecond, unknownBurst)
			s.unknown[ck] = rl
		}
		if !rl.allow() {
			s.mu.Unlock()
			return nil, errTooManyUnknown
		}
	}
	s.mu.Unlock()
	d, err := s.opts.Devices.Door(ctx, id)
	if err != nil || d == nil || !d.IsEntry(ck.id) || (d.TenantID != "" && d.TenantID != ck.tid) {
		return nil, err
	}
	if !given { // it is its own, only not synced yet
		s.mu.Lock()
		if s.unknown[ck] != nil {
			s.unknown[ck].giveBack()
		}
		s.mu.Unlock()
	}
	return d, nil
}

func exitCode(err error) string {
	switch {
	case errors.Is(err, ErrExitOld):
		return CodeExitOld
	case errors.Is(err, ErrExitNotReady):
		return CodeExitNotReady
	case errors.Is(err, ErrRefused):
		return CodeExitRefused
	default:
		return CodeExitOffline
	}
}

// transferAllow is the guard's Allow; no guard allows all.
func (s *ServiceOptions) transferAllow(tid tenant.ID) error {
	if s.Transfer == nil {
		return nil
	}
	return s.Transfer.Allow(tid)
}

// reserve takes a slot of the door for c: "" or what limits it.
func (s *Service) reserve(dk doorKey, c *doorConn, counted bool) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.open[dk]) >= s.opts.Limits.MaxConnections {
		return "max_connections"
	}
	if counted { // not another attempt of a LAN connection whose first one was counted
		if code := s.allowNewLocked(dk); code != "" {
			return code
		}
	}
	if s.open[dk] == nil {
		s.open[dk] = map[*doorConn]struct{}{}
	}
	s.open[dk][c] = struct{}{}
	return ""
}

// allowNew takes a new connection of the door from its rate: "" or what limits it.
func (s *Service) allowNew(dk doorKey) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.allowNewLocked(dk)
}

func (s *Service) allowNewLocked(dk doorKey) string {
	rl := s.limits[dk]
	if rl == nil {
		rl = newRateLimiter(s.opts.Limits.NewPerSecond, s.opts.Limits.Burst)
		s.limits[dk] = rl
	}
	if !rl.allow() {
		return "new_per_second"
	}
	return ""
}

func (s *Service) release(dk doorKey, c *doorConn) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.open[dk], c)
	if len(s.open[dk]) == 0 {
		delete(s.open, dk)
	}
}

// detailNotAsked is the detail of a door whose entry is connected to a node that gave no answer.
const detailNotAsked = "the server couldn't ask the node of the entry device: it is being updated, or serves no tunnels between devices"

// Status is d's status as the API shows it (in the tenant of ctx): from what both devices reported, the entry's
// last answer to put_doors and the open connections.
func (s *Service) Status(ctx context.Context, d Door) StatusView {
	return s.Statuses(ctx, []Door{d})[0]
}

// Statuses is the Status of each door of list, in order. What other nodes know of the doors is asked once for all.
func (s *Service) Statuses(ctx context.Context, list []Door) []StatusView {
	ctx, tid := tenantContext(ctx)
	replies := map[string]map[string]EntryReply{} // by door, by entry
	live := map[string]bool{}
	doors := make([]Door, len(list))
	var away []Door
	for i, d := range list {
		if d.TenantID == "" {
			d.TenantID = tid
		}
		doors[i] = d
		replies[d.ID] = map[string]EntryReply{}
		elsewhere := false
		for _, entry := range d.Entries() {
			here, asked := live[entry]
			if !asked {
				here = liveHere(ctx, s.opts.Clients, entry)
				live[entry] = here
			}
			if here {
				via := d.Via(entry, "")
				replies[d.ID][entry] = EntryReply{Reply: s.Reply(via), Open: s.openOf(via, entry), OpenDirect: s.directOf(via, entry)}
			} else {
				elsewhere = true
			}
		}
		if elsewhere {
			away = append(away, d)
		}
	}
	if len(away) > 0 && s.opts.Cluster != nil {
		states := s.opts.Cluster.EntryStates(ctx, away)
		for _, d := range away {
			st, ok := states[d.ID]
			if !ok {
				continue
			}
			for entry, r := range st.ByEntry(d.EntryClientID) {
				if _, here := replies[d.ID][entry]; !here && d.IsEntry(entry) {
					replies[d.ID][entry] = r
				}
			}
		}
	}
	views := DoorViews{}
	view := func(id string) ClientView {
		if v, ok := views[id]; ok {
			return v
		}
		c, err := s.opts.Clients.GetByID(ctx, id)
		if err != nil {
			views[id] = ClientView{}
		} else {
			views[id] = ClientViewOf(c)
		}
		return views[id]
	}
	out := make([]StatusView, len(doors))
	for i, d := range doors {
		dv := DoorViews{}
		for _, id := range append(d.Entries(), d.Exits()...) {
			dv[id] = view(id)
		}
		out[i] = ComputeDoorStatus(d, dv, replies[d.ID])
		// an entry whose node gave no answer
		if _, known := replies[d.ID][d.EntryClientID]; !known && out[i].Status == StatusError && !d.Grouped() {
			out[i].Detail = detailNotAsked
		}
		for j, ds := range out[i].Devices {
			if _, known := replies[d.ID][ds.ClientID]; ds.Role == RoleEntry && !known && ds.Status == StatusError {
				out[i].Devices[j].Detail = detailNotAsked
			}
		}
	}
	return out
}

// openOf is the number of open connections through d on this node from its entry client entry.
func (s *Service) openOf(d Door, entry string) int {
	return s.count(d, entry, func(*doorConn) bool { return true })
}

// directOf is openOf of those that go directly between the two devices.
func (s *Service) directOf(d Door, entry string) int {
	return s.count(d, entry, func(c *doorConn) bool { return c.direct.Load() })
}

func (s *Service) count(d Door, entry string, which func(*doorConn) bool) int {
	tid := d.TenantID
	if tid == "" {
		tid = tenant.Default
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	n := 0
	for c := range s.open[doorKey{tid, d.ID}] {
		if c.entryID == entry && which(c) {
			n++
		}
	}
	return n
}

// Open is the number of open connections through d on this node.
func (s *Service) Open(d Door) int {
	tid := d.TenantID
	if tid == "" {
		tid = tenant.Default
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.open[doorKey{tid, d.ID}])
}

// entryResult is the entry's procy-door-result: its first one counts. It also takes the entry's reports of what went
// directly to the exit.
type entryResult struct {
	mu     sync.Mutex
	result *session.Result
	path   session.PathReport // the last one with PathDirect
	rec    *tunnelactivity.Conn
	direct *atomic.Bool  // set once the connection is direct
	got    chan struct{} // closed at the first result
	done   chan struct{} // the channel's requests are over
}

func newEntryResult() *entryResult {
	return &entryResult{direct: &atomic.Bool{}, got: make(chan struct{}), done: make(chan struct{})}
}

// record has the reports go to rec, also those that came before.
func (r *entryResult) record(rec *tunnelactivity.Conn) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.rec = rec
	r.tell()
}

// tell passes the last report on, with r.mu held.
func (r *entryResult) tell() {
	if r.path.Path == session.PathDirect {
		r.rec.Direct(r.path.Sent, r.path.Received)
	}
}

func (r *entryResult) serve(reqs <-chan *ssh.Request) {
	defer close(r.done)
	for req := range reqs {
		if req.Type == sharedoors.ResultRequest {
			var res session.Result
			if json.Unmarshal(req.Payload, &res) == nil {
				r.mu.Lock()
				if r.result == nil {
					r.result = &res
					close(r.got)
				}
				r.mu.Unlock()
			}
		}
		if req.Type == session.PathRequest {
			var p session.PathReport
			if json.Unmarshal(req.Payload, &p) == nil && p.Path == session.PathDirect {
				r.mu.Lock()
				r.path = p
				r.direct.Store(true)
				r.tell()
				r.mu.Unlock()
			}
		}
		if req.WantReply {
			_ = req.Reply(false, nil)
		}
	}
}

// wait waits at most d for the result (or the end of the channel's requests) and returns its outcome.
func (r *entryResult) wait(d time.Duration) (string, bool) {
	if d > 0 {
		t := time.NewTimer(d)
		defer t.Stop()
		select {
		case <-r.got:
		case <-r.done:
		case <-t.C:
		}
	}
	return r.outcome()
}

// outcome: the code and whether the connection failed; no result is CodeNoResult.
func (r *entryResult) outcome() (string, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.result == nil {
		return CodeNoResult, true
	}
	if r.result.OK {
		return "", false
	}
	if r.result.Code == "" {
		return "failed", true
	}
	return r.result.Code, true
}

// HandleDenials records the connections that entry refused (DenialsType): at most MaxDenials items, each only for a
// door whose entry is entry.
func (s *Service) HandleDenials(entry *clientdata.Client, d sharedoors.Denials) {
	if s.opts.Activity == nil {
		return
	}
	ctx, tid := clientContext(entry)
	items := d.Items
	if len(items) > sharedoors.MaxDenials {
		items = items[:sharedoors.MaxDenials]
	}
	doors := map[string]*Door{}
	now := time.Now().UTC()
	minuteOf := func(t time.Time) time.Time {
		m := t.UTC().Truncate(time.Minute)
		if m.IsZero() || m.After(now) || now.Sub(m) > 24*time.Hour {
			return now.Truncate(time.Minute)
		}
		return m
	}
	for _, it := range items {
		if it.DoorID == "" && it.SourceIP == "" && it.Attempts > 0 && s.opts.Activity != nil {
			// the rest of a capped message, across the entry's doors: the entry's, without a door
			s.opts.Activity.Tunnel(tunnelactivity.Target{TenantID: tid, ClientID: entry.GetID(),
				Protocol: tunnelactivity.ProtocolDoor, Encryption: tunnelactivity.EncryptionDevice}).
				Denied(net.ParseIP(tunnelactivity.OverflowSource), minuteOf(it.Minute), min(it.Attempts, 1_000_000),
					"more refused connections than sent one by one (on the entry client)")
			continue
		}
		door, ok := doors[it.DoorID]
		if !ok {
			var err error
			door, err = s.entryDoor(ctx, clientKey{tid, entry.GetID()}, it.DoorID)
			if err != nil {
				if !errors.Is(err, errTooManyUnknown) {
					s.log.Errorf("tunnel between devices %s: reading it failed: %v", it.DoorID, err)
				}
				door = nil
			}
			doors[it.DoorID] = door
		}
		if door == nil || it.Attempts <= 0 {
			continue
		}
		reason := "source not allowed (on the entry client)"
		if it.Reason == sharedoors.DenialBusy {
			reason = "too many connections waiting for an exit device (on the entry client)"
		}
		src := it.SourceIP
		if src == "" {
			src, reason = tunnelactivity.OverflowSource, "more sources than recorded one by one (on the entry client)"
		}
		addr, err := netip.ParseAddr(src)
		if err != nil {
			continue
		}
		via := door.Via(entry.GetID(), "")
		s.activity(ctx, tid, &via).Denied(net.IP(addr.Unmap().AsSlice()), minuteOf(it.Minute), min(it.Attempts, 1_000_000), reason)
	}
}

// Sync sends put_doors to the live entry client clientID (in the tenant of ctx) and keeps its reply. Nothing is sent
// to a client that didn't say it takes doors.
func (s *Service) Sync(ctx context.Context, clientID string) {
	ctx, tid := tenantContext(ctx)
	ck := clientKey{tid, clientID}
	defer s.lockClient(ck)()

	client, err := s.opts.Clients.GetActiveByID(ctx, clientID)
	if err != nil || client == nil {
		s.forget(ck)
		return
	}
	conn, ok := client.DoorsConnection()
	if !ok || conn == nil {
		s.forget(ck)
		return
	}
	s.exitConnected(ctx, client)
	list, err := s.opts.Devices.EntryDoors(ctx, clientID)
	if err != nil {
		s.log.Errorf("tunnels between devices of client %s: reading them failed: %v", clientID, err)
		return
	}
	put := sharedoors.Put{Doors: []sharedoors.Definition{}}
	again := false // sent again soon (exitkey.go): a door without any exit's key, or one the entry couldn't take yet
	defer func() { s.keyLater(ctx, ck, again) }()
	for _, d := range list {
		if !d.Enabled {
			continue
		}
		takesDirect, _ := client.GetDirectCapability()
		if d.Path == session.PathDirect && takesDirect < introduce.DeviceVersion {
			continue // it would go through the server
		}
		sources := d.Sources
		if sources == nil {
			sources = []string{}
		}
		def := sharedoors.Definition{
			ID: d.ID, Name: d.Name, Listen: d.Listen, Target: d.Target, Sources: sources,
			ExitName: s.clientName(ctx, d.ExitClientID), MaxConnections: s.opts.Limits.MaxConnections,
			Shared: len(d.Entries()) > 1,
		}
		if d.Path != session.PathRelay && takesDirect >= introduce.DeviceVersion {
			def.Path = d.Path
		}
		// the exits whose keys are known, also when there is one: an entry that does failover (version 2) uses only
		// these, and never a key of its config that none of the door's exits has (one that was removed, say)
		if exits := s.exitsOf(ctx, d); len(exits) > 0 {
			def.Exits = exits
		} else {
			again = true
		}
		put.Doors = append(put.Doors, def)
	}
	payload, err := json.Marshal(put)
	if err != nil {
		return
	}
	reply, err := sendWithin(conn, sharedoors.PutRequestType, payload, syncWait)
	s.mu.Lock()
	s.synced[ck] = len(put.Doors) > 0
	for dk, ids := range s.entries { // the doors it no longer has
		if dk.tid == tid && !slices.ContainsFunc(put.Doors, func(d sharedoors.Definition) bool { return d.ID == dk.id }) {
			delete(ids, clientID)
			if len(ids) == 0 {
				delete(s.entries, dk)
			}
		}
	}
	for _, d := range put.Doors {
		dk := doorKey{tid, d.ID}
		if s.entries[dk] == nil {
			s.entries[dk] = map[string]struct{}{}
		}
		s.entries[dk][clientID] = struct{}{}
	}
	s.mu.Unlock()
	if err != nil {
		// no answer (or a refusal): the status would say "hasn't answered" until the next sync of every entry,
		// SyncEvery later; the doors are sent again sooner, at the waits of a door without keys
		s.log.Infof("tunnels between devices of client %s: %v", clientID, err)
		again = len(put.Doors) > 0
		return
	}
	var pr sharedoors.PutReply
	if err := json.Unmarshal(reply, &pr); err != nil {
		s.log.Infof("tunnels between devices of client %s: its answer to %s can't be read: %v", clientID, sharedoors.PutRequestType, err)
		again = len(put.Doors) > 0
		return
	}
	states := make(map[string]sharedoors.Status, len(pr.Doors))
	for _, st := range pr.Doors {
		states[st.ID] = st
	}
	s.mu.Lock()
	s.replies[ck] = states
	// A door with exits that the entry says isn't configured: its config may name only a key the exit got since
	// (reinstalled, connected to another node), and an entry that doesn't attempt gets no wrong_key. The exits' keys
	// are read again, at the waits of a door without keys (noKeyAgain doubling up to SyncEvery). A door whose address
	// another program holds is sent again at the same waits: the entry listens once the program lets it go.
	for _, d := range put.Doors {
		if states[d.ID].State == sharedoors.StateAddressInUse {
			again = true
		}
		if len(d.Exits) == 0 || states[d.ID].State != sharedoors.StateNotConfigured {
			continue
		}
		again = true
		for _, x := range d.Exits {
			delete(s.names, clientKey{tid, x.ID})
		}
	}
	s.mu.Unlock()
}

// exitsOf is what an entry client of d needs to choose between d's exits: each one's ID, name and key, in d's order.
// An exit whose key isn't known yet is left out: the entry couldn't check it.
func (s *Service) exitsOf(ctx context.Context, d Door) []sharedoors.Exit {
	out := []sharedoors.Exit{}
	for _, id := range d.Exits() {
		key := s.clientKeyOf(ctx, id)
		if key == "" {
			continue
		}
		out = append(out, sharedoors.Exit{ID: id, Name: s.clientName(ctx, id), Key: key})
	}
	return out
}

// ClientGone forgets what the service keeps of client, whose connection ended: the doors synced to it and its last
// reply. It waits for a running sync of client; a client connected again since (another connection) is kept.
func (s *Service) ClientGone(client *clientdata.Client) {
	if client == nil {
		return
	}
	ctx, tid := clientContext(client)
	ck := clientKey{tid, client.GetID()}
	goneConn, _ := client.DoorsConnection()
	defer s.lockClient(ck)()
	if c, err := s.opts.Clients.GetActiveByID(ctx, ck.id); err == nil && c != nil {
		if conn, ok := c.DoorsConnection(); ok && conn != nil && conn != goneConn {
			return
		}
	}
	s.forget(ck)
}

// forget drops what is kept of ck, a client that isn't connected here; with ck's sync lock held.
func (s *Service) forget(ck clientKey) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.synced, ck)
	delete(s.replies, ck)
	delete(s.unknown, ck)
	s.keys.mu.Lock()
	delete(s.keys.wait, ck)
	delete(s.keys.last, ck)
	s.keys.mu.Unlock()
	for dk, ids := range s.entries {
		if dk.tid == ck.tid {
			delete(ids, ck.id)
			if len(ids) == 0 {
				delete(s.entries, dk)
			}
		}
	}
}

// sendWithin sends a global request that wants a reply and waits at most d for it.
func sendWithin(conn ssh.Conn, name string, payload []byte, d time.Duration) ([]byte, error) {
	type answer struct {
		ok    bool
		reply []byte
		err   error
	}
	done := make(chan answer, 1)
	go func() {
		ok, reply, err := conn.SendRequest(name, true, payload)
		done <- answer{ok, reply, err}
	}()
	select {
	case a := <-done:
		if a.err != nil {
			return nil, fmt.Errorf("%s: %w", name, a.err)
		}
		if !a.ok {
			return nil, fmt.Errorf("%s was refused: %s", name, a.reply)
		}
		return a.reply, nil
	case <-time.After(d):
		return nil, fmt.Errorf("%s: no answer within %s", name, d)
	}
}

// Reply is the state entry client reported for d at its last sync; nil when unknown.
func (s *Service) Reply(d Door) *sharedoors.Status {
	tid := d.TenantID
	if tid == "" {
		tid = tenant.Default
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	st, ok := s.replies[clientKey{tid, d.EntryClientID}][d.ID]
	if !ok {
		return nil
	}
	return &st
}

// Changed syncs the entry client of doorID (and the one it had before) and ends the connections the door no longer
// allows: all of them when it is off or gone, or its entry, listen address, exit or target changed; those of the
// sources it no longer has otherwise. The door is read from the Store in the tenant of ctx, never from what Devices
// keeps of it (Forgetter). In a cluster, the other nodes are told at the same time.
func (s *Service) Changed(ctx context.Context, doorID string) {
	if s.opts.Cluster != nil {
		told := make(chan struct{})
		go func() {
			defer close(told)
			tctx, _ := tenantContext(ctx)
			s.opts.Cluster.Changed(tctx, doorID)
		}()
		defer func() { <-told }()
	}
	s.ChangedHere(ctx, doorID)
}

// ChangedHere is Changed on this node only.
func (s *Service) ChangedHere(ctx context.Context, doorID string) {
	ctx, _ = tenantContext(ctx)
	for id := range s.recheckChanged(ctx, doorID) {
		s.Sync(ctx, id)
	}
}

// Recheck reads the door again after a change and ends the connections here that it no longer allows. It waits for no
// client. When the door can't be read, it tries again (readAgain), and then ends all its connections.
func (s *Service) Recheck(ctx context.Context, doorID string) { s.recheckChanged(ctx, doorID) }

// recheckChanged is Recheck; it returns the entry clients that must get their doors again.
func (s *Service) recheckChanged(ctx context.Context, doorID string) map[string]struct{} {
	entries, err := s.recheck(ctx, doorID)
	for _, wait := range s.readAgain {
		if err == nil {
			return entries
		}
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(wait):
		}
		entries, err = s.recheck(ctx, doorID)
	}
	if err == nil {
		return entries
	}
	_, tid := tenantContext(ctx)
	dk := doorKey{tid, doorID}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, conns := range []map[*doorConn]struct{}{s.open[dk], s.served[dk]} {
		for c := range conns {
			c.end()
		}
	}
	s.log.Errorf("tunnel between devices %s: it was changed and can't be read: its connections were ended", doorID)
	return nil
}

// recheck reads the door again, once, and ends the connections here that it no longer allows. It returns the entry
// clients that must get their doors again.
func (s *Service) recheck(ctx context.Context, doorID string) (map[string]struct{}, error) {
	ctx, tid := tenantContext(ctx)
	if f, ok := s.opts.Devices.(Forgetter); ok {
		f.Forget(tid, doorID)
	}
	dk := doorKey{tid, doorID}
	var d *Door
	var err error
	if s.opts.Store != nil {
		d, err = s.opts.Store.Get(ctx, doorID)
	} else {
		d, err = s.opts.Devices.Door(ctx, doorID)
	}
	if err != nil {
		s.log.Errorf("tunnel between devices %s: reading it failed: %v", doorID, err)
		return nil, err
	}
	entries := map[string]struct{}{}
	s.mu.Lock()
	defer s.mu.Unlock()
	if d != nil { // read the exits' names and keys again: a change may be a device's new key (exitkey.go)
		for _, id := range d.Exits() {
			delete(s.names, clientKey{tid, id})
		}
	}
	for prev := range s.entries[dk] {
		entries[prev] = struct{}{}
	}
	for _, conns := range []map[*doorConn]struct{}{s.open[dk], s.served[dk]} {
		for c := range conns {
			entries[c.entryID] = struct{}{}
			if !c.allowedBy(d) {
				c.end()
			}
		}
	}
	// s.entries stays as it is until those clients were told (Sync): a Recheck beside the change must not make it
	// forget them, or they would go on listening until the next sync of every entry
	if d == nil {
		delete(s.limits, dk)
		return entries, nil
	}
	for _, id := range d.Entries() {
		entries[id] = struct{}{}
	}
	return entries, nil
}

// Run catches, until ctx is done, what a change that didn't reach this node left: every RecheckEvery it ends the
// connections that their doors no longer allow, and every SyncEvery it syncs every entry client that takes doors. The
// two don't wait for each other: entry clients that don't answer hold up no recheck.
func (s *Service) Run(ctx context.Context) {
	var wg sync.WaitGroup
	defer wg.Wait()
	wg.Add(1)
	go func() {
		defer wg.Done()
		every(ctx, RecheckEvery, s.recheckTick, s.recheckUsed)
	}()
	n := 0
	every(ctx, SyncEvery, s.tick, func(ctx context.Context) {
		s.syncAll(ctx, n%idleSyncs == idleSyncs-1)
		n++
	})
}

// every calls do every d, or at each tick when there is one, until ctx is done.
func every(ctx context.Context, d time.Duration, tick <-chan time.Time, do func(context.Context)) {
	if tick == nil {
		t := time.NewTicker(d)
		defer t.Stop()
		tick = t.C
	}
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick:
			do(ctx)
		}
	}
}

// recheckUsed rechecks the doors with connections here. One that can't be read keeps them: it may not have changed.
func (s *Service) recheckUsed(ctx context.Context) {
	used := map[doorKey]struct{}{}
	s.mu.Lock()
	for dk := range s.open {
		used[dk] = struct{}{}
	}
	for dk := range s.served {
		used[dk] = struct{}{}
	}
	s.mu.Unlock()
	for dk := range used {
		_, _ = s.recheck(tenant.WithID(ctx, dk.tid), dk.id)
	}
}

// idleSyncs: a client without doors, as most are, is synced by the timer only every idleSyncs-th time. A new door
// reaches it at once by the change feed; the timer only makes up for a change that got lost.
const idleSyncs = 12

// syncAll syncs the entry clients that have doors, with idle all that take doors, syncsAtOnce at a time.
func (s *Service) syncAll(ctx context.Context, idle bool) {
	s.mu.Lock()
	clients := make([]clientKey, 0, len(s.synced))
	for ck, has := range s.synced {
		if has || idle {
			clients = append(clients, ck)
		}
	}
	s.mu.Unlock()
	var wg sync.WaitGroup
	slots := make(chan struct{}, syncsAtOnce)
	for _, ck := range clients {
		slots <- struct{}{}
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer func() { <-slots }()
			s.Sync(tenant.WithID(ctx, ck.tid), ck.id)
		}()
	}
	wg.Wait()
}
