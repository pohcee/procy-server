package credentials_test

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/binary"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jmoiron/sqlx"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/ssh"

	vaultsmigration "github.com/pohcee/procy-server/db/migration/vaults"
	"github.com/pohcee/procy-server/db/sqlite"
	errors2 "github.com/pohcee/procy-server/server/api/errors"
	"github.com/pohcee/procy-server/server/clients"
	"github.com/pohcee/procy-server/server/credentials"
	"github.com/pohcee/procy-server/server/repotest"
	"github.com/pohcee/procy-server/server/vault"
	"github.com/pohcee/procy-server/share/tenant"
)

type user struct {
	name   string
	groups []string
}

func (u user) GetUsername() string { return u.name }
func (u user) GetGroups() []string { return u.groups }

var (
	alice = user{"alice", []string{"admins", "ops"}}
	bob   = user{"bob", []string{"dev"}}
	ctxA  = repotest.Ctx(repotest.TenantA)
)

const (
	vaultPass = "vault-pass"
	secretPW  = "correct horse battery"
)

// fixture is a service on real databases, with devices c1 to c5 in tenant A. The vault was never set up.
type fixture struct {
	*credentials.Service
	t     *testing.T
	db    *sqlx.DB
	store credentials.Store
	vault *vault.Manager
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	db := openClientsDB(t)
	cs := clients.NewSQLiteStore(db, nil)
	for _, id := range []string{"c1", "c2", "c3", "c4", "c5"} {
		require.NoError(t, cs.Save(ctxA, repotest.StoreClient(id, nil)))
	}
	factory := vault.NewStatefulDbProviderFactory(func() (vault.DbProvider, error) {
		vdb, err := sqlite.New(filepath.Join(t.TempDir(), "vault.sqlite.db"), vaultsmigration.FS, sqlite.DataSourceOptions{})
		if err != nil {
			return nil, err
		}
		return vault.NewSqliteProvider(vdb, testLog), nil
	}, &vault.NotInitDbProvider{})
	m := vault.NewManager(factory, &vault.Aes256PassManager{}, testLog)
	t.Cleanup(func() { _ = m.Close() })
	store := credentials.NewSQLiteStore(db, testLog)
	return &fixture{Service: credentials.NewService(store, m), t: t, db: db, store: store, vault: m}
}

// unlocked is newFixture with the vault set up and unlocked.
func unlocked(t *testing.T) *fixture {
	t.Helper()
	f := newFixture(t)
	require.NoError(t, f.vault.Init(ctxA, vaultPass))
	return f
}

func (f *fixture) create(clientID string, in credentials.Input) *credentials.Credential {
	f.t.Helper()
	c, err := f.Create(ctxA, clientID, in, alice)
	require.NoError(f.t, err)
	return c
}

func (f *fixture) legacy(clientID, key, value, group string) {
	f.t.Helper()
	_, err := f.vault.Store(ctxA, 0, &vault.InputValue{ClientID: clientID, Key: key, Value: value, RequiredGroup: group, Type: vault.SecretType}, user{"setup", []string{group}})
	require.NoError(f.t, err)
}

func sshUser(name string) credentials.Input {
	return credentials.Input{Type: credentials.TypeSSH, Username: name}
}

func sshPassword(name, pw string) credentials.Input {
	return credentials.Input{Type: credentials.TypeSSH, Username: name, SecretKind: credentials.SecretPassword, Password: pw}
}

func sshKey(name, key, passphrase string) credentials.Input {
	return credentials.Input{Type: credentials.TypeSSH, Username: name, SecretKind: credentials.SecretPrivateKey, PrivateKey: key, Passphrase: passphrase}
}

// newKey returns a new private key, encrypted unless passphrase is empty, and its fingerprint.
func newKey(t *testing.T, passphrase string) (key, fingerprint string) {
	t.Helper()
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	var block *pem.Block
	if passphrase == "" {
		block, err = ssh.MarshalPrivateKey(priv, "")
	} else {
		block, err = ssh.MarshalPrivateKeyWithPassphrase(priv, "", []byte(passphrase))
	}
	require.NoError(t, err)
	sshPub, err := ssh.NewPublicKey(pub)
	require.NoError(t, err)
	return string(pem.EncodeToMemory(block)), ssh.FingerprintSHA256(sshPub)
}

func requireStatus(t *testing.T, err error, status int, contains string) {
	t.Helper()
	require.Error(t, err)
	var ae errors2.APIError
	require.ErrorAs(t, err, &ae)
	require.Equal(t, status, ae.HTTPStatus, err.Error())
	require.Contains(t, err.Error(), contains)
}

func usernames(creds []credentials.Credential) []string {
	out := []string{}
	for _, c := range creds {
		n := c.Username
		if c.Default {
			n += "*"
		}
		out = append(out, n)
	}
	return out
}

func TestUsernameOnlyNeedsNoVault(t *testing.T) {
	for name, setup := range map[string]func(t *testing.T) *fixture{
		"never set up": newFixture,
		"locked": func(t *testing.T) *fixture {
			f := unlocked(t)
			require.NoError(t, f.vault.Lock(ctxA))
			return f
		},
	} {
		t.Run(name, func(t *testing.T) {
			f := setup(t)
			c := f.create("c1", sshUser("  ubuntu "))
			assert.Equal(t, "ubuntu", c.Username)
			assert.Equal(t, credentials.SecretNone, c.SecretKind)
			assert.True(t, c.Default)
			assert.Equal(t, "alice", c.CreatedBy)
			assert.False(t, c.CreatedAt.IsZero())

			got, secret, err := f.Use(ctxA, "c1", c.ID, bob)
			require.NoError(t, err)
			assert.Equal(t, "ubuntu", got.Username)
			assert.Equal(t, &credentials.Secret{}, secret)
			in := sshUser("root")
			in.Label = "L"
			c, err = f.Update(ctxA, "c1", c.ID, in, alice)
			require.NoError(t, err)
			assert.Equal(t, "root", c.Username)
			username, source, err := f.SSHUsername(ctxA, "c1", bob)
			require.NoError(t, err)
			assert.Equal(t, []string{"root", "credential"}, []string{username, source})
			_, err = f.Reveal(ctxA, "c1", c.ID, alice)
			requireStatus(t, err, http.StatusBadRequest, "no password")

			// a password does
			_, err = f.Create(ctxA, "c1", sshPassword("x", secretPW), alice)
			assert.Equal(t, vault.ErrLocked, err)
			_, err = f.Update(ctxA, "c1", c.ID, sshPassword("x", secretPW), alice)
			assert.Equal(t, vault.ErrLocked, err)
			all, err := f.List(ctxA, "c1", alice)
			require.NoError(t, err)
			assert.Equal(t, []string{"root*"}, usernames(all), "nothing was changed")
			_, err = f.Delete(ctxA, "c1", c.ID, alice)
			require.NoError(t, err)
		})
	}
}

func TestPassword(t *testing.T) {
	f := unlocked(t)
	c := f.create("c1", sshPassword("deploy", secretPW))
	assert.Equal(t, credentials.SecretPassword, c.SecretKind)

	var stored string
	require.NoError(t, f.db.Get(&stored, "SELECT secret FROM client_credentials WHERE id = ?", c.ID))
	assert.NotEmpty(t, stored)
	assert.NotContains(t, stored, secretPW)

	pw, err := f.Reveal(ctxA, "c1", c.ID, alice)
	require.NoError(t, err)
	assert.Equal(t, secretPW, pw)
	_, secret, err := f.Use(ctxA, "c1", c.ID, bob)
	require.NoError(t, err)
	assert.Equal(t, secretPW, secret.Password)
	assert.Nil(t, secret.PrivateKey)

	// locked: it can be listed and its settings changed, but not used or shown
	require.NoError(t, f.vault.Lock(ctxA))
	all, err := f.List(ctxA, "c1", bob)
	require.NoError(t, err)
	assert.Len(t, all, 1)
	in := sshUser("deploy2")
	in.Settings.Port = 2222
	c2, err := f.Update(ctxA, "c1", c.ID, in, alice)
	require.NoError(t, err)
	assert.Equal(t, credentials.SecretPassword, c2.SecretKind)
	_, _, err = f.Use(ctxA, "c1", c.ID, alice)
	assert.Equal(t, vault.ErrLocked, err)
	_, err = f.Reveal(ctxA, "c1", c.ID, alice)
	assert.Equal(t, vault.ErrLocked, err)

	require.NoError(t, f.vault.UnLock(ctxA, vaultPass))
	got, secret, err := f.Use(ctxA, "c1", c.ID, alice)
	require.NoError(t, err)
	assert.Equal(t, "deploy2", got.Username)
	assert.Equal(t, secretPW, secret.Password, "kept")

	// replaced, and taken away
	_, err = f.Update(ctxA, "c1", c.ID, sshPassword("deploy", "other"), alice)
	require.NoError(t, err)
	pw, err = f.Reveal(ctxA, "c1", c.ID, alice)
	require.NoError(t, err)
	assert.Equal(t, "other", pw)
	none := sshUser("deploy")
	none.SecretKind = credentials.SecretNone
	c2, err = f.Update(ctxA, "c1", c.ID, none, alice)
	require.NoError(t, err)
	assert.Equal(t, credentials.SecretNone, c2.SecretKind)
	require.NoError(t, f.db.Get(&stored, "SELECT secret FROM client_credentials WHERE id = ?", c.ID))
	assert.Empty(t, stored)
}

func TestPrivateKey(t *testing.T) {
	f := unlocked(t)
	plain, plainFP := newKey(t, "")
	encrypted, encryptedFP := newKey(t, "open sesame")

	// as pasted from Windows, without the last line break, and with a passphrase it doesn't need
	c := f.create("c1", sshKey("deploy", "\r\n"+strings.TrimSpace(strings.ReplaceAll(plain, "\n", "\r\n")), "unneeded"))
	assert.Equal(t, credentials.SecretPrivateKey, c.SecretKind)
	assert.Equal(t, plainFP, c.Fingerprint)
	assert.False(t, c.HasPassphrase)
	_, secret, err := f.Use(ctxA, "c1", c.ID, bob)
	require.NoError(t, err)
	assert.Equal(t, plain, string(secret.PrivateKey))
	assert.Empty(t, secret.Passphrase)
	_, err = ssh.ParsePrivateKey(secret.PrivateKey)
	require.NoError(t, err)
	_, err = f.Reveal(ctxA, "c1", c.ID, alice)
	requireStatus(t, err, http.StatusBadRequest, "not shown")

	c, err = f.Update(ctxA, "c1", c.ID, sshKey("deploy", encrypted, "open sesame"), alice)
	require.NoError(t, err)
	assert.Equal(t, encryptedFP, c.Fingerprint)
	assert.True(t, c.HasPassphrase)
	_, secret, err = f.Use(ctxA, "c1", c.ID, bob)
	require.NoError(t, err)
	_, err = ssh.ParsePrivateKeyWithPassphrase(secret.PrivateKey, []byte(secret.Passphrase))
	require.NoError(t, err)

	// a password instead: nothing of the key is left
	c, err = f.Update(ctxA, "c1", c.ID, sshPassword("deploy", secretPW), alice)
	require.NoError(t, err)
	assert.Empty(t, c.Fingerprint)
	assert.False(t, c.HasPassphrase)
	_, secret, err = f.Use(ctxA, "c1", c.ID, bob)
	require.NoError(t, err)
	assert.Equal(t, &credentials.Secret{Password: secretPW}, secret)
}

// Old devices have small RSA keys: what is too weak for a personal key is still fine here.
func TestSmallRSAKey(t *testing.T) {
	f := unlocked(t)
	key, err := rsa.GenerateKey(rand.Reader, 1024) //nolint:gosec // see above
	require.NoError(t, err)
	text := string(pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(key)}))
	c := f.create("c1", sshKey("deploy", text, ""))
	_, secret, err := f.Use(ctxA, "c1", c.ID, bob)
	require.NoError(t, err)
	assert.Equal(t, text, string(secret.PrivateKey))
}

// manyRounds rewrites the number of KDF rounds of an encrypted OpenSSH key.
func manyRounds(t *testing.T, key string) string {
	t.Helper()
	block, _ := pem.Decode([]byte(key))
	require.NotNil(t, block)
	// "bcrypt", the length of the options, the length of the salt (16), the salt, the rounds
	i := strings.Index(string(block.Bytes), "bcrypt") + 6 + 4 + 4 + 16
	require.LessOrEqual(t, binary.BigEndian.Uint32(block.Bytes[i:]), uint32(256))
	binary.BigEndian.PutUint32(block.Bytes[i:], 1_000_000)
	return string(pem.EncodeToMemory(block))
}

// A key that can't sign in is refused when it is saved, with a hint and without repeating any of it. No vault is
// needed to find out.
func TestUnusableKeys(t *testing.T) {
	f := newFixture(t)
	encrypted, _ := newKey(t, "open sesame")
	plain, _ := newKey(t, "")
	c := f.create("c1", sshUser("deploy"))
	const marker = "AAAAmarkerAAAA"
	for _, tc := range []struct{ name, key, passphrase, want string }{
		{"garbage", marker, "", "can't be read"},
		{"garbage in PEM", "-----BEGIN OPENSSH PRIVATE KEY-----\n" + marker + "\n-----END OPENSSH PRIVATE KEY-----", "", "can't be read"},
		{"cut off", plain[:len(plain)/2], "", "can't be read"},
		{"ppk", "PuTTY-User-Key-File-3: ssh-ed25519\r\nEncryption: none\r\n" + marker, "", "PuTTYgen"},
		{"public key", "ssh-ed25519 " + marker + " me@example.com", "", "public key"},
		{"pkcs8 encrypted", "-----BEGIN ENCRYPTED PRIVATE KEY-----\n" + marker + "\n-----END ENCRYPTED PRIVATE KEY-----", "x", "ssh-keygen -p"},
		{"no passphrase", encrypted, "", "protected with a passphrase"},
		{"wrong passphrase", encrypted, marker, "doesn't open"},
		{"too many rounds", manyRounds(t, encrypted), "open sesame", "rounds"},
		{"too long", strings.Repeat("x", 33<<10), "", "too long"},
		{"empty", "  \n", "", "private_key is required"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := f.Create(ctxA, "c1", sshKey("deploy", tc.key, tc.passphrase), alice)
			requireStatus(t, err, http.StatusBadRequest, tc.want)
			assert.NotContains(t, err.Error(), marker)
			_, err = f.Update(ctxA, "c1", c.ID, sshKey("deploy", tc.key, tc.passphrase), alice)
			requireStatus(t, err, http.StatusBadRequest, tc.want)
		})
	}
	all, err := f.List(ctxA, "c1", alice)
	require.NoError(t, err)
	assert.Len(t, all, 1)
}

func TestInvalidInput(t *testing.T) {
	f := unlocked(t)
	with := func(change func(in *credentials.Input)) credentials.Input {
		in := sshUser("deploy")
		change(&in)
		return in
	}
	key, _ := newKey(t, "")
	for name, in := range map[string]credentials.Input{
		"type":              with(func(in *credentials.Input) { in.Type = "vnc" }),
		"no type":           with(func(in *credentials.Input) { in.Type = "" }),
		"no username":       with(func(in *credentials.Input) { in.Username = " " }),
		"control character": with(func(in *credentials.Input) { in.Username = "a\nb" }),
		"long username":     with(func(in *credentials.Input) { in.Username = strings.Repeat("x", 256) }),
		"long label":        with(func(in *credentials.Input) { in.Label = strings.Repeat("x", 201) }),
		"domain for ssh":    with(func(in *credentials.Input) { in.Domain = "CORP" }),
		"port":              with(func(in *credentials.Input) { in.Settings.Port = 65536 }),
		"negative port":     with(func(in *credentials.Input) { in.Settings.Port = -1 }),
		"host with port":    with(func(in *credentials.Input) { in.Settings.Host = "db:22" }),
		"host with space":   with(func(in *credentials.Input) { in.Settings.Host = "a b" }),
		"host with zone":    with(func(in *credentials.Input) { in.Settings.Host = "fe80::1%eth0" }),
		"first command":     with(func(in *credentials.Input) { in.Settings.FirstCommand = "a\x1b[2J" }),
		"secret kind":       with(func(in *credentials.Input) { in.SecretKind = "token" }),
		"password missing":  with(func(in *credentials.Input) { in.SecretKind = credentials.SecretPassword }),
		"password too long": with(func(in *credentials.Input) {
			in.SecretKind, in.Password = credentials.SecretPassword, strings.Repeat("x", 4097)
		}),
		"password without its kind": with(func(in *credentials.Input) { in.Password = secretPW }),
		"password with none":        with(func(in *credentials.Input) { in.SecretKind, in.Password = credentials.SecretNone, secretPW }),
		"password and key": with(func(in *credentials.Input) {
			in.SecretKind, in.PrivateKey, in.Password = credentials.SecretPrivateKey, key, secretPW
		}),
		"password and passphrase": with(func(in *credentials.Input) {
			in.SecretKind, in.Passphrase, in.Password = credentials.SecretPassword, "x", secretPW
		}),
		"rdp with a key":           {Type: credentials.TypeRDP, Username: "x", SecretKind: credentials.SecretPrivateKey, PrivateKey: key},
		"ssh with a security":      with(func(in *credentials.Input) { in.Settings.Security = "nla" }),
		"ssh with a keyboard":      with(func(in *credentials.Input) { in.Settings.Keyboard = "de-de-qwertz" }),
		"ssh with a console":       with(func(in *credentials.Input) { in.Settings.Console = true }),
		"rdp with other security":  {Type: credentials.TypeRDP, Username: "x", Settings: credentials.Settings{Security: "any"}},
		"rdp with other keyboard":  {Type: credentials.TypeRDP, Username: "x", Settings: credentials.Settings{Keyboard: "xx"}},
		"rdp with a first command": {Type: credentials.TypeRDP, Username: "x", Settings: credentials.Settings{FirstCommand: "ls"}},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := f.Create(ctxA, "c1", in, alice)
			requireStatus(t, err, http.StatusBadRequest, "")
			assert.NotContains(t, err.Error(), secretPW)
		})
	}

	in := credentials.Input{Type: credentials.TypeRDP, Username: "Administrator", Domain: " CORP ", Label: " Desk ", RequiredGroup: "ops",
		Settings: credentials.Settings{Host: " DB.Example.com ", Port: 3390, Security: "tls", Keyboard: "de-de-qwertz", Console: true}}
	c := f.create("c1", in)
	assert.Equal(t, credentials.Settings{Host: "db.example.com", Port: 3390, Security: "tls", Keyboard: "de-de-qwertz", Console: true}, c.Settings)
	assert.Equal(t, []string{"CORP", "Desk", "db.example.com"}, []string{c.Domain, c.Label, c.Settings.Host})
	in.Type = credentials.TypeSSH
	_, err := f.Update(ctxA, "c1", c.ID, in, alice)
	requireStatus(t, err, http.StatusBadRequest, "type")
	in.Type, in.Settings.Host = "", "2001:DB8::1"
	c, err = f.Update(ctxA, "c1", c.ID, in, alice)
	require.NoError(t, err)
	assert.Equal(t, "2001:db8::1", c.Settings.Host)
	assert.Equal(t, credentials.TypeRDP, c.Type)
}

func TestAddress(t *testing.T) {
	for _, tc := range []struct {
		c    credentials.Credential
		host string
		port int
	}{
		{credentials.Credential{Type: credentials.TypeSSH}, "127.0.0.1", 22},
		{credentials.Credential{Type: credentials.TypeRDP}, "127.0.0.1", 3389},
		{credentials.Credential{Type: credentials.TypeSSH, Settings: credentials.Settings{Host: "Localhost", Port: 2222}}, "127.0.0.1", 2222},
		{credentials.Credential{Type: credentials.TypeSSH, Settings: credentials.Settings{Host: "127.0.0.1"}}, "127.0.0.1", 22},
		{credentials.Credential{Type: credentials.TypeSSH, Settings: credentials.Settings{Host: "10.0.0.5"}}, "10.0.0.5", 22},
	} {
		host, port := tc.c.Address()
		assert.Equal(t, fmt.Sprint(tc.host, tc.port), fmt.Sprint(host, port))
	}
}

// A credential for a group doesn't exist for anybody else.
func TestRequiredGroup(t *testing.T) {
	f := unlocked(t)
	in := sshPassword("deploy", secretPW)
	in.RequiredGroup = "ops"
	c := f.create("c1", in)
	f.create("c1", sshUser("open"))

	all, err := f.List(ctxA, "c1", bob)
	require.NoError(t, err)
	assert.Equal(t, []string{"open"}, usernames(all))
	all, err = f.List(ctxA, "c1", alice)
	require.NoError(t, err)
	assert.Equal(t, []string{"deploy*", "open"}, usernames(all))
	username, _, err := f.SSHUsername(ctxA, "c1", bob)
	require.NoError(t, err)
	assert.Equal(t, "open", username)

	for name, u := range map[string]struct {
		user   user
		client string
		id     int64
	}{"not in the group": {bob, "c1", c.ID}, "another device": {alice, "c2", c.ID}, "unknown": {alice, "c1", c.ID + 100}} {
		t.Run(name, func(t *testing.T) {
			_, _, err := f.Use(ctxA, u.client, u.id, u.user)
			assert.Equal(t, credentials.ErrNotFound, err)
			_, err = f.Reveal(ctxA, u.client, u.id, u.user)
			assert.Equal(t, credentials.ErrNotFound, err)
			_, err = f.Update(ctxA, u.client, u.id, sshUser("mine"), u.user)
			assert.Equal(t, credentials.ErrNotFound, err)
			_, err = f.Delete(ctxA, u.client, u.id, u.user)
			assert.Equal(t, credentials.ErrNotFound, err)
		})
	}
	_, secret, err := f.Use(ctxA, "c1", c.ID, alice)
	require.NoError(t, err)
	assert.Equal(t, secretPW, secret.Password)
	deleted, err := f.Delete(ctxA, "c1", c.ID, alice)
	require.NoError(t, err)
	assert.Equal(t, "deploy", deleted.Username)
	all, err = f.List(ctxA, "c1", bob)
	require.NoError(t, err)
	assert.Equal(t, []string{"open*"}, usernames(all), "the one left is the default")
}

func TestDefaults(t *testing.T) {
	f := newFixture(t)
	one := f.create("c1", sshUser("one"))
	two := f.create("c1", sshUser("two"))
	assert.False(t, two.Default)

	// not unset by saving it without the mark
	c, err := f.Update(ctxA, "c1", one.ID, sshUser("one"), alice)
	require.NoError(t, err)
	assert.True(t, c.Default)
	in := sshUser("two")
	in.Default = true
	c, err = f.Update(ctxA, "c1", two.ID, in, alice)
	require.NoError(t, err)
	assert.True(t, c.Default)
	all, err := f.List(ctxA, "c1", alice)
	require.NoError(t, err)
	assert.Equal(t, []string{"two*", "one"}, usernames(all))

	_, err = f.Create(ctxA, "gone", sshUser("x"), alice)
	assert.Equal(t, credentials.ErrClientNotFound, err)
	_, err = f.List(context.Background(), "c1", alice)
	assert.ErrorIs(t, err, tenant.ErrMissing)
}

func TestSecretsAreNotPrinted(t *testing.T) {
	in := sshPassword("deploy", secretPW)
	in.PrivateKey, in.Passphrase = secretPW, secretPW
	s := credentials.Secret{Password: secretPW, PrivateKey: []byte(secretPW), Passphrase: secretPW}
	b, err := json.Marshal(s)
	require.NoError(t, err)
	for _, out := range []string{
		fmt.Sprintf("%v %+v %#v %s", in, in, in, in), fmt.Sprintf("%v %+v %#v", &in, &in, struct{ I credentials.Input }{in}),
		fmt.Sprintf("%v %+v %#v %s", s, s, s, s), fmt.Sprintf("%v %+v", &s, struct{ S *credentials.Secret }{&s}), string(b),
	} {
		assert.NotContains(t, out, secretPW)
	}
}

func TestSSHUsername(t *testing.T) {
	f := unlocked(t)
	want := func(clientID, username, source string) {
		t.Helper()
		u, s, err := f.SSHUsername(ctxA, clientID, bob)
		require.NoError(t, err)
		assert.Equal(t, []string{username, source}, []string{u, s})
	}
	want("c1", "", "")
	f.legacy("c1", "ssh-user", " legacy\n", "")
	f.legacy("c1", "ssh-pass", secretPW, "")
	want("c1", "legacy", "ssh-user")
	rdp := credentials.Input{Type: credentials.TypeRDP, Username: "Administrator"}
	f.create("c1", rdp)
	want("c1", "legacy", "ssh-user")
	// another host's account is not the device's
	other := sshUser("dba")
	other.Settings.Host = "10.0.0.5"
	f.create("c1", other)
	want("c1", "legacy", "ssh-user")
	f.create("c1", sshUser("ubuntu"))
	want("c1", "ubuntu", "credential")

	f.legacy("c2", "ssh-user", "secret-account", "ops")
	want("c2", "", "")

	// a Windows device needs no SSH credential: its RDP account is an account of the machine
	elsewhere := credentials.Input{Type: credentials.TypeRDP, Username: "other"}
	elsewhere.Settings.Host = "10.0.0.5"
	f.create("c3", elsewhere)
	want("c3", "", "")
	f.create("c3", credentials.Input{Type: credentials.TypeRDP, Username: "jane", Domain: "CORP"})
	want("c3", "", "")
	f.create("c3", rdp)
	want("c3", "Administrator", "credential")

	// a locked vault says so instead of "none"; a credential needs no vault
	require.NoError(t, f.vault.Lock(ctxA))
	_, _, err := f.SSHUsername(ctxA, "c2", bob)
	assert.Equal(t, vault.ErrLocked, err)
	want("c1", "ubuntu", "credential")
	want("c3", "Administrator", "credential")
}

func TestLegacy(t *testing.T) {
	f := newFixture(t)
	want := func(clientID string, u user, withPassword bool, username, password string, found bool) {
		t.Helper()
		gotUser, gotPass, gotFound, err := f.Legacy(ctxA, clientID, u, withPassword)
		require.NoError(t, err)
		assert.Equal(t, fmt.Sprint(username, password, found), fmt.Sprint(gotUser, gotPass, gotFound))
	}
	want("c1", alice, true, "", "", false) // never set up

	require.NoError(t, f.vault.Init(ctxA, vaultPass))
	f.legacy("c1", "ssh-user", "root", "")
	f.legacy("c1", "ssh-pass", secretPW, "ops")
	f.legacy("c2", "ssh-pass", secretPW, "")
	f.legacy("c3", "ssh-user", "root", "ops")
	want("c1", alice, true, "root", secretPW, true)
	want("c1", alice, false, "root", "", true)
	want("c1", bob, true, "root", "", true) // not in the password's group
	want("c2", alice, true, "", "", false)
	want("c3", bob, true, "", "", false)
	require.NoError(t, f.vault.Lock(ctxA))
	_, _, _, err := f.Legacy(ctxA, "c1", alice, true)
	assert.Equal(t, vault.ErrLocked, err)
}

func TestConvertLegacy(t *testing.T) {
	f := unlocked(t)
	f.legacy("c1", "ssh-user", "deploy\n", "ops")
	f.legacy("c1", "ssh-pass", secretPW, "ops")
	f.legacy("c2", "ssh-user", "root", "")
	f.legacy("c3", "ssh-user", "root", "")
	f.legacy("c3", "ssh-pass", secretPW, "ops")
	f.legacy("c4", "ssh-pass", secretPW, "")
	f.legacy("c5", "ssh-user", "x", "")
	f.legacy("gone", "ssh-user", "x", "")
	f.create("c5", sshUser("has one"))

	ids, err := f.LegacyClientIDs(ctxA)
	require.NoError(t, err)
	assert.Equal(t, []string{"c1", "c2", "c3", "c4", "c5", "gone"}, ids)
	var devices []credentials.Device
	for _, id := range ids {
		d := credentials.Device{ID: id, Name: "name of " + id}
		if id == "gone" {
			d = credentials.Device{ID: id, Skip: credentials.SkipDeviceNotFound}
		}
		devices = append(devices, d)
	}
	skipped := []credentials.Skipped{
		{ClientID: "c3", ClientName: "name of c3", Reason: credentials.SkipGroupsDiffer},
		{ClientID: "c4", ClientName: "name of c4", Reason: credentials.SkipNoUsername},
		{ClientID: "c5", ClientName: "name of c5", Reason: credentials.SkipHasCredential},
		{ClientID: "gone", Reason: credentials.SkipDeviceNotFound},
	}
	converted := []credentials.Converted{
		{ClientID: "c1", ClientName: "name of c1", Username: "deploy", HasPassword: true, RequiredGroup: "ops"},
		{ClientID: "c2", ClientName: "name of c2", Username: "root"},
	}

	dry, err := f.ConvertLegacy(ctxA, devices, true, alice)
	require.NoError(t, err)
	assert.Equal(t, &credentials.ConvertResult{DryRun: true, Converted: converted, Skipped: skipped}, dry)
	all, err := f.List(ctxA, "c1", alice)
	require.NoError(t, err)
	assert.Empty(t, all, "a dry run changes nothing")

	// bob is in neither entry's group on c1, and not in the password's on c3
	asBob, err := f.ConvertLegacy(ctxA, devices[:3], true, bob)
	require.NoError(t, err)
	assert.Equal(t, converted[1:], asBob.Converted)
	assert.Equal(t, []credentials.SkipReason{credentials.SkipNotReadable, credentials.SkipNotReadable}, []credentials.SkipReason{asBob.Skipped[0].Reason, asBob.Skipped[1].Reason})

	res, err := f.ConvertLegacy(ctxA, devices, false, alice)
	require.NoError(t, err)
	assert.False(t, res.DryRun)
	assert.Equal(t, skipped, res.Skipped)
	require.Len(t, res.Converted, 2)
	for i := range converted {
		assert.NotZero(t, res.Converted[i].CredentialID)
		converted[i].CredentialID = res.Converted[i].CredentialID
	}
	assert.Equal(t, converted, res.Converted)
	b, err := json.Marshal(res)
	require.NoError(t, err)
	assert.NotContains(t, string(b), secretPW)

	c, secret, err := f.Use(ctxA, "c1", converted[0].CredentialID, alice)
	require.NoError(t, err)
	assert.Equal(t, secretPW, secret.Password)
	assert.True(t, c.Default)
	assert.Equal(t, "ops", c.RequiredGroup)
	assert.Equal(t, "alice", c.CreatedBy)
	c, secret, err = f.Use(ctxA, "c2", converted[1].CredentialID, bob)
	require.NoError(t, err)
	assert.Equal(t, credentials.SecretNone, c.SecretKind)
	assert.Equal(t, &credentials.Secret{}, secret)

	// the old entries stay, and a second run converts nothing
	username, password, found, err := f.Legacy(ctxA, "c1", alice, true)
	require.NoError(t, err)
	assert.Equal(t, fmt.Sprint("deploy", secretPW, true), fmt.Sprint(username, password, found))
	res, err = f.ConvertLegacy(ctxA, devices, false, alice)
	require.NoError(t, err)
	assert.Empty(t, res.Converted)
	assert.Equal(t, credentials.SkipHasCredential, res.Skipped[0].Reason)
	b, err = json.Marshal(res)
	require.NoError(t, err)
	assert.Contains(t, string(b), `"converted":[]`)
}

// A credential of another group counts too: the device isn't given a second one.
func TestConvertLegacySkipsHiddenCredentials(t *testing.T) {
	f := unlocked(t)
	in := sshUser("hidden")
	in.RequiredGroup = "ops"
	f.create("c1", in)
	f.legacy("c1", "ssh-user", "root", "")
	res, err := f.ConvertLegacy(ctxA, []credentials.Device{{ID: "c1"}}, false, bob)
	require.NoError(t, err)
	assert.Empty(t, res.Converted)
	assert.Equal(t, credentials.SkipHasCredential, res.Skipped[0].Reason)
}

// failingVault fails to read the entries of one device.
type failingVault struct {
	*vault.Manager
	failOn string
}

var errBroken = errors.New("broken")

func (v failingVault) GetByKey(ctx context.Context, key, clientID string, u vault.UserDataProvider) (vault.StoredValue, bool, error) {
	if clientID == v.failOn {
		return vault.StoredValue{}, false, errBroken
	}
	return v.Manager.GetByKey(ctx, key, clientID, u)
}

// What was converted before an error is in the result, for the audit log.
func TestConvertLegacyPartly(t *testing.T) {
	f := unlocked(t)
	f.legacy("c1", "ssh-user", "root", "")
	s := credentials.NewService(f.store, failingVault{f.vault, "c2"})
	res, err := s.ConvertLegacy(ctxA, []credentials.Device{{ID: "c1"}, {ID: "c2"}}, false, alice)
	require.ErrorIs(t, err, errBroken)
	require.Len(t, res.Converted, 1)
	assert.Equal(t, "c1", res.Converted[0].ClientID)

	require.NoError(t, f.vault.Lock(ctxA))
	_, err = f.ConvertLegacy(ctxA, []credentials.Device{{ID: "c2"}}, true, alice)
	assert.Equal(t, vault.ErrLocked, err)
}
