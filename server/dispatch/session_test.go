package dispatch

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
)

// Until sessions are built (B3), a session is never opened: the caller falls back as for a node without them.
func TestOpenSessionNotBuiltYet(t *testing.T) {
	s, err := (&Local{}).OpenSession(context.Background(), "c", SessionRequest{
		StreamRequest: StreamRequest{Host: "127.0.0.1", Port: 22, Scheme: "ssh"},
		Username:      "u",
		PersonKey:     "SHA256:47DEQpj8HBSa+/TImW+5JCeuQeRkm5NMpJWZG3hSuFU",
	})
	assert.Nil(t, s)
	assert.ErrorIs(t, err, ErrStreamUnsupported)
}
