package accessrequests_test

import (
	"context"
	"encoding/json"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	ar "github.com/pohcee/procy-server/server/accessrequests"
	"github.com/pohcee/procy-server/server/cgroups"
	"github.com/pohcee/procy-server/server/cluster"
	"github.com/pohcee/procy-server/server/repotest"
	"github.com/pohcee/procy-server/share/models"
)

// countingSource is a GatingSource that counts its reads, how many run at once, and can block.
type countingSource struct {
	mu        sync.Mutex
	policies  []ar.Policy
	block     chan struct{} // reads wait for it (or their context) when set
	reads     atomic.Int32
	running   atomic.Int32
	most      atomic.Int32
	perClient sync.Map // client id -> *atomic.Int32
	matched   sync.Map // client id -> the groups it was last noted matching
}

func (s *countingSource) DeviceGating(ctx context.Context, clientID string, matching []string) (ar.Gating, error) {
	s.reads.Add(1)
	s.matched.Store(clientID, matching)
	n := s.running.Add(1)
	defer s.running.Add(-1)
	for {
		m := s.most.Load()
		if n <= m || s.most.CompareAndSwap(m, n) {
			break
		}
	}
	c, _ := s.perClient.LoadOrStore(clientID, &atomic.Int32{})
	c.(*atomic.Int32).Add(1)
	if s.block != nil {
		select {
		case <-s.block:
		case <-ctx.Done():
			return ar.Gating{}, ctx.Err()
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return ar.Gating{Policies: s.policies}, nil
}

func (s *countingSource) set(p []ar.Policy) {
	s.mu.Lock()
	s.policies = p
	s.mu.Unlock()
}

type countingGroups struct {
	groups []*cgroups.ClientGroup
	reads  atomic.Int32
}

func (g *countingGroups) GetAll(context.Context) ([]*cgroups.ClientGroup, error) {
	g.reads.Add(1)
	return g.groups, nil
}

func waitIdle(t *testing.T, n *ar.Noter, src *countingSource) {
	t.Helper()
	require.Eventually(t, func() bool { return n.Waiting() == 0 && src.running.Load() == 0 }, 10*time.Second, time.Millisecond)
	time.Sleep(10 * time.Millisecond)
}

// Note never waits for the database: it returns at once whatever the reads do, a few workers read, each within its
// timeout, and a device that connects again while it waits is noted once.
func TestNoterNeverSlowsAConnect(t *testing.T) {
	src := &countingSource{policies: []ar.Policy{{GroupID: "site"}}, block: make(chan struct{})}
	groups := &countingGroups{groups: []*cgroups.ClientGroup{group("site", "c0", "c1", "c2", "c3", "c4", "c5")}}
	n := ar.NewNoter(ar.NewPortGuard(src, groups, nil), 2, 50*time.Millisecond)
	t.Cleanup(n.Stop)

	start := time.Now()
	for i := 0; i < 1000; i++ {
		n.Note(ctxA, repotest.StoreClient(fmt.Sprintf("c%d", i%6), nil))
	}
	assert.Less(t, time.Since(start), 100*time.Millisecond, "a connect doesn't wait for the reads")
	waitIdle(t, n, src)
	assert.LessOrEqual(t, src.most.Load(), int32(2), "no more reads at once than workers")
	for i := 0; i < 6; i++ {
		c, ok := src.perClient.Load(fmt.Sprintf("c%d", i))
		require.True(t, ok)
		assert.LessOrEqual(t, c.(*atomic.Int32).Load(), int32(3), "coalesced: c%d", i)
	}
	close(src.block)
}

// An organization without a policy costs nothing after its first read, until a policy changes: here, on another node
// (the change feed), or after a reset of the feed.
func TestNoterNothingWithoutAPolicy(t *testing.T) {
	src := &countingSource{}
	groups := &countingGroups{groups: []*cgroups.ClientGroup{group("site", "c1")}}
	n := ar.NewNoter(ar.NewPortGuard(src, groups, nil), 0, 0)
	t.Cleanup(n.Stop)
	n.Note(ctxA, repotest.StoreClient("c2", nil)) // in no group: the policies are read for it
	waitIdle(t, n, src)
	require.Equal(t, int32(1), src.reads.Load())
	reads, groupReads := src.reads.Load(), groups.reads.Load()
	for i := 0; i < 100; i++ {
		n.Note(ctxA, repotest.StoreClient(fmt.Sprintf("c%d", i), nil))
	}
	waitIdle(t, n, src)
	assert.Equal(t, reads, src.reads.Load(), "no reads")
	assert.Equal(t, groupReads, groups.reads.Load(), "not even of the groups")

	n.Note(ctxB, repotest.StoreClient("c1", nil))
	waitIdle(t, n, src)
	assert.Equal(t, reads+1, src.reads.Load(), "another organization is read")

	// those queued before the first read tells: dropped once it does
	blocked := &countingSource{block: make(chan struct{})}
	one := ar.NewNoter(ar.NewPortGuard(blocked, groups, nil), 1, 5*time.Second)
	t.Cleanup(one.Stop)
	for i := 0; i < 50; i++ {
		one.Note(ctxA, repotest.StoreClient(fmt.Sprintf("c%d", i), nil))
	}
	require.Eventually(t, func() bool { return blocked.running.Load() == 1 }, 5*time.Second, time.Millisecond)
	close(blocked.block)
	waitIdle(t, one, blocked)
	assert.Equal(t, int32(1), blocked.reads.Load(), "one read for the organization")

	src.set([]ar.Policy{{GroupID: "site"}})
	for _, change := range []func(){
		func() { n.PolicyChanged(repotest.TenantA) },
		func() {
			n.OnChanges(ctxA, []cluster.Change{{Tenant: repotest.TenantA, Entity: ar.PoliciesEntity}})
		},
		func() { n.OnReset(ctxA) },
	} {
		src.set(nil)
		n.Note(ctxA, repotest.StoreClient("c1", nil))
		waitIdle(t, n, src)
		before := src.reads.Load()
		n.Note(ctxA, repotest.StoreClient("c1", nil))
		waitIdle(t, n, src)
		require.Equal(t, before, src.reads.Load(), "known: none")
		change()
		n.Note(ctxA, repotest.StoreClient("c1", nil))
		waitIdle(t, n, src)
		assert.Equal(t, before+1, src.reads.Load(), "read again after the change")
	}

	// an organization with a policy: a device in no group costs the read of the groups only
	src.set([]ar.Policy{{GroupID: "site"}})
	n.PolicyChanged(repotest.TenantA)
	n.Note(ctxA, repotest.StoreClient("c1", nil))
	waitIdle(t, n, src)
	before := src.reads.Load()
	n.Note(ctxA, repotest.StoreClient("c9", nil))
	waitIdle(t, n, src)
	assert.Equal(t, before, src.reads.Load())
	n.Note(ctxA, repotest.StoreClient("c1", nil))
	waitIdle(t, n, src)
	assert.Equal(t, before+1, src.reads.Load(), "one in a group is recorded")
}

// A device that enters a group and leaves it again while it waits to be noted is noted in it.
func TestNoterKeepsWhatEachConnectReported(t *testing.T) {
	src := &countingSource{policies: []ar.Policy{{GroupID: "tagged"}}, block: make(chan struct{})}
	tag := json.RawMessage(`{"or":["plant"]}`)
	groups := &countingGroups{groups: []*cgroups.ClientGroup{group("site", "busy"),
		{ID: "tagged", Params: &cgroups.ClientParams{Tag: &tag}}}}
	n := ar.NewNoter(ar.NewPortGuard(src, groups, nil), 1, 5*time.Second)
	t.Cleanup(n.Stop)
	n.Note(ctxA, repotest.StoreClient("busy", nil)) // the one worker waits on it
	require.Eventually(t, func() bool { return src.running.Load() == 1 }, 5*time.Second, time.Millisecond)

	c := repotest.StoreClient("flip", nil)
	c.SetAttributes(models.Attributes{Tags: []string{"plant"}})
	n.Note(ctxA, c)
	c.SetAttributes(models.Attributes{Tags: []string{"office"}}) // its next connect
	n.Note(ctxA, c)
	close(src.block)
	waitIdle(t, n, src)
	got, ok := src.matched.Load("flip")
	require.True(t, ok)
	assert.Equal(t, []string{"tagged"}, got)
	c1, _ := src.perClient.Load("flip")
	assert.Equal(t, int32(1), c1.(*atomic.Int32).Load(), "once")
}
