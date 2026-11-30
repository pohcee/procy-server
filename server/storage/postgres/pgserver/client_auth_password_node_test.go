package pgserver

import (
	"context"
	"net/http"
	"testing"

	"github.com/jmoiron/sqlx"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/server/clientsauth"
	pgclientauth "github.com/pohcee/procy-server/server/storage/postgres/clientauth"
	"github.com/pohcee/procy-server/server/storage/postgres/device"
	"github.com/pohcee/procy-server/server/storage/postgres/pgtest"
	"github.com/pohcee/procy-server/share/tenant"
)

// clientAuthChecks reports whether password logs in the credential id of tenant tid, as an api node checks it
// (the tenant's store) and as a device process does (device_client_auth, on the device role).
func clientAuthChecks(t *testing.T, d *pgtest.DB, tid tenant.ID, id, password string) (api, dev bool) {
	t.Helper()
	ctx := tenant.WithID(context.Background(), tid)
	api, err := clientsauth.Verify(ctx, pgclientauth.New(d.App), id, []byte(password))
	require.NoError(t, err)
	dev, err = device.ClientAuth{DB: d.Device}.Verify(ctx, id, []byte(password))
	require.NoError(t, err)
	return api, dev
}

func storedClientAuthPassword(t *testing.T, d *pgtest.DB, tid tenant.ID, id string) string {
	t.Helper()
	var stored string
	inTenant(t, d, tid, func(tx *sqlx.Tx) error {
		return tx.Get(&stored, "SELECT password FROM clients_auth WHERE tenant_id = $1 AND id = $2", string(tid), id)
	})
	return stored
}

// An administrator gives an existing credential a new password: generated (empty body) or given; the response
// carries it once, it is stored as a hash, the new password logs in and the old one doesn't, and the audit log
// records the change without the password.
func TestNodeSetClientAuthPassword(t *testing.T) {
	d := pgtest.New(t)
	seedTenants(t, d)
	h := startNodeOn(t, d, nodeSettings{})
	alice := h.login(t, "alice")

	code, out := h.do(t, http.MethodPost, "/clients-auth", alice, map[string]any{"id": "dev-pw"})
	require.Equal(t, http.StatusCreated, code, out["_raw"])
	first, _ := out["data"].(map[string]any)["password"].(string)
	require.NotEmpty(t, first)

	// generated
	code, out = h.do(t, http.MethodPost, "/clients-auth/dev-pw/password", alice, nil)
	require.Equal(t, http.StatusOK, code, out["_raw"])
	data, _ := out["data"].(map[string]any)
	assert.Equal(t, "dev-pw", data["id"])
	second, _ := data["password"].(string)
	require.GreaterOrEqual(t, len(second), 20, out["_raw"])
	assert.NotEqual(t, first, second)

	api, dev := clientAuthChecks(t, d, "a", "dev-pw", second)
	assert.True(t, api && dev, "the new password logs in (api %v, device %v)", api, dev)
	api, dev = clientAuthChecks(t, d, "a", "dev-pw", first)
	assert.False(t, api || dev, "the old one doesn't (api %v, device %v)", api, dev)
	stored := storedClientAuthPassword(t, d, "a", "dev-pw")
	assert.True(t, clientsauth.IsHash(stored), "stored as a hash: %q", stored)
	assert.NotContains(t, stored, second)

	// given
	code, out = h.do(t, http.MethodPost, "/clients-auth/dev-pw/password", alice, map[string]string{"password": "a-chosen-device-password"})
	require.Equal(t, http.StatusOK, code, out["_raw"])
	assert.Equal(t, "a-chosen-device-password", out["data"].(map[string]any)["password"])
	api, dev = clientAuthChecks(t, d, "a", "dev-pw", "a-chosen-device-password")
	assert.True(t, api && dev)
	api, dev = clientAuthChecks(t, d, "a", "dev-pw", second)
	assert.False(t, api || dev)

	// the credential still has no password to show
	code, out = h.do(t, http.MethodGet, "/clients-auth/dev-pw", alice, nil)
	require.Equal(t, http.StatusOK, code, out["_raw"])
	assert.Empty(t, out["data"].(map[string]any)["password"])

	code, out = h.do(t, http.MethodPost, "/clients-auth/no-such-auth/password", alice, nil)
	assert.Equal(t, http.StatusNotFound, code, out["_raw"])
	code, out = h.do(t, http.MethodPost, "/clients-auth/dev-pw/password", alice, map[string]string{"password": "ab"})
	assert.Equal(t, http.StatusBadRequest, code, out["_raw"])

	var audits []struct {
		Affected string `db:"affected_id"`
		Request  string `db:"request"`
	}
	inTenant(t, d, "a", func(tx *sqlx.Tx) error {
		return tx.Select(&audits, `SELECT coalesce(affected_id, '') AS affected_id, coalesce(request, '') AS request
			FROM auditlog WHERE tenant_id = 'a' AND application = 'client.auth' AND action = 'update' ORDER BY id`)
	})
	require.Len(t, audits, 2, "one entry per change")
	for _, a := range audits {
		assert.Equal(t, "dev-pw", a.Affected)
		assert.NotContains(t, a.Request, second)
		assert.NotContains(t, a.Request, "a-chosen-device-password")
	}
}

// Another organization's administrator can't see or change a credential (404), and a member who isn't an
// administrator is refused.
func TestNodeSetClientAuthPasswordRefused(t *testing.T) {
	d := pgtest.New(t)
	seedTenants(t, d)
	require.NoError(t, AddUser(context.Background(), d.App, "a", "victor", testPassword, []string{"Viewers"}))
	h := startNodeOn(t, d, nodeSettings{})
	alice := h.login(t, "alice")
	code, out := h.do(t, http.MethodPost, "/clients-auth", alice, map[string]any{"id": "dev-a", "password": "a-device-password"})
	require.Equal(t, http.StatusCreated, code, out["_raw"])

	code, out = h.do(t, http.MethodPost, "/clients-auth/dev-a/password", h.login(t, "bob"), nil)
	assert.Equal(t, http.StatusNotFound, code, out["_raw"])

	code, out = h.do(t, http.MethodPost, "/clients-auth/dev-a/password", h.login(t, "victor"), nil)
	assert.Equal(t, http.StatusForbidden, code, out["_raw"])

	api, dev := clientAuthChecks(t, d, "a", "dev-a", "a-device-password")
	assert.True(t, api && dev, "the password is unchanged")
}
