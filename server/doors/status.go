package doors

import (
	"fmt"
	"net"
	"net/netip"
	"slices"
	"strconv"
	"strings"

	"github.com/hashicorp/go-version"

	"github.com/pohcee/procy-server/server/clients/clientdata"
	"github.com/pohcee/procy-server/share/clientconfig"
	"github.com/pohcee/procy-server/share/direct/introduce"
	sharedoors "github.com/pohcee/procy-server/share/doors"
	"github.com/pohcee/procy-server/share/session"
)

// FirstClientVersion is the first release of the rport client with doors (0.32.0 came out without them). Clients
// reporting an older version (openrport 0.9.x included) need an update.
const FirstClientVersion = "0.33.0"

// FirstClientOnByLines is the first release whose client takes doors without [doors] enabled = true, as soon as its
// file has a [[doors.entry]] or [[doors.exit]] (clientconfig.DoorsConfig.EnableByLines). In its report, enabled = false
// with such lines is the file's own setting.
const FirstClientOnByLines = "0.34.0"

// FirstClientManaged is the first release whose client takes doors from the server, without lines in its file.
const FirstClientManaged = "0.46.0"

// FirstClientDirect is the first release whose client takes direct connections (Door.Path).
const FirstClientDirect = "0.52.0"

// Values of StatusView.Status, in the order in which they are checked: the first that applies is the status.
const (
	StatusDisabled           = "disabled"
	StatusEntryOffline       = "entry_offline"
	StatusExitOffline        = "exit_offline"
	StatusEntryNeedsUpdate   = "entry_needs_update"
	StatusExitNeedsUpdate    = "exit_needs_update"
	StatusEntryNoKey         = "entry_no_key"
	StatusExitNoKey          = "exit_no_key"
	StatusEntryNotConfigured = "entry_not_configured"
	StatusExitNotConfigured  = "exit_not_configured"
	StatusAddressInUse       = "address_in_use"
	StatusError              = "error"
	StatusListening          = "listening"
)

// ClientView is what the status of a door needs of one of its devices: what it reported at connect.
type ClientView struct {
	Online       bool
	DoorsVersion int
	// DirectVersion is chshare.ConnectionRequest.DirectVersion.
	DirectVersion int
	DeviceKey     string                    // its fingerprint; "" when unknown
	Config        *clientconfig.DoorsConfig // its reported [doors]; nil when it reported no configuration
	Name          string
	Version       string // of its rport client
	// TunnelAllowed is its [client] tunnel_allowed, which applies to the doors that the server sets on it as an exit.
	TunnelAllowed []string
}

// managed reports whether the server sets v's doors: its file needs no lines for them.
func (v ClientView) managed() bool {
	return v.Config != nil && v.Config.FromServer && v.Config.Error == "" && v.DoorsVersion >= sharedoors.VersionManaged
}

// Values of DeviceStatus.FromServer.
const (
	FromServerOn          = "on"           // the server sets the device's doors: nothing has to be done on it
	FromServerOff         = "off"          // its own settings don't allow that: it needs the lines
	FromServerNeedsUpdate = "needs_update" // its client is from before that: it needs the lines, or an update
)

func (v ClientView) fromServer() string {
	switch {
	case v.Config == nil || olderThan(v, FirstClientManaged): // a client that can do it always reports its configuration
		return FromServerNeedsUpdate
	case v.Config.FromServer && v.Config.Error == "":
		return FromServerOn // also while its key can't be used or its node is updated: the status says that
	default:
		return FromServerOff
	}
}

// ClientViewOf is the view of c; the zero view for nil (an unknown device).
func ClientViewOf(c *clientdata.Client) ClientView {
	if c == nil {
		return ClientView{}
	}
	lock := c.GetLock()
	lock.RLock()
	defer lock.RUnlock()
	v := ClientView{Online: c.DisconnectedAt == nil, DoorsVersion: c.DoorsVersion, DirectVersion: c.DirectVersion,
		DeviceKey: c.DeviceKey, Name: c.Name, Version: c.Version}
	if c.ClientConfiguration != nil {
		doors := c.ClientConfiguration.Doors
		v.Config = &doors
		v.TunnelAllowed = c.ClientConfiguration.Client.TunnelAllowed
	}
	return v
}

// needsUpdate reports whether v's client is older than the first with doors; its release candidates have doors too. A
// version that doesn't parse (a build from source) is decided by what the client reports instead.
func needsUpdate(v ClientView) bool { return olderThan(v, FirstClientVersion) }

func olderThan(v ClientView, first string) bool {
	have, err := version.NewVersion(v.Version)
	if err != nil || have.Prerelease() == "src" {
		// a version that doesn't parse, or a build from source (share.BuildVersion "0.0.0-src")
		return false
	}
	return have.Core().LessThan(version.Must(version.NewVersion(first)))
}

// ComputeStatus is d's status from what its devices reported, the entry's last answer to put_doors for d (nil:
// none yet) and its open connections. Addresses are compared in normal form only.
func ComputeStatus(d Door, entry, exit ClientView, reply *sharedoors.Status, open int) StatusView {
	s := StatusView{Open: open}
	s.EntryConfig, s.ExitConfig = ConfigLines(d, entry, exit)
	s.Status, s.Detail = status(d, entry, exit, reply)
	return s
}

func status(d Door, entry, exit ClientView, reply *sharedoors.Status) (string, string) {
	switch {
	case !d.Enabled:
		return StatusDisabled, "the tunnel is turned off"
	case !entry.Online:
		return StatusEntryOffline, fmt.Sprintf("the entry device %s isn't connected", entry.Name)
	case !exit.Online:
		return StatusExitOffline, fmt.Sprintf("the exit device %s isn't connected", exit.Name)
	case needsUpdate(entry):
		return StatusEntryNeedsUpdate, updateDetail("entry", entry)
	case needsUpdate(exit):
		return StatusExitNeedsUpdate, updateDetail("exit", exit)
	case nodeUpdating(entry):
		return StatusEntryNeedsUpdate, nodeUpdatingDetail("entry", entry)
	case nodeUpdating(exit):
		return StatusExitNeedsUpdate, nodeUpdatingDetail("exit", exit)
	case doorsOn(entry) && entry.DoorsVersion < sharedoors.Version:
		return StatusEntryNoKey, noKeyDetail("entry", entry)
	case doorsOn(exit) && exit.DoorsVersion < sharedoors.Version:
		return StatusExitNoKey, noKeyDetail("exit", exit)
	case directMissing(d, entry):
		return StatusEntryNeedsUpdate, directDetail("entry", entry)
	case directMissing(d, exit):
		return StatusExitNeedsUpdate, directDetail("exit", exit)
	}
	if detail := entryMismatch(d, entry, exit); detail != "" {
		return StatusEntryNotConfigured, detail
	}
	if detail := exitMismatch(d, entry, exit); detail != "" {
		return StatusExitNotConfigured, detail
	}
	if reply == nil {
		return StatusError, fmt.Sprintf("the entry device %s hasn't answered for this tunnel yet", entry.Name)
	}
	switch reply.State {
	case sharedoors.StateListening:
		return StatusListening, narrowerSources(d, entry)
	case sharedoors.StateNotConfigured:
		return StatusEntryNotConfigured, reply.Detail
	case sharedoors.StateAddressInUse:
		return StatusAddressInUse, reply.Detail
	case sharedoors.StateNoKey:
		return StatusEntryNoKey, reply.Detail
	default:
		return StatusError, reply.Detail
	}
}

// doorsOn reports whether v's client has doors: its own lines, or the server's.
func doorsOn(v ClientView) bool { return v.Config != nil && v.Config.Any() }

func updateDetail(role string, v ClientView) string {
	return fmt.Sprintf("the %s device %s runs rport %s; tunnels between devices need %s or later", role, v.Name, v.Version, FirstClientVersion)
}

// nodeUpdating: the client has doors and a key, but the server process it is connected to didn't record that it takes
// doors: an earlier release, in a cluster that is being updated. A client that can't read its key reports none.
func nodeUpdating(v ClientView) bool {
	return doorsOn(v) && v.Config.Error == "" && v.DoorsVersion < sharedoors.Version && v.DeviceKey != ""
}

func nodeUpdatingDetail(role string, v ClientView) string {
	return fmt.Sprintf("the server node of the %s device %s is still being updated", role, v.Name)
}

func noKeyDetail(role string, v ClientView) string {
	return fmt.Sprintf("the %s device %s can't read its device.key; see its log", role, v.Name)
}

// directMissing: d goes directly between its devices or not at all, and v's client can't do that.
func directMissing(d Door, v ClientView) bool {
	return d.Path == session.PathDirect && v.DirectVersion < introduce.DeviceVersion
}

func directDetail(role string, v ClientView) string {
	return fmt.Sprintf("the %s device %s runs rport %s; tunnels that only go directly need %s or later", role, v.Name, v.Version, FirstClientDirect)
}

// linesOn reports whether v's client uses the lines of its own file.
func linesOn(v ClientView) bool { return v.Config != nil && v.Config.Enabled }

// hasExitLine reports whether the exit's own file lets every one of entries in to d's target.
func hasExitLine(d Door, exit ClientView, entries ...ClientView) bool {
	if !linesOn(exit) {
		return false
	}
	for _, e := range entries {
		if !slices.ContainsFunc(exit.Config.Exit, func(x clientconfig.DoorExit) bool {
			return sameAddress(x.Target, d.Target) && slices.Contains(x.EntryKeys, e.DeviceKey)
		}) {
			return false
		}
	}
	return true
}

// targetBlocked says that tunnel_allowed of the exit, whose doors the server sets, doesn't allow d's target; "" when it
// does, or when the target is a name, which only the exit can resolve.
func targetBlocked(d Door, exit ClientView) string {
	if len(exit.TunnelAllowed) == 0 {
		return ""
	}
	target, err := sharedoors.ParseAddress(d.Target)
	if err != nil {
		return ""
	}
	ip, isIP := target.IP()
	if !isIP {
		return ""
	}
	if ok, err := clientconfig.IPsAllowed(exit.TunnelAllowed, []net.IP{ip.AsSlice()}, strconv.Itoa(target.Port)); err == nil && ok {
		return ""
	}
	return fmt.Sprintf("tunnel_allowed in the rport.conf of the exit device %s doesn't allow %s", exit.Name, d.Target)
}

// notEnabled is why v, whose client is new enough, takes no doors.
func notEnabled(role string, v ClientView) string {
	if v.Config != nil && v.Config.Error != "" {
		return fmt.Sprintf("the %s device %s can't use the [doors] settings in its rport.conf: %s", role, v.Name, v.Config.Error)
	}
	// The website shows these as missing in the config by the words "isn't in" and "isn't enabled".
	old := olderThan(v, FirstClientOnByLines)
	switch {
	case v.Config == nil || len(v.Config.Entry)+len(v.Config.Exit) == 0:
		detail := fmt.Sprintf("the tunnel isn't in the rport.conf of the %s device %s: add the [[doors.%s]] lines", role, v.Name, role)
		if old {
			detail += ", and enabled = true under [doors]"
		}
		if olderThan(v, FirstClientManaged) {
			return detail + fmt.Sprintf(", or update its rport to %s or later, which takes tunnels from Procy", FirstClientManaged)
		}
		return detail + ", or let Procy set its tunnels with from_server = true under [doors] (without enabled = false)"
	case old:
		return fmt.Sprintf("[doors] isn't enabled in the rport.conf of the %s device %s: add enabled = true under [doors], "+
			"which a client before %s needs", role, v.Name, FirstClientOnByLines)
	default:
		return fmt.Sprintf("[doors] isn't enabled in the rport.conf of the %s device %s: it has enabled = false, "+
			"which turns its tunnels to other devices off", role, v.Name)
	}
}

// sameAddress reports whether the config's address a is b, which is normal.
func sameAddress(a, b string) bool {
	n, err := NormalizeAddress(a)
	return err == nil && n == b
}

// entryMismatch says which setting of the entry's config differs from d; "" when it matches.
func entryMismatch(d Door, entry, exit ClientView) string {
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
	if exit.DeviceKey != "" && !entryUsesKey(entry, e, exit.DeviceKey) {
		return fmt.Sprintf("exit_key: the entry device's config has %s, but the key of the exit device %s is %s",
			e.ExitKey, exit.Name, exit.DeviceKey)
	}
	return ""
}

// entryUsesKey reports whether the entry device, with its [[doors.entry]] e, pins key for the door's exit: one that
// does failover takes it from any of its keys (exit_key, exit_keys), as the server sends the door's exits; one that
// doesn't uses exit_key only.
func entryUsesKey(entry ClientView, e clientconfig.DoorEntry, key string) bool {
	if entry.DoorsVersion >= sharedoors.VersionFailover {
		return slices.Contains(e.Keys(), key)
	}
	return e.ExitKey == key
}

// narrowerSources says that the entry's own config lets fewer machines in than d does; "" when it doesn't. The entry
// has d's listen address (entryMismatch).
func narrowerSources(d Door, entry ClientView) string {
	i := slices.IndexFunc(entry.Config.Entry, func(e clientconfig.DoorEntry) bool { return sameAddress(e.Listen, d.Listen) })
	if i < 0 || len(entry.Config.Entry[i].Sources) == 0 {
		return ""
	}
	own, err := sharedoors.ParseSources(entry.Config.Entry[i].Sources)
	if err != nil {
		return ""
	}
	want, err := sharedoors.ParseSources(d.Sources)
	if err != nil {
		return ""
	}
	for _, w := range want {
		if !slices.ContainsFunc(own, func(o netip.Prefix) bool { return o.Bits() <= w.Bits() && o.Contains(w.Addr()) }) {
			return fmt.Sprintf("sources in the rport.conf of the entry device %s don't cover all of %s: it lets only %s in",
				entry.Name, w, strings.Join(sharedoors.SourceStrings(own), ", "))
		}
	}
	return ""
}

// exitMismatch says which setting of the exit's config differs from d; "" when it matches.
func exitMismatch(d Door, entry, exit ClientView) string {
	if exit.managed() && !hasExitLine(d, exit, entry) {
		return targetBlocked(d, exit)
	}
	if !linesOn(exit) {
		return notEnabled("exit", exit)
	}
	found := false
	for _, x := range exit.Config.Exit {
		if !sameAddress(x.Target, d.Target) {
			continue
		}
		found = true
		if entry.DeviceKey == "" || slices.Contains(x.EntryKeys, entry.DeviceKey) {
			return ""
		}
	}
	if !found {
		return fmt.Sprintf("target %s isn't in a [[doors.exit]] of the exit device %s", d.Target, exit.Name)
	}
	return fmt.Sprintf("entry_keys for target %s on the exit device %s lack the key of the entry device %s, %s",
		d.Target, exit.Name, entry.Name, entry.DeviceKey)
}
