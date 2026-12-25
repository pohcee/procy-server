package billing

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/server/billing"
	"github.com/pohcee/procy-server/server/languages"
	pglanguages "github.com/pohcee/procy-server/server/storage/postgres/languages"
	"github.com/pohcee/procy-server/server/storage/postgres/remoteaccess"
	"github.com/pohcee/procy-server/share/tenant"
)

// The upkeep's notices go to each administrator in their language: one email per language, the organization's for
// those who chose none.
func TestUpkeepNoticesInEachAdministratorsLanguage(t *testing.T) {
	e := newEnv(t, "acme")
	e.up.Languages = &languages.Resolver{Preferences: remoteaccess.NewPreferences(e.d.App), Organizations: pglanguages.Store{DB: e.d.App}}
	ends := e.clock.Add(2 * 24 * time.Hour)
	_, err := e.op.SetPlan(ctx, op, "acme", "team")
	require.NoError(t, err)
	_, err = e.op.SetStatus(ctx, op, "acme", billing.StatusChange{Status: billing.StatusTrial, TrialEndsAt: &ends})
	require.NoError(t, err)
	e.startedAt(t, "acme", time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))
	for _, u := range []string{"ann@example.com", "bob@example.com", "cy@example.com"} {
		e.admin(t, "acme", u)
	}
	_, err = e.d.Owner.Exec(`INSERT INTO user_preferences (tenant_id, username, document) VALUES
		('acme', 'ann@example.com', '{"language":"ja"}'), ('acme', 'cy@example.com', '{"language":"auto"}')`)
	require.NoError(t, err)
	_, err = e.d.Owner.Exec(`INSERT INTO organization_languages (tenant_id, language) VALUES ('acme', 'es')`)
	require.NoError(t, err)

	require.NoError(t, e.up.Run(ctx))
	e.sent.mu.Lock()
	defer e.sent.mu.Unlock()
	assert.ElementsMatch(t, []note{
		{tenant.ID("acme"), []string{"ann@example.com"}, "トライアルは3日後に終了します"},
		{tenant.ID("acme"), []string{"bob@example.com", "cy@example.com"}, "Tu prueba termina en 3 días"},
	}, e.sent.list)
}
