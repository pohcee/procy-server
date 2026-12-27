package deviceprofiles

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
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
	// Cluster says which tenants there are and who runs the periodic work; nil: cluster.Standalone.
	Cluster cluster.Coordinator
	// Debounce is how long a change waits for more changes before the devices are sent their settings (default 1 s).
	Debounce time.Duration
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
	retryAfter   = 5 * time.Second
	retries      = 3
	pushParallel = 8
	maxErrText   = 300
	maxCards     = 200
)

// Service sends devices their settings: after a connect, after a change, and what was missed every SyncEvery. In a
// cluster every api process does, and each send is claimed by one.
type Service struct {
	o    Options
	life context.Context //nolint:containedctx // the server's: sends run after the call that caused them returned

	mu      sync.Mutex
	timers  map[deviceKey]*time.Timer
	retried map[deviceKey]int
	// seen is what counts of a device that was looked at last (fingerprint): the change feed tells of every
	// heartbeat and tunnel too
	seen map[deviceKey]string

	syncing atomic.Bool
}

// deviceKey is a device; with id "" every device of the tenant.
type deviceKey struct {
	tid tenant.ID
	id  string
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
	return &Service{o: o, life: life, timers: map[deviceKey]*time.Timer{}, retried: map[deviceKey]int{},
		seen: map[deviceKey]string{}}, nil
}

// Store is the service's store.
func (s *Service) Store() Store { return s.o.Store }

// Changed looks at a device soon and sends it its settings if they changed; clientID "": every device of the tenant.
func (s *Service) Changed(tid tenant.ID, clientID string) {
	s.schedule(deviceKey{tid, clientID}, s.o.Debounce)
}

// Connected is Changed at once, for a device that connected to this server.
func (s *Service) Connected(ctx context.Context, clientID string) {
	if tid, err := tenant.FromContext(ctx); err == nil {
		s.schedule(deviceKey{tid, clientID}, 0)
	}
}

func (s *Service) schedule(k deviceKey, delay time.Duration) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.timers[k] != nil {
		return
	}
	s.timers[k] = time.AfterFunc(delay, func() { s.fire(k) })
}

func (s *Service) fire(k deviceKey) {
	s.mu.Lock()
	delete(s.timers, k)
	s.mu.Unlock()
	if s.life.Err() != nil {
		return
	}
	ctx := tenant.WithID(s.life, k.tid)
	if k.id == "" {
		if err := s.SyncAll(ctx); err != nil {
			s.o.Log.Errorf("device settings of %s: %v", k.tid, err)
			s.retry(k)
			return
		}
	} else if err := s.Sync(ctx, k.id); err != nil {
		s.o.Log.Infof("device %s of %s: its settings weren't sent: %v", k.id, k.tid, err)
		s.retry(k)
		return
	}
	s.mu.Lock()
	delete(s.retried, k)
	s.mu.Unlock()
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
	s.schedule(k, retryAfter)
}

// layers is what the settings of a tenant's devices are worked out from.
type layers struct {
	profiles []Profile
	groups   map[string]*cgroups.ClientGroup
	own      map[string]Settings
}

func (s *Service) layers(ctx context.Context) (*layers, error) {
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

// Sync sends a device its settings unless it has them. A device that isn't connected, or doesn't take settings, is
// left alone.
func (s *Service) Sync(ctx context.Context, clientID string) error {
	d, err := s.o.Devices.Device(ctx, clientID)
	if err != nil || d == nil || !d.Connected || d.SettingsVersion < 1 {
		return err
	}
	l, err := s.layers(ctx)
	if err != nil {
		return err
	}
	set, _, _ := l.resolve(d)
	return s.push(ctx, d, set, false)
}

// SyncAll is Sync for every device of the tenant of ctx.
func (s *Service) SyncAll(ctx context.Context) error {
	devices, err := s.o.Devices.Devices(ctx)
	if err != nil {
		return err
	}
	l, err := s.layers(ctx)
	if err != nil {
		return err
	}
	list, err := s.o.Store.ListStatus(ctx)
	if err != nil {
		return err
	}
	statuses := map[string]*Status{}
	for i := range list {
		statuses[list[i].ClientID] = &list[i]
	}
	sem := make(chan struct{}, pushParallel)
	var wg sync.WaitGroup
	for i := range devices {
		d := &devices[i]
		if !d.Connected || d.SettingsVersion < 1 {
			continue
		}
		set, _, _ := l.resolve(d)
		if st := statuses[d.ID]; st != nil && st.Key == keyOf(d.ConnectedAt, set) && !st.Pending && st.Error == "" {
			continue
		}
		sem <- struct{}{}
		wg.Add(1)
		go func() {
			defer func() { <-sem; wg.Done() }()
			if err := s.push(ctx, d, set, false); err != nil {
				s.o.Log.Infof("device %s: its settings weren't sent: %v", d.ID, err)
				if tid, err := tenant.FromContext(ctx); err == nil {
					s.retry(deviceKey{tid, d.ID})
				}
			}
		}()
	}
	wg.Wait()
	return ctx.Err()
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
	l, err := s.layers(ctx)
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
			if s.syncing.CompareAndSwap(false, true) {
				go func() {
					defer s.syncing.Store(false)
					s.syncTenants(ctx)
				}()
			}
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
		if err := s.SyncAll(tenant.WithID(ctx, tid)); err != nil && ctx.Err() == nil {
			s.o.Log.Errorf("device settings of %s: %v", tid, err)
		}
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
