package importer

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"github.com/jmoiron/sqlx"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	clientsmigration "github.com/pohcee/procy-server/db/migration/clients"
	"github.com/pohcee/procy-server/server/clients"
	"github.com/pohcee/procy-server/server/credentials"
	"github.com/pohcee/procy-server/server/knownhosts"
	"github.com/pohcee/procy-server/server/preferences"
	"github.com/pohcee/procy-server/server/repotest"
	"github.com/pohcee/procy-server/server/storage/postgres/pgtest"
	"github.com/pohcee/procy-server/server/storage/postgres/remoteaccess"
	"github.com/pohcee/procy-server/server/vault"
)

const credentialSecret = `{"password":"pass-of-a-device"}`

// writeRemoteAccess stores devices with credentials, a known host and preferences of users. The
// credential with a password is encrypted with the source vault's passphrase.
func writeRemoteAccess(t *testing.T, d *dataDir, users ...string) (withPassword, usernameOnly *credentials.Record, host *knownhosts.Key) {
	t.Helper()
	at := time.Date(2026, 3, 4, 5, 6, 7, 0, time.UTC)
	enc, err := vault.EncryptValue([]byte(credentialSecret), vault.PassphraseKey(vaultPass))
	require.NoError(t, err)
	withPassword = &credentials.Record{
		Credential: credentials.Credential{ClientID: "c1", Type: credentials.TypeSSH, Username: "deploy", Label: "L", SecretKind: credentials.SecretPassword,
			RequiredGroup: "ops", Settings: credentials.Settings{Port: 2222}, CreatedAt: at, CreatedBy: "alice", UpdatedAt: at, UpdatedBy: "bob"},
		Secret: enc,
	}
	usernameOnly = &credentials.Record{Credential: credentials.Credential{ClientID: "c1", Type: credentials.TypeSSH, Username: "root",
		SecretKind: credentials.SecretNone, CreatedAt: at, UpdatedAt: at}}
	host = &knownhosts.Key{Algorithm: "ssh-ed25519", Fingerprint: "SHA256:x", PublicKey: []byte{0, 1, 0xff}, AddedBy: "alice", AddedAt: at}
	d.with("clients.db", clientsmigration.FS, func(db *sqlx.DB) {
		require.NoError(t, clients.NewSQLiteStore(db, nil).Save(ctxDefault, repotest.StoreClient("c1", &at)))
		creds := credentials.NewSQLiteStore(db, testLog)
		require.NoError(t, creds.Insert(ctxDefault, withPassword))
		require.NoError(t, creds.Insert(ctxDefault, usernameOnly))
		require.NoError(t, knownhosts.NewSQLiteStore(db, testLog).Put(ctxDefault, "c1", "127.0.0.1", 22, *host, ""))
		prefs := preferences.NewSQLiteStore(db, testLog)
		for _, user := range users {
			_, err := prefs.Merge(ctxDefault, user, json.RawMessage(`{"theme":"dark"}`))
			require.NoError(t, err)
		}
	})
	return withPassword, usernameOnly, host
}

// A password saved for a device is readable after the import: with the source passphrase in a passphrase target, with
// the target's key in a managed one.
func TestImportRemoteAccess(t *testing.T) {
	for _, tc := range []struct {
		name string
		opts Options
		key  []byte
	}{
		{"passphrase target", Options{}, vault.PassphraseKey(vaultPass)},
		{"managed target", Options{VaultKeys: testKeys, VaultPassphrase: vaultPass}, testKeys.key},
	} {
		t.Run(tc.name, func(t *testing.T) {
			pg := pgtest.New(t)
			pg.Owner.MustExec("INSERT INTO users (tenant_id, username) VALUES ('default', 'alice')")
			d := newDataDir(t)
			writeVault(t, d)
			withPassword, usernameOnly, host := writeRemoteAccess(t, d, "alice", "gone")
			o := tc.opts
			o.From = d.dir

			rep := run(t, pg, o)
			want(t, rep, entCredentials, 2, 2, 0, 0)
			want(t, rep, entKnownHosts, 1, 1, 0, 0)
			want(t, rep, entPreferences, 2, 1, 0, 1)

			creds := remoteaccess.NewCredentials(pg.App)
			got, err := creds.Get(ctxDefault, "c1", withPassword.ID)
			require.NoError(t, err)
			require.NotNil(t, got)
			sameJSON(t, withPassword.Credential, got.Credential)
			plain, err := vault.DecryptValue(got.Secret, tc.key)
			require.NoError(t, err)
			assert.JSONEq(t, credentialSecret, string(plain))
			got, err = creds.Get(ctxDefault, "c1", usernameOnly.ID)
			require.NoError(t, err)
			require.NotNil(t, got)
			sameJSON(t, usernameOnly.Credential, got.Credential)
			assert.Empty(t, got.Secret)

			gotHost, err := remoteaccess.NewKnownHosts(pg.App).Get(ctxDefault, "c1", "127.0.0.1", 22)
			require.NoError(t, err)
			require.NotNil(t, gotHost)
			assert.Equal(t, host.PublicKey, gotHost.PublicKey)
			doc, err := remoteaccess.NewPreferences(pg.App).Get(ctxDefault, "alice")
			require.NoError(t, err)
			assert.JSONEq(t, `{"theme":"dark"}`, string(doc))

			// a later one gets an id above the imported ones
			later := &credentials.Record{Credential: credentials.Credential{ClientID: "c1", Type: credentials.TypeRDP, SecretKind: credentials.SecretNone}}
			require.NoError(t, creds.Insert(ctxDefault, later))
			assert.Greater(t, later.ID, usernameOnly.ID)

			rep = run(t, pg, o)
			want(t, rep, entCredentials, 2, 0, 2, 0)
			want(t, rep, entKnownHosts, 1, 0, 1, 0)
			want(t, rep, entPreferences, 2, 0, 1, 1)
		})
	}
}

// Secrets of credentials need the vault they are encrypted with, also when it holds no values; a username needs none.
func TestImportCredentialsNeedTheVault(t *testing.T) {
	pg := pgtest.New(t)
	d := newDataDir(t)
	withPassword, _, _ := writeRemoteAccess(t, d)
	for _, o := range []Options{{}, {VaultKeys: testKeys, VaultPassphrase: vaultPass}} {
		o.From = d.dir
		_, err := Run(context.Background(), pg.App, o)
		require.ErrorContains(t, err, "not set up with a passphrase")
		assert.NotContains(t, err.Error(), withPassword.Secret)
	}

	writeVault(t, d)
	d.with("vault.sqlite.db", migrationsOf(fileVault), func(db *sqlx.DB) { db.MustExec(`DELETE FROM "values"`) })
	_, err := Run(context.Background(), pg.App, Options{From: d.dir, VaultKeys: testKeys})
	require.ErrorContains(t, err, "passphrase is needed")
	_, err = Run(context.Background(), pg.App, Options{From: d.dir, VaultKeys: testKeys, VaultPassphrase: "wrong"})
	require.ErrorContains(t, err, "does not match")

	// without a secret no vault is needed
	plain := newDataDir(t)
	plain.with("clients.db", clientsmigration.FS, func(db *sqlx.DB) {
		require.NoError(t, clients.NewSQLiteStore(db, nil).Save(ctxDefault, repotest.StoreClient("c9", nil)))
		require.NoError(t, credentials.NewSQLiteStore(db, testLog).Insert(ctxDefault, &credentials.Record{Credential: credentials.Credential{
			ClientID: "c9", Type: credentials.TypeSSH, Username: "root", SecretKind: credentials.SecretNone}}))
	})
	want(t, run(t, pg, Options{From: plain.dir, VaultKeys: testKeys}), entCredentials, 1, 1, 0, 0)
}

// Rows that don't fit the target are skipped with a warning, not written over what is there.
func TestImportCredentialsSkipped(t *testing.T) {
	pg := pgtest.New(t)
	d := newDataDir(t)
	writeVault(t, d)
	withPassword, _, _ := writeRemoteAccess(t, d)
	d.with("clients.db", clientsmigration.FS, func(db *sqlx.DB) {
		db.MustExec(`INSERT INTO client_credentials (client_id, type, username, secret_kind, created_at, created_by, updated_at, updated_by)
			VALUES ('gone', 'ssh', 'x', 'none', '2026-01-01T00:00:00Z', '', '2026-01-01T00:00:00Z', '')`)
	})
	pg.Owner.MustExec(`INSERT INTO clients (tenant_id, id, client_auth_id, details) VALUES ('default', 'other', 'x', '{}')`)
	pg.Owner.MustExec(fmt.Sprintf(`INSERT INTO client_credentials (tenant_id, id, client_id, type, username, secret_kind, created_at, created_by, updated_at, updated_by)
		VALUES ('default', %d, 'other', 'ssh', 'target', 'none', now(), '', now(), '')`, withPassword.ID))

	rep := run(t, pg, Options{From: d.dir})
	want(t, rep, entCredentials, 3, 1, 0, 2)
	got, err := remoteaccess.NewCredentials(pg.App).Get(ctxDefault, "other", withPassword.ID)
	require.NoError(t, err)
	require.NotNil(t, got)
	assert.Equal(t, "target", got.Username)
}
