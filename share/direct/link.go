package direct

import (
	"context"
	"errors"
	"strings"
	"sync"
	"time"

	"github.com/pion/webrtc/v4"
)

// link is one connection of a session.
type link struct {
	sess      *session
	pc        *webrtc.PeerConnection
	ctx       context.Context
	stop      context.CancelFunc
	opened    chan struct{}
	openOnce  sync.Once
	closeOnce sync.Once

	mu      sync.Mutex
	control *webrtc.DataChannel // set before opened is closed
}

func newLink(s *session) *link {
	l := &link{sess: s, opened: make(chan struct{})}
	l.ctx, l.stop = context.WithCancel(s.ctx)
	return l
}

// withoutRelays takes the relayed addresses out of an offer: a session is direct or not at all.
func withoutRelays(sdp string) string {
	var out strings.Builder
	for line := range strings.Lines(sdp) {
		if !strings.HasPrefix(line, "a=candidate:") || !strings.Contains(line, " typ relay") {
			out.WriteString(line)
		}
	}
	return out.String()
}

func (l *link) answer(ctx context.Context, offer string) (string, error) {
	svc := l.sess.svc
	cfg := webrtc.Configuration{Certificates: []webrtc.Certificate{svc.cfg.Identity.certificate()}}
	if len(svc.cfg.STUN) > 0 {
		cfg.ICEServers = []webrtc.ICEServer{{URLs: svc.cfg.STUN}}
	}
	pc, err := svc.api.NewPeerConnection(cfg)
	if err != nil {
		return "", err
	}
	l.pc = pc
	pc.OnDataChannel(l.onChannel)
	pc.OnConnectionStateChange(func(st webrtc.PeerConnectionState) {
		switch st {
		case webrtc.PeerConnectionStateFailed, webrtc.PeerConnectionStateClosed:
			l.stop()
		case webrtc.PeerConnectionStateConnected:
			if p, perr := pc.SCTP().Transport().ICETransport().GetSelectedCandidatePair(); perr == nil && p != nil {
				l.sess.notePath(p)
			}
		}
	})
	if err = pc.SetRemoteDescription(webrtc.SessionDescription{Type: webrtc.SDPTypeOffer, SDP: withoutRelays(offer)}); err != nil {
		return "", err
	}
	answer, err := pc.CreateAnswer(nil)
	if err != nil {
		return "", err
	}
	gathered := webrtc.GatheringCompletePromise(pc)
	if err = pc.SetLocalDescription(answer); err != nil {
		return "", err
	}
	t := time.NewTimer(gatherTimeout)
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
	sdp, ok := svc.cfg.Port.offer(pc.LocalDescription().SDP)
	if !ok {
		svc.log.Warn("the UDP port isn't offered: no STUN server told the outside address, and none is configured")
	}
	return sdp, nil
}

func (l *link) onChannel(dc *webrtc.DataChannel) {
	switch dc.Label() {
	case StreamLabel:
		newStream(l, dc)
	case ControlLabel:
		l.mu.Lock()
		first := l.control == nil
		if first {
			l.control = dc
		}
		l.mu.Unlock()
		if !first {
			l.stop()
			return
		}
		dc.OnClose(l.stop)
		dc.OnOpen(func() {
			l.openOnce.Do(func() {
				if dc.SendText(message{Hello: Version}.encode()) != nil {
					l.stop()
				}
				close(l.opened)
			})
		})
	default:
		_ = dc.Close() // for later versions
	}
}

// run is the link's life after its answer.
func (l *link) run() {
	t := time.NewTimer(connectTimeout)
	defer t.Stop()
	open := false
	select {
	case <-l.opened:
		open = true
		l.sess.linkOpen()
		<-l.ctx.Done()
	case <-t.C:
	case <-l.ctx.Done():
	}
	l.close("")
	l.sess.linkEnded(open)
}

// close closes the connection. With a code, the browser is told first.
func (l *link) close(code string) {
	l.closeOnce.Do(func() {
		l.stop()
		if l.pc == nil {
			return
		}
		select {
		case <-l.opened:
			if code != "" && l.control.SendText(message{Error: code}.encode()) == nil {
				// Closing drops what isn't sent yet.
				for i := 0; i < 20 && l.control.BufferedAmount() > 0 && l.control.ReadyState() == webrtc.DataChannelStateOpen; i++ {
					time.Sleep(25 * time.Millisecond)
				}
			}
		default:
		}
		_ = l.pc.Close()
	})
}
