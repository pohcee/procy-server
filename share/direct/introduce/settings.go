package introduce

import (
	"errors"
	"fmt"
	"net"
	"net/netip"
	"strings"
	"time"
)

// What a Procy server and a device's client say to each other about the device's direct connections. All of it is set in
// Procy; the device's configuration file has nothing of it.
const (
	// PutRequest is the request from the server to a client that said DeviceVersion, with Settings: all of them, every
	// time. The answer is a State.
	PutRequest = "put_direct"
	// CheckRequest asks a client how its direct connections are now; the answer is a State. It opens no connection to a
	// browser and disturbs none.
	CheckRequest = "direct_check"
	// MaxGroup is the most characters of Settings.ProgramGroup.
	MaxGroup = 256
	// maxAddresses is the most OutsideAddresses.
	maxAddresses = 8
)

// Settings are those of one device.
type Settings struct {
	// Target is the program that browsers reach, a loopback address with a port; "": none, and no browser gets in.
	Target string `json:"target,omitempty"`
	// Keys are the public keys of whoever signs tokens, by key ID.
	Keys map[string]string `json:"keys,omitempty"`
	// ProgramGroup may read the program's secret; "": the group of the folder, if one was made for it.
	ProgramGroup string `json:"program_group,omitempty"`
	// STUN tell the device its outside address, "host:port".
	STUN []string `json:"stun,omitempty"`
	Forwarded
}

// Forwarded is a UDP port that the site forwards to the device. All its direct connections share it.
type Forwarded struct {
	UDPPort int `json:"udp_port,omitempty"` // on the device; 0: none
	// OutsidePort is the port outside; 0: the same.
	OutsidePort int `json:"outside_port,omitempty"`
	// OutsideAddresses are the site's IP addresses; none: the one that the STUN server sees.
	OutsideAddresses []string `json:"outside_addresses,omitempty"`
}

// Outside is the port outside; 0 without one.
func (f Forwarded) Outside() int {
	if f.OutsidePort != 0 {
		return f.OutsidePort
	}
	return f.UDPPort
}

// Validate checks f, and names the first wrong field.
func (f Forwarded) Validate() error {
	if f.UDPPort < 0 || f.UDPPort > 65535 || f.OutsidePort < 0 || f.OutsidePort > 65535 {
		return errors.New("udp_port and outside_port: from 1 to 65535")
	}
	if f.UDPPort == 0 && (f.OutsidePort != 0 || len(f.OutsideAddresses) > 0) {
		return errors.New("udp_port: needed with outside_port or outside_addresses")
	}
	if len(f.OutsideAddresses) > maxAddresses {
		return fmt.Errorf("outside_addresses: at most %d", maxAddresses)
	}
	for _, a := range f.OutsideAddresses {
		if ip, err := netip.ParseAddr(a); err != nil || ip.Zone() != "" || ip.IsUnspecified() || ip.IsLoopback() || ip.IsMulticast() {
			return fmt.Errorf("outside_addresses: %q isn't an IP address of a site", a)
		}
	}
	return nil
}

// ValidateTarget says whether target is a loopback address with a port.
func ValidateTarget(target string) error {
	host, port, err := net.SplitHostPort(target)
	if err == nil && port != "" && port != "0" {
		if ip, perr := netip.ParseAddr(host); perr == nil && ip.IsLoopback() {
			return nil
		}
	}
	return fmt.Errorf("target: %q must be a loopback address with a port, such as 127.0.0.1:8090", target)
}

// ValidateGroup says whether the text can be a group's name.
func ValidateGroup(name string) error {
	if len(name) > MaxGroup || strings.ContainsAny(name, "\x00\r\n") {
		return fmt.Errorf("program_group: at most %d characters, on one line", MaxGroup)
	}
	return nil
}

// Validate checks the settings, and names the first wrong field.
func (s Settings) Validate() error {
	if s.Target != "" {
		if err := ValidateTarget(s.Target); err != nil {
			return err
		}
		if len(s.Keys) == 0 {
			return errors.New("keys: without one nobody can connect")
		}
		if _, err := ParseKeys(s.Keys); err != nil {
			return err
		}
	}
	if err := ValidateGroup(s.ProgramGroup); err != nil {
		return err
	}
	for _, a := range s.STUN {
		if _, port, err := net.SplitHostPort(a); err != nil || port == "" {
			return fmt.Errorf("stun: %q must be HOST:PORT", a)
		}
	}
	return s.Forwarded.Validate()
}

// Values of State.State.
const (
	StateOff     = "off"               // no target
	StateReady   = "ready"             // browsers can come
	StateRefused = "refused_by_device" // the device's own settings don't allow it: tunnel_allowed, or connections made by the server
	StateError   = "error"             // Detail says why
)

// State is how a device's direct connections are.
type State struct {
	State  string `json:"state"`
	Detail string `json:"detail,omitempty"`
	// Target is the one in use.
	Target string `json:"target,omitempty"`
	// Fingerprint is that of the device's key for browsers.
	Fingerprint string `json:"fingerprint,omitempty"`
	// ProgramFile is where the program finds its secret.
	ProgramFile string `json:"program_file,omitempty"`
	// Browsers is how many are connected.
	Browsers int `json:"browsers,omitempty"`
	// Peers says that the device takes direct connections of other Procy programs.
	Peers bool `json:"peers,omitempty"`

	// The rest only in the answer to CheckRequest.

	// Program says whether the program on the device takes connections.
	Program *bool `json:"program,omitempty"`
	// STUN says whether the STUN servers answer the device. Without an answer, UDP is probably blocked.
	STUN *bool `json:"stun,omitempty"`
	// SamePort says whether the device's outside port is the same for two destinations; nil: unknown.
	SamePort *bool `json:"same_port,omitempty"`
	// LastDirect is when a direct connection was made last, with anybody, and LastFailed when one couldn't be.
	LastDirect *time.Time `json:"last_direct_at,omitempty"`
	LastFailed *time.Time `json:"last_failed_at,omitempty"`
	At         *time.Time `json:"at,omitempty"`
}
