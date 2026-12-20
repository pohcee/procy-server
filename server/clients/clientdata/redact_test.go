package clientdata

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	chshare "github.com/pohcee/procy-server/share"
	"github.com/pohcee/procy-server/share/clientconfig"
)

// A device of any version reports its whole configuration, with its credential: the server keeps it without.
func TestConnRequestConfigurationIsRedacted(t *testing.T) {
	cfg := &clientconfig.Config{}
	cfg.Client.Auth = "dev-1:SECRETMARK"
	cfg.Client.AuthUser = "dev-1"
	cfg.Client.AuthPass = "SECRETMARK"
	req := &chshare.ConnectionRequest{ClientConfiguration: cfg}

	c := NewClientFromConnRequest(context.Background(), nil, "dev-1", "c1", req, "", "", nil, nil)
	b, err := json.Marshal(c.ClientConfiguration)
	require.NoError(t, err)
	assert.NotContains(t, string(b), "SECRETMARK")
	assert.Equal(t, "dev-1", c.ClientConfiguration.Client.AuthUser)
	assert.Equal(t, "SECRETMARK", req.ClientConfiguration.Client.AuthPass, "the request is not changed")
}
