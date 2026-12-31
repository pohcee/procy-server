package clientconfig

import (
	"errors"
	"fmt"
	"net"
	"net/netip"
	"path/filepath"
	"strings"
	"time"

	"github.com/pohcee/procy-server/share/direct/introduce"
)

// DirectConfig is [direct]: direct connections from web pages to one local port of this device, without a server in
// between (share/direct/PROTOCOL.md). The file is the authority: neither the server nor a token can choose another port.
type DirectConfig struct {
	Enabled bool `mapstructure:"enabled"`
	// Target is target: the program that browsers reach, a loopback address with a port.
	Target string `mapstructure:"target"`
	// Keys is keys: the public keys of whoever signs tokens, "ID:key" with the key's 32 bytes in base64url.
	Keys []string `mapstructure:"keys"`
	// STUN is stun: servers that tell the device its outside address, "host:port".
	STUN []string `mapstructure:"stun"`
	// UDPPort is udp_port: a port that the site forwards to this device; 0: none.
	UDPPort int `mapstructure:"udp_port"`
	// OutsidePort is outside_port: the forwarded port outside; 0: the same.
	OutsidePort int `mapstructure:"outside_port"`
	// OutsideAddresses is outside_addresses: the site's outside IP addresses; none: what the STUN server sees.
	OutsideAddresses []string `mapstructure:"outside_addresses"`
	// Listen is listen: the loopback address for programs on this device.
	Listen string `mapstructure:"listen"`
	// Dir is dir: where the key and program.json are; "": the folder "direct" in data_dir.
	Dir string `mapstructure:"dir"`
	// ProgramGroup is program_group: who may read program.json.
	ProgramGroup string `mapstructure:"program_group"`
	// MaxBrowsers is max_browsers; 0: 16.
	MaxBrowsers int `mapstructure:"max_browsers"`
	// Idle is idle: how long a connection without streams lasts; 0: 15 minutes.
	Idle time.Duration `mapstructure:"idle"`
	// Error is why the client can't use its [direct]: direct connections are off. Never read from a file.
	Error string `mapstructure:"-"`
}

// KeyMap is Keys by their ID.
func (c DirectConfig) KeyMap() (map[string]string, error) {
	out := map[string]string{}
	for i, k := range c.Keys {
		id, key, ok := strings.Cut(k, ":")
		if !ok || id == "" || out[id] != "" {
			return nil, fmt.Errorf("direct.keys[%d]: %q must be ID:KEY, each ID once", i, k)
		}
		out[id] = key
	}
	_, err := introduce.ParseKeys(out)
	if err != nil {
		return nil, fmt.Errorf("direct.keys: %w", err)
	}
	return out, nil
}

// Validate checks the settings when direct connections are on, and names the first wrong one.
func (c DirectConfig) Validate() error {
	if !c.Enabled {
		return nil
	}
	if !loopback(c.Target) {
		return fmt.Errorf("direct.target: %q must be a loopback address with a port, such as 127.0.0.1:8090", c.Target)
	}
	if c.Listen != "" && !loopback(c.Listen) {
		return fmt.Errorf("direct.listen: %q must be a loopback address with a port, such as 127.0.0.1:7650", c.Listen)
	}
	if len(c.Keys) == 0 {
		return errors.New("direct.keys: at least one public key is needed: without it anybody could connect")
	}
	if _, err := c.KeyMap(); err != nil {
		return err
	}
	for i, s := range c.STUN {
		if _, port, err := net.SplitHostPort(s); err != nil || port == "" {
			return fmt.Errorf("direct.stun[%d]: %q must be HOST:PORT", i, s)
		}
	}
	if c.UDPPort < 0 || c.UDPPort > 65535 || c.OutsidePort < 0 || c.OutsidePort > 65535 {
		return errors.New("direct.udp_port and direct.outside_port: from 1 to 65535")
	}
	if c.UDPPort == 0 && (c.OutsidePort != 0 || len(c.OutsideAddresses) > 0) {
		return errors.New("direct.outside_port and direct.outside_addresses need direct.udp_port")
	}
	for i, a := range c.OutsideAddresses {
		if ip, err := netip.ParseAddr(a); err != nil || ip.Zone() != "" || ip.IsUnspecified() {
			return fmt.Errorf("direct.outside_addresses[%d]: %q isn't an IP address", i, a)
		}
	}
	if c.Dir != "" && !filepath.IsAbs(c.Dir) {
		return fmt.Errorf("direct.dir: %q: the path must be absolute", c.Dir)
	}
	if c.MaxBrowsers < 0 || c.MaxBrowsers > 1000 {
		return errors.New("direct.max_browsers: from 1 to 1000")
	}
	if c.Idle < 0 {
		return errors.New("direct.idle: can't be negative")
	}
	return nil
}

func loopback(hostport string) bool {
	host, port, err := net.SplitHostPort(hostport)
	if err != nil || port == "" || port == "0" {
		return false
	}
	ip, err := netip.ParseAddr(host)
	return err == nil && ip.IsLoopback()
}
