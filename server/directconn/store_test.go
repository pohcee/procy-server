package directconn_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	clientsmigration "github.com/pohcee/procy-server/db/migration/clients"
	"github.com/pohcee/procy-server/db/sqlite"
	"github.com/pohcee/procy-server/server/directconn"
	"github.com/pohcee/procy-server/server/repotest"
)

const key = "11qYAYKxCrfVS_7TyWQHOg7hcvPapiMlrwIaaPcHURo"

func TestSQLiteStore(t *testing.T) {
	repotest.DirectConnections(t, func(t *testing.T) directconn.Store {
		db, err := sqlite.New(":memory:", clientsmigration.FS, sqlite.DataSourceOptions{})
		require.NoError(t, err)
		t.Cleanup(func() { db.Close() })
		return directconn.NewSQLiteStore(db)
	})
}

func TestNormalize(t *testing.T) {
	s, err := directconn.Normalize(directconn.Setting{Keys: []directconn.Key{{ID: " a ", Key: key}, {ID: "b", Key: key}},
		Origins: []string{"https://App.example.com/", "https://app.example.com:443", "http://localhost:3000"}})
	require.NoError(t, err)
	assert.Equal(t, "a", s.Keys[0].ID)
	assert.Equal(t, []string{"https://app.example.com", "http://localhost:3000"}, s.Origins)
	assert.True(t, s.Allows("https://app.example.com"))
	assert.False(t, s.Allows("https://app.example.com.evil.example"))
	assert.False(t, s.Allows("null"))
	assert.False(t, s.Allows(""))
	keys, err := s.Verifier()
	require.NoError(t, err)
	assert.Len(t, keys, 2)

	for _, k := range [][]directconn.Key{{{ID: "a", Key: "short"}}, {{Key: key}}, {{ID: "a", Key: key}, {ID: "a", Key: key}},
		make([]directconn.Key, 5)} {
		_, err := directconn.Normalize(directconn.Setting{Keys: k})
		assert.Error(t, err)
	}
	for _, o := range []string{"*", "https://*.example.com", "null", "app.example.com", "https://app.example.com/page", "ftp://a",
		"https://user@app.example.com", "https://app.example.com?x"} {
		_, err := directconn.Normalize(directconn.Setting{Origins: []string{o}})
		assert.Error(t, err, o)
	}
	_, err = directconn.Setting{}.Verifier()
	assert.Error(t, err, "without keys nobody is let in")
}
