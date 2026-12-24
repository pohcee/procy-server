package languages

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/server/storage/postgres/pgtest"
	"github.com/pohcee/procy-server/share/i18n"
	"github.com/pohcee/procy-server/share/tenant"
)

func TestStore(t *testing.T) {
	d := pgtest.New(t, "acme", "beta")
	s := Store{DB: d.App}
	acme := tenant.WithID(context.Background(), "acme")
	beta := tenant.WithID(context.Background(), "beta")

	l, err := s.Get(acme)
	require.NoError(t, err)
	assert.Equal(t, i18n.Lang(""), l, "no row: none")

	require.NoError(t, s.Set(acme, i18n.German, "pat@acme.io"))
	l, err = s.Get(acme)
	require.NoError(t, err)
	assert.Equal(t, i18n.German, l)
	l, err = s.Get(beta)
	require.NoError(t, err)
	assert.Equal(t, i18n.Lang(""), l, "one organization's default is its own")

	require.NoError(t, s.Set(acme, i18n.Portuguese, "sam@acme.io"))
	var row struct {
		Language  string `db:"language"`
		UpdatedBy string `db:"updated_by"`
	}
	require.NoError(t, d.Owner.Get(&row, "SELECT language, updated_by FROM organization_languages WHERE tenant_id = 'acme'"))
	assert.Equal(t, "pt-BR", row.Language)
	assert.Equal(t, "sam@acme.io", row.UpdatedBy)

	// English is no row
	require.NoError(t, s.Set(acme, i18n.English, "sam@acme.io"))
	var n int
	require.NoError(t, d.Owner.Get(&n, "SELECT count(*) FROM organization_languages"))
	assert.Zero(t, n)
	require.NoError(t, s.Set(acme, i18n.Japanese, "sam@acme.io"))
	require.NoError(t, s.Set(acme, "", "sam@acme.io"))
	require.NoError(t, d.Owner.Get(&n, "SELECT count(*) FROM organization_languages"))
	assert.Zero(t, n)

	_, err = s.Get(context.Background())
	assert.ErrorIs(t, err, tenant.ErrMissing)

	// a language a later release stores reads as none here
	_, err = d.Owner.Exec("INSERT INTO organization_languages (tenant_id, language) VALUES ('beta', 'nl')")
	require.NoError(t, err)
	l, err = s.Get(beta)
	require.NoError(t, err)
	assert.Equal(t, i18n.Lang(""), l)

	// row-level security: the application sees its tenant's row only
	require.NoError(t, s.Set(acme, i18n.French, "x"))
	var all []string
	require.NoError(t, d.App.Select(&all, "SELECT tenant_id FROM organization_languages"))
	assert.Empty(t, all, "no tenant set: nothing")
	var forced bool
	require.NoError(t, d.Owner.Get(&forced, "SELECT relforcerowsecurity FROM pg_class WHERE relname = 'organization_languages'"))
	assert.True(t, forced)

	// and it goes with its organization
	_, err = d.Owner.Exec("DELETE FROM tenants WHERE id = 'acme'")
	require.NoError(t, err)
	require.NoError(t, d.Owner.Get(&n, "SELECT count(*) FROM organization_languages WHERE tenant_id = 'acme'"))
	assert.Zero(t, n)
}
