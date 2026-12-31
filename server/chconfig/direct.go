package chconfig

import (
	"fmt"
	"net"
)

// DirectConfig is [direct]. Introducing browsers to devices needs no setting here: organizations set their keys.
type DirectConfig struct {
	// STUNListen is stun_listen: a UDP address where this process tells whoever asks the address that they ask from
	// (STUN, share/direct/stunserver); "": none.
	STUNListen string `mapstructure:"stun_listen"`
}

func (c DirectConfig) validate() error {
	if c.STUNListen == "" {
		return nil
	}
	if _, err := net.ResolveUDPAddr("udp", c.STUNListen); err != nil {
		return fmt.Errorf("[direct] stun_listen: %w", err)
	}
	return nil
}
