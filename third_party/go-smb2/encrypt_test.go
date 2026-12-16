package smb2

import (
	"testing"

	"github.com/cloudsoda/go-smb2/smbtest"
	"github.com/stretchr/testify/require"
)

func TestEncryptsWheneverPossible(t *testing.T) {
	for _, c := range []struct {
		dialect, cipher uint16
		encrypted       bool
	}{
		{0x0311, 2, true}, {0x0311, 1, true}, {0x0311, 0, false},
		{0x0302, 1, true}, {0x0300, 1, true}, {0x0300, 0, false},
		{0x0210, 0, false}, {0x0202, 0, false},
	} {
		server := &smbtest.Server{Dialect: c.dialect, Cipher: c.cipher}
		session, err := signIn(t, server, true)
		require.NoError(t, err, "%+v", c)
		require.Equal(t, c.encrypted, session.Encrypted(), "%+v", c)
		share, err := session.Mount("data")
		require.NoError(t, err, "%+v", c)
		require.Equal(t, c.encrypted, share.Encrypted(), "%+v", c)
		for _, r := range server.Requests() {
			if r.Command != smbtest.Negotiate && r.Command != smbtest.SessionSetup {
				require.Equal(t, c.encrypted, r.Encrypted, "%+v", c)
			}
		}
	}
}

// A server that asks for encryption without having agreed to it must not make us use keys that there aren't.
func TestEncryptionWithoutCipher(t *testing.T) {
	for _, dialect := range []uint16{0x0210, 0x0300, 0x0311} {
		_, err := signIn(t, &smbtest.Server{Dialect: dialect, LastFlags: smbtest.FlagEncrypt}, true)
		require.Error(t, err, "%x", dialect)
	}
}

func TestShareAsksForEncryptionWithoutCipher(t *testing.T) {
	session, err := signIn(t, &smbtest.Server{Dialect: 0x0210, Change: func(r smbtest.Request, b []byte) []byte {
		if r.Command == smbtest.TreeConnect {
			b[64+5] = 0x80 // SMB2_SHAREFLAG_ENCRYPT_DATA
		}
		return b
	}}, true)
	require.NoError(t, err)
	_, err = session.Mount("data")
	require.Error(t, err)
}
