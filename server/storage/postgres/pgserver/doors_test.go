package pgserver

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	chclient "github.com/pohcee/procy-server/client"
	"github.com/pohcee/procy-server/server/clientsauth"
	"github.com/pohcee/procy-server/server/peer"
	"github.com/pohcee/procy-server/server/storage/postgres"
	pgclientauth "github.com/pohcee/procy-server/server/storage/postgres/clientauth"
	"github.com/pohcee/procy-server/server/storage/postgres/pgtest"
	"github.com/pohcee/procy-server/share/clientconfig"
	"github.com/pohcee/procy-server/share/files"
	"github.com/pohcee/procy-server/share/logger"
	"github.com/pohcee/procy-server/share/tenant"
)

const (
	doorMarker = "INVOICE-MARKER"
	doorsOn    = "" // doors are on by default
	doorsOff   = "\n[doors]\n  enabled = false\n"
	doorEntry  = "door-entry"
	doorExit   = "door-exit"
)

// doorSite is a door in a cluster: its entry and its exit are real clients, its target a listener of the test.
type doorSite struct {
	t      *testing.T
	db     *pgtest.DB
	dir    string // the logs
	certs  *peerCerts
	api    *nodeFixture
	token  string
	listen string
	target net.Listener
	entry  clientconfig.DoorsConfig
	exit   clientconfig.DoorsConfig
	// the clients' data directories: the keys in them
	data map[string]string
	// server is extra [server] settings of every node
	server string
}

func newDoorSite(t *testing.T) *doorSite {
	t.Helper()
	d := pgtest.New(t)
	ctx := tenant.WithID(context.Background(), tenant.Default)
	require.NoError(t, AddUser(ctx, d.App, tenant.Default, peerAdmin, testPassword, []string{"Administrators"}))
	target, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	t.Cleanup(func() { target.Close() })
	s := &doorSite{t: t, db: d, dir: t.TempDir(), certs: newPeerCerts(t), listen: freeAddr(t), target: target, data: map[string]string{}}
	keys := map[string]string{}
	for _, id := range []string{doorEntry, doorExit} {
		_, err := pgclientauth.New(d.App).Add(ctx, &clientsauth.ClientAuth{ID: id + "-auth", Password: peerAuthPass})
		require.NoError(t, err)
		s.data[id] = t.TempDir()
		require.NoError(t, os.MkdirAll(filepath.Join(s.data[id], "scripts"), 0o700))
		key, err := chclient.LoadDeviceKey(s.data[id])
		require.NoError(t, err)
		keys[id] = key.Fingerprint()
	}
	to := target.Addr().String()
	s.entry = clientconfig.DoorsConfig{Enabled: true, Entry: []clientconfig.DoorEntry{{Listen: s.listen, Target: to, ExitKey: keys[doorExit]}}}
	s.exit = clientconfig.DoorsConfig{Enabled: true, Exit: []clientconfig.DoorExit{{Target: to, EntryKeys: []string{keys[doorEntry]}}}}
	return s
}

func (s *doorSite) log(name string) string { return filepath.Join(s.dir, name+".log") }

// node starts a node that logs everything to its own file.
func (s *doorSite) node(n nodeSettings) *nodeFixture {
	if n.logFile == "" {
		n.logFile = s.log(n.nodeID)
	}
	if n.server == "" {
		n.server = s.server
	}
	return startNodeOn(s.t, s.db, n)
}

// apiNode starts the api process, with peer calls.
func (s *doorSite) apiNode(extra string) { s.apiNodeNamed("api-1", extra) }

// apiNodeNamed is apiNode with the node ID id; it logs as api-1.
func (s *doorSite) apiNodeNamed(id, extra string) {
	s.api = s.node(nodeSettings{nodeID: id, extra: extra, logFile: s.log("api-1"), cluster: s.certs.cluster(s.t, id, "", peer.RoleAPI)})
	s.token = s.api.login(s.t, peerAdmin)
}

// deviceNode starts a process that holds devices, with peer calls, and returns where its clients connect.
func (s *doorSite) deviceNode(id, role, extra string) (listen string) {
	listen = freeAddr(s.t)
	roles := []peer.Role{peer.RoleDevice}
	if role == "all" {
		roles = append(roles, peer.RoleAPI)
	}
	s.node(nodeSettings{nodeID: id, role: role, apiOff: true, listen: listen, extra: extra,
		cluster: s.certs.cluster(s.t, id, freeAddr(s.t), roles...)})
	return listen
}

// client connects the client id to addr and returns what stops it.
func (s *doorSite) client(id, addr string, conf clientconfig.DoorsConfig) (stop func()) {
	t := s.t
	t.Helper()
	out := logger.NewLogOutput(s.log(id))
	require.NoError(t, out.Start())
	cfg := &chclient.ClientConfigHolder{Config: &clientconfig.Config{
		Client: clientconfig.ClientConfig{Server: "http://" + addr, Auth: id + "-auth:" + peerAuthPass, ID: id, Name: "name of " + id,
			DataDir: s.data[id]},
		RemoteCommands: clientconfig.CommandsConfig{SendBackLimit: 4096, Allow: []string{".*"}, Order: [2]string{"allow", "deny"}},
		Logging:        clientconfig.LogConfig{LogLevel: logger.LogLevelDebug, LogOutput: out},
		Connection:     clientconfig.ConnectionConfig{MaxRetryCount: -1},
		Doors:          conf,
	}}
	require.NoError(t, cfg.ParseAndValidate(true))
	c, err := chclient.NewClient(cfg, files.NewFileSystem())
	require.NoError(t, err)
	ctx, cancel := context.WithCancel(context.Background())
	require.NoError(t, c.Start(ctx))
	stop = func() {
		cancel()
		_ = c.Close()
	}
	t.Cleanup(stop)
	s.eventually(id+" is connected", 20*time.Second, func() bool { return s.clientState(id) == "connected" })
	return stop
}

func (s *doorSite) clientState(id string) string {
	code, out := s.api.do(s.t, http.MethodGet, "/clients/"+id, s.token, nil)
	if code != http.StatusOK {
		return ""
	}
	data, _ := out["data"].(map[string]any)
	state, _ := data["connection_state"].(string)
	return state
}

// waitStoredKey waits until the client id's stored record has the device key key, and returns when it saw it. That is
// when the client is back with that key: s.client may return at once after a restart, as the client was still
// connected with its earlier key, and a client waits up to 10 s before its connection request.
func (s *doorSite) waitStoredKey(id, key string) time.Time {
	s.t.Helper()
	s.eventually(id+" is connected with key "+key, 30*time.Second, func() bool {
		var stored string
		err := s.db.Owner.Get(&stored, "SELECT COALESCE(details::jsonb->>'device_key', '') FROM client_records WHERE tenant_id = $1 AND id = $2",
			string(tenant.Default), id)
		return err == nil && stored == key && s.clientState(id) == "connected"
	})
	return time.Now()
}

func (s *doorSite) eventually(what string, within time.Duration, ok func() bool) {
	s.t.Helper()
	require.Eventually(s.t, ok, within, 50*time.Millisecond, what)
}

func (s *doorSite) input(enabled bool) map[string]any {
	return map[string]any{"name": "warehouse to erp", "entry_client_id": doorEntry, "listen": s.listen, "sources": []string{"127.0.0.0/8"},
		"exit_client_id": doorExit, "target": s.target.Addr().String(), "enabled": enabled}
}

func (s *doorSite) create() string {
	s.t.Helper()
	code, out := s.api.do(s.t, http.MethodPost, "/doors", s.token, s.input(true))
	require.Equal(s.t, http.StatusCreated, code, out["_raw"])
	return out["data"].(map[string]any)["id"].(string)
}

func (s *doorSite) enable(id string, enabled bool) {
	s.t.Helper()
	code, out := s.api.do(s.t, http.MethodPut, "/doors/"+id, s.token, s.input(enabled))
	require.Equal(s.t, http.StatusOK, code, out["_raw"])
}

func (s *doorSite) door(id string) map[string]any {
	s.t.Helper()
	code, out := s.api.do(s.t, http.MethodGet, "/doors/"+id, s.token, nil)
	require.Equal(s.t, http.StatusOK, code, out["_raw"])
	return out["data"].(map[string]any)
}

func (s *doorSite) waitStatus(id, want string, within time.Duration) {
	s.t.Helper()
	var d map[string]any
	defer func() {
		if d["status"] != want {
			s.t.Logf("the door: %v", d)
		}
	}()
	s.eventually("the status "+want, within, func() bool {
		d = s.door(id)
		return d["status"] == want
	})
}

// listens is whether the entry takes connections now.
func (s *doorSite) listens() bool {
	c, err := net.DialTimeout("tcp", s.listen, time.Second)
	if err == nil {
		c.Close()
	}
	return err == nil
}

// open connects through the door and returns both ends. The LAN side says which connection it is first: those that
// listens made may still wait at the target.
func (s *doorSite) open() (lan, target *net.TCPConn) {
	t := s.t
	t.Helper()
	c, err := net.DialTimeout("tcp", s.listen, 5*time.Second)
	require.NoError(t, err)
	t.Cleanup(func() { c.Close() })
	deadline := time.Now().Add(20 * time.Second)
	_ = c.SetDeadline(deadline)
	name := []byte(fmt.Sprintf("%-32d", time.Now().UnixNano()))
	_, err = c.Write(name)
	require.NoError(t, err)
	_ = s.target.(*net.TCPListener).SetDeadline(deadline)
	for {
		a, err := s.target.Accept()
		require.NoError(t, err, "the target got no connection")
		t.Cleanup(func() { a.Close() })
		_ = a.SetDeadline(deadline)
		got := make([]byte, len(name))
		if _, err := io.ReadFull(a, got); err != nil || !bytes.Equal(got, name) {
			a.Close()
			continue
		}
		_ = c.SetDeadline(time.Now().Add(time.Minute))
		_ = a.SetDeadline(time.Now().Add(time.Minute))
		return c.(*net.TCPConn), a.(*net.TCPConn)
	}
}

// send writes b on from, ends only that direction, and expects exactly b and its end on to.
func send(t *testing.T, from, to *net.TCPConn, b []byte) {
	t.Helper()
	sent := make(chan error, 1)
	go func() {
		_, err := from.Write(b)
		if err == nil {
			err = from.CloseWrite()
		}
		sent <- err
	}()
	got, err := io.ReadAll(to)
	require.NoError(t, err)
	require.NoError(t, <-sent)
	require.True(t, bytes.Equal(b, got), "%d of %d bytes", len(got), len(b))
}

func markedPayload(n int) []byte {
	b := bytes.Repeat([]byte("order "), n/6+1)[:n]
	for i := 0; i+len(doorMarker) < n; i += 32 << 10 {
		copy(b[i:], doorMarker)
	}
	return b
}

type doorRow struct {
	NodeID     string `db:"node_id"`
	ClientID   string `db:"client_id"`
	TunnelID   string `db:"tunnel_id"`
	Status     string `db:"status"`
	Reason     string `db:"reason"`
	Remote     string `db:"remote"`
	Encryption string `db:"encryption"`
	Up         int64  `db:"bytes_to_device"`
	Down       int64  `db:"bytes_to_user"`
}

func (s *doorSite) rows() []doorRow {
	s.t.Helper()
	var rows []doorRow
	require.NoError(s.t, s.db.Owner.Select(&rows, `SELECT node_id, client_id, tunnel_id, status, reason, remote, encryption, bytes_to_device,
		bytes_to_user FROM tunnel_connections WHERE protocol = 'door' AND ended_at IS NOT NULL ORDER BY started_at`))
	return rows
}

// noMarker checks that no log names what went through the door. Every log must have lines, or the check says nothing.
func (s *doorSite) noMarker(names ...string) {
	s.t.Helper()
	for _, n := range names {
		b, err := os.ReadFile(s.log(n))
		require.NoError(s.t, err)
		assert.NotEmpty(s.t, b, n)
		assert.NotContains(s.t, string(b), doorMarker, n)
		assert.NotContains(s.t, string(b), "order order", n)
	}
}

// The entry is connected to one node and the exit to another, and the API is a third process without a client
// listener: the status, the data and the half-closes in both directions, a change within 5 s, and the marker in no log.
func TestDoorAcrossNodes(t *testing.T) {
	for _, role := range []string{"device", "all"} {
		t.Run(role, func(t *testing.T) {
			s := newDoorSite(t)
			s.apiNode(doorsOn)
			listenA := s.deviceNode("dev-a", role, doorsOn)
			listenB := s.deviceNode("dev-b", role, doorsOn)
			s.client(doorEntry, listenA, s.entry)
			stopExit := s.client(doorExit, listenB, s.exit)

			id := s.create()
			s.waitStatus(id, "listening", 5*time.Second)
			code, out := s.api.do(t, http.MethodGet, "/doors", s.token, nil)
			require.Equal(t, http.StatusOK, code, out["_raw"])
			require.Len(t, out["data"], 1)
			assert.Equal(t, "listening", out["data"].([]any)[0].(map[string]any)["status"])

			up, down := markedPayload(3<<20), markedPayload(2<<20)
			lan, target := s.open()
			send(t, lan, target, up) // the LAN machine ends its direction first; the answer still arrives
			send(t, target, lan, down)
			lan, target = s.open()
			send(t, target, lan, down) // and the other way round
			send(t, lan, target, up)

			s.eventually("two records", 20*time.Second, func() bool { return len(s.rows()) == 2 })
			for _, r := range s.rows() {
				assert.Equal(t, "dev-a", r.NodeID, "recorded once, by the entry's node")
				assert.Equal(t, doorEntry, r.ClientID)
				assert.Equal(t, id, r.TunnelID)
				assert.Equal(t, "allowed", r.Status, r.Reason)
				assert.Equal(t, "device", r.Encryption)
				assert.Equal(t, s.target.Addr().String()+" via name of "+doorExit, r.Remote)
				assert.Greater(t, r.Up+r.Down, int64(len(up)+len(down)))
			}

			// off: the open connection ends and the entry stops listening; on: it listens again
			lan, target = s.open()
			s.eventually("the open connection in the status", 5*time.Second, func() bool { return s.door(id)["open_connections"] == float64(1) })
			s.enable(id, false)
			changed := time.Now()
			_ = lan.SetReadDeadline(changed.Add(5 * time.Second))
			_, err := io.ReadAll(lan)
			assert.NotErrorIs(t, err, os.ErrDeadlineExceeded, "the LAN side ends within 5 s")
			_ = target.SetReadDeadline(changed.Add(5 * time.Second))
			_, err = io.ReadAll(target)
			assert.NotErrorIs(t, err, os.ErrDeadlineExceeded, "the target's side ends within 5 s")
			s.eventually("the entry stops listening", time.Until(changed.Add(5*time.Second)), func() bool { return !s.listens() })
			assert.Equal(t, "disabled", s.door(id)["status"])
			s.enable(id, true)
			s.eventually("the entry listens again", 5*time.Second, s.listens)

			// the exit goes away: no other way is tried; the entry tries the exit again for its setup time (30 s), in
			// case it comes back, and then ends the LAN machine's connection
			stopExit()
			s.waitStatus(id, "exit_offline", 20*time.Second)
			lanEnds(t, s.listen)
			s.eventually("the failure's record", 20*time.Second, func() bool {
				for _, r := range s.rows() {
					if r.Status == "failed" && strings.Contains(r.Reason, "exit_offline") {
						return true
					}
				}
				return false
			})

			// deleting a device deletes its doors
			code, out = s.api.do(t, http.MethodDelete, "/clients/"+doorExit, s.token, nil)
			require.Equal(t, http.StatusNoContent, code, out["_raw"])
			code, _ = s.api.do(t, http.MethodGet, "/doors/"+id, s.token, nil)
			assert.Equal(t, http.StatusNotFound, code)

			s.noMarker("api-1", "dev-a", "dev-b", doorEntry, doorExit)
		})
	}
}

// lanEnds connects to the door and expects that the connection ends without an answer.
func lanEnds(t *testing.T, addr string) {
	t.Helper()
	c, err := net.DialTimeout("tcp", addr, 5*time.Second)
	require.NoError(t, err)
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(40 * time.Second))
	_, _ = c.Write([]byte("hello"))
	b, err := io.ReadAll(c)
	assert.Empty(t, b)
	assert.NotErrorIs(t, err, os.ErrDeadlineExceeded)
}

// The API process and the device process of one machine have the same node ID: the status and a change reach the
// entry's process all the same.
func TestDoorOnTheNodeOfTheAPI(t *testing.T) {
	s := newDoorSite(t)
	s.apiNodeNamed("dev-a", doorsOn)
	listen := s.deviceNode("dev-a", "device", doorsOn)
	s.client(doorEntry, listen, s.entry)
	s.client(doorExit, listen, s.exit)
	id := s.create()
	s.waitStatus(id, "listening", 5*time.Second)
	lan, _ := s.open()
	s.eventually("the open connection in the status", 5*time.Second, func() bool { return s.door(id)["open_connections"] == float64(1) })
	changed := time.Now()
	s.enable(id, false)
	_ = lan.SetReadDeadline(changed.Add(5 * time.Second))
	_, err := io.ReadAll(lan)
	assert.NotErrorIs(t, err, os.ErrDeadlineExceeded, "the LAN side ends within 5 s")
	s.eventually("the entry stops listening", time.Until(changed.Add(5*time.Second)), func() bool { return !s.listens() })
}

// The exit is on a node without these calls (an earlier release, or [doors] off, answer a device process alike): the
// connection fails as needing an update and the target is never dialed.
func TestDoorExitOnNodeWithoutDoors(t *testing.T) {
	s := newDoorSite(t)
	s.apiNode(doorsOn)
	listenA := s.deviceNode("dev-a", "device", doorsOn)
	listenB := s.deviceNode("dev-b", "device", doorsOff)
	s.client(doorEntry, listenA, s.entry)
	s.client(doorExit, listenB, s.exit)
	id := s.create()
	s.eventually("the entry listens", 5*time.Second, s.listens)
	dialed := make(chan struct{})
	go func() {
		if c, err := s.target.Accept(); err == nil {
			c.Close()
			close(dialed)
		}
	}()
	lanEnds(t, s.listen)
	s.eventually("the failure's record", 20*time.Second, func() bool {
		rows := s.rows()
		return len(rows) > 0 && rows[len(rows)-1].Status == "failed" && strings.Contains(rows[len(rows)-1].Reason, "exit_needs_update")
	})
	select {
	case <-dialed:
		t.Error("the target was dialed")
	default:
	}
	assert.NotEqual(t, "", s.door(id)["status"])
}

// A device process that may not read the doors starts, serves none and says once what to grant.
func TestDeviceNodeWithoutDoorsGrant(t *testing.T) {
	s := newDoorSite(t)
	for _, f := range slices.Concat(postgres.DoorsDeviceFunctions, postgres.DoorPathsDeviceFunctions) {
		_, err := s.db.Owner.Exec(fmt.Sprintf("REVOKE EXECUTE ON FUNCTION %s FROM %s", f, pgtest.DeviceRole))
		require.NoError(t, err)
	}
	s.apiNode(doorsOn)
	listen := s.deviceNode("dev-a", "device", doorsOn)
	s.client(doorEntry, listen, s.entry)
	s.client(doorExit, listen, s.exit)
	id := s.create()
	d := s.door(id)
	assert.Equal(t, "error", d["status"], "%v", d)
	assert.Contains(t, d["status_detail"], "the server couldn't ask the node of the entry device")
	assert.False(t, s.listens())
	b, err := os.ReadFile(s.log("dev-a"))
	require.NoError(t, err)
	assert.Equal(t, 1, strings.Count(string(b), "rportd migrate --grant-device-to"), "says once what to grant")
}

// Without peer calls the API can't ask the node of the devices, and says so; both devices on one node are served.
func TestDoorWithoutPeerCalls(t *testing.T) {
	s := newDoorSite(t)
	s.api = s.node(nodeSettings{nodeID: "api-1", extra: doorsOn})
	s.token = s.api.login(t, peerAdmin)
	// the door is there before its entry connects, so the node sends it at the connect
	listen := freeAddr(t)
	s.node(nodeSettings{nodeID: "dev-a", role: "all", apiOff: true, listen: listen, extra: doorsOn})
	stop := s.client(doorEntry, listen, s.entry)
	s.client(doorExit, listen, s.exit)
	id := s.create()
	stop()
	s.eventually("the entry is gone", 20*time.Second, func() bool { return s.clientState(doorEntry) == "disconnected" })
	s.client(doorEntry, listen, s.entry)
	s.eventually("the entry listens", 10*time.Second, s.listens)
	lan, target := s.open()
	send(t, lan, target, markedPayload(1<<20))
	send(t, target, lan, []byte("ok"))
	d := s.door(id)
	assert.Equal(t, "error", d["status"], "%v", d)
	assert.Contains(t, d["status_detail"], "the server couldn't ask the node of the entry device")
}

// With [doors] off nothing changes: no API, nothing for the clients that would take doors.
func TestClusterWithDoorsOff(t *testing.T) {
	s := newDoorSite(t)
	s.apiNode(doorsOff)
	listen := s.deviceNode("dev-a", "device", doorsOff)
	s.client(doorEntry, listen, s.entry)
	code, out := s.api.do(t, http.MethodGet, "/doors", s.token, nil)
	assert.Equal(t, http.StatusNotFound, code, out["_raw"])
	assert.False(t, s.listens())
	for _, n := range []string{"api-1", "dev-a"} {
		b, err := os.ReadFile(s.log(n))
		require.NoError(t, err)
		assert.NotContains(t, strings.ToLower(string(b)), "door store", n)
		assert.NotContains(t, string(b), "/peer/v1/door", n)
	}
}

// A device doesn't move to another organization while a door names it, as its entry or as its exit.
func TestMoveRefusedByDoors(t *testing.T) {
	d, _ := moveFixture(t)
	h := startNodeOn(t, d, nodeSettings{nodeID: "node-doors", extra: doorsOn})
	for _, id := range []string{"mv01", "mv02"} {
		addMovableClient(t, d, "a", id, nil)
	}
	tok, op := h.loginTo(t, "alice", "a"), h.login(t, "op")
	code, out := h.do(t, http.MethodPost, "/doors", tok, map[string]any{"name": "warehouse to erp", "entry_client_id": "mv01",
		"listen": "192.0.2.20:11112", "sources": []string{"192.0.2.0/24"}, "exit_client_id": "mv02", "target": "127.0.0.1:11112"})
	require.Equal(t, http.StatusCreated, code, out["_raw"])
	id := out["data"].(map[string]any)["id"].(string)

	for _, client := range []string{"mv01", "mv02"} {
		for path, token := range map[string]string{"/clients/": tok, "/operator/organizations/a/clients/": op} {
			code, out = h.do(t, http.MethodPost, path+client+"/move", token, map[string]string{"organization": "b"})
			assert.Equal(t, http.StatusConflict, code, out["_raw"])
			assert.Contains(t, out["_raw"], "device_has_doors")
			assert.Contains(t, errorTitle(out), "warehouse to erp")
		}
	}
	assert.Empty(t, moveAudits(t, d, "a"))

	code, out = h.do(t, http.MethodDelete, "/doors/"+id, tok, nil)
	require.Equal(t, http.StatusNoContent, code, out["_raw"])
	code, out = h.do(t, http.MethodPost, "/clients/mv01/move", tok, map[string]string{"organization": "b"})
	assert.Equal(t, http.StatusOK, code, out["_raw"])
}

// tryOpen is whether a connection through the door reaches the target within a few seconds.
func (s *doorSite) tryOpen() bool {
	c, err := net.DialTimeout("tcp", s.listen, time.Second)
	if err != nil {
		return false
	}
	defer c.Close()
	name := []byte(fmt.Sprintf("%-32d", time.Now().UnixNano()))
	_ = c.SetDeadline(time.Now().Add(5 * time.Second))
	if _, err := c.Write(name); err != nil {
		return false
	}
	_ = s.target.(*net.TCPListener).SetDeadline(time.Now().Add(5 * time.Second))
	for {
		a, err := s.target.Accept()
		if err != nil {
			return false
		}
		_ = a.SetDeadline(time.Now().Add(2 * time.Second))
		got := make([]byte, len(name))
		_, err = io.ReadFull(a, got)
		a.Close()
		if err == nil && bytes.Equal(got, name) {
			return true
		}
	}
}

// An exit device that is reinstalled on another node than the entry's, with a new key that the entry's config names
// alone (the old one already taken out of it): until then the entry says the door isn't configured and never attempts,
// so no wrong_key comes. Connections work within seconds of the exit's return, on device processes (which can't tell
// the other nodes) and on nodes with every role, not after the minutes the entry's node keeps the key it read. A key
// the entry's config doesn't name is never used (#41 M-b, M-3).
func TestExitReinstalledInCluster(t *testing.T) {
	for _, role := range []string{"device", "all"} {
		t.Run(role, func(t *testing.T) {
			s := newDoorSite(t)
			reinstalled := t.TempDir()
			require.NoError(t, os.MkdirAll(filepath.Join(reinstalled, "scripts"), 0o700))
			key, err := chclient.LoadDeviceKey(reinstalled)
			require.NoError(t, err)
			s.entry.Entry[0].ExitKey = key.Fingerprint() // only the new key
			s.apiNode(doorsOn)
			listenA := s.deviceNode("dev-a", role, doorsOn)
			listenB := s.deviceNode("dev-b", role, doorsOn)
			s.client(doorEntry, listenA, s.entry)
			stopExit := s.client(doorExit, listenB, s.exit)
			id := s.create()
			s.waitStatus(id, "entry_not_configured", 10*time.Second)
			assert.False(t, s.tryOpen())

			stopExit()
			s.data[doorExit] = reinstalled
			stopExit = s.client(doorExit, listenB, s.exit)
			back := s.waitStoredKey(doorExit, key.Fingerprint())
			// On device processes the entry's node isn't told: it reads the exit's key again at the waits of an entry
			// that says not_configured, noKeyAgain (10 s) after the door's first sync and then 20 s later. The exit
			// can come back just after the first of these (a client waits up to 10 s before its connection request),
			// so up to 20 s and a sync: 30 s.
			s.eventually("a connection through the reinstalled exit", 30*time.Second, s.tryOpen)
			t.Logf("%s: connections work %s after the exit connected again", role, time.Since(back).Round(100*time.Millisecond))

			// a key that no entry's config names: never used
			stranger := t.TempDir()
			require.NoError(t, os.MkdirAll(filepath.Join(stranger, "scripts"), 0o700))
			strangerKey, err := chclient.LoadDeviceKey(stranger)
			require.NoError(t, err)
			s.data[doorExit] = stranger
			stopExit()
			s.client(doorExit, listenB, s.exit)
			s.waitStoredKey(doorExit, strangerKey.Fingerprint())
			time.Sleep(12 * time.Second)
			assert.False(t, s.tryOpen(), "the entry's config pins the other keys")
		})
	}
}

// A device of a tunnel between devices, offline longer than keep_disconnected_clients, stays in the API process after it
// re-reads the device for a change made elsewhere (a device process, another API process or psql): it can be read,
// listed and deleted, as the database keeps it (#41 M-1).
func TestKeptDoorMemberAfterRefresh(t *testing.T) {
	s := newDoorSite(t)
	s.server = `  purge_disconnected_clients = true
  keep_disconnected_clients = "2s"
  purge_disconnected_clients_interval = "1s"`
	s.apiNode(doorsOn)
	listen := s.deviceNode("dev-a", "device", doorsOn)
	s.client(doorEntry, listen, s.entry)
	stopExit := s.client(doorExit, listen, s.exit)
	id := s.create()
	s.waitStatus(id, "listening", 5*time.Second)

	stopExit()
	s.eventually("the exit is disconnected", 20*time.Second, func() bool { return s.clientState(doorExit) == "disconnected" })
	time.Sleep(4 * time.Second) // longer than keep_disconnected_clients, and a purge or more
	require.Equal(t, "disconnected", s.clientState(doorExit), "kept before the change")

	// a change made elsewhere: the change feed makes the API process read the device again
	mustExec(t, s.db.Owner, "UPDATE clients SET details = details WHERE tenant_id = $1 AND id = $2", string(tenant.Default), doorExit)
	time.Sleep(3 * time.Second)
	assert.Equal(t, "disconnected", s.clientState(doorExit), "GET after the change")
	code, out := s.api.do(t, http.MethodGet, "/clients", s.token, nil)
	require.Equal(t, http.StatusOK, code, out["_raw"])
	assert.Contains(t, fmt.Sprint(out["data"]), doorExit, "listed after the change")

	code, out = s.api.do(t, http.MethodDelete, "/clients/"+doorExit, s.token, nil)
	assert.Equal(t, http.StatusNoContent, code, out["_raw"])
	var n int
	require.NoError(t, s.db.Owner.Get(&n, "SELECT count(*) FROM clients WHERE id = $1", doorExit))
	assert.Zero(t, n, "deleted")
	code, _ = s.api.do(t, http.MethodGet, "/doors/"+id, s.token, nil)
	assert.Equal(t, http.StatusNotFound, code, "with its only exit, the tunnel")
}
