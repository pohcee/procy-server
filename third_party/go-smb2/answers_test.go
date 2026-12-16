package smb2

import (
	"encoding/binary"
	"fmt"
	"io"
	"math/rand/v2"
	"runtime"
	"testing"
	"time"

	"github.com/cloudsoda/go-smb2/internal/smb2"
	"github.com/cloudsoda/go-smb2/smbtest"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestCountOfWrittenBytes(t *testing.T) {
	for _, count := range []uint32{0, 11, 1 << 31} {
		_, f := mount(t, &smbtest.Server{Handle: func(r smbtest.Request) []byte {
			if r.Command == smbtest.Write {
				return smbtest.Encode(&smb2.WriteResponse{Count: count})
			}
			return strict()(r)
		}})
		intime(t, func() {
			_, err := f.WriteAt(make([]byte, 10), 0)
			assert.Error(t, err, count)
		})
	}
}

// Entries of a folder that lie upon each other would become a thousand times as much in memory as was sent.
func TestOverlappingEntries(t *testing.T) {
	const size, name = 64 << 10, 32 << 10
	_, f := mount(t, &smbtest.Server{Handle: func(r smbtest.Request) []byte {
		if r.Command != smbtest.QueryDirectory {
			return strict()(r)
		}
		b := make([]byte, size)
		for at := 0; at < size-name-200; at += 128 {
			binary.LittleEndian.PutUint32(b[at:], 128)
			binary.LittleEndian.PutUint32(b[at+60:], name)
		}
		return smbtest.Encode(&smb2.QueryDirectoryResponse{Output: smbtest.Bytes(b)})
	}})
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	intime(t, func() {
		_, err := f.readdir("*")
		assert.Error(t, err)
	})
	runtime.ReadMemStats(&after)
	assert.Less(t, after.TotalAlloc-before.TotalAlloc, uint64(1<<20))
}

// A list that never ends and has nothing in it isn't asked for forever.
func TestEmptyPartsOfList(t *testing.T) {
	_, f := mount(t, &smbtest.Server{Handle: func(r smbtest.Request) []byte {
		if r.Command != smbtest.QueryDirectory {
			return strict()(r)
		}
		entry := make([]byte, 106)
		entry[60], entry[104] = 2, '.'
		return smbtest.Encode(&smb2.QueryDirectoryResponse{Output: smbtest.Bytes(entry)})
	}})
	intime(t, func() {
		_, err := f.Readdir(10)
		assert.Error(t, err)
	})
}

// Whatever an answer says, it is an error at most.
func TestRandomAnswers(t *testing.T) {
	seed := uint64(time.Now().UnixNano())
	t.Log("seed", seed)
	for i := range 3000 {
		random := rand.New(rand.NewPCG(seed, uint64(i)))
		only := []uint16{smbtest.Negotiate, smbtest.SessionSetup, smbtest.TreeConnect, smbtest.Create, smbtest.Close, smbtest.Read,
			smbtest.Write, smbtest.Ioctl, smbtest.QueryDirectory, smbtest.QueryInfo, smbtest.SetInfo}[random.IntN(11)]
		server := &smbtest.Server{Dialect: []uint16{0x0210, 0x0302, 0x0311}[random.IntN(3)], Cipher: uint16(random.IntN(3)), Handle: anything}
		server.Change = func(r smbtest.Request, b []byte) []byte {
			if r.Command != only {
				return b
			}
			for range 1 + random.IntN(3) {
				at := 64 + random.IntN(len(b)-64)
				switch random.IntN(5) {
				case 0:
					b[at] = byte(random.Uint32())
				case 1:
					b[at] = 0xFF
				case 2:
					b[at] = 0
				case 3:
					b = b[:max(at, 65)]
				case 4:
					b[min(len(b)-1, 64+random.IntN(64))]++
				}
			}
			return b
		}
		done := make(chan any, 1)
		go func() {
			defer func() { done <- recover() }()
			useAll(t, server)
		}()
		select {
		case p := <-done:
			require.Nil(t, p, "%d %d command %d: %v", seed, i, only, p)
		case <-time.After(5 * time.Second):
			t.Fatal("still running", seed, i, "command", only)
		}
	}
}

// anything is strict, and also reads and writes and has a link.
func anything(r smbtest.Request) []byte {
	switch r.Command {
	case smbtest.Read:
		return smbtest.Encode(&smb2.ReadResponse{Data: make([]byte, 10)})
	case smbtest.Write:
		return smbtest.Encode(&smb2.WriteResponse{Count: 10})
	case smbtest.SetInfo:
		return smbtest.Encode(&smb2.SetInfoResponse{})
	case smbtest.QueryDirectory:
		b := make([]byte, 0, 1000)
		for i := range 5 {
			entry := make([]byte, 112)
			entry[60], entry[104] = 2, 'a'+byte(i)
			if i < 4 {
				entry[0] = 112
			}
			b = append(b, entry...)
		}
		return smbtest.Encode(&smb2.QueryDirectoryResponse{Output: smbtest.Bytes(b)})
	}
	return strict()(r)
}

func useAll(t *testing.T, server *smbtest.Server) {
	client := server.Dial(t)
	defer client.Close()
	d := &Dialer{Negotiator: Negotiator{RequireMessageSigning: true}, Initiator: &NTLMInitiator{User: "user", Password: "password"}}
	session, err := d.DialConn(t.Context(), client, "nas")
	if err != nil {
		return
	}
	share, err := session.Mount("data")
	if err != nil {
		return
	}
	_, _ = share.Stat("a")
	f, err := share.OpenWith("a", OpenOptions{Access: AccessRead})
	if err != nil {
		return
	}
	_, _ = f.Stat()
	_, _ = f.Statfs()
	_, _ = f.Readdir(10)
	_, _ = f.ReadAt(make([]byte, 10), 0)
	_, _ = f.WriteAt(make([]byte, 10), 0)
	_, _ = f.Seek(0, io.SeekEnd)
	_, _ = share.Readlink("a")
	_ = f.Rename("b", true)
	_ = f.Close()
	_ = fmt.Sprint(f)
}
