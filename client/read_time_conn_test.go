package chclient

import (
	"net"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Bytes from the server are a sign of life: readTimeConn notes when they arrived.
func TestReadTimeConn(t *testing.T) {
	a, b := net.Pipe()
	defer a.Close()
	defer b.Close()
	c := &readTimeConn{Conn: a}
	assert.Equal(t, time.Unix(0, 0), c.lastRead())
	go func() { _, _ = b.Write([]byte("x")) }()
	before := time.Now()
	_, err := c.Read(make([]byte, 1))
	require.NoError(t, err)
	assert.False(t, c.lastRead().Before(before))
}
