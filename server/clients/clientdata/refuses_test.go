package clientdata

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"

	chshare "github.com/pohcee/procy-server/share"
)

func TestRefusesFromConnRequest(t *testing.T) {
	ctx := context.Background()
	c := NewClientFromConnRequest(ctx, nil, "a", "c", &chshare.ConnectionRequest{Refuses: []string{chshare.RefusePeople, "unknown"}}, "", "", nil, nil)
	assert.Equal(t, []string{"people", "unknown"}, c.Refuses)
	assert.True(t, c.RefusesPeople())
	assert.False(t, c.RefusesServer())

	// an old client again: refuses nothing
	c = NewClientFromConnRequest(ctx, c, "a", "c", &chshare.ConnectionRequest{}, "", "", nil, nil)
	assert.Nil(t, c.Refuses)
	assert.False(t, c.RefusesPeople())
	assert.False(t, c.RefusesServer())
}
