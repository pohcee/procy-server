package chserver

import (
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	clientsmigration "github.com/pohcee/procy-server/db/migration/clients"
	"github.com/pohcee/procy-server/db/sqlite"
	"github.com/pohcee/procy-server/server/chconfig"
	"github.com/pohcee/procy-server/server/directconn"
	"github.com/pohcee/procy-server/server/dispatch"
	"github.com/pohcee/procy-server/share/direct/introduce"
	"github.com/pohcee/procy-server/share/logger"
	"github.com/pohcee/procy-server/share/logger/logtest"
	"github.com/pohcee/procy-server/share/tenant"
)

// directStore is a store with the organization acme, its device dev-1 and what the test sets.
func directStore(t *testing.T, st directconn.Setting) directconn.Store {
	db, err := sqlite.New(":memory:", clientsmigration.FS, sqlite.DataSourceOptions{})
	require.NoError(t, err)
	t.Cleanup(func() { db.Close() })
	db.SetMaxOpenConns(1)
	_, err = db.Exec("INSERT INTO clients (tenant_id, id, client_auth_id, details) VALUES ('acme', 'dev-1', 'a', '{}')")
	require.NoError(t, err)
	s := directconn.NewSQLiteStore(db)
	_, err = s.Set(tenant.WithID(context.Background(), "acme"), st, "jason")
	require.NoError(t, err)
	return s
}

type directDispatcher struct {
	dispatch.Dispatcher
	tenant tenant.ID
	device string
	calls  int
	test   bool
	err    error
}

func (d *directDispatcher) DirectOffer(ctx context.Context, id string, o introduce.OfferRequest) (*introduce.Answer, error) {
	d.test = o.Test
	d.tenant, _ = tenant.FromContext(ctx)
	d.device = id
	d.calls++
	if d.err != nil {
		return nil, d.err
	}
	return &introduce.Answer{Status: 200, Body: json.RawMessage(`{"connection":"c","answers":["v=0"]}`)}, nil
}

const testFP = "AA:AA:AA:AA:AA:AA:AA:AA:AA:AA:AA:AA:AA:AA:AA:AA:AA:AA:AA:AA:AA:AA:AA:AA:AA:AA:AA:AA:AA:AA:AA:AA"

type directWorld struct {
	al   *APIListener
	disp *directDispatcher
	key  ed25519.PrivateKey
	now  time.Time
	log  logtest.Log
}

func newDirectWorld(t *testing.T) *directWorld {
	pub, key, err := ed25519.GenerateKey(nil)
	require.NoError(t, err)
	w := &directWorld{disp: &directDispatcher{}, key: key, now: time.Now()}
	d := newDirectAPI(&Repositories{DirectConnections: directStore(t, directconn.Setting{
		Keys:    []directconn.Key{{ID: "k1", Key: base64.RawURLEncoding.EncodeToString(pub)}},
		Origins: []string{"https://app.example.com"}})})
	d.now = func() time.Time { return w.now }
	// with [api] cors for other pages, whose answers these routes must not get
	w.al = newRouteSnapshotListener(&chconfig.Config{API: chconfig.APIConfig{MaxRequestBytes: 1024, CORS: []string{"https://ui.example.com"}}})
	w.al.Logger = logger.NewLogger("api", w.log.Output(), logger.LogLevelDebug)
	w.al.dispatcher = w.disp
	w.al.direct = d
	w.al.initRouter()
	return w
}

func (w *directWorld) token(change map[string]any) string {
	c := map[string]any{"aud": introduce.Audience, "device": "dev-1", "fp": testFP, "exp": w.now.Add(time.Minute).Unix()}
	for k, v := range change {
		c[k] = v
	}
	h, _ := json.Marshal(map[string]string{"alg": "EdDSA", "kid": "k1"})
	b, _ := json.Marshal(c)
	s := base64.RawURLEncoding.EncodeToString(h) + "." + base64.RawURLEncoding.EncodeToString(b)
	return s + "." + base64.RawURLEncoding.EncodeToString(ed25519.Sign(w.key, []byte(s)))
}

func (w *directWorld) send(method, org, origin, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, "/api/v1/direct/"+org+"/connect", strings.NewReader(body))
	if origin != "" {
		req.Header.Set("Origin", origin)
	}
	if method == http.MethodOptions {
		req.Header.Set("Access-Control-Request-Method", http.MethodPost)
		req.Header.Set("Access-Control-Request-Headers", "content-type")
	}
	rec := httptest.NewRecorder()
	w.al.router.ServeHTTP(rec, req)
	return rec
}

func offerBody(token, fp string) string {
	b, _ := json.Marshal(introduce.OfferRequest{Token: token, Offers: []string{"v=0\r\na=fingerprint:sha-256 " + fp + "\r\n" + strings.Repeat("a=x\r\n", 1000)}})
	return string(b)
}

func directCode(t *testing.T, rec *httptest.ResponseRecorder) string {
	var e struct{ Code string }
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &e), rec.Body.String())
	return e.Code
}

const appOrigin = "https://app.example.com"

func TestDirectConnect(t *testing.T) {
	w := newDirectWorld(t)
	token := w.token(nil)
	rec := w.send(http.MethodPost, "acme", appOrigin, offerBody(token, testFP))
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.JSONEq(t, `{"connection":"c","answers":["v=0"]}`, rec.Body.String())
	assert.Equal(t, appOrigin, rec.Header().Get("Access-Control-Allow-Origin"))
	assert.Empty(t, rec.Header().Get("Access-Control-Allow-Credentials"))
	assert.Equal(t, tenant.ID("acme"), w.disp.tenant)
	assert.Equal(t, "dev-1", w.disp.device)
	assert.NotContains(t, w.log.String(), token)
	// a page can't ask for a test, which the device answers without its program
	w.send(http.MethodPost, "acme", appOrigin, strings.Replace(offerBody(token, testFP), "{", `{"test":true,`, 1))
	assert.Equal(t, 2, w.disp.calls)
	assert.False(t, w.disp.test)
	assert.NotContains(t, w.log.String(), "192.0.2.1", "the address that httptest sends from")

	w.disp.err = dispatch.ErrClientNotConnected
	assert.Equal(t, "offline", directCode(t, w.send(http.MethodPost, "acme", appOrigin, offerBody(token, testFP))))
	w.disp.err = dispatch.ErrDirectUnsupported
	assert.Equal(t, "update_needed", directCode(t, w.send(http.MethodPost, "acme", appOrigin, offerBody(token, testFP))))
	w.disp.err = errors.New("unknown peer call")
	rec = w.send(http.MethodPost, "acme", appOrigin, offerBody(token, testFP))
	assert.Equal(t, "unavailable", directCode(t, rec))
	assert.NotContains(t, rec.Body.String(), "peer")
}

func TestDirectConnectRefuses(t *testing.T) {
	w := newDirectWorld(t)
	other := strings.ReplaceAll(testFP, "A", "B")
	good := w.token(nil)
	for name, c := range map[string]struct{ org, origin, body, code string }{
		"another page":         {"acme", "https://evil.example.com", offerBody(good, testFP), "refused"},
		"another organization": {"beta", "", offerBody(good, testFP), "refused"},
		"another browser":      {"acme", appOrigin, offerBody(good, other), "refused"},
		"expired":              {"acme", appOrigin, offerBody(w.token(map[string]any{"exp": w.now.Add(-2 * time.Minute).Unix()}), testFP), "refused"},
		"for something else":   {"acme", appOrigin, offerBody(w.token(map[string]any{"aud": "procy"}), testFP), "refused"},
		"no device":            {"acme", appOrigin, offerBody(w.token(map[string]any{"device": ""}), testFP), "refused"},
		"changed":              {"acme", appOrigin, offerBody(good+"A", testFP), "refused"},
		"no token":             {"acme", appOrigin, offerBody("", testFP), "refused"},
		"no offers":            {"acme", appOrigin, `{"token":"x"}`, "bad_request"},
		"no JSON":              {"acme", appOrigin, `v=0`, "bad_request"},
		"too large":            {"acme", appOrigin, `{"token":"` + strings.Repeat("x", introduce.MaxRequest) + `"}`, "bad_request"},
	} {
		rec := w.send(http.MethodPost, c.org, c.origin, c.body)
		assert.Equal(t, c.code, directCode(t, rec), name)
	}
	assert.Zero(t, w.disp.calls, "nothing reached a device")
}

func TestDirectPreflight(t *testing.T) {
	w := newDirectWorld(t)
	rec := w.send(http.MethodOptions, "acme", appOrigin, "")
	assert.Equal(t, http.StatusNoContent, rec.Code)
	assert.Equal(t, appOrigin, rec.Header().Get("Access-Control-Allow-Origin"))
	assert.Equal(t, "Content-Type", rec.Header().Get("Access-Control-Allow-Headers"))
	for _, origin := range []string{"https://ui.example.com", "https://evil.example.com", "null"} {
		rec = w.send(http.MethodOptions, "acme", origin, "")
		assert.Empty(t, rec.Header().Get("Access-Control-Allow-Origin"), origin)
	}
}

func TestDirectLimits(t *testing.T) {
	fpOf := func(i int) string {
		const hex = "0123456789ABCDEF"
		return string([]byte{hex[i/16%16], hex[i%16]}) + testFP[2:]
	}
	t.Run("browser", func(t *testing.T) {
		w := newDirectWorld(t)
		body := offerBody(w.token(nil), testFP)
		for range directPerBrowser {
			require.Equal(t, http.StatusOK, w.send(http.MethodPost, "acme", appOrigin, body).Code)
		}
		rec := w.send(http.MethodPost, "acme", appOrigin, body)
		assert.Equal(t, http.StatusTooManyRequests, rec.Code)
		assert.Equal(t, "60", rec.Header().Get("Retry-After"))
		assert.Equal(t, "Retry-After", rec.Header().Get("Access-Control-Expose-Headers"))
		assert.Equal(t, "rate_limited", directCode(t, rec))
		w.now = w.now.Add(time.Minute)
		assert.Equal(t, http.StatusOK, w.send(http.MethodPost, "acme", appOrigin, body).Code)
	})
	t.Run("device", func(t *testing.T) {
		w := newDirectWorld(t)
		for i := range directPerDevice {
			fp := fpOf(i)
			require.Equal(t, http.StatusOK, w.send(http.MethodPost, "acme", appOrigin, offerBody(w.token(map[string]any{"fp": fp}), fp)).Code)
		}
		fp := fpOf(directPerDevice)
		assert.Equal(t, 429, w.send(http.MethodPost, "acme", appOrigin, offerBody(w.token(map[string]any{"fp": fp}), fp)).Code)
		assert.Equal(t, 200, w.send(http.MethodPost, "acme", appOrigin, offerBody(w.token(map[string]any{"fp": fp, "device": "dev-2"}), fp)).Code)
	})
	t.Run("network", func(t *testing.T) {
		w := newDirectWorld(t)
		for range directPerNetwork {
			require.Equal(t, 400, w.send(http.MethodPost, "acme", appOrigin, "x").Code)
		}
		rec := w.send(http.MethodPost, "acme", appOrigin, "x")
		assert.Equal(t, 429, rec.Code)
		assert.Equal(t, appOrigin, rec.Header().Get("Access-Control-Allow-Origin"))
		assert.Equal(t, 204, w.send(http.MethodOptions, "acme", appOrigin, "").Code)
	})
}
