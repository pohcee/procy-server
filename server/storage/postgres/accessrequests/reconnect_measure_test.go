package accessrequests

import (
	"context"
	"fmt"
	"os"
	"sort"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	ar "github.com/pohcee/procy-server/server/accessrequests"
	"github.com/pohcee/procy-server/server/cgroups"
	"github.com/pohcee/procy-server/server/chconfig"
	"github.com/pohcee/procy-server/server/clients/clientdata"
	"github.com/pohcee/procy-server/server/repotest"
	"github.com/pohcee/procy-server/server/storage/postgres"
	pgclientgroups "github.com/pohcee/procy-server/server/storage/postgres/clientgroups"
	pgclients "github.com/pohcee/procy-server/server/storage/postgres/clients"
	"github.com/pohcee/procy-server/server/storage/postgres/pgtest"
)

// countedSource counts the reads of the guard.
type countedSource struct {
	ar.GatingSource
	reads atomic.Int64
}

func (c *countedSource) DeviceGating(ctx context.Context, id string, m []string) (ar.Gating, error) {
	c.reads.Add(1)
	return c.GatingSource.DeviceGating(ctx, id, m)
}

type countedGroups struct {
	ar.GroupLister
	reads atomic.Int64
}

func (c *countedGroups) GetAll(ctx context.Context) ([]*cgroups.ClientGroup, error) {
	c.reads.Add(1)
	return c.GroupLister.GetAll(ctx)
}

// TestMeasureReconnects measures 5000 devices reconnecting at once on Postgres: what a connect saves (the clients
// row, as before access requests), and what it costs to record memberships, with and without a policy. Set
// RPORT_MEASURE_RECONNECTS=1 to run it.
func TestMeasureReconnects(t *testing.T) {
	if os.Getenv("RPORT_MEASURE_RECONNECTS") == "" {
		t.Skip("set RPORT_MEASURE_RECONNECTS=1 to measure")
	}
	const devices = 5000
	var modes []string
	for round := 0; round < 3; round++ { // interleaved: the machine's load changes
		modes = append(modes, "save only (as origin/main)", "noter, no policy", "noter, policy, every device in the group")
	}
	for _, mode := range modes {
		t.Run(mode, func(t *testing.T) {
			d := pgtest.New(t, repotest.TenantA)
			postgres.Limit(d.App, chconfig.DefaultStorageMaxOpenConns) // as a node opens it
			ctx := repotest.Ctx(repotest.TenantA)
			store := pgclients.New(d.App, nil)
			groupStore := pgclientgroups.New(d.App)
			ids := cgroups.ParamValues{"dev-*"}
			require.NoError(t, groupStore.Create(ctx, &cgroups.ClientGroup{ID: "site", Params: &cgroups.ClientParams{ClientID: &ids}}))
			src := &countedSource{GatingSource: New(d.App)}
			groups := &countedGroups{GroupLister: groupStore}
			if mode == "noter, policy, every device in the group" {
				_, err := New(d.App).SetPolicy(ctx, ar.Policy{GroupID: "site", UpdatedBy: "admin"})
				require.NoError(t, err)
			}
			var noter *ar.Noter
			if mode != "save only (as origin/main)" {
				noter = ar.NewNoter(ar.NewPortGuard(src, groups, nil), 0, 0)
				t.Cleanup(noter.Stop)
			}
			list := make([]*clientdata.Client, devices)
			for i := range list {
				list[i] = repotest.StoreClient(fmt.Sprintf("dev-%d", i), nil)
				require.NoError(t, store.Save(ctx, list[i])) // known before: a reconnect
			}
			src.reads.Store(0)
			groups.reads.Store(0)

			lat := make([]time.Duration, devices)
			var wg sync.WaitGroup
			var failed atomic.Int64
			var firstErr atomic.Value
			start := time.Now()
			for i, c := range list {
				wg.Add(1)
				go func() {
					defer wg.Done()
					t0 := time.Now()
					if err := store.Save(ctx, c); err != nil {
						failed.Add(1)
						firstErr.CompareAndSwap(nil, err.Error())
					}
					if noter != nil {
						noter.Note(ctx, c)
					}
					lat[i] = time.Since(t0)
				}()
			}
			wg.Wait()
			connected := time.Since(start)
			if noter != nil {
				require.Eventually(t, func() bool { return noter.Waiting() == 0 }, 5*time.Minute, time.Millisecond)
			}
			drained := time.Since(start)
			sort.Slice(lat, func(i, j int) bool { return lat[i] < lat[j] })
			t.Logf("%s: %d connects in %v (p50 %v, p99 %v, max %v), failed %d; noted by %v; reads: gating %d, groups %d",
				mode, devices, connected.Round(time.Millisecond), lat[devices/2].Round(time.Microsecond),
				lat[devices*99/100].Round(time.Microsecond), lat[devices-1].Round(time.Microsecond), failed.Load(),
				drained.Round(time.Millisecond), src.reads.Load(), groups.reads.Load())
			require.Zero(t, failed.Load(), "%v", firstErr.Load())
		})
	}
}
