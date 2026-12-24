package chserver

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/server/auditlog"
	auditconfig "github.com/pohcee/procy-server/server/auditlog/config"
	"github.com/pohcee/procy-server/server/chconfig"
	"github.com/pohcee/procy-server/server/clients"
	"github.com/pohcee/procy-server/server/clients/clientdata"
	"github.com/pohcee/procy-server/server/dispatch"
	"github.com/pohcee/procy-server/share/comm"
	"github.com/pohcee/procy-server/share/models"
	"github.com/pohcee/procy-server/share/tenant"
)

func TestClientAttributesHandlersWithoutClientInContext(t *testing.T) {
	al := &APIListener{Logger: testLog}

	for name, h := range map[string]http.HandlerFunc{
		"get":    al.handleGetClientAttributes,
		"update": al.handleUpdateClientAttributes,
	} {
		t.Run(name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			req := httptest.NewRequest(http.MethodPut, "/api/v1/clients/x/attributes", strings.NewReader(`{"tags":["a"]}`))

			assert.NotPanics(t, func() { h(rec, req) })
			assert.Equal(t, http.StatusInternalServerError, rec.Code)
			assert.Contains(t, rec.Body.String(), "client not present in the request")
		})
	}
}

// attributesSender records what is sent to devices, and answers with err.
type attributesSender struct {
	dispatch.Dispatcher
	mu   sync.Mutex
	sent map[string]models.Attributes
	err  error
}

func (s *attributesSender) UpdateAttributes(_ context.Context, clientID string, a models.Attributes) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.sent == nil {
		s.sent = map[string]models.Attributes{}
	}
	s.sent[clientID] = a
	return s.err
}

type attributesFixture struct {
	al     *APIListener
	store  *clients.SqliteProvider
	sender *attributesSender
	audit  *memAuditLog
	ctx    context.Context
}

// newAttributesFixture is an API on a SQLite client store holding web-01 (offline: the server restarted) and db-01.
func newAttributesFixture(t *testing.T) *attributesFixture {
	t.Helper()
	ctx := tenant.WithID(context.Background(), tenant.Default)
	web := clients.New(t).ID("web-01").Logger(testLog).Build()
	web.Tags = []string{"from-device"}
	web.Labels = nil
	store := clients.NewFakeClientProvider(t, nil, web, clients.New(t).ID("db-01").Logger(testLog).Build())
	repo, err := clients.InitClientRepository(ctx, store, nil, testLog)
	require.NoError(t, err)
	f := &attributesFixture{store: store, sender: &attributesSender{}, audit: &memAuditLog{}, ctx: ctx}
	audit, err := auditlog.New(ctx, testLog, noClients{}, auditconfig.Config{Enable: true}, f.audit)
	require.NoError(t, err)
	f.al = &APIListener{
		insecureForTests: true,
		Logger:           testLog,
		apiServices: &apiServices{
			config:        &chconfig.Config{API: chconfig.APIConfig{MaxRequestBytes: 1 << 20}},
			clientService: clients.NewClientService(nil, nil, repo, testLog, nil),
			auditLog:      audit,
		},
	}
	useLocalDispatcher(f.al)
	f.sender.Dispatcher = f.al.dispatcher
	f.al.dispatcher = f.sender
	f.al.initRouter()
	return f
}

func (f *attributesFixture) do(method, path, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, "/api/v1"+path, strings.NewReader(body)).WithContext(f.ctx)
	w := httptest.NewRecorder()
	f.al.router.ServeHTTP(w, req)
	f.al.attributeSends.Wait() // sent in the background
	return w
}

func (f *attributesFixture) stored(t *testing.T, id string) *clientdata.Client {
	t.Helper()
	all, err := f.store.GetAll(f.ctx, testLog)
	require.NoError(t, err)
	for _, c := range all {
		if c.GetID() == id {
			return c
		}
	}
	t.Fatalf("client %s not stored", id)
	return nil
}

// Tags and labels are kept by the server: they are read and changed whether the device is online or not, and a
// change is saved at once.
func TestClientAttributesOfAnOfflineDevice(t *testing.T) {
	f := newAttributesFixture(t)

	w := f.do(http.MethodGet, "/clients/web-01/attributes", "")
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.JSONEq(t, `{"data":{"tags":["from-device"],"labels":null}}`, w.Body.String())

	w = f.do(http.MethodPut, "/clients/web-01/attributes", `{"tags":["ci","linux"],"labels":{"site":"lab-1"}}`)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.JSONEq(t, `{"data":"ok"}`, w.Body.String())
	stored := f.stored(t, "web-01")
	assert.Equal(t, []string{"ci", "linux"}, stored.GetTags())
	assert.Equal(t, map[string]string{"site": "lab-1"}, stored.GetLabels())
	assert.Empty(t, f.sender.sent, "nothing is sent to an offline device")

	w = f.do(http.MethodGet, "/clients/web-01/attributes", "")
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.JSONEq(t, `{"data":{"tags":["ci","linux"],"labels":{"site":"lab-1"}}}`, w.Body.String())

	require.Len(t, f.audit.entries, 1)
	e := f.audit.entries[0]
	assert.Equal(t, auditlog.ApplicationClientAttributes, e.Application)
	assert.Equal(t, auditlog.ActionUpdate, e.Action)
	assert.Equal(t, "web-01", e.ID)

	w = f.do(http.MethodGet, "/clients/nope/attributes", "")
	assert.Equal(t, http.StatusNotFound, w.Code, w.Body.String())
}

// A connected device is sent the new values, best effort: a device that can't take them (no attributes file) doesn't
// fail the change, which is kept on the server. A paused device isn't sent anything.
func TestClientAttributesSentToAConnectedDevice(t *testing.T) {
	f := newAttributesFixture(t)
	c, err := f.al.clientService.GetByID(f.ctx, "db-01")
	require.NoError(t, err)
	c.SetConnected()

	w := f.do(http.MethodPut, "/clients/db-01/attributes", `{"tags":["db"]}`)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Equal(t, models.Attributes{Tags: []string{"db"}}, f.sender.sent["db-01"])

	f.sender.err = comm.NewClientError(errors.New("attributes file path not set"))
	w = f.do(http.MethodPut, "/clients/db-01/attributes", `{"tags":["db","eu"]}`)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Equal(t, []string{"db", "eu"}, f.stored(t, "db-01").GetTags())

	f.sender.err = errors.New("the node holding it is away")
	w = f.do(http.MethodPut, "/clients/db-01/attributes", `{"tags":["db","us"]}`)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Equal(t, []string{"db", "us"}, f.stored(t, "db-01").GetTags())

	f.sender.err = nil
	f.sender.sent = nil
	c.SetPaused(true, "test")
	w = f.do(http.MethodPut, "/clients/db-01/attributes", `{"tags":["paused"]}`)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Equal(t, []string{"paused"}, f.stored(t, "db-01").GetTags())
	assert.Empty(t, f.sender.sent)
}

func TestClientAttributesValidation(t *testing.T) {
	f := newAttributesFixture(t)
	for name, body := range map[string]string{
		"not json":        `{"tags":`,
		"empty tag":       `{"tags":["ci"," "]}`,
		"empty label key": `{"labels":{"":"x"}}`,
		"long tag":        `{"tags":["` + strings.Repeat("x", 1025) + `"]}`,
	} {
		t.Run(name, func(t *testing.T) {
			w := f.do(http.MethodPut, "/clients/web-01/attributes", body)
			assert.Equal(t, http.StatusBadRequest, w.Code, w.Body.String())
		})
	}
	assert.Equal(t, []string{"from-device"}, f.stored(t, "web-01").GetTags(), "unchanged")

	w := f.do(http.MethodPut, "/clients/web-01/attributes", `{"tags":[],"labels":{}}`)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Empty(t, f.stored(t, "web-01").GetTags(), "all tags can be removed")
}

// A client deleted while its change was checked is not brought back.
func TestClientAttributesOfADeletedClient(t *testing.T) {
	f := newAttributesFixture(t)
	c, err := f.al.clientService.GetByID(f.ctx, "web-01")
	require.NoError(t, err)
	require.NoError(t, f.al.clientService.GetRepo().Delete(f.ctx, c))
	err = f.al.clientService.GetRepo().SaveAttributes(f.ctx, c, models.Attributes{Tags: []string{"ci"}})
	assert.ErrorIs(t, err, clients.ErrClientGone)
	all, err := f.store.GetAll(f.ctx, testLog)
	require.NoError(t, err)
	for _, s := range all {
		assert.NotEqual(t, "web-01", s.GetID())
	}
}
