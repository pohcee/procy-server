package peer

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/netip"
	"slices"
	"sync"
	"time"

	"github.com/pohcee/procy-server/server/doors"
	sharedoors "github.com/pohcee/procy-server/share/doors"
	"github.com/pohcee/procy-server/share/logger"
	"github.com/pohcee/procy-server/share/tenant"
)

// The calls of the tunnels between devices (share/doors/PROTOCOL.md, section 6). A process without [doors] doesn't have them: it
// answers as one of a release before them.
const (
	// pathDoor is the stream to a door's exit client, built as pathStream: its request is a doors.PeerOpen in
	// headerDoor. It is the only path that also takes calls from device processes (the entry's node).
	pathDoor = "/peer/v1/door"
	// pathDoorsChanged tells a node that a door was changed; it answers 204 at once.
	pathDoorsChanged = "/peer/v1/doors/changed"
	// pathDoorsState asks the node of the doors' entry clients for what only it knows.
	pathDoorsState = "/peer/v1/doors/state"

	// headerDoor carries the doors.PeerOpen (JSON) of a pathDoor call.
	headerDoor = "Procy-Door"
)

const (
	// doorsChangedWait bounds telling the nodes of a change.
	doorsChangedWait = 3 * time.Second
	// doorCloseGrace is how long the exit client may still take what was written to a door's stream that was closed.
	doorCloseGrace = streamCloseGrace / 2
)

type doorsChangedRequest struct {
	Tenant tenant.ID `json:"tenant"`
	DoorID string    `json:"door_id"`
}

type doorsStateRequest struct {
	Tenant  tenant.ID `json:"tenant"`
	DoorIDs []string  `json:"door_ids"`
}

type doorsStateResponse struct {
	States map[string]doors.EntryState `json:"states"`
}

// handleDoor opens a door's stream to its exit client, which must be connected here. What the caller may have is
// decided by the door as stored (doors.Service.OpenForPeer), whoever calls.
func (s *Server) handleDoor(w http.ResponseWriter, r *http.Request) {
	var req doors.PeerOpen
	s.serveStream(w, r, headerDoor, &req, func() (context.Context, error) {
		return tenant.WithID(r.Context(), req.Tenant), req.Validate()
	}, func(ctx context.Context) (io.ReadWriteCloser, bool, error) {
		st, err := s.o.Doors.OpenForPeer(ctx, req)
		if err != nil {
			return nil, false, err
		}
		// the end of the request body is only the end of the entry's direction: the call's end closes the stream
		context.AfterFunc(ctx, func() { _ = st.Close() })
		return st, true, nil
	})
}

func (s *Server) handleDoorsChanged(w http.ResponseWriter, r *http.Request) {
	var req doorsChangedRequest
	if !readDoorsRequest(w, r, &req) {
		return
	}
	if req.Tenant == "" || req.DoorID == "" {
		http.Error(w, "tenant and door_id are required", http.StatusBadRequest)
		return
	}
	s.o.Doors.PeerChanged(tenant.WithID(r.Context(), req.Tenant), req.DoorID)
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleDoorsState(w http.ResponseWriter, r *http.Request) {
	var req doorsStateRequest
	if !readDoorsRequest(w, r, &req) {
		return
	}
	if req.Tenant == "" || len(req.DoorIDs) > doors.MaxStateDoors {
		http.Error(w, fmt.Sprintf("a tenant and at most %d door_ids are required", doors.MaxStateDoors), http.StatusBadRequest)
		return
	}
	writeJSON(w, doorsStateResponse{States: s.o.Doors.StatesHere(tenant.WithID(r.Context(), req.Tenant), req.DoorIDs)})
}

func readDoorsRequest(w http.ResponseWriter, r *http.Request, v any) bool {
	if err := json.NewDecoder(io.LimitReader(r.Body, maxCallBody)).Decode(v); err != nil {
		http.Error(w, "bad request: "+err.Error(), http.StatusBadRequest)
		return false
	}
	return true
}

// DoorOpener is the doors.ExitOpener for exit clients on other nodes: a pathDoor call to the node holding the exit.
type DoorOpener struct {
	locator Locator
	client  *Client
	nodeID  string
}

var _ doors.ExitOpener = (*DoorOpener)(nil)

// NewDoorOpener returns an opener for the process of node nodeID.
func NewDoorOpener(locator Locator, client *Client, nodeID string) *DoorOpener {
	return &DoorOpener{locator: locator, client: client, nodeID: nodeID}
}

// OpenExit implements doors.ExitOpener. There is no other way to the exit: a node that can't take doors yet is
// ErrExitOld.
func (o *DoorOpener) OpenExit(ctx context.Context, d doors.Door, source netip.Addr, req sharedoors.ExitOpen) (io.ReadWriteCloser, error) {
	ctx = tenant.WithID(ctx, d.TenantID)
	loc, err := o.locator.Locate(ctx, d.ExitClientID)
	switch {
	case err != nil:
		return nil, fmt.Errorf("%w: finding its node failed: %v", doors.ErrExitOffline, err)
	case loc == nil:
		return nil, doors.ErrExitOffline
	case loc.NodeID == o.nodeID:
		return nil, fmt.Errorf("%w: it just left this node", doors.ErrExitOffline)
	}
	// the stream outlives ctx, which bounds the opening only
	callCtx, cancel := context.WithCancel(context.WithoutCancel(ctx))
	opening := context.AfterFunc(ctx, cancel)
	s, err := o.client.openDoor(callCtx, loc, doors.PeerOpen{Tenant: d.TenantID, DoorID: d.ID,
		EntryClientID: d.EntryClientID, ExitClientID: d.ExitClientID, ConnectionID: req.ConnectionID, SourceIP: source.Unmap().String(),
		EntryKey: req.EntryKey})
	if !opening() { // ctx ended
		cancel()
		return nil, fmt.Errorf("%w: %v", doors.ErrExitOffline, ctx.Err())
	}
	if err != nil {
		cancel()
		return nil, err
	}
	return s, nil
}

func (c *Client) openDoor(ctx context.Context, loc *Location, req doors.PeerOpen) (io.ReadWriteCloser, error) {
	s, _, err := c.openStreamAt(ctx, loc, pathDoor, headerDoor, req, true)
	if err == nil {
		s.closeGrace = doorCloseGrace
		return halfCloseStream{s}, nil
	}
	for _, known := range []error{doors.ErrExitOffline, doors.ErrExitOld, doors.ErrExitNotReady, doors.ErrRefused} {
		if errors.Is(err, known) {
			return nil, err
		}
	}
	if lacksDoors(err) {
		return nil, fmt.Errorf("%w: node updating (%s)", doors.ErrExitOld, loc.NodeID)
	}
	return nil, fmt.Errorf("%w: %v", doors.ErrExitOffline, err)
}

// lacksDoors reports whether err, of a doors call, is the answer of a node without them: 404 to an api process, and
// 403 to a device process, which such a node refuses on every path before it looks at the path.
func lacksDoors(err error) bool {
	if errors.Is(err, errStreamPathMissing) {
		return true
	}
	var se *statusError
	return errors.As(err, &se) && (se.code == http.StatusNotFound || se.code == http.StatusForbidden)
}

// DoorsRegistry is what DoorsCluster reads of the cluster registry.
type DoorsRegistry interface {
	// DeviceNodes are the device processes of the cluster, also those that stopped writing their heartbeat lately.
	DeviceNodes(ctx context.Context) ([]Location, error)
	// LocateAll is Locate for several clients at once; a client without a live session is missing from the result.
	LocateAll(ctx context.Context, clientIDs []string) (map[string]Location, error)
}

// DoorsCluster is the doors.Cluster of an api process.
type DoorsCluster struct {
	registry DoorsRegistry
	client   *Client
	nodeID   string
	log      *logger.Logger
}

var _ doors.Cluster = (*DoorsCluster)(nil)

// NewDoorsCluster returns the doors.Cluster for a process that holds the devices of node nodeID itself; "" for one that
// holds none (role api), also when a device process of its node does. It never calls nodeID: the process's
// doors service knows what it holds itself.
func NewDoorsCluster(registry DoorsRegistry, client *Client, nodeID string, log *logger.Logger) *DoorsCluster {
	return &DoorsCluster{registry: registry, client: client, nodeID: nodeID, log: log}
}

// Changed implements doors.Cluster. It tells all nodes at the same time and returns within doorsChangedWait.
func (d *DoorsCluster) Changed(ctx context.Context, doorID string) {
	tid, err := tenant.FromContext(ctx)
	if err != nil {
		d.log.Errorf("tunnel between devices %s: telling the nodes of its change: %v", doorID, err)
		return
	}
	ctx, cancel := context.WithTimeout(ctx, doorsChangedWait)
	defer cancel()
	nodes, err := d.registry.DeviceNodes(ctx)
	if err != nil {
		d.log.Errorf("tunnel between devices %s: telling the nodes of its change: %v", doorID, err)
		return
	}
	var wg sync.WaitGroup
	for _, loc := range nodes {
		if loc.NodeID == d.nodeID {
			continue
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			err := d.client.doorsCall(ctx, &loc, pathDoorsChanged, doorsChangedRequest{Tenant: tid, DoorID: doorID}, nil)
			switch {
			case err == nil:
			case lacksDoors(err):
				d.log.Debugf("tunnel between devices %s: node %s doesn't serve them", doorID, loc.NodeID)
			default:
				d.log.Infof("tunnel between devices %s: node %s wasn't told of its change (it sees it within %s): %v", doorID, loc.NodeID, doors.RecheckEvery, err)
			}
		}()
	}
	wg.Wait()
}

// EntryStates implements doors.Cluster.
func (d *DoorsCluster) EntryStates(ctx context.Context, list []doors.Door) map[string]doors.EntryState {
	out := map[string]doors.EntryState{}
	tid, err := tenant.FromContext(ctx)
	if err != nil || len(list) == 0 {
		return out
	}
	ctx, cancel := context.WithTimeout(ctx, doors.StateWait)
	defer cancel()
	byEntry := map[string][]string{}
	entries := []string{}
	first := map[string]string{} // each door's first entry
	for _, door := range list {
		first[door.ID] = door.EntryClientID
		for _, entry := range door.Entries() {
			if byEntry[entry] == nil {
				entries = append(entries, entry)
			}
			byEntry[entry] = append(byEntry[entry], door.ID)
		}
	}
	where, err := d.registry.LocateAll(ctx, entries)
	if err != nil {
		d.log.Errorf("state of the tunnels between devices: finding the nodes of their entry devices: %v", err)
		return out
	}
	asks := map[Location][]string{}
	for _, entry := range entries {
		if loc, ok := where[entry]; ok && loc.NodeID != d.nodeID {
			for _, id := range byEntry[entry] {
				if !slices.Contains(asks[loc], id) { // a door once to each node, also with several entries there
					asks[loc] = append(asks[loc], id)
				}
			}
		}
	}
	var mu sync.Mutex
	var wg sync.WaitGroup
	for loc, ids := range asks {
		// one question to each node, unless it has more doors than one question may name
		for len(ids) > 0 {
			ask := ids[:min(len(ids), doors.MaxStateDoors)]
			ids = ids[len(ask):]
			wg.Add(1)
			go func() {
				defer wg.Done()
				var resp doorsStateResponse
				if err := d.client.doorsCall(ctx, &loc, pathDoorsState, doorsStateRequest{Tenant: tid, DoorIDs: ask}, &resp); err != nil {
					d.log.Debugf("state of the tunnels between devices: node %s: %v", loc.NodeID, err)
					return
				}
				mu.Lock()
				defer mu.Unlock()
				for _, id := range ask { // only what this node was asked
					if st, ok := resp.States[id]; ok {
						out[id] = mergeStates(out[id], st, first[id])
					}
				}
			}()
		}
	}
	wg.Wait()
	return out
}

// doorsCall makes a unary doors call; out, when not nil, gets the answer.
func (c *Client) doorsCall(ctx context.Context, loc *Location, path string, req, out any) error {
	b, err := json.Marshal(req)
	if err != nil {
		return err
	}
	resp, err := c.post(ctx, loc, path, bytes.NewReader(b), nil)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if out == nil {
		return nil
	}
	return json.NewDecoder(io.LimitReader(resp.Body, maxCallBody)).Decode(out)
}

// mergeStates adds st, one node's answer for a door whose first entry is first, to what other nodes answered (have).
func mergeStates(have, st doors.EntryState, first string) doors.EntryState {
	if have.Entries == nil {
		have.Entries = map[string]doors.EntryReply{}
	}
	for entry, r := range st.ByEntry(first) {
		have.Entries[entry] = r
	}
	if have.Reply == nil {
		have.Reply = st.Reply
	}
	have.Open += st.Open
	return have
}
