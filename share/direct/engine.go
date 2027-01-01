package direct

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/pion/ice/v4"
	"github.com/pion/logging"
	"github.com/pion/webrtc/v4"
)

// Net is how a program makes direct connections: its STUN servers and its one forwarded port. Browsers' connections
// (Service) and those of other Procy programs (Peers) share it.
type Net struct {
	stun    []string
	port    Port
	mux     ice.UDPMux // or nil
	browser *webrtc.API
	peer    *webrtc.API
	log     *slog.Logger
	luck    luck
}

// NewNet opens the port, if there is one.
func NewNet(stun []string, port Port, log *slog.Logger) (*Net, error) {
	for _, s := range stun {
		if len(s) < 6 || s[:5] != "stun:" {
			return nil, errors.New("STUN server " + s + " must start with stun:")
		}
	}
	if err := port.check(); err != nil {
		return nil, err
	}
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	n := &Net{stun: stun, port: port, log: log}
	// The library's log has IP addresses in it.
	lf := logging.NewDefaultLoggerFactory()
	lf.DefaultLogLevel = logging.LogLevelDisabled
	lf.ScopeLevels = map[string]logging.LogLevel{}
	mux, err := port.listen(lf)
	if err != nil {
		return nil, err
	}
	n.mux = mux
	if n.browser, err = n.api(lf, tune); err == nil {
		n.peer, err = n.api(lf, tunePeer)
	}
	if err != nil {
		n.Close()
		return nil, err
	}
	return n, nil
}

func (n *Net) api(lf logging.LoggerFactory, tune func(*webrtc.SettingEngine) error) (*webrtc.API, error) {
	var se webrtc.SettingEngine
	// Browsers hide their LAN addresses behind .local names, which only multicast DNS resolves.
	se.SetICEMulticastDNSMode(ice.MulticastDNSModeQueryOnly)
	// disconnected after 5 s of silence, failed 10 s later, a keepalive every 2 s
	se.SetICETimeouts(5*time.Second, 10*time.Second, 2*time.Second)
	se.LoggerFactory = lf
	if n.mux != nil {
		se.SetICEUDPMux(n.mux)
	}
	if err := tune(&se); err != nil {
		return nil, err
	}
	return webrtc.NewAPI(webrtc.WithSettingEngine(se)), nil
}

// Close closes the port.
func (n *Net) Close() {
	if n.mux != nil {
		_ = n.mux.Close()
	}
}

func (n *Net) connection(api *webrtc.API, id *Identity) (*webrtc.PeerConnection, error) {
	cfg := webrtc.Configuration{Certificates: []webrtc.Certificate{id.certificate()}}
	if len(n.stun) > 0 {
		cfg.ICEServers = []webrtc.ICEServer{{URLs: n.stun}}
	}
	return api.NewPeerConnection(cfg)
}

// describe sets the connection's own description and returns it with the addresses that were found within wait.
func (n *Net) describe(ctx context.Context, pc *webrtc.PeerConnection, d webrtc.SessionDescription, wait time.Duration) (string, error) {
	gathered := webrtc.GatheringCompletePromise(pc)
	if err := pc.SetLocalDescription(d); err != nil {
		return "", err
	}
	t := time.NewTimer(wait)
	defer t.Stop()
	select {
	case <-gathered:
	case <-t.C:
	case <-ctx.Done():
		return "", ctx.Err()
	}
	if pc.SCTP() == nil {
		return "", errors.New("no data channels")
	}
	sdp, ok := n.port.offer(pc.LocalDescription().SDP)
	if !ok {
		n.log.Warn("the UDP port isn't offered: no STUN server told the outside address, and none is configured")
	}
	return sdp, nil
}

// answer answers an offer.
func (n *Net) answer(ctx context.Context, pc *webrtc.PeerConnection, offer string, wait time.Duration) (string, error) {
	if err := pc.SetRemoteDescription(webrtc.SessionDescription{Type: webrtc.SDPTypeOffer, SDP: withoutRelays(offer)}); err != nil {
		return "", err
	}
	a, err := pc.CreateAnswer(nil)
	if err != nil {
		return "", err
	}
	return n.describe(ctx, pc, a, wait)
}

// wayOf is the kinds of the two addresses that a connection uses, "srflx/prflx".
func wayOf(pc *webrtc.PeerConnection) string {
	if p, err := pc.SCTP().Transport().ICETransport().GetSelectedCandidatePair(); err == nil && p != nil {
		return p.Local.Typ.String() + "/" + p.Remote.Typ.String()
	}
	return ""
}
