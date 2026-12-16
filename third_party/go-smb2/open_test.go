package smb2

import (
	"testing"
	"time"

	"github.com/cloudsoda/go-smb2/internal/smb2"
	"github.com/cloudsoda/go-smb2/smbtest"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestOpenWith(t *testing.T) {
	server := &smbtest.Server{Handle: func(r smbtest.Request) []byte {
		if r.Command == smbtest.SetInfo {
			return smbtest.Encode(&smb2.SetInfoResponse{})
		}
		return strict()(r)
	}}
	session, err := signIn(t, server, true)
	require.NoError(t, err)
	share, err := session.Mount("data")
	require.NoError(t, err)
	assert.True(t, share.IsDisk())

	f, err := share.OpenWith("a/b", OpenOptions{Access: AccessWrite | AccessDelete, File: true})
	require.NoError(t, err)
	last := func() smbtest.Request { rs := server.Requests(); return rs[len(rs)-1] }
	create := smb2.CreateRequestDecoder(last().Packet[64:])
	assert.Zero(t, create.ShareAccess(), "nobody else")
	assert.EqualValues(t, smb2.FILE_OPEN, create.CreateDisposition())
	assert.EqualValues(t, smb2.FILE_NON_DIRECTORY_FILE, create.CreateOptions())
	assert.EqualValues(t, smb2.FILE_WRITE_DATA|smb2.DELETE, create.DesiredAccess())

	require.NoError(t, f.Rename("c", false))
	assert.EqualValues(t, 0, last().Packet[64+32])
	require.NoError(t, f.Rename("c", true))
	assert.EqualValues(t, 1, last().Packet[64+32])
	require.NoError(t, f.DeleteOnClose(true))
	assert.EqualValues(t, 1, last().Packet[64+32])
	at := time.Unix(1797405547, 123456700)
	require.NoError(t, f.SetTime(at, AttributeArchive))
	info := smb2.FileBasicInformationDecoder(last().Packet[64+32:])
	assert.Equal(t, at.UnixNano(), info.LastWriteTime().Nanoseconds())
	assert.Zero(t, info.CreationTime().LowDateTime())

	_, err = share.OpenWith("new", OpenOptions{Access: AccessWrite, Share: ShareRead, Create: true, NoFollow: true, Attributes: AttributeHidden})
	require.NoError(t, err)
	create = smb2.CreateRequestDecoder(last().Packet[64:])
	assert.EqualValues(t, ShareRead, create.ShareAccess())
	assert.EqualValues(t, smb2.FILE_CREATE, create.CreateDisposition())
	assert.EqualValues(t, smb2.FILE_OPEN_REPARSE_POINT, create.CreateOptions())
}
