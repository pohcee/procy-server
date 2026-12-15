package importer

import (
	"context"
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"github.com/jmoiron/sqlx"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	clientsmigration "github.com/pohcee/procy-server/db/migration/clients"
	"github.com/pohcee/procy-server/server/api/users"
	"github.com/pohcee/procy-server/server/clients"
	"github.com/pohcee/procy-server/server/repotest"
	"github.com/pohcee/procy-server/server/sshkeys"
	"github.com/pohcee/procy-server/server/storage/postgres/pgserver"
	"github.com/pohcee/procy-server/server/storage/postgres/pgtest"
	"github.com/pohcee/procy-server/server/storage/postgres/remoteaccess"
	pgusers "github.com/pohcee/procy-server/server/storage/postgres/users"
	"github.com/pohcee/procy-server/server/vault"
)

// fixedKey is a vault with one key.
type fixedKey []byte

func (k fixedKey) Encrypt(_ context.Context, plain []byte) (string, error) {
	return vault.EncryptValue(plain, k)
}
func (k fixedKey) Decrypt(_ context.Context, enc string) ([]byte, error) {
	return vault.DecryptValue(enc, k)
}
func (k fixedKey) IsLocked(context.Context) bool { return false }

// addSSHKey stores a new key of a user in clients.db, encrypted with the vault's passphrase.
func addSSHKey(t *testing.T, db *sqlx.DB, u *users.User, name, passphrase string) *sshkeys.Key {
	t.Helper()
	p, err := sshkeys.Prepare(t.Context(), u.Username, sshkeys.Input{Name: name, Login: "root", Generate: true, Passphrase: passphrase})
	require.NoError(t, err)
	store := sshkeys.NewSQLiteStore(db, testLog)
	if known, err := store.ForeignPassword(ctxDefault, u.Username); err != nil || known == "" {
		require.NoError(t, err)
		require.NoError(t, store.SetForeignPassword(ctxDefault, u.Username, sshkeys.OwnPasswordMark(u))) // they chose it
	}
	k, err := sshkeys.NewService(store, fixedKey(vault.PassphraseKey(vaultPass)), sshkeys.Events{}).Add(ctxDefault, u, p, sshkeys.Session{ID: 1, SignedInAt: time.Now().UnixMilli()}, func(context.Context) (*users.User, error) { return u, nil })
	require.NoError(t, err)
	return k
}

// Keys stay their owner's: they are usable after the import, but never by a user of the target who only has the same
// name.
func TestImportSSHKeys(t *testing.T) {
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
			d := newDataDir(t)
			writeVault(t, d)
			alice := &users.User{Username: "alice", Password: hash(t, "a")}
			bob := &users.User{Username: "bob", Password: hash(t, "b")}
			conf := filepath.Join(t.TempDir(), "rportd.conf")
			writeFile(t, filepath.Join(filepath.Dir(conf), "api-auth.json"), fmt.Sprintf(`[{"username": "alice", "password": %q, "groups": []}, {"username": "bob", "password": %q, "groups": []}]`,
				alice.Password, bob.Password))
			writeFile(t, conf, fmt.Sprintf("[server]\ndata_dir = %q\n[api]\nauth_file = \"api-auth.json\"\n", d.dir))
			// another person
			require.NoError(t, pgserver.AddUser(ctxDefault, pg.App, "default", "bob", "pass-pass-pass", nil))

			var plain, locked *sshkeys.Key
			var private []byte
			d.with("clients.db", clientsmigration.FS, func(db *sqlx.DB) {
				require.NoError(t, clients.NewSQLiteStore(db, nil).Save(ctxDefault, repotest.StoreClient("c1", nil)))
				s := sshkeys.NewService(sshkeys.NewSQLiteStore(db, testLog), fixedKey(vault.PassphraseKey(vaultPass)), sshkeys.Events{})
				plain, locked = addSSHKey(t, db, alice, "plain", ""), addSSHKey(t, db, alice, "locked", "long enough")
				addSSHKey(t, db, bob, "bob's", "")
				var err error
				private, err = s.PrivateKey(ctxDefault, "alice", plain.ID)
				require.NoError(t, err)
				at := sshkeys.Target{ClientID: "c1", Host: "127.0.0.1", Port: 22}
				require.NoError(t, s.SetLastLogin(ctxDefault, "alice", at, "deploy"))
				require.NoError(t, s.SetLastLogin(ctxDefault, "bob", at, "deploy"))
			})
			o := tc.opts
			o.From, o.FromConfig = d.dir, conf

			rep := run(t, pg, o)
			want(t, rep, entSSHKeys, 3, 2, 0, 1)
			want(t, rep, entSSHLogins, 2, 1, 0, 1)
			assert.True(t, hasWarning(rep, "user ssh keys: 1 of users that were not imported"), rep.Warnings)

			s := sshkeys.NewService(remoteaccess.NewSSHKeys(pg.App), fixedKey(tc.key), sshkeys.Events{})
			u, err := pgusers.New(pg.App).GetByUsername(ctxDefault, "alice")
			require.NoError(t, err)
			require.NoError(t, s.Check(ctxDefault, u))
			got, err := s.List(ctxDefault, "alice")
			require.NoError(t, err)
			sameJSON(t, []sshkeys.Key{*plain, *locked}, got)
			readable, err := s.PrivateKey(ctxDefault, "alice", plain.ID)
			require.NoError(t, err)
			assert.Equal(t, private, readable)
			login, err := s.LastLogin(ctxDefault, "alice", sshkeys.Target{ClientID: "c1", Host: "127.0.0.1", Port: 22})
			require.NoError(t, err)
			assert.Equal(t, "deploy", login)
			theirs, err := s.List(ctxDefault, "bob")
			require.NoError(t, err)
			assert.Empty(t, theirs)

			later, err := sshkeys.Prepare(t.Context(), "alice", sshkeys.Input{Name: "later", Generate: true})
			require.NoError(t, err)
			k, err := s.Add(ctxDefault, u, later, sshkeys.Session{ID: 1, SignedInAt: time.Now().UnixMilli()}, func(context.Context) (*users.User, error) { return u, nil })
			require.NoError(t, err)
			assert.Greater(t, k.ID, locked.ID)
			rep = run(t, pg, o)
			want(t, rep, entSSHKeys, 3, 0, 2, 1)
		})
	}
}

func TestImportSSHKeysNeedTheVault(t *testing.T) {
	pg := pgtest.New(t)
	d := newDataDir(t)
	d.with("clients.db", clientsmigration.FS, func(db *sqlx.DB) {
		require.NoError(t, sshkeys.NewSQLiteStore(db, testLog).Insert(ctxDefault, "alice", repotest.SSHKeyRecord("k", false)))
	})
	_, err := Run(context.Background(), pg.App, Options{From: d.dir})
	require.ErrorContains(t, err, "1 SSH keys of users")
}
