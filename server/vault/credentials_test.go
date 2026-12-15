package vault

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/share/tenant"
)

func newPassphraseSqliteManager(t *testing.T) *Manager {
	t.Helper()
	path := filepath.Join(t.TempDir(), "vault.sqlite.db")
	m := NewManager(NewStatefulDbProviderFactory(
		func() (DbProvider, error) { return openTestSqliteProvider(fileConfig(path), testLog) },
		&NotInitDbProvider{},
	), &Aes256PassManager{}, testLog)
	t.Cleanup(func() { _ = m.Close() })
	return m
}

func TestEncryptDecrypt(t *testing.T) {
	a, b := ctxFor("a"), ctxFor("b")
	plain := []byte("s3cret")

	t.Run("passphrase", func(t *testing.T) {
		m := newPassphraseSqliteManager(t)
		_, err := m.Encrypt(a, plain)
		assert.Equal(t, ErrLocked, err, "never set up")
		require.NoError(t, m.Init(a, "passwordA1"))
		encoded, err := m.Encrypt(a, plain)
		require.NoError(t, err)
		assert.NotContains(t, encoded, "s3cret")
		got, err := m.Decrypt(a, encoded)
		require.NoError(t, err)
		assert.Equal(t, plain, got)

		_, err = m.Decrypt(b, encoded)
		assert.Equal(t, ErrLocked, err, "another tenant's vault")
		require.NoError(t, m.Lock(a))
		_, err = m.Encrypt(a, plain)
		assert.Equal(t, ErrLocked, err)
		_, err = m.Decrypt(a, encoded)
		assert.Equal(t, ErrLocked, err)
		_, err = m.Encrypt(context.Background(), plain)
		assert.ErrorIs(t, err, tenant.ErrMissing)
	})

	t.Run("managed", func(t *testing.T) {
		m := newManagedSqliteManager(t, newFakeKeys())
		encoded, err := m.Encrypt(a, plain)
		require.NoError(t, err)
		got, err := m.Decrypt(a, encoded)
		require.NoError(t, err)
		assert.Equal(t, plain, got)
		_, err = m.Decrypt(b, encoded)
		assert.Equal(t, errManagedCrypto, err, "another tenant's key")
	})
}

func TestGetByKeyAndClientIDs(t *testing.T) {
	a, b := ctxFor("a"), ctxFor("b")
	ops, dev := UserDataProviderMock{UsernameToGive: "u", GroupsToGive: []string{"ops"}}, UserDataProviderMock{UsernameToGive: "v", GroupsToGive: []string{"dev"}}
	m := newPassphraseSqliteManager(t)

	nothing := func(ctx context.Context) {
		t.Helper()
		_, found, err := m.GetByKey(ctx, "ssh-user", "c1", ops)
		require.NoError(t, err)
		assert.False(t, found)
		ids, err := m.ClientIDsWithKey(ctx, "ssh-user")
		require.NoError(t, err)
		assert.Empty(t, ids)
	}
	nothing(a) // never set up, no database file
	_, _, err := m.GetByKey(context.Background(), "ssh-user", "c1", ops)
	assert.ErrorIs(t, err, tenant.ErrMissing)
	_, err = m.ClientIDsWithKey(context.Background(), "ssh-user")
	assert.ErrorIs(t, err, tenant.ErrMissing)

	require.NoError(t, m.Init(a, "passwordA1"))
	nothing(a)
	nothing(b) // its database is open, but b's vault was never set up
	for _, v := range []*InputValue{
		{ClientID: "c2", Key: "ssh-user", Value: "root", Type: TextType},
		{ClientID: "c1", Key: "ssh-user", Value: "deploy", Type: TextType, RequiredGroup: "ops"},
		{ClientID: "c1", Key: "ssh-pass", Value: "p", Type: SecretType},
		{ClientID: "c3", Key: "ssh-pass", Value: "p", Type: SecretType},
		{ClientID: "c4", Key: "notes", Value: "n", Type: TextType},
		{ClientID: "", Key: "ssh-user", Value: "x", Type: TextType},
	} {
		_, err := m.Store(a, 0, v, ops)
		require.NoError(t, err)
	}

	val, found, err := m.GetByKey(a, "ssh-user", "c1", ops)
	require.NoError(t, err)
	assert.True(t, found)
	assert.Equal(t, "deploy", val.Value)
	assert.Equal(t, "ops", val.RequiredGroup)
	_, found, err = m.GetByKey(a, "ssh-user", "c1", dev)
	assert.Equal(t, ErrGroupAccess, err)
	assert.False(t, found)
	_, found, err = m.GetByKey(a, "ssh-user", "c3", ops)
	require.NoError(t, err)
	assert.False(t, found)

	ids, err := m.ClientIDsWithKey(a, "ssh-user", "ssh-pass")
	require.NoError(t, err)
	assert.Equal(t, []string{"c1", "c2", "c3"}, ids)
	nothing(b)

	require.NoError(t, m.Lock(a))
	_, _, err = m.GetByKey(a, "ssh-user", "c1", ops)
	assert.Equal(t, ErrLocked, err)
	_, err = m.ClientIDsWithKey(a, "ssh-user")
	assert.Equal(t, ErrLocked, err)
}
