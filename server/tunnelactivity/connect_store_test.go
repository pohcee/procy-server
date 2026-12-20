package tunnelactivity

import (
	"context"
	"encoding/json"
	"net/url"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/share/tenant"
)

func TestSQLiteStorePersonAndEncryption(t *testing.T) {
	now := time.Now().UTC()
	s := newSQLiteStore(t, now.Add(-time.Hour))
	ctx := tenant.WithID(context.Background(), "default")
	base := Connection{TenantID: "default", ClientID: "c1", Scheme: "ssh", Remote: "127.0.0.1:22",
		SourceIP: "203.0.113.7", SourcePort: 1, Status: StatusAllowed, Attempts: 1, StartedAt: now.Add(-time.Minute)}
	person := base
	person.Key, person.Protocol, person.Username, person.Encryption = "person", ProtocolConnect, "jason", EncryptionDevice
	terminal := base
	terminal.Key, terminal.Protocol, terminal.Username, terminal.Encryption = "terminal", ProtocolProxy, "ann", EncryptionServer
	port := base
	port.Key, port.Protocol, port.TunnelID, port.LocalPort = "port", ProtocolTCP, "1", 20005
	require.NoError(t, s.Write(ctx, []Connection{person, terminal, port}))
	// a row written before the columns existed
	_, err := s.db.Exec(`INSERT INTO tunnel_connections (tenant_id, conn_key, client_id, protocol, source_ip, status,
		started_at) VALUES ('default', 'before', 'c1', 'tcp', '203.0.113.9', 'allowed', ?)`, nanos(now.Add(-2*time.Minute)))
	require.NoError(t, err)

	all, total, err := s.List(ctx, Filter{})
	require.NoError(t, err)
	assert.EqualValues(t, 4, total)
	by := map[string]Entry{}
	for _, e := range all {
		by[e.Key] = e
	}
	assert.Equal(t, "jason", by["person"].Username)
	assert.Equal(t, EncryptionDevice, by["person"].Encryption)
	assert.Equal(t, ProtocolConnect, by["person"].Protocol)
	assert.Equal(t, "ann", by["terminal"].Username)
	assert.Equal(t, EncryptionServer, by["terminal"].Encryption)
	for _, k := range []string{"port", "before"} {
		assert.Equal(t, "", by[k].Username, k)
		assert.Equal(t, "", by[k].Encryption, k)
	}

	got, total, err := s.List(ctx, Filter{Username: "jason"})
	require.NoError(t, err)
	assert.EqualValues(t, 1, total)
	require.Len(t, got, 1)
	assert.Equal(t, "person", got[0].Key)
}

func TestParseFilterUsername(t *testing.T) {
	f, err := ParseFilter(url.Values{"filter[username]": {"jason"}})
	require.NoError(t, err)
	assert.Equal(t, "jason", f.Username)
}

func TestRowHasPersonAndEncryption(t *testing.T) {
	r := RowOf(Entry{Connection: Connection{Key: "k", Username: "jason", Encryption: EncryptionDevice}})
	b, err := json.Marshal(r)
	require.NoError(t, err)
	var m map[string]any
	require.NoError(t, json.Unmarshal(b, &m))
	assert.Equal(t, "jason", m["username"])
	assert.Equal(t, "device", m["encryption"])

	// a public port's row has both, empty
	b, err = json.Marshal(RowOf(Entry{Connection: Connection{Key: "p"}}))
	require.NoError(t, err)
	m = nil
	require.NoError(t, json.Unmarshal(b, &m))
	assert.Equal(t, "", m["username"])
	assert.Equal(t, "", m["encryption"])
}

func TestPayloadPersonAndEncryption(t *testing.T) {
	c := Connection{Key: "k", TenantID: "org-a", ClientID: "c1", Protocol: ProtocolConnect, SourceIP: "203.0.113.7",
		Status: StatusAllowed, StartedAt: time.Now(), Username: "jason\x00", Encryption: EncryptionDevice}
	it := c.Item()
	assert.Equal(t, "jason", it.Username)
	assert.Equal(t, "device", it.Encryption)
	b, err := c.Payload()
	require.NoError(t, err)
	var m map[string]any
	require.NoError(t, json.Unmarshal(b, &m))
	assert.Equal(t, "jason", m["username"])
	assert.Equal(t, "device", m["encryption"])

	// a public port's payload leaves them out, as an older node's did
	c.Username, c.Encryption = "", ""
	b, err = c.Payload()
	require.NoError(t, err)
	m = nil
	require.NoError(t, json.Unmarshal(b, &m))
	assert.NotContains(t, m, "username")
	assert.NotContains(t, m, "encryption")
}
