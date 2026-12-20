package publicports

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"sort"
	"time"

	"github.com/pohcee/procy-server/server/portuse"
)

// ImpactWindow is how far back the impact list looks for devices' own remotes and openers.
const ImpactWindow = 30 * 24 * time.Hour

// Impact is what a mode would refuse in an organization: the confirmation of turning ports down lists it.
type Impact struct {
	Mode Mode `json:"mode"`
	// Tunnels are the open tunnels that would close.
	Tunnels []ImpactTunnel `json:"tunnels"`
	// Stored are the saved tunnels that couldn't start.
	Stored []ImpactStored `json:"stored"`
	// Devices are the devices' own remotes (opened at their connect in the last 30 days) that would stop.
	Devices []ImpactDevice `json:"devices"`
	// Openers are the people and scripts that opened such ports in the last 30 days.
	Openers []ImpactOpener `json:"openers"`
	// ETag identifies the lists without their times and counts; "" when they are empty. A change is confirmed with
	// it.
	ETag string `json:"etag"`
}

// ImpactTunnel is an open tunnel the mode refuses.
type ImpactTunnel struct {
	ClientID        string `json:"client_id"`
	ClientName      string `json:"client_name"`
	TunnelID        string `json:"tunnel_id"`
	Port            int    `json:"port"`
	Protocol        string `json:"protocol"`
	ACL             string `json:"acl"`
	Owner           string `json:"owner"`
	Why             string `json:"why"`
	OpenConnections int64  `json:"open_connections"`
}

// ImpactStored is a saved tunnel the mode refuses.
type ImpactStored struct {
	ClientID   string `json:"client_id"`
	ClientName string `json:"client_name"`
	ID         string `json:"id"`
	Name       string `json:"name"`
	ACL        string `json:"acl"`
	Why        string `json:"why"`
}

// ImpactDevice is a device's own remote the mode refuses.
type ImpactDevice struct {
	ClientID     string    `json:"client_id"`
	ClientName   string    `json:"client_name"`
	Port         int       `json:"port"`
	Protocol     string    `json:"protocol"`
	Why          string    `json:"why"`
	LastOpenedAt time.Time `json:"last_opened_at"`
}

// ImpactOpener is a person or script that opened a port the mode refuses.
type ImpactOpener struct {
	Username     string    `json:"username"`
	ClientID     string    `json:"client_id"`
	ClientName   string    `json:"client_name"`
	Port         int       `json:"port"`
	Protocol     string    `json:"protocol"`
	OpenedBy     string    `json:"opened_by"`
	Why          string    `json:"why"`
	Times        int64     `json:"times"`
	LastOpenedAt time.Time `json:"last_opened_at"`
}

// Empty reports whether the mode refuses nothing listed.
func (i *Impact) Empty() bool {
	return len(i.Tunnels) == 0 && len(i.Stored) == 0 && len(i.Devices) == 0 && len(i.Openers) == 0
}

// WhyClass is why mode refuses a port whose ACL was classified as class at its open (portuse.Opener.ACLClass:
// "", "no_list" or "too_wide"): WhyAllowed, WhyOff, WhyNoList or WhyTooWide.
func WhyClass(mode Mode, class string) string {
	switch mode {
	case Off:
		return WhyOff
	case List:
		switch class {
		case WhyNoList, WhyTooWide:
			return class
		}
	}
	return WhyAllowed
}

// AddOpeners adds those of openers that mode refuses: a device's own remotes (no user, opened by the device) to
// Devices, once per device, port and protocol; people and scripts to Openers. name gives a client's name.
func (i *Impact) AddOpeners(openers []portuse.Opener, name func(clientID string) string) {
	seen := map[ImpactDevice]bool{}
	for _, o := range openers {
		why := WhyClass(i.Mode, o.ACLClass)
		if why == WhyAllowed {
			continue
		}
		switch {
		case o.Username != "":
			i.Openers = append(i.Openers, ImpactOpener{Username: o.Username, ClientID: o.ClientID, ClientName: name(o.ClientID),
				Port: o.Port, Protocol: o.Protocol, OpenedBy: o.OpenedBy, Why: why, Times: o.Times, LastOpenedAt: o.LastOpenedAt})
		case o.OpenedBy == portuse.OpenedByDevice:
			k := ImpactDevice{ClientID: o.ClientID, Port: o.Port, Protocol: o.Protocol}
			if seen[k] {
				continue
			}
			seen[k] = true
			i.Devices = append(i.Devices, ImpactDevice{ClientID: o.ClientID, ClientName: name(o.ClientID), Port: o.Port,
				Protocol: o.Protocol, Why: why, LastOpenedAt: o.LastOpenedAt})
		}
	}
}

// Finish sorts the lists, makes nil lists empty and computes the ETag.
func (i *Impact) Finish() {
	if i.Tunnels == nil {
		i.Tunnels = []ImpactTunnel{}
	}
	if i.Stored == nil {
		i.Stored = []ImpactStored{}
	}
	if i.Devices == nil {
		i.Devices = []ImpactDevice{}
	}
	if i.Openers == nil {
		i.Openers = []ImpactOpener{}
	}
	sort.Slice(i.Tunnels, func(a, b int) bool {
		x, y := i.Tunnels[a], i.Tunnels[b]
		if x.ClientID != y.ClientID {
			return x.ClientID < y.ClientID
		}
		return x.TunnelID < y.TunnelID
	})
	sort.Slice(i.Stored, func(a, b int) bool {
		x, y := i.Stored[a], i.Stored[b]
		if x.ClientID != y.ClientID {
			return x.ClientID < y.ClientID
		}
		return x.ID < y.ID
	})
	sort.Slice(i.Devices, func(a, b int) bool {
		x, y := i.Devices[a], i.Devices[b]
		if x.ClientID != y.ClientID {
			return x.ClientID < y.ClientID
		}
		if x.Port != y.Port {
			return x.Port < y.Port
		}
		return x.Protocol < y.Protocol
	})
	sort.Slice(i.Openers, func(a, b int) bool {
		x, y := i.Openers[a], i.Openers[b]
		if x.Username != y.Username {
			return x.Username < y.Username
		}
		if x.ClientID != y.ClientID {
			return x.ClientID < y.ClientID
		}
		if x.Port != y.Port {
			return x.Port < y.Port
		}
		return x.Protocol < y.Protocol
	})
	i.ETag = i.etag()
}

// etag hashes the lists without their times and counts (the same tunnels, saved tunnels, devices and people).
func (i *Impact) etag() string {
	if i.Empty() {
		return ""
	}
	type key struct {
		Mode    Mode
		Tunnels []ImpactTunnel
		Stored  []ImpactStored
		Devices []ImpactDevice
		Openers []ImpactOpener
	}
	k := key{Mode: i.Mode, Stored: i.Stored}
	for _, t := range i.Tunnels {
		t.OpenConnections = 0
		k.Tunnels = append(k.Tunnels, t)
	}
	for _, d := range i.Devices {
		d.LastOpenedAt = time.Time{}
		k.Devices = append(k.Devices, d)
	}
	for _, o := range i.Openers {
		o.Times, o.LastOpenedAt = 0, time.Time{}
		k.Openers = append(k.Openers, o)
	}
	b, _ := json.Marshal(k)
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:16])
}
