package chserver

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/server/chconfig"
	"github.com/pohcee/procy-server/server/publicports"
)

// A standalone server gives its organization a public ports mode: new_organizations for a clients.db it created,
// open for one that existed (an update keeps today's behaviour); a row stays as it is.
func TestSQLitePublicPortsOfTheDefaultOrganization(t *testing.T) {
	modeAfterStart := func(t *testing.T, config *chconfig.Config) publicports.Mode {
		t.Helper()
		repos, st, err := openSQLiteRepositories(storageTestCtx(), config, nil, false, testLog)
		require.NoError(t, err)
		defer func() { assert.NoError(t, st.closeAll()) }()
		require.NotNil(t, repos.PublicPorts)
		s, found, err := repos.PublicPorts.Get(storageTestCtx())
		require.NoError(t, err)
		require.True(t, found)
		return s.Mode
	}

	fresh := storageTestConfig(t)
	fresh.PublicPorts = chconfig.PublicPortsConfig{Max: "open", NewOrganizations: "off"}
	assert.Equal(t, publicports.Off, modeAfterStart(t, fresh), "a new server")
	fresh.PublicPorts.NewOrganizations = "list"
	assert.Equal(t, publicports.Off, modeAfterStart(t, fresh), "kept at the next start")

	existing := storageTestConfig(t)
	require.NoError(t, MigrateSQLite(existing, testLog)) // clients.db of an earlier start (or "rportd migrate")
	existing.PublicPorts = chconfig.PublicPortsConfig{Max: "open", NewOrganizations: "off"}
	assert.Equal(t, publicports.Open, modeAfterStart(t, existing), "an updated server keeps open")

	def := storageTestConfig(t)
	assert.Equal(t, publicports.Open, modeAfterStart(t, def), "the default until step 4")
}
