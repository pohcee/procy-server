package remoteaccess

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/server/drivelist"
	"github.com/pohcee/procy-server/server/repotest"
	"github.com/pohcee/procy-server/share/tenant"
)

func TestDrives(t *testing.T) {
	d := newDB(t)
	s := NewDrives(d.App)
	a, b := tenant.WithID(context.Background(), repotest.TenantA), tenant.WithID(context.Background(), repotest.TenantB)
	at := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	one := drivelist.Drive{ID: "one", ClientID: "c1", Share: "projects", StartedAt: at.Add(time.Second)}
	two := drivelist.Drive{ID: "two", ClientID: "c2", User: "alice", StartedAt: at}

	_, err := s.List(context.Background())
	assert.ErrorIs(t, err, tenant.ErrMissing)
	end, err := s.Report(a, []drivelist.Drive{one, two})
	require.NoError(t, err)
	assert.Empty(t, end)
	one.BytesRead = 99
	_, err = s.Report(a, []drivelist.Drive{one})
	require.NoError(t, err)
	list, err := s.List(a)
	require.NoError(t, err)
	assert.Equal(t, []drivelist.Drive{two, one}, list)

	// another organization neither sees nor ends them
	list, err = s.List(b)
	require.NoError(t, err)
	assert.Empty(t, list)
	require.NoError(t, s.RequestEnd(b, "one"))
	require.NoError(t, s.Remove(b, "two"))

	require.NoError(t, s.RequestEnd(a, "one"))
	list, err = s.List(a)
	require.NoError(t, err)
	assert.Equal(t, []drivelist.Drive{two}, list)
	end, err = s.Report(a, []drivelist.Drive{one, two})
	require.NoError(t, err)
	assert.Equal(t, []string{"one"}, end)
	require.NoError(t, s.Remove(a, "one"))

	d.Owner.MustExec("UPDATE client_drives SET seen_at = now() - interval '1 minute'")
	list, err = s.List(a)
	require.NoError(t, err)
	assert.Empty(t, list, "its process has died")
	d.Owner.MustExec("UPDATE client_drives SET seen_at = now() - interval '2 hours'")
	_, err = s.Report(a, nil)
	require.NoError(t, err)
	var left int
	require.NoError(t, d.Owner.Get(&left, "SELECT count(*) FROM client_drives"))
	assert.Zero(t, left)
}
