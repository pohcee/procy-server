package features

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	sf "github.com/pohcee/procy-server/server/features"
	"github.com/pohcee/procy-server/server/features/featurestest"
	"github.com/pohcee/procy-server/server/storage/postgres/pgtest"
	"github.com/pohcee/procy-server/share/tenant"
)

func newStore(t *testing.T) sf.Store {
	d := pgtest.New(t, featurestest.Acme, featurestest.Beta)
	return Store{DB: d.App}
}

func TestFeaturesStandaloneAllOn(t *testing.T) { featurestest.StandaloneAllOn(t, newStore) }
func TestFeatureSetAndList(t *testing.T)       { featurestest.SetAndList(t, newStore) }
func TestRequestLifecycle(t *testing.T)        { featurestest.RequestLifecycle(t, newStore) }
func TestFeatureRequestEmailsOperators(t *testing.T) {
	featurestest.RequestEmailsOperators(t, newStore)
}

// The tables have row-level security, the operators' read of every request works in the system tenant only, and
// whether the server has operators is whether the system tenant has members.
func TestStoreTenancy(t *testing.T) {
	d := pgtest.New(t, featurestest.Acme, featurestest.Beta)
	s := Store{DB: d.App}
	ctx := context.Background()
	acme := tenant.WithID(ctx, featurestest.Acme)
	require.NoError(t, s.AddRequest(acme, sf.Request{ID: "r1", Key: sf.ProcyStorage, CreatedBy: "a"}))
	assert.ErrorIs(t, s.AddRequest(acme, sf.Request{ID: "r2", Key: sf.ProcyStorage, CreatedBy: "a"}), sf.ErrRequestOpen)

	var n int
	require.NoError(t, d.App.Get(&n, "SELECT count(*) FROM feature_requests"))
	assert.Zero(t, n, "no tenant set: nothing")
	for _, tbl := range []string{"organization_features", "feature_requests"} {
		var forced bool
		require.NoError(t, d.Owner.Get(&forced, "SELECT relforcerowsecurity FROM pg_class WHERE relname = $1", tbl))
		assert.True(t, forced, tbl)
	}

	_, err := s.AllRequests(acme, "")
	assert.Error(t, err, "only in the system tenant")
	all, err := s.AllRequests(tenant.WithID(ctx, sf.SystemTenant), "open")
	require.NoError(t, err)
	require.Len(t, all, 1)
	assert.Equal(t, featurestest.Acme, all[0].Organization)

	has, err := s.HasOperators(ctx)
	require.NoError(t, err)
	assert.False(t, has)
	tx := d.Owner.MustBegin()
	tx.MustExec("SELECT set_config('rport.tenant_id', '_system', true)")
	tx.MustExec("INSERT INTO users (tenant_id, username) VALUES ('_system', 'op@example.com')")
	require.NoError(t, tx.Commit())
	has, err = s.HasOperators(ctx)
	require.NoError(t, err)
	assert.False(t, has, "a member who isn't an administrator can't turn features on")
	tx = d.Owner.MustBegin()
	tx.MustExec("SELECT set_config('rport.tenant_id', '_system', true)")
	tx.MustExec("INSERT INTO user_groups (tenant_id, username, group_name) VALUES ('_system', 'op@example.com', 'Administrators')")
	require.NoError(t, tx.Commit())
	has, err = s.HasOperators(ctx)
	require.NoError(t, err)
	assert.True(t, has)

	// they go with their organization
	_, err = d.Owner.Exec("DELETE FROM tenants WHERE id = 'acme'")
	require.NoError(t, err)
	all, err = s.AllRequests(tenant.WithID(ctx, sf.SystemTenant), "")
	require.NoError(t, err)
	assert.Empty(t, all)
}

func TestFeatureOffNotifiesSubscribers(t *testing.T) {
	featurestest.OffNotifiesSubscribers(t, newStore)
}

func TestDeclineOnlyThatRequest(t *testing.T) { featurestest.DeclineOnlyThatRequest(t, newStore) }
