package outbox

import (
	"context"
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// REVIEW: Latest on a tenant's backlog of client states, for a client with none (every device after a restart).
func TestReviewLatestOnABacklog(t *testing.T) {
	o, err := Open(filepath.Join(t.TempDir(), "o.db"), Options{})
	require.NoError(t, err)
	defer o.Close()
	ctx := context.Background()
	var items []Item
	for i := range 50000 {
		items = append(items, Item{Kind: KindClientState, Tenant: "t", Key: fmt.Sprint(i),
			Payload: []byte(fmt.Sprintf(`{"client_id":"c%d","details":"%0400d"}`, i%2000, i))})
	}
	require.NoError(t, o.AddAll(ctx, items))
	start := time.Now()
	for range 20 {
		it, err := o.LatestClientState(ctx, "t", "nope")
		require.NoError(t, err)
		require.Nil(t, it)
	}
	per := time.Since(start) / 20
	t.Logf("Latest, 50000 pending client states, no match: %s per call", per)
	require.Less(t, per, 50*time.Millisecond, "read through the index of client states")
}
