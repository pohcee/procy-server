package direct

import (
	"context"
	"strings"
	"sync"
	"time"

	"github.com/pion/webrtc/v4"
)

// link is one connection of a session.
type link struct {
	sess      *session
	pc        *webrtc.PeerConnection // nil with relay
	relay     *relay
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
	pc, err := svc.net.connection(svc.net.browser, svc.cfg.Identity)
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
			l.sess.notePath(wayOf(pc))
		}
	})
	return svc.net.answer(ctx, pc, offer, gatherTimeout)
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
		if l.relay != nil {
			l.relay.close(code)
			l.stop()
			return
		}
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
