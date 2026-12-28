package deviceprofiles

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/pohcee/procy-server/server/cgroups"
	"github.com/pohcee/procy-server/server/cluster"
	"github.com/pohcee/procy-server/server/dispatch"
	"github.com/pohcee/procy-server/share/devicesettings"
	"github.com/pohcee/procy-server/share/logger"
	"github.com/pohcee/procy-server/share/tenant"
)

// Device is what the server knows of a device (connected anywhere in the cluster, or as stored).
type Device struct {
	ID, Name  string
	Connected bool
	// SettingsVersion is what its client said at its last connect, at ConnectedAt.
	SettingsVersion int
	ConnectedAt     time.Time
	Subject         cgroups.Subject
}

// Devices reads the devices of the tenant of ctx.
type Devices interface {
	// Device returns nil without the device.
	Device(ctx context.Context, clientID string) (*Device, error)
	Devices(ctx context.Context) ([]Device, error)
}

// Groups reads the client groups of the tenant of ctx (cgroups.ClientGroupProvider).
type Groups interface {
	GetAll(ctx context.Context) ([]*cgroups.ClientGroup, error)
}

// Pusher sends put_settings (dispatch.Dispatcher).
type Pusher interface {
	PutSettings(ctx context.Context, clientID string, put devicesettings.Put) (*devicesettings.Reply, error)
}

// Options make a Service.
type Options struct {
	Store   Store
	Devices Devices
	Groups  Groups
	Pusher  Pusher
	// Tunnels makes the tunnels of profiles; nil: profiles have none here.
	Tunnels *Tunnels
	// Storage makes the copies and cloud drives of profiles; nil: profiles have none here.
	Storage *StorageItems
	// Cluster says which tenants there are and who runs the periodic work; nil: cluster.Standalone.
	Cluster cluster.Coordinator
	// Debounce is how long a change waits for more changes before the devices are sent their settings (default 1 s).
	Debounce time.Duration
	// MonitoringOff: the server takes no measurements, so devices don't measure whatever their settings are.
	MonitoringOff bool
	// SyncEvery is how often every device is looked at, for what was missed (default 5 minutes).
	SyncEvery time.Duration
	Log       *logger.Logger
	Now       func() time.Time
}

const (
	defaultDebounce  = time.Second
	defaultSyncEvery = 5 * time.Minute
	syncLease        = "device_settings_sync"
	// pushTimeout bounds one send, the device's answer included; a send older than staleAfter is taken as lost.
	pushTimeout = 45 * time.Second
	staleAfter  = time.Minute
	// retryAfter is how long after a failed send the next is tried, up to retries times; then the sync does it.
	retryAfter = 5 * time.Second
	retries    = 3
	// pushParallel is how many devices this process sends their settings at once, all tenants together.
	pushParallel = 16
	// connectDelay collects the devices that connect at about the same time (a server that restarted).
	connectDelay = 200 * time.Millisecond
	// fewDevices is up to how many devices are read one by one instead of all of the tenant's.
	fewDevices = 20
	maxErrText = 300
	maxCards   = 200
)

// Service sends devices their settings: after a connect, after a change, and what was missed every SyncEvery. In a
// cluster every api process does, and each send is claimed by one.
//
// The devices to look at are collected per tenant, and one plan at a time works out what those need (one read of the
// profiles for all of them). The sends of all tenants then share pushParallel slots; one that waits is replaced or
// dropped by a later plan, so that a device never gets settings that were changed while it waited.
type Service struct {
	o    Options
	life context.Context //nolint:containedctx // the server's: sends run after the call that caused them returned

	mu      sync.Mutex
	dirty   map[tenant.ID]*batch
	waiting map[deviceKey]job
	retried map[deviceKey]int
	// seen is what counts of a device that was looked at last (fingerprint): the change feed tells of every
	// heartbeat and tunnel too
	seen map[deviceKey]string

	slots chan struct{}

	// itemsDue are the tenants whose tunnels, copies and drives are compared soon; itemsLocks has one of a tenant at a time
	itemsDue   map[tenant.ID]*itemsRun
	itemsLocks map[tenant.ID]*sync.Mutex
}

// deviceKey is a device; with id "" every device of the tenant.
type deviceKey struct {
	tid tenant.ID
	id  string
}

// batch is the devices of a tenant to look at.
type batch struct {
	all      bool
	ids      map[string]bool
	due      time.Time // of timer
	timer    *time.Timer
	planning bool // a plan runs, of what was collected before
}

// job is a send that is needed.
type job struct {
	d   Device
	set Settings
}

// NewService returns a Service; life is the server's context.
func NewService(life context.Context, o Options) (*Service, error) {
	if o.Store == nil || o.Devices == nil || o.Groups == nil || o.Pusher == nil {
		return nil, errors.New("device profiles: Store, Devices, Groups and Pusher are required")
	}
	if o.Cluster == nil {
		o.Cluster = cluster.Standalone{}
	}
	if o.Debounce <= 0 {
		o.Debounce = defaultDebounce
	}
	if o.SyncEvery <= 0 {
		o.SyncEvery = defaultSyncEvery
	}
	if o.Log == nil {
		o.Log = logger.NewLogger("device-settings", logger.LogOutput{}, logger.LogLevelError)
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	if life == nil {
		life = context.Background()
	}
	return &Service{o: o, life: life, dirty: map[tenant.ID]*batch{}, waiting: map[deviceKey]job{},
		retried: map[deviceKey]int{}, seen: map[deviceKey]string{}, slots: make(chan struct{}, pushParallel),
		itemsDue: map[tenant.ID]*itemsRun{}, itemsLocks: map[tenant.ID]*sync.Mutex{}}, nil
}

// Store is the service's store.
func (s *Service) Store() Store { return s.o.Store }

// Changed looks at a device soon and sends it its settings if they changed; clientID "": every device of the tenant.
func (s *Service) Changed(tid tenant.ID, clientID string) {
	s.schedule(deviceKey{tid, clientID}, s.o.Debounce)
}

// Connected is Changed sooner, for a device that connected to this server.
func (s *Service) Connected(ctx context.Context, clientID string) {
	if tid, err := tenant.FromContext(ctx); err == nil {
		s.schedule(deviceKey{tid, clientID}, min(connectDelay, s.o.Debounce))
	}
}

// schedule has k looked at after delay, with what else is by then.
func (s *Service) schedule(k deviceKey, delay time.Duration) {
	s.mu.Lock()
	defer s.mu.Unlock()
	b := s.dirty[k.tid]
	if b == nil {
		b = &batch{ids: map[string]bool{}}
		s.dirty[k.tid] = b
	}
	if k.id == "" {
		b.all = true
	} else {
		b.ids[k.id] = true
	}
	due := time.Now().Add(delay)
	if b.timer != nil {
		if !due.Before(b.due) || !b.timer.Stop() {
			return // the one that runs, or is about to, takes k too
		}
	}
	b.due = due
	b.timer = time.AfterFunc(delay, func() { s.fire(k.tid) })
}

// fire plans what was collected of the tenant, unless a plan runs: that one's end does.
func (s *Service) fire(tid tenant.ID) {
	for {
		s.mu.Lock()
		b := s.dirty[tid]
		if b == nil { // planned already
			s.mu.Unlock()
			return
		}
		b.timer = nil
		if b.planning {
			s.mu.Unlock()
			return
		}
		all, ids := b.all, b.ids
		if (!all && len(ids) == 0) || s.life.Err() != nil {
			delete(s.dirty, tid)
			s.mu.Unlock()
			return
		}
		b.all, b.ids, b.planning = false, map[string]bool{}, true
		s.mu.Unlock()

		s.plan(tid, all, ids)

		s.mu.Lock()
		b.planning = false
		wait := b.timer != nil
		s.mu.Unlock()
		if wait {
			return
		}
	}
}

func (s *Service) plan(tid tenant.ID, all bool, ids map[string]bool) {
	s.itemsSoon(tid, itemsDelay)
	ctx := tenant.WithID(s.life, tid)
	jobs, err := s.jobs(ctx, all, ids)
	if err != nil {
		s.o.Log.Errorf("device settings of %s: %v", tid, err)
		if all {
			ids = map[string]bool{"": true}
		}
		for id := range ids {
			s.retry(deviceKey{tid, id})
		}
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if all {
		delete(s.retried, deviceKey{tid: tid})
		for k := range s.waiting {
			if k.tid == tid {
				delete(s.waiting, k)
			}
		}
	}
	needed := map[string]bool{}
	for _, j := range jobs {
		needed[j.d.ID] = true
	}
	for id := range ids {
		if k := (deviceKey{tid, id}); !needed[id] {
			delete(s.waiting, k)
			delete(s.retried, k)
		}
	}
	for _, j := range jobs {
		k := deviceKey{tid, j.d.ID}
		s.waiting[k] = j
		go s.send(ctx, k)
	}
}

// send does the send of k that waits, once there is a slot; if there is none any more, another did or it isn't needed.
func (s *Service) send(ctx context.Context, k deviceKey) {
	select {
	case s.slots <- struct{}{}:
	case <-s.life.Done():
		return
	}
	defer func() { <-s.slots }()
	s.mu.Lock()
	j, ok := s.waiting[k]
	delete(s.waiting, k)
	s.mu.Unlock()
	if !ok {
		return
	}
	if err := s.push(ctx, &j.d, j.set, false); err != nil {
		s.o.Log.Infof("device %s of %s: its settings weren't sent: %v", k.id, k.tid, err)
		s.retry(k)
		return
	}
	s.mu.Lock()
	delete(s.retried, k)
	s.mu.Unlock()
	s.itemsSoon(k.tid, itemsDelay) // the device said its addresses
}

func (s *Service) retry(k deviceKey) {
	s.mu.Lock()
	n := s.retried[k]
	if n >= retries {
		delete(s.retried, k)
		s.mu.Unlock()
		return
	}
	s.retried[k] = n + 1
	s.mu.Unlock()
	time.AfterFunc(retryAfter, func() {
		if s.life.Err() == nil {
			s.schedule(k, 0)
		}
	})
}

// layers is what the settings of a tenant's devices are worked out from.
type layers struct {
	profiles []Profile
	groups   map[string]*cgroups.ClientGroup
	own      map[string]Settings
}

// layers reads them; of only the devices only, if any are given.
func (s *Service) layers(ctx context.Context, only ...string) (*layers, error) {
	profiles, err := s.o.Store.List(ctx)
	if err != nil {
		return nil, err
	}
	l := &layers{profiles: profiles, groups: map[string]*cgroups.ClientGroup{}, own: map[string]Settings{}}
	used := false
	for _, p := range profiles {
		used = used || len(p.ClientGroupIDs) > 0
	}
	if used {
		all, err := s.o.Groups.GetAll(ctx)
		if err != nil {
			return nil, err
		}
		for _, g := range all {
			l.groups[g.ID] = g
		}
	}
	if len(only) > 0 {
		for _, id := range only {
			o, err := s.o.Store.GetOwn(ctx, id)
			if err != nil {
				return nil, err
			}
			if o != nil {
				l.own[id] = o.Settings
			}
		}
		return l, nil
	}
	own, err := s.o.Store.ListOwn(ctx)
	if err != nil {
		return nil, err
	}
	for _, o := range own {
		l.own[o.ClientID] = o.Settings
	}
	return l, nil
}

func (l *layers) resolve(d *Device) (Settings, []Effective, []Profile) {
	mine := For(&d.Subject, l.profiles, l.groups)
	set, effective := Resolve(l.own[d.ID], mine)
	return set, effective, mine
}

// jobs returns the sends that are needed of the devices ids (all: of every device of the tenant of ctx). A device
// that isn't connected, doesn't take settings or has them needs none.
func (s *Service) jobs(ctx context.Context, all bool, ids map[string]bool) ([]job, error) {
	var devices []Device
	statuses := map[string]*Status{}
	few := !all && len(ids) <= fewDevices
	var only []string
	if few {
		for id := range ids {
			d, err := s.o.Devices.Device(ctx, id)
			if err != nil {
				return nil, err
			}
			if d == nil || !d.Connected || d.SettingsVersion < 1 {
				continue
			}
			if statuses[id], err = s.o.Store.GetStatus(ctx, id); err != nil {
				return nil, err
			}
			devices, only = append(devices, *d), append(only, id)
		}
	} else {
		list, err := s.o.Devices.Devices(ctx)
		if err != nil {
			return nil, err
		}
		for _, d := range list {
			if d.Connected && d.SettingsVersion >= 1 && (all || ids[d.ID]) {
				devices = append(devices, d)
			}
		}
	}
	if len(devices) == 0 {
		return nil, nil
	}
	if !few {
		list, err := s.o.Store.ListStatus(ctx)
		if err != nil {
			return nil, err
		}
		for i := range list {
			statuses[list[i].ClientID] = &list[i]
		}
	}
	l, err := s.layers(ctx, only...)
	if err != nil {
		return nil, err
	}
	var out []job
	for _, d := range devices {
		set, _, _ := l.resolve(&d)
		if st := statuses[d.ID]; st != nil && st.Key == keyOf(d.ConnectedAt, set) && !st.Pending && st.Error == "" {
			continue
		}
		out = append(out, job{d: d, set: set})
	}
	return out, nil
}

// push sends set to d unless it was sent already on this connection, or is being sent.
func (s *Service) push(ctx context.Context, d *Device, set Settings, force bool) error {
	claim := uuid.NewString()
	ok, err := s.o.Store.Claim(ctx, d.ID, keyOf(d.ConnectedAt, set), claim, s.o.Now().Add(-staleAfter), force)
	if err != nil || !ok {
		return err
	}
	pctx, cancel := context.WithTimeout(ctx, pushTimeout)
	defer cancel()
	reply, sendErr := s.o.Pusher.PutSettings(pctx, d.ID, set)
	errText := ""
	if sendErr != nil {
		reply, errText = nil, truncate(sendErr.Error(), maxErrText)
	}
	latest, err := s.o.Store.Finish(ctx, d.ID, claim, bounded(reply), errText)
	switch {
	case err != nil:
		return fmt.Errorf("storing the answer: %w", err)
	case !latest && !force:
		// Another send began meanwhile, and which of the two the device took last isn't known: once more.
		return s.again(ctx, d.ID)
	case errors.Is(sendErr, dispatch.ErrSettingsUnsupported):
		return nil // it connected again, with another client or configuration: its connect is looked at
	}
	return sendErr
}

func (s *Service) again(ctx context.Context, clientID string) error {
	d, err := s.o.Devices.Device(ctx, clientID)
	if err != nil || d == nil || !d.Connected || d.SettingsVersion < 1 {
		return err
	}
	l, err := s.layers(ctx, clientID)
	if err != nil {
		return err
	}
	set, _, _ := l.resolve(d)
	return s.push(ctx, d, set, true)
}

// bounded limits what a device's answer may store.
func bounded(r *devicesettings.Reply) *devicesettings.Reply {
	if r == nil {
		return nil
	}
	c := *r
	c.Problems = c.Problems[:min(len(c.Problems), 20)]
	for i := range c.Problems {
		c.Problems[i].Setting, c.Problems[i].Message = truncate(c.Problems[i].Setting, 100), truncate(c.Problems[i].Message, maxErrText)
	}
	c.NetworkCards = c.NetworkCards[:min(len(c.NetworkCards), maxCards)]
	for i := range c.NetworkCards {
		n := &c.NetworkCards[i]
		n.Name, n.Addresses = truncate(n.Name, maxErrText), n.Addresses[:min(len(n.Addresses), 50)]
		for j := range n.Addresses {
			n.Addresses[j] = truncate(n.Addresses[j], 100)
		}
	}
	return &c
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return strings.ToValidUTF8(s[:n], "")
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
			s.syncTenants(ctx)
		}
	}
}

func (s *Service) syncTenants(ctx context.Context) {
	tenants, err := s.o.Cluster.Tenants(ctx)
	if err != nil {
		s.o.Log.Errorf("device settings: tenants: %v", err)
		return
	}
	for _, tid := range tenants {
		if ok, err := s.o.Cluster.Lease(ctx, syncLease, tid, s.o.SyncEvery+time.Minute); err != nil || !ok {
			continue
		}
		s.schedule(deviceKey{tid: tid}, 0)
	}
}

// ---- the change feed of a cluster

// Entities of the change feed: tables device_profiles (key: the profile) and device_settings (key: the device).
const (
	EntityProfiles = "device_profiles"
	EntityOwn      = "device_settings"
)

var _ cluster.Watcher = (*Service)(nil)

// OnChanges looks at the devices that changes may concern.
func (s *Service) OnChanges(ctx context.Context, changes []cluster.Change) {
	for _, c := range changes {
		switch c.Entity {
		case EntityProfiles, cluster.EntityClientGroups:
			s.Changed(c.Tenant, "")
		case EntityOwn:
			s.Changed(c.Tenant, c.Key)
		case cluster.EntityClients:
			k := deviceKey{c.Tenant, c.Key}
			if c.Op == cluster.OpDelete {
				// of the row the server or the one a device process keeps: the device may still be there
				s.mu.Lock()
				delete(s.seen, k)
				s.mu.Unlock()
				continue
			}
			d, err := s.o.Devices.Device(tenant.WithID(ctx, c.Tenant), c.Key)
			if err != nil {
				s.Changed(c.Tenant, c.Key)
				continue
			}
			if d != nil && s.changed(k, d) {
				s.Changed(c.Tenant, c.Key)
			}
		}
	}
}

// changed reports whether what counts of the device is other than when it was looked at last.
func (s *Service) changed(k deviceKey, d *Device) bool {
	f := d.fingerprint()
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.seen[k] == f {
		return false
	}
	s.seen[k] = f
	return true
}

func (d *Device) fingerprint() string {
	return string(mustJSON([]any{d.Connected, d.SettingsVersion, d.ConnectedAt, d.Subject}))
}

// OnReset looks at every device of every tenant: changes may have been missed.
func (s *Service) OnReset(context.Context) {
	go func() {
		tenants, err := s.o.Cluster.Tenants(s.life)
		if err != nil {
			s.o.Log.Errorf("device settings: tenants: %v", err)
			return
		}
		for _, tid := range tenants {
			s.Changed(tid, "")
		}
	}()
}
