package chserver

import (
	"context"
	"encoding/json"
	"net/http"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/server/auditlog"
	"github.com/pohcee/procy-server/server/chconfig"
	"github.com/pohcee/procy-server/server/directconn"
	"github.com/pohcee/procy-server/server/dispatch"
	"github.com/pohcee/procy-server/share/direct/introduce"
	"github.com/pohcee/procy-server/share/query"
)

// directSender plays the devices.
type directSender struct {
	puts  chan introduce.Settings
	mu    sync.Mutex // the rest
	state introduce.State
	offer *introduce.OfferRequest
	reply *introduce.Answer
	err   error
}

func (s *directSender) PutDirect(_ context.Context, _ string, set introduce.Settings) (*introduce.State, error) {
	s.puts <- set
	return &introduce.State{State: introduce.StateReady, Target: set.Target}, nil
}

func (s *directSender) DirectCheck(context.Context, string) (*introduce.State, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	st := s.state
	return &st, nil
}

func (s *directSender) DirectOffer(_ context.Context, _ string, o introduce.OfferRequest) (*introduce.Answer, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.offer = &o
	return s.reply, s.err
}

func (s *directSender) answers(a *introduce.Answer, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.reply, s.err = a, err
}

func newDirectDevicesAPI(t *testing.T) (*doorsTestAPI, *directSender) {
	a := newDoorsAPI(t, func(c *chconfig.Config) { c.Direct.STUNServers = []string{"stun.example.com:3478"} })
	require.NotNil(t, a.al.direct.service)
	s := &directSender{puts: make(chan introduce.Settings, 20), err: dispatch.ErrDirectUnsupported}
	svc, err := directconn.NewService(t.Context(), directconn.Options{Store: a.repos.DirectConnections,
		Clients: directClients{a.al.clientService}, Sender: s, STUN: a.al.config.Direct.STUNServers})
	require.NoError(t, err)
	a.al.direct.service = svc
	now := time.Now()
	for _, id := range []string{"c1", "private"} {
		c, err := a.al.clientService.GetByID(storageTestCtx(), id)
		require.NoError(t, err)
		c.DirectVersion, c.ConnectedAt = 1, &now
	}
	return a, s
}

func (a *doorsTestAPI) data(user, method, path string, body, into any) {
	a.t.Helper()
	require.NoError(a.t, json.Unmarshal(a.ok(http.StatusOK, user, method, path, body), into))
}

func sentSettings(t *testing.T, s *directSender) introduce.Settings {
	t.Helper()
	select {
	case set := <-s.puts:
		return set
	case <-time.After(5 * time.Second):
		t.Fatal("nothing was sent")
		return introduce.Settings{}
	}
}

func TestDirectDevicesAPI(t *testing.T) {
	a, s := newDirectDevicesAPI(t)
	const key = "11qYAYKxCrfVS_7TyWQHOg7hcvPapiMlrwIaaPcHURo"
	org := map[string]any{"keys": []map[string]string{{"id": "k", "key": key}}, "origins": []string{"https://app.example.com"}, "procy_path": "direct_first"}
	var set directSettingPayload
	a.data("root", http.MethodPut, "/organization/direct", org, &set)
	assert.Equal(t, "direct_first", set.ProcyPath)
	assert.Equal(t, []string{"stun.example.com:3478"}, set.STUNServers)
	delete(org, "procy_path")
	a.data("root", http.MethodPut, "/organization/direct", org, &set)
	assert.Equal(t, "direct_first", set.ProcyPath, "kept")
	for len(s.puts) > 0 {
		<-s.puts
	}

	tunnel := map[string]any{"name": " Uploads ", "target": "127.0.0.1:8090", "enabled": true}
	var v directDeviceView
	a.data("root", http.MethodPut, "/clients/c1/direct", map[string]any{"tunnel": tunnel}, &v)
	require.NotNil(t, v.Web)
	assert.Equal(t, "Uploads", v.Web.Name)
	assert.Nil(t, v.Forwarded)
	assert.True(t, v.Supported)
	assert.Equal(t, "root", v.UpdatedBy)
	require.Eventually(t, func() bool { return sentSettings(t, s).Target == "127.0.0.1:8090" }, 5*time.Second, time.Millisecond)

	// a part that is left out stays, null removes it
	a.data("root", http.MethodPut, "/clients/c1/direct", map[string]any{"forwarded": map[string]any{"udp_port": 5000}}, &v)
	require.NotNil(t, v.Forwarded)
	assert.Equal(t, 5000, v.Forwarded.UDPPort)
	assert.NotNil(t, v.Web)
	tunnel["target"] = "127.0.0.1:8091"
	a.data("root", http.MethodPut, "/clients/c1/direct", map[string]any{"tunnel": tunnel}, &v)
	v = directDeviceView{}
	a.data("root", http.MethodPut, "/clients/c1/direct", map[string]any{"forwarded": nil}, &v)
	assert.Nil(t, v.Forwarded)
	assert.Equal(t, "127.0.0.1:8091", v.Web.Target)

	for name, in := range map[string]any{
		"not on the device": map[string]any{"tunnel": map[string]any{"name": "x", "target": "192.0.2.1:80"}},
		"no name":           map[string]any{"tunnel": map[string]any{"target": "127.0.0.1:80"}},
		"port":              map[string]any{"forwarded": map[string]any{"udp_port": 70000}},
		"unreadable":        map[string]any{"tunnel": 3},
	} {
		code, body := a.do("root", http.MethodPut, "/clients/c1/direct", in)
		assert.Equal(t, http.StatusBadRequest, code, name)
		assert.Contains(t, body, "invalid_direct", name)
	}

	// both values of a change of the port are in the audit log
	entries, err := a.repos.AuditLog.List(storageTestCtx(), &query.ListOptions{
		Sorts: []query.SortOption{{Column: "timestamp", IsASC: true}}, Pagination: &query.Pagination{Limit: "100", Offset: "0"}})
	require.NoError(t, err)
	found := false
	for _, e := range entries {
		var c directAuditValues
		if e.Application == auditlog.ApplicationClientDirect && json.Unmarshal([]byte(e.Request), &c) == nil && c.Old.Target() == "127.0.0.1:8090" &&
			c.New.Target() == "127.0.0.1:8091" {
			found = true
			assert.Equal(t, "root", e.Username)
			assert.Equal(t, "c1", e.ClientID)
		}
	}
	assert.True(t, found)

	// who sees what
	a.data("root", http.MethodPut, "/clients/private/direct", map[string]any{"tunnel": tunnel}, &v)
	names := func(user string) []string {
		var list []directDeviceView
		a.data(user, http.MethodGet, "/direct-tunnels", nil, &list)
		out := []string{}
		for _, d := range list {
			out = append(out, d.ClientID)
		}
		return out
	}
	assert.Equal(t, []string{"c1", "private"}, names("root"))
	assert.Equal(t, []string{"c1"}, names("tunnels"))
	for _, r := range []struct {
		user, method, path string
		code               int
	}{
		{"vault", http.MethodGet, "/direct-tunnels", 403}, {"tunnels", http.MethodGet, "/clients/private/direct", 403},
		{"tunnels", http.MethodGet, "/clients/c1/direct", 200}, {"tunnels", http.MethodPut, "/clients/c1/direct", 403},
		{"tunnels", http.MethodGet, "/clients/c1/direct/check", 200}, {"tunnels", http.MethodPost, "/clients/c1/direct/check", 200},
		{"tunnels", http.MethodPost, "/clients/c1/direct/test", 403}, {"root", http.MethodGet, "/clients/gone/direct", 404},
	} {
		code, body := a.do(r.user, r.method, r.path, map[string]any{})
		assert.Equal(t, r.code, code, "%v %s", r, body)
	}
}

func TestDirectCheckAndTestAPI(t *testing.T) {
	a, s := newDirectDevicesAPI(t)
	var c directconn.Check
	a.data("root", http.MethodGet, "/clients/c1/direct/check", nil, &c)
	assert.Equal(t, directconn.ReasonNotSetUp, c.Reason)
	a.data("root", http.MethodPut, "/organization/direct", map[string]any{"keys": []map[string]string{{"id": "k", "key": "11qYAYKxCrfVS_7TyWQHOg7hcvPapiMlrwIaaPcHURo"}}}, &struct{}{})
	a.data("root", http.MethodPut, "/clients/c1/direct", map[string]any{"tunnel": map[string]any{"name": "x", "target": "127.0.0.1:80", "enabled": true}}, &struct{}{})
	yes := true
	s.mu.Lock()
	s.state = introduce.State{State: introduce.StateReady, Program: &yes, STUN: &yes, SamePort: &yes}
	s.mu.Unlock()
	c = directconn.Check{}
	a.data("root", http.MethodPost, "/clients/c1/direct/check", nil, &c)
	assert.Equal(t, directconn.ResultReady, c.Result)
	assert.False(t, c.At.IsZero())
	c = directconn.Check{}
	a.data("root", http.MethodGet, "/clients/c1/direct/check", nil, &c)
	assert.Equal(t, directconn.ResultReady, c.Result)

	test := func() directTestResult {
		var r directTestResult
		a.data("root", http.MethodPost, "/clients/c1/direct/test", map[string]any{"offers": []string{"v=0"}}, &r)
		return r
	}
	s.answers(&introduce.Answer{Status: 200, Body: json.RawMessage(`{"answers":["v=1"]}`)}, nil)
	assert.Equal(t, directTestResult{Answers: []string{"v=1"}}, test())
	assert.Equal(t, introduce.OfferRequest{Test: true, Offers: []string{"v=0"}}, *s.offer)
	s.answers(&introduce.Answer{Status: 503, Body: json.RawMessage(`{"code":"busy"}`)}, nil)
	assert.Equal(t, "busy", test().Code)
	s.answers(nil, dispatch.ErrDirectUnsupported)
	assert.Equal(t, "update_needed", test().Code)
	s.answers(nil, dispatch.ErrClientNotConnected)
	assert.Equal(t, "offline", test().Code)
	code, _ := a.do("root", http.MethodPost, "/clients/c1/direct/test", map[string]any{"offers": []string{"a", "b"}})
	assert.Equal(t, 400, code)
	for range directPerDevice {
		code, _ = a.do("root", http.MethodPost, "/clients/c1/direct/check", nil)
	}
	assert.Equal(t, http.StatusTooManyRequests, code)
}

func TestDoorPathAPI(t *testing.T) {
	a := newDoorsAPI(t)
	in := newDoorInput("d", "c1", "c2")
	assert.Equal(t, "relay", a.create("root", in).Path)
	in["listen"], in["path"] = "192.0.2.20:2", "direct"
	d := a.create("root", in)
	assert.Equal(t, "direct", d.Path)
	delete(in, "path")
	var got doorAnswer
	a.data("root", http.MethodPut, "/doors/"+d.ID, in, &got)
	assert.Equal(t, "direct", got.Path, "kept")
	in["path"] = "sideways"
	code, body := a.do("root", http.MethodPut, "/doors/"+d.ID, in)
	assert.Equal(t, http.StatusBadRequest, code, body)
}
