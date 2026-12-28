package cloudstorage_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/server/cloudstorage"
	"github.com/pohcee/procy-server/server/cloudstorage/storetest"
	"github.com/pohcee/procy-server/share/storage"
	"github.com/pohcee/procy-server/share/storage/gcs"
	"github.com/pohcee/procy-server/share/storage/gcs/gcstest"
	"github.com/pohcee/procy-server/share/tenant"
)

// No t.Parallel here: gcstest.UseForAuth changes package variables of gcs.

func TestImpersonatedSource(t *testing.T) {
	var calls atomic.Int32
	deny := atomic.Bool{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		assert.Equal(t, "/v1/projects/-/serviceAccounts/customers@example-project.iam.gserviceaccount.com:generateAccessToken", r.URL.Path)
		assert.Equal(t, "Bearer source-token", r.Header.Get("Authorization"))
		if deny.Load() {
			http.Error(w, `{"error":{"status":"PERMISSION_DENIED"}}`, http.StatusForbidden)
			return
		}
		var body struct {
			Scope []string `json:"scope"`
		}
		assert.NoError(t, json.NewDecoder(r.Body).Decode(&body))
		assert.Equal(t, []string{gcs.ScopeCloudPlatform}, body.Scope)
		_ = json.NewEncoder(w).Encode(map[string]any{"accessToken": "customer-token", "expireTime": time.Now().Add(time.Hour)})
	}))
	defer srv.Close()
	src := &cloudstorage.ImpersonatedSource{Source: gcs.StaticToken("source-token"),
		Account: "customers@example-project.iam.gserviceaccount.com", Endpoint: srv.URL}
	for range 2 {
		tok, err := src.Token(context.Background())
		require.NoError(t, err)
		assert.Equal(t, "customer-token", tok)
	}
	assert.Equal(t, int32(1), calls.Load(), "used again while valid")

	deny.Store(true)
	other := &cloudstorage.ImpersonatedSource{Source: gcs.StaticToken("source-token"),
		Account: "customers@example-project.iam.gserviceaccount.com", Endpoint: srv.URL}
	_, err := other.Token(context.Background())
	require.Error(t, err)
	assert.Contains(t, err.Error(), "403")
}

func TestCheckAccessAddOnly(t *testing.T) {
	f := gcstest.New(t)
	f.UseForAuth(t)
	src, err := gcs.ServiceAccountKey(f.ServiceAccountKeyJSON(), gcs.ScopeCloudPlatform)
	require.NoError(t, err)
	g := cloudstorage.GCS{Endpoint: f.URL}

	res := g.CheckAccess(context.Background(), src, f.Bucket, "backups/", true)
	assert.Equal(t, "", res.Error)
	assert.True(t, res.Read && res.Write && res.Delete && res.AddOnly)
	require.NotNil(t, res.DeviceDelete)
	assert.False(t, *res.DeviceDelete, "a device's token can't delete")
	assert.Empty(t, f.Names(), "the check object is gone")

	res = g.CheckAccess(context.Background(), src, f.Bucket, "backups/", false)
	assert.Equal(t, "", res.Error)
	assert.Nil(t, res.DeviceDelete)
}

// procyHarness is a service with the account for customers (a key of the fake) and the fake as Buckets.
func procyHarness(t *testing.T) (*harness, *gcstest.Fake, *cloudstorage.Service) {
	t.Helper()
	f := gcstest.New(t)
	f.UseForAuth(t)
	h := newHarness(t)
	src, err := gcs.ServiceAccountKey(f.ServiceAccountKeyJSON(), gcs.ScopeCloudPlatform)
	require.NoError(t, err)
	h.devs.set("c1", cloudstorage.Device{Found: true, Connected: true, Name: "web-01", StorageVersion: storage.VersionBackup,
		SecretsKey: h.devs.get("c1").SecretsKey})
	svc, err := cloudstorage.NewService(context.Background(), cloudstorage.Options{Store: h.store, Vault: h.vault, Devices: h.devs,
		Pusher: h.pusher, Google: cloudstorage.GCS{Endpoint: f.URL}, Buckets: cloudstorage.GCS{Endpoint: f.URL},
		Procy:   &cloudstorage.ProcyAccount{Email: "customers@example-project.iam.gserviceaccount.com", Tokens: src, Own: []string{"example-own"}},
		Backups: h.store.Backups()})
	require.NoError(t, err)
	return h, f, svc
}

// An organization id that isn't its own label value can't use a location without a key: "Acme" would match the label
// of "acme".
func TestProcyLocationNeedsLabelValueID(t *testing.T) {
	_, f, svc := procyHarness(t)
	f.SetLabels(map[string]string{"procy-organization": "acme"})
	l := storetest.NewAddOnly("Theirs", f.Bucket)
	l.Access, l.Secret = cloudstorage.AccessProcy, ""

	require.NoError(t, svc.CheckProcyLocation(tenant.WithID(context.Background(), "acme"), l))
	for _, id := range []tenant.ID{"Acme", "ACME", "acme.corp", tenant.ID(strings.Repeat("a", 64))} {
		ctx := tenant.WithID(context.Background(), id)
		assert.ErrorIs(t, svc.CheckProcyLocation(ctx, l), cloudstorage.ErrNoLabelValue, id)
		res := svc.CheckLocation(ctx, l)
		assert.Contains(t, res.Error, "isn't one", id)
		assert.False(t, res.Read, id)
	}
}

func TestProcyLocationNeedsLabel(t *testing.T) {
	_, f, svc := procyHarness(t)
	l := storetest.NewAddOnly("Theirs", f.Bucket)
	l.Access, l.Secret = cloudstorage.AccessProcy, ""

	err := svc.CheckProcyLocation(ctxA, l)
	var nm *cloudstorage.NotMarkedError
	require.True(t, errors.As(err, &nm), "%v", err)
	assert.Equal(t, "gcloud storage buckets update gs://"+f.Bucket+" --update-labels=procy-organization=a", nm.Command())
	res := svc.CheckLocation(ctxA, l)
	require.NotNil(t, res.Marked)
	assert.False(t, *res.Marked)
	assert.Contains(t, res.Error, "--update-labels=procy-organization=a")

	f.SetLabels(map[string]string{"procy-organization": "b"})
	require.True(t, errors.As(svc.CheckProcyLocation(ctxA, l), &nm), "another organization's")

	f.SetLabels(map[string]string{"procy-organization": "a", "team": "ops"})
	require.NoError(t, svc.CheckProcyLocation(ctxA, l))
	res = svc.CheckLocation(ctxA, l)
	assert.Equal(t, "", res.Error)
	assert.True(t, *res.Marked)
	assert.True(t, res.Read && res.Write && res.Delete)
	assert.False(t, *res.DeviceDelete)

	own := *l
	own.Bucket = "example-own"
	assert.ErrorIs(t, svc.CheckProcyLocation(ctxA, &own), cloudstorage.ErrOwnBucket)

	h := newHarness(t)
	off, err := cloudstorage.NewService(context.Background(), cloudstorage.Options{Store: h.store, Devices: h.devs, Pusher: h.pusher})
	require.NoError(t, err)
	assert.ErrorIs(t, off.CheckProcyLocation(ctxA, l), cloudstorage.ErrProcyUnavailable)
	assert.Equal(t, "", off.ProcyEmail())
}

// A backup to a location without a key: the device gets an add-only token of the account for customers, minted only
// after the bucket's label was read.
func TestPushBackupProcyToken(t *testing.T) {
	h, f, svc := procyHarness(t)
	f.SetLabels(map[string]string{"procy-organization": "a"})
	l := storetest.NewAddOnly("Theirs", f.Bucket)
	l.Access, l.Secret = cloudstorage.AccessProcy, ""
	require.NoError(t, h.store.InsertLocation(ctxA, l))
	got, err := h.store.GetLocation(ctxA, l.ID)
	require.NoError(t, err)
	assert.Equal(t, cloudstorage.AccessProcy, got.Access)
	b := storetest.NewBackup("c1", l.ID, "web-01/nightly/", 6)
	require.NoError(t, h.store.Backups().InsertBackup(ctxA, b))

	require.NoError(t, svc.Push(ctxA, "c1"))
	put := h.pusher.last().Put
	require.Len(t, put.Copies, 1)
	assert.Equal(t, b.ID, put.Copies[0].ID)
	require.NotNil(t, put.Copies[0].Backup)
	own := cloudstorage.ItemLocationID(l.ID, b.ID)
	assert.Equal(t, []storage.Location{{ID: own, Kind: "gcs", Bucket: f.Bucket, Prefix: "procy/web-01/nightly/", Access: storage.AccessKey}},
		put.Locations, "the backup's own folder")
	secrets := h.open(t, put.Sealed)
	tok := secrets.Tokens[storage.TokenKey(own, true)]
	rules, ok := f.Rules(tok.AccessToken)
	require.True(t, ok)
	assert.Equal(t, []gcs.Rule{{Prefix: "procy/web-01/nightly/", Write: true, AddOnly: true}}, rules)
	labels := f.Calls(gcstest.OpBucket)
	assert.Positive(t, labels)

	// an old client gets no backup
	h.devs.set("c1", cloudstorage.Device{Found: true, Connected: true, Name: "web-01", StorageVersion: 2,
		SecretsKey: h.devs.get("c1").SecretsKey})
	require.NoError(t, svc.Push(ctxA, "c1"))
	assert.Empty(t, h.pusher.last().Put.Copies)

	// the label taken away: no new token
	h.devs.set("c1", cloudstorage.Device{Found: true, Connected: true, Name: "web-01", StorageVersion: storage.VersionBackup,
		SecretsKey: h.devs.get("c1").SecretsKey})
	f.SetLabels(nil)
	svc.LocationChanged(ctxA, l.ID)
	require.NoError(t, svc.Push(ctxA, "c1"))
	assert.Empty(t, h.pusher.last().Put.Sealed, "no secrets")
	st, err := h.store.ListStatus(ctxA, "c1")
	require.NoError(t, err)
	found := false
	for _, s := range st {
		if s.Kind == cloudstorage.KindDevice {
			found = strings.Contains(string(s.Accept), "isn't marked")
		}
	}
	assert.True(t, found, "the device's status says why")
}

// An add-only location with a key: devices get add-only write tokens of the key.
func TestPushAddOnlyKeyToken(t *testing.T) {
	h, f, svc := procyHarness(t)
	l := storetest.NewAddOnly("Vault", f.Bucket)
	l.Secret = "enc:" + string(f.ServiceAccountKeyJSON())
	require.NoError(t, h.store.InsertLocation(ctxA, l))
	c := storetest.NewCopy("c1", l.ID)
	require.NoError(t, h.store.InsertCopy(ctxA, c))
	require.NoError(t, svc.Push(ctxA, "c1"))
	secrets := h.open(t, h.pusher.last().Put.Sealed)
	rules, ok := f.Rules(secrets.Tokens[storage.TokenKey(cloudstorage.ItemLocationID(l.ID, c.ID), true)].AccessToken)
	require.True(t, ok)
	assert.Equal(t, []gcs.Rule{{Prefix: "procy/site-1/exports/", Write: true, AddOnly: true}}, rules)
}
