// Package storetest checks a cloudstorage.Store: the SQLite store and the Postgres store run the same checks.
package storetest

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/server/clients"
	"github.com/pohcee/procy-server/server/cloudstorage"
	"github.com/pohcee/procy-server/server/repotest"
	"github.com/pohcee/procy-server/share/storage"
	"github.com/pohcee/procy-server/share/tenant"
)

// Repos is a cloud storage store and the client store on the same storage.
type Repos struct {
	Clients clients.ClientStore
	Storage cloudstorage.Store
	// Backups is the BackupStore on the same storage.
	Backups cloudstorage.BackupStore
	// DeleteClients deletes the devices ids of the tenant of ctx in one statement, as the purge of devices offline
	// too long does.
	DeleteClients func(ctx context.Context, ids []string) error
	// DeleteTenant deletes an organization and everything of it at once, as its deletion does.
	DeleteTenant func(tid tenant.ID) error
}

var t0 = time.Date(2026, 12, 25, 10, 0, 0, 0, time.UTC)

// NewLocation returns a valid location in key mode with an (already encrypted) secret.
func NewLocation(name, bucket string) *cloudstorage.Location {
	return &cloudstorage.Location{Name: name, Bucket: bucket, Prefix: "procy/", Access: storage.AccessKey,
		Secret: "encrypted-key", KeyEmail: "copier@example-project.iam.gserviceaccount.com",
		CreatedAt: t0, CreatedBy: "root", UpdatedAt: t0, UpdatedBy: "root"}
}

// NewCopy returns a valid upload copy of clientID's D:\Exports to locationID.
func NewCopy(clientID, locationID string) *cloudstorage.Copy {
	return &cloudstorage.Copy{ClientID: clientID, LocationID: locationID, SourceKind: storage.SourceFolder,
		SourcePath: `D:\Exports`, Prefix: "site-1/exports/", Direction: storage.Upload, Deletions: storage.DeletionsKeep,
		IntervalS: 300, Skip: cloudstorage.DefaultSkip(), MaxDeletePct: 25,
		CreatedAt: t0, CreatedBy: "root", UpdatedAt: t0, UpdatedBy: "root"}
}

// NewDrive returns a valid drive of locationID on clientID at mount.
func NewDrive(clientID, locationID, mount string) *cloudstorage.Drive {
	return &cloudstorage.Drive{ClientID: clientID, LocationID: locationID, Prefix: "shared/", Mount: mount,
		CacheMaxMB: 10240, CacheMinFreeMB: 1024, CacheAgeH: 168, SaveAfterS: 5, FreshS: 60, AllUsers: true,
		CreatedAt: t0, CreatedBy: "root", UpdatedAt: t0, UpdatedBy: "root"}
}

// InFolder returns c with its folder in the location set to prefix: items of a location that write may not overlap.
func InFolder(c *cloudstorage.Copy, prefix string) *cloudstorage.Copy {
	c.Prefix = prefix
	return c
}

// DriveInFolder returns d with its folder in the location set to prefix.
func DriveInFolder(d *cloudstorage.Drive, prefix string) *cloudstorage.Drive {
	d.Prefix = prefix
	return d
}

func copyInfo(id string, up, down int64) json.RawMessage {
	b, _ := json.Marshal(storage.CopyStatus{ID: id, State: storage.StateCopying, UploadedBytes: up, DownloadedBytes: down})
	return b
}

// Contract checks the store of newRepos. The devices c1 to c3 exist in TenantA and TenantB of each.
func Contract(t *testing.T, newRepos func(t *testing.T) Repos) {
	a, b := repotest.Ctx(repotest.TenantA), repotest.Ctx(repotest.TenantB)
	setup := func(t *testing.T) Repos {
		t.Helper()
		r := newRepos(t)
		for _, ctx := range []context.Context{a, b} {
			for _, id := range []string{"c1", "c2", "c3"} {
				require.NoError(t, r.Clients.Save(ctx, repotest.StoreClient(id, nil)))
			}
		}
		return r
	}

	t.Run("requires tenant", func(t *testing.T) {
		s, ctx := setup(t).Storage, context.Background()
		for name, call := range map[string]func() error{
			"locations": func() error { _, err := s.ListLocations(ctx); return err },
			"location":  func() error { return s.InsertLocation(ctx, NewLocation("x", "example-archive")) },
			"copies":    func() error { _, err := s.ListCopies(ctx, ""); return err },
			"drives":    func() error { _, err := s.ListDrives(ctx, ""); return err },
			"status":    func() error { _, err := s.ListStatus(ctx, ""); return err },
			"report":    func() error { _, err := s.SaveReport(ctx, "c1", nil); return err },
		} {
			assert.Error(t, call(), name)
		}
	})

	t.Run("folders of devices", func(t *testing.T) {
		s := setup(t).Storage
		l := NewLocation("Archive", "example-archive")
		require.NoError(t, s.InsertLocation(a, l))
		f := cloudstorage.Folder{LocationID: l.ID, Parent: "offices/", Name: "site-1", ClientID: "c1", CreatedAt: l.CreatedAt}
		claim := func(ctx context.Context, change func(f *cloudstorage.Folder), want bool) {
			t.Helper()
			g := f
			change(&g)
			ok, err := s.ClaimFolder(ctx, &g)
			require.NoError(t, err)
			assert.Equal(t, want, ok)
		}
		claim(a, func(*cloudstorage.Folder) {}, true)
		claim(a, func(*cloudstorage.Folder) {}, true)
		claim(a, func(g *cloudstorage.Folder) { g.ClientID = "c2" }, false)
		claim(b, func(g *cloudstorage.Folder) { g.ClientID = "c2" }, true)
		claim(a, func(g *cloudstorage.Folder) { g.ClientID, g.LocationID = "gone", cloudstorage.SharedID }, true)
		list, err := s.ListFolders(a)
		require.NoError(t, err)
		require.Len(t, list, 2)
		i := slices.IndexFunc(list, func(g cloudstorage.Folder) bool { return g.LocationID == l.ID })
		assert.True(t, f.CreatedAt.Equal(list[i].CreatedAt))
		list[i].CreatedAt = f.CreatedAt
		assert.Equal(t, f, list[i])
		_, err = s.DeleteLocation(a, l.ID)
		require.NoError(t, err)
		list, err = s.ListFolders(a)
		require.NoError(t, err)
		assert.Len(t, list, 1, "of the location that is left")
		list, err = s.ListFolders(b)
		require.NoError(t, err)
		assert.Len(t, list, 1, "of the other tenant")
	})
	t.Run("of a device profile", func(t *testing.T) {
		s := setup(t).Storage
		l := NewLocation("Archive", "example-archive")
		require.NoError(t, s.InsertLocation(a, l))
		mark := cloudstorage.ProfileMark{ProfileID: "p", ProfileItemID: "i", ProfileFolder: "site-1"}
		c, d := NewCopy("c1", l.ID), DriveInFolder(NewDrive("c1", l.ID, "Z:"), "elsewhere/")
		c.ProfileMark, d.ProfileMark = mark, mark
		require.NoError(t, s.InsertCopy(a, c))
		require.NoError(t, s.InsertDrive(a, d))
		c2, d2 := *c, *d
		c2.ID, d2.ID = "", ""
		assert.ErrorIs(t, s.InsertCopy(a, &c2), cloudstorage.ErrProfileHas, "before its folder counts as used")
		assert.ErrorIs(t, s.InsertDrive(a, &d2), cloudstorage.ErrProfileHas, "before its mount counts as taken")
		c2.Prefix = "third/"
		assert.ErrorIs(t, s.InsertCopy(a, &c2), cloudstorage.ErrProfileHas)
		c2.ClientID = "c2"
		require.NoError(t, s.InsertCopy(a, &c2), "of another device")

		was := c.UpdatedAt
		c.Prefix, c.ProfileFolder, c.UpdatedAt = "site-2/", "site-2", was.Add(time.Second)
		ok, err := s.UpdateCopyFrom(a, c, was)
		require.NoError(t, err)
		assert.True(t, ok)
		got, err := s.GetCopy(a, "c1", c.ID)
		require.NoError(t, err)
		assert.Equal(t, c, got)
		late := *c
		late.Prefix = c2.Prefix
		ok, err = s.UpdateCopyFrom(a, &late, was)
		require.NoError(t, err, "a change since goes before a folder in the way")
		assert.False(t, ok)
		_, err = s.UpdateCopyFrom(a, &late, c.UpdatedAt)
		assert.ErrorIs(t, err, cloudstorage.ErrPrefixOverlap)

		was = d.UpdatedAt
		d.Mount, d.UpdatedAt = "Y:", was.Add(time.Second)
		for _, want := range []bool{true, false} {
			ok, err = s.UpdateDriveFrom(a, d, was)
			require.NoError(t, err)
			assert.Equal(t, want, ok)
		}
		dgot, err := s.GetDrive(a, "c1", d.ID)
		require.NoError(t, err)
		assert.Equal(t, d, dgot)
	})

	t.Run("locations", func(t *testing.T) {
		s := setup(t).Storage
		l := NewLocation("Archive", "example-archive")
		l.Prefix = "procy//x"
		assert.Error(t, s.InsertLocation(a, l), "validated")
		l.Prefix = `\procy\`
		require.NoError(t, s.InsertLocation(a, l))
		require.NotEmpty(t, l.ID)
		assert.Equal(t, "procy/", l.Prefix, "normalized")
		assert.Equal(t, cloudstorage.KindGCS, l.Kind)

		got, err := s.GetLocation(a, l.ID)
		require.NoError(t, err)
		require.NotNil(t, got)
		assert.True(t, got.CreatedAt.Equal(t0))
		got.CreatedAt, got.UpdatedAt = l.CreatedAt, l.UpdatedAt
		assert.Equal(t, *l, *got)
		assert.Equal(t, "encrypted-key", got.Secret)

		other, err := s.GetLocation(b, l.ID)
		require.NoError(t, err)
		assert.Nil(t, other, "another organization's")
		list, err := s.ListLocations(b)
		require.NoError(t, err)
		assert.Empty(t, list)

		got.Name, got.Access, got.Secret, got.KeyEmail = "Archive 2", storage.AccessDevice, "", ""
		got.UpdatedAt, got.UpdatedBy = t0.Add(time.Hour), "jane"
		found, err := s.UpdateLocation(a, got)
		require.NoError(t, err)
		assert.True(t, found)
		again, err := s.GetLocation(a, l.ID)
		require.NoError(t, err)
		assert.Equal(t, "Archive 2", again.Name)
		assert.Equal(t, storage.AccessDevice, again.Access)
		assert.Empty(t, again.Secret)
		assert.Equal(t, "root", again.CreatedBy)
		assert.True(t, again.UpdatedAt.Equal(t0.Add(time.Hour)))

		found, err = s.UpdateLocation(b, got)
		require.NoError(t, err)
		assert.False(t, found, "another organization's")
		found, err = s.DeleteLocation(b, l.ID)
		require.NoError(t, err)
		assert.False(t, found)

		found, err = s.DeleteLocation(a, l.ID)
		require.NoError(t, err)
		assert.True(t, found)
		found, err = s.DeleteLocation(a, l.ID)
		require.NoError(t, err)
		assert.False(t, found)
	})

	t.Run("location in use", func(t *testing.T) {
		s := setup(t).Storage
		l := NewLocation("Archive", "example-archive")
		require.NoError(t, s.InsertLocation(a, l))
		c := NewCopy("c1", l.ID)
		require.NoError(t, s.InsertCopy(a, c))
		d := NewDrive("c2", l.ID, "Z:")
		require.NoError(t, s.InsertDrive(a, d))
		uses, err := s.LocationUses(a, l.ID)
		require.NoError(t, err)
		assert.Equal(t, []cloudstorage.Use{{Kind: "copy", ID: c.ID, ClientID: "c1"}, {Kind: "drive", ID: d.ID, ClientID: "c2"}}, uses)
		_, err = s.DeleteLocation(a, l.ID)
		assert.ErrorIs(t, err, cloudstorage.ErrLocationInUse)
		found, err := s.DeleteCopy(a, "c1", c.ID)
		require.NoError(t, err)
		assert.True(t, found)
		_, err = s.DeleteLocation(a, l.ID)
		assert.ErrorIs(t, err, cloudstorage.ErrLocationInUse)
		found, err = s.DeleteDrive(a, "c2", d.ID)
		require.NoError(t, err)
		assert.True(t, found)
		found, err = s.DeleteLocation(a, l.ID)
		require.NoError(t, err)
		assert.True(t, found)
	})

	t.Run("copies", func(t *testing.T) {
		s := setup(t).Storage
		l := NewLocation("Archive", "example-archive")
		require.NoError(t, s.InsertLocation(a, l))
		lb := NewLocation("Of b", "example-archive")
		require.NoError(t, s.InsertLocation(b, lb))

		assert.ErrorIs(t, s.InsertCopy(a, NewCopy("nope", l.ID)), cloudstorage.ErrNoDevice)
		assert.ErrorIs(t, s.InsertCopy(a, NewCopy("c1", lb.ID)), cloudstorage.ErrNoLocation, "another organization's location")
		bad := NewCopy("c1", l.ID)
		bad.IntervalS = 10
		assert.Error(t, s.InsertCopy(a, bad))

		c := NewCopy("c1", l.ID)
		run := t0.Add(time.Minute)
		c.RunRequestedAt = &run
		require.NoError(t, s.InsertCopy(a, c))
		require.NotEmpty(t, c.ID)
		got, err := s.GetCopy(a, "c1", c.ID)
		require.NoError(t, err)
		require.NotNil(t, got)
		assert.True(t, got.RunRequestedAt.Equal(run))
		got.CreatedAt, got.UpdatedAt, got.RunRequestedAt = c.CreatedAt, c.UpdatedAt, c.RunRequestedAt
		assert.Equal(t, *c, *got)

		none, err := s.GetCopy(a, "c2", c.ID)
		require.NoError(t, err)
		assert.Nil(t, none, "of another device")
		none, err = s.GetCopy(b, "c1", c.ID)
		require.NoError(t, err)
		assert.Nil(t, none, "of another organization")

		got.Direction, got.Deletions, got.Conflicts = storage.BothWays, "", storage.ConflictNewer
		got.Skip, got.Paused, got.UpdatedBy = []string{"*.bak"}, true, "jane"
		found, err := s.UpdateCopy(a, got)
		require.NoError(t, err)
		assert.True(t, found)
		again, err := s.GetCopy(a, "c1", c.ID)
		require.NoError(t, err)
		assert.Equal(t, storage.BothWays, again.Direction)
		assert.Equal(t, []string{"*.bak"}, again.Skip)
		assert.True(t, again.Paused)
		assert.Equal(t, "root", again.CreatedBy)

		moved := *again
		moved.ClientID = "c2"
		found, err = s.UpdateCopy(a, &moved)
		require.NoError(t, err)
		assert.False(t, found, "a copy stays on its device")

		require.NoError(t, s.InsertCopy(a, InFolder(NewCopy("c2", l.ID), "site-2/exports/")))
		all, err := s.ListCopies(a, "")
		require.NoError(t, err)
		assert.Len(t, all, 2)
		mine, err := s.ListCopies(a, "c1")
		require.NoError(t, err)
		assert.Len(t, mine, 1)
		clientsWith, err := s.ClientsWithItems(a)
		require.NoError(t, err)
		assert.Equal(t, []string{"c1", "c2"}, clientsWith)
		none2, err := s.ListCopies(b, "")
		require.NoError(t, err)
		assert.Empty(t, none2)

		found, err = s.DeleteCopy(a, "c2", c.ID)
		require.NoError(t, err)
		assert.False(t, found, "of another device")
		found, err = s.DeleteCopy(a, "c1", c.ID)
		require.NoError(t, err)
		assert.True(t, found)
	})

	t.Run("drives", func(t *testing.T) {
		s := setup(t).Storage
		l := NewLocation("Archive", "example-archive")
		require.NoError(t, s.InsertLocation(a, l))
		d := NewDrive("c1", l.ID, "z:")
		require.NoError(t, s.InsertDrive(a, d))
		assert.Equal(t, "Z:", d.Mount, "letters in capitals")
		assert.ErrorIs(t, s.InsertDrive(a, DriveInFolder(NewDrive("c1", l.ID, "Z:"), "other/")), cloudstorage.ErrMountTaken)
		require.NoError(t, s.InsertDrive(a, DriveInFolder(NewDrive("c2", l.ID, "Z:"), "c2/")), "another device")
		other := DriveInFolder(NewDrive("c1", l.ID, "/mnt/archive"), "archive/")
		require.NoError(t, s.InsertDrive(a, other))
		other.Mount = "Z:"
		_, err := s.UpdateDrive(a, other)
		assert.ErrorIs(t, err, cloudstorage.ErrMountTaken)

		got, err := s.GetDrive(a, "c1", d.ID)
		require.NoError(t, err)
		require.NotNil(t, got)
		got.CreatedAt, got.UpdatedAt = d.CreatedAt, d.UpdatedAt
		assert.Equal(t, *d, *got)
		got.ReadOnly, got.CacheMaxMB = true, 2048
		found, err := s.UpdateDrive(a, got)
		require.NoError(t, err)
		assert.True(t, found)
		again, err := s.GetDrive(a, "c1", d.ID)
		require.NoError(t, err)
		assert.True(t, again.ReadOnly)
		assert.Equal(t, 2048, again.CacheMaxMB)

		list, err := s.ListDrives(a, "c1")
		require.NoError(t, err)
		assert.Len(t, list, 2)
		list, err = s.ListDrives(b, "")
		require.NoError(t, err)
		assert.Empty(t, list)
	})

	t.Run("statuses", func(t *testing.T) {
		s := setup(t).Storage
		l := NewLocation("Archive", "example-archive")
		require.NoError(t, s.InsertLocation(a, l))
		c := NewCopy("c1", l.ID)
		require.NoError(t, s.InsertCopy(a, c))
		d := NewDrive("c1", l.ID, "Z:")
		require.NoError(t, s.InsertDrive(a, d))

		prev, err := s.SaveReport(a, "c1", []cloudstorage.Status{
			{Kind: cloudstorage.KindCopy, ID: c.ID, Info: copyInfo(c.ID, 100, 5)},
			{Kind: cloudstorage.KindDrive, ID: d.ID, Info: json.RawMessage(`{"id":"x","state":"mounted","uploaded_bytes":7,"downloaded_bytes":9}`)},
			{Kind: cloudstorage.KindDevice, ID: "c1", Info: json.RawMessage(`{"features":["copy"]}`)},
			{Kind: cloudstorage.KindCopy, ID: "unknown", Info: copyInfo("unknown", 1, 1)},
			{Kind: cloudstorage.KindDevice, ID: "c2", Info: json.RawMessage(`{}`)},
		})
		require.NoError(t, err)
		assert.Equal(t, cloudstorage.Totals{}, prev[cloudstorage.StatusKey(cloudstorage.KindCopy, c.ID)])
		_, has := prev[cloudstorage.StatusKey(cloudstorage.KindCopy, "unknown")]
		assert.False(t, has, "an unknown item is skipped")

		prev, err = s.SaveReport(a, "c1", []cloudstorage.Status{
			{Kind: cloudstorage.KindCopy, ID: c.ID, Info: copyInfo(c.ID, 150, 5)},
			{Kind: cloudstorage.KindDrive, ID: d.ID, Info: json.RawMessage(`{"id":"x","state":"mounted","uploaded_bytes":8,"downloaded_bytes":9}`)},
		})
		require.NoError(t, err)
		assert.Equal(t, cloudstorage.Totals{Up: 100, Down: 5}, prev[cloudstorage.StatusKey(cloudstorage.KindCopy, c.ID)])
		assert.Equal(t, cloudstorage.Totals{Up: 7, Down: 9}, prev[cloudstorage.StatusKey(cloudstorage.KindDrive, d.ID)])

		require.NoError(t, s.SaveAccepts(a, "c1", []cloudstorage.Status{
			{Kind: cloudstorage.KindCopy, ID: c.ID, Accept: json.RawMessage(`{"id":"` + c.ID + `","ok":false,"refused":"config"}`)},
			{Kind: cloudstorage.KindDrive, ID: "unknown", Accept: json.RawMessage(`{"id":"unknown","ok":true}`)},
		}))

		list, err := s.ListStatus(a, "c1")
		require.NoError(t, err)
		require.Len(t, list, 3)
		byKey := map[string]cloudstorage.Status{}
		for _, st := range list {
			byKey[cloudstorage.StatusKey(st.Kind, st.ID)] = st
		}
		cs := byKey[cloudstorage.StatusKey(cloudstorage.KindCopy, c.ID)]
		require.NotNil(t, cs.SeenAt)
		require.NotNil(t, cs.AcceptedAt)
		assert.Equal(t, cloudstorage.Totals{Up: 150, Down: 5}, cloudstorage.TotalsOf(cloudstorage.KindCopy, cs.Info))
		var acc storage.ItemAccept
		require.NoError(t, json.Unmarshal(cs.Accept, &acc))
		assert.Equal(t, "config", acc.Refused)
		dev := byKey[cloudstorage.StatusKey(cloudstorage.KindDevice, "c1")]
		assert.JSONEq(t, `{"features":["copy"]}`, string(dev.Info))
		assert.Nil(t, dev.Accept)

		none, err := s.ListStatus(b, "")
		require.NoError(t, err)
		assert.Empty(t, none)

		_, err = s.DeleteCopy(a, "c1", c.ID)
		require.NoError(t, err)
		list, err = s.ListStatus(a, "")
		require.NoError(t, err)
		assert.Len(t, list, 2, "a deleted copy's status goes with it")

		require.NoError(t, s.DeleteStatus(a, "c1", cloudstorage.KindDrive, d.ID))
		list, err = s.ListStatus(a, "")
		require.NoError(t, err)
		assert.Len(t, list, 1)

		n, err := s.PruneStatus(a, time.Now().Add(-time.Hour))
		require.NoError(t, err)
		assert.Zero(t, n, "seen just now")
		n, err = s.PruneStatus(a, time.Now().Add(time.Hour))
		require.NoError(t, err)
		assert.Equal(t, int64(1), n)
	})

	t.Run("deleting devices", func(t *testing.T) {
		r := setup(t)
		s := r.Storage
		for _, ctx := range []context.Context{a, b} {
			l := NewLocation("Archive", "example-archive")
			require.NoError(t, s.InsertLocation(ctx, l))
			c := NewCopy("c1", l.ID)
			require.NoError(t, s.InsertCopy(ctx, c))
			require.NoError(t, s.InsertDrive(ctx, NewDrive("c1", l.ID, "Z:")))
			require.NoError(t, s.InsertCopy(ctx, InFolder(NewCopy("c2", l.ID), "site-2/exports/")))
			_, err := s.SaveReport(ctx, "c1", []cloudstorage.Status{{Kind: cloudstorage.KindCopy, ID: c.ID, Info: copyInfo(c.ID, 1, 1)}})
			require.NoError(t, err)
		}
		require.NoError(t, r.DeleteClients(a, []string{"c1"}))
		copies, err := s.ListCopies(a, "")
		require.NoError(t, err)
		require.Len(t, copies, 1)
		assert.Equal(t, "c2", copies[0].ClientID)
		drives, err := s.ListDrives(a, "")
		require.NoError(t, err)
		assert.Empty(t, drives)
		st, err := s.ListStatus(a, "")
		require.NoError(t, err)
		assert.Empty(t, st)
		copies, err = s.ListCopies(b, "c1")
		require.NoError(t, err)
		assert.Len(t, copies, 1, "the other organization's device of the same id stays")

		require.NoError(t, r.DeleteTenant(repotest.TenantA))
		copies, err = s.ListCopies(b, "")
		require.NoError(t, err)
		assert.Len(t, copies, 2)
	})
}

// Overlaps checks the refusal of copies and drives whose folders overlap in a location (cloudstorage.ErrPrefixOverlap),
// and of a change of the bucket or folder of a location in use. The devices c1 to c3 exist as in Contract.
func Overlaps(t *testing.T, newRepos func(t *testing.T) Repos) {
	a, b := repotest.Ctx(repotest.TenantA), repotest.Ctx(repotest.TenantB)
	setup := func(t *testing.T) cloudstorage.Store {
		t.Helper()
		r := newRepos(t)
		for _, ctx := range []context.Context{a, b} {
			for _, id := range []string{"c1", "c2", "c3"} {
				require.NoError(t, r.Clients.Save(ctx, repotest.StoreClient(id, nil)))
			}
		}
		return r.Storage
	}
	overlap := func(t *testing.T, err error, used ...cloudstorage.Use) {
		t.Helper()
		require.ErrorIs(t, err, cloudstorage.ErrPrefixOverlap)
		var oe *cloudstorage.PrefixOverlapError
		require.ErrorAs(t, err, &oe)
		assert.ElementsMatch(t, used, oe.UsedBy)
	}
	copyAt := func(clientID, locationID, prefix, direction string) *cloudstorage.Copy {
		c := NewCopy(clientID, locationID)
		c.Prefix, c.Direction = prefix, direction
		if direction == storage.BothWays {
			c.Deletions, c.Conflicts = "", storage.ConflictKeepBoth
		}
		return c
	}
	driveAt := func(clientID, locationID, prefix, mount string, readOnly bool) *cloudstorage.Drive {
		d := NewDrive(clientID, locationID, mount)
		d.Prefix, d.ReadOnly = prefix, readOnly
		return d
	}

	t.Run("items", func(t *testing.T) {
		s := setup(t)
		l := NewLocation("Archive", "example-archive")
		require.NoError(t, s.InsertLocation(a, l))
		up := copyAt("c1", l.ID, "site-1/", storage.Upload)
		require.NoError(t, s.InsertCopy(a, up))
		upUse := cloudstorage.Use{Kind: cloudstorage.KindCopy, ID: up.ID, ClientID: "c1"}

		overlap(t, s.InsertCopy(a, copyAt("c2", l.ID, "site-1/", storage.Upload)), upUse)
		overlap(t, s.InsertCopy(a, copyAt("c2", l.ID, "site-1/exports/", storage.Download)), upUse)
		overlap(t, s.InsertCopy(a, copyAt("c1", l.ID, "", storage.Download)), upUse)
		overlap(t, s.InsertDrive(a, driveAt("c3", l.ID, "site-1/a/", "Z:", true)), upUse)
		require.NoError(t, s.InsertCopy(a, copyAt("c2", l.ID, "site-10/", storage.BothWays)), "a folder of a similar name")

		// neither writes: they may share
		down := copyAt("c2", l.ID, "shared/", storage.Download)
		require.NoError(t, s.InsertCopy(a, down))
		ro := driveAt("c3", l.ID, "shared/docs/", "Z:", true)
		require.NoError(t, s.InsertDrive(a, ro))
		roUse := cloudstorage.Use{Kind: cloudstorage.KindDrive, ID: ro.ID, ClientID: "c3"}
		downUse := cloudstorage.Use{Kind: cloudstorage.KindCopy, ID: down.ID, ClientID: "c2"}
		overlap(t, s.InsertDrive(a, driveAt("c1", l.ID, "shared/", "Y:", false)), downUse, roUse)

		// updates: the item itself doesn't count; a change that makes it write is checked
		ro.CacheMaxMB = 2048
		_, err := s.UpdateDrive(a, ro)
		require.NoError(t, err, "the same folder as before")
		ro.ReadOnly = false
		_, err = s.UpdateDrive(a, ro)
		overlap(t, err, downUse)
		down.Direction, down.Deletions = storage.Upload, storage.DeletionsKeep
		_, err = s.UpdateCopy(a, down)
		overlap(t, err, roUse)
		down.Prefix = "site-1/x/"
		_, err = s.UpdateCopy(a, down)
		overlap(t, err, upUse)
		down.Prefix = "elsewhere/"
		found, err := s.UpdateCopy(a, down)
		require.NoError(t, err)
		assert.True(t, found)

		// another location, or another organization, doesn't count
		l2 := NewLocation("Other", "example-archive")
		require.NoError(t, s.InsertLocation(a, l2))
		require.NoError(t, s.InsertCopy(a, copyAt("c2", l2.ID, "site-1/", storage.Upload)))
		lb := NewLocation("Of b", "example-archive")
		require.NoError(t, s.InsertLocation(b, lb))
		require.NoError(t, s.InsertDrive(b, driveAt("c1", lb.ID, "", "Z:", false)))

		// a whole-location drive that writes overlaps everything
		l3 := NewLocation("Third", "example-archive")
		require.NoError(t, s.InsertLocation(a, l3))
		whole := driveAt("c1", l3.ID, "", "X:", false)
		require.NoError(t, s.InsertDrive(a, whole))
		overlap(t, s.InsertCopy(a, copyAt("c2", l3.ID, "deep/down/", storage.Download)),
			cloudstorage.Use{Kind: cloudstorage.KindDrive, ID: whole.ID, ClientID: "c1"})

		// moving an item to another location checks that one
		moved := *up
		moved.LocationID = l3.ID
		_, err = s.UpdateCopy(a, &moved)
		overlap(t, err, cloudstorage.Use{Kind: cloudstorage.KindDrive, ID: whole.ID, ClientID: "c1"})
	})

	t.Run("at once", func(t *testing.T) {
		s := setup(t)
		l := NewLocation("Archive", "example-archive")
		require.NoError(t, s.InsertLocation(a, l))
		const n = 8
		errs := make(chan error, n)
		for i := range n {
			go func() {
				client := []string{"c1", "c2", "c3"}[i%3]
				if i%2 == 0 {
					errs <- s.InsertCopy(a, copyAt(client, l.ID, "race/", storage.Upload))
				} else {
					errs <- s.InsertDrive(a, driveAt(client, l.ID, "race/sub/", fmt.Sprintf("/mnt/race-%d", i), false))
				}
			}()
		}
		ok := 0
		for range n {
			if err := <-errs; err == nil {
				ok++
			} else {
				require.ErrorIs(t, err, cloudstorage.ErrPrefixOverlap)
			}
		}
		assert.Equal(t, 1, ok, "one of the overlapping items made at once")
	})

	t.Run("location in use keeps its bucket and folder", func(t *testing.T) {
		s := setup(t)
		l := NewLocation("Archive", "example-archive")
		require.NoError(t, s.InsertLocation(a, l))
		l.Prefix = "moved/"
		found, err := s.UpdateLocation(a, l)
		require.NoError(t, err, "not in use")
		assert.True(t, found)
		c := NewCopy("c1", l.ID)
		require.NoError(t, s.InsertCopy(a, c))

		changed := *l
		changed.Prefix = "procy/"
		_, err = s.UpdateLocation(a, &changed)
		require.ErrorIs(t, err, cloudstorage.ErrLocationInUse)
		changed = *l
		changed.Bucket = "example-other"
		_, err = s.UpdateLocation(a, &changed)
		require.ErrorIs(t, err, cloudstorage.ErrLocationInUse)
		changed = *l
		changed.Name, changed.Prefix = "Renamed", "/moved/"
		found, err = s.UpdateLocation(a, &changed)
		require.NoError(t, err, "a new name; the same folder once normalized")
		assert.True(t, found)
		got, err := s.GetLocation(a, l.ID)
		require.NoError(t, err)
		assert.Equal(t, "moved/", got.Prefix)
		assert.Equal(t, "Renamed", got.Name)
	})
}

// Shared checks the copies and drives into shared storage (cloudstorage.SharedID): they need no location of their
// own, their folders are checked as those of any location, and the stores never list or return the location row
// they keep for them. The devices c1 to c3 exist as in Contract.
func Shared(t *testing.T, newRepos func(t *testing.T) Repos) {
	a, b := repotest.Ctx(repotest.TenantA), repotest.Ctx(repotest.TenantB)
	r := newRepos(t)
	for _, ctx := range []context.Context{a, b} {
		for _, id := range []string{"c1", "c2", "c3"} {
			require.NoError(t, r.Clients.Save(ctx, repotest.StoreClient(id, nil)))
		}
	}
	s := r.Storage
	c1 := InFolder(NewCopy("c1", cloudstorage.SharedID), "devices/c1/")
	require.NoError(t, s.InsertCopy(a, c1))
	c2 := InFolder(NewCopy("c2", cloudstorage.SharedID), "devices/c2/")
	require.NoError(t, s.InsertCopy(a, c2), "a second one: the location row is there already")
	d := DriveInFolder(NewDrive("c3", cloudstorage.SharedID, "S:"), "devices/c3/")
	require.NoError(t, s.InsertDrive(a, d))
	require.NoError(t, s.InsertCopy(b, InFolder(NewCopy("c1", cloudstorage.SharedID), "devices/c1/")), "another organization's")

	// overlapping folders are refused as in any location
	err := s.InsertCopy(a, InFolder(NewCopy("c3", cloudstorage.SharedID), "devices/"))
	require.ErrorIs(t, err, cloudstorage.ErrPrefixOverlap)

	locs, err := s.ListLocations(a)
	require.NoError(t, err)
	assert.Empty(t, locs, "never listed")
	l, err := s.GetLocation(a, cloudstorage.SharedID)
	require.NoError(t, err)
	assert.Nil(t, l, "never returned")
	uses, err := s.LocationUses(a, cloudstorage.SharedID)
	require.NoError(t, err)
	assert.ElementsMatch(t, []cloudstorage.Use{{Kind: cloudstorage.KindCopy, ID: c1.ID, ClientID: "c1"},
		{Kind: cloudstorage.KindCopy, ID: c2.ID, ClientID: "c2"}, {Kind: cloudstorage.KindDrive, ID: d.ID, ClientID: "c3"}}, uses)

	// a copy moves into shared storage and out of it
	own := NewLocation("Archive", "example-archive")
	require.NoError(t, s.InsertLocation(a, own))
	c2.LocationID = own.ID
	found, err := s.UpdateCopy(a, c2)
	require.NoError(t, err)
	assert.True(t, found)
	c2.LocationID = cloudstorage.SharedID
	found, err = s.UpdateCopy(a, c2)
	require.NoError(t, err)
	assert.True(t, found)

	// the organization goes with everything
	require.NoError(t, r.DeleteTenant(repotest.TenantB))
}
