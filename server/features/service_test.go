package features_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	clientsmigration "github.com/pohcee/procy-server/db/migration/clients"
	"github.com/pohcee/procy-server/db/sqlite"
	"github.com/pohcee/procy-server/server/features"
	"github.com/pohcee/procy-server/server/features/featurestest"
)

func sqliteStore(t *testing.T) features.Store {
	db, err := sqlite.New(":memory:", clientsmigration.FS, sqlite.DataSourceOptions{})
	require.NoError(t, err)
	t.Cleanup(func() { db.Close() })
	return features.NewSQLiteStore(db)
}

func TestFeaturesStandaloneAllOn(t *testing.T) { featurestest.StandaloneAllOn(t, sqliteStore) }
func TestFeatureSetAndList(t *testing.T)       { featurestest.SetAndList(t, sqliteStore) }
func TestRequestLifecycle(t *testing.T)        { featurestest.RequestLifecycle(t, sqliteStore) }
func TestFeatureRequestEmailsOperators(t *testing.T) {
	featurestest.RequestEmailsOperators(t, sqliteStore)
}

func TestFeatureOffNotifiesSubscribers(t *testing.T) {
	featurestest.OffNotifiesSubscribers(t, sqliteStore)
}

func TestDeclineOnlyThatRequest(t *testing.T) { featurestest.DeclineOnlyThatRequest(t, sqliteStore) }
