package clientdata

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"

	chshare "github.com/pohcee/procy-server/share"
	"github.com/pohcee/procy-server/share/models"
)

// Tags and labels are kept by the server: a device that has a stored record keeps the stored ones whatever it reports
// at a connect; only a device seen for the first time takes what it reports.
func TestConnectKeepsTheStoredTagsAndLabels(t *testing.T) {
	ctx := context.Background()
	reported := &chshare.ConnectionRequest{Name: "web-01", Tags: []string{"reported"}, Labels: map[string]string{"site": "reported"}}

	c := NewClientFromConnRequest(ctx, nil, "a", "c", reported, "", "", nil, nil)
	assert.Equal(t, []string{"reported"}, c.GetTags(), "a new device takes the tags it reports")
	assert.Equal(t, map[string]string{"site": "reported"}, c.GetLabels())

	c.SetAttributes(models.Attributes{Tags: []string{"edited"}, Labels: map[string]string{"site": "edited"}})
	c = NewClientFromConnRequest(ctx, c, "a", "c", reported, "", "", nil, nil)
	assert.Equal(t, []string{"edited"}, c.GetTags(), "a known device keeps the stored tags")
	assert.Equal(t, map[string]string{"site": "edited"}, c.GetLabels())
	assert.Equal(t, "web-01", c.GetName(), "what else it reports is taken")
}

func TestConnectKeepsNoStoredTags(t *testing.T) {
	ctx := context.Background()
	c := NewClientFromConnRequest(ctx, nil, "a", "c", &chshare.ConnectionRequest{}, "", "", nil, nil)
	assert.Nil(t, c.Tags)
	assert.Nil(t, c.Labels)

	c = NewClientFromConnRequest(ctx, c, "a", "c", &chshare.ConnectionRequest{Tags: []string{"ci"}, Labels: map[string]string{"k": "v"}}, "", "", nil, nil)
	assert.Nil(t, c.Tags, "a stored record with no tags stays with none")
	assert.Nil(t, c.Labels)
}
