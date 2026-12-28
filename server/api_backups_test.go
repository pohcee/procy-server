package chserver

import (
	"encoding/json"
	"maps"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/server/api/jobs/schedule"
	"github.com/pohcee/procy-server/server/cloudstorage"
	"github.com/pohcee/procy-server/share/models"
	"github.com/pohcee/procy-server/share/query"
	"github.com/pohcee/procy-server/share/storage"
)

type backupAnswer struct {
	cloudstorage.Backup
	ClientName   string                  `json:"client_name"`
	LocationName string                  `json:"location_name"`
	State        string                  `json:"state"`
	Supported    bool                    `json:"supported"`
	ProfileName  string                  `json:"profile_name"`
	LastRun      *cloudstorage.BackupRun `json:"last_run"`
	Schedules    []struct {
		ID, Name string
	} `json:"schedules"`
}

func (a *storageTestAPI) backup(status int, user, method, path string, in any) backupAnswer {
	a.t.Helper()
	var b backupAnswer
	require.NoError(a.t, json.Unmarshal(a.ok(status, user, method, path, in), &b))
	return b
}

func TestBackupsAPI(t *testing.T) {
	a := newStorageAPI(t)
	key := testServiceAccountKey(t, "copier@example-project.iam.gserviceaccount.com")
	plain := a.location(map[string]any{"name": "Archive", "bucket": "example-archive", "access": "key", "key": key})
	vault := a.location(map[string]any{"name": "Vault", "bucket": "example-vault", "access": "key", "key": key, "add_only": true})
	assert.True(t, vault.AddOnly)
	assert.Contains(t, a.code(http.StatusBadRequest, "root", http.MethodPost, "/storage/locations",
		map[string]any{"name": "D", "bucket": "example-d", "access": "device", "add_only": true}), "add_only")
	assert.Contains(t, a.code(http.StatusBadRequest, "root", http.MethodPost, "/storage/locations",
		map[string]any{"name": "P", "bucket": "example-p", "access": "procy"}), "procy_unavailable")

	// what an add-only location takes
	assert.Contains(t, a.code(http.StatusBadRequest, "root", http.MethodPost, "/clients/c1/storage/copies",
		map[string]any{"location_id": vault.ID, "source_path": "/srv/a", "deletions": "mirror"}), `"add_only"`)
	a.copy("c1", map[string]any{"location_id": vault.ID, "source_path": "/srv/keep", "prefix": "keep/"})

	// a backup: defaults, an add-only location only
	assert.Contains(t, a.code(http.StatusBadRequest, "root", http.MethodPost, "/backups",
		map[string]any{"name": "Nightly", "client_id": "c1", "location_id": plain.ID, "source_path": `D:\Backups`}), `"add_only"`)
	assert.Contains(t, a.code(http.StatusBadRequest, "root", http.MethodPost, "/backups",
		map[string]any{"name": "Nightly", "client_id": "c1", "location_id": vault.ID, "source_path": `D:\Backups`,
			"keep_weekly": 0, "keep_latest": 0}), "keep_weekly and keep_latest")
	b := a.backup(http.StatusCreated, "root", http.MethodPost, "/backups",
		map[string]any{"name": "Nightly", "client_id": "c1", "location_id": vault.ID, "source_path": `D:\Backups`})
	assert.Equal(t, "name of c1/Nightly/", b.Prefix)
	assert.Equal(t, "*", b.Pattern)
	assert.Equal(t, 600, b.SettleS)
	assert.Equal(t, 4, b.KeepWeekly)
	assert.Equal(t, 0, b.KeepLatest)
	assert.Equal(t, 192, b.AlertAfterH)
	assert.Equal(t, "unsupported", b.State, "the device's client takes no backups")
	assert.Equal(t, "Vault", b.LocationName)
	assert.Equal(t, "name of c1", b.ClientName)

	// a PUT keeps what it leaves out; the device can't change
	b = a.backup(http.StatusOK, "root", http.MethodPut, "/backups/"+b.ID, map[string]any{"keep_latest": 6, "keep_weekly": 0})
	assert.Equal(t, 6, b.KeepLatest)
	assert.Equal(t, 0, b.KeepWeekly)
	assert.Equal(t, `D:\Backups`, b.SourcePath)
	assert.Equal(t, "name of c1/Nightly/", b.Prefix)
	a.code(http.StatusBadRequest, "root", http.MethodPut, "/backups/"+b.ID, map[string]any{"client_id": "c2"})

	// who may
	a.code(http.StatusOK, "vault", http.MethodGet, "/backups/"+b.ID, nil)
	a.code(http.StatusForbidden, "vault", http.MethodPut, "/backups/"+b.ID, map[string]any{"name": "x"})
	priv := a.backup(http.StatusCreated, "root", http.MethodPost, "/backups",
		map[string]any{"name": "Nightly", "client_id": "private", "location_id": vault.ID, "source_path": "/backups"})
	a.code(http.StatusNotFound, "vault", http.MethodGet, "/backups/"+priv.ID, nil)
	var list []backupAnswer
	require.NoError(t, json.Unmarshal(a.ok(http.StatusOK, "vault", http.MethodGet, "/backups", nil), &list))
	require.Len(t, list, 1)

	// add-only stays while a backup uses it
	got := a.code(http.StatusConflict, "root", http.MethodPut, "/storage/locations/"+vault.ID,
		map[string]any{"name": "Vault", "bucket": "example-vault", "access": "key", "add_only": false})
	assert.Contains(t, got, "backups use this storage location")
	assert.Contains(t, got, `"kind":"backup"`)

	// run now needs a client that takes backups
	a.code(http.StatusConflict, "root", http.MethodPost, "/backups/"+b.ID+"/run", nil)
	c1, err := a.al.clientService.GetByID(storageTestCtx(), "c1")
	require.NoError(t, err)
	c1.StorageVersion = storage.VersionBackup
	b = a.backup(http.StatusOK, "root", http.MethodPost, "/backups/"+b.ID+"/run", nil)
	require.NotNil(t, b.LastRun)
	assert.Equal(t, cloudstorage.RunRequested, b.LastRun.State)
	assert.Contains(t, a.code(http.StatusConflict, "root", http.MethodPost, "/backups/"+b.ID+"/run", nil), "backup_running")
	assert.Contains(t, a.code(http.StatusConflict, "root", http.MethodPost, "/backups/"+b.ID+"/accept", nil), "nothing_to_accept")
	b = a.backup(http.StatusOK, "root", http.MethodPost, "/backups/"+b.ID+"/pause", nil)
	assert.True(t, b.Paused)
	assert.Equal(t, "paused", b.State)
	require.NotNil(t, b.LastRun)
	assert.Equal(t, cloudstorage.RunFailed, b.LastRun.State, "pausing ends the run")
	assert.Contains(t, a.code(http.StatusConflict, "root", http.MethodPost, "/backups/"+b.ID+"/run", nil), "backup_paused")
	a.backup(http.StatusOK, "root", http.MethodPost, "/backups/"+priv.ID+"/pause", nil)
	b = a.backup(http.StatusOK, "root", http.MethodPost, "/backups/"+priv.ID+"/resume", nil)
	assert.NotNil(t, b.ResumedAt)
	var runs []cloudstorage.BackupRun
	require.NoError(t, json.Unmarshal(a.ok(http.StatusOK, "root", http.MethodGet, "/backups/"+priv.ID+"/runs", nil), &runs))
	assert.Empty(t, runs)

	// a schedule runs it: only administrators make one, and the backup can't be deleted meanwhile
	a.code(http.StatusForbidden, "vault", http.MethodPost, "/schedules",
		map[string]any{"name": "Nightly backups", "schedule": "CRON_TZ=America/Chicago 30 4 * * 2,4,6", "type": "backup", "backup_id": b.ID})
	a.code(http.StatusBadRequest, "root", http.MethodPost, "/schedules",
		map[string]any{"name": "Bad zone", "schedule": "CRON_TZ=America/Chicag 30 4 * * 2,4,6", "type": "backup", "backup_id": b.ID})
	a.code(http.StatusBadRequest, "root", http.MethodPost, "/schedules",
		map[string]any{"name": "No backup", "schedule": "30 4 * * *", "type": "backup", "backup_id": "nope"})
	var sch schedule.Schedule
	require.NoError(t, json.Unmarshal(a.ok(http.StatusCreated, "root", http.MethodPost, "/schedules",
		map[string]any{"name": "Nightly backups", "schedule": "CRON_TZ=America/Chicago 30 4 * * 2,4,6", "type": "backup",
			"backup_id": priv.ID, "client_ids": []string{"c2"}, "command": "date"}), &sch))
	assert.Equal(t, priv.ID, sch.BackupID)
	assert.Empty(t, sch.ClientIDs, "not kept")
	assert.Empty(t, sch.Command)
	got = a.code(http.StatusConflict, "root", http.MethodDelete, "/backups/"+priv.ID, nil)
	assert.Contains(t, got, "backup_scheduled")
	assert.Contains(t, got, "Nightly backups")
	a.code(http.StatusForbidden, "vault", http.MethodDelete, "/schedules/"+sch.ID, nil)

	// the schedule's run: a multi-job with the device's job, running until the run ends
	priv0, err := a.al.clientService.GetByID(storageTestCtx(), "private")
	require.NoError(t, err)
	priv0.StorageVersion = storage.VersionBackup
	full, err := a.al.scheduleManager.Get(storageTestCtx(), sch.ID)
	require.NoError(t, err)
	require.NoError(t, backupSchedules{al: a.al}.Run(storageTestCtx(), full))
	jobs, err := a.repos.Jobs.List(storageTestCtx(), &query.ListOptions{})
	require.NoError(t, err)
	require.Len(t, jobs, 1)
	assert.Equal(t, models.JobStatusRunning, jobs[0].Status)
	run, err := a.al.storage.backups.ListRuns(storageTestCtx(), priv.ID, 1)
	require.NoError(t, err)
	require.Len(t, run, 1)
	assert.Equal(t, jobs[0].JID, run[0].JobJID)
	// the next run while it goes: skipped, said in its job
	require.NoError(t, backupSchedules{al: a.al}.Run(storageTestCtx(), full))
	jobs, err = a.repos.Jobs.List(storageTestCtx(), &query.ListOptions{})
	require.NoError(t, err)
	require.Len(t, jobs, 2)
	skipped := 0
	for _, j := range jobs {
		if j.Status == models.JobStatusSuccessful && j.Result != nil && j.Result.Summary == "skipped: a run of the backup is still going" {
			skipped++
		}
	}
	assert.Equal(t, 1, skipped)
	// a run open longer than alert_after_h makes the skipped job fail
	st, summary := skippedRun(storageTestCtx(), a.al.storage.backups, &priv.Backup, run[0].RequestedAt.Add(time.Duration(priv.AlertAfterH)*time.Hour+time.Minute))
	assert.Equal(t, models.JobStatusFailed, st)
	assert.Contains(t, summary, "is still going after more than")
	st, _ = skippedRun(storageTestCtx(), a.al.storage.backups, &priv.Backup, run[0].RequestedAt.Add(time.Hour))
	assert.Equal(t, models.JobStatusSuccessful, st)
	// the run ends: its job says how
	r := run[0]
	r.State, r.Message = cloudstorage.RunFailed, "no set found"
	require.NoError(t, backupHooks{al: a.al}.RunEnded(storageTestCtx(), &priv.Backup, &r))
	require.NoError(t, backupHooks{al: a.al}.RunEnded(storageTestCtx(), &priv.Backup, &r), "told once")
	j, err := a.repos.Jobs.GetByJID(storageTestCtx(), "private", r.JobJID)
	require.NoError(t, err)
	assert.Equal(t, models.JobStatusFailed, j.Status)
	assert.Equal(t, "no set found", j.Error)

	a.code(http.StatusNoContent, "root", http.MethodDelete, "/schedules/"+sch.ID, nil)
	a.code(http.StatusNoContent, "root", http.MethodDelete, "/backups/"+priv.ID, nil)
	a.code(http.StatusNotFound, "root", http.MethodGet, "/backups/"+priv.ID, nil)

	apps := map[string]int{}
	for _, e := range a.storageAudit() {
		apps[e.Application+" "+e.Action]++
	}
	assert.Equal(t, 2, apps["storage.backup create"])
	assert.Equal(t, 1, apps["storage.backup run"])
	assert.Equal(t, 1, apps["storage.backup delete"])

	status := a.code(http.StatusOK, "root", http.MethodGet, "/status", nil)
	assert.Contains(t, status, `"backups":true`)
	assert.NotContains(t, status, "storage_procy_account")
}

func TestDeviceProfileBackupsAPI(t *testing.T) {
	a := newStorageAPI(t)
	p := &profilesTestAPI{a.credentialsAPI}
	key := testServiceAccountKey(t, "copier@example-project.iam.gserviceaccount.com")
	plain := a.location(map[string]any{"name": "Archive", "bucket": "example-archive", "access": "key", "key": key})
	vault := a.location(map[string]any{"name": "Vault", "bucket": "example-vault", "access": "key", "key": key, "add_only": true})
	entry := map[string]any{"id": "mine", "name": "Nightly", "location_id": vault.ID, "source_path": "/srv/backups",
		"prefix": "{device}/nightly", "keep_latest": 6, "keep_weekly": 0}
	in := map[string]any{"name": "Offices", "client_ids": []string{"c1", "c2"},
		"storage": map[string]any{"copies": []any{}, "drives": []any{}, "backups": []any{entry}}}
	v := p.create(in)
	require.Len(t, v.Storage.Backups, 1)
	entryID := v.Storage.Backups[0].ID
	assert.NotEqual(t, "mine", entryID)
	require.NoError(t, a.al.deviceProfiles.SyncStorage(storageTestCtx()))

	var list []backupAnswer
	require.NoError(t, json.Unmarshal(a.ok(http.StatusOK, "root", http.MethodGet, "/backups?client_id=c1", nil), &list))
	require.Len(t, list, 1)
	b := list[0]
	assert.Equal(t, []any{"name of c1/nightly/", "Offices", 6, 0}, []any{b.Prefix, b.ProfileName, b.KeepLatest, b.KeepWeekly})
	assert.Contains(t, a.code(http.StatusConflict, "root", http.MethodPut, "/backups/"+b.ID, map[string]any{"name": "x"}),
		"managed_by_profile")

	// a website before backups keeps them
	a.ok(http.StatusOK, "root", http.MethodPut, "/device-profiles/"+v.ID, map[string]any{"name": "Offices", "client_ids": []string{"c1", "c2"},
		"storage": map[string]any{"copies": []any{}, "drives": []any{}}})
	var got deviceProfileView
	p.get("root", "/device-profiles/"+v.ID, &got)
	require.Len(t, got.Storage.Backups, 1)
	assert.Equal(t, entryID, got.Storage.Backups[0].ID)

	// a schedule may run the entry; the profile's backups are made for each device
	sched := map[string]any{"name": "Nights", "type": "backup", "schedule": "CRON_TZ=America/Chicago 30 4 * * 2,4,6",
		"profile_backup_id": entryID}
	var created schedule.Schedule
	require.NoError(t, json.Unmarshal(a.ok(http.StatusCreated, "root", http.MethodPost, "/schedules", sched), &created))
	schedID := created.ID
	sched["profile_backup_id"] = "gone"
	a.code(http.StatusBadRequest, "root", http.MethodPost, "/schedules", sched)

	bad := maps.Clone(entry)
	bad["location_id"] = plain.ID
	in["storage"] = map[string]any{"copies": []any{}, "drives": []any{}, "backups": []any{bad}}
	a.code(http.StatusBadRequest, "root", http.MethodPut, "/device-profiles/"+v.ID, in)

	in["storage"] = map[string]any{"copies": []any{}, "drives": []any{}, "backups": []any{}}
	assert.Contains(t, a.code(http.StatusConflict, "root", http.MethodPut, "/device-profiles/"+v.ID, in), "backup_scheduled")
	assert.Contains(t, a.code(http.StatusConflict, "root", http.MethodDelete, "/device-profiles/"+v.ID, nil), "backup_scheduled")
	a.ok(http.StatusNoContent, "root", http.MethodDelete, "/schedules/"+schedID, nil)
	a.ok(http.StatusOK, "root", http.MethodPut, "/device-profiles/"+v.ID, in)
	require.NoError(t, a.al.deviceProfiles.SyncStorage(storageTestCtx()))
	require.NoError(t, json.Unmarshal(a.ok(http.StatusOK, "root", http.MethodGet, "/backups", nil), &list))
	assert.Empty(t, list)

	n := map[string]int{}
	for _, e := range a.storageAudit() {
		n[e.Application+" "+e.Action]++
	}
	assert.Equal(t, []int{2, 2}, []int{n["storage.backup create"], n["storage.backup delete"]}, "%v", n)
}

func TestBackupPage(t *testing.T) {
	assert.Equal(t, "https://procy.example/backups/view?id=b9d2", backupPage("https://procy.example/", "b9d2"))
	assert.Equal(t, "https://procy.example/backups/view?id=a%2Fb+c", backupPage("https://procy.example", "a/b c"))
	assert.Empty(t, backupPage("", "b9d2"))
}
