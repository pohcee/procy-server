package cloudstorage_test

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jmoiron/sqlx"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/nacl/box"

	"github.com/pohcee/procy-server/server/clients"
	"github.com/pohcee/procy-server/server/cloudstorage"
	"github.com/pohcee/procy-server/server/cloudstorage/storetest"
	"github.com/pohcee/procy-server/server/cluster"
	"github.com/pohcee/procy-server/server/credentials"
	"github.com/pohcee/procy-server/server/dispatch"
	"github.com/pohcee/procy-server/server/metering"
	"github.com/pohcee/procy-server/server/repotest"
	"github.com/pohcee/procy-server/share/logger"
	"github.com/pohcee/procy-server/share/storage"
	"github.com/pohcee/procy-server/share/tenant"
)

// fakeVault "encrypts" by prefixing; locked fails.
type fakeVault struct{ locked bool }

func (v *fakeVault) Encrypt(_ context.Context, plain []byte) (string, error) {
	if v.locked {
		return "", errors.New("vault is locked")
	}
	return "enc:" + string(plain), nil
}

func (v *fakeVault) Decrypt(_ context.Context, s string) ([]byte, error) {
	if v.locked {
		return nil, errors.New("vault is locked")
	}
	return []byte(strings.TrimPrefix(s, "enc:")), nil
}

// fakeGoogle mints tokens naming what they are for, and counts them.
type fakeGoogle struct {
	mu    sync.Mutex
	calls []string
	fail  error
}

func (g *fakeGoogle) Token(_ context.Context, key []byte, bucket, prefix string, write bool) (storage.Token, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.fail != nil {
		return storage.Token{}, g.fail
	}
	use := "ro"
	if write {
		use = "rw"
	}
	name := "token-" + bucket + "/" + prefix + "-" + use + "-" + string(key)
	g.calls = append(g.calls, name)
	return storage.Token{AccessToken: name, Expires: time.Now().Add(time.Hour)}, nil
}

func (g *fakeGoogle) Check(context.Context, []byte, string, string) cloudstorage.CheckResult {
	return cloudstorage.CheckResult{Read: true, Write: true, Delete: true}
}

// fakeDevices are devices by id; a test may change one while the service reads them.
type fakeDevices struct {
	mu sync.Mutex
	m  map[string]cloudstorage.Device
}

func (f *fakeDevices) Device(_ context.Context, id string) (cloudstorage.Device, error) {
	return f.get(id), nil
}

func (f *fakeDevices) get(id string) cloudstorage.Device {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.m[id]
}

func (f *fakeDevices) set(id string, d cloudstorage.Device) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.m[id] = d
}

// fakePusher records what it is sent and accepts all but the refused ids.
type fakePusher struct {
	mu      sync.Mutex
	puts    []dispatch.StoragePut
	refused map[string]string
	err     error
}

func (p *fakePusher) PutStorage(_ context.Context, _ string, req dispatch.StoragePut) (*storage.PutReply, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.err != nil {
		return nil, p.err
	}
	p.puts = append(p.puts, req)
	reply := &storage.PutReply{}
	for _, c := range req.Put.Copies {
		reply.Items = append(reply.Items, storage.ItemAccept{ID: c.ID, OK: p.refused[c.ID] == "", Refused: p.refused[c.ID]})
	}
	for _, d := range req.Put.Drives {
		reply.Items = append(reply.Items, storage.ItemAccept{ID: d.ID, OK: p.refused[d.ID] == "", Refused: p.refused[d.ID]})
	}
	return reply, nil
}

func (p *fakePusher) count() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return len(p.puts)
}

func (p *fakePusher) last() dispatch.StoragePut {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.puts[len(p.puts)-1]
}

// fakeShares is one device's smb credentials.
type fakeShares map[int64]credentials.Credential

func (f fakeShares) UseForDevice(_ context.Context, _ string, id int64) (*credentials.Credential, *credentials.Secret, error) {
	c, ok := f[id]
	if !ok {
		return nil, nil, credentials.ErrNotFound
	}
	return &c, &credentials.Secret{Password: "share password"}, nil
}

type harness struct {
	db     *sqlx.DB
	store  *cloudstorage.SQLiteStore
	svc    *cloudstorage.Service
	pusher *fakePusher
	google *fakeGoogle
	vault  *fakeVault
	devs   *fakeDevices
	pub    *[32]byte
	priv   *[32]byte
	logs   string
	loc    *cloudstorage.Location
}

var ctxA = repotest.Ctx(repotest.TenantA)

const keyJSON = `{"type":"service_account","client_email":"copier@example-project.iam.gserviceaccount.com"}`

func newHarness(t *testing.T) *harness {
	t.Helper()
	db, store := newSQLite(t)
	cs := clients.NewSQLiteStore(db, nil)
	for _, id := range []string{"c1", "c2"} {
		require.NoError(t, cs.Save(ctxA, repotest.StoreClient(id, nil)))
	}
	pub, priv, err := box.GenerateKey(rand.Reader)
	require.NoError(t, err)
	logPath := filepath.Join(t.TempDir(), "log")
	out := logger.NewLogOutput(logPath)
	require.NoError(t, out.Start())
	t.Cleanup(out.Shutdown)
	h := &harness{db: db, store: store, pusher: &fakePusher{}, google: &fakeGoogle{}, vault: &fakeVault{}, pub: pub, priv: priv,
		devs: &fakeDevices{m: map[string]cloudstorage.Device{
			"c1": {Found: true, Connected: true, Name: "web-01", StorageVersion: 1, SecretsKey: base64.StdEncoding.EncodeToString(pub[:])},
			"c2": {Found: true, Connected: true, Name: "old-01"},
		}}, logs: logPath}
	h.svc, err = cloudstorage.NewService(context.Background(), cloudstorage.Options{Store: store, Vault: h.vault,
		Credentials: fakeShares{7: {ID: 7, ClientID: "c1", Type: credentials.TypeSMB, Username: "backup", Domain: "EXAMPLE",
			Settings: credentials.Settings{Host: "nas.example.lan", Share: "exports"}}, 8: {ID: 8, Type: credentials.TypeSSH}},
		Devices: h.devs, Pusher: h.pusher, Google: h.google, Debounce: 20 * time.Millisecond,
		Log: logger.NewLogger("cloud-storage", out, logger.LogLevelDebug)})
	require.NoError(t, err)
	h.loc = storetest.NewLocation("Archive", "example-archive")
	h.loc.Secret = "enc:" + keyJSON
	require.NoError(t, store.InsertLocation(ctxA, h.loc))
	return h
}

func (h *harness) open(t *testing.T, sealed []byte) storage.Secrets {
	t.Helper()
	s, err := cloudstorage.Open(sealed, h.pub, h.priv)
	require.NoError(t, err)
	return s
}

func TestPushBuildsAndSeals(t *testing.T) {
	h := newHarness(t)
	up := storetest.NewCopy("c1", h.loc.ID)
	require.NoError(t, h.store.InsertCopy(ctxA, up))
	share := storetest.InFolder(storetest.NewCopy("c1", h.loc.ID), "monthly/")
	share.SourceKind, share.SourcePath, share.CredentialID, share.Direction = storage.SourceShare, "monthly", 7, storage.Download
	require.NoError(t, h.store.InsertCopy(ctxA, share))
	ro := storetest.NewDrive("c1", h.loc.ID, "Z:")
	ro.ReadOnly = true
	require.NoError(t, h.store.InsertDrive(ctxA, ro))

	require.NoError(t, h.svc.Push(ctxA, "c1"))
	require.Equal(t, 1, h.pusher.count())
	sent := h.pusher.last()
	assert.Equal(t, h.devs.get("c1").SecretsKey, sent.SecretsKey)
	put := sent.Put
	assert.Equal(t, []storage.Location{{ID: h.loc.ID, Kind: "gcs", Bucket: "example-archive", Prefix: "procy/", Access: storage.AccessKey}}, put.Locations)
	require.Len(t, put.Copies, 2)
	require.Len(t, put.Drives, 1)
	var shared storage.Copy
	for _, c := range put.Copies {
		if c.ID == share.ID {
			shared = c
		}
	}
	assert.Equal(t, &storage.Share{Host: "nas.example.lan", Share: "exports", Username: "backup", Domain: "EXAMPLE"}, shared.Share)
	assert.Equal(t, "monthly", shared.SourcePath)
	assert.Equal(t, storage.Drive{ID: ro.ID, LocationID: h.loc.ID, Prefix: "shared/", Mount: "Z:", ReadOnly: true, AllUsers: true,
		CacheMaxMB: 10240, CacheMinFreeMB: 1024, CacheAgeH: 168, SaveAfterS: 5, FreshS: 60}, put.Drives[0])

	// no secret in the clear anywhere in what is sent
	b, err := json.Marshal(sent)
	require.NoError(t, err)
	for _, secret := range []string{"share password", "token-", "service_account"} {
		assert.NotContains(t, string(b), secret)
	}
	secrets := h.open(t, put.Sealed)
	assert.Equal(t, map[string]string{share.ID: "share password"}, secrets.Shares)
	require.Len(t, secrets.Tokens, 2, "an upload copy writes, a download copy and a read-only drive read")
	assert.Equal(t, "token-example-archive/procy/-rw-"+keyJSON, secrets.Tokens[storage.TokenKey(h.loc.ID, true)].AccessToken)
	assert.Equal(t, "token-example-archive/procy/-ro-"+keyJSON, secrets.Tokens[storage.TokenKey(h.loc.ID, false)].AccessToken)
	assert.WithinDuration(t, time.Now().Add(time.Hour), secrets.Tokens[storage.TokenKey(h.loc.ID, true)].Expires, time.Minute)

	// the answers are kept
	st, err := h.store.ListStatus(ctxA, "c1")
	require.NoError(t, err)
	assert.Len(t, st, 4, "three items and the device")

	// tokens are used again while valid long enough
	require.NoError(t, h.svc.Push(ctxA, "c1"))
	assert.Len(t, h.google.calls, 2)

	// nothing secret was logged
	logs, err := os.ReadFile(h.logs)
	require.NoError(t, err)
	for _, secret := range []string{"share password", "token-", "service_account", "copier@"} {
		assert.NotContains(t, string(logs), secret)
	}
}

func TestPushDeviceModeHasNoTokens(t *testing.T) {
	h := newHarness(t)
	l := storetest.NewLocation("Own credentials", "example-own")
	l.Access, l.Secret = storage.AccessDevice, ""
	require.NoError(t, h.store.InsertLocation(ctxA, l))
	require.NoError(t, h.store.InsertCopy(ctxA, storetest.NewCopy("c1", l.ID)))
	require.NoError(t, h.svc.Push(ctxA, "c1"))
	put := h.pusher.last().Put
	assert.Empty(t, put.Sealed, "no secret to send")
	assert.Equal(t, storage.AccessDevice, put.Locations[0].Access)
	assert.Empty(t, h.google.calls)
}

// A device whose client didn't say it takes cloud storage, or that isn't connected, gets nothing.
func TestPushOnlyToClientsThatTakeIt(t *testing.T) {
	h := newHarness(t)
	require.NoError(t, h.store.InsertCopy(ctxA, storetest.NewCopy("c2", h.loc.ID)))
	assert.ErrorIs(t, h.svc.Push(ctxA, "c2"), cloudstorage.ErrDeviceUnsupported)
	assert.ErrorIs(t, h.svc.Push(ctxA, "nobody"), cloudstorage.ErrDeviceOffline)
	off := h.devs.get("c1")
	off.Connected = false
	h.devs.set("c1", off)
	assert.ErrorIs(t, h.svc.Push(ctxA, "c1"), cloudstorage.ErrDeviceOffline)
	assert.Zero(t, h.pusher.count())
	_, err := h.svc.Store().ListStatus(ctxA, "")
	require.NoError(t, err)
}

func TestPushLeavesOutWhatCantBeSent(t *testing.T) {
	h := newHarness(t)
	gone := storetest.NewCopy("c1", h.loc.ID)
	gone.SourceKind, gone.SourcePath, gone.CredentialID = storage.SourceShare, "", 99
	require.NoError(t, h.store.InsertCopy(ctxA, gone))
	notSMB := storetest.InFolder(storetest.NewCopy("c1", h.loc.ID), "not-smb/")
	notSMB.SourceKind, notSMB.SourcePath, notSMB.CredentialID = storage.SourceShare, "", 8
	require.NoError(t, h.store.InsertCopy(ctxA, notSMB))
	ok := storetest.InFolder(storetest.NewCopy("c1", h.loc.ID), "ok/")
	require.NoError(t, h.store.InsertCopy(ctxA, ok))
	h.vault.locked = true

	require.NoError(t, h.svc.Push(ctxA, "c1"))
	put := h.pusher.last().Put
	require.Len(t, put.Copies, 1)
	assert.Equal(t, ok.ID, put.Copies[0].ID)
	assert.Empty(t, put.Sealed, "no token while the vault is locked")

	st, err := h.store.ListStatus(ctxA, "c1")
	require.NoError(t, err)
	byID := map[string]cloudstorage.Status{}
	for _, s := range st {
		byID[s.ID] = s
	}
	dev := cloudstorage.DeviceViewOf("c1", h.devs.get("c1"), ptr(byID["c1"]))
	assert.Contains(t, dev.PushError, "vault")
	v := cloudstorage.StatusView(cloudstorage.KindCopy, ptr(byID[gone.ID]), h.devs.get("c1"))
	assert.Equal(t, cloudstorage.StateRefused, v.State)
	assert.Equal(t, cloudstorage.RefusedServer, v.Refused)
	assert.Contains(t, v.Message, "no longer exists")
	v = cloudstorage.StatusView(cloudstorage.KindCopy, ptr(byID[notSMB.ID]), h.devs.get("c1"))
	assert.Contains(t, v.Message, "smb")
	v = cloudstorage.StatusView(cloudstorage.KindCopy, ptr(byID[ok.ID]), h.devs.get("c1"))
	assert.Equal(t, cloudstorage.StatePending, v.State)
}

func ptr[T any](v T) *T { return &v }

func TestDeviceRefusalShows(t *testing.T) {
	h := newHarness(t)
	c := storetest.NewCopy("c1", h.loc.ID)
	require.NoError(t, h.store.InsertCopy(ctxA, c))
	h.pusher.refused = map[string]string{c.ID: "config"}
	require.NoError(t, h.svc.Push(ctxA, "c1"))
	st, err := h.store.ListStatus(ctxA, "c1")
	require.NoError(t, err)
	for _, s := range st {
		if s.ID == c.ID {
			v := cloudstorage.StatusView(cloudstorage.KindCopy, &s, h.devs.get("c1"))
			assert.Equal(t, cloudstorage.StateRefused, v.State)
			assert.Equal(t, "config", v.Refused)
		}
	}
}

func TestChangedIsDebounced(t *testing.T) {
	h := newHarness(t)
	require.NoError(t, h.store.InsertCopy(ctxA, storetest.NewCopy("c1", h.loc.ID)))
	for range 5 {
		h.svc.Changed(repotest.TenantA, "c1")
	}
	require.Eventually(t, func() bool { return h.pusher.count() == 1 }, 2*time.Second, 5*time.Millisecond)
	time.Sleep(100 * time.Millisecond)
	assert.Equal(t, 1, h.pusher.count(), "once for all")

	h.svc.LocationChanged(ctxA, h.loc.ID)
	require.Eventually(t, func() bool { return h.pusher.count() == 2 }, 2*time.Second, 5*time.Millisecond)
}

// A device whose connect isn't seen yet (its client record says an older client) is tried again for a while.
func TestConnectedRetriesUntilTheDeviceIsSeen(t *testing.T) {
	h := newHarness(t)
	require.NoError(t, h.store.InsertCopy(ctxA, storetest.NewCopy("c2", h.loc.ID)))
	h.svc.Connected(ctxA, "c2")
	time.Sleep(50 * time.Millisecond)
	assert.Zero(t, h.pusher.count())
	h.devs.set("c2", cloudstorage.Device{Found: true, Connected: true, StorageVersion: 1, SecretsKey: h.devs.get("c1").SecretsKey})
	require.Eventually(t, func() bool { return h.pusher.count() == 1 }, 10*time.Second, 50*time.Millisecond)
}

func TestNeedSecretsPushes(t *testing.T) {
	h := newHarness(t)
	require.NoError(t, h.store.InsertCopy(ctxA, storetest.NewCopy("c1", h.loc.ID)))
	h.svc.NeedSecrets(ctxA, "c1", storage.NeedSecrets{Reason: "expiring"})
	require.Eventually(t, func() bool { return h.pusher.count() == 1 }, 2*time.Second, 5*time.Millisecond)
	// asked again at once: limited, but not lost
	h.svc.NeedSecrets(ctxA, "c1", storage.NeedSecrets{Reason: "rejected"})
	time.Sleep(100 * time.Millisecond)
	assert.Equal(t, 1, h.pusher.count())
}

func TestReportMetersIncreases(t *testing.T) {
	h := newHarness(t)
	c := storetest.NewCopy("c1", h.loc.ID)
	require.NoError(t, h.store.InsertCopy(ctxA, c))
	w := &usageWriter{}
	m := metering.New(metering.Options{Node: "n1", Writer: w})
	report := func(up, down int64) {
		cloudstorage.SaveReport(ctxA, h.store, m, quiet, "c1", storage.Report{
			Copies:   []storage.CopyStatus{{ID: c.ID, State: storage.StateCopying, UploadedBytes: up, DownloadedBytes: down}, {ID: "not-ours", UploadedBytes: 1 << 40}},
			Features: []string{"copy", "drive", "bogus"}, Procy: "1.15.0"})
	}
	report(100, 10)
	report(250, 10)
	report(40, 0)                                  // the client started again
	report(40+cloudstorage.MaxReportIncrease*3, 0) // a device's error: counted up to the most one report may
	require.NoError(t, m.Flush(context.Background()))
	got := w.sum()
	assert.EqualValues(t, 100+150+40+cloudstorage.MaxReportIncrease, got[metering.StorageUpBytes])
	assert.EqualValues(t, 10, got[metering.StorageDownBytes])

	st, err := h.store.ListStatus(ctxA, "c1")
	require.NoError(t, err)
	for _, s := range st {
		if s.Kind == cloudstorage.KindDevice {
			v := cloudstorage.DeviceViewOf("c1", h.devs.get("c1"), &s)
			assert.Equal(t, []string{"copy", "drive"}, v.Features)
			assert.Equal(t, "1.15.0", v.Procy)
			assert.True(t, v.Supported)
		}
	}
}

type usageWriter struct {
	mu   sync.Mutex
	recs []metering.Record
}

func (w *usageWriter) WriteUsage(_ context.Context, recs []metering.Record) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.recs = append(w.recs, recs...)
	return nil
}

func (w *usageWriter) sum() map[metering.Metric]int64 {
	w.mu.Lock()
	defer w.mu.Unlock()
	out := map[metering.Metric]int64{}
	for _, r := range w.recs {
		for _, d := range r.Deltas {
			out[d.Metric] += d.Value
		}
	}
	return out
}

func TestReportIsBounded(t *testing.T) {
	long := strings.Repeat("x", 5000)
	errs := make([]storage.PathError, 50)
	for i := range errs {
		errs[i] = storage.PathError{Path: long, Message: long}
	}
	st := cloudstorage.Statuses("c1", storage.Report{Copies: []storage.CopyStatus{{ID: "a", Message: long, Errors: errs}, {ID: ""}}})
	require.Len(t, st, 2, "the copy with an id and the device")
	var c storage.CopyStatus
	require.NoError(t, json.Unmarshal(st[0].Info, &c))
	assert.Len(t, c.Errors, 20)
	assert.Len(t, c.Message, 500)
	assert.Len(t, c.Errors[0].Path, 1024)
}

// recordingRequests records push requests.
type recordingRequests struct {
	mu      sync.Mutex
	reasons []string
}

func (r *recordingRequests) RequestPush(_ context.Context, clientID, reason string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.reasons = append(r.reasons, clientID+":"+reason)
	return nil
}

func (r *recordingRequests) got() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]string(nil), r.reasons...)
}

// A device process stores reports and asks for pushes; it makes no secrets.
func TestRelay(t *testing.T) {
	h := newHarness(t)
	req := &recordingRequests{}
	r := &cloudstorage.Relay{Reports: h.store, Requests: req, Log: quiet}
	r.Connected(ctxA, "c1")
	r.NeedSecrets(ctxA, "c1", storage.NeedSecrets{Reason: "start"})
	r.NeedSecrets(ctxA, "c1", storage.NeedSecrets{Reason: "expiring"}) // within 10 s: dropped
	require.Eventually(t, func() bool { return len(req.got()) == 2 }, 2*time.Second, 5*time.Millisecond)
	assert.ElementsMatch(t, []string{"c1:connect", "c1:start"}, req.got())

	c := storetest.NewCopy("c1", h.loc.ID)
	require.NoError(t, h.store.InsertCopy(ctxA, c))
	r.Report(ctxA, "c1", storage.Report{Copies: []storage.CopyStatus{{ID: c.ID, State: storage.StateUpToDate}}})
	st, err := h.store.ListStatus(ctxA, "c1")
	require.NoError(t, err)
	assert.Len(t, st, 2)
	assert.Zero(t, h.pusher.count())
}

func TestPeriodicPushAndClaims(t *testing.T) {
	h := newHarness(t)
	require.NoError(t, h.store.InsertCopy(ctxA, storetest.NewCopy("c1", h.loc.ID)))
	claims := &fakeClaimer{pending: map[string][]string{"c1": {"connect"}}}
	svc, err := cloudstorage.NewService(context.Background(), cloudstorage.Options{Store: h.store, Vault: h.vault,
		Devices: h.devs, Pusher: h.pusher, Google: h.google, Claimer: claims, Log: quiet,
		Cluster: leaseCluster{tenants: []tenant.ID{repotest.TenantA}, lease: true}})
	require.NoError(t, err)
	svc.PushAll(ctxA)
	assert.Equal(t, 1, h.pusher.count(), "every device with items")

	svc.Sweep(context.Background())
	require.Eventually(t, func() bool { return h.pusher.count() == 2 }, 2*time.Second, 5*time.Millisecond)
	svc.Sweep(context.Background())
	time.Sleep(50 * time.Millisecond)
	assert.Equal(t, 2, h.pusher.count(), "a request is taken once")

	noLease, err := cloudstorage.NewService(context.Background(), cloudstorage.Options{Store: h.store, Vault: h.vault,
		Devices: h.devs, Pusher: h.pusher, Google: h.google, Log: quiet,
		Cluster: leaseCluster{tenants: []tenant.ID{repotest.TenantA}}})
	require.NoError(t, err)
	noLease.PushAll(ctxA)
	assert.Equal(t, 2, h.pusher.count(), "another process holds the lease")
}

type fakeClaimer struct {
	mu      sync.Mutex
	pending map[string][]string
}

func (f *fakeClaimer) ClaimPushes(_ context.Context, clientID string) ([]string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	r := f.pending[clientID]
	delete(f.pending, clientID)
	return r, nil
}

func (f *fakeClaimer) PendingPushes(context.Context) ([]string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := []string{}
	for id := range f.pending {
		out = append(out, id)
	}
	return out, nil
}

type leaseCluster struct {
	tenants []tenant.ID
	lease   bool
}

func (c leaseCluster) NodeID() string                               { return "n1" }
func (c leaseCluster) Tenants(context.Context) ([]tenant.ID, error) { return c.tenants, nil }
func (c leaseCluster) Lease(context.Context, string, tenant.ID, time.Duration) (bool, error) {
	return c.lease, nil
}
func (c leaseCluster) ClaimRun(context.Context, string, time.Time) (bool, error) { return false, nil }
func (c leaseCluster) Watch(cluster.Watcher)                                     {}
func (c leaseCluster) Run(context.Context) error                                 { return nil }
func (c leaseCluster) Clustered() bool                                           { return true }

// Settings too large for one SSH request aren't sent; the device view says why.
func TestPushTooLarge(t *testing.T) {
	h := newHarness(t)
	for i := 0; i < 12; i++ {
		c := storetest.InFolder(storetest.NewCopy("c1", h.loc.ID), fmt.Sprintf("copy-%d/", i))
		c.Skip = make([]string, cloudstorage.MaxSkipPatterns)
		for j := range c.Skip {
			c.Skip[j] = fmt.Sprintf("%0250d", j)
		}
		require.NoError(t, h.store.InsertCopy(ctxA, c))
	}
	err := h.svc.Push(ctxA, "c1")
	require.Error(t, err)
	assert.Zero(t, h.pusher.count())
	st, err := h.store.ListStatus(ctxA, "c1")
	require.NoError(t, err)
	var dev *cloudstorage.Status
	for i := range st {
		if st[i].Kind == cloudstorage.KindDevice {
			dev = &st[i]
		}
	}
	require.NotNil(t, dev)
	assert.Contains(t, cloudstorage.DeviceViewOf("c1", h.devs.get("c1"), dev).PushError, "too large")
}
