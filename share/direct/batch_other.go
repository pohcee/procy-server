//go:build !linux

package direct

import (
	"net"

	"github.com/pion/transport/v5"
)

func batched(c *net.UDPConn) transport.UDPConn { return c }
