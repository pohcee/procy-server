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
