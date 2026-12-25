package cloudstorage

import (
	"encoding/json"
	"time"

	"github.com/pohcee/procy-server/share/storage"
)

// States of an item that come from the server, not the device (ItemStatus.State).
const (
	// StatePending: the device hasn't answered or reported anything of the item yet.
	StatePending = "pending"
	// StateRefused: the device (by its configuration) or the server refused the item; Refused and Message say why.
	StateRefused = storage.StateRefused
)

// ItemStatus is the status of a copy or drive as the API shows it.
type ItemStatus struct {
	// State is the device's last reported state (storage.State*, storage.Drive*), or StatePending, or StateRefused.
	State string `json:"state"`
	// Stale: the device isn't connected now; this is what it said last.
	Stale bool `json:"stale"`
	// SeenAt is when the device last reported the item; nil never.
	SeenAt *time.Time `json:"seen_at"`
	// Refused is why the item was refused (storage.ItemAccept: "config", "disabled", "unsupported", "invalid"; or
	// "server": not sent, Message says why); "" when it wasn't.
	Refused string `json:"refused,omitempty"`
	Message string `json:"message,omitempty"`
	// Copy and Drive are the device's last report of the item as it sent it.
	Copy  *storage.CopyStatus  `json:"copy,omitempty"`
	Drive *storage.DriveStatus `json:"drive,omitempty"`
}

// StatusView returns the status of item kind of a device from its stored status (nil: none).
func StatusView(kind string, st *Status, dev Device) ItemStatus {
	v := ItemStatus{State: StatePending, Stale: !dev.Connected}
	if st == nil {
		return v
	}
	v.SeenAt = st.SeenAt
	if len(st.Info) > 0 {
		switch kind {
		case KindCopy:
			var c storage.CopyStatus
			if json.Unmarshal(st.Info, &c) == nil {
				v.Copy, v.State = &c, c.State
			}
		case KindDrive:
			var d storage.DriveStatus
			if json.Unmarshal(st.Info, &d) == nil {
				v.Drive, v.State = &d, d.State
			}
		}
	}
	if len(st.Accept) > 0 {
		var a storage.ItemAccept
		// a refusal holds until the device reports the item after it
		if json.Unmarshal(st.Accept, &a) == nil && !a.OK &&
			(st.SeenAt == nil || st.AcceptedAt == nil || !st.SeenAt.After(*st.AcceptedAt)) {
			v.State, v.Refused, v.Message = StateRefused, a.Refused, a.Message
			if v.Refused == "" {
				v.Refused = "invalid"
			}
		}
	}
	if v.State == "" {
		v.State = StatePending
	}
	return v
}

// Reasons a device can't have cloud storage (DeviceView.Reason).
const (
	// ReasonClientTooOld: the device's client said nothing of cloud storage at its last connect: it is older than
	// the release that has it, or its [storage] enabled = false.
	ReasonClientTooOld = "client_too_old"
	// ReasonNeverConnected: the server hasn't seen the device connect.
	ReasonNeverConnected = "never_connected"
)

// DeviceView is what the API shows of a device's cloud storage, so the website can explain a greyed tab.
type DeviceView struct {
	ClientID  string `json:"client_id"`
	Name      string `json:"name"`
	Connected bool   `json:"connected"`
	// ClientVersion is the version of its Procy client.
	ClientVersion string `json:"client_version"`
	// Supported: its client takes cloud storage (it said so at its last connect).
	Supported bool `json:"supported"`
	// Reason is why not ("client_too_old", "never_connected"); "" when Supported.
	Reason string `json:"reason,omitempty"`
	// Features are what it last said it can do: "copy", and "drive" with a usable procy program; [] until it said.
	Features []string `json:"features"`
	// Procy is the version of the procy program beside its client ("" none found, or not said yet).
	Procy string `json:"procy"`
	// SeenAt is when it last reported; nil never.
	SeenAt *time.Time `json:"seen_at"`
	// PushedAt is when it last answered its settings; PushError what the server couldn't send it then ("" all).
	PushedAt  *time.Time `json:"pushed_at"`
	PushError string     `json:"push_error,omitempty"`
}

// DeviceViewOf returns the view of device clientID from what is known of it and its own status row (nil: none).
func DeviceViewOf(clientID string, dev Device, st *Status) DeviceView {
	v := DeviceView{ClientID: clientID, Name: dev.Name, Connected: dev.Connected, ClientVersion: dev.Version,
		Supported: dev.Supported(), Features: []string{}}
	switch {
	case v.Supported:
	case !dev.Found:
		v.Reason = ReasonNeverConnected
	default:
		v.Reason = ReasonClientTooOld
	}
	if st == nil {
		return v
	}
	if len(st.Info) > 0 {
		var info DeviceInfo
		if json.Unmarshal(st.Info, &info) == nil {
			if info.Features != nil {
				v.Features = info.Features
			}
			v.Procy = info.Procy
		}
		v.SeenAt = st.SeenAt
	}
	if len(st.Accept) > 0 {
		var a storage.ItemAccept
		if json.Unmarshal(st.Accept, &a) == nil {
			v.PushedAt = st.AcceptedAt
			if !a.OK {
				v.PushError = a.Message
			}
		}
	}
	return v
}
