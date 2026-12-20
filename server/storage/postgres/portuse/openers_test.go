package portuse

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	pu "github.com/pohcee/procy-server/server/portuse"
	"github.com/pohcee/procy-server/server/storage/postgres/pgtest"
	"github.com/pohcee/procy-server/share/tenant"
)

func ingestOpeners(t *testing.T, d *pgtest.DB, items ...pu.OpenerItem) []string {
	t.Helper()
	batch := make([]json.RawMessage, 0, len(items))
	for _, it := range items {
		p, err := it.Payload()
		require.NoError(t, err)
		batch = append(batch, p)
	}
	b, err := json.Marshal(batch)
	require.NoError(t, err)
	var out []string
	require.NoError(t, d.Device.Select(&out, "SELECT out_status FROM ingest_port_openers($1::jsonb)", string(b)))
	return out
}

func TestOpeners(t *testing.T) {
	d := pgtest.New(t, "acme", "beta")
	now := time.Now().UTC().Truncate(time.Microsecond)
	st := ingestOpeners(t, d,
		pu.OpenerItem{Key: "o1", Tenant: "acme", Username: "backup-bot", ClientID: "c1", Port: 20123, Protocol: "tcp",
			OpenedBy: pu.OpenedByAPI, ACLClass: "no_list", Times: 1, LastOpenedAt: now.Add(-3 * 24 * time.Hour)},
		pu.OpenerItem{Key: "o2", Tenant: "acme", Username: "backup-bot", ClientID: "c1", Port: 20123, Protocol: "tcp",
			OpenedBy: pu.OpenedByAPI, ACLClass: "", Times: 2, LastOpenedAt: now.Add(-time.Hour)},
		pu.OpenerItem{Key: "o3", Tenant: "acme", ClientID: "c2", Port: 20200, Protocol: "udp", OpenedBy: pu.OpenedByDevice,
			ACLClass: "too_wide", Refused: "ERR_CODE_PUBLIC_PORTS_LIST_TOO_WIDE", Times: 1, LastOpenedAt: now.Add(-2 * time.Hour)},
		pu.OpenerItem{Key: "o4", Tenant: "beta", Username: "ida", ClientID: "b1", Port: 20300, Protocol: "tcp", Times: 1, LastOpenedAt: now},
		pu.OpenerItem{Key: "o1", Tenant: "acme", Username: "backup-bot", ClientID: "c1", Port: 20123, Protocol: "tcp", Times: 5, LastOpenedAt: now},
		pu.OpenerItem{Key: "o5", Tenant: "acme", Port: 20123, Protocol: "tcp", ACLClass: "wide", Times: 1, LastOpenedAt: now},
		pu.OpenerItem{Key: "o6", Tenant: "acme", Port: 20123, Protocol: "tcp", Times: 1, LastOpenedAt: now.Add(-100 * 24 * time.Hour)},
	)
	assert.Equal(t, []string{"applied", "applied", "applied", "applied", "duplicate"}, st[:5])
	assert.Contains(t, st[5], "rejected")
	assert.Contains(t, st[6], "rejected")

	r := New(d.App)
	got, err := r.Openers(tenant.WithID(context.Background(), "acme"), now.Add(-30*24*time.Hour))
	require.NoError(t, err)
	assert.Equal(t, []pu.Opener{
		{Username: "backup-bot", ClientID: "c1", Port: 20123, Protocol: "tcp", OpenedBy: pu.OpenedByAPI, Times: 3, LastOpenedAt: now.Add(-time.Hour)},
		{ClientID: "c2", Port: 20200, Protocol: "udp", OpenedBy: pu.OpenedByDevice, ACLClass: "too_wide",
			Refused: "ERR_CODE_PUBLIC_PORTS_LIST_TOO_WIDE", Times: 1, LastOpenedAt: now.Add(-2 * time.Hour)},
	}, got, "the tenant's own, added up, the latest open's class")

	got, err = r.Openers(tenant.WithID(context.Background(), "acme"), now.Add(-90*time.Minute))
	require.NoError(t, err)
	assert.Len(t, got, 1, "since")
	_, err = r.Openers(context.Background(), now)
	assert.ErrorIs(t, err, tenant.ErrMissing)
}
