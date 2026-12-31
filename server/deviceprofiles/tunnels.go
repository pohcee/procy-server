package deviceprofiles

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"

	errors2 "github.com/pohcee/procy-server/server/api/errors"
	"github.com/pohcee/procy-server/server/cgroups"
	"github.com/pohcee/procy-server/server/clients/clientdata"
	"github.com/pohcee/procy-server/server/doors"
	"github.com/pohcee/procy-server/share/devicesettings"
	"github.com/pohcee/procy-server/share/session"
	"github.com/pohcee/procy-server/share/tenant"
)

// Limits of the tunnels of a profile.
const (
	MaxTunnels    = 20
	maxTunnelName = 60 // the device's name follows it in the tunnel's
	maxPortRange  = 1000
)

// Directions of a Tunnel.
const (
	FromDevice = "from_device" // each device of the profile is the entry
	ToDevice   = "to_device"   // each device of the profile is the exit
)

// ListenLAN as listen_host is the entry's address on the network card of its default route.
const ListenLAN = "lan"

// Tunnel is a tunnel between devices (server/doors) that each device of a profile gets one of, in both directions
// always with the same other devices.
type Tunnel struct {
	// ID stays the same for as long as the profile has it: the tunnels made of it follow its changes.
	ID        string `json:"id"`
	Name      string `json:"name"`
	Enabled   *bool  `json:"enabled"` // never nil after Validate; true when left out
	Direction string `json:"direction"`
	// ClientIDs are the devices at the other end, in the order in which they are used (failover).
	ClientIDs []string `json:"client_ids"`
	// ListenHost is an IP address, or ListenLAN with FromDevice.
	ListenHost string `json:"listen_host"`
	Port       int    `json:"port"`
	// PortTo makes Port to PortTo the ports of which each device gets one: with ToDevice, whose tunnels all listen on
	// the same devices. 0 with FromDevice.
	PortTo  int      `json:"port_to,omitempty"`
	Sources []string `json:"sources"`
	Target  string   `json:"target"`
	// Path is how the connections go, as doors.Door.Path has it. "" is a relay.
	Path string `json:"path"`
}

// validateTunnels normalizes list, gives new ones their IDs and checks them.
func validateTunnels(list []Tunnel) ([]Tunnel, error) {
	if len(list) > MaxTunnels {
		return nil, badRequest("invalid_tunnel", "a device profile can have at most %d tunnels", MaxTunnels)
	}
	out := make([]Tunnel, 0, len(list))
	ids := map[string]bool{}
	for i, t := range list {
		bad := func(format string, args ...any) error {
			return badRequest("invalid_tunnel", "tunnels[%d]: %s", i, fmt.Sprintf(format, args...))
		}
		if t.ID == "" {
			t.ID = uuid.NewString()
		}
		if _, err := uuid.Parse(t.ID); err != nil || ids[t.ID] {
			return nil, bad("id: leave it out for a new tunnel")
		}
		ids[t.ID] = true
		t.Name = strings.TrimSpace(t.Name)
		if t.Name == "" || utf8.RuneCountInString(t.Name) > maxTunnelName || strings.ContainsFunc(t.Name, unicode.IsControl) {
			return nil, bad("name: 1 to %d characters", maxTunnelName)
		}
		if t.Enabled == nil {
			on := true
			t.Enabled = &on
		}
		host := t.ListenHost
		switch t.Direction {
		case FromDevice:
			if t.PortTo != 0 {
				return nil, bad("port_to: only with direction %s", ToDevice)
			}
			if host == ListenLAN {
				host = "192.0.2.1" // any, for the check below
			}
		case ToDevice:
			if host == ListenLAN {
				return nil, bad("listen_host: an IP address of the entry device")
			}
			if t.PortTo == 0 {
				t.PortTo = t.Port
			}
			if t.PortTo < t.Port || t.PortTo > 65535 || t.PortTo-t.Port >= maxPortRange {
				return nil, bad("port_to: from port on, up to %d ports", maxPortRange)
			}
		default:
			return nil, bad("direction: %s or %s", FromDevice, ToDevice)
		}
		if len(t.ClientIDs) == 0 {
			return nil, bad("client_ids: at least one device at the other end")
		}
		// a tunnel as it would be made, for the checks of tunnels
		d := t.door("(device)", host, t.Port)
		if err := d.Validate(); err != nil {
			var ae errors2.APIError
			if errors.As(err, &ae) {
				return nil, bad("%s", strings.NewReplacer("entry_client_ids", "client_ids", "exit_client_ids", "client_ids").Replace(ae.Message))
			}
			return nil, err
		}
		if t.ListenHost != ListenLAN {
			t.ListenHost, _, _ = net.SplitHostPort(d.Listen)
		}
		t.Sources, t.Target, t.Path = d.Sources, d.Target, d.Path
		out = append(out, t)
	}
	return out, nil
}

// door is the tunnel of t for a device, listening on host and port.
func (t *Tunnel) door(clientID, host string, port int) doors.Door {
	d := doors.Door{Name: t.Name, Listen: net.JoinHostPort(host, strconv.Itoa(port)), Sources: slices.Clone(t.Sources), Target: t.Target,
		Enabled: *t.Enabled, Path: pathOf(t.Path), ProfileTunnelID: t.ID, ProfileClientID: clientID}
	here, there := []string{clientID}, slices.Clone(t.ClientIDs)
	if t.Direction == ToDevice {
		here, there = there, here
	}
	d.EntryClientIDs, d.ExitClientIDs = here, there
	d.EntryClientID, d.ExitClientID = here[0], there[0]
	return d
}

func pathOf(path string) string { return cmp.Or(path, session.PathRelay) }

// Why a device has no tunnel, or not the one the profile says.
const (
	ProblemNoAddress = "no_address"  // listen_host lan, and the device didn't say its addresses
	ProblemOtherEnd  = "no_device"   // none of the devices at the other end exists any more
	ProblemListen    = "listen_used" // another tunnel listens there
	ProblemNoPort    = "no_port"     // every port of the range is used
	ProblemTooMany   = "too_many"    // the entry device has the most tunnels
	ProblemPending   = "pending"     // made or changed soon
)

// TunnelDevice is what became of a profile's tunnel for one device.
type TunnelDevice struct {
	ProfileID string `json:"-"`
	TunnelID  string `json:"tunnel_id"`
	ClientID  string `json:"client_id"`
	// DoorID is the tunnel's id (/doors), "" without one.
	DoorID  string `json:"door_id"`
	Listen  string `json:"listen"`
	Problem string `json:"problem"` // "": none
}

type tunnelKey struct{ profile, tunnel, client string }

func keyOfDoor(d *doors.Door) tunnelKey {
	return tunnelKey{d.ProfileID, d.ProfileTunnelID, d.ProfileClientID}
}

// tunnelPlan is what has to be done so that the devices have the tunnels of their profiles.
type tunnelPlan struct {
	remove, change, add []doors.Door
	before              map[string]*doors.Door // what the tunnels of change are, by id
	later               bool                   // one is left for a later look: see tunnelsInput.settled
	devices             []TunnelDevice
}

type tunnelsInput struct {
	have     []doors.Door // every tunnel between devices of the tenant
	profiles []Profile
	groups   map[string]*cgroups.ClientGroup
	devices  []Device
	statuses map[string]*Status
	perEntry int // the most tunnels of an entry device
	// settled: a tunnel that changed after it isn't taken away because its device isn't of the profile. This process
	// may not know yet what made another one think it is.
	settled time.Time
}

// planTunnels compares the tunnels there are with those of the profiles. A tunnel is only taken away when its device
// is known and isn't of the profile (any more), or the profile doesn't have it: never because something couldn't be
// read. The database takes away those of deleted devices.
func planTunnels(in tunnelsInput) tunnelPlan {
	p := tunnelPlan{before: map[string]*doors.Door{}}
	devices := slices.Clone(in.devices)
	slices.SortFunc(devices, func(a, b Device) int { return strings.Compare(a.ID, b.ID) })
	known := make(map[string]*Device, len(devices))
	for i := range devices {
		known[devices[i].ID] = &devices[i]
	}
	var want []wantedTunnel // in the order in which they get addresses
	wants := map[tunnelKey]bool{}
	for i := range in.profiles {
		pr := &in.profiles[i]
		if len(pr.Tunnels) == 0 {
			continue
		}
		for j := range devices {
			d := &devices[j]
			subject := d.Subject
			subject.ConnectionState = string(clientdata.Connected) // a device keeps its tunnels while it is away
			if !pr.isFor(&subject, in.groups) {
				continue
			}
			for k := range pr.Tunnels {
				t := &pr.Tunnels[k]
				if slices.Contains(t.ClientIDs, d.ID) {
					continue // the other end itself
				}
				key := tunnelKey{pr.ID, t.ID, d.ID}
				want = append(want, wantedTunnel{key, t, d})
				wants[key] = true
			}
		}
	}

	used := map[string]string{} // "entry address" to the tunnel's id
	count := map[string]int{}   // of an entry's tunnels
	occupy := func(d *doors.Door) {
		for _, e := range d.Entries() {
			used[e+" "+d.Listen] = d.ID
			count[e]++
		}
	}
	leave := func(d *doors.Door) {
		for _, e := range d.Entries() {
			if used[e+" "+d.Listen] == d.ID {
				delete(used, e+" "+d.Listen)
			}
			count[e]--
		}
	}
	mine := map[tunnelKey]*doors.Door{}
	for i := range in.have {
		d := &in.have[i]
		if d.ProfileID != "" {
			key := keyOfDoor(d)
			if gone := !hasTunnel(in.profiles, key); gone || !wants[key] && known[d.ProfileClientID] != nil {
				if gone || !d.UpdatedAt.After(in.settled) {
					p.remove = append(p.remove, *d)
					continue
				}
				p.later = true
			}
			mine[key] = d
		}
		occupy(d)
	}

	for _, w := range want {
		old := mine[w.key]
		info := TunnelDevice{ProfileID: w.key.profile, TunnelID: w.key.tunnel, ClientID: w.key.client}
		if old != nil {
			info.DoorID, info.Listen = old.ID, old.Listen
			leave(old)
		}
		next, problem := w.next(old, known, used, count, in)
		switch {
		case problem != "":
			info.Problem = problem
		case old == nil:
			next.ID = uuid.NewString()
			p.add = append(p.add, next)
			info.Listen, info.Problem = next.Listen, ProblemPending
			occupy(&next)
		case !sameTunnel(old, &next):
			next.ID, next.CreatedAt, next.CreatedBy = old.ID, old.CreatedAt, old.CreatedBy
			p.before[old.ID] = old
			p.change = append(p.change, next)
			info.Listen, info.Problem = next.Listen, ProblemPending
			occupy(&next)
		default:
			occupy(old)
		}
		if problem != "" && old != nil {
			occupy(old) // stays as it is
		}
		p.devices = append(p.devices, info)
	}
	return p
}

func hasTunnel(profiles []Profile, key tunnelKey) bool {
	for i := range profiles {
		if profiles[i].ID == key.profile {
			return slices.ContainsFunc(profiles[i].Tunnels, func(t Tunnel) bool { return t.ID == key.tunnel })
		}
	}
	return false
}

// wantedTunnel is a profile's tunnel for one device.
type wantedTunnel struct {
	key tunnelKey
	t   *Tunnel
	d   *Device
}

// next is the tunnel that w's device should have, or why it can't. old is the one it has, whose address counts as
// free in used.
func (w wantedTunnel) next(old *doors.Door, known map[string]*Device, used map[string]string, count map[string]int, in tunnelsInput) (doors.Door, string) {
	t := *w.t
	// a device that the tunnel has exists, also when it isn't known here (yet): the database takes out deleted ones
	has := func(id string) bool {
		return old != nil && (slices.Contains(old.Entries(), id) || slices.Contains(old.Exits(), id))
	}
	t.ClientIDs = slices.DeleteFunc(slices.Clone(t.ClientIDs), func(id string) bool { return known[id] == nil && !has(id) })
	if len(t.ClientIDs) == 0 {
		return doors.Door{}, ProblemOtherEnd
	}
	oldHost, oldPort := "", 0
	if old != nil {
		host, port, _ := net.SplitHostPort(old.Listen)
		oldHost = host
		oldPort, _ = strconv.Atoi(port)
	}
	entries := t.ClientIDs
	host, first, last := t.ListenHost, t.Port, t.PortTo
	if t.Direction == FromDevice {
		entries, last = []string{w.d.ID}, t.Port
		if host == ListenLAN {
			if host = lanAddress(in.statuses[w.d.ID]); host == "" {
				host = oldHost // as it was, until the device says its addresses again
			}
			if host == "" {
				return doors.Door{}, ProblemNoAddress
			}
		}
	}
	for _, e := range entries {
		if count[e] >= in.perEntry {
			return doors.Door{}, ProblemTooMany
		}
	}
	free := func(port int) bool {
		listen := net.JoinHostPort(host, strconv.Itoa(port))
		return !slices.ContainsFunc(entries, func(e string) bool { return used[e+" "+listen] != "" })
	}
	port := 0
	if oldPort >= first && oldPort <= last && free(oldPort) {
		port = oldPort // a device keeps its port
	}
	for n := first; port == 0 && n <= last; n++ {
		if free(n) {
			port = n
		}
	}
	if port == 0 {
		if first == last {
			return doors.Door{}, ProblemListen
		}
		return doors.Door{}, ProblemNoPort
	}
	d := t.door(w.d.ID, host, port)
	d.ProfileID, d.Name = w.key.profile, tunnelName(t.Name, w.d)
	return d, ""
}

// tunnelName is the name of a device's tunnel: the profile tunnel's and the device's.
func tunnelName(name string, d *Device) string {
	of := []rune(strings.TrimSpace(cmp.Or(d.Name, d.ID)))
	room := doors.MaxNameLength - utf8.RuneCountInString(name) - len(" ()")
	if len(of) > room {
		of = append(of[:room-1], '…')
	}
	return name + " (" + string(of) + ")"
}

// lanAddress is the device's address on the card of its default route, IPv4 before IPv6; "" when it isn't known.
func lanAddress(st *Status) string {
	if st == nil || st.Reply == nil {
		return ""
	}
	i := slices.IndexFunc(st.Reply.NetworkCards, func(c devicesettings.NetworkCard) bool { return c.DefaultRoute })
	if i < 0 {
		return ""
	}
	v6 := ""
	for _, a := range st.Reply.NetworkCards[i].Addresses {
		ip, err := netip.ParseAddr(a)
		switch {
		case err != nil || ip.IsLinkLocalUnicast():
		case ip.Is4():
			return ip.String()
		case v6 == "":
			v6 = ip.String()
		}
	}
	return v6
}

func sameTunnel(a, b *doors.Door) bool {
	return a.Name == b.Name && a.Listen == b.Listen && a.Target == b.Target && a.Enabled == b.Enabled && pathOf(a.Path) == pathOf(b.Path) &&
		slices.Equal(a.Sources, b.Sources) && slices.Equal(a.Entries(), b.Entries()) && slices.Equal(a.Exits(), b.Exits())
}

// Tunnels makes the tunnels of profiles.
type Tunnels struct {
	Store doors.Store
	// PerEntry is the most tunnels of an entry device ([doors] max_per_client).
	PerEntry int
	// Changed applies a change of a tunnel on the devices (doors.Service).
	Changed func(ctx context.Context, id string)
	// Audit records a change; before is nil for a new tunnel, after for one that was deleted.
	Audit func(ctx context.Context, before, after *doors.Door)
}

// itemsDelay is how long the tunnels, copies and drives wait for further changes: many devices may connect or change at once.
const itemsDelay = 2 * time.Second

// itemsGrace is how long after a change of one, in a cluster, what this process knows of the devices may be older.
const itemsGrace = 10 * time.Second

// itemsRun is a comparison of a tenant's tunnels, copies and drives that is due.
type itemsRun struct {
	at    time.Time
	timer *time.Timer
}

// TunnelsOn reports whether profiles can have tunnels here.
func (s *Service) TunnelsOn() bool { return s.o.Tunnels != nil }

// itemsSoon has the tunnels, copies and drives of the tenant compared with its profiles soon.
func (s *Service) itemsSoon(tid tenant.ID, delay time.Duration) {
	if s.o.Tunnels == nil && s.o.Storage == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	at := time.Now().Add(delay)
	if due := s.itemsDue[tid]; due != nil {
		if !at.Before(due.at) || !due.timer.Stop() {
			return // that one is sooner, or about to run
		}
	}
	s.itemsDue[tid] = &itemsRun{at: at, timer: time.AfterFunc(delay, func() {
		lock := s.itemsLock(tid)
		lock.Lock()
		defer lock.Unlock()
		s.mu.Lock()
		delete(s.itemsDue, tid) // what changes from now on is for the next
		s.mu.Unlock()
		if s.life.Err() != nil {
			return
		}
		ctx := tenant.WithID(s.life, tid)
		var tunnels, storage error
		if s.o.Tunnels != nil {
			tunnels = s.SyncTunnels(ctx)
		}
		if s.o.Storage != nil {
			storage = s.SyncStorage(ctx)
		}
		if err := errors.Join(tunnels, storage); err != nil {
			s.o.Log.Infof("tunnels, copies and cloud drives of the device profiles of %s: %v; trying again", tid, err)
			s.itemsSoon(tid, 10*itemsDelay)
		}
	})}
}

func (s *Service) itemsLock(tid tenant.ID) *sync.Mutex {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.itemsLocks[tid] == nil {
		s.itemsLocks[tid] = &sync.Mutex{}
	}
	return s.itemsLocks[tid]
}

// lookAgain has the tenant compared again: soon when another process was at it (raced), or once what this one knows of
// the devices is up to date (later).
func (s *Service) lookAgain(tid tenant.ID, raced, later bool) {
	switch {
	case raced:
		s.itemsSoon(tid, itemsDelay)
	case later:
		s.itemsSoon(tid, itemsGrace)
	}
}

// settled is tunnelsInput.settled now.
func (s *Service) settled() time.Time {
	if s.o.Cluster.Clustered() {
		return s.o.Now().Add(-itemsGrace)
	}
	return s.o.Now()
}

func (s *Service) groupsAndDevices(ctx context.Context) (map[string]*cgroups.ClientGroup, []Device, error) {
	all, err := s.o.Groups.GetAll(ctx)
	if err != nil {
		return nil, nil, err
	}
	groups := map[string]*cgroups.ClientGroup{}
	for _, g := range all {
		groups[g.ID] = g
	}
	devices, err := s.o.Devices.Devices(ctx)
	return groups, devices, err
}

func (s *Service) planTunnels(ctx context.Context) (tunnelPlan, []Profile, error) {
	// the tunnels first: one made since by another process isn't taken for one that no profile has
	have, err := s.o.Tunnels.Store.List(ctx)
	if err != nil {
		return tunnelPlan{}, nil, err
	}
	profiles, err := s.o.Store.List(ctx)
	if err != nil {
		return tunnelPlan{}, nil, err
	}
	if !slices.ContainsFunc(have, func(d doors.Door) bool { return d.ProfileID != "" }) &&
		!slices.ContainsFunc(profiles, func(p Profile) bool { return len(p.Tunnels) > 0 }) {
		return tunnelPlan{}, profiles, nil
	}
	in := tunnelsInput{have: have, profiles: profiles, statuses: map[string]*Status{}, perEntry: s.o.Tunnels.PerEntry, settled: s.settled()}
	if in.groups, in.devices, err = s.groupsAndDevices(ctx); err != nil {
		return tunnelPlan{}, nil, err
	}
	list, err := s.o.Store.ListStatus(ctx)
	if err != nil {
		return tunnelPlan{}, nil, err
	}
	for i := range list {
		in.statuses[list[i].ClientID] = &list[i]
	}
	return planTunnels(in), profiles, nil
}

// SyncTunnels makes, changes and takes away tunnels between devices of the tenant of ctx as the profiles say. Of
// several processes that do it at once, one makes or changes each tunnel (the store refuses the others), and the others
// look again.
func (s *Service) SyncTunnels(ctx context.Context) error {
	p, profiles, err := s.planTunnels(ctx)
	if err != nil {
		return err
	}
	by := map[string]string{}
	for _, pr := range profiles {
		by[pr.ID] = pr.UpdatedBy
	}
	t, now := s.o.Tunnels, s.o.Now().UTC()
	var failed error
	sem := make(chan struct{}, pushParallel)
	var wg sync.WaitGroup
	each := func(list []doors.Door, do func(d *doors.Door) (bool, error)) {
		for i := range list {
			d := &list[i]
			sem <- struct{}{}
			ok, err := do(d) // one after another: a tunnel may need the address that the one before left
			if err != nil {
				if failed == nil {
					failed = fmt.Errorf("%s: %w", d.Name, err)
				}
			}
			if err != nil || !ok || ctx.Err() != nil {
				<-sem
				continue
			}
			wg.Add(1)
			go func() {
				defer func() { <-sem; wg.Done() }()
				t.Changed(ctx, d.ID)
			}()
		}
	}
	defer wg.Wait()
	raced := false
	each(p.remove, func(d *doors.Door) (bool, error) {
		ok, err := t.Store.Delete(ctx, d.ID)
		if ok && err == nil {
			t.Audit(ctx, d, nil)
		}
		return ok, err
	})
	each(p.change, func(d *doors.Door) (bool, error) {
		d.UpdatedAt, d.UpdatedBy = now, by[d.ProfileID]
		ok, err := t.Store.UpdateFrom(ctx, d, p.before[d.ID].UpdatedAt)
		if ok && err == nil {
			t.Audit(ctx, p.before[d.ID], d)
		}
		raced = raced || !ok && err == nil // another process did, perhaps from an older profile than this one's
		return ok, err
	})
	each(p.add, func(d *doors.Door) (bool, error) {
		d.CreatedAt, d.UpdatedAt, d.CreatedBy, d.UpdatedBy = now, now, by[d.ProfileID], by[d.ProfileID]
		err := t.Store.Insert(ctx, d)
		if errors.Is(err, doors.ErrProfileHas) {
			raced = true
			return false, nil
		}
		if err == nil {
			t.Audit(ctx, nil, d)
		}
		return err == nil, err
	})
	if tid, err := tenant.FromContext(ctx); err == nil {
		s.lookAgain(tid, raced, p.later)
	}
	return failed
}

// TunnelDevices returns what became of the tunnels of each profile of the tenant of ctx, by the profile's id.
func (s *Service) TunnelDevices(ctx context.Context) (map[string][]TunnelDevice, error) {
	out := map[string][]TunnelDevice{}
	if s.o.Tunnels == nil {
		return out, nil
	}
	p, _, err := s.planTunnels(ctx)
	for _, d := range p.devices {
		out[d.ProfileID] = append(out[d.ProfileID], d)
	}
	return out, err
}
