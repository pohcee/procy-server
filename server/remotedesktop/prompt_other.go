//go:build !linux

package remotedesktop

import "net"

func acknowledge(net.Conn) {}
