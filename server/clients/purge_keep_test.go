package clients

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// keeperStore is a memStore that keeps the devices kept from the purge (PurgeKeeper).
type keeperStore struct {
	*memStore
	kept []string
}

func (s keeperStore) KeptIDs(context.Context) ([]string, error) { return s.kept, nil }

// A device that a tunnel between devices names stays, also when it is disconnected longer than
// keep_disconnected_clients: it is listed, found, counted and not purged (#41 M-c).
func TestDevicesOfDoorsAreNotObsolete(t *testing.T) {
	store := keeperStore{memStore: newMemStore(), kept: []string{"member"}}
	b := ctxFor(tenantB)
	store.put(t, tenantB, New(t).ID("member").DisconnectedDuration(2*hour).Logger(testLog).Build())
	store.put(t, tenantB, New(t).ID("other").DisconnectedDuration(2*hour).Logger(testLog).Build())
	repo := NewClientRepositoryWithDB(nil, &hour, KeepConnectionStateOnLoad(store), testLog)

	ids := func() []string {
		var out []string
		for _, c := range repo.GetAllClients(b) {
			out = append(out, c.GetID())
		}
		return out
	}
	assert.Equal(t, []string{"member"}, ids())
	got, err := repo.GetByID(b, "member")
	require.NoError(t, err)
	assert.NotNil(t, got)
	assert.Equal(t, 1, repo.Count(b), "it counts against the device limits")

	deleted, err := repo.DeleteObsolete(b)
	require.NoError(t, err)
	require.Len(t, deleted, 1)
	assert.Equal(t, "other", deleted[0].GetID())
	assert.Equal(t, []string{"member"}, ids())

	// once no door names it, it is obsolete again
	store.kept = nil
	repo.clientStore = KeepConnectionStateOnLoad(store)
	deleted, err = repo.DeleteObsolete(b)
	require.NoError(t, err)
	require.Len(t, deleted, 1)
	assert.Empty(t, ids())
}
