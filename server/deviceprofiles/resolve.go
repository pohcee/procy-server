package deviceprofiles

import (
	"crypto/sha256"
	"encoding/hex"
	"time"

	"github.com/pohcee/procy-server/server/cgroups"
	"github.com/pohcee/procy-server/share/devicesettings"
)

// Sources of an Effective setting.
const (
	SourceDevice  = "device"
	SourceProfile = "profile"
)

// Effective is a setting that the server sets on a device, and who sets it.
type Effective struct {
	Setting     string `json:"setting"` // devicesettings.MonitoringEnabled, …
	Value       any    `json:"value"`
	Source      string `json:"source"`
	ProfileID   string `json:"profile_id,omitempty"`
	ProfileName string `json:"profile_name,omitempty"`
}

// For returns the profiles that are for the device, in their order.
func For(device *cgroups.Subject, profiles []Profile, groups map[string]*cgroups.ClientGroup) []Profile {
	out := []Profile{}
	for _, p := range profiles {
		if p.isFor(device, groups) {
			out = append(out, p)
		}
	}
	return out
}

func (p *Profile) isFor(device *cgroups.Subject, groups map[string]*cgroups.ClientGroup) bool {
	for _, id := range p.ClientIDs {
		if id == device.ClientID {
			return true
		}
	}
	for _, id := range p.ClientGroupIDs {
		if g := groups[id]; g != nil && g.Params != nil && g.Params.Matches(device) {
			return true
		}
	}
	return false
}

// Resolve works out a device's settings: each is the first set, of the device's own and then of profiles (those For
// the device, in their order).
func Resolve(own Settings, profiles []Profile) (Settings, []Effective) {
	var m devicesettings.Monitoring
	effective := []Effective{}
	layer := func(s *devicesettings.Monitoring, from Effective) {
		if s == nil {
			return
		}
		add := func(setting string, value any) {
			from.Setting, from.Value = setting, value
			effective = append(effective, from)
		}
		if m.Enabled == nil && s.Enabled != nil {
			m.Enabled = s.Enabled
			add(devicesettings.MonitoringEnabled, *s.Enabled)
		}
		if m.IntervalS == nil && s.IntervalS != nil {
			m.IntervalS = s.IntervalS
			add(devicesettings.MonitoringInterval, *s.IntervalS)
		}
		if m.FSTypeInclude == nil && s.FSTypeInclude != nil {
			m.FSTypeInclude = s.FSTypeInclude
			add(devicesettings.MonitoringFSTypeInclude, *s.FSTypeInclude)
		}
		if m.FSPathExclude == nil && s.FSPathExclude != nil {
			m.FSPathExclude = s.FSPathExclude
			add(devicesettings.MonitoringFSPathExclude, *s.FSPathExclude)
		}
		if m.Network == nil && s.Network != nil {
			m.Network = s.Network
			add(devicesettings.MonitoringNetwork, *s.Network)
		}
	}
	layer(own.Monitoring, Effective{Source: SourceDevice})
	for _, p := range profiles {
		layer(p.Settings.Monitoring, Effective{Source: SourceProfile, ProfileID: p.ID, ProfileName: p.Name})
	}
	if m.IsZero() {
		return Settings{}, effective
	}
	return Settings{Monitoring: &m}.Clone(), effective
}

// keyOf names a send: the device's connection and the settings.
func keyOf(connectedAt time.Time, s Settings) string {
	h := sha256.New()
	h.Write([]byte(connectedAt.UTC().Format(time.RFC3339Nano) + "\n"))
	h.Write(mustJSON(s))
	return hex.EncodeToString(h.Sum(nil))
}
