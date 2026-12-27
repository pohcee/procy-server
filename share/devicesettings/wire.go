// Package devicesettings is what the server and a client say to each other about the settings of a device that are
// kept on the server (device profiles and a device's own settings). See PROTOCOL.md.
package devicesettings

import (
	"fmt"
	"slices"
	"strings"
	"unicode"
)

// Version is the client's ConnectionRequest.SettingsVersion and the server's Capabilities.SettingsVersion.
const Version = 1

// Refused is the ConnectionRequest.SettingsVersion of a client that refuses settings from the server ([client]
// settings_from_server = false): it is sent nothing. A client before them says nothing (0).
const Refused = -1

// PutRequest is the SSH request with which the server sends a client its whole set of settings (Put); the client
// answers with Reply.
const PutRequest = "put_settings"

// Put is a device's whole set, replacing the one before. What it doesn't set, the client's file sets.
type Put struct {
	Monitoring *Monitoring `json:"monitoring,omitempty"`
}

// Monitoring are the monitoring settings; a nil field isn't set.
type Monitoring struct {
	Enabled       *bool     `json:"enabled,omitempty"`
	IntervalS     *int      `json:"interval_s,omitempty"`
	FSTypeInclude *[]string `json:"fs_type_include,omitempty"`
	FSPathExclude *[]string `json:"fs_path_exclude,omitempty"`
	Network       *Network  `json:"network,omitempty"`
}

// The names of the settings, as Problem.Setting and the API have them.
const (
	MonitoringEnabled       = "monitoring.enabled"
	MonitoringInterval      = "monitoring.interval_s"
	MonitoringFSTypeInclude = "monitoring.fs_type_include"
	MonitoringFSPathExclude = "monitoring.fs_path_exclude"
	MonitoringNetwork       = "monitoring.network"
)

// Modes of Network.
const (
	// NetworkAuto: the card of the default route, as WAN when its address is public, else as LAN.
	NetworkAuto = "auto"
	// NetworkOff: no network card is measured.
	NetworkOff = "off"
	// NetworkCards: the cards LAN and WAN name.
	NetworkCards = "cards"
)

// Network is which network cards are measured.
type Network struct {
	Mode string `json:"mode"`
	LAN  *Card  `json:"lan,omitempty"`
	WAN  *Card  `json:"wan,omitempty"`
}

// Card is a network card and its speed. MaxMbps 0 is the speed the system reports, else DefaultMbps.
type Card struct {
	Name    string `json:"name"`
	MaxMbps int    `json:"max_mbps,omitempty"`
}

// DefaultMbps is the speed of a card whose system reports none.
const DefaultMbps = 1000

// Limits.
const (
	MinIntervalS = 60
	MaxIntervalS = 3600
	MaxFSTypes   = 50
	MaxFSPaths   = 100
	maxText      = 500
	maxMbps      = 1_000_000
)

// Reply is the client's answer to Put.
type Reply struct {
	// OK: every setting applied. If not, Problems says which weren't: those are as the client's file sets them.
	OK       bool      `json:"ok"`
	Problems []Problem `json:"problems,omitempty"`
	// Monitoring is what the client runs now, from the server's settings and its file.
	Monitoring RunningMonitoring `json:"monitoring"`
	// NetworkCards are the device's cards, without loopback.
	NetworkCards []NetworkCard `json:"network_cards,omitempty"`
}

// Problem is a setting that the client can't use.
type Problem struct {
	Setting string `json:"setting"`
	Message string `json:"message"`
}

// RunningMonitoring is the monitoring a client runs. LAN and WAN have their speed set.
type RunningMonitoring struct {
	Enabled       bool     `json:"enabled"`
	IntervalS     int      `json:"interval_s"`
	FSTypeInclude []string `json:"fs_type_include"`
	FSPathExclude []string `json:"fs_path_exclude"`
	LAN           *Card    `json:"lan,omitempty"`
	WAN           *Card    `json:"wan,omitempty"`
}

// NetworkCard is a network card of a device.
type NetworkCard struct {
	Name         string   `json:"name"`
	Addresses    []string `json:"addresses,omitempty"`
	Up           bool     `json:"up"`
	DefaultRoute bool     `json:"default_route,omitempty"`
	SpeedMbps    int      `json:"speed_mbps,omitempty"`
}

// Error is a setting with a value that isn't allowed.
type Error struct {
	Setting string
	Message string
}

func (e *Error) Error() string { return e.Setting + ": " + e.Message }

// Validate returns an *Error for the first value that isn't allowed.
func (p Put) Validate() error {
	if p.Monitoring == nil {
		return nil
	}
	return p.Monitoring.Validate()
}

// Validate returns an *Error for the first value that isn't allowed.
func (m Monitoring) Validate() error {
	if m.IntervalS != nil && (*m.IntervalS < MinIntervalS || *m.IntervalS > MaxIntervalS) {
		return &Error{MonitoringInterval, fmt.Sprintf("must be %d to %d seconds", MinIntervalS, MaxIntervalS)}
	}
	if err := validateList(MonitoringFSTypeInclude, m.FSTypeInclude, MaxFSTypes); err != nil {
		return err
	}
	if m.FSTypeInclude != nil && len(*m.FSTypeInclude) == 0 {
		return &Error{MonitoringFSTypeInclude, "needs at least one file system type"}
	}
	if err := validateList(MonitoringFSPathExclude, m.FSPathExclude, MaxFSPaths); err != nil {
		return err
	}
	if m.Network != nil {
		return m.Network.validate()
	}
	return nil
}

func validateList(setting string, list *[]string, most int) error {
	if list == nil {
		return nil
	}
	if len(*list) > most {
		return &Error{setting, fmt.Sprintf("at most %d entries", most)}
	}
	for _, v := range *list {
		if err := validateText(setting, v); err != nil {
			return err
		}
	}
	return nil
}

func validateText(setting, v string) error {
	switch {
	case strings.TrimSpace(v) == "":
		return &Error{setting, "an entry is empty"}
	case len(v) > maxText:
		return &Error{setting, fmt.Sprintf("an entry is longer than %d characters", maxText)}
	case strings.ContainsFunc(v, unicode.IsControl):
		return &Error{setting, "an entry has a control character"}
	}
	return nil
}

func (n Network) validate() error {
	switch n.Mode {
	case NetworkAuto, NetworkOff:
		if n.LAN != nil || n.WAN != nil {
			return &Error{MonitoringNetwork, fmt.Sprintf("mode %q takes no cards", n.Mode)}
		}
		return nil
	case NetworkCards:
		if n.LAN == nil && n.WAN == nil {
			return &Error{MonitoringNetwork, `mode "cards" needs a LAN or a WAN card`}
		}
		for _, c := range []*Card{n.LAN, n.WAN} {
			if c == nil {
				continue
			}
			if err := validateText(MonitoringNetwork, c.Name); err != nil {
				return err
			}
			if c.MaxMbps < 0 || c.MaxMbps > maxMbps {
				return &Error{MonitoringNetwork, fmt.Sprintf("the speed must be 1 to %d Mbit/s, or 0 for the one the system reports", maxMbps)}
			}
		}
		return nil
	default:
		return &Error{MonitoringNetwork, fmt.Sprintf(`mode must be "auto", "off" or "cards" (got %q)`, n.Mode)}
	}
}

// IsZero reports whether m sets nothing.
func (m *Monitoring) IsZero() bool {
	return m == nil || m.Enabled == nil && m.IntervalS == nil && m.FSTypeInclude == nil && m.FSPathExclude == nil && m.Network == nil
}

// Clone returns a copy that shares nothing with p.
func (p Put) Clone() Put {
	if p.Monitoring == nil {
		return Put{}
	}
	m := *p.Monitoring
	m.Enabled, m.IntervalS = clonePtr(m.Enabled), clonePtr(m.IntervalS)
	m.FSTypeInclude, m.FSPathExclude = cloneList(m.FSTypeInclude), cloneList(m.FSPathExclude)
	if m.Network != nil {
		n := *m.Network
		n.LAN, n.WAN = clonePtr(n.LAN), clonePtr(n.WAN)
		m.Network = &n
	}
	return Put{Monitoring: &m}
}

func clonePtr[T any](p *T) *T {
	if p == nil {
		return nil
	}
	v := *p
	return &v
}

func cloneList(p *[]string) *[]string {
	if p == nil {
		return nil
	}
	v := slices.Clone(*p)
	return &v
}
