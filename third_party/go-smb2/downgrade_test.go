package smb2

import (
	"encoding/binary"
	"testing"

	"github.com/cloudsoda/go-smb2/smbtest"
	"github.com/stretchr/testify/require"
)

// Before SMB 3.1.1, the first request and its answer aren't part of the keys, so whoever is in the middle can make both
// sides speak a version without encryption.
func TestDowngradeIsNoticed(t *testing.T) {
	for _, s := range []*smbtest.Server{
		{Dialect: 0x0210, RealDialect: 0x0302},
		{Dialect: 0x0302, Cipher: 1, RealDialect: 0x0300},
		{Dialect: 0x0302, RealDialect: 0x0302, Change: func(r smbtest.Request, b []byte) []byte {
			if r.Command == smbtest.Negotiate {
				b[64+24] |= 0x01 // another capability
			}
			return b
		}},
	} {
		session, err := signIn(t, s, true)
		require.NoError(t, err)
		_, err = session.Mount("data")
		require.ErrorIs(t, err, ErrInsecure)
	}
}

func TestAsksAgainWhatWasNegotiated(t *testing.T) {
	for _, s := range []*smbtest.Server{
		{Dialect: 0x0210}, // doesn't know the question, as old servers
		{Dialect: 0x0210, RealDialect: 0x0210},
		{Dialect: 0x0302, RealDialect: 0x0302, Cipher: 1},
	} {
		session, err := signIn(t, s, true)
		require.NoError(t, err)
		_, err = session.Mount("data")
		require.NoError(t, err)
		rs := s.Requests()
		first, again := rs[0].Packet[64:], rs[len(rs)-1].Packet[64+56:]
		require.Equal(t, first[8:12], again[:4], "capabilities")
		require.Equal(t, first[12:28], again[4:20], "guid")
		require.Equal(t, first[4:6], again[20:22], "security mode")
		n := binary.LittleEndian.Uint16(first[2:])
		require.Equal(t, first[2:4], again[22:24])
		require.Equal(t, first[36:36+2*n], again[24:], "dialects")
	}
}
