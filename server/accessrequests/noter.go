package accessrequests

import (
	"context"
	"sync"
	"time"

	"github.com/pohcee/procy-server/server/clients/clientdata"
	"github.com/pohcee/procy-server/server/cluster"
	"github.com/pohcee/procy-server/share/tenant"
)

// Noter limits the work of recording, at their connect, the memberships of devices (PortGuard): it never slows or
// fails a connect. Note only queues (what the device reported, as it was); a few workers do the work, each with a
// timeout; a device that connects again while it waits is noted once, with the groups it matched at each of those
// connects (up to NoteSnapshots of them), so that one that entered a group and left it again is held too. An organization read as having no policy costs nothing at all
// until a policy changes: Noter is a cluster.Watcher of the policies (every node clears it from the change feed),
// and PolicyChanged clears it in this process. The flag is also read again after PolicyFlagMaxAge, should a change be
// missed. What a connect doesn't record, the sweep does (Manager.Reconcile); a use of a device always checks.
type Noter struct {
	guard   *PortGuard
	timeout time.Duration
	now     func() time.Time

	mu      sync.Mutex
	cond    *sync.Cond
	pending map[noteKey]*noteItem
	order   []noteKey
	stopped bool
	flags   map[tenant.ID]policyFlag
	gen     map[tenant.ID]uint64 // of the changes of each organization's policies
	epoch   uint64               // of the resets
	wg      sync.WaitGroup
}

// NoterWorkers and NoterTimeout are the defaults of NewNoter.
const (
	NoterWorkers = 4
	NoterTimeout = 5 * time.Second
	// PolicyFlagMaxAge is how long an organization is known to have, or not have, a policy without a change.
	PolicyFlagMaxAge = 5 * time.Minute
	// PoliciesEntity is the change feed's entity of the policies (rport_track_changes).
	PoliciesEntity = "access_request_policies"
)

type noteKey struct {
	tid tenant.ID
	id  string
}

type noteItem struct {
	ctx       context.Context
	snapshots []*clientdata.Client
}

// NoteSnapshots is how many connects of a device that waits are kept; beyond, the last is replaced.
const NoteSnapshots = 8

type policyFlag struct {
	some bool
	at   time.Time
}

var _ cluster.Watcher = (*Noter)(nil)

// NewNoter starts workers (NoterWorkers when 0) that note through guard, each note within timeout (NoterTimeout when
// 0). Stop ends them.
func NewNoter(guard *PortGuard, workers int, timeout time.Duration) *Noter {
	if workers <= 0 {
		workers = NoterWorkers
	}
	if timeout <= 0 {
		timeout = NoterTimeout
	}
	n := &Noter{guard: guard, timeout: timeout, now: time.Now, pending: map[noteKey]*noteItem{},
		flags: map[tenant.ID]policyFlag{}, gen: map[tenant.ID]uint64{}}
	n.cond = sync.NewCond(&n.mu)
	for i := 0; i < workers; i++ {
		n.wg.Add(1)
		go n.work()
	}
	return n
}

// Note queues client, connected in the organization of ctx, and returns at once. Nothing is queued for an
// organization known to have no policy.
func (n *Noter) Note(ctx context.Context, client *clientdata.Client) {
	tid, _ := tenant.FromContext(ctx)
	k := noteKey{tid: tid, id: client.GetID()}
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.stopped {
		return
	}
	if f, ok := n.flags[tid]; ok && !f.some && n.now().Sub(f.at) < PolicyFlagMaxAge {
		return
	}
	snap := client.WithAttributes(client.GetAttributes()) // as it reported itself now
	if it, ok := n.pending[k]; ok {
		it.ctx = context.WithoutCancel(ctx)
		if len(it.snapshots) < NoteSnapshots {
			it.snapshots = append(it.snapshots, snap)
		} else {
			it.snapshots[len(it.snapshots)-1] = snap
		}
		return
	}
	n.pending[k] = &noteItem{ctx: context.WithoutCancel(ctx), snapshots: []*clientdata.Client{snap}}
	n.order = append(n.order, k)
	n.cond.Signal()
}

// PolicyChanged forgets what is known of the policies of tid.
func (n *Noter) PolicyChanged(tid tenant.ID) {
	n.mu.Lock()
	delete(n.flags, tid)
	n.gen[tid]++
	n.mu.Unlock()
}

// OnChanges implements cluster.Watcher.
func (n *Noter) OnChanges(_ context.Context, changes []cluster.Change) {
	for _, c := range changes {
		if c.Entity == PoliciesEntity {
			n.PolicyChanged(c.Tenant)
		}
	}
}

// OnReset implements cluster.Watcher.
func (n *Noter) OnReset(context.Context) {
	n.mu.Lock()
	n.flags = map[tenant.ID]policyFlag{}
	n.epoch++
	n.mu.Unlock()
}

// Stop ends the workers after the note each is doing; what waits is dropped.
func (n *Noter) Stop() {
	n.mu.Lock()
	n.stopped = true
	n.pending, n.order = map[noteKey]*noteItem{}, nil
	n.cond.Broadcast()
	n.mu.Unlock()
	n.wg.Wait()
}

// Waiting is how many devices wait to be noted.
func (n *Noter) Waiting() int {
	n.mu.Lock()
	defer n.mu.Unlock()
	return len(n.order)
}

func (n *Noter) work() {
	defer n.wg.Done()
	for {
		n.mu.Lock()
		for len(n.order) == 0 && !n.stopped {
			n.cond.Wait()
		}
		if n.stopped {
			n.mu.Unlock()
			return
		}
		k := n.order[0]
		n.order = n.order[1:]
		it := n.pending[k]
		delete(n.pending, k)
		f, known := n.flags[k.tid]
		known = known && n.now().Sub(f.at) < PolicyFlagMaxAge
		gen, epoch := n.gen[k.tid], n.epoch
		n.mu.Unlock()
		if known && !f.some {
			continue // queued before the organization was known to have no policy
		}

		ctx, cancel := context.WithTimeout(it.ctx, n.timeout)
		some, read := n.guard.noteConnect(ctx, it.snapshots, known && f.some)
		cancel()
		if read {
			n.mu.Lock()
			if n.gen[k.tid] == gen && n.epoch == epoch { // a change since the read began: the next read decides
				n.flags[k.tid] = policyFlag{some: some, at: n.now()}
			}
			n.mu.Unlock()
		}
	}
}
