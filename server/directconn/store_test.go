package directconn_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	clientsmigration "github.com/pohcee/procy-server/db/migration/clients"
	"github.com/pohcee/procy-server/db/sqlite"
	"github.com/pohcee/procy-server/server/clients"
	"github.com/pohcee/procy-server/server/directconn"
	"github.com/pohcee/procy-server/server/repotest"
	"github.com/pohcee/procy-server/share/direct/introduce"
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

func TestSQLiteDevices(t *testing.T) {
	repotest.DirectDevices(t, func(t *testing.T) (clients.ClientStore, directconn.Store) {
		db, err := sqlite.New(":memory:", clientsmigration.FS, sqlite.DataSourceOptions{})
		require.NoError(t, err)
		t.Cleanup(func() { db.Close() })
		return clients.NewSQLiteStore(db, nil), directconn.NewSQLiteStore(db)
	})
}

func TestDeviceValidate(t *testing.T) {
	ok := directconn.Device{Web: &directconn.Web{Name: " Uploads ", Target: " 127.0.0.1:8090 "}}
	require.NoError(t, ok.Validate())
	assert.Equal(t, "Uploads", ok.Web.Name)
	assert.Equal(t, "", ok.Target(), "it isn't enabled")
	ok.Web.Enabled = true
	assert.Equal(t, "127.0.0.1:8090", ok.Target())
	for _, d := range []directconn.Device{
		{Web: &directconn.Web{Target: "127.0.0.1:8090"}},
		{Web: &directconn.Web{Name: "a", Target: "192.168.1.5:80"}},
		{Web: &directconn.Web{Name: "a", Target: "127.0.0.1"}},
		{Web: &directconn.Web{Name: "a", Target: "127.0.0.1:80", ProgramGroup: "a\nb"}},
		{Forwarded: introduce.Forwarded{UDPPort: 70000}},
		{Forwarded: introduce.Forwarded{OutsidePort: 7000}},
	} {
		assert.Error(t, d.Validate(), "%+v", d)
	}
}

func TestNormalize(t *testing.T) {
	s, err := directconn.Normalize(directconn.Setting{Keys: []directconn.Key{{ID: " a ", Key: key}, {ID: "b", Key: key}},
		Origins: []string{"https://App.example.com/", "https://app.example.com:443", "http://localhost:3000"}})
	require.NoError(t, err)
	assert.Equal(t, "a", s.Keys[0].ID)
	assert.Equal(t, []string{"https://app.example.com", "http://localhost:3000"}, s.Origins)
	assert.Equal(t, "relay", s.ProcyPath)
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
	_, err = directconn.Normalize(directconn.Setting{ProcyPath: "fast"})
	assert.Error(t, err)
	_, err = directconn.Setting{}.Verifier()
	assert.Error(t, err, "without keys nobody is let in")
}
