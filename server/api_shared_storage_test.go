package chserver

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/server/api"
	"github.com/pohcee/procy-server/server/auditlog"
	"github.com/pohcee/procy-server/server/cloudstorage"
	"github.com/pohcee/procy-server/server/sharedstorage"
	"github.com/pohcee/procy-server/share/tenant"
)

// sharedGoogle mints tokens naming their folders, and keeps deleted files.
type sharedGoogle struct {
	deleted  []sharedstorage.Deleted
	restored []string
	shortErr error
	// exists: names of live objects; restoring over one fails as GCS does with ifGenerationMatch=0
	exists map[string]bool
}

func (g *sharedGoogle) KeyToken(context.Context, []byte) (string, string, time.Time, error) {
	return "source", "storage@example.iam.gserviceaccount.com", time.Now().Add(time.Hour), nil
}

func (g *sharedGoogle) ShortToken(_ context.Context, _, _ string, lifetime time.Duration) (string, time.Time, error) {
	if g.shortErr != nil {
		return "", time.Time{}, g.shortErr
	}
	return "short", time.Now().Add(lifetime), nil
}

func (g *sharedGoogle) Downscope(_ context.Context, _, bucket string, grants []sharedstorage.Grant) (string, time.Time, error) {
	return fmt.Sprintf("token-%s-%v", bucket, grants), time.Now().Add(time.Hour), nil
}

func (g *sharedGoogle) ListDeleted(context.Context, string, string, string) ([]sharedstorage.Deleted, error) {
	return g.deleted, nil
}

func (g *sharedGoogle) Restore(_ context.Context, _, _, name string, gen int64) error {
	if g.exists[name] {
		return sharedstorage.ErrFileExists
	}
	g.restored = append(g.restored, fmt.Sprintf("%s#%d", name, gen))
	return nil
}

type sharedTestAPI struct {
	*storageTestAPI
	sg *sharedGoogle
}

// newSharedAPI is the cloud storage API with shared storage on fakes (no Procy storage).
func newSharedAPI(t *testing.T) *sharedTestAPI {
	t.Helper()
	a := newStorageAPI(t)
	require.NotNil(t, a.al.shared, "made with cloud storage")
	sg := &sharedGoogle{}
	var cs *cloudstorage.Service
	shared, err := sharedstorage.NewService(sharedstorage.Options{Store: a.repos.SharedStorage, Locations: a.repos.CloudStorage,
		Vault: a.al.vaultManager, Google: sg, Log: testLog,
		Changed: func(ctx context.Context) { cs.SharedChanged(ctx) }})
	require.NoError(t, err)
	cs, err = cloudstorage.NewService(storageTestCtx(), cloudstorage.Options{
		Store: a.repos.CloudStorage, Vault: a.al.vaultManager, Credentials: a.al.credentials,
		Devices: storageDevices{a.al.clientService}, Pusher: &recordingDispatcher{}, Google: a.google, Shared: shared, Log: testLog})
	require.NoError(t, err)
	a.al.storage.service = cs
	a.al.shared.service = shared
	return &sharedTestAPI{storageTestAPI: a, sg: sg}
}

func (a *sharedTestAPI) sharedAudit(app string) []*auditlog.Entry {
	var out []*auditlog.Entry
	for _, e := range a.storageAudit() {
		if e.Application == app {
			out = append(out, e)
		}
	}
	return out
}

func (a *sharedTestAPI) ownLocation() locationAnswer {
	return a.location(map[string]any{"name": "Own", "bucket": "example-archive", "prefix": "procy", "access": "key",
		"key": testServiceAccountKey(a.t, "shared@example-project.iam.gserviceaccount.com")})
}

func TestSharedStorageAPI(t *testing.T) {
	a := newSharedAPI(t)
	l := a.ownLocation()

	// off at first: everyone sees that
	var v sharedStorageView
	require.NoError(t, json.Unmarshal(a.ok(http.StatusOK, "tunnels", http.MethodGet, "/shared-storage", nil), &v))
	assert.False(t, v.Enabled)
	assert.Equal(t, "Shared storage", v.Name)
	assert.Equal(t, "none", v.MyAccess)
	assert.False(t, v.ProcyOffered)

	// only administrators set it up
	in := map[string]any{"enabled": true, "place": "location", "location_id": l.ID, "folder": "shared"}
	a.code(http.StatusForbidden, "tunnels", http.MethodPut, "/shared-storage", in)
	require.NoError(t, json.Unmarshal(a.ok(http.StatusOK, "root", http.MethodPut, "/shared-storage", in), &v))
	assert.True(t, v.Enabled)
	assert.Equal(t, "shared/", v.Folder)
	assert.Equal(t, "write", v.MyAccess)
	assert.Empty(t, v.Problem)
	require.Len(t, a.sharedAudit(auditlog.ApplicationSharedStorage), 1)

	// a device-access location can't be the place
	dev := a.location(map[string]any{"name": "Device", "bucket": "example-device", "access": "device"})
	got := a.code(http.StatusBadRequest, "root", http.MethodPut, "/shared-storage",
		map[string]any{"enabled": true, "place": "location", "location_id": dev.ID, "confirm": true})
	assert.Contains(t, got, sharedstorage.ErrCodeInvalid)

	// the location of shared storage can't be deleted or moved; its own copies can't use the shared folder
	assert.Contains(t, a.code(http.StatusConflict, "root", http.MethodDelete, "/storage/locations/"+l.ID, nil), "location_in_use")
	assert.Contains(t, a.code(http.StatusConflict, "root", http.MethodPut, "/storage/locations/"+l.ID,
		map[string]any{"name": "Own", "bucket": "example-other", "access": "key"}), "location_in_use")
	got = a.code(http.StatusConflict, "root", http.MethodPost, "/clients/c1/storage/copies",
		map[string]any{"location_id": l.ID, "source_path": `D:\Exports`, "prefix": "shared/c1/"})
	assert.Contains(t, got, "prefix_overlap")
	assert.Contains(t, got, "shared_storage")
	a.copy("c1", map[string]any{"location_id": l.ID, "source_path": `D:\Exports`, "prefix": "elsewhere/"})
	// another location in the same bucket can't be made at shared storage's folder
	got = a.code(http.StatusConflict, "root", http.MethodPost, "/storage/locations", map[string]any{"name": "Inside",
		"bucket": "example-archive", "prefix": "procy/shared/x", "access": "key",
		"key": testServiceAccountKey(t, "other@example-project.iam.gserviceaccount.com")})
	assert.Contains(t, got, "prefix_overlap")

	// a copy into shared storage: devices/<device>/…
	c := a.copy("c1", map[string]any{"location_id": "shared", "source_path": `D:\Exports`})
	assert.Equal(t, "devices/name of c1/Exports/", c.Prefix)
	assert.Equal(t, "Shared storage", c.LocationName)
	// folders inside shared storage are checked as in any location: a copy writing into another's folder is refused
	got = a.code(http.StatusConflict, "root", http.MethodPost, "/clients/c2/storage/copies",
		map[string]any{"location_id": "shared", "source_path": `D:\Exports`, "prefix": "devices/", "direction": "upload",
			"deletions": "mirror"})
	assert.Contains(t, got, "prefix_overlap")
	assert.Contains(t, got, c.ID)
	var locs []locationAnswer
	require.NoError(t, json.Unmarshal(a.ok(http.StatusOK, "root", http.MethodGet, "/storage/locations", nil), &locs))
	assert.Len(t, locs, 2, "shared storage isn't a location of its own")
	a.code(http.StatusNotFound, "root", http.MethodGet, "/storage/locations/shared", nil)

	// moving it needs a confirmation that says what it affects
	move := map[string]any{"enabled": true, "place": "location", "location_id": l.ID, "folder": "team"}
	got = a.code(http.StatusConflict, "root", http.MethodPut, "/shared-storage", move)
	assert.Contains(t, got, "confirm_place_change")
	var pc struct {
		sharedstorage.PlaceChange
	}
	require.NoError(t, json.Unmarshal([]byte(got), &pc))
	assert.Equal(t, sharedstorage.PlaceChange{Copies: 1}, pc.PlaceChange)
	move["confirm"] = true
	require.NoError(t, json.Unmarshal(a.ok(http.StatusOK, "root", http.MethodPut, "/shared-storage", move), &v))
	assert.Equal(t, "team/", v.Folder)

	// turned off, nothing new goes into it
	require.NoError(t, json.Unmarshal(a.ok(http.StatusOK, "root", http.MethodPut, "/shared-storage",
		map[string]any{"enabled": false, "place": "location", "location_id": l.ID, "folder": "team"}), &v))
	got = a.code(http.StatusBadRequest, "root", http.MethodPost, "/clients/c2/storage/copies",
		map[string]any{"location_id": "shared", "source_path": `D:\Exports`})
	assert.Contains(t, got, "shared storage is off")
}

func TestSharedStorageRulesAPI(t *testing.T) {
	a := newSharedAPI(t)
	l := a.ownLocation()
	a.ok(http.StatusOK, "root", http.MethodPut, "/shared-storage",
		map[string]any{"enabled": true, "place": "location", "location_id": l.ID})

	rules := []map[string]any{{"group": "tunnels", "folder": "", "access": "read"},
		{"group": "tunnels", "folder": "reports", "access": "write"}}
	a.code(http.StatusForbidden, "tunnels", http.MethodPut, "/shared-storage/rules", rules)
	a.code(http.StatusForbidden, "tunnels", http.MethodGet, "/shared-storage/rules", nil)
	var stored []sharedstorage.Rule
	require.NoError(t, json.Unmarshal(a.ok(http.StatusOK, "root", http.MethodPut, "/shared-storage/rules", rules), &stored))
	require.Len(t, stored, 2)
	assert.Equal(t, "reports/", stored[1].Folder)
	assert.NotEmpty(t, stored[0].ID)
	require.Len(t, a.sharedAudit(auditlog.ApplicationSharedStorageRules), 1)

	var v sharedStorageView
	require.NoError(t, json.Unmarshal(a.ok(http.StatusOK, "tunnels", http.MethodGet, "/shared-storage", nil), &v))
	assert.Equal(t, "write", v.MyAccess)
	assert.Equal(t, []sharedstorage.Grant{{Prefix: "", Write: false}, {Prefix: "reports/", Write: true}}, v.MyRules)
	assert.Equal(t, l.ID, v.LocationID, "who has access sees where it is")
	require.NoError(t, json.Unmarshal(a.ok(http.StatusOK, "vault", http.MethodGet, "/shared-storage", nil), &v))
	assert.Equal(t, "none", v.MyAccess)
	assert.Empty(t, v.LocationID, "who hasn't, doesn't")

	// too many folders for one person: refused, naming them
	var many []map[string]any
	for i := range 11 {
		many = append(many, map[string]any{"group": "ops", "folder": fmt.Sprintf("f%02d", i), "access": "read"})
	}
	got := a.code(http.StatusUnprocessableEntity, "root", http.MethodPut, "/shared-storage/rules", many)
	var tm struct {
		User  string `json:"user"`
		Count int    `json:"count"`
	}
	require.NoError(t, json.Unmarshal([]byte(got), &tm))
	assert.Equal(t, "ops", tm.User)
	assert.Equal(t, 11, tm.Count)
	assert.Contains(t, got, "too_many_rules")
	assert.Contains(t, a.code(http.StatusBadRequest, "root", http.MethodPut, "/shared-storage/rules",
		[]map[string]any{{"group": "ops", "folder": "../x", "access": "read"}}), sharedstorage.ErrCodeInvalid)
}

func TestSharedStorageSessionsAPI(t *testing.T) {
	a := newSharedAPI(t)
	l := a.ownLocation()
	a.ok(http.StatusOK, "root", http.MethodPut, "/shared-storage",
		map[string]any{"enabled": true, "place": "location", "location_id": l.ID, "folder": "shared"})
	a.ok(http.StatusOK, "root", http.MethodPut, "/shared-storage/rules",
		[]map[string]any{{"group": "tunnels", "folder": "reports", "access": "write"}})

	// without a rule: no session
	assert.Contains(t, a.code(http.StatusForbidden, "vault", http.MethodPost, "/shared-storage/sessions",
		map[string]any{"computer": "desk", "mount": "S:"}), "no_access")

	var s sharedstorage.Session
	require.NoError(t, json.Unmarshal(a.ok(http.StatusCreated, "tunnels", http.MethodPost, "/shared-storage/sessions",
		map[string]any{"computer": "laptop", "mount": "S:"}), &s))
	assert.Equal(t, "tunnels", s.Username)

	var tok sharedstorage.TokenAnswer
	require.NoError(t, json.Unmarshal(a.ok(http.StatusOK, "tunnels", http.MethodPost, "/shared-storage/token",
		map[string]any{"session_id": s.ID}), &tok))
	assert.Equal(t, "example-archive", tok.Bucket)
	assert.Equal(t, "procy/shared/", tok.Root)
	assert.Equal(t, []sharedstorage.Grant{{Prefix: "reports/", Write: true}}, tok.Rules)
	assert.Contains(t, tok.Token, "procy/shared/reports/")
	assert.WithinDuration(t, time.Now().Add(15*time.Minute), tok.ExpiresAt, time.Minute)
	require.NoError(t, json.Unmarshal(a.ok(http.StatusOK, "tunnels", http.MethodPost, "/shared-storage/token",
		map[string]any{"session_id": s.ID, "read_only": true}), &tok))
	assert.Equal(t, []sharedstorage.Grant{{Prefix: "reports/", Write: false}}, tok.Rules)

	// someone else's session is not theirs
	a.code(http.StatusNotFound, "vault", http.MethodPost, "/shared-storage/token", map[string]any{"session_id": s.ID})
	a.code(http.StatusNotFound, "vault", http.MethodDelete, "/shared-storage/sessions/"+s.ID, nil)
	a.code(http.StatusNoContent, "tunnels", http.MethodPut, "/shared-storage/sessions/"+s.ID,
		map[string]any{"bytes_written": 10, "bytes_read": 5})

	// lists: theirs, everyone's for administrators
	var list []sharedstorage.Session
	require.NoError(t, json.Unmarshal(a.ok(http.StatusOK, "root", http.MethodGet, "/shared-storage/sessions", nil), &list))
	require.Len(t, list, 1)
	assert.Equal(t, int64(10), list[0].BytesWritten)
	require.NoError(t, json.Unmarshal(a.ok(http.StatusOK, "vault", http.MethodGet, "/shared-storage/sessions", nil), &list))
	assert.Empty(t, list)

	// an administrator disconnects it: 410 from then on
	a.code(http.StatusNoContent, "root", http.MethodDelete, "/shared-storage/sessions/"+s.ID, nil)
	assert.Contains(t, a.code(http.StatusGone, "tunnels", http.MethodPost, "/shared-storage/token",
		map[string]any{"session_id": s.ID}), "session_ended")
	audit := a.sharedAudit(auditlog.ApplicationSharedStorageSession)
	require.Len(t, audit, 2)
	assert.Equal(t, auditlog.ActionStart, audit[0].Action)
	assert.Equal(t, auditlog.ActionDisconnect, audit[1].Action)
	assert.NotContains(t, a.seen.String(), "\"source\"", "the key's own token never leaves the server")
}

func TestRestoreAdminsOnly(t *testing.T) {
	a := newSharedAPI(t)
	l := a.ownLocation()
	a.ok(http.StatusOK, "root", http.MethodPut, "/shared-storage",
		map[string]any{"enabled": true, "place": "location", "location_id": l.ID, "folder": "shared"})
	a.ok(http.StatusOK, "root", http.MethodPut, "/shared-storage/rules",
		[]map[string]any{{"group": "tunnels", "folder": "", "access": "write"}})
	at := time.Date(2026, 12, 24, 9, 0, 0, 0, time.UTC)
	a.sg.deleted = []sharedstorage.Deleted{{Name: "procy/shared/report.pdf", Size: 3, Generation: 42, DeletedAt: at,
		HardDeleteAt: at.Add(7 * 24 * time.Hour)}}

	a.code(http.StatusForbidden, "tunnels", http.MethodGet, "/shared-storage/deleted", nil)
	a.code(http.StatusForbidden, "tunnels", http.MethodPost, "/shared-storage/deleted/restore",
		map[string]any{"name": "report.pdf", "generation": 42})

	var list []sharedstorage.Deleted
	require.NoError(t, json.Unmarshal(a.ok(http.StatusOK, "root", http.MethodGet, "/shared-storage/deleted?folder=", nil), &list))
	require.Len(t, list, 1)
	assert.Equal(t, "report.pdf", list[0].Name)
	a.code(http.StatusNoContent, "root", http.MethodPost, "/shared-storage/deleted/restore",
		map[string]any{"name": "report.pdf", "generation": 42})
	assert.Equal(t, []string{"procy/shared/report.pdf#42"}, a.sg.restored)
	audit := a.sharedAudit(auditlog.ApplicationSharedStorageFile)
	require.Len(t, audit, 1)
	assert.Equal(t, auditlog.ActionRestore, audit[0].Action)
	assert.True(t, strings.Contains(a.code(http.StatusBadRequest, "root", http.MethodPost, "/shared-storage/deleted/restore",
		map[string]any{"name": "../x", "generation": 1}), sharedstorage.ErrCodeInvalid))

	// a live file of that name now (restored already, or written since): 409 file_exists, nothing replaced
	a.sg.exists = map[string]bool{"procy/shared/report.pdf": true}
	out := a.code(http.StatusConflict, "root", http.MethodPost, "/shared-storage/deleted/restore",
		map[string]any{"name": "report.pdf", "generation": 42})
	assert.Contains(t, out, `"code":"file_exists"`)
	assert.Contains(t, out, "A file with this name exists now: rename or delete it first.")
	assert.Len(t, a.sharedAudit(auditlog.ApplicationSharedStorageFile), 1, "a refused restore isn't audited")
}

// fakeProcyStorage is Procy storage turned on or off by the operator.
type fakeProcyStorage struct{ on bool }

func (fakeProcyStorage) Token(context.Context) (string, error) { return "procy", nil }
func (fakeProcyStorage) Bucket() string                        { return "example-procy" }
func (fakeProcyStorage) Prefix(tid tenant.ID) string           { return "orgs/" + string(tid) + "/" }
func (fakeProcyStorage) Usage(context.Context, tenant.ID) (*sharedstorage.ProcyUsage, error) {
	return &sharedstorage.ProcyUsage{Bytes: 1, LimitBytes: 10}, nil
}
func (fakeProcyStorage) ScheduleDeletion(context.Context, tenant.ID) error { return nil }
func (fakeProcyStorage) CancelDeletion(context.Context, tenant.ID) error   { return nil }
func (fakeProcyStorage) Wrote(context.Context, tenant.ID, int64)           {}

func TestSharedStorageProcyFeatureOff(t *testing.T) {
	a := newSharedAPI(t)
	p := &fakeProcyStorage{}
	shared, err := sharedstorage.NewService(sharedstorage.Options{Store: a.repos.SharedStorage, Locations: a.repos.CloudStorage,
		Google: a.sg, Procy: p, ProcyEnabled: func(context.Context, tenant.ID) (bool, error) { return p.on, nil }})
	require.NoError(t, err)
	a.al.shared.service = shared

	got := a.code(http.StatusForbidden, "root", http.MethodPut, "/shared-storage", map[string]any{"enabled": true, "place": "procy"})
	var off api.ErrorPayload
	require.NoError(t, json.Unmarshal([]byte(got), &off))
	require.Len(t, off.Errors, 1)
	assert.Equal(t, ErrCodeFeatureOff, off.Errors[0].Code)
	assert.Equal(t, "procy_storage", off.Errors[0].Detail)
	assert.Equal(t, map[string]any{"feature": "procy_storage"}, off.Errors[0].Meta)
	assert.Contains(t, off.Errors[0].Title, "Procy storage", "readable")
	assert.NotContains(t, got, `"feature":"procy_storage","`, "not at the top level")

	p.on = true
	var v sharedStorageView
	require.NoError(t, json.Unmarshal(a.ok(http.StatusOK, "root", http.MethodPut, "/shared-storage",
		map[string]any{"enabled": true, "place": "procy"}), &v))
	assert.True(t, v.ProcyOffered)
	require.NotNil(t, v.Procy)
	assert.Equal(t, int64(10), v.Procy.LimitBytes)
}

// A place that can't be used as set up (here: Procy storage, no longer offered) answers 409 shared_storage_unusable,
// not 500.
func TestSharedStorageUnusablePlace(t *testing.T) {
	a := newSharedAPI(t)
	p := &fakeProcyStorage{on: true}
	shared, err := sharedstorage.NewService(sharedstorage.Options{Store: a.repos.SharedStorage, Locations: a.repos.CloudStorage,
		Google: a.sg, Procy: p})
	require.NoError(t, err)
	a.al.shared.service = shared
	a.ok(http.StatusOK, "root", http.MethodPut, "/shared-storage", map[string]any{"enabled": true, "place": "procy"})
	a.ok(http.StatusOK, "root", http.MethodPut, "/shared-storage/rules",
		[]map[string]any{{"group": "tunnels", "folder": "reports", "access": "write"}})
	var s sharedstorage.Session
	require.NoError(t, json.Unmarshal(a.ok(http.StatusCreated, "tunnels", http.MethodPost, "/shared-storage/sessions",
		map[string]any{"computer": "laptop", "mount": "S:"}), &s))

	// the server stops offering Procy storage
	shared, err = sharedstorage.NewService(sharedstorage.Options{Store: a.repos.SharedStorage, Locations: a.repos.CloudStorage,
		Google: a.sg})
	require.NoError(t, err)
	a.al.shared.service = shared
	for _, c := range []struct {
		user, method, path string
		body               any
	}{
		{"tunnels", http.MethodPost, "/shared-storage/sessions", map[string]any{"computer": "laptop", "mount": "S:"}},
		{"tunnels", http.MethodPost, "/shared-storage/token", map[string]any{"session_id": s.ID}},
		{"root", http.MethodGet, "/shared-storage/deleted", nil},
		{"root", http.MethodPost, "/shared-storage/deleted/restore", map[string]any{"name": "a.txt", "generation": 1}},
	} {
		assert.Contains(t, a.code(http.StatusConflict, c.user, c.method, c.path, c.body), ErrCodeSharedUnusable, c.path)
	}
}

// /status says shared storage is here.
func TestSharedStorageCapability(t *testing.T) {
	a := newSharedAPI(t)
	c := a.al.statusCapabilities()
	assert.True(t, c.SharedStorage)
	assert.True(t, c.Storage)
	a.al.shared = nil
	assert.False(t, a.al.statusCapabilities().SharedStorage)
}

// A key whose account may not make short-lived tokens: people get 409 saying why, and administrators see it in the
// settings; a passing failure of Google's is 503.
func TestSharedStorageTokenProblem(t *testing.T) {
	a := newSharedAPI(t)
	l := a.ownLocation()
	a.ok(http.StatusOK, "root", http.MethodPut, "/shared-storage",
		map[string]any{"enabled": true, "place": "location", "location_id": l.ID, "folder": "shared"})
	a.ok(http.StatusOK, "root", http.MethodPut, "/shared-storage/rules",
		[]map[string]any{{"group": "tunnels", "folder": "reports", "access": "write"}})
	var s sharedstorage.Session
	require.NoError(t, json.Unmarshal(a.ok(http.StatusCreated, "tunnels", http.MethodPost, "/shared-storage/sessions",
		map[string]any{"computer": "laptop", "mount": "S:"}), &s))

	a.sg.shortErr = sharedstorage.ErrTokenCreator
	got := a.code(http.StatusConflict, "tunnels", http.MethodPost, "/shared-storage/token", map[string]any{"session_id": s.ID})
	assert.Contains(t, got, ErrCodeSharedUnusable)
	assert.Contains(t, got, "roles/iam.serviceAccountTokenCreator")
	var v sharedStorageView
	require.NoError(t, json.Unmarshal(a.ok(http.StatusOK, "root", http.MethodGet, "/shared-storage", nil), &v))
	assert.Contains(t, v.Problem, "roles/iam.serviceAccountTokenCreator")

	a.sg.shortErr = errors.New("Google answered 503")
	a.code(http.StatusInternalServerError, "tunnels", http.MethodPost, "/shared-storage/token", map[string]any{"session_id": s.ID})

	a.sg.shortErr = nil
	a.ok(http.StatusOK, "tunnels", http.MethodPost, "/shared-storage/token", map[string]any{"session_id": s.ID})
	v = sharedStorageView{}
	require.NoError(t, json.Unmarshal(a.ok(http.StatusOK, "root", http.MethodGet, "/shared-storage", nil), &v))
	assert.Empty(t, v.Problem, "a token made: gone")
}

// brokenProcyStorage is Procy storage whose own account can't get a token.
type brokenProcyStorage struct{ fakeProcyStorage }

func (brokenProcyStorage) Token(context.Context) (string, error) {
	return "", errors.New("operator-sa@procy-prod.iam.gserviceaccount.com: Google says 403 PERMISSION_DENIED")
}

// I3: in Procy storage, failures of the server's account or Google's are 503 in general words: the organization
// never sees the operators' account or Google's answer.
func TestSharedStorageProcyFailuresHidden(t *testing.T) {
	a := newSharedAPI(t)
	p := &brokenProcyStorage{fakeProcyStorage{on: true}}
	shared, err := sharedstorage.NewService(sharedstorage.Options{Store: a.repos.SharedStorage, Locations: a.repos.CloudStorage,
		Google: a.sg, Procy: p, Log: testLog})
	require.NoError(t, err)
	a.al.shared.service = shared
	a.ok(http.StatusOK, "root", http.MethodPut, "/shared-storage", map[string]any{"enabled": true, "place": "procy"})
	a.ok(http.StatusOK, "root", http.MethodPut, "/shared-storage/rules",
		[]map[string]any{{"group": "tunnels", "folder": "reports", "access": "write"}})
	var s sharedstorage.Session
	require.NoError(t, json.Unmarshal(a.ok(http.StatusCreated, "tunnels", http.MethodPost, "/shared-storage/sessions",
		map[string]any{"computer": "laptop", "mount": "S:"}), &s))
	for _, c := range []struct {
		user, method, path string
		body               any
	}{
		{"tunnels", http.MethodPost, "/shared-storage/token", map[string]any{"session_id": s.ID}},
		{"root", http.MethodGet, "/shared-storage/deleted", nil},
		{"root", http.MethodPost, "/shared-storage/deleted/restore", map[string]any{"name": "a.txt", "generation": 1}},
	} {
		got := a.code(http.StatusServiceUnavailable, c.user, c.method, c.path, c.body)
		assert.Contains(t, got, ErrCodeSharedUnavailable, c.path)
		assert.NotContains(t, got, "operator-sa", c.path)
		assert.NotContains(t, got, "PERMISSION_DENIED", c.path)
	}
}
