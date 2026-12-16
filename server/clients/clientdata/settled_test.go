package clientdata

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	chshare "github.com/pohcee/procy-server/share"
)

func TestWaitSettled(t *testing.T) {
	ctx := context.Background()
	connect := func(existing *Client) *Client {
		return NewClientFromConnRequest(ctx, existing, "a", "c", &chshare.ConnectionRequest{}, "", "", nil, nil)
	}
	waited := func(c *Client) time.Duration {
		t0 := time.Now()
		require.NoError(t, c.WaitSettled(ctx))
		return time.Since(t0)
	}

	assert.Less(t, waited(&Client{}), settleTime/4, "a client that didn't just connect")

	c := connect(nil)
	time.AfterFunc(settleTime/5, c.SetAnswered)
	assert.GreaterOrEqual(t, waited(c), settleTime, "from the answer on")
	assert.Less(t, waited(c), settleTime/4, "settled")

	again := connect(c)
	short, cancel := context.WithTimeout(ctx, settleTime/10)
	defer cancel()
	require.ErrorIs(t, again.WaitSettled(short), context.DeadlineExceeded, "connected again, not answered")
	now := time.Now()
	again.DisconnectedAt = &now
	again.answeredAt = now.Add(-time.Hour)
	assert.Less(t, waited(again), settleTime/4, "gone before it was answered")
}
