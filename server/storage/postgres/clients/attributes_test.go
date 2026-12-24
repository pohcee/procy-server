package clients

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/server/repotest"
	"github.com/pohcee/procy-server/server/storage/postgres/pgtest"
	"github.com/pohcee/procy-server/share/models"
)

// SaveAttributes writes the tags and labels as given (also of an offline device) and leaves the rest as stored.
func TestSaveAttributesWritesOnlyTagsAndLabels(t *testing.T) {
	d := pgtest.New(t, repotest.TenantA)
	s := New(d.App, nil)
	a := repotest.Ctx(repotest.TenantA)
	at := time.Now().Add(-time.Hour).UTC().Truncate(time.Second)
	c := repotest.StoreClient("c1", &at) // offline
	c.Version = "2.0"
	c.AllowedUserGroups = []string{"ops"}
	c.Tags = []string{"reported"}
	require.NoError(t, s.Save(a, c))

	stale := repotest.StoreClient("c1", nil)
	stale.Version = "1.0-stale"
	stale.AllowedUserGroups = []string{"stale"}
	stale.Tags = []string{"ci"}
	stale.Labels = map[string]string{"site": "lab-1"}
	require.NoError(t, s.SaveAttributes(a, "c1", stale.GetAttributes()))

	got, err := s.Get(a, "c1", testLog)
	require.NoError(t, err)
	assert.Equal(t, []string{"ci"}, got.GetTags())
	assert.Equal(t, map[string]string{"site": "lab-1"}, got.GetLabels())
	assert.Equal(t, "2.0", got.GetVersion(), "the reported fields stay as stored")
	assert.Equal(t, []string{"ops"}, got.GetAllowedUserGroups(), "the ACL stays as stored")
	assert.False(t, got.IsConnected(), "the connection state stays as stored")

	require.NoError(t, s.Delete(a, "c1", testLog))
	assert.Error(t, s.SaveAttributes(a, "c1", stale.GetAttributes()), "a deleted client is not brought back")
}

// A save of what a client reported keeps the stored tags and labels: the server keeps them, and another node may have
// changed them since this node cached the client. A new client is saved with what it reported.
func TestSaveKeepingACLKeepsTheStoredTagsAndLabels(t *testing.T) {
	d := pgtest.New(t, repotest.TenantA)
	s := New(d.App, nil)
	a := repotest.Ctx(repotest.TenantA)
	c := repotest.StoreClient("c1", nil)
	c.Tags = []string{"reported"}
	c.Labels = map[string]string{"site": "reported"}
	require.NoError(t, s.SaveKeepingACL(a, c))
	got, err := s.Get(a, "c1", testLog)
	require.NoError(t, err)
	assert.Equal(t, []string{"reported"}, got.GetTags(), "a new client is saved with what it reported")

	other := repotest.StoreClient("c1", nil)
	other.Tags = []string{"ci"}
	other.Labels = map[string]string{"site": "lab-1"}
	require.NoError(t, s.SaveAttributes(a, "c1", other.GetAttributes()))

	c.Version = "3.0"
	require.NoError(t, s.SaveKeepingACL(a, c))
	got, err = s.Get(a, "c1", testLog)
	require.NoError(t, err)
	assert.Equal(t, []string{"ci"}, got.GetTags(), "the edit is not undone")
	assert.Equal(t, map[string]string{"site": "lab-1"}, got.GetLabels())
	assert.Equal(t, "3.0", got.GetVersion())
	assert.Equal(t, []string{"ci"}, c.GetTags(), "and the caller's copy takes them")
	assert.Equal(t, map[string]string{"site": "lab-1"}, c.GetLabels())

	// a stored client without tags keeps none
	none := repotest.StoreClient("c2", nil)
	require.NoError(t, s.Save(a, none))
	none.Tags = []string{"reported"}
	require.NoError(t, s.SaveKeepingACL(a, none))
	got, err = s.Get(a, "c2", testLog)
	require.NoError(t, err)
	assert.Empty(t, got.GetTags())
	assert.Nil(t, none.Tags)
}

// Tags and labels of a client only a device process reported are set by creating its clients row; the reported state
// still wins for everything else, and later reports don't change them.
func TestSaveAttributesOfReportedClient(t *testing.T) {
	d := pgtest.New(t, repotest.TenantA)
	ctx := repotest.Ctx(repotest.TenantA)
	_, err := d.Owner.Exec(`INSERT INTO client_state (tenant_id, client_id, client_auth_id, details, reported_at)
		VALUES ('a', 'dev', 'auth', '{"name":"reported","tags":["from-device"]}', now())`)
	require.NoError(t, err)
	s := New(d.App, nil)
	c, err := s.Get(ctx, "dev", testLog)
	require.NoError(t, err)
	require.NotNil(t, c)
	assert.Equal(t, []string{"from-device"}, c.GetTags())
	require.NoError(t, s.SaveAttributes(ctx, "dev", models.Attributes{Tags: []string{"ci"}}))

	got, err := s.Get(ctx, "dev", testLog)
	require.NoError(t, err)
	assert.Equal(t, []string{"ci"}, got.GetTags())
	assert.Equal(t, "reported", got.GetName())

	_, err = d.Owner.Exec(`UPDATE client_state SET details = '{"name":"again","tags":["from-device"]}'`)
	require.NoError(t, err)
	got, err = s.Get(ctx, "dev", testLog)
	require.NoError(t, err)
	assert.Equal(t, []string{"ci"}, got.GetTags(), "the clients row's tags win over the reported state")
	assert.Equal(t, "again", got.GetName())
}
