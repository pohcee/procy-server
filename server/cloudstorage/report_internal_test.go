package cloudstorage

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"github.com/pohcee/procy-server/share/logger"
	"github.com/pohcee/procy-server/share/storage"
	"github.com/pohcee/procy-server/share/tenant"
)

type nopRequests struct{}

func (nopRequests) RequestPush(context.Context, string, string) error { return nil }

// The relay forgets the devices it asked for long enough ago: its memory doesn't grow with every device ever seen.
func TestRelayForgetsOldAsks(t *testing.T) {
	r := &Relay{Requests: nopRequests{}, Log: logger.NewLogger("test", logger.LogOutput{}, logger.LogLevelError)}
	ctx := tenant.WithID(context.Background(), "t1")
	long := time.Now().Add(-2 * secretsEvery)
	r.asked = map[clientKey]time.Time{}
	for i := range 1000 {
		r.asked[clientKey{"t1", fmt.Sprint("old-", i)}] = long
	}
	r.pruned = long
	r.NeedSecrets(ctx, "c1", storage.NeedSecrets{Reason: "start"})
	r.mu.Lock()
	defer r.mu.Unlock()
	assert.Len(t, r.asked, 1, "only the device just asked for")
}
