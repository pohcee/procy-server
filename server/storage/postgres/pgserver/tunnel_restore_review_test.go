package pgserver

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/jmoiron/sqlx"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/server/clients"
	"github.com/pohcee/procy-server/server/clients/clientdata"
	"github.com/pohcee/procy-server/server/clients/clienttunnel"
	"github.com/pohcee/procy-server/server/storage/postgres/device"
	"github.com/pohcee/procy-server/share/models"
	"github.com/pohcee/procy-server/share/tenant"
)

// REVIEW: a device moved to another organization takes the active tunnels of its reported state (opened by people of
// the source) along: a device process of the target reads them as the tunnels of its previous session (#96), so they
// open again in the target without anyone there asking.
func TestReviewMovedDeviceTakesItsActiveTunnelsAlong(t *testing.T) {
	d, h := moveFixture(t)
	addMovableClient(t, d, "a", "mv01", nil)
	now := time.Now().UTC().Truncate(time.Second)
	reported := &clientdata.Client{ID: "mv01", ClientAuthID: "mv01-auth", Name: "mv01", DisconnectedAt: &now,
		Tunnels: []*clienttunnel.Tunnel{{ID: "1", CreatedAt: now.Add(-time.Hour), Remote: models.Remote{Protocol: "tcp",
			LocalHost: "0.0.0.0", LocalPort: "20001", LocalPortRandom: true, RemoteHost: "127.0.0.1", RemotePort: "22", Owner: "alice"}}}}
	sc, err := clients.EncodeStoredClient(reported)
	require.NoError(t, err)
	inTenant(t, d, "a", func(tx *sqlx.Tx) error {
		_, err := tx.Exec(`INSERT INTO client_state (tenant_id, client_id, client_auth_id, disconnected_at, details, reported_at)
			VALUES ('a', 'mv01', 'mv01-auth', $1, $2::jsonb, now())`, now, sc.Details)
		return err
	})

	code, out := h.do(t, http.MethodPost, "/clients/mv01/move", h.loginTo(t, "alice", "a"), map[string]string{"organization": "b"})
	require.Equal(t, http.StatusOK, code, out["_raw"])

	got, err := (&device.Clients{DB: d.Device}).Get(tenant.WithID(context.Background(), "b"), "mv01", nil)
	require.NoError(t, err)
	require.NotNil(t, got)
	assert.Empty(t, got.GetTunnels(), "the source's active tunnels must not be the moved device's previous session in b")
}
