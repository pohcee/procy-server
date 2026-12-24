package chserver

import (
	"context"
	"encoding/json"
	"sync"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/pohcee/procy-server/server/dispatch"
	"github.com/pohcee/procy-server/share/logger"
	"github.com/pohcee/procy-server/share/models"
	"github.com/pohcee/procy-server/share/session"
)

const (
	// heldCheckWait bounds one check of a device's held streams: the device's other requests wait for its answer.
	heldCheckWait = 8 * time.Second
	// heldCheckEvery is how often one device's held streams are checked at most; asked sooner, they are kept.
	heldCheckEvery = 5 * time.Second
)

// heldChecks is the state of the held checks of the devices connected to this listener.
type heldChecks struct {
	mu   sync.Mutex
	busy map[string]bool      // by client id: a check runs
	last map[string]time.Time // by client id: when the last check started
}

// begin starts a check of clientID's streams; false: one runs, or ran a moment ago.
func (h *heldChecks) begin(clientID string, now time.Time) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.busy == nil {
		h.busy, h.last = map[string]bool{}, map[string]time.Time{}
	}
	if h.busy[clientID] || now.Sub(h.last[clientID]) < heldCheckEvery {
		return false
	}
	h.busy[clientID], h.last[clientID] = true, now
	// forget devices not checked for a while, so that the table stays as big as the devices holding streams
	for id, t := range h.last {
		if now.Sub(t) > 10*heldCheckEvery && !h.busy[id] {
			delete(h.last, id)
		}
	}
	return true
}

func (h *heldChecks) end(clientID string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	delete(h.busy, clientID)
}

// resumeOn: this listener routes attachments of resumable connections ([connect] resume).
func (cl *ClientListener) resumeOn() bool {
	c := cl.server.config
	return c != nil && c.Connect.Resume && !c.Connect.Disabled
}

// setResumeCapability says ResumeVersion to the devices when the listener routes attachments.
func (cl *ClientListener) setResumeCapability(caps *models.Capabilities) {
	if cl.resumeOn() {
		caps.ResumeVersion = session.ResumeVersion
	}
}

// handleHeld answers a device's procy-connect-held: which of the streams it holds detached must end. The answer is
// sent in the background; x/crypto/ssh clients wait for it before their next request that wants a reply, so the
// replies stay in order. Anything that can't be checked is kept (an empty answer): the device ends it at its hold
// time.
func (cl *ClientListener) handleHeld(ctx context.Context, log *logger.DynamicLogger, clientID string, r *ssh.Request) {
	keep := func() { _ = r.Reply(true, heldJSON(session.Drops{Drops: []session.Drop{}})) }
	if !cl.resumeOn() {
		_ = r.Reply(false, nil)
		return
	}
	client, err := cl.getClientService().GetRepo().GetActiveByID(ctx, clientID)
	if err != nil || client == nil {
		keep()
		return
	}
	if _, ok := client.ResumeConnection(); !ok {
		_ = r.Reply(false, nil) // it didn't say it holds streams
		return
	}
	var held session.Held
	if err := json.Unmarshal(r.Payload, &held); err != nil || len(held.Held) > session.MaxDrops {
		log.Debugf("invalid %s", session.HeldRequest)
		keep()
		return
	}
	checker := cl.server.heldChecker()
	if len(held.Held) == 0 || checker == nil || !cl.server.held.begin(clientID, time.Now()) {
		keep()
		return
	}
	go func() {
		defer cl.server.held.end(clientID)
		cctx, cancel := context.WithTimeout(ctx, heldCheckWait)
		defer cancel()
		drops, err := checker.CheckHeld(cctx, clientID, held.Held)
		if err != nil {
			log.Debugf("checking the held streams: %v", err)
		}
		_ = r.Reply(true, heldJSON(session.Drops{Drops: onlyHeld(drops, held.Held)}))
	}()
}

// onlyHeld are the drops of streams that held names (once each).
func onlyHeld(drops []session.Drop, held []session.HeldStream) []session.Drop {
	names := make(map[string]bool, len(held))
	for _, h := range held {
		names[h.ConnectionID] = true
	}
	out := []session.Drop{}
	for _, d := range drops {
		if names[d.ConnectionID] {
			names[d.ConnectionID] = false
			out = append(out, d)
		}
	}
	return out
}

func heldJSON(v any) []byte {
	b, _ := json.Marshal(v)
	return b
}

var _ dispatch.HeldChecker = (*APIListener)(nil)

// unknownRequest refuses a request the server doesn't know, so that a client waiting for the answer goes on.
func unknownRequest(log *logger.DynamicLogger, r *ssh.Request) {
	log.Debugf("Unknown request: %s", r.Type)
	if r.WantReply {
		_ = r.Reply(false, nil)
	}
}
