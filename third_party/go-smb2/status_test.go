package smb2

import (
	"slices"
	"testing"

	"github.com/cloudsoda/go-smb2/smbtest"
	"github.com/stretchr/testify/require"
)

// A server may refuse a sign-in at once.
func TestStatusOfRefusedSignIn(t *testing.T) {
	for _, server := range []*smbtest.Server{
		{SignInStatus: 0xC0000418}, // STATUS_NTLM_BLOCKED
		{Change: func(r smbtest.Request, b []byte) []byte {
			if r.Command == smbtest.SessionSetup {
				refusal := smbtest.Refuse(0xC0000418)
				return slices.Concat(b[:8], refusal[8:12], b[12:64], refusal[64:])
			}
			return b
		}},
	} {
		_, err := signIn(t, server, true)
		var status *ResponseError
		require.ErrorAs(t, err, &status)
		require.EqualValues(t, uint32(0xC0000418), status.Code)
	}
}
