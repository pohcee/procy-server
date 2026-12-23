package doors

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The channel data names a door, never an address, with the field names of PROTOCOL.md.
func TestWireNames(t *testing.T) {
	b, err := json.Marshal(EntryOpen{V: Version, DoorID: "d1", SourceIP: "192.0.2.31", SourcePort: 50000})
	require.NoError(t, err)
	assert.JSONEq(t, `{"v":1,"door_id":"d1","source_ip":"192.0.2.31","source_port":50000}`, string(b))

	b, err = json.Marshal(ExitOpen{V: Version, DoorID: "d1", EntryName: "warehouse-gateway", ConnectionID: "c1"})
	require.NoError(t, err)
	assert.JSONEq(t, `{"v":1,"door_id":"d1","entry_name":"warehouse-gateway","connection_id":"c1"}`, string(b))

	b, err = json.Marshal(PutReply{Doors: []Status{{ID: "d1", State: StateListening}}})
	require.NoError(t, err)
	assert.JSONEq(t, `{"doors":[{"id":"d1","state":"listening"}]}`, string(b))
}
