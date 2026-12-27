package chserver

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/server/auditlog"
	"github.com/pohcee/procy-server/server/chconfig"
	"github.com/pohcee/procy-server/server/clients/clientdata"
	"github.com/pohcee/procy-server/server/doors"
	"github.com/pohcee/procy-server/server/tunnelactivity"
	"github.com/pohcee/procy-server/share/query"
	"github.com/pohcee/procy-server/share/tenant"
)

// fakeDoorsService records Changed and answers Status with a fixed view. With gate set, Changed waits for it to close
// (an entry client that is slow to answer put_doors).
type fakeDoorsService struct {
	mu      sync.Mutex
	changed []string
	asked   int
	gate    chan struct{}
}

func (f *fakeDoorsService) Statuses(_ context.Context, list []doors.Door) []doors.StatusView {
	f.mu.Lock()
	f.asked++
	f.mu.Unlock()
	out := []doors.StatusView{}
	for _, d := range list {
		out = append(out, doors.StatusView{Status: doors.StatusListening, EntryConfig: "entry of " + d.ID, ExitConfig: "exit of " + d.ID, Open: 2})
	}
	return out
}

func (f *fakeDoorsService) Changed(ctx context.Context, doorID string) {
	if _, err := tenant.FromContext(ctx); err != nil {
		panic("Changed without a tenant")
	}
	f.mu.Lock()
	gate := f.gate
	f.mu.Unlock()
	if gate != nil {
		<-gate
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.changed = append(f.changed, doorID)
}

func (f *fakeDoorsService) calls() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.changed...)
}

type doorsTestAPI struct {
	*credentialsAPI
	service *fakeDoorsService
}

func newDoorsAPI(t *testing.T, change ...func(*chconfig.Config)) *doorsTestAPI {
	t.Helper()
	enable := func(c *chconfig.Config) {
		c.Doors = chconfig.DoorsConfig{Enabled: true, MaxConnections: 100, NewPerSecond: 20, Burst: 100, MaxPerClient: 50,
			SetupTimeout: 30 * time.Second}
		c.Server.TunnelActivity = true
	}
	a := newCredentialsAPI(t, append([]func(*chconfig.Config){enable}, change...)...)
	require.NotNil(t, a.al.doors, "doors are enabled")
	f := &fakeDoorsService{}
	a.al.doors.service = f
	return &doorsTestAPI{credentialsAPI: a, service: f}
}

func newDoorInput(name, entry, exit string) map[string]any {
	return map[string]any{"name": name, "entry_client_id": entry, "listen": "192.0.2.20:11112", "sources": []string{"192.0.2.0/28"},
		"exit_client_id": exit, "target": "127.0.0.1:11112"}
}

type doorAnswer struct {
	doors.Door
	Status           string `json:"status"`
	StatusDetail     string `json:"status_detail"`
	EntryName        string `json:"entry_name"`
	ExitName         string `json:"exit_name"`
	EntryFingerprint string `json:"entry_fingerprint"`
	ExitFingerprint  string `json:"exit_fingerprint"`
	EntryConfig      string `json:"entry_config"`
	ExitConfig       string `json:"exit_config"`
	OpenConnections  int    `json:"open_connections"`
	Today            struct {
		Connections int   `json:"connections"`
		Denied      int   `json:"denied"`
		Failed      int   `json:"failed"`
		Bytes       int64 `json:"bytes"`
	} `json:"today"`
}

func (a *doorsTestAPI) create(user string, in map[string]any) doorAnswer {
	a.t.Helper()
	var d doorAnswer
	require.NoError(a.t, json.Unmarshal(a.ok(http.StatusCreated, user, http.MethodPost, "/doors", in), &d))
	return d
}

func (a *doorsTestAPI) list(user, query string) []doorAnswer {
	a.t.Helper()
	var list []doorAnswer
	require.NoError(a.t, json.Unmarshal(a.ok(http.StatusOK, user, http.MethodGet, "/doors"+query, nil), &list))
	return list
}

func (a *doorsTestAPI) doorAudit() []*auditlog.Entry {
	a.t.Helper()
	entries, err := a.repos.AuditLog.List(storageTestCtx(), &query.ListOptions{
		Sorts: []query.SortOption{{Column: "timestamp", IsASC: true}}, Pagination: &query.Pagination{Limit: "100", Offset: "0"}})
	require.NoError(a.t, err)
	var res []*auditlog.Entry
	for _, e := range entries {
		if e.Application == auditlog.ApplicationClientDoor {
			res = append(res, e)
		}
	}
	return res
}

func doorNames(list []doorAnswer) []string {
	out := []string{}
	for _, d := range list {
		out = append(out, d.Name)
	}
	return out
}

func TestDoorsAPIOnlyWhenEnabled(t *testing.T) {
	a := newCredentialsAPI(t)
	assert.Nil(t, a.al.doors)
	for _, r := range []struct{ method, path string }{
		{http.MethodGet, "/doors"}, {http.MethodPost, "/doors"}, {http.MethodGet, "/doors/x"}, {http.MethodPut, "/doors/x"}, {http.MethodDelete, "/doors/x"},
	} {
		code, body := a.do("root", r.method, r.path, newDoorInput("d", "c1", "c2"))
		assert.Equal(t, http.StatusNotFound, code, "%s %s: %s", r.method, r.path, body)
	}
}

func TestDoorsAPICreateReadChangeDelete(t *testing.T) {
	a := newDoorsAPI(t)
	c1, err := a.al.clientService.GetByID(storageTestCtx(), "c1")
	require.NoError(t, err)
	c1.DeviceKey = "SHA256:EEEEEEEEEEEEEEEEEEEEEEEEEEEEEEEEEEEEEEEEEEE"

	in := newDoorInput("Warehouse to ERP", "c1", "c2")
	in["listen"] = "[0:0:0:0:0:0:0:1]:11112"
	d := a.create("root", in)
	assert.NotEmpty(t, d.ID)
	assert.Equal(t, "[::1]:11112", d.Listen, "normalized")
	assert.True(t, d.Enabled, "on unless the request says otherwise")
	assert.Equal(t, "root", d.CreatedBy)
	assert.Equal(t, doors.StatusListening, d.Status)
	assert.Equal(t, "name of c1", d.EntryName)
	assert.Equal(t, "name of c2", d.ExitName)
	assert.Equal(t, c1.DeviceKey, d.EntryFingerprint)
	assert.Equal(t, "", d.ExitFingerprint)
	assert.Equal(t, "entry of "+d.ID, d.EntryConfig)
	assert.Equal(t, 2, d.OpenConnections)

	// the bytes of today's connections through the door
	now := time.Now().UTC()
	require.NoError(t, a.repos.TunnelActivityWriter.Write(storageTestCtx(), []tunnelactivity.Connection{
		{Key: "k1", TenantID: tenant.Default, ClientID: "c1", TunnelID: d.ID, Protocol: tunnelactivity.ProtocolDoor, SourceIP: "192.0.2.1",
			Status: tunnelactivity.StatusAllowed, StartedAt: now, EndedAt: &now, BytesToDevice: 100, BytesToUser: 50},
		{Key: "k2", TenantID: tenant.Default, ClientID: "c1", TunnelID: d.ID, Protocol: tunnelactivity.ProtocolDoor, SourceIP: "192.0.2.1",
			Status: tunnelactivity.StatusDenied, Attempts: 3, StartedAt: now},
		{Key: "k3", TenantID: tenant.Default, ClientID: "c1", TunnelID: d.ID, Protocol: tunnelactivity.ProtocolDoor, SourceIP: "192.0.2.1",
			Status: tunnelactivity.StatusFailed, Reason: "wrong_key", StartedAt: now, EndedAt: &now},
		{Key: "k4", TenantID: tenant.Default, ClientID: "c1", TunnelID: "other", Protocol: tunnelactivity.ProtocolDoor, SourceIP: "192.0.2.1",
			Status: tunnelactivity.StatusAllowed, StartedAt: now, BytesToUser: 1000},
	}))

	var got doorAnswer
	require.NoError(t, json.Unmarshal(a.ok(http.StatusOK, "root", http.MethodGet, "/doors/"+d.ID, nil), &got))
	assert.Equal(t, d.ID, got.ID)
	assert.Equal(t, 1, got.Today.Connections)
	assert.Equal(t, 3, got.Today.Denied)
	assert.Equal(t, 1, got.Today.Failed)
	assert.Equal(t, int64(150), got.Today.Bytes)
	assert.Equal(t, []string{"Warehouse to ERP"}, doorNames(a.list("root", "")))

	change := newDoorInput("Warehouse to ERP, renamed", "c1", "c2")
	change["enabled"] = false
	var changed doorAnswer
	require.NoError(t, json.Unmarshal(a.ok(http.StatusOK, "root", http.MethodPut, "/doors/"+d.ID, change), &changed))
	assert.Equal(t, "Warehouse to ERP, renamed", changed.Name)
	assert.False(t, changed.Enabled)
	assert.Equal(t, "192.0.2.20:11112", changed.Listen)
	assert.Equal(t, d.CreatedAt.Unix(), changed.CreatedAt.Unix())

	a.ok(http.StatusNoContent, "root", http.MethodDelete, "/doors/"+d.ID, nil)
	code, _ := a.do("root", http.MethodGet, "/doors/"+d.ID, nil)
	assert.Equal(t, http.StatusNotFound, code)
	code, _ = a.do("root", http.MethodPut, "/doors/"+d.ID, change)
	assert.Equal(t, http.StatusNotFound, code)
	code, _ = a.do("root", http.MethodDelete, "/doors/"+d.ID, nil)
	assert.Equal(t, http.StatusNotFound, code)

	a.al.doors.changes.wait()
	calls := a.service.calls()
	assert.NotEmpty(t, calls, "create, change and delete sync the entry")
	assert.LessOrEqual(t, len(calls), 3, "changes made while one is applied are applied together")
	for _, c := range calls {
		assert.Equal(t, d.ID, c)
	}

	audit := a.doorAudit()
	require.Len(t, audit, 3)
	for i, action := range []string{auditlog.ActionCreate, auditlog.ActionUpdate, auditlog.ActionDelete} {
		e := audit[i]
		assert.Equal(t, action, e.Action)
		assert.Equal(t, d.ID, e.ID)
		assert.Equal(t, "c1", e.ClientID)
		assert.Equal(t, "root", e.Username)
		var values struct{ Old, New *doors.Door }
		require.NoError(t, json.Unmarshal([]byte(e.Request), &values), e.Request)
		switch action {
		case auditlog.ActionCreate:
			assert.Nil(t, values.Old)
			require.NotNil(t, values.New)
			assert.Equal(t, "Warehouse to ERP", values.New.Name)
		case auditlog.ActionUpdate:
			require.NotNil(t, values.Old)
			require.NotNil(t, values.New)
			assert.Equal(t, "Warehouse to ERP", values.Old.Name)
			assert.Equal(t, "Warehouse to ERP, renamed", values.New.Name)
		case auditlog.ActionDelete:
			require.NotNil(t, values.Old)
			assert.Nil(t, values.New)
		}
	}
}

// The list asks the service once for all its doors: in a cluster each question goes to other nodes.
func TestDoorsAPIListAsksOnce(t *testing.T) {
	a := newDoorsAPI(t)
	for i := range 3 {
		in := newDoorInput(fmt.Sprintf("door %d", i), "c1", "c2")
		in["listen"] = fmt.Sprintf("192.0.2.20:%d", 11112+i)
		a.create("root", in)
	}
	asked := func() int {
		a.service.mu.Lock()
		defer a.service.mu.Unlock()
		return a.service.asked
	}
	before := asked()
	assert.Len(t, a.list("root", ""), 3)
	assert.Equal(t, before+1, asked())
}

func TestDoorsAPIRefuses(t *testing.T) {
	a := newDoorsAPI(t, func(c *chconfig.Config) { c.Doors.MaxPerClient = 2 })
	ctx := tenant.WithID(context.Background(), "other")
	require.NoError(t, a.al.clientService.GetRepo().Save(ctx, &clientdata.Client{ID: "foreign", Name: "of another organization"}))
	require.NoError(t, a.al.clientService.GetRepo().Save(ctx, &clientdata.Client{ID: "c9", Name: "c9 elsewhere"}))

	for name, tc := range map[string]struct {
		change func(in map[string]any)
		status int
		has    string
	}{
		"unknown entry":   {func(in map[string]any) { in["entry_client_id"] = "nope" }, http.StatusBadRequest, "entry_client_id"},
		"unknown exit":    {func(in map[string]any) { in["exit_client_id"] = "nope" }, http.StatusBadRequest, "exit_client_id"},
		"foreign exit":    {func(in map[string]any) { in["exit_client_id"] = "foreign" }, http.StatusBadRequest, "exit_client_id"},
		"foreign entry":   {func(in map[string]any) { in["entry_client_id"] = "c9" }, http.StatusBadRequest, "entry_client_id"},
		"same device":     {func(in map[string]any) { in["exit_client_id"] = "c1" }, http.StatusBadRequest, "exit_client_id"},
		"bad listen":      {func(in map[string]any) { in["listen"] = "192.0.2.1" }, http.StatusBadRequest, "listen"},
		"everyone":        {func(in map[string]any) { in["sources"] = []string{"0.0.0.0/0"} }, http.StatusBadRequest, "sources"},
		"no sources":      {func(in map[string]any) { delete(in, "sources") }, http.StatusBadRequest, "sources"},
		"a key":           {func(in map[string]any) { in["exit_key"] = "SHA256:XXXXXXXXXXXXXXXXXXXXXXXXXXXXXXXXXXXXXXXXXXX" }, http.StatusBadRequest, ""},
		"an id":           {func(in map[string]any) { in["id"] = "mine" }, http.StatusBadRequest, ""},
		"name too long":   {func(in map[string]any) { in["name"] = strings.Repeat("n", 101) }, http.StatusBadRequest, "name"},
		"name only space": {func(in map[string]any) { in["name"] = "  " }, http.StatusBadRequest, "name"},
	} {
		in := newDoorInput("d", "c1", "c2")
		tc.change(in)
		code, body := a.do("root", http.MethodPost, "/doors", in)
		assert.Equal(t, tc.status, code, "%s: %s", name, body)
		assert.Contains(t, body, tc.has, name)
		assert.NotContains(t, body, "of another organization", name)
	}

	first := a.create("root", newDoorInput("first", "c1", "c2"))
	code, body := a.do("root", http.MethodPost, "/doors", newDoorInput("same address", "c1", "c3"))
	assert.Equal(t, http.StatusConflict, code, body)
	assert.Contains(t, body, "listen_taken")
	second := newDoorInput("second", "c1", "c3")
	second["listen"] = "192.0.2.20:104"
	a.create("root", second)
	third := newDoorInput("third", "c1", "c3")
	third["listen"] = "192.0.2.20:105"
	code, body = a.do("root", http.MethodPost, "/doors", third)
	assert.Equal(t, http.StatusUnprocessableEntity, code, body)
	assert.Contains(t, body, "too_many")

	// a change is checked as a new door is
	moved := newDoorInput("first", "c1", "foreign")
	code, body = a.do("root", http.MethodPut, "/doors/"+first.ID, moved)
	assert.Equal(t, http.StatusBadRequest, code, body)
	a.al.doors.changes.wait()
	assert.Len(t, a.service.calls(), 2, "only the stored doors were synced")
}

// The API answers without waiting for the entry client: the change is applied in the background.
func TestDoorsAPIDoesNotWaitForTheEntry(t *testing.T) {
	a := newDoorsAPI(t)
	gate := make(chan struct{})
	a.service.mu.Lock()
	a.service.gate = gate
	a.service.mu.Unlock()

	done := make(chan doorAnswer, 1)
	go func() {
		var res struct {
			Data doorAnswer `json:"data"`
		}
		code, body := a.do("root", http.MethodPost, "/doors", newDoorInput("Warehouse to ERP", "c1", "c2"))
		if code == http.StatusCreated {
			_ = json.Unmarshal([]byte(body), &res)
		} else {
			res.Data.Name = body
		}
		done <- res.Data
	}()
	var d doorAnswer
	select {
	case d = <-done:
	case <-time.After(10 * time.Second):
		close(gate)
		t.Fatal("the API waited for the entry client")
	}
	require.NotEmpty(t, d.ID, d.Name)
	assert.Empty(t, a.service.calls(), "not applied yet")
	close(gate)
	a.al.doors.changes.wait()
	assert.Equal(t, []string{d.ID}, a.service.calls())
}

// Changes of one door are applied one at a time, in order: a change made while one is applied is applied after it
// (once for all of them), never before.
func TestDoorChangesInOrder(t *testing.T) {
	var mu sync.Mutex
	var order []string
	started := make(chan string, 10)
	release := make(chan struct{})
	svc := &orderService{run: func(ctx context.Context, id string) {
		tid, err := tenant.FromContext(ctx)
		require.NoError(t, err)
		started <- string(tid) + "/" + id
		<-release
		mu.Lock()
		order = append(order, string(tid)+"/"+id)
		mu.Unlock()
	}}
	q := newDoorChanges(context.Background())
	q.add(svc, "t1", "d1")
	require.Equal(t, "t1/d1", <-started)
	q.add(svc, "t1", "d1") // while the first runs
	q.add(svc, "t1", "d1")
	q.add(svc, "t2", "d1") // another organization's door: not behind t1's
	require.Equal(t, "t2/d1", <-started)
	release <- struct{}{} // t1's first or t2's
	release <- struct{}{}
	require.Equal(t, "t1/d1", <-started, "the later changes, once")
	close(release)
	q.wait()
	assert.Len(t, order, 3)
	assert.Empty(t, started)

	// the server's end stops what is still to apply
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	q = newDoorChanges(ctx)
	q.add(svc, "t1", "d1")
	q.wait()
	assert.Len(t, order, 3)
}

type orderService struct {
	fakeDoorsService
	run func(ctx context.Context, id string)
}

func (o *orderService) Changed(ctx context.Context, id string) { o.run(ctx, id) }

func TestDoorsAPIPermissions(t *testing.T) {
	a := newDoorsAPI(t)
	open := a.create("root", newDoorInput("c1 to c2", "c1", "c2"))
	closed := newDoorInput("c1 to private", "c1", "private")
	closed["listen"] = "192.0.2.20:104"
	private := a.create("root", closed)
	back := newDoorInput("c3 to c1", "c3", "c1")
	a.create("root", back)

	// administrators see all, users with tunnels only doors whose two devices they can access
	assert.Equal(t, []string{"c1 to c2", "c1 to private", "c3 to c1"}, doorNames(a.list("root", "")))
	assert.Equal(t, []string{"c1 to c2", "c3 to c1"}, doorNames(a.list("tunnels", "")))
	assert.Equal(t, []string{"c1 to c2", "c3 to c1"}, doorNames(a.list("vault-tunnels", "")))
	// filter[client_id] matches the entry or the exit
	assert.Equal(t, []string{"c1 to c2"}, doorNames(a.list("root", "?filter[client_id]=c2")))
	assert.Equal(t, []string{"c1 to c2", "c1 to private", "c3 to c1"}, doorNames(a.list("root", "?filter[client_id]=c1")))
	assert.Equal(t, []string{"c1 to private"}, doorNames(a.list("root", "?filter[client_id]=private")))
	assert.Empty(t, doorNames(a.list("tunnels", "?filter[client_id]=private")))

	a.ok(http.StatusOK, "tunnels", http.MethodGet, "/doors/"+open.ID, nil)
	code, _ := a.do("tunnels", http.MethodGet, "/doors/"+private.ID, nil)
	assert.Equal(t, http.StatusNotFound, code, "as if it didn't exist")

	for _, user := range []string{"commands", "vault"} {
		c, body := a.do(user, http.MethodGet, "/doors", nil)
		assert.Equal(t, http.StatusForbidden, c, "%s: %s", user, body)
		code, _ = a.do(user, http.MethodGet, "/doors/"+open.ID, nil)
		assert.Equal(t, http.StatusForbidden, code, user)
	}
	for _, user := range []string{"tunnels", "commands", "vault-tunnels"} {
		code, _ = a.do(user, http.MethodPost, "/doors", newDoorInput("x", "c2", "c3"))
		assert.Equal(t, http.StatusForbidden, code, user)
		code, _ = a.do(user, http.MethodPut, "/doors/"+open.ID, newDoorInput("x", "c1", "c2"))
		assert.Equal(t, http.StatusForbidden, code, user)
		code, _ = a.do(user, http.MethodDelete, "/doors/"+open.ID, nil)
		assert.Equal(t, http.StatusForbidden, code, user)
	}
	code, _ = a.do("", http.MethodGet, "/doors", nil)
	assert.Equal(t, http.StatusUnauthorized, code)
	assert.Len(t, a.list("root", ""), 3, "nothing changed")
}

// Without the doors service (C2) the API still answers, from what the devices reported.
func TestDoorsAPIStatusWithoutService(t *testing.T) {
	a := newDoorsAPI(t)
	a.al.doors.service = nil
	d := a.create("root", newDoorInput("d", "c1", "c2"))
	assert.Equal(t, doors.StatusEntryNotConfigured, d.Status)
	assert.Contains(t, d.StatusDetail, "isn't in the rport.conf")
	assert.Contains(t, d.EntryConfig, "[[doors.entry]]")
	assert.Contains(t, d.ExitConfig, "[[doors.exit]]")
	assert.Equal(t, 0, d.OpenConnections)
}

// The claim, exactly as decided, and with it the two hops Procy doesn't encrypt.
// Deleting a device deletes its doors (a foreign key): the service is told of each, or their connections would go on.
func TestDeletingADeviceTellsItsDoors(t *testing.T) {
	a := newDoorsAPI(t)
	asEntry := a.create("root", newDoorInput("from c1", "c1", "c2"))
	in := newDoorInput("to c1", "c2", "c1")
	in["listen"] = "192.0.2.21:11112"
	asExit := a.create("root", in)
	a.al.doors.changes.wait()
	told := len(a.service.calls())

	c1, err := a.al.clientService.GetByID(storageTestCtx(), "c1")
	require.NoError(t, err)
	c1.SetDisconnectedNow()
	a.ok(http.StatusNoContent, "root", http.MethodDelete, "/clients/c1", nil)
	a.al.doors.changes.wait()
	assert.ElementsMatch(t, []string{asEntry.ID, asExit.ID}, a.service.calls()[told:])
}

// Deleting a door's first entry or exit while it has others of that role: the next one moves up, and the audit log
// says so; deleting its last one of a role deletes the door, also in the audit log (#41 M4).
func TestDeletingAFirstDeviceMovesTheNextUp(t *testing.T) {
	a := newDoorsAPI(t)
	in := newDoorInput("group", "", "")
	delete(in, "entry_client_id")
	delete(in, "exit_client_id")
	in["entry_client_ids"] = []string{"c1", "c3"}
	in["exit_client_ids"] = []string{"c2"}
	d := a.create("root", in)
	before := len(a.doorAudit())

	deleteDevice := func(id string) {
		t.Helper()
		c, err := a.al.clientService.GetByID(storageTestCtx(), id)
		require.NoError(t, err)
		c.SetDisconnectedNow()
		a.ok(http.StatusNoContent, "root", http.MethodDelete, "/clients/"+id, nil)
	}
	deleteDevice("c1")
	var got doorAnswer
	require.NoError(t, json.Unmarshal(a.ok(http.StatusOK, "root", http.MethodGet, "/doors/"+d.ID, nil), &got))
	assert.Equal(t, "c3", got.EntryClientID)
	assert.Equal(t, []string{"c3"}, got.EntryClientIDs)
	audit := a.doorAudit()[before:]
	require.Len(t, audit, 1)
	assert.Equal(t, auditlog.ActionUpdate, audit[0].Action)
	assert.Equal(t, d.ID, audit[0].ID)
	var values struct{ Old, New *doors.Door }
	require.NoError(t, json.Unmarshal([]byte(audit[0].Request), &values))
	require.NotNil(t, values.Old)
	require.NotNil(t, values.New)
	assert.Equal(t, []string{"c1", "c3"}, values.Old.EntryClientIDs)
	assert.Equal(t, []string{"c3"}, values.New.EntryClientIDs)

	deleteDevice("c2") // the only exit
	a.ok(http.StatusNotFound, "root", http.MethodGet, "/doors/"+d.ID, nil)
	audit = a.doorAudit()[before:]
	require.Len(t, audit, 2)
	assert.Equal(t, auditlog.ActionDelete, audit[1].Action)
}

func TestDoorsAPIDocClaim(t *testing.T) {
	b, err := os.ReadFile("../api-doc/openapi/components/schemas/Door.yaml")
	require.NoError(t, err)
	doc := strings.Join(strings.Fields(string(b)), " ")
	assert.Contains(t, doc, "Procy servers relay this traffic encrypted and don't see its contents.")
	assert.Contains(t, doc, "The hop from the LAN machine to the entry device, and the hop from the exit device to the target, are not encrypted by Procy.")
	assert.NotContains(t, strings.ToLower(doc), "can't read your data")
}

// A door with several entries and exits: given as lists, kept by a PUT without them (an older client of the API),
// checked device by device, and seen only by users who can access all its devices.
func TestDoorsAPIGroups(t *testing.T) {
	a := newDoorsAPI(t)
	in := newDoorInput("failover", "", "")
	delete(in, "entry_client_id")
	delete(in, "exit_client_id")
	in["entry_client_ids"] = []string{"c1", "c3"}
	in["exit_client_ids"] = []string{"c2", "private"}
	d := a.create("root", in)
	assert.Equal(t, "c1", d.EntryClientID, "the first of each list")
	assert.Equal(t, "c2", d.ExitClientID)
	assert.Equal(t, []string{"c1", "c3"}, d.EntryClientIDs)
	assert.Equal(t, []string{"c2", "private"}, d.ExitClientIDs)

	var got struct {
		doorAnswer
		Devices []doors.DeviceStatus `json:"devices"`
	}
	require.NoError(t, json.Unmarshal(a.ok(http.StatusOK, "root", http.MethodGet, "/doors/"+d.ID, nil), &got))
	assert.Equal(t, []string{"c1", "c3"}, got.EntryClientIDs)

	// a PUT without the lists, as before them: the door keeps its other devices
	change := newDoorInput("failover, renamed", "c1", "c2")
	var changed doorAnswer
	require.NoError(t, json.Unmarshal(a.ok(http.StatusOK, "root", http.MethodPut, "/doors/"+d.ID, change), &changed))
	assert.Equal(t, []string{"c1", "c3"}, changed.EntryClientIDs)
	assert.Equal(t, []string{"c2", "private"}, changed.ExitClientIDs)
	// … unless it names another first device: then that one only
	change = newDoorInput("failover", "c1", "private")
	require.NoError(t, json.Unmarshal(a.ok(http.StatusOK, "root", http.MethodPut, "/doors/"+d.ID, change), &changed))
	assert.Equal(t, []string{"c1", "c3"}, changed.EntryClientIDs)
	assert.Equal(t, []string{"private"}, changed.ExitClientIDs)

	// users see it only with access to every device: "private" isn't theirs
	in["exit_client_ids"] = []string{"c2", "private"}
	require.NoError(t, json.Unmarshal(a.ok(http.StatusOK, "root", http.MethodPut, "/doors/"+d.ID, in), &changed))
	assert.Empty(t, a.list("tunnels", ""))
	in["exit_client_ids"] = []string{"c2"}
	require.NoError(t, json.Unmarshal(a.ok(http.StatusOK, "root", http.MethodPut, "/doors/"+d.ID, in), &changed))
	assert.Len(t, a.list("tunnels", ""), 1)

	for name, tc := range map[string]struct {
		change func(in map[string]any)
		has    string
	}{
		"unknown device in a list": {func(in map[string]any) { in["exit_client_ids"] = []string{"c2", "nope"} }, "exit_client_ids"},
		"single isn't the first":   {func(in map[string]any) { in["entry_client_id"] = "c3" }, "entry_client_id"},
		"a device in both roles":   {func(in map[string]any) { in["exit_client_ids"] = []string{"c2", "c3"} }, ""},
		"a device twice":           {func(in map[string]any) { in["entry_client_ids"] = []string{"c1", "c1"} }, "twice"},
		"more than doors.MaxDevices": {func(in map[string]any) {
			in["entry_client_ids"] = []string{"c1", "a", "b", "c", "d", "e", "f", "g", "h"}
		}, "at most"},
	} {
		in := newDoorInput("g", "", "")
		in["listen"] = "192.0.2.20:104"
		delete(in, "entry_client_id")
		delete(in, "exit_client_id")
		in["entry_client_ids"] = []string{"c1", "c3"}
		in["exit_client_ids"] = []string{"c2"}
		tc.change(in)
		code, body := a.do("root", http.MethodPost, "/doors", in)
		assert.Equal(t, http.StatusBadRequest, code, "%s: %s", name, body)
		assert.Contains(t, body, tc.has, name)
	}
}

// The status says that tunnels take several entry and exit devices only where the doors API does, so the UI sends the
// lists only to such a server (a server of 0.35 refuses unknown fields).
func TestDoorMembersCapability(t *testing.T) {
	assert.True(t, newDoorsAPI(t).al.statusCapabilities().DoorMembers)
	assert.True(t, newDoorsAPI(t).al.statusCapabilities().DoorsFromServer)
	assert.False(t, newStatusTestListener(&chconfig.Config{}, nil).statusCapabilities().DoorMembers)
}
