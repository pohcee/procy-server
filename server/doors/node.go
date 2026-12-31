package doors

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/netip"
	"slices"
	"sync"
	"time"

	sharedoors "github.com/pohcee/procy-server/share/doors"
	"github.com/pohcee/procy-server/share/tenant"
)

// MaxStateDoors is the most doors of one question for states between nodes.
const MaxStateDoors = 500

// Node is what a node with a client listener does for the other processes of the cluster (server/peer serves it). The
// tenant comes from ctx.
type Node interface {
	// OpenForPeer opens the stream to the exit client of o's door, which must be connected here. Errors:
	// ErrExitOffline, ErrExitOld, ErrExitNotReady, ErrRefused.
	OpenForPeer(ctx context.Context, o PeerOpen) (io.ReadWriteCloser, error)
	// PeerChanged applies a change of the door doorID here, in the background: it returns at once.
	PeerChanged(ctx context.Context, doorID string)
	// StatesHere is the state of those doors of ids whose entry client is connected here.
	StatesHere(ctx context.Context, ids []string) map[string]EntryState
}

// PeerOpen is another node's request for the stream to a door's exit client. Its fields are names only: what the door
// allows is read again here.
type PeerOpen struct {
	Tenant        tenant.ID `json:"tenant"`
	DoorID        string    `json:"door_id"`
	EntryClientID string    `json:"entry_client_id"`
	// ExitClientID is the exit the entry chose; "": the door's first exit (a node before failover between exits
	// sends none, and one receiving it ignores it: it opens the first exit).
	ExitClientID string `json:"exit_client_id,omitempty"`
	ConnectionID string `json:"connection_id"`
	SourceIP     string `json:"source_ip"`
	// EntryKey is the key the entry reported to the caller's node; "" from a node before doors set from the server. It
	// is never passed on as it is: when it isn't the one known here, the stored one is read again (entryKeyOf).
	EntryKey string `json:"entry_key,omitempty"`
}

// maxConnectionID is the most characters of a connection ID another node may give.
const maxConnectionID = 100

// Validate checks o's form, not whether the door allows it.
func (o PeerOpen) Validate() error {
	if o.Tenant == "" || o.DoorID == "" || o.EntryClientID == "" {
		return errors.New("tenant, door_id and entry_client_id are required")
	}
	if _, err := netip.ParseAddr(o.SourceIP); err != nil {
		return errors.New("source_ip isn't an address")
	}
	if o.ConnectionID == "" || len(o.ConnectionID) > maxConnectionID {
		return errors.New("connection_id is missing or too long")
	}
	for _, c := range o.ConnectionID { // it goes to the exit client's log
		if (c < '0' || c > '9') && (c < 'a' || c > 'z') && (c < 'A' || c > 'Z') && c != '-' {
			return errors.New("connection_id has characters other than letters, digits and -")
		}
	}
	return nil
}

// liveHere reports whether client id (in the tenant of ctx) is connected to this node.
func liveHere(ctx context.Context, clients LiveClients, id string) bool {
	c, err := clients.GetActiveByID(ctx, id)
	if err != nil || c == nil {
		return false
	}
	conn, _ := c.DoorsConnection()
	return conn != nil
}

// NodeOpener reaches the exit clients of a cluster: one connected to this node directly, also when the registry says
// otherwise, any other through Remote.
type NodeOpener struct {
	Clients LiveClients
	Remote  ExitOpener
}

var _ ExitOpener = (*NodeOpener)(nil)

// OpenExit implements ExitOpener.
func (o *NodeOpener) OpenExit(ctx context.Context, d Door, source netip.Addr, req sharedoors.ExitOpen) (io.ReadWriteCloser, error) {
	if d.TenantID != "" {
		ctx = tenant.WithID(ctx, d.TenantID)
	}
	ctx, d.TenantID = tenantContext(ctx)
	if liveHere(ctx, o.Clients, d.ExitClientID) {
		return (&LocalOpener{Clients: o.Clients}).OpenExit(ctx, d, source, req)
	}
	return o.Remote.OpenExit(ctx, d, source, req)
}

// OpenForPeer implements Node. It reads the door itself and sends nothing to the exit client unless the door is
// enabled, has the named entry, allows the source, and its exit client is connected here and takes doors. The stream
// ends when the door no longer allows it (Changed), also when the entry's node doesn't end it.
func (s *Service) OpenForPeer(ctx context.Context, o PeerOpen) (io.ReadWriteCloser, error) {
	if err := o.Validate(); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrRefused, err)
	}
	ctx = tenant.WithID(ctx, o.Tenant)
	d, err := s.opts.Devices.Door(ctx, o.DoorID)
	if err != nil {
		s.log.Errorf("tunnel between devices %s: reading it failed: %v", o.DoorID, err)
		return nil, fmt.Errorf("%w: the exit's node couldn't read the tunnel", ErrRefused)
	}
	source, _ := netip.ParseAddr(o.SourceIP)
	source = source.Unmap()
	if d == nil || (d.TenantID != "" && d.TenantID != o.Tenant) {
		d = &Door{}
	}
	exitID := o.ExitClientID
	if exitID == "" {
		exitID = d.ExitClientID
	}
	c := &doorConn{entryID: o.EntryClientID, exitID: exitID, listen: d.Listen, target: d.Target, source: source}
	if !c.allowedBy(d) {
		s.log.Infof("tunnel between devices %s: refused for another node: it doesn't allow entry client %s, exit client %s and source %s",
			o.DoorID, o.EntryClientID, exitID, source)
		return nil, fmt.Errorf("%w: no such tunnel, it is off, or it doesn't allow this entry, exit and source", ErrRefused)
	}
	via := d.Via(o.EntryClientID, exitID)
	d = &via
	d.TenantID = o.Tenant

	ctx, cancel := context.WithTimeout(ctx, s.opts.Limits.SetupTimeout)
	defer cancel()
	st := &servedStream{ended: make(chan struct{})}
	c.end = st.end
	dk := doorKey{o.Tenant, d.ID}
	s.serve(dk, c)
	if !s.stillAllowed(ctx, o.Tenant, d.ID, c) {
		s.unserve(dk, c)
		return nil, fmt.Errorf("%w: the tunnel changed, or the exit's node couldn't read it", ErrRefused)
	}
	go func() { // a change during the setup ends it
		select {
		case <-st.ended:
			cancel()
		case <-ctx.Done():
		}
	}()
	rwc, err := (&LocalOpener{Clients: s.opts.Clients}).OpenExit(ctx, *d, source, sharedoors.ExitOpen{
		V: sharedoors.Version, DoorID: d.ID, EntryName: s.clientName(ctx, d.EntryClientID), ConnectionID: o.ConnectionID,
		Target: d.Target, EntryKey: s.entryKeyOf(ctx, d.EntryClientID, o.EntryKey),
	})
	if err != nil {
		s.unserve(dk, c)
		return nil, err
	}
	st.ReadWriteCloser = rwc
	st.release = func() { s.unserve(dk, c) }
	go func() {
		<-st.ended
		_ = st.Close()
	}()
	return st, nil
}

// entryKeyOf is the key of the entry client id, connected to another node, for the exit client: as stored, at most
// SyncEvery old. When the entry's node says another one (the entry was reinstalled), it is read again, at most every
// entryKeyAgain.
func (s *Service) entryKeyOf(ctx context.Context, id, said string) string {
	if s.opts.StoredClient == nil {
		return s.clientKeyOf(ctx, id)
	}
	n := s.stored(ctx, id)
	if said != "" && said != n.key && time.Since(n.at) > entryKeyAgain {
		_, tid := tenantContext(ctx)
		s.mu.Lock()
		delete(s.names, clientKey{tid, id})
		s.mu.Unlock()
		n = s.stored(ctx, id)
	}
	return n.key
}

// entryKeyAgain: see entryKeyOf.
const entryKeyAgain = time.Second

// servedStream is a stream to an exit client for another node.
type servedStream struct {
	io.ReadWriteCloser
	endOnce, closeOnce sync.Once
	ended              chan struct{}
	release            func()
}

func (s *servedStream) end() { s.endOnce.Do(func() { close(s.ended) }) }

// CloseWrite passes the end of the entry's direction on.
func (s *servedStream) CloseWrite() error {
	if cw, ok := s.ReadWriteCloser.(closeWriter); ok {
		return cw.CloseWrite()
	}
	return s.Close()
}

func (s *servedStream) Close() error {
	var err error
	s.closeOnce.Do(func() {
		s.end()
		s.release()
		err = s.ReadWriteCloser.Close()
	})
	return err
}

func (s *Service) serve(dk doorKey, c *doorConn) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.served[dk] == nil {
		s.served[dk] = map[*doorConn]struct{}{}
	}
	s.served[dk][c] = struct{}{}
}

func (s *Service) unserve(dk doorKey, c *doorConn) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.served[dk], c)
	if len(s.served[dk]) == 0 {
		delete(s.served, dk)
	}
}

// StatesHere implements Node.
func (s *Service) StatesHere(ctx context.Context, ids []string) map[string]EntryState {
	ctx, tid := tenantContext(ctx)
	out := map[string]EntryState{}
	live := map[string]bool{}
	for _, id := range ids {
		var entries []string
		s.mu.Lock()
		for e := range s.entries[doorKey{tid, id}] {
			entries = append(entries, e)
		}
		s.mu.Unlock()
		slices.Sort(entries)
		if len(entries) == 0 { // not synced yet, or off
			d, err := s.opts.Devices.Door(ctx, id)
			if err != nil {
				s.log.Errorf("tunnel between devices %s: reading it failed: %v", id, err)
				if ctx.Err() != nil {
					return out
				}
				continue
			}
			if d == nil || (d.TenantID != "" && d.TenantID != tid) {
				continue
			}
			entries = d.Entries()
		}
		var st *EntryState
		for _, entry := range entries {
			here, asked := live[entry]
			if !asked {
				here = liveHere(ctx, s.opts.Clients, entry)
				live[entry] = here
			}
			if !here {
				continue
			}
			d := Door{TenantID: tid, ID: id, EntryClientID: entry}
			r := EntryReply{Reply: s.Reply(d), Open: s.openOf(d, entry), OpenDirect: s.directOf(d, entry)}
			if st == nil {
				// Reply and Open for an API process before failover, which reads only those
				st = &EntryState{Reply: r.Reply, Open: s.Open(d), Entries: map[string]EntryReply{}}
			}
			st.Entries[entry] = r
		}
		if st != nil {
			out[id] = *st
		}
	}
	return out
}
