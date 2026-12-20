package chserver

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/server/api"
	"github.com/pohcee/procy-server/server/api/users"
	"github.com/pohcee/procy-server/server/chconfig"
	"github.com/pohcee/procy-server/server/clients"
	"github.com/pohcee/procy-server/server/clients/clientdata"
	"github.com/pohcee/procy-server/server/clients/clienttunnel"
	"github.com/pohcee/procy-server/server/dispatch"
	"github.com/pohcee/procy-server/share/logger"
	"github.com/pohcee/procy-server/share/models"
	"github.com/pohcee/procy-server/share/tenant"
)

// tunnelDispatcher is a recordingDispatcher that records the tunnels it is asked to work on, too.
type tunnelDispatcher struct {
	recordingDispatcher
	started, closed, acls int
}

func (d *tunnelDispatcher) StartTunnels(_ context.Context, _ string, remotes []*models.Remote) ([]*clienttunnel.Tunnel, error) {
	d.started++
	return []*clienttunnel.Tunnel{{ID: "9", Remote: *remotes[0]}}, nil
}
func (d *tunnelDispatcher) CloseTunnel(context.Context, string, string, bool) error {
	d.closed++
	return nil
}
func (d *tunnelDispatcher) SetTunnelACL(context.Context, string, string, *string) error {
	d.acls++
	return nil
}

func TestRequestsWaitForAClientThatWasJustConnected(t *testing.T) {
	requests := map[string]struct {
		method, path, body string
		want               int
		done               func(d *tunnelDispatcher) int
	}{
		"command":      {http.MethodPost, "/commands", `{"command":"date"}`, http.StatusOK, func(d *tunnelDispatcher) int { return len(d.clientIDs()) }},
		"start tunnel": {http.MethodPut, "/tunnels?remote=22&check_port=0", "", http.StatusOK, func(d *tunnelDispatcher) int { return d.started }},
		"close tunnel": {http.MethodDelete, "/tunnels/2", "", http.StatusNoContent, func(d *tunnelDispatcher) int { return d.closed }},
		"tunnel ACL":   {http.MethodPut, "/tunnels/2/acl", `{"acl":"127.0.0.1"}`, http.StatusNoContent, func(d *tunnelDispatcher) int { return d.acls }},
		"updates":      {http.MethodPost, "/updates-status", "", http.StatusNoContent, func(*tunnelDispatcher) int { return 1 }},
	}
	back := func(c *clientdata.Client) { c.SetConnected() }
	for name, tc := range requests {
		onTunnel := strings.Contains(tc.path, "/tunnels/")
		for when, c := range map[string]struct {
			offline time.Duration
			back    func(c *clientdata.Client)
			ok      bool
			waits   bool
		}{
			"it comes back":                   {2 * time.Second, back, true, true},
			"another server's clock is ahead": {-2 * time.Second, back, true, true},
			"it stays away":                   {2 * time.Second, func(*clientdata.Client) {}, false, true},
			"it is long offline":              {time.Minute, back, false, false},
			"its tunnel ids moved": {2 * time.Second, func(c *clientdata.Client) {
				c.SetTunnels([]*clienttunnel.Tunnel{{ID: "1", Remote: c.GetTunnels()[1].Remote}, {ID: "2", Remote: models.Remote{RemoteHost: "0.0.0.0", RemotePort: "443"}}})
				c.SetConnected()
			}, !onTunnel, true},
		} {
			t.Run(name+"/"+when, func(t *testing.T) {
				client := clients.New(t).ID("c1").Logger(testLog).Build()
				at := clientdata.Now().Add(-c.offline)
				client.SetDisconnectedAt(&at)
				d := &tunnelDispatcher{}
				user := &users.User{Username: "admin", Groups: []string{users.Administrators}}
				al := &APIListener{
					insecureForTests: true,
					apiServices: &apiServices{
						clientService: clients.NewClientService(nil, nil, clients.NewClientRepository([]*clientdata.Client{client}, &hour, testLog), testLog, nil),
						config:        &chconfig.Config{API: chconfig.APIConfig{MaxRequestBytes: 1 << 20}},
						jobProvider:   NewJobProviderMock(),
						dispatcher:    d,
						grace:         dispatch.Grace{For: 300 * time.Millisecond, Every: 10 * time.Millisecond},
					},
					userService: users.NewAPIService(users.NewStaticProvider([]*users.User{user}), false, 0, -1),
					Logger:      testLog,
				}
				al.initRouter()

				timer := time.AfterFunc(100*time.Millisecond, func() { c.back(client) })
				defer timer.Stop()
				ctx := api.WithUser(tenant.WithID(context.Background(), tenant.Default), "admin")
				req := httptest.NewRequest(tc.method, "/api/v1/clients/c1"+tc.path, strings.NewReader(tc.body)).WithContext(ctx)
				w := httptest.NewRecorder()
				start := time.Now()
				al.router.ServeHTTP(w, req)

				if c.ok {
					require.Equal(t, tc.want, w.Code, w.Body.String())
					assert.Equal(t, 1, tc.done(d))
				} else {
					require.Equal(t, http.StatusNotFound, w.Code, w.Body.String())
					if name != "updates" {
						assert.Zero(t, tc.done(d))
					}
				}
				assert.Equal(t, c.waits, time.Since(start) > 80*time.Millisecond, "waited %s", time.Since(start))
			})
		}
	}
}

func TestActiveClientOfAnUnknownClient(t *testing.T) {
	al := &APIListener{Logger: testLog, apiServices: &apiServices{
		grace:         dispatch.DefaultGrace,
		clientService: clients.NewClientService(nil, nil, clients.NewClientRepository(nil, &hour, testLog), testLog, nil),
	}}
	start := time.Now()
	c, err := al.activeClient(tenant.WithID(context.Background(), tenant.Default), "nobody")
	require.NoError(t, err)
	assert.Nil(t, c)
	assert.Less(t, time.Since(start), 300*time.Millisecond)
	_, err = al.activeClient(context.Background(), "nobody")
	assert.ErrorIs(t, err, tenant.ErrMissing)
}

// oneClientStore is a client store that holds one client, as another process saved it.
type oneClientStore struct {
	clients.ClientStore
	client *clientdata.Client
}

func (s oneClientStore) Get(context.Context, string, *logger.Logger) (*clientdata.Client, error) {
	return s.client, nil
}

// A tunnel another process just opened is found although this process hasn't heard of it yet.
func TestActiveClientTunnelNotHeardOfYet(t *testing.T) {
	build := func(tunnels ...*clienttunnel.Tunnel) *clientdata.Client {
		c := clients.New(t).ID("c1").Logger(testLog).Build()
		c.SetTunnels(tunnels)
		c.SetConnected()
		return c
	}
	stored := build(&clienttunnel.Tunnel{ID: "9", Remote: models.Remote{RemoteHost: "0.0.0.0", RemotePort: "22"}})
	store := clients.KeepConnectionStateOnLoad(oneClientStore{client: stored})
	repo := clients.NewClientRepositoryWithDB([]*clientdata.Client{build()}, &hour, store, testLog)
	al := &APIListener{Logger: testLog, apiServices: &apiServices{
		grace:         dispatch.DefaultGrace,
		clientService: clients.NewClientService(nil, nil, repo, testLog, nil),
	}}
	ctx := tenant.WithID(context.Background(), tenant.Default)

	c, tunnel, err := al.activeClientTunnel(ctx, "c1", "9")
	require.NoError(t, err)
	require.NotNil(t, c)
	require.NotNil(t, tunnel)
	assert.Equal(t, "22", tunnel.RemotePort)

	c, tunnel, err = al.activeClientTunnel(ctx, "c1", "10")
	require.NoError(t, err)
	assert.NotNil(t, c)
	assert.Nil(t, tunnel, "one that isn't in the database either")
}
