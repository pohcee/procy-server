package clients

import (
	"encoding/json"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/server/clients/clientdata"
)

// The payload is encoded after the client's lock is released, while a cache refresh may merge the user groups into
// the client: it must hold copies, not pointers into the client (go test -race).
func TestClientPayloadIsASnapshot(t *testing.T) {
	cached := &clientdata.Client{ID: "c1", Name: "one", AllowedUserGroups: []string{"a"}, Tags: []string{"t"},
		Labels: map[string]string{"k": "v"}, IPv4: []string{"192.0.2.1"}}
	stored := &clientdata.Client{AllowedUserGroups: []string{"a", "b"}, Tags: []string{"t"}, Labels: map[string]string{"k": "v"}}

	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		for i := 0; i < 200; i++ {
			mergeAdminFields(cached, stored)
		}
	}()
	for i := 0; i < 200; i++ {
		p := ConvertToClientPayload(clientdata.NewCalculatedClient(cached, []string{"g"}, clientdata.Connected), nil)
		_, err := json.Marshal(p)
		require.NoError(t, err)
	}
	wg.Wait()

	p := ConvertToClientPayload(clientdata.NewCalculatedClient(cached, nil, clientdata.Connected), nil)
	cached.GetLock().Lock()
	cached.AllowedUserGroups[0] = "changed"
	cached.Labels["k"] = "changed"
	cached.GetLock().Unlock()
	assert.Equal(t, []string{"a", "b"}, *p.AllowedUserGroups)
	assert.Equal(t, map[string]string{"k": "v"}, *p.Labels)
	assert.Equal(t, "c1", *p.ID)
}
