package chconfig

import "fmt"

// Public ports modes, from lowest to highest (as publicports.Off, List and Open; chconfig doesn't import the
// package, which needs the tunnels).
var publicPortsModes = []string{"off", "list", "open"}

// DefaultPublicPortsMode is the default of [public_ports] max and new_organizations: as before, ports open to
// everyone, so that upgrading a self-hosted server changes nothing. procy.sh sets new_organizations = "off" in its
// configuration.
const DefaultPublicPortsMode = "open"

// PublicPortsConfig is the [public_ports] section: the most an organization may choose for its public ports
// (tunnels on a port of this server), and what a new organization starts with.
type PublicPortsConfig struct {
	// Max is the most an organization may choose: "open" (default), "list" or "off". Lowering it doesn't change
	// what organizations stored; their effective mode is the lower of the two.
	Max string `mapstructure:"max"`
	// NewOrganizations is the mode a new organization starts with: "open" (default), "list" or "off"; at most Max.
	NewOrganizations string `mapstructure:"new_organizations"`
}

func publicPortsRank(m string) int {
	for i, s := range publicPortsModes {
		if s == m {
			return i
		}
	}
	return -1
}

func (p *PublicPortsConfig) validate() error {
	if p.Max == "" {
		p.Max = DefaultPublicPortsMode
	}
	if p.NewOrganizations == "" {
		p.NewOrganizations = DefaultPublicPortsMode
		if publicPortsRank(p.Max) >= 0 && publicPortsRank(p.Max) < publicPortsRank(p.NewOrganizations) {
			// with a lower max, new organizations start at it
			p.NewOrganizations = p.Max
		}
	}
	if publicPortsRank(p.Max) < 0 {
		return fmt.Errorf("[public_ports] max %q: use off, list or open", p.Max)
	}
	if publicPortsRank(p.NewOrganizations) < 0 {
		return fmt.Errorf("[public_ports] new_organizations %q: use off, list or open", p.NewOrganizations)
	}
	if publicPortsRank(p.NewOrganizations) > publicPortsRank(p.Max) {
		return fmt.Errorf("[public_ports] new_organizations %q is above max %q", p.NewOrganizations, p.Max)
	}
	return nil
}
