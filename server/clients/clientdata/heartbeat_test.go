package clientdata

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// A ping may be handled after its connection ended. It must not bring the client back: its next connection would be
// refused as "already connected" until the status check finds out, minutes later.
func TestLateHeartbeatLeavesTheClientDisconnected(t *testing.T) {
	c := &Client{}
	c.SetDisconnectedNow()
	at := c.GetDisconnectedAt()

	now := time.Now()
	c.SetLastHeartbeatAt(&now)
	assert.False(t, c.IsConnected())
	c.SetHeartbeatNow()
	assert.False(t, c.IsConnected())
	require.Equal(t, at, c.GetDisconnectedAt(), "since when it is disconnected stays")
}
