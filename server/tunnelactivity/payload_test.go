package tunnelactivity

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestPayload(t *testing.T) {
	start := time.Date(2026, 11, 28, 10, 0, 0, 0, time.UTC)
	c := Connection{Key: "n:ab:1", TenantID: "org-a", NodeID: "n", ClientID: "c\x001", TunnelID: "1", Protocol: ProtocolTCP,
		Scheme: strings.Repeat("s", 60), LocalPort: 20005, Remote: "127.0.0.1:22", SourceIP: "203.0.113.7", SourcePort: 5,
		Status: StatusAllowed, StartedAt: start}
	b, err := c.Payload()
	require.NoError(t, err)
	var m map[string]any
	require.NoError(t, json.Unmarshal(b, &m))
	assert.Equal(t, "n:ab:1/open", m["key"])
	assert.Equal(t, "n:ab:1", m["conn_key"])
	assert.Equal(t, "org-a", m["tenant_id"])
	assert.Equal(t, "c1", m["client_id"])
	assert.Len(t, m["scheme"], 50)
	assert.Nil(t, m["ended_at"])
	assert.EqualValues(t, 1, m["attempts"])
	assert.Equal(t, "2026-11-28T10:00:00Z", m["started_at"])

	end := start.Add(time.Minute)
	c.EndedAt = &end
	assert.Equal(t, "n:ab:1/end", c.WriteKey())
	assert.Equal(t, "n:ab:1/end", c.Item().Key)
	assert.Equal(t, "é", clean("\xffé", 5))
}
