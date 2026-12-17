package smb

import (
	"context"
	"errors"
	"math"
	"net"
	"os"
	"strings"
	"testing"
	"time"

	smb2 "github.com/cloudsoda/go-smb2"
	"github.com/cloudsoda/go-smb2/smbtest"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/server/drives"
	"github.com/pohcee/procy-server/server/drives/drivestest"
)

var login = Login{"user", "password"}

// folder answers for a share that is a folder with these entries. More answers before it does.
func folder(entries []smbtest.Listed, more func(smbtest.Request) []byte) func(smbtest.Request) []byte {
	listed := false
	return func(r smbtest.Request) []byte {
		if more != nil {
			if b := more(r); b != nil {
				return b
			}
		}
		switch r.Command {
		case smbtest.Create:
			if r.Name() == "" {
				return smbtest.Opened(smbtest.AttributeDirectory, 0)
			}
			return smbtest.Opened(0, 5)
		case smbtest.Close:
			return smbtest.Closed()
		case smbtest.QueryDirectory:
			if listed {
				return smbtest.Refuse(0x80000006) // no more files
			}
			listed = true
			return smbtest.List(entries...)
		}
		return nil
	}
}

func open(t *testing.T, server *smbtest.Server) *Storage {
	t.Helper()
	if server.Handle == nil {
		server.Handle = folder(nil, nil)
	}
	s, err := Dial(t.Context(), server.Dial(t), "nas", "data", "", login)
	require.NoError(t, err)
	return s
}

func TestSignIn(t *testing.T) {
	for name, c := range map[string]struct {
		server   *smbtest.Server
		share    string
		login    Login
		want     error
		contains string
	}{
		"good":           {&smbtest.Server{}, "data", login, nil, ""},
		"C$":             {&smbtest.Server{}, "C$", login, nil, ""},
		"wrong password": {&smbtest.Server{}, "data", Login{"user", "wrong"}, ErrWrongPassword, ""},
		"locked":         {&smbtest.Server{SignInStatus: 0xC0000234}, "data", login, ErrSignIn, "locked"},
		"expired":        {&smbtest.Server{SignInStatus: 0xC0000071}, "data", login, ErrSignIn, "expired"},
		"not allowed":    {&smbtest.Server{SignInStatus: 0xC000015B}, "data", login, ErrSignIn, "right"},
		"something else": {&smbtest.Server{SignInStatus: 0xC0001234}, "data", login, ErrSignIn, "0xC0001234"},
		"access denied":  {&smbtest.Server{SignInStatus: 0xC0000022}, "data", login, ErrSignIn, ""},
		"guest":          {&smbtest.Server{LastFlags: smbtest.FlagGuest}, "data", login, ErrInsecure, "guest"},
		"nobody":         {&smbtest.Server{LastFlags: smbtest.FlagNull}, "data", login, ErrInsecure, "guest"},
		"not signed":     {&smbtest.Server{NoSession: true}, "data", login, ErrInsecure, "sign"},
		"hijacked guest": {&smbtest.Server{NoSession: true, LastFlags: smbtest.FlagGuest}, "data", login, ErrInsecure, ""},
		"older version":  {&smbtest.Server{Dialect: 0x0210, RealDialect: 0x0302}, "data", login, ErrInsecure, ""},
		"no share":       {&smbtest.Server{TreeStatus: smbtest.StatusBadNetworkName}, "data", login, ErrShareNotFound, ""},
		"denied":         {&smbtest.Server{TreeStatus: 0xC0000022}, "data", login, ErrDenied, "may not use this share"},
		"denied C$":      {&smbtest.Server{TreeStatus: 0xC0000022}, "C$", login, ErrDenied, "local administrators"},
		"pipe":           {&smbtest.Server{ShareType: 2}, "IPC$", login, ErrShareNotFound, ""},
		"printer":        {&smbtest.Server{ShareType: 3}, "printer", login, ErrShareNotFound, "printer"},
	} {
		t.Run(name, func(t *testing.T) {
			c.server.Handle = folder(nil, nil)
			conn := c.server.Dial(t)
			s, err := Dial(t.Context(), conn, "nas", c.share, "", c.login)
			if c.want == nil {
				require.NoError(t, err)
				require.NoError(t, s.Close())
				return
			}
			var e *Error
			require.ErrorAs(t, err, &e)
			assert.Equal(t, c.want, e.Kind)
			assert.Contains(t, e.Message, c.contains)
			_, err = conn.Write([]byte{0})
			assert.Error(t, err, "the connection is closed")
		})
	}
}

func TestNames(t *testing.T) {
	for name, want := range map[string][2]string{
		"user": {"user", ""}, `CORP\user`: {"user", "CORP"}, `.\user`: {"user", ""}, "user@corp.example": {"user@corp.example", ""},
	} {
		user, domain := splitUser(name)
		assert.Equal(t, want, [2]string{user, domain})
	}
	for host, want := range map[string]string{
		"nas": "nas", "192.0.2.1": "192.0.2.1", "": "localhost", "2001:db8::1": "2001-db8--1.ipv6-literal.net",
		"[fe80::1%eth0]": "fe80--1seth0.ipv6-literal.net",
	} {
		assert.Equal(t, want, serverName(host))
	}
	assert.LessOrEqual(t, len(partName(strings.Repeat("文", 80))), 255)
	assert.True(t, strings.HasPrefix(partName("a"), ".a."))
}

// A server that doesn't answer doesn't hold up anybody whose time is over.
func TestDialEnds(t *testing.T) {
	server := &smbtest.Server{Change: func(r smbtest.Request, b []byte) []byte {
		if r.Command == smbtest.SessionSetup {
			return nil
		}
		return b
	}}
	ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer cancel()
	_, err := Dial(ctx, server.Dial(t), "nas", "data", "", login)
	require.ErrorIs(t, err, context.DeadlineExceeded)
}

func TestHostileNames(t *testing.T) {
	entries := []smbtest.Listed{{Name: ".."}, {Name: "a/b"}, {Name: `..\b`}, {Name: "nu\x00l"}, {Name: ""}, {Name: "good"},
		{Name: "folder", Attributes: smbtest.AttributeDirectory},
		{Name: "elsewhere", Attributes: smbtest.AttributeReparsePoint, Tag: tagDFS},
		{Name: "link", Attributes: smbtest.AttributeReparsePoint, Tag: smbtest.TagSymlink},
		{Name: "broken", Attributes: smbtest.AttributeReparsePoint, Tag: smbtest.TagSymlink}}
	s := open(t, &smbtest.Server{Handle: folder(entries, func(r smbtest.Request) []byte {
		if r.Command == smbtest.Create && r.Name() == "broken" {
			return smbtest.Refuse(0xC0000034)
		}
		return nil
	})})
	assert.Equal(t, []string{"folder", "good", "link"}, drivestest.Names(t, s, ""))
}

// What was opened for somebody who has left meanwhile is closed, and a new file deleted.
func TestLateAnswers(t *testing.T) {
	late := make(chan struct{})
	server := &smbtest.Server{}
	server.Handle = folder(nil, func(r smbtest.Request) []byte {
		if r.Command == smbtest.Create && strings.HasSuffix(r.Name(), ".part") {
			<-late
		} else if r.Command == smbtest.Create && r.Name() == "new" {
			return smbtest.Refuse(0xC0000034)
		}
		return nil
	})
	s := open(t, server)
	ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer cancel()
	_, err := s.Create(ctx, "new", 1, 0, nil)
	require.ErrorIs(t, err, context.DeadlineExceeded)
	before := len(server.Requests())
	close(late)
	assert.Eventually(t, func() bool {
		later := server.Requests()[before:]
		return len(later) == 2 && later[0].Command == smbtest.SetInfo && later[1].Command == smbtest.Close
	}, 2*time.Second, 10*time.Millisecond)
	assert.Empty(t, s.slots)
}

// A panic in the library costs this drive, and not the process.
func TestPanicEndsStorage(t *testing.T) {
	s := open(t, &smbtest.Server{})
	_, err := run(t.Context(), s, func() (int, error) { panic("test") }, nil)
	var crash *drives.CrashError
	require.ErrorAs(t, err, &crash)
	<-s.Done()
	_, err = s.Stat(t.Context(), "a")
	assert.Equal(t, drives.CodeFailed, drivestest.Code(err))
}

// A session that the server has ended is of no use.
func TestSessionEnds(t *testing.T) {
	s := open(t, &smbtest.Server{Handle: folder(nil, func(r smbtest.Request) []byte {
		if r.Command == smbtest.Create && r.Name() == "a" {
			return smbtest.Refuse(statusUserSessionDeleted)
		}
		return nil
	})})
	_, err := s.Stat(t.Context(), "a")
	assert.Equal(t, drives.CodeFailed, drivestest.Code(err))
	select {
	case <-s.Done():
	case <-time.After(time.Second):
		t.Fatal("still there")
	}
}

type blocks struct{ size, total, available uint64 }

func (b blocks) BlockSize() uint64           { return b.size }
func (b blocks) FragmentSize() uint64        { return 1 }
func (b blocks) TotalBlockCount() uint64     { return b.total }
func (b blocks) FreeBlockCount() uint64      { return 0 }
func (b blocks) AvailableBlockCount() uint64 { return b.available }

func TestSpace(t *testing.T) {
	total, free := space(blocks{4096, 1000, 10})
	assert.Equal(t, [2]int64{4096000, 40960}, [2]int64{total, free})
	total, free = space(blocks{math.MaxUint32 * 8, math.MaxUint64, math.MaxInt64})
	assert.Equal(t, [2]int64{1 << 62, 1 << 62}, [2]int64{total, free})
	total, _ = space(blocks{0, 5, 5})
	assert.Zero(t, total)
}

func TestErrorsAreKnown(t *testing.T) {
	s := open(t, &smbtest.Server{})
	other := errors.New("other")
	assert.Equal(t, other, s.explain(other))
	assert.NoError(t, s.explain(nil))
	// Who waits for an answer may hear that the connection has ended just before Done does.
	assert.Equal(t, errEnded, s.explain(&os.PathError{Op: "read", Err: &smb2.TransportError{Err: net.ErrClosed}}))
}
