package accessrequests

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	ar "github.com/pohcee/procy-server/server/accessrequests"
	"github.com/pohcee/procy-server/server/repotest"
	"github.com/pohcee/procy-server/server/storage/postgres"
	"github.com/pohcee/procy-server/server/storage/postgres/pgtest"
)

// A device process reads which groups need approval, of its tenant only, through device_access_policies.
func TestDevicePolicies(t *testing.T) {
	d := pgtest.New(t, repotest.TenantA, repotest.TenantB)
	s := New(d.App)
	a, b := repotest.Ctx(repotest.TenantA), repotest.Ctx(repotest.TenantB)
	_, err := s.SetPolicy(a, ar.Policy{GroupID: "site", ApproverGroup: "ops", MaxMinutes: 60, UpdatedBy: "admin"})
	require.NoError(t, err)

	dev := &DevicePolicies{DB: d.Device}
	list, err := dev.Policies(a)
	require.NoError(t, err)
	assert.Equal(t, []ar.Policy{{GroupID: "site"}}, list)
	list, err = dev.Policies(b)
	require.NoError(t, err)
	assert.Empty(t, list, "another tenant's")
	_, err = dev.Policies(context.Background())
	assert.Error(t, err, "no tenant")

	// the device role reads no table
	var n int
	assert.Error(t, d.Device.Get(&n, "SELECT count(*) FROM access_request_policies"))
	assert.NoError(t, postgres.CheckDeviceRole(context.Background(), d.Device))

	ungranted, err := s.DevicesUngranted(context.Background())
	require.NoError(t, err)
	assert.False(t, ungranted)

	// before the grant (a role granted by an earlier release): none found, and the API is told
	_, err = d.Owner.Exec("REVOKE EXECUTE ON FUNCTION device_access_policies(text) FROM " + pgtest.DeviceRole)
	require.NoError(t, err)
	list, err = dev.Policies(a)
	require.NoError(t, err)
	assert.Empty(t, list)
	ungranted, err = s.DevicesUngranted(context.Background())
	require.NoError(t, err)
	assert.True(t, ungranted)
	assert.NoError(t, postgres.CheckDeviceRole(context.Background(), d.Device), "not required")
}

// A device process records, through device_access_gating, which groups that need approval a device matches; it may add
// memberships, of its tenant's policies only, and never end one. The API process sees them.
func TestDeviceGating(t *testing.T) {
	d := pgtest.New(t, repotest.TenantA, repotest.TenantB)
	s := New(d.App)
	a, b := repotest.Ctx(repotest.TenantA), repotest.Ctx(repotest.TenantB)
	for _, ctx := range []context.Context{a, b} {
		_, err := s.SetPolicy(ctx, ar.Policy{GroupID: "site", MaxMinutes: 60, UpdatedBy: "admin"})
		require.NoError(t, err)
	}
	dev := &DevicePolicies{DB: d.Device}

	g, err := dev.DeviceGating(a, "c1", []string{"site", "office"})
	require.NoError(t, err)
	assert.Equal(t, []ar.Policy{{GroupID: "site"}}, g.Policies)
	assert.Equal(t, map[string][]string{"c1": {"site"}}, g.Held, "office has no policy")

	// what it reports later matches no group: still held, on any node
	g, err = dev.DeviceGating(a, "c1", nil)
	require.NoError(t, err)
	assert.Equal(t, []string{"site"}, g.Held["c1"])
	api, err := s.Gating(a, []string{"c1"})
	require.NoError(t, err)
	assert.Equal(t, []string{"site"}, api.Held["c1"])
	members, err := s.Members(b)
	require.NoError(t, err)
	assert.Empty(t, members, "not in another tenant")

	// a new client ID with the member's credential, through the device role too
	for _, c := range [][2]string{{"c1", "box"}, {"c1-new", "box"}} {
		_, err = d.Owner.Exec(`UPDATE clients SET client_auth_id = $3 WHERE tenant_id = $1 AND id = $2`, string(repotest.TenantA), c[0], c[1])
		require.NoError(t, err)
		_, err = d.Owner.Exec(`INSERT INTO clients (tenant_id, id, client_auth_id, details) VALUES ($1, $2, $3, '{}') ON CONFLICT DO NOTHING`,
			string(repotest.TenantA), c[0], c[1])
		require.NoError(t, err)
	}
	_, err = d.Owner.Exec(`UPDATE access_request_members SET client_auth_id = 'box' WHERE client_id = 'c1'`)
	require.NoError(t, err)
	g, err = dev.DeviceGating(a, "c1-new", nil)
	require.NoError(t, err)
	assert.Equal(t, []string{"site"}, g.Held["c1-new"], "held by the credential")

	// the device role reads and writes no table itself
	_, err = d.Device.Exec("DELETE FROM access_request_members")
	assert.Error(t, err)
	_, err = d.Device.Exec("INSERT INTO access_request_members (tenant_id, group_id, client_id) VALUES ('x', 'site', 'c2')")
	assert.Error(t, err)

	// a released device that reports a match again is a member again
	found, err := s.ReleaseMember(a, "c1", "site")
	require.NoError(t, err)
	assert.True(t, found)
	g, err = dev.DeviceGating(a, "c1", nil)
	require.NoError(t, err)
	assert.Empty(t, g.Held["c1"])

	// before the grant: no memberships recorded, the policies still read
	_, err = d.Owner.Exec("REVOKE EXECUTE ON FUNCTION device_access_gating(text, text, text[]) FROM " + pgtest.DeviceRole)
	require.NoError(t, err)
	g, err = dev.DeviceGating(a, "c3", []string{"site"})
	require.NoError(t, err)
	assert.Equal(t, []ar.Policy{{GroupID: "site"}}, g.Policies)
	assert.Empty(t, g.Held)
	ungranted, err := s.DevicesUngranted(context.Background())
	require.NoError(t, err)
	assert.True(t, ungranted)
}
