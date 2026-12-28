package deviceprofiles_test

import (
	"context"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	migration "github.com/pohcee/procy-server/db/migration/clients"
	"github.com/pohcee/procy-server/db/sqlite"
	"github.com/pohcee/procy-server/server/cgroups"
	"github.com/pohcee/procy-server/server/clients"
	"github.com/pohcee/procy-server/server/cloudstorage"
	cloudtest "github.com/pohcee/procy-server/server/cloudstorage/storetest"
	"github.com/pohcee/procy-server/server/cluster"
	"github.com/pohcee/procy-server/server/deviceprofiles"
	"github.com/pohcee/procy-server/server/deviceprofiles/storetest"
	"github.com/pohcee/procy-server/server/repotest"
	"github.com/pohcee/procy-server/share/devicesettings"
)

// offices has the devices s1 to s3 (linux) and w1, w2 (windows) and the storage locations "Archive" and "Vault"
// (add-only).
type offices struct {
	*world
	store    cloudstorage.Store
	backups  cloudstorage.BackupStore
	location string
	vault    string
	sharedOn bool
	inTheWay string // a folder of a location that something else uses
	mu       sync.Mutex
	done     []string
	told     map[string]int
}

func newOffices(t *testing.T, c cluster.Coordinator) *offices {
	t.Helper()
	db, err := sqlite.New(filepath.Join(t.TempDir(), "clients.db"), migration.FS, sqlite.DataSourceOptions{WALEnabled: true, MaxOpenConnections: 10})
	require.NoError(t, err)
	t.Cleanup(func() { db.Close() })
	profiles := deviceprofiles.NewSQLiteStore(db, quiet)
	w := &world{t: t, ctx: repotest.Ctx(repotest.TenantA), sent: map[string][]devicesettings.Put{}, devices: map[string]deviceprofiles.Device{},
		Repos: storetest.Repos{Clients: clients.NewSQLiteStore(db, nil), Profiles: profiles}}
	store := cloudstorage.NewSQLiteStore(db, quiet)
	s := &offices{world: w, store: store, backups: store.Backups(), told: map[string]int{}}
	for _, id := range []string{"s1", "s2", "s3", "w1", "w2"} {
		os := "windows"
		if strings.HasPrefix(id, "s") {
			os = "linux"
		}
		w.devices[id] = deviceprofiles.Device{ID: id, Name: "site " + id, Connected: true, Subject: cgroups.Subject{ClientID: id, OSKernel: os}}
		require.NoError(t, w.Clients.Save(w.ctx, repotest.StoreClient(id, nil)))
	}
	l := cloudtest.NewLocation("Archive", "example-archive")
	require.NoError(t, s.store.InsertLocation(w.ctx, l))
	s.location = l.ID
	v := cloudtest.NewAddOnly("Vault", "example-vault")
	require.NoError(t, s.store.InsertLocation(w.ctx, v))
	s.vault = v.ID
	note := func(what string, v any) {
		s.mu.Lock()
		defer s.mu.Unlock()
		switch v := v.(type) {
		case *cloudstorage.Copy:
			s.done = append(s.done, what+" copy "+v.ClientID)
		case *cloudstorage.Drive:
			s.done = append(s.done, what+" drive "+v.ClientID)
		case *cloudstorage.Backup:
			s.done = append(s.done, what+" backup "+v.ClientID)
		}
	}
	life, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	w.s, err = deviceprofiles.NewService(life, deviceprofiles.Options{Store: profiles, Devices: w, Groups: w, Pusher: w, Log: quiet, Cluster: c,
		Storage: &deviceprofiles.StorageItems{Store: s.store, Backups: s.backups,
			SharedOn: func(context.Context) (bool, error) { return s.sharedOn, nil },
			Check: func(_ context.Context, _ string, p cloudstorage.Placement) error {
				if s.inTheWay != "" && cloudstorage.PrefixesOverlap(p.Prefix, s.inTheWay) {
					return &cloudstorage.PrefixOverlapError{}
				}
				return nil
			},
			Changed: func(_ context.Context, id string) {
				s.mu.Lock()
				defer s.mu.Unlock()
				s.told[id]++
			},
			Audit: func(_ context.Context, before, after any) {
				switch {
				case before == nil:
					note("create", after)
				case after == nil:
					note("delete", before)
				default:
					note("update", after)
				}
			}}})
	require.NoError(t, err)
	return s
}

func (s *offices) profile(targets []string, st deviceprofiles.Storage) *deviceprofiles.Profile {
	s.t.Helper()
	p := storetest.NewProfile("Offices "+strings.Join(targets, " "), nil, targets)
	p.Storage = st
	require.NoError(s.t, s.Profiles.Insert(s.ctx, p))
	return p
}

func (s *offices) sync() []string {
	s.t.Helper()
	s.mu.Lock()
	s.done, s.told = nil, map[string]int{}
	s.mu.Unlock()
	require.NoError(s.t, s.s.SyncStorage(s.ctx))
	s.mu.Lock() // what is done by itself may still be at it
	defer s.mu.Unlock()
	slices.Sort(s.done)
	return slices.Clone(s.done)
}

func (s *offices) update(p *deviceprofiles.Profile) []string {
	s.t.Helper()
	_, err := s.Profiles.Update(s.ctx, p)
	require.NoError(s.t, err)
	return s.sync()
}

func (s *offices) copies() map[string]cloudstorage.Copy {
	s.t.Helper()
	list, err := s.store.ListCopies(s.ctx, "")
	require.NoError(s.t, err)
	out := map[string]cloudstorage.Copy{}
	for _, c := range list {
		out[c.ClientID] = c
	}
	return out
}

func (s *offices) mounts() map[string]string {
	s.t.Helper()
	list, err := s.store.ListDrives(s.ctx, "")
	require.NoError(s.t, err)
	out := map[string]string{}
	for _, d := range list {
		out[d.ClientID] = strings.TrimSpace(out[d.ClientID] + " " + d.Mount)
	}
	return out
}

func (s *offices) problems(p *deviceprofiles.Profile) map[string]string {
	s.t.Helper()
	all, err := s.s.StorageDevices(s.ctx)
	require.NoError(s.t, err)
	out := map[string]string{}
	for _, d := range all[p.ID] {
		out[d.ClientID] = d.Problem
	}
	return out
}

func (s *offices) exports() deviceprofiles.StorageCopy {
	return deviceprofiles.StorageCopy{LocationID: s.location, SourcePath: "/srv/exports", Prefix: "{device}/exports"}
}

func copiesOf(c ...deviceprofiles.StorageCopy) deviceprofiles.Storage {
	return deviceprofiles.Storage{Copies: c}
}

func drivesOf(d ...deviceprofiles.StorageDrive) deviceprofiles.Storage {
	return deviceprofiles.Storage{Drives: d}
}

func TestCopiesOfAProfile(t *testing.T) {
	s := newOffices(t, nil)
	s.rename("s2", "site s1") // two devices of one name
	p := s.profile([]string{"s1", "s2", "w1"}, copiesOf(s.exports()))
	assert.Equal(t, map[string]string{"s1": "pending", "s2": "pending", "w1": "wrong_system"}, s.problems(p))
	assert.Equal(t, []string{"create copy s1", "create copy s2"}, s.sync())
	assert.Equal(t, map[string]int{"s1": 1, "s2": 1}, s.told)
	assert.Equal(t, map[string]string{"s1": "", "s2": "", "w1": "wrong_system"}, s.problems(p))
	c := s.copies()
	assert.Equal(t, "site s1/exports/", c["s1"].Prefix)
	assert.Equal(t, "site s1 2/exports/", c["s2"].Prefix)
	assert.Equal(t, "root", c["s1"].CreatedBy)
	assert.Empty(t, s.sync())

	// what people do with one stays; a device keeps its folder under a new name
	paused, now := c["s1"], time.Now().UTC()
	paused.Paused, paused.RunRequestedAt, paused.UpdatedAt = true, &now, now
	_, err := s.store.UpdateCopy(s.ctx, &paused)
	require.NoError(t, err)
	s.rename("s1", "renamed")
	assert.Empty(t, s.sync())
	p.Storage.Copies[0].IntervalS, p.Storage.Copies[0].Prefix = 900, "offices/{device}/"
	assert.Equal(t, []string{"update copy s1", "update copy s2"}, s.update(p))
	got := s.copies()["s1"]
	assert.Equal(t, []any{paused.ID, true, 900, "offices/site s1/", now, paused.CreatedAt},
		[]any{got.ID, got.Paused, got.IntervalS, got.Prefix, *got.RunRequestedAt, got.CreatedAt})

	// another copy, by hand, in a new device's folder
	hand := cloudtest.InFolder(cloudtest.NewCopy("w2", s.location), "offices/site s3/")
	require.NoError(t, s.store.InsertCopy(s.ctx, hand))
	p.ClientIDs = append(p.ClientIDs, "s3")
	assert.Equal(t, []string{"create copy s3"}, s.update(p))
	assert.Equal(t, "offices/site s3 2/", s.copies()["s3"].Prefix)

	p.ClientIDs = []string{"s2"}
	assert.Equal(t, []string{"delete copy s1", "delete copy s3"}, s.update(p))
	_, err = s.Profiles.Delete(s.ctx, p.ID)
	require.NoError(t, err)
	assert.Equal(t, []string{"delete copy s2"}, s.sync())
	assert.Len(t, s.copies(), 1, "the one by hand")
}

func (s *offices) rename(id, name string) {
	s.set(id, func(d *deviceprofiles.Device) { d.Name = name })
}

// The files of a device that left stay in its folder: no other device gets it, but itself when it comes back.
func TestFoldersOfAProfileStayTheirDevices(t *testing.T) {
	s := newOffices(t, nil)
	s.rename("s2", "SITE S1")
	p := s.profile([]string{"s1"}, copiesOf(s.exports()))
	s.sync()
	p.ClientIDs = []string{"s2"}
	assert.Equal(t, []string{"create copy s2", "delete copy s1"}, s.update(p))
	assert.Equal(t, "SITE S1 2/exports/", s.copies()["s2"].Prefix)
	s.rename("s1", "renamed")
	p.ClientIDs = []string{"s1", "s2"}
	assert.Equal(t, []string{"create copy s1"}, s.update(p))
	assert.Equal(t, "site s1/exports/", s.copies()["s1"].Prefix)

	// a copy to a device doesn't read another device's folder, and gives it none
	s.rename("s3", "site s1")
	down := s.exports()
	down.Direction, down.Prefix = "download", "{device}/exports"
	q := s.profile([]string{"s3"}, copiesOf(down))
	assert.Empty(t, s.sync())
	assert.Equal(t, map[string]string{"s3": "folder_used"}, s.problems(q))
	s.rename("s3", "forms")
	assert.Equal(t, []string{"create copy s3"}, s.sync())
	folders, err := s.store.ListFolders(s.ctx)
	require.NoError(t, err)
	assert.Len(t, folders, 2)
}

// A copy and a drive with one id are two entries.
func TestCopyAndDriveOfOneID(t *testing.T) {
	s := newOffices(t, nil)
	c := s.exports()
	c.ID = "b0a7c5de-0000-4000-8000-000000000001"
	d := deviceprofiles.StorageDrive{ID: c.ID, LocationID: s.location, Prefix: "forms", ReadOnly: true}
	p := s.profile([]string{"w1"}, copiesOf(c))
	p.Storage.Copies[0].SourcePath = `D:\Exports`
	assert.Equal(t, []string{"create copy w1"}, s.update(p))
	p.Storage = drivesOf(d)
	assert.Equal(t, []string{"create drive w1", "delete copy w1"}, s.update(p))
	assert.Empty(t, s.copies())
}

// Copies to the devices share a folder, unless one writes there.
func TestDownloadsOfAProfile(t *testing.T) {
	s := newOffices(t, nil)
	c := deviceprofiles.StorageCopy{LocationID: s.location, SourcePath: "/srv/forms", Prefix: "forms", Direction: "download"}
	p := s.profile([]string{"s1", "s2"}, copiesOf(c))
	assert.Len(t, s.sync(), 2)
	assert.Equal(t, "forms/", s.copies()["s2"].Prefix)
	assert.Empty(t, s.sync())

	hand := cloudtest.InFolder(cloudtest.NewCopy("w2", s.location), "other/")
	require.NoError(t, s.store.InsertCopy(s.ctx, hand))
	p.Storage.Copies[0].Prefix = "other"
	assert.Empty(t, s.update(p))
	assert.Equal(t, "folder_used", s.problems(p)["s1"])
	assert.Equal(t, "forms/", s.copies()["s1"].Prefix, "stays")

	s.inTheWay = "third/"
	p.Storage.Copies[0].Prefix = "third/x"
	assert.Empty(t, s.update(p))
	assert.Equal(t, "folder_used", s.problems(p)["s1"])
}

func TestDrivesOfAProfile(t *testing.T) {
	s := newOffices(t, nil)
	require.NoError(t, s.store.InsertDrive(s.ctx, cloudtest.DriveInFolder(cloudtest.NewDrive("w1", s.location, "Z:"), "own/")))
	any1 := deviceprofiles.StorageDrive{LocationID: s.location, Prefix: "forms", ReadOnly: true}
	fixed := deviceprofiles.StorageDrive{LocationID: s.location, Prefix: "{device}", Mount: "y:"}
	p := s.profile([]string{"w1", "w2", "s1"}, drivesOf(any1, fixed))
	assert.Len(t, s.sync(), 4)
	assert.Equal(t, map[string]string{"w1": "X: Y: Z:", "w2": "Y: Z:"}, s.mounts(), "the one with a letter first")
	assert.Equal(t, "no_letter", s.problems(p)["s1"])
	assert.Empty(t, s.sync(), "letters stay")

	q := s.profile([]string{"w2", "s1"}, drivesOf(deviceprofiles.StorageDrive{LocationID: s.location, Prefix: "forms", ReadOnly: true, Mount: "Y:"}))
	assert.Empty(t, s.sync())
	assert.Equal(t, map[string]string{"w2": "mount_taken", "s1": "wrong_system"}, s.problems(q))
	r := s.profile([]string{"s2"}, drivesOf(any1))
	assert.Empty(t, s.sync())
	assert.Equal(t, "no_letter", s.problems(r)["s2"])
}

func TestStorageLocationOfAProfile(t *testing.T) {
	s := newOffices(t, nil)
	c := s.exports()
	c.LocationID = cloudstorage.SharedID
	p := s.profile([]string{"s1"}, copiesOf(c))
	assert.Empty(t, s.sync())
	assert.Equal(t, "no_location", s.problems(p)["s1"], "shared storage is off")
	s.sharedOn = true
	assert.Equal(t, []string{"create copy s1"}, s.sync())
	before := s.copies()["s1"]
	p.Storage.Copies[0].LocationID = s.location
	assert.Equal(t, []string{"update copy s1"}, s.update(p))
	after := s.copies()["s1"]
	assert.Equal(t, []string{before.ID, s.location, before.Prefix}, []string{after.ID, after.LocationID, after.Prefix})
	p.Storage.Copies[0].LocationID = "gone"
	assert.Empty(t, s.update(p))
	assert.Equal(t, "no_location", s.problems(p)["s1"])
}

func TestStorageConcurrently(t *testing.T) {
	s := newOffices(t, nil)
	s.profile([]string{"s1", "s2", "s3"}, copiesOf(s.exports()))
	s.done = nil
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() { assert.NoError(t, s.s.SyncStorage(s.ctx)) })
	}
	wg.Wait()
	assert.Len(t, s.copies(), 3)
	assert.Len(t, s.done, 3)
}

// In a cluster one that was just made isn't taken away because of what this process knows of its device; and it comes
// and goes by itself.
func TestStorageOfADeviceThatChangedElsewhere(t *testing.T) {
	s := newOffices(t, clustered{})
	p := storetest.NewProfile("Linux", []string{"linux"}, nil)
	p.Storage = copiesOf(s.exports())
	require.NoError(t, s.Profiles.Insert(s.ctx, p))
	s.s.Changed(repotest.TenantA, "")
	require.Eventually(t, func() bool { return len(s.copies()) == 3 }, 10*time.Second, 50*time.Millisecond)
	s.set("s1", func(d *deviceprofiles.Device) { d.Subject.OSKernel = "windows" })
	assert.Empty(t, s.sync())
	assert.Len(t, s.copies(), 3)
	require.Eventually(t, func() bool { return len(s.copies()) == 2 }, 20*time.Second, 100*time.Millisecond)
}

func TestValidateStorage(t *testing.T) {
	copyOf := func(change func(c *deviceprofiles.StorageCopy)) deviceprofiles.Storage {
		c := deviceprofiles.StorageCopy{LocationID: "l", SourcePath: `D:\Exports`, Prefix: "{device}"}
		change(&c)
		return copiesOf(c)
	}
	for want, st := range map[string]deviceprofiles.Storage{
		"copies[0]: location_id":             copyOf(func(c *deviceprofiles.StorageCopy) { c.LocationID = "" }),
		"copies[0]: source_path":             copyOf(func(c *deviceprofiles.StorageCopy) { c.SourcePath = "Exports" }),
		"copies[0]: prefix: {device} must":   copyOf(func(c *deviceprofiles.StorageCopy) { c.Prefix = "all" }),
		"copies[0]: prefix: {device} once":   copyOf(func(c *deviceprofiles.StorageCopy) { c.Prefix = "x-{device}" }),
		"copies[0]: prefix: {device} once, ": copyOf(func(c *deviceprofiles.StorageCopy) { c.Prefix = "{device}/{device}" }),
		"copies[0]: prefix: at most":         copyOf(func(c *deviceprofiles.StorageCopy) { c.Prefix += "/" + strings.Repeat("x", 200) }),
		"copies[0]: interval_s":              copyOf(func(c *deviceprofiles.StorageCopy) { c.IntervalS = 1 }),
		"copies[0]: id":                      copyOf(func(c *deviceprofiles.StorageCopy) { c.ID = "x" }),
		"drives[0]: mount":                   drivesOf(deviceprofiles.StorageDrive{LocationID: "l", Mount: "x", ReadOnly: true}),
		"drives[0]: prefix: {device}":        drivesOf(deviceprofiles.StorageDrive{LocationID: "l", Prefix: "x"}),
		"at most 20 copies":                  copiesOf(make([]deviceprofiles.StorageCopy, 21)...),
	} {
		p := storetest.NewProfile("x", nil, nil)
		p.Storage = st
		assert.ErrorContains(t, p.Validate(), want)
	}
}

func (s *offices) backupsOf() map[string]cloudstorage.Backup {
	s.t.Helper()
	list, err := s.backups.ListBackups(s.ctx, "")
	require.NoError(s.t, err)
	out := map[string]cloudstorage.Backup{}
	for _, b := range list {
		out[b.ClientID] = b
	}
	return out
}

func (s *offices) nightly() deviceprofiles.StorageBackup {
	return deviceprofiles.StorageBackup{Name: "Nightly", LocationID: s.vault, Prefix: "{device}/Nightly", SourcePath: "/srv/backups"}
}

func backupsOf(b ...deviceprofiles.StorageBackup) deviceprofiles.Storage {
	return deviceprofiles.Storage{Backups: b}
}

func TestBackupsOfAProfile(t *testing.T) {
	s := newOffices(t, nil)
	p := s.profile([]string{"s1", "s2", "w1"}, backupsOf(s.nightly()))
	require.Len(t, p.Storage.Backups, 1)
	entry := p.Storage.Backups[0]
	assert.Equal(t, []any{"*", 600, 4, 0, 192, []string{}}, []any{entry.Pattern, entry.SettleS, *entry.KeepWeekly, *entry.KeepLatest,
		*entry.AlertAfterH, *entry.Skip}, "the defaults")
	assert.Equal(t, map[string]string{"s1": "pending", "s2": "pending", "w1": "wrong_system"}, s.problems(p))
	assert.Equal(t, []string{"create backup s1", "create backup s2"}, s.sync())
	assert.Equal(t, map[string]int{"s1": 1, "s2": 1}, s.told)
	all, err := s.s.StorageDevices(s.ctx)
	require.NoError(t, err)
	for _, d := range all[p.ID] {
		assert.Equal(t, cloudstorage.KindBackup, d.Kind)
	}
	b := s.backupsOf()
	assert.Equal(t, []any{"site s1/Nightly/", "Nightly", p.ID, entry.ID, "site s1", 4, 192, "root"},
		[]any{b["s1"].Prefix, b["s1"].Name, b["s1"].ProfileID, b["s1"].ProfileItemID, b["s1"].ProfileFolder, b["s1"].KeepWeekly,
			b["s1"].AlertAfterH, b["s1"].CreatedBy})
	assert.Equal(t, "site s2/Nightly/", b["s2"].Prefix)
	assert.Empty(t, s.sync())

	// a change of the entry changes the settings; its device, pause and runs stay
	require.NoError(t, s.backups.RequestRun(s.ctx, &cloudstorage.BackupRun{BackupID: b["s1"].ID, RequestedAt: time.Now(), RequestedBy: "someone"}))
	paused, err := s.backups.SetPaused(s.ctx, b["s1"].ID, true, time.Now(), "someone")
	require.NoError(t, err)
	p.Storage.Backups[0].KeepLatest, p.Storage.Backups[0].Prefix = new(3), "offices/{device}/"
	assert.Equal(t, []string{"update backup s1", "update backup s2"}, s.update(p))
	got := s.backupsOf()["s1"]
	assert.Equal(t, []any{paused.ID, "s1", true, 3, "offices/site s1/"}, []any{got.ID, got.ClientID, got.Paused, got.KeepLatest, got.Prefix})
	assert.NotNil(t, got.RunRequestedAt)
	runs, err := s.backups.ListRuns(s.ctx, got.ID, 10)
	require.NoError(t, err)
	assert.Len(t, runs, 1)
	assert.Empty(t, s.sync())

	// a device that leaves loses its backup, and the entry going the rest
	p.ClientIDs = []string{"s2"}
	assert.Equal(t, []string{"delete backup s1"}, s.update(p))
	p.Storage = deviceprofiles.Storage{}
	assert.Equal(t, []string{"delete backup s2"}, s.update(p))
	assert.Empty(t, s.backupsOf())
}

func TestBackupOfAProfileNeedsAddOnly(t *testing.T) {
	s := newOffices(t, nil)
	e := s.nightly()
	e.LocationID = s.location
	p := s.profile([]string{"s1"}, backupsOf(e))
	assert.Empty(t, s.sync())
	assert.Equal(t, map[string]string{"s1": "add_only"}, s.problems(p))
	assert.Empty(t, s.backupsOf())

	// nor may a copy that deletes use an add-only location
	c := s.exports()
	c.LocationID, c.Deletions = s.vault, "mirror"
	q := s.profile([]string{"s2"}, copiesOf(c))
	assert.Empty(t, s.sync())
	assert.Equal(t, map[string]string{"s2": "add_only"}, s.problems(q))

	p.Storage.Backups[0].LocationID = s.vault
	assert.Equal(t, []string{"create backup s1"}, s.update(p))
}

// A backup writes: it doesn't share a folder with a copy.
func TestBackupAndCopyOfAProfileInOneFolder(t *testing.T) {
	s := newOffices(t, nil)
	hand := cloudtest.InFolder(cloudtest.NewCopy("w2", s.vault), "site s1/Nightly/")
	hand.Deletions = "keep"
	require.NoError(t, s.store.InsertCopy(s.ctx, hand))
	s.profile([]string{"s1"}, backupsOf(s.nightly()))
	assert.Equal(t, []string{"create backup s1"}, s.sync())
	assert.Equal(t, "site s1 2/Nightly/", s.backupsOf()["s1"].Prefix)
}

func TestHasBackupEntry(t *testing.T) {
	s := newOffices(t, nil)
	p := s.profile([]string{"s1"}, backupsOf(s.nightly()))
	ok, err := s.s.HasBackupEntry(s.ctx, p.Storage.Backups[0].ID)
	require.NoError(t, err)
	assert.True(t, ok)
	ok, err = s.s.HasBackupEntry(s.ctx, "b0a7c5de-0000-4000-8000-000000000001")
	require.NoError(t, err)
	assert.False(t, ok)
}

func TestValidateBackups(t *testing.T) {
	backupOf := func(change func(b *deviceprofiles.StorageBackup)) deviceprofiles.Storage {
		b := deviceprofiles.StorageBackup{Name: "Nightly", LocationID: "l", SourcePath: `D:\Backups`, Prefix: "{device}"}
		change(&b)
		return backupsOf(b)
	}
	for want, st := range map[string]deviceprofiles.Storage{
		"backups[0]: name":              backupOf(func(b *deviceprofiles.StorageBackup) { b.Name = "" }),
		"backups[0]: location_id: a":    backupOf(func(b *deviceprofiles.StorageBackup) { b.LocationID = cloudstorage.SharedID }),
		"backups[0]: prefix: {device}":  backupOf(func(b *deviceprofiles.StorageBackup) { b.Prefix = "all" }),
		"backups[0]: pattern":           backupOf(func(b *deviceprofiles.StorageBackup) { b.Pattern = "a/../b" }),
		"backups[0]: keep_latest":       backupOf(func(b *deviceprofiles.StorageBackup) { b.KeepWeekly = new(0) }),
		"backups[0]: settle_s":          backupOf(func(b *deviceprofiles.StorageBackup) { b.SettleS = 1 }),
		"at most 20 copies, 20 cloud d": backupsOf(make([]deviceprofiles.StorageBackup, 21)...),
	} {
		p := storetest.NewProfile("x", nil, nil)
		p.Storage = st
		assert.ErrorContains(t, p.Validate(), want)
	}
}
