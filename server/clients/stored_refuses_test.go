package clients

import (
	"os"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	chshare "github.com/pohcee/procy-server/share"
)

// A client stored before this release (0.30, and one of step 1) is read and stored back byte for byte: nothing is
// added for what it refuses.
func TestStoredClientWithoutRefuses(t *testing.T) {
	for _, f := range []string{"testdata/client_details_0.30.json", "testdata/client_details_step1.json"} {
		t.Run(f, func(t *testing.T) {
			b, err := os.ReadFile(f)
			require.NoError(t, err)
			c, err := DecodeStoredClient(StoredClient{ID: "client-1", ClientAuthID: "auth-1", Details: string(b)}, testLog)
			require.NoError(t, err)
			assert.Nil(t, c.Refuses)
			assert.False(t, c.RefusesServer())
			assert.False(t, c.RefusesPeople())

			s, err := EncodeStoredClient(c)
			require.NoError(t, err)
			assert.Equal(t, string(b), s.Details)
		})
	}
}

// What a client refuses is kept with it.
func TestStoredClientRefuses(t *testing.T) {
	c := New(t).ID("c1").Logger(testLog).Build()
	c.Refuses = []string{chshare.RefuseServer, "later"}
	s, err := EncodeStoredClient(c)
	require.NoError(t, err)
	assert.Contains(t, s.Details, `"refuses":["server","later"]`)
	got, err := DecodeStoredClient(s, testLog)
	require.NoError(t, err)
	assert.Equal(t, c.Refuses, got.Refuses)
	assert.True(t, got.RefusesServer())
	assert.False(t, got.RefusesPeople())
}
