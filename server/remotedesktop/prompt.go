package remotedesktop

import "net"

// promptReader acknowledges what it reads at once. Between guacd and here there may be a relay (systemd-socket-proxyd)
// that waits with a small message until the one before it has been acknowledged, which the system puts off for up to
// 40 ms: the pointer would lag behind the mouse.
type promptReader struct{ net.Conn }

func (r promptReader) Read(p []byte) (int, error) {
	n, err := r.Conn.Read(p)
	acknowledge(r.Conn)
	return n, err
}
