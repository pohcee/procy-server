package direct

import (
	"context"
	"sync"
	"sync/atomic"
	"time"
)

// session is one browser: its connections (links) and their streams.
type session struct {
	svc         *Service
	id          string
	fingerprint string
	since       time.Time
	ctx         context.Context
	stop        context.CancelFunc
	endOnce     sync.Once
	links       []*link // not changed after answer
	test        bool    // reaches no program, and ends soon

	mu         sync.Mutex
	open       int  // links that are connected
	everOpen   bool // a link was
	endedLinks int
	streams    int
	lastStream time.Time // when the last one ended

	path           atomic.Pointer[string]
	sent, received atomic.Int64
}

func (s *Service) newSession(fingerprint string) *session {
	now := time.Now()
	sess := &session{svc: s, test: s.cfg.Test, id: newID(), fingerprint: fingerprint, since: now, lastStream: now}
	sess.ctx, sess.stop = context.WithCancel(context.Background())
	return sess
}

func (s *session) answer(ctx context.Context, offers []string) ([]string, error) {
	answers := make([]string, len(offers))
	errs := make([]error, len(offers))
	s.links = make([]*link, len(offers))
	var wg sync.WaitGroup
	for i, o := range offers {
		s.links[i] = newLink(s)
		wg.Go(func() { answers[i], errs[i] = s.links[i].answer(ctx, o) })
	}
	wg.Wait()
	for _, err := range errs {
		if err != nil {
			return nil, err
		}
	}
	return answers, nil
}

func (s *session) start() {
	s.svc.log.Info("session made", "session", s.id, "links", len(s.links))
	for _, l := range s.links {
		go l.run()
	}
	go s.watchIdle()
}

// watchIdle ends a session that nobody uses, or whose streams the program never answered: it holds a place.
func (s *session) watchIdle() {
	t := time.NewTicker(5 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-t.C:
		case <-s.ctx.Done():
			return
		}
		s.mu.Lock()
		if s.test && time.Since(s.since) > testLife {
			s.mu.Unlock()
			s.end(CodeIdle)
			return
		}
		idle := s.streams == 0 && time.Since(s.lastStream) > s.svc.cfg.Idle
		s.mu.Unlock()
		if idle || s.sent.Load() == 0 && time.Since(s.since) > provenTimeout {
			s.end(CodeIdle)
			return
		}
	}
}

func (s *session) streamOpen() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.streams >= MaxStreams {
		return false
	}
	s.streams++
	return true
}

func (s *session) streamEnded() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.streams--
	s.lastStream = time.Now()
}

func (s *session) linkOpen() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.open++
	if !s.everOpen && s.links[0].relay == nil {
		s.svc.net.luck.note(true)
	}
	s.everOpen = true
}

// linkEnded is told by each link once. The session goes on with the others, and ends with the last.
func (s *session) linkEnded(wasOpen bool) {
	s.mu.Lock()
	if wasOpen {
		s.open--
	}
	s.endedLinks++
	last := s.endedLinks == len(s.links)
	s.mu.Unlock()
	if last {
		s.end(CodeClosed)
	}
}

func (s *session) notePath(way string) {
	if way != "" {
		s.path.Store(&way)
	}
}

func (s *session) status() Status {
	s.mu.Lock()
	defer s.mu.Unlock()
	st := Status{ID: s.id, Since: s.since, Links: s.open, Streams: s.streams, Sent: s.sent.Load(), Received: s.received.Load()}
	if p := s.path.Load(); p != nil {
		st.Path = *p
	}
	return st
}

// end ends the session once, and tells the browser why if it can.
func (s *session) end(code string) {
	s.endOnce.Do(func() {
		s.mu.Lock()
		connected := s.everOpen
		s.mu.Unlock()
		if !connected && code == CodeClosed {
			code = "no_direct_connection"
			if s.links[0].relay == nil {
				s.svc.net.luck.note(false)
			}
		}
		var wg sync.WaitGroup
		for _, l := range s.links {
			wg.Go(func() { l.close(code) })
		}
		wg.Wait()
		s.stop()
		st := s.status()
		now := time.Now()
		st.Ended, st.Code, st.Links, st.Streams = &now, code, 0, 0
		s.svc.remove(st)
		s.svc.log.Info("session ended", "session", s.id, "code", code, "path", st.Path, "sent", st.Sent, "received", st.Received,
			"seconds", int(now.Sub(s.since).Seconds()))
	})
}
