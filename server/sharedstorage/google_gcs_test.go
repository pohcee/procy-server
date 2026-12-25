package sharedstorage_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/server/sharedstorage"
	"github.com/pohcee/procy-server/share/storage/gcs"
	"github.com/pohcee/procy-server/share/storage/gcs/gcstest"
)

// TestGCSAdapter runs the Google of a server against the fake of share/storage: a key's token, a multi-rule
// downscoped token, soft-deleted objects and their restore.
func TestGCSAdapter(t *testing.T) {
	f := gcstest.New(t)
	f.UseForAuth(t)
	f.SetSoftDeleteDays(7)
	ctx := context.Background()
	g := sharedstorage.GCS{Endpoint: f.URL}

	src, exp, err := g.KeyToken(ctx, f.ServiceAccountKeyJSON())
	require.NoError(t, err)
	assert.NotEmpty(t, src)
	assert.True(t, exp.After(time.Now()))

	tok, _, err := g.Downscope(ctx, src, f.Bucket, []sharedstorage.Grant{{Prefix: "shared/", Write: false},
		{Prefix: "shared/reports/", Write: true}})
	require.NoError(t, err)
	rules, ok := f.Rules(tok)
	require.True(t, ok)
	assert.Equal(t, []gcs.Rule{{Prefix: "shared/", Write: false}, {Prefix: "shared/reports/", Write: true}}, rules)

	f.PutObject("shared/reports/q4.xlsx", []byte("data"), time.Now())
	_, obj, _ := f.Object("shared/reports/q4.xlsx")
	require.NoError(t, f.Client(t).Delete(ctx, "shared/reports/q4.xlsx", nil))
	list, err := g.ListDeleted(ctx, src, f.Bucket, "shared/")
	require.NoError(t, err)
	require.Len(t, list, 1)
	assert.Equal(t, "shared/reports/q4.xlsx", list[0].Name)
	assert.Equal(t, obj.Generation, list[0].Generation)
	assert.False(t, list[0].DeletedAt.IsZero())

	require.NoError(t, g.Restore(ctx, src, f.Bucket, list[0].Name, list[0].Generation))
	_, _, back := f.Object("shared/reports/q4.xlsx")
	assert.True(t, back)
	require.NoError(t, g.Restore(ctx, src, f.Bucket, list[0].Name, list[0].Generation), "again: restored already")
}
