package smb2

import (
	"testing"

	"github.com/cloudsoda/go-smb2/smbtest"
	"github.com/stretchr/testify/require"
)

func signIn(t *testing.T, s *smbtest.Server, signing bool) (*Session, error) {
	t.Helper()
	d := &Dialer{Negotiator: Negotiator{RequireMessageSigning: signing}, Initiator: &NTLMInitiator{User: "user", Password: "password"}}
	return d.DialConn(t.Context(), s.Dial(t), "nas")
}

func TestSignIn(t *testing.T) {
	for _, dialect := range []uint16{0x0202, 0x0210, 0x0300, 0x0302, 0x0311} {
		s, err := signIn(t, &smbtest.Server{Dialect: dialect}, true)
		require.NoError(t, err, "%x", dialect)
		_, err = s.Mount("data")
		require.NoError(t, err, "%x", dialect)
	}
}

// Whoever is in the middle can write the answers to a sign-in, and so could turn signing off.
func TestGuestIsRefusedWhenSigningIsRequired(t *testing.T) {
	for _, flag := range []uint16{smbtest.FlagGuest, smbtest.FlagNull} {
		for _, s := range []*smbtest.Server{
			{FirstFlags: flag},
			{LastFlags: flag},
			{LastFlags: flag, NoSession: true},
			{LastFlags: flag, NoSession: true, Dialect: 0x0210},
		} {
			_, err := signIn(t, s, true)
			require.ErrorIs(t, err, ErrInsecure, "%+v", s.LastFlags)
		}
		session, err := signIn(t, &smbtest.Server{LastFlags: flag, NoSession: true}, false)
		require.NoError(t, err)
		_, err = session.Mount("data")
		require.NoError(t, err)
	}
}

// Nor can anybody go on without the password.
func TestMissingSignature(t *testing.T) {
	session, err := signIn(t, &smbtest.Server{NoSession: true}, true)
	require.NoError(t, err)
	_, err = session.Mount("data")
	require.ErrorIs(t, err, ErrInsecure)
}
