package chserver

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/server/auditlog"
	"github.com/pohcee/procy-server/server/chconfig"
	"github.com/pohcee/procy-server/server/cloudstorage"
	"github.com/pohcee/procy-server/server/credentials"
	"github.com/pohcee/procy-server/share/query"
	"github.com/pohcee/procy-server/share/storage"
)

// storageTestAPI is the cloud storage API on real storage (newCredentialsAPI's users and clients), with a Google
// that answers checks without the network.
type storageTestAPI struct {
	*credentialsAPI
	google *checkGoogle
}

type checkGoogle struct {
	cloudstorage.NoGoogle
	keys []string
}

func (g *checkGoogle) Check(_ context.Context, key []byte, bucket, _ string) cloudstorage.CheckResult {
	g.keys = append(g.keys, string(key))
	days := 7
	return cloudstorage.CheckResult{Read: true, Write: true, Delete: bucket != "example-readonly", SoftDeleteDays: &days}
}

func newStorageAPI(t *testing.T) *storageTestAPI {
	t.Helper()
	a := newCredentialsAPI(t, func(c *chconfig.Config) {
		c.CloudStorage = chconfig.CloudStorageConfig{Enabled: true, TokenLifetime: time.Hour, PushInterval: 30 * time.Minute,
			StatusRetention: 30 * 24 * time.Hour}
	})
	require.NotNil(t, a.al.storage, "cloud storage is enabled")
	g := &checkGoogle{}
	svc, err := cloudstorage.NewService(storageTestCtx(), cloudstorage.Options{
		Store: a.repos.CloudStorage, Vault: a.al.vaultManager, Credentials: a.al.credentials,
		Devices: storageDevices{a.al.clientService}, Pusher: &recordingDispatcher{}, Google: g, Log: testLog})
	require.NoError(t, err)
	a.al.storage.service = svc
	a.initVault()
	return &storageTestAPI{credentialsAPI: a, google: g}
}

// testServiceAccountKey is a key of the shape Google gives.
func testServiceAccountKey(t *testing.T, email string) string {
	t.Helper()
	k, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)
	der, err := x509.MarshalPKCS8PrivateKey(k)
	require.NoError(t, err)
	b, err := json.Marshal(map[string]string{
		"type": "service_account", "client_email": email, "private_key_id": "0123",
		"private_key": string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der})),
		"token_uri":   "https://oauth2.googleapis.com/token",
	})
	require.NoError(t, err)
	return string(b)
}

func (a *storageTestAPI) storageAudit() []*auditlog.Entry {
	a.t.Helper()
	entries, err := a.repos.AuditLog.List(storageTestCtx(), &query.ListOptions{
		Sorts: []query.SortOption{{Column: "timestamp", IsASC: true}}, Pagination: &query.Pagination{Limit: "200", Offset: "0"}})
	require.NoError(a.t, err)
	var res []*auditlog.Entry
	for _, e := range entries {
		if strings.HasPrefix(e.Application, "storage.") || strings.HasPrefix(e.Application, "client.storage.") {
			res = append(res, e)
		}
	}
	return res
}

type locationAnswer struct {
	cloudstorage.Location
	HasKey bool `json:"has_key"`
	UsedBy []struct {
		Kind       string `json:"kind"`
		ID         string `json:"id"`
		ClientID   string `json:"client_id"`
		ClientName string `json:"client_name"`
	} `json:"used_by"`
}

func (a *storageTestAPI) location(in map[string]any) locationAnswer {
	a.t.Helper()
	var l locationAnswer
	require.NoError(a.t, json.Unmarshal(a.ok(http.StatusCreated, "root", http.MethodPost, "/storage/locations", in), &l))
	return l
}

type copyAnswer struct {
	cloudstorage.Copy
	ClientName   string                  `json:"client_name"`
	LocationName string                  `json:"location_name"`
	Status       cloudstorage.ItemStatus `json:"status"`
}

type driveAnswer struct {
	cloudstorage.Drive
	ClientName   string                  `json:"client_name"`
	LocationName string                  `json:"location_name"`
	Status       cloudstorage.ItemStatus `json:"status"`
}

func (a *storageTestAPI) copy(clientID string, in map[string]any) copyAnswer {
	a.t.Helper()
	var c copyAnswer
	require.NoError(a.t, json.Unmarshal(a.ok(http.StatusCreated, "root", http.MethodPost, "/clients/"+clientID+"/storage/copies", in), &c))
	return c
}

func (a *storageTestAPI) drive(clientID string, in map[string]any) driveAnswer {
	a.t.Helper()
	var d driveAnswer
	require.NoError(a.t, json.Unmarshal(a.ok(http.StatusCreated, "root", http.MethodPost, "/clients/"+clientID+"/storage/drives", in), &d))
	return d
}

func (a *storageTestAPI) code(want int, user, method, path string, body any) string {
	a.t.Helper()
	code, got := a.do(user, method, path, body)
	require.Equal(a.t, want, code, got)
	return got
}

func TestStorageLocationsAPI(t *testing.T) {
	a := newStorageAPI(t)
	key := testServiceAccountKey(t, "copier@example-project.iam.gserviceaccount.com")
	in := map[string]any{"name": "Archive", "bucket": "example-archive", "prefix": "procy", "access": "key", "key": key}

	// who may
	a.code(http.StatusForbidden, "tunnels", http.MethodPost, "/storage/locations", in)
	a.code(http.StatusForbidden, "vault", http.MethodPost, "/storage/locations", in) // not an administrator
	a.code(http.StatusForbidden, "tunnels", http.MethodGet, "/storage/locations", nil)

	// what is valid
	for name, bad := range map[string]map[string]any{
		"no key":      {"name": "A", "bucket": "example-archive", "access": "key"},
		"bad key":     {"name": "A", "bucket": "example-archive", "access": "key", "key": `{"type":"user"}`},
		"bucket":      {"name": "A", "bucket": "Example_Archive!", "access": "device"},
		"prefix":      {"name": "A", "bucket": "example-archive", "prefix": "a/../b", "access": "device"},
		"access":      {"name": "A", "bucket": "example-archive", "access": "public"},
		"no name":     {"bucket": "example-archive", "access": "device"},
		"device+key":  {"name": "A", "bucket": "example-archive", "access": "device", "key": key},
		"long prefix": {"name": "A", "bucket": "example-archive", "access": "device", "prefix": strings.Repeat("a/", 300)},
	} {
		got := a.code(http.StatusBadRequest, "root", http.MethodPost, "/storage/locations", bad)
		assert.Contains(t, got, cloudstorage.ErrCodeInvalid, name)
	}

	l := a.location(in)
	assert.Equal(t, "procy/", l.Prefix)
	assert.True(t, l.HasKey)
	assert.Equal(t, "copier@example-project.iam.gserviceaccount.com", l.KeyEmail)
	assert.Equal(t, cloudstorage.KindGCS, l.Kind)
	assert.Equal(t, "root", l.CreatedBy)
	assert.Empty(t, l.UsedBy)

	// a PUT without a key keeps it
	var put locationAnswer
	require.NoError(t, json.Unmarshal(a.ok(http.StatusOK, "root", http.MethodPut, "/storage/locations/"+l.ID,
		map[string]any{"name": "Archive 2", "bucket": "example-archive", "access": "key"}), &put))
	assert.True(t, put.HasKey)
	assert.Equal(t, "", put.Prefix)
	assert.Equal(t, l.KeyEmail, put.KeyEmail)

	// check: the key reaches Google, decrypted
	var check cloudstorage.CheckResult
	require.NoError(t, json.Unmarshal(a.ok(http.StatusOK, "root", http.MethodPost, "/storage/locations/"+l.ID+"/check", nil), &check))
	assert.True(t, check.Read && check.Write && check.Delete)
	require.NotNil(t, check.SoftDeleteDays)
	assert.Equal(t, 7, *check.SoftDeleteDays)
	assert.Equal(t, []string{key}, a.google.keys)

	dev := a.location(map[string]any{"name": "Own", "bucket": "example-own", "access": "device"})
	assert.False(t, dev.HasKey)
	assert.JSONEq(t, `{"device":true}`, string(a.ok(http.StatusOK, "root", http.MethodPost, "/storage/locations/"+dev.ID+"/check", nil)))

	// switching to device drops the key
	require.NoError(t, json.Unmarshal(a.ok(http.StatusOK, "root", http.MethodPut, "/storage/locations/"+l.ID,
		map[string]any{"name": "Archive", "bucket": "example-archive", "access": "device"}), &put))
	assert.False(t, put.HasKey)
	assert.Empty(t, put.KeyEmail)
	stored, err := a.repos.CloudStorage.GetLocation(storageTestCtx(), l.ID)
	require.NoError(t, err)
	assert.Empty(t, stored.Secret)

	var list []locationAnswer
	require.NoError(t, json.Unmarshal(a.ok(http.StatusOK, "root", http.MethodGet, "/storage/locations", nil), &list))
	assert.Len(t, list, 2)

	// in use: refused, with what uses it
	c := a.copy("c1", map[string]any{"location_id": dev.ID, "source_path": `D:\Exports`})
	got := a.code(http.StatusConflict, "root", http.MethodDelete, "/storage/locations/"+dev.ID, nil)
	var inUse struct {
		Errors []struct {
			Code string `json:"code"`
		} `json:"errors"`
		UsedBy []map[string]string `json:"used_by"`
	}
	require.NoError(t, json.Unmarshal([]byte(got), &inUse))
	require.Len(t, inUse.Errors, 1)
	assert.Equal(t, "location_in_use", inUse.Errors[0].Code)
	require.Len(t, inUse.UsedBy, 1)
	assert.Equal(t, map[string]string{"kind": "copy", "id": c.ID, "client_id": "c1", "client_name": "name of c1"}, inUse.UsedBy[0])

	// in use, its bucket or folder can't change; its name can
	got = a.code(http.StatusConflict, "root", http.MethodPut, "/storage/locations/"+dev.ID,
		map[string]any{"name": "Own", "bucket": "example-other", "access": "device"})
	assert.Contains(t, got, "location_in_use")
	a.code(http.StatusConflict, "root", http.MethodPut, "/storage/locations/"+dev.ID,
		map[string]any{"name": "Own", "bucket": "example-own", "prefix": "elsewhere", "access": "device"})
	a.ok(http.StatusOK, "root", http.MethodPut, "/storage/locations/"+dev.ID,
		map[string]any{"name": "Own 2", "bucket": "example-own", "access": "device"})

	a.code(http.StatusNoContent, "root", http.MethodDelete, "/storage/locations/"+l.ID, nil)
	a.code(http.StatusNotFound, "root", http.MethodGet, "/storage/locations/"+l.ID, nil)

	// audit: every change, never the key
	audit := a.storageAudit()
	var actions []string
	for _, e := range audit {
		if e.Application == auditlog.ApplicationStorageLocation {
			actions = append(actions, e.Action)
		}
		b, err := json.Marshal(e)
		require.NoError(t, err)
		assert.NotContains(t, string(b), "PRIVATE KEY")
	}
	assert.Equal(t, []string{"create", "update", "check", "create", "update", "update", "delete"}, actions)
	assert.NotContains(t, a.seen.String(), "PRIVATE KEY")
	assert.NotContains(t, a.seen.String(), "private_key")
}

func TestStorageCopiesAPI(t *testing.T) {
	a := newStorageAPI(t)
	l := a.location(map[string]any{"name": "Archive", "bucket": "example-archive", "access": "device"})

	// defaults
	c := a.copy("c1", map[string]any{"location_id": l.ID, "source_path": `D:\Exports\`})
	assert.Equal(t, storage.SourceFolder, c.SourceKind)
	assert.Equal(t, "name of c1/Exports/", c.Prefix)
	assert.Equal(t, storage.Upload, c.Direction)
	assert.Equal(t, storage.DeletionsKeep, c.Deletions)
	assert.Equal(t, "", c.Conflicts)
	assert.Equal(t, 300, c.IntervalS)
	assert.Equal(t, cloudstorage.DefaultSkip(), c.Skip)
	assert.Equal(t, 25, c.MaxDeletePct)
	assert.Equal(t, "Archive", c.LocationName)
	assert.Equal(t, "name of c1", c.ClientName)
	assert.Equal(t, cloudstorage.StatePending, c.Status.State)

	l2 := a.location(map[string]any{"name": "Two-way", "bucket": "example-archive", "prefix": "two-way", "access": "device"})
	both := a.copy("c1", map[string]any{"location_id": l2.ID, "source_path": "/srv/data", "direction": "both", "prefix": "",
		"skip": []string{}, "max_delete_pct": 0, "window_from": "20:00", "window_to": "06:00", "rate_kbps": 8000})
	assert.Equal(t, storage.ConflictKeepBoth, both.Conflicts)
	assert.Equal(t, "", both.Deletions)
	assert.Equal(t, "", both.Prefix)
	assert.Empty(t, both.Skip)
	assert.Equal(t, 0, both.MaxDeletePct)

	for name, bad := range map[string]map[string]any{
		"relative":       {"location_id": l.ID, "source_path": "Exports"},
		"no location":    {"source_path": `D:\Exports`},
		"bad location":   {"location_id": "nope", "source_path": `D:\Exports`},
		"both+deletions": {"location_id": l.ID, "source_path": `D:\Exports`, "direction": "both", "deletions": "mirror"},
		"one+conflicts":  {"location_id": l.ID, "source_path": `D:\Exports`, "conflicts": "newer"},
		"interval":       {"location_id": l.ID, "source_path": `D:\Exports`, "interval_s": 10},
		"window":         {"location_id": l.ID, "source_path": `D:\Exports`, "window_from": "25:00", "window_to": "06:00"},
		"half window":    {"location_id": l.ID, "source_path": `D:\Exports`, "window_from": "20:00"},
		"glob":           {"location_id": l.ID, "source_path": `D:\Exports`, "skip": []string{"[a-"}},
		"pct":            {"location_id": l.ID, "source_path": `D:\Exports`, "max_delete_pct": 101},
		"prefix":         {"location_id": l.ID, "source_path": `D:\Exports`, "prefix": "../up"},
		"direction":      {"location_id": l.ID, "source_path": `D:\Exports`, "direction": "sideways"},
		"share no cred":  {"location_id": l.ID, "source_kind": "share", "source_path": "Scans"},
	} {
		a.code(http.StatusBadRequest, "root", http.MethodPost, "/clients/c1/storage/copies", bad)
		_ = name
	}

	// a shared drive: an smb credential of the device that names a share
	ssh := a.create("vault", "c1", password("deploy", "s3cret-ssh"))
	anyShare := a.create("vault", "c1", credentials.Input{Type: credentials.TypeSMB, Username: "scanner", SecretKind: credentials.SecretPassword,
		Password: "s3cret-any", Settings: credentials.Settings{Host: "files.example.internal"}})
	share := a.create("vault", "c1", credentials.Input{Type: credentials.TypeSMB, Username: "scanner", SecretKind: credentials.SecretPassword,
		Password: "s3cret-share", Settings: credentials.Settings{Host: "files.example.internal", Share: "Scans"}})
	other := a.create("vault", "c2", credentials.Input{Type: credentials.TypeSMB, Username: "scanner", SecretKind: credentials.SecretPassword,
		Password: "s3cret-other", Settings: credentials.Settings{Host: "files.example.internal", Share: "Scans"}})
	for _, id := range []int64{ssh.ID, anyShare.ID, other.ID} {
		a.code(http.StatusBadRequest, "root", http.MethodPost, "/clients/c1/storage/copies",
			map[string]any{"location_id": l.ID, "source_kind": "share", "credential_id": id})
	}
	sc := a.copy("c1", map[string]any{"location_id": l.ID, "source_kind": "share", "credential_id": share.ID})
	assert.Equal(t, "name of c1/Scans/", sc.Prefix)
	assert.Equal(t, "", sc.SourcePath)

	// who may: whoever sees the device sees; only administrators change
	var seen []copyAnswer
	require.NoError(t, json.Unmarshal(a.ok(http.StatusOK, "tunnels", http.MethodGet, "/clients/c1/storage/copies", nil), &seen))
	assert.Len(t, seen, 3)
	a.code(http.StatusForbidden, "tunnels", http.MethodPost, "/clients/c1/storage/copies", map[string]any{"location_id": l.ID, "source_path": "/x"})
	a.code(http.StatusForbidden, "vault", http.MethodPost, "/clients/c1/storage/copies/"+c.ID+"/run", nil)
	a.code(http.StatusForbidden, "tunnels", http.MethodGet, "/clients/private/storage/copies", nil)
	a.code(http.StatusNotFound, "root", http.MethodGet, "/clients/c2/storage/copies/"+c.ID, nil)

	// change
	var put copyAnswer
	require.NoError(t, json.Unmarshal(a.ok(http.StatusOK, "root", http.MethodPut, "/clients/c1/storage/copies/"+c.ID,
		map[string]any{"location_id": l.ID, "source_path": `D:\Exports`, "prefix": "exports", "direction": "download",
			"deletions": "mirror"}), &put))
	assert.Equal(t, "exports/", put.Prefix)
	assert.Equal(t, storage.Download, put.Direction)
	assert.Equal(t, c.CreatedAt.Unix(), put.CreatedAt.Unix())

	// actions
	var act copyAnswer
	require.NoError(t, json.Unmarshal(a.ok(http.StatusOK, "root", http.MethodPost, "/clients/c1/storage/copies/"+c.ID+"/run", nil), &act))
	require.NotNil(t, act.RunRequestedAt)
	require.NoError(t, json.Unmarshal(a.ok(http.StatusOK, "root", http.MethodPost, "/clients/c1/storage/copies/"+c.ID+"/pause", nil), &act))
	assert.True(t, act.Paused)
	require.NoError(t, json.Unmarshal(a.ok(http.StatusOK, "root", http.MethodPost, "/clients/c1/storage/copies/"+c.ID+"/resume", nil), &act))
	assert.False(t, act.Paused)
	require.NoError(t, json.Unmarshal(a.ok(http.StatusOK, "root", http.MethodPost, "/clients/c1/storage/copies/"+c.ID+"/continue", nil), &act))
	require.NotNil(t, act.ContinueRequestedAt)
	// a PUT without paused keeps it; with it, sets it
	a.ok(http.StatusOK, "root", http.MethodPost, "/clients/c1/storage/copies/"+c.ID+"/pause", nil)
	require.NoError(t, json.Unmarshal(a.ok(http.StatusOK, "root", http.MethodPut, "/clients/c1/storage/copies/"+c.ID,
		map[string]any{"location_id": l.ID, "source_path": `D:\Exports`}), &put))
	assert.True(t, put.Paused)
	require.NoError(t, json.Unmarshal(a.ok(http.StatusOK, "root", http.MethodPut, "/clients/c1/storage/copies/"+c.ID,
		map[string]any{"location_id": l.ID, "source_path": `D:\Exports`, "paused": false}), &put))
	assert.False(t, put.Paused)
	// a PUT keeps the requests
	require.NoError(t, json.Unmarshal(a.ok(http.StatusOK, "root", http.MethodPut, "/clients/c1/storage/copies/"+c.ID,
		map[string]any{"location_id": l.ID, "source_path": `D:\Exports`}), &put))
	require.NotNil(t, put.RunRequestedAt)
	assert.Equal(t, act.RunRequestedAt.Unix(), put.RunRequestedAt.Unix())
	assert.Equal(t, "exports/", put.Prefix, "a PUT without prefix keeps it")

	a.code(http.StatusNoContent, "root", http.MethodDelete, "/clients/c1/storage/copies/"+both.ID, nil)
	a.code(http.StatusNotFound, "root", http.MethodGet, "/clients/c1/storage/copies/"+both.ID, nil)

	var actions []string
	for _, e := range a.storageAudit() {
		if e.Application == auditlog.ApplicationClientStorageCopy {
			actions = append(actions, e.Action)
			assert.Equal(t, "c1", e.ClientID)
		}
	}
	assert.Equal(t, []string{"create", "create", "create", "update", "run", "pause", "resume", "continue", "pause", "update",
		"update", "update", "delete"}, actions)
	assert.NotContains(t, a.seen.String(), "s3cret")
}

func TestStorageDrivesAPI(t *testing.T) {
	a := newStorageAPI(t)
	l := a.location(map[string]any{"name": "Archive", "bucket": "example-archive", "access": "device"})
	win, err := a.al.clientService.GetByID(storageTestCtx(), "c2")
	require.NoError(t, err)
	win.OSKernel = "windows"

	d := a.drive("c2", map[string]any{"location_id": l.ID, "prefix": "z"})
	assert.Equal(t, "Z:", d.Mount)
	assert.Equal(t, cloudstorage.DefaultCacheMaxMB, d.CacheMaxMB)
	assert.Equal(t, cloudstorage.DefaultCacheMinFreeMB, d.CacheMinFreeMB)
	assert.Equal(t, cloudstorage.DefaultCacheAgeH, d.CacheAgeH)
	assert.Equal(t, cloudstorage.DefaultSaveAfterS, d.SaveAfterS)
	assert.Equal(t, cloudstorage.DefaultFreshS, d.FreshS)
	assert.True(t, d.AllUsers)
	assert.False(t, d.ReadOnly)
	assert.Equal(t, "Y:", a.drive("c2", map[string]any{"location_id": l.ID, "prefix": "y", "read_only": true}).Mount)
	assert.Equal(t, "X:", a.drive("c2", map[string]any{"location_id": l.ID, "prefix": "x", "mount": "x:", "all_users": false}).Mount)

	got := a.code(http.StatusConflict, "root", http.MethodPost, "/clients/c2/storage/drives",
		map[string]any{"location_id": l.ID, "prefix": "z2", "mount": "Z:"})
	assert.Contains(t, got, "mount_taken")
	// elsewhere a folder is required
	a.code(http.StatusBadRequest, "root", http.MethodPost, "/clients/c1/storage/drives", map[string]any{"location_id": l.ID})
	m := a.drive("c1", map[string]any{"location_id": l.ID, "mount": "/mnt/archive", "prefix": "shared", "cache_min_free_mb": 0})
	assert.Equal(t, "/mnt/archive", m.Mount)
	got = a.code(http.StatusConflict, "root", http.MethodPost, "/clients/c1/storage/drives",
		map[string]any{"location_id": l.ID, "prefix": "other", "mount": "/mnt/archive/"})
	assert.Contains(t, got, "mount_taken")
	assert.Equal(t, "shared/", m.Prefix)
	assert.Equal(t, 0, m.CacheMinFreeMB, "0 is no minimum, not the default")
	for name, bad := range map[string]map[string]any{
		"relative":  {"location_id": l.ID, "mount": "mnt/archive"},
		"cache":     {"location_id": l.ID, "mount": "/mnt/a", "cache_max_mb": 1},
		"save":      {"location_id": l.ID, "mount": "/mnt/a", "save_after_s": 100000},
		"no loc":    {"mount": "/mnt/a"},
		"bad lette": {"location_id": l.ID, "mount": "ZZ:"},
	} {
		a.code(http.StatusBadRequest, "root", http.MethodPost, "/clients/c1/storage/drives", bad)
		_ = name
	}

	// a PUT keeps the letter when none is given
	var put driveAnswer
	require.NoError(t, json.Unmarshal(a.ok(http.StatusOK, "root", http.MethodPut, "/clients/c2/storage/drives/"+d.ID,
		map[string]any{"location_id": l.ID, "prefix": "z", "read_only": true}), &put))
	assert.Equal(t, "Z:", put.Mount)
	assert.True(t, put.ReadOnly)

	a.code(http.StatusForbidden, "tunnels", http.MethodDelete, "/clients/c2/storage/drives/"+d.ID, nil)
	a.code(http.StatusNoContent, "root", http.MethodDelete, "/clients/c2/storage/drives/"+d.ID, nil)

	// the overview and the device view
	var all struct {
		Locations []map[string]any          `json:"locations"`
		Copies    []copyAnswer              `json:"copies"`
		Drives    []driveAnswer             `json:"drives"`
		Devices   []cloudstorage.DeviceView `json:"devices"`
	}
	require.NoError(t, json.Unmarshal(a.ok(http.StatusOK, "root", http.MethodGet, "/storage", nil), &all))
	assert.Len(t, all.Drives, 3)
	assert.Len(t, all.Locations, 1)
	require.Len(t, all.Devices, 2)
	assert.Equal(t, "c1", all.Devices[0].ClientID)
	assert.False(t, all.Devices[0].Supported)
	assert.Equal(t, cloudstorage.ReasonClientTooOld, all.Devices[0].Reason)

	// a user sees what is on the devices they can see
	a.users.groups["c2only"] = []string{"c2only"}
	win.AllowedUserGroups = append(win.AllowedUserGroups, "c2only")
	require.NoError(t, json.Unmarshal(a.ok(http.StatusOK, "c2only", http.MethodGet, "/storage", nil), &all))
	assert.Len(t, all.Drives, 2)
	assert.Len(t, all.Devices, 1)
	assert.Len(t, all.Locations, 1)
	require.NoError(t, json.Unmarshal(a.ok(http.StatusOK, "tunnels", http.MethodGet, "/storage", nil), &all))
	assert.Len(t, all.Drives, 3)

	var one struct {
		Device cloudstorage.DeviceView `json:"device"`
		Copies []copyAnswer            `json:"copies"`
		Drives []driveAnswer           `json:"drives"`
	}
	require.NoError(t, json.Unmarshal(a.ok(http.StatusOK, "tunnels", http.MethodGet, "/clients/c2/storage", nil), &one))
	assert.Equal(t, "c2", one.Device.ClientID)
	assert.Equal(t, []string{}, one.Device.Features)
	assert.Len(t, one.Drives, 2)
	assert.Empty(t, one.Copies)

	var actions []string
	for _, e := range a.storageAudit() {
		if e.Application == auditlog.ApplicationClientStorageDrive {
			actions = append(actions, e.Action)
		}
	}
	assert.Equal(t, []string{"create", "create", "create", "create", "update", "delete"}, actions)
}

// In one location, two items whose folders overlap may not both be there when one of them writes.
func TestStorageOverlapAPI(t *testing.T) {
	a := newStorageAPI(t)
	l := a.location(map[string]any{"name": "Archive", "bucket": "example-archive", "access": "device"})
	c := a.copy("c1", map[string]any{"location_id": l.ID, "source_path": `D:\Exports`})
	require.Equal(t, "name of c1/Exports/", c.Prefix)

	var refused struct {
		Errors []struct {
			Code string `json:"code"`
		} `json:"errors"`
		UsedBy []map[string]string `json:"used_by"`
	}
	conflict := func(method, path string, body map[string]any) {
		t.Helper()
		refused.Errors, refused.UsedBy = nil, nil
		require.NoError(t, json.Unmarshal([]byte(a.code(http.StatusConflict, "root", method, path, body)), &refused))
		require.Len(t, refused.Errors, 1)
		assert.Equal(t, "prefix_overlap", refused.Errors[0].Code)
		assert.Equal(t, []map[string]string{{"kind": "copy", "id": c.ID, "client_id": "c1", "client_name": "name of c1"}},
			refused.UsedBy)
	}
	conflict(http.MethodPost, "/clients/c2/storage/copies",
		map[string]any{"location_id": l.ID, "source_path": "/srv/exports", "prefix": "name of c1/Exports/sub", "direction": "download"})
	conflict(http.MethodPost, "/clients/c2/storage/drives",
		map[string]any{"location_id": l.ID, "mount": "/mnt/archive", "read_only": true})
	m := a.drive("c2", map[string]any{"location_id": l.ID, "mount": "/mnt/archive", "prefix": "elsewhere"})
	conflict(http.MethodPut, "/clients/c2/storage/drives/"+m.ID,
		map[string]any{"location_id": l.ID, "mount": "/mnt/archive", "prefix": "name of c1"})

	// default folders: " 2", " 3"… while the plain one overlaps
	assert.Equal(t, "name of c1/Exports 2/", a.copy("c1", map[string]any{"location_id": l.ID, "source_path": `E:\Exports`}).Prefix)
	assert.Equal(t, "name of c1/Exports 3/", a.copy("c1", map[string]any{"location_id": l.ID, "source_path": "/data/Exports",
		"direction": "both"}).Prefix)
	// only downloads: the same folder is fine
	d1 := a.copy("c3", map[string]any{"location_id": l.ID, "source_path": "/in", "direction": "download"})
	d2 := a.copy("c3", map[string]any{"location_id": l.ID, "source_path": "/srv/in", "direction": "download"})
	assert.Equal(t, "name of c3/in/", d1.Prefix)
	assert.Equal(t, d1.Prefix, d2.Prefix)

	// a PUT keeps skip and max_delete_pct when they are left out
	var put copyAnswer
	require.NoError(t, json.Unmarshal(a.ok(http.StatusOK, "root", http.MethodPut, "/clients/c1/storage/copies/"+c.ID,
		map[string]any{"location_id": l.ID, "source_path": `D:\Exports`, "skip": []string{"*.tmp"}, "max_delete_pct": 5}), &put))
	require.NoError(t, json.Unmarshal(a.ok(http.StatusOK, "root", http.MethodPut, "/clients/c1/storage/copies/"+c.ID,
		map[string]any{"location_id": l.ID, "source_path": `D:\Exports`, "interval_s": 600}), &put))
	assert.Equal(t, []string{"*.tmp"}, put.Skip)
	assert.Equal(t, 5, put.MaxDeletePct)
	assert.Equal(t, 600, put.IntervalS)
	require.NoError(t, json.Unmarshal(a.ok(http.StatusOK, "root", http.MethodPut, "/clients/c1/storage/copies/"+c.ID,
		map[string]any{"location_id": l.ID, "source_path": `D:\Exports`, "skip": []string{}, "max_delete_pct": 0}), &put))
	assert.Empty(t, put.Skip)
	assert.Equal(t, 0, put.MaxDeletePct)
}

func TestStorageCapability(t *testing.T) {
	a := newStorageAPI(t)
	got := a.code(http.StatusOK, "root", http.MethodGet, "/status", nil)
	assert.Contains(t, got, `"storage":true`)

	off := newCredentialsAPI(t)
	assert.Nil(t, off.al.storage)
	code, _ := off.do("root", http.MethodGet, "/storage", nil)
	assert.Equal(t, http.StatusNotFound, code)
	code, body := off.do("root", http.MethodGet, "/status", nil)
	require.Equal(t, http.StatusOK, code)
	assert.NotContains(t, body, `"storage"`)
}
