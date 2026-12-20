package pgserver

import (
	"context"
	"testing"

	"github.com/jmoiron/sqlx"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/server/chconfig"
	"github.com/pohcee/procy-server/server/operator"
	"github.com/pohcee/procy-server/server/storage/postgres/pgtest"
)

func publicPortsMode(t *testing.T, db *sqlx.DB, id string) string {
	t.Helper()
	var m []string
	require.NoError(t, db.Select(&m, "SELECT mode FROM public_ports WHERE tenant_id = $1", id))
	if len(m) == 0 {
		return ""
	}
	return m[0]
}

// Every path that creates an organization gives it its public ports mode: [public_ports] new_organizations for a
// new organization (the operator API and signup, "rportd tenant add"), open for the importer's existing ones.
func TestNewOrganizationsPublicPorts(t *testing.T) {
	d := pgtest.New(t)
	ctx := context.Background()
	cfg := &chconfig.Config{API: chconfig.APIConfig{PasswordMinLength: 14},
		PublicPorts: chconfig.PublicPortsConfig{Max: "open", NewOrganizations: "off"}}
	o := NewOperator(d.App, cfg)
	_, err := o.Create(ctx, ops, operator.NewOrganization{ID: "acme"})
	require.NoError(t, err)
	assert.Equal(t, "off", publicPortsMode(t, d.Owner, "acme"))

	require.NoError(t, AddTenantWithPublicPorts(ctx, d.Owner, "cli", "", "list"))
	assert.Equal(t, "list", publicPortsMode(t, d.Owner, "cli"))

	added, err := EnsureTenant(ctx, d.Owner, "imported")
	require.NoError(t, err)
	require.True(t, added)
	assert.Equal(t, "open", publicPortsMode(t, d.Owner, "imported"))

	// the default until step 4
	cfg.PublicPorts = chconfig.PublicPortsConfig{}
	_, err = NewOperator(d.App, cfg).Create(ctx, ops, operator.NewOrganization{ID: "beta"})
	require.NoError(t, err)
	assert.Equal(t, "open", publicPortsMode(t, d.Owner, "beta"))
	assert.Equal(t, "open", publicPortsMode(t, d.Owner, "default"))
	assert.Equal(t, "", publicPortsMode(t, d.Owner, "_system"))
}

// Operators see each organization's setting, and what the server's max makes of it; they can't change it.
func TestOperatorSeesPublicPorts(t *testing.T) {
	d := pgtest.New(t)
	ctx := context.Background()
	cfg := &chconfig.Config{API: chconfig.APIConfig{PasswordMinLength: 14}, PublicPorts: chconfig.PublicPortsConfig{Max: "list", NewOrganizations: "off"}}
	o := NewOperator(d.App, cfg)
	_, err := o.Create(ctx, ops, operator.NewOrganization{ID: "acme"})
	require.NoError(t, err)
	_, err = o.Create(ctx, ops, operator.NewOrganization{ID: "beta"})
	require.NoError(t, err)
	_, err = d.Owner.Exec("UPDATE public_ports SET mode = 'open' WHERE tenant_id = 'beta'")
	require.NoError(t, err)

	org, err := o.Get(ctx, "acme")
	require.NoError(t, err)
	assert.Equal(t, &operator.PublicPorts{Mode: "off", Effective: "off"}, org.PublicPorts)
	org, err = o.Get(ctx, "beta")
	require.NoError(t, err)
	assert.Equal(t, &operator.PublicPorts{Mode: "open", Effective: "list"}, org.PublicPorts)

	list, err := o.List(ctx)
	require.NoError(t, err)
	got := map[string]operator.PublicPorts{}
	for _, org := range list {
		require.NotNil(t, org.PublicPorts, org.ID)
		got[org.ID] = *org.PublicPorts
	}
	assert.Equal(t, map[string]operator.PublicPorts{"default": {Mode: "open", Effective: "list"}, "acme": {Mode: "off", Effective: "off"},
		"beta": {Mode: "open", Effective: "list"}}, got)
}
