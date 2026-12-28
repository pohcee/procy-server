package deviceprofiles

import (
	"context"
	"time"

	"github.com/pohcee/procy-server/share/devicesettings"
)

// States of a device's settings.
const (
	StateApplied     = "applied"      // it runs with them
	StateProblem     = "problem"      // it can't use one of them, or answered an error
	StatePending     = "pending"      // being sent
	StateOffline     = "offline"      // sent when it connects
	StateNeedsUpdate = "needs_update" // its client is too old for them
	StateRefused     = "refused"      // its configuration refuses them
)

// DeviceView is a device's settings and what became of them.
type DeviceView struct {
	State string `json:"state"`
	// Message is why they aren't applied, if there is more to say than State.
	Message   string           `json:"message"`
	Own       Settings         `json:"own"`
	Profiles  []ProfileRef     `json:"profiles"`
	Effective []Effective      `json:"effective"`
	Running   *RunningSettings `json:"running"` // as it answered last; null: it never did
	// NetworkCards are those it answered last.
	NetworkCards []devicesettings.NetworkCard `json:"network_cards"`
	Problems     []devicesettings.Problem     `json:"problems"`
	AppliedAt    *time.Time                   `json:"applied_at"`
}

// RunningSettings is what a device runs, from the server's settings and its file.
type RunningSettings struct {
	Monitoring devicesettings.RunningMonitoring `json:"monitoring"`
}

// ProfileRef names a profile.
type ProfileRef struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// ProfileDevice is a device a profile is for.
type ProfileDevice struct {
	ClientID string `json:"client_id"`
	Name     string `json:"name"`
	State    string `json:"state"`
}

// state of d, whose settings are set; st is its status (nil: none).
func state(d *Device, set Settings, st *Status) (string, string) {
	switch {
	case d.SettingsVersion == devicesettings.Refused:
		return StateRefused, ""
	case d.SettingsVersion < 1:
		return StateNeedsUpdate, ""
	case !d.Connected:
		return StateOffline, ""
	case st == nil, st.Pending, st.Key != keyOf(d.ConnectedAt, set):
		return StatePending, ""
	case st.Error != "":
		return StateProblem, st.Error
	case st.Reply == nil:
		return StatePending, ""
	case !st.Reply.OK:
		msg := ""
		if len(st.Reply.Problems) > 0 {
			msg = st.Reply.Problems[0].Message
		}
		return StateProblem, msg
	}
	return StateApplied, ""
}

// View returns the settings of a device (tenant of ctx); nil without the device.
func (s *Service) View(ctx context.Context, clientID string) (*DeviceView, error) {
	d, err := s.o.Devices.Device(ctx, clientID)
	if err != nil || d == nil {
		return nil, err
	}
	l, err := s.layers(ctx, clientID)
	if err != nil {
		return nil, err
	}
	st, err := s.o.Store.GetStatus(ctx, clientID)
	if err != nil {
		return nil, err
	}
	set, effective, mine := l.resolve(d)
	v := &DeviceView{Own: l.own[clientID], Profiles: []ProfileRef{}, Effective: effective,
		NetworkCards: []devicesettings.NetworkCard{}, Problems: []devicesettings.Problem{}}
	for _, p := range mine {
		v.Profiles = append(v.Profiles, ProfileRef{ID: p.ID, Name: p.Name})
	}
	v.State, v.Message = state(d, set, st)
	// one that doesn't take settings (now) runs what its file sets, which isn't known here
	if st != nil && st.Reply != nil && d.SettingsVersion >= 1 {
		v.Running = &RunningSettings{Monitoring: st.Reply.Monitoring}
		if s.o.MonitoringOff {
			v.Running.Monitoring.Enabled = false
		}
		v.NetworkCards = append(v.NetworkCards, st.Reply.NetworkCards...)
		if v.State == StateProblem {
			v.Problems = append(v.Problems, st.Reply.Problems...)
		}
		v.AppliedAt = st.RepliedAt
	}
	return v, nil
}

// RunningCards returns the network cards a device measures, as it answered last; ok is false when it never
// did, or doesn't take settings: it runs what its file sets.
func (s *Service) RunningCards(ctx context.Context, clientID string) (lan, wan *devicesettings.Card, ok bool, err error) {
	d, err := s.o.Devices.Device(ctx, clientID)
	if err != nil || d == nil || d.SettingsVersion < 1 {
		return nil, nil, false, err
	}
	st, err := s.o.Store.GetStatus(ctx, clientID)
	if err != nil || st == nil || st.Reply == nil {
		return nil, nil, false, err
	}
	return st.Reply.Monitoring.LAN, st.Reply.Monitoring.WAN, true, nil
}

// ProfileDevices returns, for each profile of the tenant of ctx, the devices it is for, by its id.
func (s *Service) ProfileDevices(ctx context.Context) ([]Profile, map[string][]ProfileDevice, error) {
	devices, err := s.o.Devices.Devices(ctx)
	if err != nil {
		return nil, nil, err
	}
	l, err := s.layers(ctx)
	if err != nil {
		return nil, nil, err
	}
	list, err := s.o.Store.ListStatus(ctx)
	if err != nil {
		return nil, nil, err
	}
	statuses := map[string]*Status{}
	for i := range list {
		statuses[list[i].ClientID] = &list[i]
	}
	out := map[string][]ProfileDevice{}
	for i := range devices {
		d := &devices[i]
		set, _, mine := l.resolve(d)
		if len(mine) == 0 {
			continue
		}
		st, _ := state(d, set, statuses[d.ID])
		for _, p := range mine {
			out[p.ID] = append(out[p.ID], ProfileDevice{ClientID: d.ID, Name: d.Name, State: st})
		}
	}
	return l.profiles, out, nil
}
