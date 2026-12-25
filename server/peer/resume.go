package peer

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"net/http"
	"sync"
	"time"

	"github.com/pohcee/procy-server/server/dispatch"
	"github.com/pohcee/procy-server/share/session"
	"github.com/pohcee/procy-server/share/tenant"
)

// The calls of resumable connections (share/session/PROTOCOL.md, section 10). A node before them answers 404 to an
// api process (403 to a device process) on each: then an attachment is ErrStreamUnsupported (node_updating to
// procy), a drop is ignored (the held check or the hold time ends the stream), and a session's result is unknown
// (the connection isn't treated as resumable).
const (
	// pathResume opens an attachment of a resumable stream (dispatch.OpenSession with ResumeOf), built as
	// pathSession. A path of its own: a node before it would read the request on pathSession as a new connection.
	pathResume = "/peer/v1/resume"
	// pathConnectDrop asks the node holding a device to send it procy-connect-drop; it answers 204.
	pathConnectDrop = "/peer/v1/connect/drop"
	// pathConnectResult waits for the device's result of a resumable session opened on this node (its Resume).
	pathConnectResult = "/peer/v1/connect/result"
	// pathConnectHeld is an api process's offer to check held streams for this node: the answer is a stream of
	// heldQuestion lines, the request body a stream of heldAnswer lines (both newline-delimited JSON), for as long
	// as the call lasts.
	pathConnectHeld = "/peer/v1/connect/held"
)

// kindResumeUnknown is dispatch.ErrResumeUnknown across a peer call.
const kindResumeUnknown = "resume_unknown"

const (
	// resultWait bounds the wait for a device's result. A device answers once its TLS handshake is done.
	resultWait = 60 * time.Second
	// dropWait bounds a drop call.
	dropWait = 10 * time.Second
	// heldAskWait bounds one question to an api process; past it the streams are kept.
	heldAskWait = 10 * time.Second
	// heldPending bounds the questions one api process has open; past it the streams are kept.
	heldPending = 64
	// heldInFlight bounds the checks an api process runs at once for one node.
	heldInFlight = 4
	// heldSubscribeEvery is how often an api process looks for nodes it doesn't serve held checks for yet.
	heldSubscribeEvery = 30 * time.Second
	// heldOldNodeWait is how long an api process leaves a node alone that doesn't have pathConnectHeld, at least; up
	// to twice that, at random. A new start of the node (its Incarnation) is tried at once.
	heldOldNodeWait = 30 * time.Second
	// heldRenewEvery is how long one offer lasts at least before it is renewed (up to half again as long, at random).
	heldRenewEvery = 3 * time.Hour
	// heldUnavailable is the one error of an answer, whatever the reason (the reason is logged here).
	heldUnavailable = "unavailable"
	// maxHeldLine bounds one line of the held stream (500 entries of a few hundred bytes each).
	maxHeldLine = 1 << 20
)

type dropRequest struct {
	target
	// Person, when set: drop only the streams the node opened a session of for this person.
	Person string         `json:"person,omitempty"`
	Drops  []session.Drop `json:"drops"`
}

type resultRequest struct {
	target
	ConnectionID string `json:"connection_id"`
}

type resultResponse struct {
	Resume bool `json:"resume"`
}

// heldQuestion is a device's report of the streams it holds, passed to an api process.
type heldQuestion struct {
	ID       uint64               `json:"id"`
	Tenant   tenant.ID            `json:"tenant"`
	ClientID string               `json:"client_id"`
	Held     []session.HeldStream `json:"held"`
}

// heldAnswer is an api process's answer to a heldQuestion.
type heldAnswer struct {
	ID    uint64         `json:"id"`
	Drops []session.Drop `json:"drops"`
	Error string         `json:"error,omitempty"`
}

// handleResume serves a pathResume call as handleSession, for an attachment only.
func (s *Server) handleResume(w http.ResponseWriter, r *http.Request) {
	s.serveSession(w, r, true)
}

// results are the resumable sessions open on this node, by tenant and connection id, for pathConnectResult.
type results struct {
	mu sync.Mutex
	m  map[resultKey]*dispatch.Session
}

type resultKey struct {
	tenant tenant.ID
	client string
	id     string
}

func (rs *results) add(k resultKey, s *dispatch.Session) (remove func()) {
	rs.mu.Lock()
	defer rs.mu.Unlock()
	if rs.m == nil {
		rs.m = map[resultKey]*dispatch.Session{}
	}
	rs.m[k] = s
	return func() {
		rs.mu.Lock()
		defer rs.mu.Unlock()
		if rs.m[k] == s {
			delete(rs.m, k)
		}
	}
}

func (rs *results) get(k resultKey) *dispatch.Session {
	rs.mu.Lock()
	defer rs.mu.Unlock()
	return rs.m[k]
}

func (s *Server) handleConnectResult(w http.ResponseWriter, r *http.Request) {
	var req resultRequest
	if !readDoorsRequest(w, r, &req) {
		return
	}
	if req.Tenant == "" || req.ClientID == "" || req.ConnectionID == "" {
		http.Error(w, "tenant, client_id and connection_id are required", http.StatusBadRequest)
		return
	}
	resp := resultResponse{}
	if sess := s.results.get(resultKey{req.Tenant, req.ClientID, req.ConnectionID}); sess != nil {
		t := time.NewTimer(resultWait)
		defer t.Stop()
		select {
		case resp.Resume = <-sess.ResumeResult():
		case <-t.C:
		case <-r.Context().Done():
			return
		}
	}
	writeJSON(w, resp)
}

func (s *Server) handleConnectDrop(w http.ResponseWriter, r *http.Request) {
	var req dropRequest
	if !readDoorsRequest(w, r, &req) {
		return
	}
	ctx, err := req.ctx(r.Context())
	if err != nil || len(req.Drops) > session.MaxDrops {
		http.Error(w, fmt.Sprintf("a tenant, a client and at most %d drops are required", session.MaxDrops), http.StatusBadRequest)
		return
	}
	if err := s.o.Local.DropHeld(ctx, req.ClientID, req.Person, req.Drops); err != nil {
		writeJSON(w, streamResponse{Error: toWire(err)})
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// DropHeld asks the node holding the client to drop the streams; a node too old for it is ignored.
func (d *Dispatcher) DropHeld(ctx context.Context, clientID, person string, drops []session.Drop) error {
	if len(drops) == 0 {
		return nil
	}
	return d.onClient(ctx, clientID, harmless, func(loc *Location, local dispatch.Dispatcher) error {
		if local != nil {
			return local.DropHeld(ctx, clientID, person, drops)
		}
		return d.client.dropHeld(ctx, loc, dropRequest{target: targetOf(ctx, clientID), Person: person, Drops: drops})
	})
}

func (c *Client) dropHeld(ctx context.Context, loc *Location, req dropRequest) error {
	ctx, cancel := context.WithTimeout(ctx, dropWait)
	defer cancel()
	for len(req.Drops) > 0 {
		part := req
		part.Drops = req.Drops[:min(len(req.Drops), session.MaxDrops)]
		req.Drops = req.Drops[len(part.Drops):]
		b, err := json.Marshal(part)
		if err != nil {
			return err
		}
		resp, err := c.post(ctx, loc, pathConnectDrop, bytes.NewReader(b), nil)
		if lacksDoors(err) { // a node before resuming: its devices never hold streams through it
			return nil
		}
		if err != nil {
			return err
		}
		var sr streamResponse
		if resp.StatusCode == http.StatusOK && json.NewDecoder(io.LimitReader(resp.Body, maxCallBody)).Decode(&sr) == nil && sr.Error != nil {
			resp.Body.Close()
			return sr.Error.err()
		}
		resp.Body.Close()
	}
	return nil
}

// resumeResult asks the node for the device's result of the resumable session id (pathConnectResult); the channel
// gets true when the device made it resumable, and is closed.
func (c *Client) resumeResult(ctx context.Context, loc *Location, req resultRequest) <-chan bool {
	out := make(chan bool, 1)
	go func() {
		defer close(out)
		rctx, cancel := context.WithTimeout(ctx, resultWait+streamAnswerTimeout)
		defer cancel()
		b, err := json.Marshal(req)
		if err != nil {
			return
		}
		resp, err := c.post(rctx, loc, pathConnectResult, bytes.NewReader(b), nil)
		if err != nil {
			return
		}
		defer resp.Body.Close()
		var rr resultResponse
		if json.NewDecoder(io.LimitReader(resp.Body, maxCallBody)).Decode(&rr) == nil && rr.Resume {
			out <- true
		}
	}()
	return out
}

// HeldHub passes the held reports of the devices connected to this process to the api processes that offered to
// check them (pathConnectHeld). It is the dispatch.HeldChecker of a device process.
type HeldHub struct {
	mu   sync.Mutex
	subs []*heldSub
	next int
	id   uint64
}

var _ dispatch.HeldChecker = (*HeldHub)(nil)

// NewHeldHub returns a hub without api processes.
func NewHeldHub() *HeldHub { return &HeldHub{} }

// ErrNoHeldChecker: no api process checks held streams for this node now; the device keeps them until their hold
// time ends.
var ErrNoHeldChecker = errors.New("no api process checks held streams for this node")

// heldSub is one api process's offer.
type heldSub struct {
	out     chan heldQuestion
	done    chan struct{}
	mu      sync.Mutex
	pending map[uint64]chan heldAnswer
}

// CheckHeld implements dispatch.HeldChecker: it asks an api process (another one if the first fails).
func (h *HeldHub) CheckHeld(ctx context.Context, clientID string, held []session.HeldStream) ([]session.Drop, error) {
	tid, err := tenant.FromContext(ctx)
	if err != nil {
		return nil, err
	}
	err = ErrNoHeldChecker
	for try := 0; try < 2; try++ {
		sub, id := h.pick()
		if sub == nil {
			break
		}
		var drops []session.Drop
		drops, err = sub.ask(ctx, heldQuestion{ID: id, Tenant: tid, ClientID: clientID, Held: held})
		if err == nil {
			return drops, nil
		}
	}
	return nil, err
}

func (h *HeldHub) pick() (*heldSub, uint64) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if len(h.subs) == 0 {
		return nil, 0
	}
	h.next = (h.next + 1) % len(h.subs)
	h.id++
	return h.subs[h.next], h.id
}

func (h *HeldHub) add(s *heldSub) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.subs = append(h.subs, s)
}

func (h *HeldHub) remove(s *heldSub) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for i, x := range h.subs {
		if x == s {
			h.subs = append(h.subs[:i], h.subs[i+1:]...)
			return
		}
	}
}

var errHeldBusy = errors.New("the api process has too many questions open")

func (s *heldSub) ask(ctx context.Context, q heldQuestion) ([]session.Drop, error) {
	ch := make(chan heldAnswer, 1)
	s.mu.Lock()
	if len(s.pending) >= heldPending {
		s.mu.Unlock()
		return nil, errHeldBusy
	}
	s.pending[q.ID] = ch
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		delete(s.pending, q.ID)
		s.mu.Unlock()
	}()
	ctx, cancel := context.WithTimeout(ctx, heldAskWait)
	defer cancel()
	select {
	case s.out <- q:
	case <-s.done:
		return nil, ErrNoHeldChecker
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	select {
	case a := <-ch:
		if a.Error != "" {
			return nil, errors.New(a.Error)
		}
		return a.Drops, nil
	case <-s.done:
		return nil, ErrNoHeldChecker
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func (s *heldSub) answer(a heldAnswer) {
	s.mu.Lock()
	ch := s.pending[a.ID]
	s.mu.Unlock()
	if ch != nil {
		select {
		case ch <- a:
		default:
		}
	}
}

// handleConnectHeld serves an api process's offer for as long as it lasts.
func (s *Server) handleConnectHeld(w http.ResponseWriter, r *http.Request) {
	if s.o.Held == nil {
		http.NotFound(w, r)
		return
	}
	if r.ProtoMajor < 2 {
		http.Error(w, "held checks need HTTP/2", http.StatusHTTPVersionNotSupported)
		return
	}
	rc := http.NewResponseController(w)
	_ = rc.EnableFullDuplex()
	sub := &heldSub{out: make(chan heldQuestion), done: make(chan struct{}), pending: map[uint64]chan heldAnswer{}}
	answers := make(chan struct{})
	go func() {
		defer close(answers)
		sc := newLineScanner(r.Body)
		for sc.Scan() {
			var a heldAnswer
			if json.Unmarshal(sc.Bytes(), &a) == nil {
				sub.answer(a)
			}
		}
	}()
	w.Header().Set("Content-Type", "application/x-ndjson")
	w.WriteHeader(http.StatusOK)
	if err := rc.Flush(); err != nil {
		return
	}
	s.o.Held.add(sub)
	defer func() {
		s.o.Held.remove(sub)
		close(sub.done)
	}()
	enc := json.NewEncoder(w)
	keepAlive := time.NewTicker(heldSubscribeEvery)
	defer keepAlive.Stop()
	for {
		select {
		case q := <-sub.out:
			if enc.Encode(q) != nil || rc.Flush() != nil {
				return
			}
		case <-keepAlive.C: // an empty question: the call is alive
			if enc.Encode(heldQuestion{}) != nil || rc.Flush() != nil {
				return
			}
		case <-answers:
			return
		case <-r.Context().Done():
			return
		}
	}
}

// HeldRegistry is what HeldSubscriber reads of the cluster registry.
type HeldRegistry interface {
	DeviceNodes(ctx context.Context) ([]Location, error)
}

// HeldSubscriber is the api process's side of pathConnectHeld: it offers every device process of the cluster to
// check the streams its devices hold, with checker.
type HeldSubscriber struct {
	registry HeldRegistry
	client   *Client
	checker  dispatch.HeldChecker
	skip     string // a node whose devices this process holds itself (and checks in process)
	log      interface {
		Infof(string, ...any)
		Debugf(string, ...any)
	}

	mu     sync.Mutex
	active map[string]bool      // by node id + address: an offer is open
	old    map[string]time.Time // by node id + address: until when a node without the path is left alone
}

// NewHeldSubscriber returns the subscriber of an api process; skip is the node id of a process that holds its node's
// devices itself ("" otherwise).
func NewHeldSubscriber(registry HeldRegistry, client *Client, checker dispatch.HeldChecker, skip string, log interface {
	Infof(string, ...any)
	Debugf(string, ...any)
}) *HeldSubscriber {
	return &HeldSubscriber{registry: registry, client: client, checker: checker, skip: skip, log: log,
		active: map[string]bool{}, old: map[string]time.Time{}}
}

// Run offers checks to the device processes until ctx ends.
func (h *HeldSubscriber) Run(ctx context.Context) {
	t := time.NewTicker(heldSubscribeEvery)
	defer t.Stop()
	for {
		h.subscribeAll(ctx)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

func (h *HeldSubscriber) subscribeAll(ctx context.Context) {
	lctx, cancel := context.WithTimeout(ctx, heldAskWait)
	nodes, err := h.registry.DeviceNodes(lctx)
	cancel()
	if err != nil {
		h.log.Debugf("held checks: listing the nodes: %v", err)
		return
	}
	now := time.Now()
	listed := map[string]bool{}
	for _, loc := range nodes {
		if loc.NodeID == h.skip {
			continue
		}
		key := loc.NodeID + "\x00" + loc.PeerAddress + "\x00" + loc.Incarnation
		listed[key] = true
		h.mu.Lock()
		skip := h.active[key] || now.Before(h.old[key])
		if !skip {
			h.active[key] = true
		}
		h.mu.Unlock()
		if skip {
			continue
		}
		go func() {
			old := h.serve(ctx, loc)
			h.mu.Lock()
			delete(h.active, key)
			if old {
				h.old[key] = time.Now().Add(heldOldNodeWait + rand.N(heldOldNodeWait)) // #nosec G404 -- jitter
			} else {
				delete(h.old, key)
			}
			h.mu.Unlock()
		}()
	}
	h.forget(listed)
}

// forget drops what is known of nodes no longer listed (a node restarted has a new key).
func (h *HeldSubscriber) forget(listed map[string]bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for key := range h.old {
		if !listed[key] {
			delete(h.old, key)
		}
	}
}

// serve keeps one offer to loc open, for a few hours (then it is renewed); old: the node doesn't have the path.
func (h *HeldSubscriber) serve(ctx context.Context, loc Location) (old bool) {
	ctx, cancel := context.WithTimeout(ctx, heldRenewEvery+rand.N(heldRenewEvery/2)) // #nosec G404 -- jitter
	defer cancel()
	hc, closeConn := h.client.streamClient(&loc)
	defer closeConn()
	body, toNode := io.Pipe()
	defer toNode.Close()
	context.AfterFunc(ctx, func() { _ = body.Close() })
	resp, err := h.client.do(ctx, hc, &loc, pathConnectHeld, body, http.Header{"Content-Type": {"application/x-ndjson"}})
	if err != nil {
		if lacksDoors(err) {
			h.log.Debugf("held checks: node %s doesn't take them", loc.NodeID)
			return true
		}
		h.log.Debugf("held checks: node %s: %v", loc.NodeID, err)
		return false
	}
	defer resp.Body.Close()
	h.log.Debugf("held checks: serving node %s", loc.NodeID)
	var wmu sync.Mutex
	enc := json.NewEncoder(toNode)
	slots := make(chan struct{}, heldInFlight)
	sc := newLineScanner(resp.Body)
	for sc.Scan() {
		var q heldQuestion
		if json.Unmarshal(sc.Bytes(), &q) != nil || q.ID == 0 {
			continue
		}
		reply := func(a heldAnswer) {
			wmu.Lock()
			defer wmu.Unlock()
			_ = enc.Encode(a)
		}
		select {
		case slots <- struct{}{}:
		default:
			h.log.Debugf("held checks of node %s: too many at once", loc.NodeID)
			reply(heldAnswer{ID: q.ID, Error: heldUnavailable}) // the node keeps the streams this time
			continue
		}
		go func() {
			defer func() { <-slots }()
			qctx, qcancel := context.WithTimeout(tenant.WithID(ctx, q.Tenant), heldAskWait)
			defer qcancel()
			a := heldAnswer{ID: q.ID}
			switch {
			case q.Tenant == "" || q.ClientID == "" || len(q.Held) > session.MaxDrops:
				a.Error = heldUnavailable
				h.log.Infof("held checks of node %s: a question without a tenant or client, or too long", loc.NodeID)
			default:
				drops, err := h.checker.CheckHeld(qctx, q.ClientID, q.Held)
				if err != nil {
					a.Error = heldUnavailable
					h.log.Infof("held checks for client %s of node %s: %v", q.ClientID, loc.NodeID, err)
				}
				a.Drops = drops
			}
			if a.Drops == nil {
				a.Drops = []session.Drop{}
			}
			reply(a)
		}()
	}
	return false
}

// newLineScanner reads newline-delimited JSON of at most maxHeldLine a line.
func newLineScanner(r io.Reader) *bufio.Scanner {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 64<<10), maxHeldLine)
	return sc
}
