package direct

import "github.com/pion/webrtc/v4"

// growth is by how much the congestion window grows per round trip after a loss. The standard's one packet takes
// minutes to recover over a long distance; eight take seconds. It also turns on the copy of pion/sctp's own rule for how far
// the window goes down after a loss (third_party/sctp/path_model.go).
const growth = 8 * 1200

// tune makes one connection fast over a distance. Measured with Chrome at 40 ms: 2 MB/s without, 9 MB/s with it.
func tune(se *webrtc.SettingEngine) error {
	se.SetSCTPCwndCAStep(growth)
	return sockets(se, true)
}

// tunePeer is for a connection to another Procy program, whose receive buffer is large.
func tunePeer(se *webrtc.SettingEngine) error {
	se.SetSCTPCwndCAStep(growth)
	se.SetSCTPMaxReceiveBufferSize(8 << 20)
	return sockets(se, false)
}
