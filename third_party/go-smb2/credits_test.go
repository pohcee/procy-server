package smb2

import (
	"encoding/binary"
	"sync"
	"testing"

	"github.com/cloudsoda/go-smb2/internal/smb2"
	"github.com/cloudsoda/go-smb2/smbtest"
	"github.com/stretchr/testify/require"
)

// strict answers like a server that checks, as they must (MS-SMB2 3.3.5.2.5), that a request was paid for with enough
// credits for its answer. It has one folder with one file.
func strict() func(smbtest.Request) []byte {
	return func(r smbtest.Request) []byte {
		head, data := smb2.PacketCodec(r.Packet), r.Packet[64:]
		le := binary.LittleEndian
		var size uint32
		switch r.Command {
		case smbtest.QueryInfo:
			size = le.Uint32(data[4:])
		case smbtest.QueryDirectory:
			size = le.Uint32(data[28:])
		}
		if int(head.CreditCharge()) < (int(size)-1)/65536+1 {
			return smbtest.Refuse(smbtest.StatusInvalid)
		}
		switch r.Command {
		case smbtest.Create:
			return smbtest.Encode(&smb2.CreateResponse{CreationTime: &smb2.Filetime{}, LastAccessTime: &smb2.Filetime{},
				LastWriteTime: &smb2.Filetime{}, ChangeTime: &smb2.Filetime{}, FileId: &smb2.FileId{Persistent: [8]byte{1}}})
		case smbtest.Close:
			return smbtest.Encode(&smb2.CloseResponse{CreationTime: &smb2.Filetime{}, LastAccessTime: &smb2.Filetime{},
				LastWriteTime: &smb2.Filetime{}, ChangeTime: &smb2.Filetime{}})
		case smbtest.QueryInfo:
			return smbtest.Encode(&smb2.QueryInfoResponse{Output: smbtest.Bytes(make([]byte, 100))})
		case smbtest.QueryDirectory:
			entry := make([]byte, 106)
			entry[60], entry[104] = 2, 'a'
			return smbtest.Encode(&smb2.QueryDirectoryResponse{Output: smbtest.Bytes(entry)})
		}
		return nil
	}
}

// With many requests at once, there aren't always enough credits for the largest answer.
func TestAsksForNoMoreThanWasPaidFor(t *testing.T) {
	session, err := signIn(t, &smbtest.Server{Handle: strict()}, true)
	require.NoError(t, err)
	share, err := session.Mount("data")
	require.NoError(t, err)
	var wg sync.WaitGroup
	for range 16 {
		wg.Go(func() {
			for range 50 {
				f, err := share.Open("a")
				if !assertNoError(t, err) {
					return
				}
				_, err = f.Stat()
				assertNoError(t, err)
				_, err = f.readdir("*")
				assertNoError(t, err)
				_ = f.Close()
			}
		})
	}
	wg.Wait()
}

func assertNoError(t *testing.T, err error) bool {
	if err != nil && !t.Failed() {
		t.Error(err)
	}
	return err == nil
}
