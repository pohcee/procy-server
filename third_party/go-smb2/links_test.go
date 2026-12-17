package smb2

import (
	"os"
	"testing"

	"github.com/cloudsoda/go-smb2/internal/erref"
	"github.com/cloudsoda/go-smb2/internal/smb2"
	"github.com/cloudsoda/go-smb2/smbtest"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The server leaves it to us to follow links.
func TestFollowsLinks(t *testing.T) {
	for target, want := range map[string]string{
		"file": `dir\file\rest`, `..\other`: `other\rest`, `.\x\..\y`: `dir\y\rest`,
		`..\..\out`: "", // of the share
	} {
		for _, dialect := range []uint16{0x0302, 0x0311} {
			server := &smbtest.Server{Dialect: dialect, Handle: func(r smbtest.Request) []byte {
				req := smb2.CreateRequestDecoder(r.Packet[64:])
				if name := r.Packet[req.NameOffset():][:req.NameLength()]; string(name) != string(utf16("dir\\link\\rest")) {
					return strict()(r)
				}
				link := &smb2.SymbolicLinkErrorResponse{UnparsedPathLength: uint16(len(utf16(`\rest`))), Flags: smb2.SYMLINK_FLAG_RELATIVE,
					SubstituteName: target, PrintName: target}
				data := make([]byte, link.Size())
				link.Encode(data)
				return smbtest.RefuseWith(uint32(erref.STATUS_STOPPED_ON_SYMLINK), data, dialect)
			}}
			session, err := signIn(t, server, true)
			require.NoError(t, err)
			share, err := session.Mount("data")
			require.NoError(t, err)
			f, err := share.OpenWith(`dir\link\rest`, OpenOptions{})
			if want == "" {
				require.ErrorIs(t, err, os.ErrNotExist)
				continue
			}
			require.NoError(t, err, "%s %x", target, dialect)
			assert.Equal(t, want, f.Name())
		}
	}
}

func utf16(s string) (b []byte) {
	for _, c := range s {
		b = append(b, byte(c), 0)
	}
	return b
}
