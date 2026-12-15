package sshkeys_test

import (
	"context"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/binary"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/ssh"

	"github.com/pohcee/procy-server/server/api/users"
	"github.com/pohcee/procy-server/server/repotest"
	"github.com/pohcee/procy-server/server/sshkeys"
)

// fakeVault "encrypts" by reversing.
type fakeVault struct{ locked bool }

var errLocked = errors.New("locked")

func reverse(b []byte) []byte {
	out := make([]byte, len(b))
	for i := range b {
		out[len(b)-1-i] = b[i]
	}
	return out
}

func (v *fakeVault) Encrypt(_ context.Context, plain []byte) (string, error) {
	if v.locked {
		return "", errLocked
	}
	return string(reverse(plain)), nil
}

func (v *fakeVault) Decrypt(_ context.Context, encoded string) ([]byte, error) {
	if v.locked {
		return nil, errLocked
	}
	return reverse([]byte(encoded)), nil
}

func (v *fakeVault) IsLocked(context.Context) bool { return v.locked }

type fixture struct {
	*sshkeys.Service
	ctx     context.Context
	vault   *fakeVault
	store   sshkeys.Store
	removed []string // "user reason name,name"
	ended   []string // "user session"
	access  []string // "user gone"
	over    int64    // a session that ended
}

func newFixture(t *testing.T) *fixture {
	f := &fixture{ctx: repotest.Ctx(repotest.TenantA), vault: &fakeVault{}, store: newRepos(t, nil).SSHKeys}
	f.Service = sshkeys.NewService(f.store, f.vault, sshkeys.Events{
		Removed: func(_ context.Context, user string, keys []sshkeys.Key, reason string) {
			names := []string{}
			for _, k := range keys {
				names = append(names, k.Name)
			}
			f.removed = append(f.removed, user+" "+reason+" "+strings.Join(names, ","))
		},
		EndSessions: func(_ context.Context, user string, but int64) error {
			f.ended = append(f.ended, fmt.Sprintf("%s %d", user, but))
			return nil
		},
		SessionEnded: func(_ context.Context, id int64) (bool, error) { return id == f.over, nil },
		EndAccess: func(_ context.Context, user string, gone bool) error {
			f.access = append(f.access, fmt.Sprintf("%s %t", user, gone))
			return nil
		},
	})
	return f
}

// chose makes the password with this hash one that user chose, if nothing is known of their password.
func (f *fixture) chose(t *testing.T, user, hash string) {
	t.Helper()
	known, err := f.store.ForeignPassword(f.ctx, user)
	require.NoError(t, err)
	if known == "" {
		require.NoError(t, f.store.SetForeignPassword(f.ctx, user, sshkeys.OwnPasswordMark(hash)))
	}
}

// add adds a key of a user whose password is "old" and their own.
func (f *fixture) add(t *testing.T, user, name, passphrase string) *sshkeys.Key {
	t.Helper()
	f.chose(t, user, "old")
	p, err := sshkeys.Prepare(t.Context(), user, sshkeys.Input{Name: name, Generate: true, Passphrase: passphrase})
	require.NoError(t, err)
	k, err := f.Add(f.ctx, &users.User{Username: user, Password: "old"}, p, 7)
	require.NoError(t, err)
	return k
}

func (f *fixture) names(t *testing.T, user string) []string {
	t.Helper()
	keys, err := f.List(f.ctx, user)
	require.NoError(t, err)
	out := []string{}
	for _, k := range keys {
		out = append(out, k.Name)
	}
	return out
}

func TestGenerate(t *testing.T) {
	f := newFixture(t)
	k := f.add(t, "jane\nroot ssh-rsa x", " laptop ", "")
	assert.Equal(t, "laptop", k.Name)
	assert.True(t, k.Default)
	assert.False(t, k.HasPassphrase)
	public, comment, _, rest, err := ssh.ParseAuthorizedKey([]byte(k.PublicKey))
	require.NoError(t, err)
	assert.Empty(t, rest)
	assert.Equal(t, "janeroot ssh-rsa x (Procy)", comment, "one line, whatever the login")
	assert.Equal(t, ssh.KeyAlgoED25519, public.Type())
	assert.Equal(t, ssh.FingerprintSHA256(public), k.Fingerprint)

	private, err := f.PrivateKey(f.ctx, "jane\nroot ssh-rsa x", k.ID)
	require.NoError(t, err)
	signer, err := ssh.ParsePrivateKey(private)
	require.NoError(t, err)
	assert.Equal(t, public.Marshal(), signer.PublicKey().Marshal())
	_, err = f.PrivateKey(f.ctx, "bob", k.ID)
	assert.ErrorIs(t, err, sshkeys.ErrNotFound)
	_, err = f.PrivateKey(repotest.Ctx(repotest.TenantB), "jane\nroot ssh-rsa x", k.ID)
	assert.ErrorIs(t, err, sshkeys.ErrNotFound)

	f.vault.locked = true
	_, err = f.PrivateKey(f.ctx, "jane\nroot ssh-rsa x", k.ID)
	assert.ErrorIs(t, err, errLocked)
	p, err := sshkeys.Prepare(t.Context(), "jane", sshkeys.Input{Name: "x", Generate: true})
	require.NoError(t, err)
	_, err = f.Add(f.ctx, user("jane", ""), p, 7)
	assert.ErrorIs(t, err, errLocked)
}

// A passphrase locks what is stored, whatever protection the imported key had.
func TestImport(t *testing.T) {
	_, ed, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	ec, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)
	rs, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)
	openssh := func(key any, passphrase string) string {
		block, err := ssh.MarshalPrivateKey(key, "")
		if passphrase != "" {
			block, err = ssh.MarshalPrivateKeyWithPassphrase(key, "", []byte(passphrase))
		}
		require.NoError(t, err)
		return string(pem.EncodeToMemory(block))
	}
	pkcs1 := &pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(rs)}
	oldLocked, err := x509.EncryptPEMBlock(rand.Reader, pkcs1.Type, pkcs1.Bytes, []byte("old"), x509.PEMCipherAES128) //nolint:staticcheck // such keys exist
	require.NoError(t, err)
	pkcs8, err := x509.MarshalPKCS8PrivateKey(ed)
	require.NoError(t, err)

	for name, tc := range map[string]struct {
		key, passphrase string
		public          any
	}{
		"ed25519":            {openssh(ed, ""), "", ed.Public()},
		"ed25519 locked":     {openssh(ed, "pw"), "pw", ed.Public()},
		"locked on import":   {openssh(ed, ""), "long enough", ed.Public()},
		"ecdsa":              {openssh(ec, ""), "", ec.Public()},
		"rsa":                {openssh(rs, ""), "", rs.Public()},
		"pem rsa":            {string(pem.EncodeToMemory(pkcs1)), "", rs.Public()},
		"pem rsa old cipher": {string(pem.EncodeToMemory(oldLocked)), "old", rs.Public()},
		"pkcs8":              {string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: pkcs8})), "", ed.Public()},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t)
			p, err := sshkeys.Prepare(t.Context(), "jane", sshkeys.Input{Name: "k", Login: "root", PrivateKey: tc.key, Passphrase: tc.passphrase})
			require.NoError(t, err)
			k, err := f.Add(f.ctx, user("jane", ""), p, 7)
			require.NoError(t, err)
			assert.Equal(t, tc.passphrase != "", k.HasPassphrase)
			want, err := ssh.NewPublicKey(tc.public)
			require.NoError(t, err)
			assert.Equal(t, ssh.FingerprintSHA256(want), k.Fingerprint)

			private, err := f.PrivateKey(f.ctx, "jane", k.ID)
			require.NoError(t, err)
			assert.Contains(t, string(private), "BEGIN OPENSSH PRIVATE KEY")
			signer, err := ssh.ParsePrivateKey(private)
			if tc.passphrase != "" {
				var missing *ssh.PassphraseMissingError
				require.ErrorAs(t, err, &missing)
				signer, err = ssh.ParsePrivateKeyWithPassphrase(private, []byte(tc.passphrase))
			}
			require.NoError(t, err)
			assert.Equal(t, want.Marshal(), signer.PublicKey().Marshal())

			// the same key again
			_, err = f.Add(f.ctx, user("jane", ""), p, 7)
			assert.ErrorIs(t, err, sshkeys.ErrExists)
		})
	}
}

// A key that is locked as well as a new one would be keeps its protection, also what ssh-keygen -a made of it.
func TestImportKeepsTheLock(t *testing.T) {
	f := newFixture(t)
	stored := func(key string) string {
		p, err := sshkeys.Prepare(t.Context(), "jane", sshkeys.Input{Name: "k", PrivateKey: key, Passphrase: "pass phrase"})
		require.NoError(t, err)
		k, err := f.Add(f.ctx, user("jane", ""), p, 7)
		require.NoError(t, err)
		assert.True(t, k.HasPassphrase)
		private, err := f.PrivateKey(f.ctx, "jane", k.ID)
		require.NoError(t, err)
		signer, err := ssh.ParsePrivateKeyWithPassphrase(private, []byte("pass phrase"))
		require.NoError(t, err)
		assert.Equal(t, k.Fingerprint, ssh.FingerprintSHA256(signer.PublicKey()))
		return string(private)
	}
	newKey := func() (string, *pem.Block) {
		_, key, err := ed25519.GenerateKey(rand.Reader)
		require.NoError(t, err)
		block, err := ssh.MarshalPrivateKeyWithPassphrase(key, "", []byte("pass phrase"))
		require.NoError(t, err)
		return string(pem.EncodeToMemory(block)), block
	}
	key, _ := newKey()
	assert.Equal(t, key, stored("a note\n"+key))

	// the public half in front of the locked part isn't protected: it may be that of another key
	a, blockA := newKey()
	_, blockB := newKey()
	const start, size = 15 + 4 + 10 + 4 + 6 + 4 + 24 + 4 + 4, 51 // magic, cipher, KDF, its options, number of keys, length
	copy(blockA.Bytes[start:start+size], blockB.Bytes[start:start+size])
	mixed := string(pem.EncodeToMemory(blockA))
	require.NotEqual(t, a, mixed)
	got := stored(mixed)
	assert.NotEqual(t, mixed, got)
	var missing *ssh.PassphraseMissingError
	_, err := ssh.ParsePrivateKey([]byte(got))
	require.ErrorAs(t, err, &missing)
	signer, err := ssh.ParsePrivateKeyWithPassphrase([]byte(got), []byte("pass phrase"))
	require.NoError(t, err)
	assert.Equal(t, signer.PublicKey().Marshal(), missing.PublicKey.Marshal())

	keygen, err := exec.LookPath("ssh-keygen")
	if err != nil {
		t.Skip("no ssh-keygen")
	}
	for _, rounds := range []uint32{1, 16, 64} {
		file := filepath.Join(t.TempDir(), "key")
		out, err := exec.CommandContext(t.Context(), keygen, "-q", "-t", "ed25519", "-a", strconv.Itoa(int(rounds)), "-N", "pass phrase", "-f", file).CombinedOutput() //nolint:gosec // a test
		require.NoError(t, err, string(out))
		key, err := os.ReadFile(file)
		require.NoError(t, err)
		block, _ := pem.Decode([]byte(stored(string(key))))
		i := strings.Index(string(block.Bytes), "bcrypt") + 6 + 4 + 4 + 16
		assert.Equal(t, max(rounds, 16), binary.BigEndian.Uint32(block.Bytes[i:]), "never less than a new key has")
	}
}

// What is stored for one key can't be put in the place of another one.
func TestStoredKeyBelongsToItsRow(t *testing.T) {
	f := newFixture(t)
	a, b := f.add(t, "jane", "a", ""), f.add(t, "jane", "b", "")
	ra, err := f.store.Get(f.ctx, "jane", a.ID)
	require.NoError(t, err)
	var doc map[string]string
	plain, err := f.vault.Decrypt(f.ctx, ra.Secret)
	require.NoError(t, err)
	require.NoError(t, json.Unmarshal(plain, &doc))
	private := doc["private_key"]
	credential, err := json.Marshal(map[string]string{"private_key": private})
	require.NoError(t, err)
	other, err := json.Marshal(map[string]string{"private_key": private, "purpose": "credential", "fingerprint": b.Fingerprint})
	require.NoError(t, err)
	for what, secret := range map[string]string{
		"another key":            ra.Secret,
		"a device's credential":  string(reverse(credential)),
		"something else":         string(reverse(other)),
		"not a document, SECRET": "SECRET",
	} {
		_, err := f.store.Delete(f.ctx, "jane", b.ID)
		require.NoError(t, err)
		r := &sshkeys.Record{Key: *b, Secret: secret}
		require.NoError(t, f.store.Insert(f.ctx, "jane", r))
		b.ID = r.ID
		_, err = f.PrivateKey(f.ctx, "jane", b.ID)
		if !assert.ErrorContains(t, err, "can't be read", what) {
			continue
		}
		assert.NotContains(t, err.Error(), "SECRET")
	}
	_, err = f.PrivateKey(f.ctx, "jane", a.ID)
	require.NoError(t, err)
}

func TestPrepareRefuses(t *testing.T) {
	small, err := rsa.GenerateKey(rand.Reader, 1024) //nolint:gosec // it is refused
	require.NoError(t, err)
	smallPEM := string(pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(small)}))
	_, ed, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	block, err := ssh.MarshalPrivateKeyWithPassphrase(ed, "", []byte("pw"))
	require.NoError(t, err)
	locked := string(pem.EncodeToMemory(block))
	public, err := ssh.NewPublicKey(ed.Public())
	require.NoError(t, err)
	for name, tc := range map[string]struct {
		in   sshkeys.Input
		want string
	}{
		"no name":          {sshkeys.Input{Generate: true}, "name is required"},
		"control":          {sshkeys.Input{Name: "a\x00b", Generate: true}, "control characters"},
		"control in login": {sshkeys.Input{Name: "a", Login: "a\nb", Generate: true}, "control characters"},
		"nothing":          {sshkeys.Input{Name: "a"}, "private_key is required"},
		"both":             {sshkeys.Input{Name: "a", Generate: true, PrivateKey: "x"}, "not both"},
		"short":            {sshkeys.Input{Name: "a", Generate: true, Passphrase: "1234567"}, "at least 8"},
		"ppk":              {sshkeys.Input{Name: "a", PrivateKey: "PuTTY-User-Key-File-3: ssh-ed25519\n"}, "PuTTYgen"},
		"public":           {sshkeys.Input{Name: "a", PrivateKey: string(ssh.MarshalAuthorizedKey(public))}, "public key"},
		"no passphrase":    {sshkeys.Input{Name: "a", PrivateKey: locked}, "passphrase"},
		"wrong passphrase": {sshkeys.Input{Name: "a", PrivateKey: locked, Passphrase: "SECRET-WRONG"}, "doesn't open"},
		"small RSA":        {sshkeys.Input{Name: "a", PrivateKey: smallPEM, Passphrase: "long enough"}, "only 1024 bits"},
		"junk":             {sshkeys.Input{Name: "a", PrivateKey: "SECRET-JUNK"}, "can't be read"},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := sshkeys.Prepare(t.Context(), "jane", tc.in)
			require.ErrorContains(t, err, tc.want)
			assert.NotContains(t, err.Error(), "SECRET")
		})
	}
}

// Nothing that could be logged by accident shows a secret.
func TestNothingPrintsSecrets(t *testing.T) {
	in := sshkeys.Input{Name: "k", PrivateKey: "SECRET", Passphrase: "SECRET"}
	doc, err := json.Marshal(in)
	require.NoError(t, err)
	p, err := sshkeys.Prepare(t.Context(), "jane", sshkeys.Input{Name: "k", Generate: true})
	require.NoError(t, err)
	r := sshkeys.Record{Key: sshkeys.Key{Name: "k"}, Secret: "SECRET"}
	record, err := json.Marshal(r)
	require.NoError(t, err)
	all := fmt.Sprintf("%s %v %+v %#v %s %v %+v %#v %s %v %+v %#v %s", in, in, in, in, p, p, p, p, r, r, r, r, doc) + string(record)
	assert.NotContains(t, all, "SECRET")
	assert.NotContains(t, all, "PRIVATE KEY")
}

func user(name, hash string) *users.User { return &users.User{Username: name, Password: hash} }

func TestProtectedFromOthers(t *testing.T) {
	expired, valid := true, false
	for name, tc := range map[string]struct {
		change *users.User
		keeps  bool
	}{
		"password":       {&users.User{Password: "new"}, false},
		"totp":           {&users.User{TotP: " "}, false},
		"2fa address":    {&users.User{TwoFASendTo: "x@example.com"}, false},
		"groups":         {&users.User{Groups: []string{"g"}}, true},
		"expire":         {&users.User{PasswordExpired: &expired}, true},
		"same name":      {&users.User{Username: "jane", PasswordExpired: &valid}, true},
		"groups and 2fa": {&users.User{Groups: []string{"g"}, TwoFASendTo: "x"}, false},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t)
			f.add(t, "jane", "open", "")
			f.add(t, "jane", "locked", "long enough")
			f.add(t, "bob", "bobs", "")
			require.NoError(t, f.BeforeUpdate(f.ctx, user("jane", "old"), tc.change))
			want := []string{"locked"}
			if tc.keeps {
				want = []string{"open", "locked"}
			} else {
				assert.Equal(t, []string{"jane sign_in_changed open"}, f.removed)
			}
			assert.Equal(t, want, f.names(t, "jane"))
			f.add(t, "jane", "meanwhile", "")
			require.NoError(t, f.AfterUpdate(f.ctx, user("jane", "old"), tc.change))
			if tc.keeps {
				want = append(want, "meanwhile")
			}
			assert.Equal(t, want, f.names(t, "jane"))
			assert.Equal(t, []string{"bobs"}, f.names(t, "bob"))

			// the same change by the owner keeps all
			f = newFixture(t)
			f.add(t, "jane", "open", "")
			own := users.AsOwner(f.ctx, users.Owner{WithPassword: true, SessionID: 7})
			require.NoError(t, f.BeforeUpdate(own, user("jane", "old"), tc.change))
			require.NoError(t, f.AfterUpdate(own, user("jane", "old"), tc.change))
			assert.Equal(t, []string{"open"}, f.names(t, "jane"))
			assert.Empty(t, f.ended)
		})
	}
}

func TestRenameAndReuseOfNames(t *testing.T) {
	f := newFixture(t)
	f.add(t, "jane", "open", "")
	f.add(t, "jane", "locked", "long enough")
	f.add(t, "mary", "left over", "long enough")
	change := &users.User{Username: "mary"}
	require.NoError(t, f.BeforeUpdate(f.ctx, user("jane", "old"), change))
	require.NoError(t, f.AfterUpdate(f.ctx, user("jane", "old"), change))
	assert.Equal(t, []string{"locked"}, f.names(t, "mary"))
	assert.Empty(t, f.names(t, "jane"))
	assert.Equal(t, []string{"mary name_reused left over", "jane sign_in_changed open"}, f.removed)
	assert.Equal(t, []string{"mary false", "jane true"}, f.access)

	require.NoError(t, f.BeforeDelete(f.ctx, "mary"))
	assert.Empty(t, f.names(t, "mary"))
	assert.Equal(t, "mary true", f.access[len(f.access)-1])

	f.add(t, "jane", "left over", "long enough")
	require.NoError(t, f.BeforeAdd(f.ctx, "jane"))
	assert.Empty(t, f.names(t, "jane"))

	// a rename by the owner takes the keys along
	f.add(t, "jane", "open", "")
	own := users.AsOwner(f.ctx, users.Owner{})
	require.NoError(t, f.BeforeUpdate(own, user("jane", "old"), change))
	require.NoError(t, f.AfterUpdate(own, user("jane", "old"), change))
	assert.Equal(t, []string{"open"}, f.names(t, "mary"))
}

// Whoever set a password can sign in with it until the user chooses another one.
func TestPasswordsOfOthers(t *testing.T) {
	expired, valid := true, false
	ok := func(t *testing.T, f *fixture, u *users.User, session int64) {
		t.Helper()
		assert.NoError(t, f.CheckUnlocked(f.ctx, u, session))
	}
	refused := func(t *testing.T, f *fixture, u *users.User, session int64) {
		t.Helper()
		assert.ErrorIs(t, f.CheckUnlocked(f.ctx, u, session), sshkeys.ErrPassphraseNeeded)
	}
	change := func(t *testing.T, f *fixture, ctx context.Context, current, c *users.User) {
		t.Helper()
		require.NoError(t, f.BeforeUpdate(ctx, current, c))
		require.NoError(t, f.AfterUpdate(ctx, current, c))
	}
	password := func(f *fixture) context.Context {
		return users.AsOwner(f.ctx, users.Owner{WithPassword: true, SessionID: 7})
	}
	google := func(f *fixture) context.Context { return users.AsOwner(f.ctx, users.Owner{SessionID: 8}) }

	t.Run("their own", func(t *testing.T) {
		f := newFixture(t)
		f.chose(t, "jane", "h")
		ok(t, f, user("jane", "h"), 7)
		ok(t, f, user("jane", "h"), 8)
		ok(t, f, user("jane", ""), 8)
		change(t, f, password(f), user("jane", "h"), &users.User{Password: "h2"})
		ok(t, f, user("jane", "h2"), 8)
		assert.Empty(t, f.ended)
	})
	t.Run("nobody knows whose", func(t *testing.T) {
		f := newFixture(t)
		refused(t, f, user("jane", "h"), 7)
		refused(t, f, user("jane", "h"), 8)
		change(t, f, password(f), user("jane", "h"), &users.User{Password: "mine"})
		ok(t, f, user("jane", "mine"), 7)
		refused(t, f, user("jane", "mine"), 8)
		assert.Equal(t, []string{"jane 7"}, f.ended)
		change(t, f, google(f), user("jane", "mine"), &users.User{Password: "mine2"})
		ok(t, f, user("jane", "mine2"), 8)
	})
	t.Run("a mark says nothing of the password", func(t *testing.T) {
		for _, stored := range []string{"plain text", "$2a$10$hash"} {
			one, two := sshkeys.OwnPasswordMark(stored), sshkeys.OwnPasswordMark(stored)
			assert.NotEqual(t, one, two)
			assert.NotContains(t, one, stored)
			f := newFixture(t)
			f.chose(t, "jane", stored)
			ok(t, f, user("jane", stored), 7)
			refused(t, f, user("jane", stored+"2"), 7)
		}
	})
	t.Run("set when the user was added", func(t *testing.T) {
		f := newFixture(t)
		require.NoError(t, f.AfterAdd(f.ctx, user("jane", "h")))
		refused(t, f, user("jane", "h"), 7)
		refused(t, f, user("jane", "h"), 8)
		change(t, f, password(f), user("jane", "h"), &users.User{Password: "mine"})
		ok(t, f, user("jane", "mine"), 7)
		assert.Equal(t, []string{"jane 7"}, f.ended, "who set the password may be signed in")
		change(t, f, password(f), user("jane", "mine"), &users.User{Password: "mine2"})
		ok(t, f, user("jane", "mine2"), 7)
	})
	t.Run("added by signing in", func(t *testing.T) {
		f := newFixture(t)
		require.NoError(t, f.AfterAdd(users.AsOwner(f.ctx, users.Owner{}), user("jane", "random")))
		ok(t, f, user("jane", "random"), 7)
	})
	t.Run("reset", func(t *testing.T) {
		f := newFixture(t)
		f.chose(t, "jane", "h")
		change(t, f, f.ctx, user("jane", "h"), &users.User{Password: "reset"})
		refused(t, f, user("jane", "reset"), 7)
		ok(t, f, user("jane", "h"), 7) // had the change failed
		// twice, the second one failing
		require.NoError(t, f.BeforeUpdate(f.ctx, user("jane", "reset"), &users.User{Password: "again"}))
		refused(t, f, user("jane", "reset"), 7)
		refused(t, f, user("jane", "again"), 7)
	})
	t.Run("who set it changes it as the user", func(t *testing.T) {
		f := newFixture(t)
		change(t, f, f.ctx, user("jane", ""), &users.User{Password: "reset"})
		change(t, f, password(f), user("jane", "reset"), &users.User{Password: "theirs"})
		refused(t, f, user("jane", "theirs"), 8) // jane signs in with Google
		change(t, f, password(f), user("jane", "theirs"), &users.User{Password: "theirs2"})
		refused(t, f, user("jane", "theirs2"), 8)
		// jane changes it from her own session
		change(t, f, google(f), user("jane", "theirs2"), &users.User{Password: "mine"})
		ok(t, f, user("jane", "mine"), 8)
		assert.Equal(t, "jane 8", f.ended[len(f.ended)-1])
	})
	t.Run("only the session that chose it", func(t *testing.T) {
		f := newFixture(t)
		change(t, f, f.ctx, user("jane", ""), &users.User{Password: "reset"})
		login := users.AsOwner(f.ctx, users.Owner{WithPassword: true, Password: "reset"})
		change(t, f, login, user("jane", "reset"), &users.User{Password: "mine"})
		refused(t, f, user("jane", "mine"), 0) // which isn't there yet
		refused(t, f, user("jane", "mine"), 7)
		require.NoError(t, f.Continue(f.ctx, user("jane", "mine"), 9, 7))
		refused(t, f, user("jane", "mine"), 7)
		require.NoError(t, f.Continue(f.ctx, user("jane", "mine"), 0, 7))
		ok(t, f, user("jane", "mine"), 7)
		refused(t, f, user("jane", "mine"), 10)
		require.NoError(t, f.Continue(f.ctx, user("jane", "mine"), 0, 10))
		refused(t, f, user("jane", "mine"), 10)
		// another one, after the second factor or in another organization
		require.NoError(t, f.Continue(f.ctx, user("jane", "mine"), 7, 11))
		ok(t, f, user("jane", "mine"), 11)
		refused(t, f, user("jane", "mine"), 7)

		// a foreign password isn't taken by that, and the own one stays
		f = newFixture(t)
		change(t, f, f.ctx, user("jane", ""), &users.User{Password: "reset"})
		require.NoError(t, f.Continue(f.ctx, user("jane", "reset"), 0, 7))
		refused(t, f, user("jane", "reset"), 7)
		require.NoError(t, f.store.SetForeignPassword(f.ctx, "jane", sshkeys.OwnPasswordMark("own")))
		require.NoError(t, f.Continue(f.ctx, user("jane", "own"), 0, 7))
		ok(t, f, user("jane", "own"), 12)
	})
	t.Run("a login with a password that is none any more", func(t *testing.T) {
		f := newFixture(t)
		f.add(t, "jane", "open", "")
		login := users.AsOwner(f.ctx, users.Owner{WithPassword: true, Password: "reset"})
		assert.Error(t, f.BeforeUpdate(login, user("jane", "old"), &users.User{Password: "theirs"}))
		ok(t, f, user("jane", "old"), 7)
	})
	t.Run("a session that is over", func(t *testing.T) {
		f := newFixture(t)
		f.add(t, "jane", "open", "")
		f.over = 7
		for _, c := range []*users.User{{Password: "theirs"}, {TwoFASendTo: "x"}, {Username: "other"}} {
			assert.Error(t, f.BeforeUpdate(password(f), user("jane", "old"), c))
		}
		assert.NoError(t, f.BeforeUpdate(google(f), user("jane", "old"), &users.User{Password: "mine"}))
	})
	t.Run("the change of a reset password fails", func(t *testing.T) {
		f := newFixture(t)
		change(t, f, f.ctx, user("jane", ""), &users.User{Password: "reset"})
		require.NoError(t, f.BeforeUpdate(password(f), user("jane", "reset"), &users.User{Password: "mine"}))
		refused(t, f, user("jane", "reset"), 7)
	})
	// rportd user change, or the user database
	t.Run("changed behind the server's back", func(t *testing.T) {
		f := newFixture(t)
		k := f.add(t, "jane", "open", "")
		f.add(t, "jane", "locked", "long enough")
		require.NoError(t, f.Use(f.ctx, user("jane", "old"), k.ID))
		assert.ErrorIs(t, f.Use(f.ctx, user("jane", "reset"), k.ID), sshkeys.ErrNotFound)
		assert.Equal(t, []string{"locked"}, f.names(t, "jane"))
		refused(t, f, user("jane", "reset"), 7)

		// who did it signs in and changes it first
		f = newFixture(t)
		f.add(t, "jane", "open", "")
		change(t, f, password(f), user("jane", "reset"), &users.User{Password: "theirs"})
		assert.Empty(t, f.names(t, "jane"))
		refused(t, f, user("jane", "theirs"), 8)
		assert.Equal(t, []string{"jane 7"}, f.ended)

		// the user's own change is none of this
		f = newFixture(t)
		k = f.add(t, "jane", "open", "")
		change(t, f, password(f), user("jane", "old"), &users.User{Password: "mine"})
		change(t, f, google(f), user("jane", "mine"), &users.User{Password: "mine2"})
		require.NoError(t, f.Use(f.ctx, user("jane", "mine2"), k.ID))
		assert.Empty(t, f.ended)
	})
	t.Run("a key without passphrase is refused when it is stored", func(t *testing.T) {
		f := newFixture(t)
		change(t, f, f.ctx, user("jane", "h"), &users.User{Password: "reset"})
		p, err := sshkeys.Prepare(t.Context(), "jane", sshkeys.Input{Name: "k", Generate: true})
		require.NoError(t, err)
		_, err = f.Add(f.ctx, user("jane", "reset"), p, 7)
		assert.ErrorIs(t, err, sshkeys.ErrPassphraseNeeded)
		p, err = sshkeys.Prepare(t.Context(), "jane", sshkeys.Input{Name: "k", Generate: true, Passphrase: "long enough"})
		require.NoError(t, err)
		_, err = f.Add(f.ctx, user("jane", "reset"), p, 7)
		assert.NoError(t, err)
	})
	t.Run("expired", func(t *testing.T) {
		f := newFixture(t)
		old := &users.User{Username: "jane", Password: "generated", PasswordExpired: &expired}
		refused(t, f, old, 7)
		// made valid without the user choosing one
		change(t, f, f.ctx, old, &users.User{PasswordExpired: &valid})
		refused(t, f, user("jane", "generated"), 7)

		f = newFixture(t)
		change(t, f, password(f), old, &users.User{Password: "mine", PasswordExpired: &valid})
		ok(t, f, user("jane", "mine"), 7)
		assert.Equal(t, []string{"jane 7"}, f.ended)
	})
}
