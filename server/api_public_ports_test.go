package chserver

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/server/api"
	"github.com/pohcee/procy-server/server/api/users"
	"github.com/pohcee/procy-server/server/auditlog"
	auditconfig "github.com/pohcee/procy-server/server/auditlog/config"
	"github.com/pohcee/procy-server/server/chconfig"
	"github.com/pohcee/procy-server/server/clients"
	"github.com/pohcee/procy-server/server/clients/clientdata"
	"github.com/pohcee/procy-server/server/clients/clienttunnel"
	"github.com/pohcee/procy-server/server/clients/storedtunnels"
	"github.com/pohcee/procy-server/server/portuse"
	"github.com/pohcee/procy-server/server/publicports"
	"github.com/pohcee/procy-server/share/models"
	"github.com/pohcee/procy-server/share/query"
	"github.com/pohcee/procy-server/share/tenant"
)

// memPublicPorts is a publicports.Store in memory.
type memPublicPorts struct {
	mu  sync.Mutex
	st  *publicports.Setting
	err error
}

func (m *memPublicPorts) Get(context.Context) (publicports.Setting, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.err != nil {
		return publicports.Setting{}, false, m.err
	}
	if m.st == nil {
		return publicports.Setting{}, false, nil
	}
	return *m.st, true, nil
}

func (m *memPublicPorts) Set(_ context.Context, mode publicports.Mode, by string) (publicports.Setting, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.st = &publicports.Setting{Mode: mode, UpdatedBy: by, UpdatedAt: time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC)}
	return *m.st, nil
}

func (m *memPublicPorts) Init(context.Context, tenant.ID, publicports.Mode) error { return nil }

// clusterPublicPorts is a Postgres-like store: it knows whether nodes are updating.
type clusterPublicPorts struct {
	memPublicPorts
	updating bool
}

func (c *clusterPublicPorts) NodesUpdating(context.Context, string) (bool, error) {
	return c.updating, nil
}

type memOpeners []portuse.Opener

// memStoredTunnels is a storedtunnels.Provider in memory.
type memStoredTunnels struct{ tunnels []*storedtunnels.StoredTunnel }

func (m *memStoredTunnels) Delete(context.Context, string, string) error { return nil }
func (m *memStoredTunnels) Insert(_ context.Context, t *storedtunnels.StoredTunnel) error {
	m.tunnels = append(m.tunnels, t)
	return nil
}
func (m *memStoredTunnels) Update(context.Context, *storedtunnels.StoredTunnel) error { return nil }
func (m *memStoredTunnels) List(_ context.Context, clientID string, _ *query.ListOptions) ([]*storedtunnels.StoredTunnel, error) {
	var out []*storedtunnels.StoredTunnel
	for _, t := range m.tunnels {
		if t.ClientID == clientID {
			out = append(out, t)
		}
	}
	return out, nil
}
func (m *memStoredTunnels) Count(context.Context, string, *query.ListOptions) (int, error) {
	return len(m.tunnels), nil
}

// closingDispatcher records the tunnels it closes.
type closingDispatcher struct {
	recordingDispatcher
	mu     sync.Mutex
	closed []string
	aclErr error
	// wait, if set, runs before a tunnel is closed
	wait func(tunnelID string)
}

func (d *closingDispatcher) CloseTunnel(_ context.Context, clientID, tunnelID string, _ bool) error {
	if d.wait != nil {
		d.wait(tunnelID)
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	d.closed = append(d.closed, clientID+"/"+tunnelID)
	return nil
}

func (d *closingDispatcher) SetTunnelACL(context.Context, string, string, *string) error {
	return d.aclErr
}

// testCheck and testWhy stand for publicports.Check and Why (stream A): off refuses all, list refuses no ACL.
func testCheck(m publicports.Mode, r models.Remote) *publicports.Refusal {
	switch {
	case m == publicports.Off:
		return publicports.RefusedOff
	case m == publicports.List && (r.ACL == nil || *r.ACL == ""):
		return publicports.RefusedListRequired
	}
	return nil
}

func testWhy(m publicports.Mode, acl *string) string {
	switch {
	case m == publicports.Off:
		return publicports.WhyOff
	case m == publicports.List && (acl == nil || *acl == ""):
		return publicports.WhyNoList
	}
	return publicports.WhyAllowed
}

type publicPortsFixture struct {
	al      *APIListener
	store   publicports.Store
	disp    *closingDispatcher
	stored  *memStoredTunnels
	audit   *memAuditLog
	openers memOpeners
}

func newPublicPortsFixture(t *testing.T, store publicports.Store, maxMode string, tunnels ...*clienttunnel.Tunnel) *publicPortsFixture {
	t.Helper()
	c1 := clients.New(t).ID("c1").Logger(testLog).Build()
	c1.SetTunnels(tunnels)
	f := &publicPortsFixture{store: store, disp: &closingDispatcher{}, stored: &memStoredTunnels{}, audit: &memAuditLog{}}
	audit, err := auditlog.New(context.Background(), testLog, noClients{}, auditconfig.Config{Enable: true}, f.audit)
	require.NoError(t, err)
	admin := &users.User{Username: "admin", Groups: []string{users.Administrators}}
	member := &users.User{Username: "member", Groups: []string{"staff"}}
	cfg := &chconfig.Config{API: chconfig.APIConfig{MaxRequestBytes: 1 << 20}}
	cfg.PublicPorts.Max = maxMode
	f.al = &APIListener{
		insecureForTests: true,
		apiServices: &apiServices{
			clientService: clients.NewClientService(nil, nil, clients.NewClientRepository([]*clientdata.Client{c1}, &hour, testLog), testLog, nil),
			config:        cfg,
			dispatcher:    f.disp,
			auditLog:      audit,
		},
		userService:   users.NewAPIService(users.NewStaticProvider([]*users.User{admin, member}), false, 0, -1),
		Logger:        testLog,
		storedTunnels: storedtunnels.New(f.stored),
		publicPorts: &publicPortsAPI{store: store, stored: f.stored, check: testCheck, why: testWhy,
			version: "1.0.0", now: time.Now},
	}
	f.al.publicPorts.openers = &f.openers
	f.al.initRouter()
	return f
}

func (m *memOpeners) Openers(context.Context, time.Time) ([]portuse.Opener, error) { return *m, nil }

func (f *publicPortsFixture) do(t *testing.T, user, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	ctx := api.WithUser(tenant.WithID(context.Background(), tenant.Default), user)
	req := httptest.NewRequest(method, "/api/v1"+path, strings.NewReader(body)).WithContext(ctx)
	w := httptest.NewRecorder()
	f.al.router.ServeHTTP(w, req)
	return w
}

func strptr(s string) *string { return &s }

func openTunnel(id, port string, acl *string) *clienttunnel.Tunnel {
	return &clienttunnel.Tunnel{ID: id, Remote: models.Remote{LocalPort: port, Protocol: models.ProtocolTCP, ACL: acl, Owner: "admin"}}
}

func TestPublicPortsGet(t *testing.T) {
	f := newPublicPortsFixture(t, &memPublicPorts{}, "list")

	w := f.do(t, "member", http.MethodGet, "/organization/public-ports", "")
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.JSONEq(t, `{"data":{"mode":"open","effective":"list","max":"list","choices":["off","list"],
		"updated_at":null,"updated_by":""}}`, w.Body.String(), "no row reads as open, capped by max")
}

func TestPublicPortsConfirm(t *testing.T) {
	store := &memPublicPorts{}
	f := newPublicPortsFixture(t, store, "", openTunnel("t1", "20001", nil), openTunnel("t2", "20002", strptr("10.0.0.0/8")))
	f.openers = memOpeners{{Username: "alice", ClientID: "c1", Port: 20001, Protocol: "tcp", OpenedBy: "api", ACLClass: publicports.WhyNoList, Times: 3,
		LastOpenedAt: time.Now()}}

	w := f.do(t, "admin", http.MethodGet, "/organization/public-ports/impact?mode=list", "")
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	var impact struct {
		Data publicports.Impact `json:"data"`
	}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &impact))
	require.Len(t, impact.Data.Tunnels, 1)
	assert.Equal(t, "t1", impact.Data.Tunnels[0].TunnelID)
	assert.Equal(t, publicports.WhyNoList, impact.Data.Tunnels[0].Why)
	assert.Equal(t, 20001, impact.Data.Tunnels[0].Port)
	require.Len(t, impact.Data.Openers, 1)
	assert.Equal(t, "alice", impact.Data.Openers[0].Username)
	require.NotEmpty(t, impact.Data.ETag)

	// lowering without the confirmation: 409, with the impact in meta.impact, nothing changed
	w = f.do(t, "admin", http.MethodPut, "/organization/public-ports", `{"mode":"list"}`)
	require.Equal(t, http.StatusConflict, w.Code, w.Body.String())
	var conflict struct {
		Errors []api.ErrorPayloadItem `json:"errors"`
		Meta   struct {
			Impact publicports.Impact `json:"impact"`
		} `json:"meta"`
	}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &conflict))
	require.Len(t, conflict.Errors, 1)
	assert.Equal(t, publicports.ErrCodeConfirm, conflict.Errors[0].Code)
	assert.Equal(t, impact.Data.ETag, conflict.Meta.Impact.ETag)
	assert.Equal(t, publicports.List, conflict.Meta.Impact.Mode)
	assert.Nil(t, store.st)
	assert.Empty(t, f.disp.closed)

	// a stale confirmation is refused too
	w = f.do(t, "admin", http.MethodPut, "/organization/public-ports", `{"mode":"list","confirm":"stale"}`)
	require.Equal(t, http.StatusConflict, w.Code, w.Body.String())

	w = f.do(t, "admin", http.MethodPut, "/organization/public-ports", `{"mode":"list","confirm":"`+impact.Data.ETag+`"}`)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	var out struct {
		Data struct {
			Mode      publicports.Mode     `json:"mode"`
			UpdatedBy string               `json:"updated_by"`
			Closed    []publicports.Closed `json:"closed"`
		} `json:"data"`
	}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &out))
	assert.Equal(t, publicports.List, out.Data.Mode)
	assert.Equal(t, "admin", out.Data.UpdatedBy)
	require.Len(t, out.Data.Closed, 1)
	assert.Equal(t, "t1", out.Data.Closed[0].TunnelID)
	assert.Equal(t, []string{"c1/t1"}, f.disp.closed)
	require.NotNil(t, store.st)
	assert.Equal(t, publicports.List, store.st.Mode)

	// audited: the change, and the tunnel it closed
	f.audit.mu.Lock()
	defer f.audit.mu.Unlock()
	var apps []string
	for _, e := range f.audit.entries {
		apps = append(apps, e.Application+" "+e.Action)
		if e.Application == auditlog.ApplicationOrganizationPublicPorts {
			assert.JSONEq(t, `{"from":"open","to":"list"}`, e.Request)
			assert.JSONEq(t, `{"closed":1}`, e.Response)
		}
		if e.Application == auditlog.ApplicationClientTunnel {
			assert.Equal(t, "c1", e.ClientID)
			assert.Equal(t, "t1", e.ID)
		}
	}
	assert.ElementsMatch(t, []string{"client.tunnel delete", "organization.public_ports update"}, apps)
}

func TestPublicPortsLowerWithNothingToConfirm(t *testing.T) {
	store := &memPublicPorts{}
	f := newPublicPortsFixture(t, store, "")

	w := f.do(t, "admin", http.MethodPut, "/organization/public-ports", `{"mode":"off"}`)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Contains(t, w.Body.String(), `"closed":[]`)
	assert.Equal(t, publicports.Off, store.st.Mode)
}

func TestPublicPortsRaiseNoConfirm(t *testing.T) {
	store := &memPublicPorts{st: &publicports.Setting{Mode: publicports.Off}}
	f := newPublicPortsFixture(t, store, "", openTunnel("t1", "20001", nil))

	w := f.do(t, "admin", http.MethodPut, "/organization/public-ports", `{"mode":"open"}`)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Equal(t, publicports.Open, store.st.Mode)
	assert.Empty(t, f.disp.closed)
}

func TestPublicPortsInvalidAndAboveMax(t *testing.T) {
	f := newPublicPortsFixture(t, &memPublicPorts{}, "list")

	w := f.do(t, "admin", http.MethodPut, "/organization/public-ports", `{"mode":"wide"}`)
	assert.Equal(t, http.StatusBadRequest, w.Code, w.Body.String())
	w = f.do(t, "admin", http.MethodPut, "/organization/public-ports", `{"mode":"open"}`)
	assert.Equal(t, http.StatusBadRequest, w.Code, w.Body.String())
	assert.Contains(t, w.Body.String(), publicports.ErrCodeAboveMax)
	w = f.do(t, "admin", http.MethodGet, "/organization/public-ports/impact?mode=wide", "")
	assert.Equal(t, http.StatusBadRequest, w.Code, w.Body.String())
}

func TestPublicPortsNodesUpdating(t *testing.T) {
	store := &clusterPublicPorts{updating: true}
	f := newPublicPortsFixture(t, store, "")

	w := f.do(t, "admin", http.MethodPut, "/organization/public-ports", `{"mode":"off"}`)
	require.Equal(t, http.StatusConflict, w.Code, w.Body.String())
	assert.Contains(t, w.Body.String(), publicports.ErrCodeNodesUpdating)
	assert.Contains(t, w.Body.String(), publicports.MsgNodesUpdating)
	assert.Nil(t, store.st)

	store.updating = false
	w = f.do(t, "admin", http.MethodPut, "/organization/public-ports", `{"mode":"off"}`)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
}

func TestPublicPortsTunnelPutCodes(t *testing.T) {
	store := &memPublicPorts{st: &publicports.Setting{Mode: publicports.Off}}
	f := newPublicPortsFixture(t, store, "")

	w := f.do(t, "admin", http.MethodPut, "/clients/c1/tunnels?remote=22", "")
	require.Equal(t, http.StatusForbidden, w.Code, w.Body.String())
	assert.Contains(t, w.Body.String(), publicports.ErrCodeOff)

	store.st.Mode = publicports.List
	w = f.do(t, "admin", http.MethodPut, "/clients/c1/tunnels?remote=22", "")
	require.Equal(t, http.StatusBadRequest, w.Code, w.Body.String())
	assert.Contains(t, w.Body.String(), publicports.ErrCodeListRequired)

	store.err = assert.AnError
	w = f.do(t, "admin", http.MethodPut, "/clients/c1/tunnels?remote=22&acl=10.0.0.1", "")
	require.Equal(t, http.StatusServiceUnavailable, w.Code, w.Body.String())
	assert.Contains(t, w.Body.String(), publicports.ErrCodeUnknown)
}

func TestPublicPortsTunnelPutOpenUnchanged(t *testing.T) {
	f := newPublicPortsFixture(t, &memPublicPorts{}, "")

	w := f.do(t, "admin", http.MethodPut, "/clients/c1/tunnels?remote=22", "")
	assert.NotContains(t, w.Body.String(), "PUBLIC_PORTS", "open checks nothing")
}

func TestPublicPortsTunnelACLCodes(t *testing.T) {
	store := &memPublicPorts{st: &publicports.Setting{Mode: publicports.List}}
	f := newPublicPortsFixture(t, store, "", openTunnel("t1", "20001", strptr("10.0.0.1")))

	w := f.do(t, "admin", http.MethodPut, "/clients/c1/tunnels/t1/acl", `{"acl":null}`)
	require.Equal(t, http.StatusBadRequest, w.Code, w.Body.String())
	assert.Contains(t, w.Body.String(), publicports.ErrCodeListRequired)

	// the device's refusal keeps its code
	f.disp.aclErr = refusalError(publicports.RefusedListTooWide("0.0.0.0/0"))
	w = f.do(t, "admin", http.MethodPut, "/clients/c1/tunnels/t1/acl", `{"acl":"0.0.0.0/0"}`)
	require.Equal(t, http.StatusBadRequest, w.Code, w.Body.String())
	assert.Contains(t, w.Body.String(), publicports.ErrCodeListTooWide)

	f.disp.aclErr = nil
	w = f.do(t, "admin", http.MethodPut, "/clients/c1/tunnels/t1/acl", `{"acl":"10.0.0.2"}`)
	assert.Equal(t, http.StatusNoContent, w.Code, w.Body.String())
}

func TestPublicPortsStoredTunnelCodes(t *testing.T) {
	store := &memPublicPorts{st: &publicports.Setting{Mode: publicports.Off}}
	f := newPublicPortsFixture(t, store, "")

	w := f.do(t, "admin", http.MethodPost, "/clients/c1/stored-tunnels", `{"name":"db","remote_port":5432,"acl":"10.0.0.1"}`)
	require.Equal(t, http.StatusForbidden, w.Code, w.Body.String())
	assert.Contains(t, w.Body.String(), publicports.ErrCodeOff)
	w = f.do(t, "admin", http.MethodPut, "/clients/c1/stored-tunnels/x", `{"name":"db","remote_port":5432}`)
	require.Equal(t, http.StatusForbidden, w.Code, w.Body.String())
	assert.Empty(t, f.stored.tunnels)

	store.st.Mode = publicports.List
	w = f.do(t, "admin", http.MethodPost, "/clients/c1/stored-tunnels", `{"name":"db","remote_port":5432,"acl":"10.0.0.1"}`)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Len(t, f.stored.tunnels, 1)

	// the saved tunnel without a list is in the impact of off
	w = f.do(t, "admin", http.MethodGet, "/organization/public-ports/impact?mode=off", "")
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Contains(t, w.Body.String(), `"stored":[{"client_id":"c1"`)
}

// A node that doesn't answer for its tunnel doesn't hold up the tunnels on the others.
func TestPublicPortsClosesTheOthersWhileOneWaits(t *testing.T) {
	f := newPublicPortsFixture(t, &memPublicPorts{}, "", openTunnel("t1", "20001", nil), openTunnel("t2", "20002", nil), openTunnel("t3", "20003", nil))
	w := f.do(t, "admin", http.MethodGet, "/organization/public-ports/impact?mode=off", "")
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	var impact struct {
		Data publicports.Impact `json:"data"`
	}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &impact))
	require.Len(t, impact.Data.Tunnels, 3)

	var others sync.WaitGroup
	others.Add(2)
	stuck := impact.Data.Tunnels[0].TunnelID
	f.disp.wait = func(id string) {
		if id != stuck {
			others.Done()
			return
		}
		over := make(chan struct{})
		go func() { others.Wait(); close(over) }()
		select {
		case <-over:
		case <-time.After(5 * time.Second):
			t.Error("the other tunnels wait for the one that doesn't answer")
		}
	}
	w = f.do(t, "admin", http.MethodPut, "/organization/public-ports", `{"mode":"off","confirm":"`+impact.Data.ETag+`"}`)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	var out struct {
		Data struct {
			Closed []publicports.Closed `json:"closed"`
		} `json:"data"`
	}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &out))
	require.Len(t, out.Data.Closed, 3)
	for i, c := range out.Data.Closed {
		assert.Equal(t, impact.Data.Tunnels[i].TunnelID, c.TunnelID, "in the order of the impact")
	}
}
