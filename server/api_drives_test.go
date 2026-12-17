package chserver

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/server/auditlog"
	"github.com/pohcee/procy-server/server/chconfig"
	"github.com/pohcee/procy-server/server/credentials"
	"github.com/pohcee/procy-server/server/drivelist"
	"github.com/pohcee/procy-server/server/remotesession"
	"github.com/pohcee/procy-server/share/query"
)

func smbInput(share, username, pw string) credentials.Input {
	return credentials.Input{Type: credentials.TypeSMB, Username: username, SecretKind: credentials.SecretPassword, Password: pw,
		Settings: credentials.Settings{Share: share}}
}

func driveOn(share string) *remotesession.DriveOptions {
	return &remotesession.DriveOptions{Share: share}
}

func TestDriveTargetAndSignIn(t *testing.T) {
	a := newTerminalAPI(t)
	device := remotesession.Target{Host: "127.0.0.1", Port: 445}
	nas := remotesession.Target{Host: "nas", Port: 445}
	open := func(share string) remotesession.Open {
		return remotesession.Open{Kind: remotesession.KindSMB, Drive: driveOn(share)}
	}

	a.create("vault", "c1", password("ssh-user", "pw1"))
	desktop := credentials.Input{Type: credentials.TypeRDP, Username: "jane", Domain: "OFFICE", SecretKind: credentials.SecretPassword, Password: "pw2"}
	own := a.create("vault", "c1", desktop)
	desktop.Settings.Host = "other-pc"
	elsewhere := a.create("vault", "c1", desktop)

	p := a.plan("tunnels", open("docs"))
	assert.Equal(t, device, p.Target)
	assert.Equal(t, []string{`OFFICE\jane:pw2`}, names(p), "the desktop's password is that of the device's shares too")
	p = a.plan("tunnels", remotesession.Open{Kind: remotesession.KindSMB, CredentialID: own.ID, Drive: driveOn("docs")})
	assert.Equal(t, device, p.Target)
	_, err := a.prepare("tunnels", remotesession.Open{Kind: remotesession.KindSMB, CredentialID: elsewhere.ID, Drive: driveOn("docs")})
	requireCode(t, remotesession.CodeCredentialNotFound, err)
	o := open("docs")
	o.Host = "other-pc"
	assert.Empty(t, a.plan("tunnels", o).SignIns, "never to another machine")

	in := smbInput("projects", "reader", "pw3")
	in.Settings.Host, in.Settings.ReadOnly, in.Domain = "nas", true, "OFFICE"
	projects := a.create("vault", "c1", in)
	in = smbInput("", "any", "pw4")
	in.Settings.Host = "nas"
	a.create("vault", "c1", in)

	assert.Equal(t, device, a.plan("tunnels", open("projects")).Target, "a drive without an address is the device's")
	o = open("Projects")
	o.Host = "NAS"
	p = a.plan("tunnels", o)
	assert.Equal(t, nas, p.Target)
	assert.Equal(t, []string{`OFFICE\reader:pw3`, "any:pw4"}, names(p))
	assert.True(t, p.SignIns[0].ReadOnly)
	assert.False(t, p.SignIns[1].ReadOnly)
	o.Drive = driveOn("private")
	assert.Equal(t, []string{"any:pw4"}, names(a.plan("tunnels", o)), "the other one is for its share only")
	_, err = a.prepare("root", remotesession.Open{Kind: remotesession.KindSMB, CredentialID: projects.ID, Drive: driveOn("private")})
	requireCode(t, remotesession.CodeCredentialWrongAddress, err)
	_, err = a.prepare("root", remotesession.Open{Kind: remotesession.KindSMB, KeyID: 1, Drive: driveOn("private")})
	requireCode(t, remotesession.CodeBadRequest, err)

	p = a.plan("tunnels", remotesession.Open{Kind: remotesession.KindSFTP})
	assert.Equal(t, remotesession.Target{Host: "127.0.0.1", Port: 22}, p.Target)
	assert.Equal(t, []string{"ssh-user:pw1"}, names(p))
	// terminals don't see shares
	assert.Equal(t, []string{"ssh-user:pw1"}, names(a.plan("tunnels", remotesession.Open{})))
}

func TestDriveChecksItsCredential(t *testing.T) {
	a := newTerminalAPI(t)
	in := smbInput("projects", "jane", "pw")
	in.Settings.Host = "nas"
	nas := a.create("vault", "c1", in)
	desktop := a.create("vault", "c1", credentials.Input{Type: credentials.TypeRDP, Username: "jane", SecretKind: credentials.SecretPassword, Password: "pw"})
	b := a.backend("tunnels")
	check := func(id int64, host, share string) error {
		return b.CheckCredential(storageTestCtx(), "c1", remotesession.KindSMB, remotesession.Target{Host: host, Port: 445},
			remotesession.SignIn{CredentialID: id, Username: "jane", Share: share, Typed: true})
	}
	require.NoError(t, check(nas.ID, "nas", "Projects"))
	require.NoError(t, check(desktop.ID, "127.0.0.1", "any"))
	requireCode(t, remotesession.CodeCredentialNotFound, check(nas.ID, "nas", "other"))

	path := fmt.Sprintf("/clients/c1/credentials/%d", nas.ID)
	in.SecretKind, in.Password, in.Settings.ReadOnly = "", "", true
	a.ok(http.StatusOK, "vault", http.MethodPut, path, in)
	requireCode(t, remotesession.CodeCredentialNotFound, check(nas.ID, "nas", "projects"))
	in.Settings.ReadOnly = false
	a.ok(http.StatusOK, "vault", http.MethodPut, path, in)
	require.NoError(t, check(nas.ID, "nas", "projects"))
	code, _ := a.do("vault", http.MethodDelete, path, nil)
	require.Less(t, code, 300)
	requireCode(t, remotesession.CodeCredentialNotFound, check(nas.ID, "nas", "projects"))
}

func TestDriveSavesItsSignIn(t *testing.T) {
	a := newTerminalAPI(t)
	b := a.backend("root")
	nas := remotesession.Target{Host: "nas", Port: 445}
	save := func(share, pw string) {
		t.Helper()
		require.NoError(t, b.Save(storageTestCtx(), "c1", remotesession.KindSMB, nas,
			remotesession.SignIn{Username: `OFFICE\jane`, Password: pw, Share: share}))
	}
	save("projects", "one")
	save("PROJECTS", "two")
	save("music", "three")
	list := a.list("root", "c1")
	require.Len(t, list, 2)
	assert.Equal(t, credentials.TypeSMB, list[0].Type)
	assert.Equal(t, "OFFICE", list[0].Domain)
	assert.Equal(t, "jane", list[0].Username)
	assert.Equal(t, credentials.Settings{Host: "nas", Share: "projects"}, list[0].Settings)
	assert.Equal(t, "music", list[1].Settings.Share)
}

func (a *credentialsAPI) list(user, clientID string) []credentials.Credential {
	a.t.Helper()
	var list []credentials.Credential
	require.NoError(a.t, json.Unmarshal(a.ok(http.StatusOK, user, http.MethodGet, "/clients/"+clientID+"/credentials", nil), &list))
	return list
}

func (a *terminalAPI) drives(user, path string) []drivelist.Drive {
	a.t.Helper()
	var list []drivelist.Drive
	require.NoError(a.t, json.Unmarshal(a.ok(http.StatusOK, user, http.MethodGet, path, nil), &list))
	return list
}

func (a *terminalAPI) driveAudit() []*auditlog.Entry {
	a.t.Helper()
	entries, err := a.repos.AuditLog.List(storageTestCtx(), &query.ListOptions{
		Sorts: []query.SortOption{{Column: "timestamp", IsASC: true}}, Pagination: &query.Pagination{Limit: "100", Offset: "0"}})
	require.NoError(a.t, err)
	return slices.DeleteFunc(entries, func(e *auditlog.Entry) bool { return e.Application != auditlog.ApplicationClientDrive })
}

// openDrive opens a folder of the SSH server as user, with the token in a header as procy-drive sends it.
func (a *terminalAPI) openDrive(user, folder string) (*page, map[string]any) {
	a.t.Helper()
	p, status := a.dial(user, "")
	require.Equal(a.t, http.StatusSwitchingProtocols, status)
	p.send(map[string]any{"type": "open", "client_id": "c1", "kind": "sftp",
		"drive": map[string]any{"path": folder, "computer": "laptop", "mounted_as": "P:"}})
	return p, p.next("", "ready")
}

func (p *page) request(id byte, json string, data ...string) {
	p.t.Helper()
	write := func(kind byte, payload string) {
		require.NoError(p.t, p.conn.WriteMessage(websocket.BinaryMessage, append([]byte{kind, 0, 0, 0, id}, payload...)))
	}
	write(1, json)
	for _, d := range data {
		write(2, d)
	}
	if len(data) > 0 {
		write(3, "")
	}
}

func TestDrive(t *testing.T) {
	a := newTerminalAPI(t)
	target := newSSHTarget(t, map[string]string{"deploy": "s3cret-pw"})
	a.device.addr = target.addr
	a.create("vault", "c1", password("deploy", "s3cret-pw"))
	folder := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(folder, "old.txt"), []byte("old contents"), 0o600))

	p, ready := a.openDrive("tunnels", folder)
	id := ready["session_id"].(string)
	p.request(1, `{"op":"read","path":"old.txt"}`)
	p.next("}}")
	assert.Contains(t, p.out, "old contents")
	p.request(2, `{"op":"put","path":"new.txt","size":5}`, "he", "llo")
	p.next("}}")
	is, err := os.ReadFile(filepath.Join(folder, "new.txt"))
	require.NoError(t, err)
	assert.Equal(t, "hello", string(is))

	list := a.drives("tunnels", "/clients/c1/drives")
	require.Len(t, list, 1)
	d := list[0]
	assert.Equal(t, id, d.ID)
	assert.Equal(t, []string{"c1", "sftp", "127.0.0.1", folder, "deploy", "tunnels", "laptop", "P:"},
		[]string{d.ClientID, d.Kind, d.Host, d.Path, d.Account, d.User, d.Computer, d.MountedAs})
	assert.EqualValues(t, 12, d.BytesRead)
	assert.EqualValues(t, 5, d.BytesWritten)
	assert.True(t, d.Encrypted)
	assert.Len(t, a.drives("root", "/drives"), 1)
	assert.Empty(t, a.drives("tunnels", "/clients/c2/drives"))
	for user, want := range map[string]int{"commands": http.StatusForbidden, "vault": http.StatusForbidden} {
		code, _ := a.do(user, http.MethodGet, "/clients/c1/drives", nil)
		assert.Equal(t, want, code, user)
		code, _ = a.do(user, http.MethodDelete, "/clients/c1/drives/"+id, nil)
		assert.Equal(t, want, code, user)
	}
	code, _ := a.do("vault-tunnels", http.MethodDelete, "/clients/c1/drives/"+id, nil)
	assert.Equal(t, http.StatusForbidden, code, "somebody else's")
	code, _ = a.do("root", http.MethodDelete, "/clients/c2/drives/"+id, nil)
	assert.Equal(t, http.StatusNotFound, code)

	code, _ = a.do("root", http.MethodDelete, "/clients/c1/drives/"+id, nil)
	assert.Equal(t, http.StatusNoContent, code)
	assert.Equal(t, "disconnected", p.next("", "exit")["reason"])
	assert.Empty(t, a.drives("tunnels", "/drives"))

	require.Eventually(t, func() bool { return len(a.driveAudit()) == 4 }, 10*time.Second, 20*time.Millisecond)
	actions := map[string]*auditlog.Entry{}
	for _, e := range a.driveAudit() {
		actions[e.Action] = e
		assert.Equal(t, id, e.ID)
		assert.NotContains(t, e.Request+e.Response, "hello")
		assert.NotContains(t, e.Request+e.Response, "s3cret-pw")
	}
	assert.Contains(t, actions[auditlog.ActionStart].Request, `"computer":"laptop"`)
	assert.Contains(t, actions[auditlog.ActionChange].Request, `{"op":"put","path":"new.txt","size":5}`)
	assert.Equal(t, "root", actions[auditlog.ActionDelete].Username)
	assert.Contains(t, actions[auditlog.ActionEnd].Response, `"bytes_written":5`)
}

func TestDriveWithTokenInHeader(t *testing.T) {
	a := newTerminalAPI(t)
	url := "ws" + strings.TrimPrefix(a.server.URL, "http") + "/api/v1/ws/remote-sessions"
	session, _ := a.login("tunnels")
	conn, res, err := websocket.DefaultDialer.Dial(url, http.Header{"Authorization": {"Bearer " + session}})
	require.NoError(t, err)
	res.Body.Close()
	conn.Close()
	_, res, err = websocket.DefaultDialer.Dial(url, http.Header{"Authorization": {"Bearer wrong"}})
	require.Error(t, err)
	assert.Equal(t, http.StatusUnauthorized, res.StatusCode)
	res.Body.Close()
}

func TestDrivesTurnedOff(t *testing.T) {
	a := newTerminalAPI(t, func(c *chconfig.Config) { c.Drives.Disabled = true })
	assert.False(t, a.al.statusCapabilities().Drives)
	p, _ := a.dial("tunnels", "")
	p.send(map[string]any{"type": "open", "client_id": "c1", "kind": "sftp"})
	assert.Equal(t, remotesession.CodeDrivesUnavailable, p.next("", "error")["code"])
}

// fakeDriveStore is what another process of a cluster sees too.
type fakeDriveStore struct {
	mu   sync.Mutex
	rows map[string]drivelist.Drive
	end  map[string]bool
}

func (s *fakeDriveStore) Report(_ context.Context, list []drivelist.Drive) (end []string, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, d := range list {
		s.rows[d.ID] = d
		if s.end[d.ID] {
			end = append(end, d.ID)
		}
	}
	return end, nil
}

func (s *fakeDriveStore) Remove(_ context.Context, id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.rows, id)
	return nil
}

func (s *fakeDriveStore) List(context.Context) (list []drivelist.Drive, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, d := range s.rows {
		if !s.end[d.ID] {
			list = append(list, d)
		}
	}
	return list, nil
}

func (s *fakeDriveStore) RequestEnd(_ context.Context, id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.end[id] = true
	return nil
}

func TestDrivesOfAnotherProcess(t *testing.T) {
	a := newTerminalAPI(t)
	store := &fakeDriveStore{rows: map[string]drivelist.Drive{}, end: map[string]bool{}}
	a.al.driveStore = store
	target := newSSHTarget(t, map[string]string{"u": "pw"})
	a.device.addr = target.addr
	a.create("vault", "c1", password("u", "pw"))
	p, ready := a.openDrive("tunnels", t.TempDir())
	mine := ready["session_id"].(string)
	require.Len(t, a.drives("root", "/drives"), 1)

	store.rows["other"] = drivelist.Drive{ID: "other", ClientID: "c1", User: "tunnels"}
	store.rows["private"] = drivelist.Drive{ID: "private", ClientID: "private", User: "ops"}
	assert.Len(t, a.drives("root", "/drives"), 3)
	assert.Len(t, a.drives("tunnels", "/drives"), 2, "not that of a device without access")
	code, _ := a.do("tunnels", http.MethodDelete, "/clients/c1/drives/other", nil)
	assert.Equal(t, http.StatusNoContent, code)
	assert.True(t, store.end["other"])
	assert.Len(t, a.drives("tunnels", "/drives"), 1)

	// asked for at another process
	require.NoError(t, store.RequestEnd(context.Background(), mine))
	a.al.reportDrives(storageTestCtx())
	assert.Equal(t, "disconnected", p.next("", "exit")["reason"])
	listed := func() int { l, _ := store.List(context.Background()); return len(l) }
	require.Eventually(t, func() bool { return listed() == 1 }, 10*time.Second, 20*time.Millisecond)

	// a report that comes after the end
	delete(store.end, mine)
	late := []drivelist.Drive{{ID: mine, ClientID: "c1"}}
	_, _ = store.Report(context.Background(), late)
	a.al.forgetEndedDrives(storageTestCtx(), "default", late)
	assert.Equal(t, 1, listed())
}
