package doors

import (
	"fmt"
	"slices"
	"strings"

	"github.com/pohcee/procy-server/share/clientconfig"
	sharedoors "github.com/pohcee/procy-server/share/doors"
)

// Statuses of a door with several entries or exits (Grouped) and of each device of a door (DeviceStatus).
const (
	// StatusDegraded: the tunnel works through some of its devices, and at least one other device has a problem
	// (DeviceStatus says which). New connections go through the devices that work.
	StatusDegraded = "degraded"
	// StatusReady is the status of an exit device that has nothing missing.
	StatusReady = "ready"
	// StatusNeedsFailover: the entry device takes the tunnel, but only to the first exit device: its rport can't
	// switch to another one (sharedoors.VersionFailover).
	StatusNeedsFailover = "entry_needs_update"
)

// DeviceStatus is the state of one device of a door, as the API shows it.
type DeviceStatus struct {
	ClientID    string `json:"client_id"`
	Role        string `json:"role"` // RoleEntry or RoleExit
	Name        string `json:"name"`
	Fingerprint string `json:"fingerprint"` // as the device reported it; "" when unknown
	Status      string `json:"status"`      // a Status… value: listening or ready when nothing is missing
	Detail      string `json:"detail"`
	Config      string `json:"config"` // the lines for its rport.conf, which it doesn't need with FromServerOn
	// FromServer is whether the device takes its doors from the server: a FromServer… value.
	FromServer string `json:"from_server"`
	Open       int    `json:"open"`        // the open connections it is the entry of; 0 for an exit
	OpenDirect int    `json:"open_direct"` // those of Open that go directly to the exit

	works bool // new connections can go through it, if maybe not as well as they could
}

// EntryReply is what the node of one entry device knows of a door.
type EntryReply struct {
	Reply *sharedoors.Status `json:"reply,omitempty"`
	Open  int                `json:"open"`
	// OpenDirect are those of Open that go directly between the two devices.
	OpenDirect int `json:"open_direct,omitempty"`
}

// DoorViews are the devices of a door as their clients reported them, by client ID.
type DoorViews map[string]ClientView

// ComputeDoorStatus is d's status, with one DeviceStatus per device of d: from what the devices reported (views) and
// what the nodes of its entries know (replies, by entry; a missing entry hasn't answered). A door with one entry and
// one exit has the status ComputeStatus gives it.
func ComputeDoorStatus(d Door, views DoorViews, replies map[string]EntryReply) StatusView {
	open, direct := 0, 0
	for _, r := range replies {
		open += r.Open
		direct += r.OpenDirect
	}
	if !d.Grouped() {
		r := replies[d.EntryClientID]
		s := ComputeStatus(d, views[d.EntryClientID], views[d.ExitClientID], r.Reply, open)
		s.Devices, s.OpenDirect = deviceStatuses(d, views, replies), direct
		return s
	}
	s := StatusView{Open: open, OpenDirect: direct, Devices: deviceStatuses(d, views, replies)}
	if len(s.Devices) > 0 {
		s.EntryConfig, s.ExitConfig = s.Devices[0].Config, s.Devices[len(d.Entries())].Config
	}
	if !d.Enabled {
		s.Status, s.Detail = StatusDisabled, "the tunnel is turned off"
		return s
	}
	var entriesUp, exitsUp int
	var problems []DeviceStatus
	for _, ds := range s.Devices {
		switch {
		case ds.Role == RoleEntry && ds.works:
			entriesUp++
		case ds.Role == RoleExit && ds.works:
			exitsUp++
		}
		if ds.Status != StatusListening && ds.Status != StatusReady {
			problems = append(problems, ds)
		}
	}
	switch {
	case len(problems) == 0:
		s.Status, s.Detail = StatusListening, ""
	case entriesUp > 0 && exitsUp > 0:
		s.Status = StatusDegraded
		parts := make([]string, 0, len(problems))
		for _, p := range problems {
			parts = append(parts, p.Detail)
		}
		s.Detail = fmt.Sprintf("it works through %d of %d entry and %d of %d exit devices; %s", entriesUp, len(d.Entries()),
			exitsUp, len(d.Exits()), strings.Join(parts, "; "))
	default:
		// nothing goes through: the first problem by the order of the statuses
		p := slices.MinFunc(problems, func(a, b DeviceStatus) int { return statusRank(a.Status) - statusRank(b.Status) })
		s.Status, s.Detail = p.Status, p.Detail
	}
	return s
}

func failoverDetail(name string) string {
	return fmt.Sprintf("the entry device %s uses only the first exit device: its rport can't switch to another one yet; update it", name)
}

// statusRank is the place of a status in the order in which they are checked.
func statusRank(s string) int {
	order := []string{StatusDisabled, StatusEntryOffline, StatusExitOffline, StatusEntryNeedsUpdate, StatusExitNeedsUpdate,
		StatusEntryNoKey, StatusExitNoKey, StatusEntryNotConfigured, StatusExitNotConfigured, StatusAddressInUse, StatusError}
	if i := slices.Index(order, s); i >= 0 {
		return i
	}
	return len(order)
}

// deviceStatuses is the state of each device of d: its entries, then its exits, in d's order.
func deviceStatuses(d Door, views DoorViews, replies map[string]EntryReply) []DeviceStatus {
	entries, exits := d.Entries(), d.Exits()
	out := make([]DeviceStatus, 0, len(entries)+len(exits))
	for _, id := range entries {
		v := views[id]
		ds := DeviceStatus{ClientID: id, Role: RoleEntry, Name: v.Name, Fingerprint: v.DeviceKey, FromServer: v.fromServer(),
			Config: entryLines(d, v, views), Open: replies[id].Open, OpenDirect: replies[id].OpenDirect}
		ds.Status, ds.Detail = entryStatus(d, id, views, replies)
		ds.works = ds.Status == StatusListening || ds.Detail == failoverDetail(v.Name)
		out = append(out, ds)
	}
	for _, id := range exits {
		v := views[id]
		ds := DeviceStatus{ClientID: id, Role: RoleExit, Name: v.Name, Fingerprint: v.DeviceKey, FromServer: v.fromServer(),
			Config: exitLines(d, v, views)}
		ds.Status, ds.Detail = exitStatus(d, id, views)
		ds.works = ds.Status == StatusReady
		out = append(out, ds)
	}
	return out
}

// deviceProblem is what keeps a device from taking any door: offline, too old, without a key; "" when nothing.
func deviceProblem(role string, v ClientView) (string, string) {
	switch {
	case !v.Online:
		return role + "_offline", fmt.Sprintf("the %s device %s isn't connected", role, v.Name)
	case needsUpdate(v):
		return role + "_needs_update", updateDetail(role, v)
	case nodeUpdating(v):
		return role + "_needs_update", nodeUpdatingDetail(role, v)
	case doorsOn(v) && v.DoorsVersion < sharedoors.Version:
		return role + "_no_key", noKeyDetail(role, v)
	}
	return "", ""
}

func entryStatus(d Door, id string, views DoorViews, replies map[string]EntryReply) (string, string) {
	v := views[id]
	if st, detail := deviceProblem(RoleEntry, v); st != "" {
		return st, detail
	}
	if directMissing(d, v) {
		return StatusEntryNeedsUpdate, directDetail(RoleEntry, v)
	}
	if detail := groupEntryMismatch(d, v, views); detail != "" {
		return StatusEntryNotConfigured, detail
	}
	r, ok := replies[id]
	if !ok || r.Reply == nil {
		return StatusError, fmt.Sprintf("the entry device %s hasn't answered for this tunnel yet", v.Name)
	}
	switch r.Reply.State {
	case sharedoors.StateListening:
		if len(d.Exits()) > 1 && v.DoorsVersion < sharedoors.VersionFailover {
			return StatusNeedsFailover, failoverDetail(v.Name)
		}
		if detail := narrowerSources(d, v); detail != "" {
			return StatusListening, detail
		}
		return StatusListening, ""
	case sharedoors.StateNotConfigured:
		return StatusEntryNotConfigured, r.Reply.Detail
	case sharedoors.StateAddressInUse:
		return StatusAddressInUse, r.Reply.Detail
	case sharedoors.StateNoKey:
		return StatusEntryNoKey, r.Reply.Detail
	default:
		return StatusError, r.Reply.Detail
	}
}

// groupEntryMismatch says which setting of the entry's config differs from d; "" when it matches. Its keys must
// include each exit's that is known; an entry that can't switch exits needs only the first's.
func groupEntryMismatch(d Door, entry ClientView, views DoorViews) string {
	if entry.managed() {
		return ""
	}
	if !linesOn(entry) {
		return notEnabled("entry", entry)
	}
	i := slices.IndexFunc(entry.Config.Entry, func(e clientconfig.DoorEntry) bool { return sameAddress(e.Listen, d.Listen) })
	if i < 0 {
		return fmt.Sprintf("listen %s isn't in a [[doors.entry]] of the entry device %s", d.Listen, entry.Name)
	}
	e := entry.Config.Entry[i]
	if !sameAddress(e.Target, d.Target) {
		return fmt.Sprintf("target: the entry device's config has %s for listen %s, which differs from the tunnel's %s", e.Target, d.Listen, d.Target)
	}
	exits := d.Exits()
	if entry.DoorsVersion < sharedoors.VersionFailover {
		// it uses exit_key, and only for the first exit
		if xv := views[exits[0]]; xv.DeviceKey != "" && e.ExitKey != xv.DeviceKey {
			return fmt.Sprintf("exit_key: the config of the entry device %s has %s, but the key of the exit device %s is %s",
				entry.Name, e.ExitKey, xv.Name, xv.DeviceKey)
		}
		return ""
	}
	keys := e.Keys()
	for _, x := range exits {
		xv := views[x]
		if xv.DeviceKey != "" && !slices.Contains(keys, xv.DeviceKey) {
			return fmt.Sprintf("exit_keys: the config of the entry device %s lacks the key of the exit device %s, %s",
				entry.Name, xv.Name, xv.DeviceKey)
		}
	}
	return ""
}

func exitStatus(d Door, id string, views DoorViews) (string, string) {
	v := views[id]
	if st, detail := deviceProblem(RoleExit, v); st != "" {
		return st, detail
	}
	if directMissing(d, v) {
		return StatusExitNeedsUpdate, directDetail(RoleExit, v)
	}
	if v.managed() {
		entries := make([]ClientView, 0, len(d.Entries()))
		for _, e := range d.Entries() {
			entries = append(entries, views[e])
		}
		if !hasExitLine(d, v, entries...) {
			if detail := targetBlocked(d, v); detail != "" {
				return StatusExitNotConfigured, detail
			}
		}
		return StatusReady, ""
	}
	if !linesOn(v) {
		return StatusExitNotConfigured, notEnabled("exit", v)
	}
	var keys []string
	found := false
	for _, x := range v.Config.Exit {
		if sameAddress(x.Target, d.Target) {
			found = true
			keys = append(keys, x.EntryKeys...)
		}
	}
	if !found {
		return StatusExitNotConfigured, fmt.Sprintf("target %s isn't in a [[doors.exit]] of the exit device %s", d.Target, v.Name)
	}
	for _, e := range d.Entries() {
		ev := views[e]
		if ev.DeviceKey != "" && !slices.Contains(keys, ev.DeviceKey) {
			return StatusExitNotConfigured, fmt.Sprintf("entry_keys for target %s on the exit device %s lack the key of the entry device %s, %s",
				d.Target, v.Name, ev.Name, ev.DeviceKey)
		}
	}
	return StatusReady, ""
}

// entryLines are the lines of an entry device of d: exit_key for the first exit, exit_keys for the others (an rport
// that can't switch exits uses exit_key only). While no exit's key is known, every line is a comment.
func entryLines(d Door, entry ClientView, views DoorViews) string {
	exits := d.Exits()
	if len(exits) == 1 {
		e, _ := ConfigLines(d, entry, views[exits[0]])
		return e
	}
	var b strings.Builder
	b.WriteString("[[doors.entry]]\n")
	names := make([]string, 0, len(exits))
	for _, x := range exits {
		names = append(names, commentText(views[x].Name))
	}
	fmt.Fprintf(&b, "  # tunnel %s, to the exit devices %s, tried in this order\n", commentText(d.Name), strings.Join(names, ", "))
	fmt.Fprintf(&b, "  listen = %s\n", literal(d.Listen))
	fmt.Fprintf(&b, "  target = %s\n", literal(d.Target))
	known := 0
	var rest []string
	var missing []string
	for i, x := range exits {
		key := views[x].DeviceKey
		if key != "" {
			known++
		} else {
			missing = append(missing, commentText(views[x].Name))
		}
		if i == 0 {
			fmt.Fprintf(&b, "  exit_key = %s\n", literal(keyOr(key)))
		} else {
			rest = append(rest, literal(keyOr(key)))
		}
	}
	fmt.Fprintf(&b, "  exit_keys = [%s]\n", strings.Join(rest, ", "))
	if len(missing) > 0 {
		fmt.Fprintf(&b, "  # the keys still missing: run rport --print-device-key on %s\n", strings.Join(missing, ", "))
	}
	quoted := make([]string, 0, len(d.Sources))
	for _, s := range d.Sources {
		quoted = append(quoted, literal(s))
	}
	if len(quoted) > 0 {
		fmt.Fprintf(&b, "  sources = [%s]\n", strings.Join(quoted, ", "))
	}
	if len(missing) > 0 {
		return commented(b.String())
	}
	return b.String()
}

// exitLines are the lines of an exit device of d, with the keys of all of d's entries.
func exitLines(d Door, exit ClientView, views DoorViews) string {
	entries := d.Entries()
	if len(entries) == 1 {
		_, x := ConfigLines(d, views[entries[0]], exit)
		return x
	}
	var b strings.Builder
	b.WriteString("[[doors.exit]]\n")
	names := make([]string, 0, len(entries))
	keys := make([]string, 0, len(entries))
	var missing []string
	for _, e := range entries {
		v := views[e]
		names = append(names, commentText(v.Name))
		keys = append(keys, literal(keyOr(v.DeviceKey)))
		if v.DeviceKey == "" {
			missing = append(missing, commentText(v.Name))
		}
	}
	fmt.Fprintf(&b, "  # tunnel %s, from the entry devices %s\n", commentText(d.Name), strings.Join(names, ", "))
	fmt.Fprintf(&b, "  target = %s\n", literal(d.Target))
	fmt.Fprintf(&b, "  entry_keys = [%s]\n", strings.Join(keys, ", "))
	if len(missing) > 0 {
		fmt.Fprintf(&b, "  # the keys still missing: run rport --print-device-key on %s\n", strings.Join(missing, ", "))
		return commented(b.String())
	}
	return b.String()
}
