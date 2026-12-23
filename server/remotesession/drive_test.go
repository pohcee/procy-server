package remotesession

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/ssh"

	"github.com/pohcee/procy-server/server/contain"
	"github.com/pohcee/procy-server/server/drives"
	"github.com/pohcee/procy-server/server/drives/drivestest"
)

// openers returns drives of both kinds that show st. The share wants the password "right".
func openers(st *drivestest.Memory) DriveOpeners {
	return DriveOpeners{
		OpenSFTP: func(_ context.Context, _ *ssh.Client, root string, _ func(*contain.Panic)) (drives.Storage, error) {
			switch root {
			case "/missing":
				return nil, &drives.Error{Code: drives.CodeNotFound}
			case "/none":
				return nil, errors.New("subsystem refused")
			}
			return st.Again(), nil
		},
		OpenSMB: func(_ context.Context, conn net.Conn, _ string, o DriveOptions, si SignIn) (drives.Storage, error) {
			go func() { _, _ = io.Copy(io.Discard, conn) }()
			switch {
			case o.Share == "missing":
				return nil, &Error{CodeShareNotFound, "There is no such share."}
			case si.Password != "right":
				return nil, &Refused{Said: "wrong password"}
			}
			return st.Again(), nil
		},
	}
}

func driveFrameOf(kind string, drive map[string]any) map[string]any {
	return map[string]any{"type": "open", "client_id": "client-1", "kind": kind, "drive": drive}
}

func (b *browser) ask(id byte, request string) {
	b.t.Helper()
	b.frame(1, id, []byte(request))
}

func (b *browser) frame(kind, id byte, payload []byte) {
	b.t.Helper()
	require.NoError(b.t, b.conn.WriteMessage(websocket.BinaryMessage, append([]byte{kind, 0, 0, 0, id}, payload...)))
}

func runDrives(t *testing.T, test func(*setup, *drivestest.Memory)) {
	st := drivestest.New()
	st.Put("a.txt", []byte("hello"), 5)
	run(t, Options{DriveOpeners: openers(st), MaxDrives: 3, MaxDrivesPerUser: 2}, func(s *setup) {
		s.device.shell = func(*terminal) { s.t.Error("a drive has no shell") }
		test(s, st)
	})
}

func TestDriveOverSFTP(t *testing.T) {
	runDrives(t, func(s *setup, st *drivestest.Memory) {
		p := s.page()
		p.send(driveFrameOf("sftp", map[string]any{"path": "/srv", "computer": "lap\x1b[31mtop\n" + strings.Repeat("x", 100), "mounted_as": "P:"}))
		ready := p.expect("ready")
		assert.Equal(t, "ubuntu", ready["username"])
		assert.Empty(t, ready["resume_token"])
		d := ready["drive"].(map[string]any)
		assert.Equal(t, ready["session_id"], d["id"])
		assert.EqualValues(t, 1, d["protocol"])
		assert.Equal(t, false, d["read_only"])
		assert.Equal(t, true, d["case_sensitive"])

		p.ask(1, `{"op":"read","path":"a.txt"}`)
		p.expectOutput("hello")
		p.expectOutput(`"mtime":5`)
		p.ask(2, `{"op":"put","path":"b.txt","size":3}`)
		p.frame(2, 2, []byte("abc"))
		p.frame(3, 2, nil)
		p.expectOutput(`"size":3`)
		p.send(map[string]any{"type": "state", "unsaved_files": 2, "unsaved_bytes": 99})
		time.Sleep(time.Second)

		list := s.m.Drives(testOwner.Tenant)
		require.Len(t, list, 1)
		assert.Equal(t, testOwner, list[0].Owner)
		assert.Equal(t, "laptop "+strings.Repeat("x", 57), list[0].Drive.Computer)
		assert.EqualValues(t, 5, list[0].Drive.BytesRead)
		assert.EqualValues(t, 3, list[0].Drive.BytesWritten)
		assert.Equal(t, 2, list[0].Drive.UnsavedFiles)
		assert.EqualValues(t, 99, list[0].Drive.UnsavedBytes)
		assert.Empty(t, s.m.Drives("other"))
		assert.False(t, s.m.EndDrive("other", list[0].SessionID))

		// Longer than anything that ends an idle terminal.
		time.Sleep(50 * time.Hour)
		p.ask(3, `{"op":"stat","path":"a.txt"}`)
		p.expectOutput(`"size":5`)

		assert.True(t, s.m.EndDrive(testOwner.Tenant, list[0].SessionID))
		p.expectExit(ReasonDisconnected)
		ends := s.endings()
		require.Len(t, ends, 1)
		assert.EqualValues(t, 5, ends[0].info.Drive.BytesRead)
		assert.Equal(t, [][]drives.Change{{{Op: "put", Path: "b.txt", Size: 3}}}, s.backend.reported())
		closed, open := st.Closed()
		assert.True(t, closed)
		assert.Zero(t, open)
		assert.Empty(t, s.m.Drives(testOwner.Tenant))
	})
}

func TestDriveOverSMB(t *testing.T) {
	runDrives(t, func(s *setup, _ *drivestest.Memory) {
		s.device = nil
		s.backend.dial = func(context.Context) (io.ReadWriteCloser, error) {
			ours, _ := pipe()
			return ours, nil
		}
		s.backend.plan.SignIns = []SignIn{{CredentialID: 7, Username: `OFFICE\jane`, Password: "old", ReadOnly: true}}
		p := s.page()
		p.send(driveFrameOf("smb", map[string]any{"share": "projects", "path": `\sub\dir\`}))
		ask := p.expect("auth_required")
		assert.Equal(t, "refused", ask["reason"])
		assert.Equal(t, "wrong password", ask["said"])
		p.send(map[string]any{"type": "auth", "username": `OFFICE\jane`, "password": "right", "save": true})
		ready := p.expect("ready")
		assert.Equal(t, false, ready["drive"].(map[string]any)["read_only"], "that was for the saved password")
		assert.Equal(t, []saved{{`OFFICE\jane`, "right"}}, s.backend.saved)
		assert.Equal(t, "sub/dir", s.m.Drives(testOwner.Tenant)[0].Drive.Path)
		assert.Empty(t, s.backend.logins)
		p.send(map[string]any{"type": "disconnect"})
		p.expectExit(ReasonDisconnected)

		s.backend.plan.SignIns[0].Password = "right"
		p = s.page()
		p.send(driveFrameOf("smb", map[string]any{"share": "projects"}))
		ready = p.expect("ready")
		assert.Equal(t, true, ready["drive"].(map[string]any)["read_only"])
		p.ask(1, `{"op":"remove","path":"a.txt"}`)
		p.expectOutput("read_only")
	})
}

func TestDriveThatCannotBeOpened(t *testing.T) {
	runDrives(t, func(s *setup, _ *drivestest.Memory) {
		for _, tc := range []struct {
			kind, code string
			drive      map[string]any
		}{
			{"smb", CodeBadRequest, nil},
			{"smb", CodeBadRequest, map[string]any{"share": `a\b`}},
			{"smb", CodeBadRequest, map[string]any{"share": "a", "path": "../b"}},
			{"smb", CodeShareNotFound, map[string]any{"share": "missing"}},
			{"sftp", CodeBadRequest, map[string]any{"share": "a"}},
			{"sftp", CodeBadRequest, map[string]any{"path": "a\x00"}},
			{"sftp", CodePathNotFound, map[string]any{"path": "/missing"}},
			{"sftp", CodeSignInFailed, map[string]any{"path": "/none"}},
			{"nfs", CodeBadRequest, nil},
		} {
			p := s.page()
			p.send(driveFrameOf(tc.kind, tc.drive))
			p.expectError(tc.code)
			<-p.served
		}
		assert.Empty(t, s.backend.started)
		s.m.o.OpenSMB = nil
		p := s.page()
		p.send(driveFrameOf("smb", map[string]any{"share": "a"}))
		p.expectError(CodeDrivesUnavailable)
	})
}

func (s *setup) openDrive() (*browser, map[string]any) {
	s.t.Helper()
	p := s.page()
	p.send(driveFrameOf("sftp", nil))
	return p, p.expect("ready")
}

func TestLimitsOfDrives(t *testing.T) {
	runDrives(t, func(s *setup, _ *drivestest.Memory) {
		first, _ := s.openDrive()
		_, _ = s.openDrive()
		p := s.page()
		p.send(driveFrameOf("sftp", nil))
		p.expectError(CodeTooManySessions)
		first.drop()
		time.Sleep(time.Second)
		_, _ = s.openDrive()

		other := s.with(Owner{Tenant: "acme", Username: "joe"})
		for _, want := range []string{"ready", "error"} {
			q := s.connect(other)
			go q.readLoop()
			q.send(driveFrameOf("sftp", nil))
			q.expect(want)
		}
	})
}

func TestDriveCannotBeResumed(t *testing.T) {
	runDrives(t, func(s *setup, _ *drivestest.Memory) {
		_, ready := s.openDrive()
		q := s.page()
		q.send(resumeFrame(ready, 0))
		q.expectError(CodeResumeFailed)
		assert.Len(t, s.m.Drives(testOwner.Tenant), 1)
	})
}

func TestDriveEndsWithAccessDeviceOrServer(t *testing.T) {
	runDrives(t, func(s *setup, _ *drivestest.Memory) {
		p, _ := s.openDrive()
		s.backend.setAuthorize(errors.New("no"))
		p.expectExit(ReasonAccessLost)
		s.backend.setAuthorize(nil)

		p, _ = s.openDrive()
		s.device.cut()
		p.expectExit(ReasonDeviceOffline)

		p, _ = s.openDrive()
		s.m.Close()
		p.expectExit(ReasonServerStopping)
	})
}

// What has arrived completely is saved although the computer has gone, over a connection that lives until then.
func TestDriveFinishesSaving(t *testing.T) {
	runDrives(t, func(s *setup, st *drivestest.Memory) {
		began := make(chan struct{})
		st.OnCommit = func(string) error { close(began); time.Sleep(20 * time.Second); return nil }
		p, _ := s.openDrive()
		p.ask(1, `{"op":"put","path":"b","size":3}`)
		p.frame(2, 1, []byte("abc"))
		p.frame(3, 1, nil)
		<-began
		p.drop()
		time.Sleep(time.Second)
		assert.Empty(t, s.m.Drives(testOwner.Tenant), "gone from the list at once")
		assert.Empty(t, s.backend.endings(), "but it isn't over")
		time.Sleep(time.Minute)
		is, _ := st.Get("b")
		assert.Equal(t, "abc", string(is))
		ends := s.backend.endings()
		require.Len(t, ends, 1)
		assert.Equal(t, ReasonConnectionLost, ends[0].reason)
		assert.Len(t, s.backend.reported(), 1)
	})
}

func TestDriveWithPanicOrBadFrames(t *testing.T) {
	runDrives(t, func(s *setup, st *drivestest.Memory) {
		p, _ := s.openDrive()
		p.frame(9, 1, nil) // ignored: there is no such request
		p.ask(1, `{`)
		p.expectError(CodeBadRequest)

		st.OnRead = func(string, int64, int) error { panic("boom") }
		p, _ = s.openDrive()
		p.ask(1, `{"op":"read","path":"a.txt"}`)
		p.expectExit(ReasonConnectionLost)
	})
}

func TestChangesAreReportedInParts(t *testing.T) {
	runDrives(t, func(s *setup, _ *drivestest.Memory) {
		p, _ := s.openDrive()
		for i := range 150 {
			p.ask(1, fmt.Sprintf(`{"op":"mkdir","path":"d%d"}`, i))
			p.expectOutput("{}")
		}
		time.Sleep(time.Minute)
		n, sizes := 0, []int{}
		for _, part := range s.backend.reported() {
			assert.LessOrEqual(t, len(part), 100)
			n += len(part)
			sizes = append(sizes, len(part))
		}
		assert.Equal(t, 150, n)
		// a full entry as soon as there is one, the rest at the next tick: never a sliver in between
		assert.Equal(t, []int{100, 50}, sizes)
	})
}

// A large frame is more than a browser may send.
func TestLargeFramesOnlyForDrives(t *testing.T) {
	runDrives(t, func(s *setup, _ *drivestest.Memory) {
		p, _ := s.openDrive()
		p.ask(1, `{"op":"put","path":"b","size":262144}`)
		p.frame(2, 1, make([]byte, 256<<10))
		p.frame(3, 1, nil)
		p.expectOutput(`"size":262144`)
	})
}

// A drive whose device has stalled has ended, but still holds memory.
func TestDriveKeepsItsPlaceUntilItIsOver(t *testing.T) {
	runDrives(t, func(s *setup, st *drivestest.Memory) {
		reading, hold := make(chan struct{}, 2), make(chan struct{})
		st.OnRead = func(string, int64, int) error { reading <- struct{}{}; <-hold; return nil }
		for range 2 {
			p, _ := s.openDrive()
			p.ask(1, `{"op":"read","path":"a.txt"}`)
			<-reading
			p.drop()
		}
		time.Sleep(time.Second)
		assert.Empty(t, s.m.Drives(""))
		p := s.page()
		p.send(driveFrameOf("sftp", nil))
		p.expectError(CodeTooManySessions)
		close(hold)
		time.Sleep(time.Second)
		_, _ = s.openDrive()
	})
}

func TestLimitOfDrivesOfAnOrganization(t *testing.T) {
	run(t, Options{DriveOpeners: openers(drivestest.New()), MaxDrivesPerTenant: 1}, func(s *setup) {
		_, _ = s.openDrive()
		for want, owner := range map[string]Owner{"error": {Tenant: testOwner.Tenant, Username: "joe"}, "ready": {Tenant: "other", Username: "joe"}} {
			q := s.connect(s.with(owner))
			go q.readLoop()
			q.send(driveFrameOf("sftp", nil))
			q.expect(want)
		}
	})
}

// A drive may be open for weeks, so it ends when its saved credential is changed or taken away.
func TestDriveEndsWithItsCredential(t *testing.T) {
	runDrives(t, func(s *setup, _ *drivestest.Memory) {
		p, _ := s.openDrive()
		set := func(err error) {
			s.backend.emu.Lock()
			defer s.backend.emu.Unlock()
			s.backend.credErr = err
		}
		set(errors.New("the database doesn't answer for a moment"))
		time.Sleep(s.m.o.AuthorizeEvery + time.Second)
		set(nil)
		time.Sleep(time.Hour)
		assert.Len(t, s.m.Drives(""), 1)
		set(&Error{CodeCredentialNotFound, "It was changed."})
		p.expectExit(ReasonAccessLost)
		s.backend.emu.Lock()
		defer s.backend.emu.Unlock()
		used := s.backend.checked[0]
		assert.Equal(t, []any{int64(7), "ubuntu", true}, []any{used.CredentialID, used.Username, used.Typed})
	})
}

func TestNoKeysAreAddedThroughADrive(t *testing.T) {
	runDrives(t, func(s *setup, _ *drivestest.Memory) {
		p, _ := s.openDrive()
		p.send(map[string]any{"type": "add_key", "key_id": 3})
		assert.Equal(t, "failed", p.expect("key_added")["result"])
	})
}
