package tunnelactivity

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestProtocolDoor(t *testing.T) {
	assert.Equal(t, Protocol("door"), ProtocolDoor)
}
