package storetest

import (
	"context"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/server/cloudstorage"
	"github.com/pohcee/procy-server/server/repotest"
	"github.com/pohcee/procy-server/share/storage"
)

// NewAddOnly returns a valid add-only location.
func NewAddOnly(name, bucket string) *cloudstorage.Location {
	l := NewLocation(name, bucket)
	l.AddOnly = true
	return l
}

// NewBackup returns a valid backup of clientID's D:\Backups to locationID, keeping the newest keepLatest.
func NewBackup(clientID, locationID, prefix string, keepLatest int) *cloudstorage.Backup {
	return &cloudstorage.Backup{ClientID: clientID, LocationID: locationID, Name: "Nightly", Prefix: prefix,
		SourcePath: `D:\Backups`, Pattern: "*", SettleS: 600, Skip: []string{}, KeepLatest: keepLatest,
		AlertAfterH: 36, CreatedAt: t0, CreatedBy: "root", UpdatedAt: t0, UpdatedBy: "root"}
}

// Backups checks the BackupStore of newRepos (Repos.Backups) and what backups change in the Store.
func Backups(t *testing.T, newRepos func(t *testing.T) Repos) {
	a, b := repotest.Ctx(repotest.TenantA), repotest.Ctx(repotest.TenantB)
	setup := func(t *testing.T) (Repos, *cloudstorage.Location) {
		t.Helper()
		r := newRepos(t)
		for _, ctx := range []context.Context{a, b} {
			for _, id := range []string{"c1", "c2", "c3"} {
				require.NoError(t, r.Clients.Save(ctx, repotest.StoreClient(id, nil)))
			}
		}
		l := NewAddOnly("Backups", "example-backups")
		require.NoError(t, r.Storage.InsertLocation(a, l))
		return r, l
	}

	t.Run("locations: add-only and without a key", func(t *testing.T) {
		r, l := setup(t)
		got, err := r.Storage.GetLocation(a, l.ID)
		require.NoError(t, err)
		assert.True(t, got.AddOnly)
		p := NewLocation("Keyless", "example-keyless")
		p.Access, p.Secret, p.KeyEmail = cloudstorage.AccessProcy, "", ""
		require.NoError(t, r.Storage.InsertLocation(a, p))
		assert.Equal(t, cloudstorage.AccessProcy, p.Access)
		got, err = r.Storage.GetLocation(a, p.ID)
		require.NoError(t, err)
		assert.Equal(t, cloudstorage.AccessProcy, got.Access)
		assert.Equal(t, storage.AccessKey, got.Wire().Access, "devices know key only")
		list, err := r.Storage.ListLocations(a)
		require.NoError(t, err)
		require.Len(t, list, 2)
		assert.Equal(t, cloudstorage.AccessProcy, list[1].Access, "by name")
		got.AddOnly, got.UpdatedAt = true, t0.Add(time.Hour)
		ok, err := r.Storage.UpdateLocation(a, got)
		require.NoError(t, err)
		require.True(t, ok)
		assert.Equal(t, cloudstorage.AccessProcy, got.Access)
		d := NewLocation("Device", "example-device")
		d.Access, d.Secret, d.AddOnly = storage.AccessDevice, "", true
		assert.Error(t, r.Storage.InsertLocation(a, d), "add-only needs the server's access")
	})

	t.Run("what may use an add-only location", func(t *testing.T) {
		r, l := setup(t)
		s := r.Storage
		mirror := NewCopy("c1", l.ID)
		mirror.Deletions = storage.DeletionsMirror
		assert.ErrorIs(t, s.InsertCopy(a, mirror), cloudstorage.ErrAddOnly)
		both := InFolder(NewCopy("c1", l.ID), "both/")
		both.Direction, both.Deletions, both.Conflicts = storage.BothWays, "", storage.ConflictKeepBoth
		assert.ErrorIs(t, s.InsertCopy(a, both), cloudstorage.ErrAddOnly)
		keep := InFolder(NewCopy("c1", l.ID), "keep/")
		require.NoError(t, s.InsertCopy(a, keep))
		keep.Deletions = storage.DeletionsMirror
		_, err := s.UpdateCopy(a, keep)
		assert.ErrorIs(t, err, cloudstorage.ErrAddOnly)
		assert.ErrorIs(t, s.InsertDrive(a, DriveInFolder(NewDrive("c1", l.ID, "Z:"), "rw/")), cloudstorage.ErrAddOnly)
		ro := DriveInFolder(NewDrive("c1", l.ID, "Y:"), "ro/")
		ro.ReadOnly = true
		require.NoError(t, s.InsertDrive(a, ro))
		down := InFolder(NewCopy("c2", l.ID), "down/")
		down.Direction = storage.Download
		require.NoError(t, s.InsertCopy(a, down), "reads only")

		plain := NewLocation("Plain", "example-plain")
		require.NoError(t, s.InsertLocation(a, plain))
		assert.ErrorIs(t, r.Backups.InsertBackup(a, NewBackup("c1", plain.ID, "b/", 3)), cloudstorage.ErrBackupNeedsAddOnly)
		m := NewCopy("c1", plain.ID)
		m.Deletions = storage.DeletionsMirror
		require.NoError(t, s.InsertCopy(a, m))
		plain.AddOnly = true
		_, err = s.UpdateLocation(a, plain)
		var inUse *cloudstorage.AddOnlyInUseError
		require.ErrorAs(t, err, &inUse)
		assert.ErrorIs(t, err, cloudstorage.ErrAddOnlyInUse)
		assert.Equal(t, []cloudstorage.Use{{Kind: cloudstorage.KindCopy, ID: m.ID, ClientID: "c1"}}, inUse.UsedBy)

		bk := NewBackup("c1", l.ID, "b/", 3)
		require.NoError(t, r.Backups.InsertBackup(a, bk))
		l.AddOnly = false
		_, err = s.UpdateLocation(a, l)
		require.ErrorAs(t, err, &inUse)
		assert.ErrorIs(t, err, cloudstorage.ErrBackupsNeedAddOnly)
		assert.Equal(t, []cloudstorage.Use{{Kind: cloudstorage.KindBackup, ID: bk.ID, ClientID: "c1"}}, inUse.UsedBy)
	})

	t.Run("backups use their location", func(t *testing.T) {
		r, l := setup(t)
		bk := NewBackup("c1", l.ID, "", 3)
		bk.Prefix = "site-1/nightly/"
		require.NoError(t, r.Backups.InsertBackup(a, bk))
		uses, err := r.Storage.LocationUses(a, l.ID)
		require.NoError(t, err)
		assert.Equal(t, []cloudstorage.Use{{Kind: cloudstorage.KindBackup, ID: bk.ID, ClientID: "c1"}}, uses)
		_, err = r.Storage.DeleteLocation(a, l.ID)
		assert.ErrorIs(t, err, cloudstorage.ErrLocationInUse)
		moved := *l
		moved.Bucket = "example-other"
		_, err = r.Storage.UpdateLocation(a, &moved)
		assert.ErrorIs(t, err, cloudstorage.ErrLocationInUse)
		assert.ErrorIs(t, r.Storage.InsertCopy(a, InFolder(NewCopy("c2", l.ID), "site-1/")), cloudstorage.ErrPrefixOverlap)
		down := InFolder(NewCopy("c2", l.ID), "site-1/nightly/x/")
		down.Direction = storage.Download
		assert.ErrorIs(t, r.Storage.InsertCopy(a, down), cloudstorage.ErrPrefixOverlap, "a backup writes")
		other := NewBackup("c2", l.ID, "site-1/", 3)
		assert.ErrorIs(t, r.Backups.InsertBackup(a, other), cloudstorage.ErrPrefixOverlap)
		ids, err := r.Storage.ClientsWithItems(a)
		require.NoError(t, err)
		assert.Equal(t, []string{"c1"}, ids)
		// devices report a backup as a copy
		prev, err := r.Storage.SaveReport(a, "c1", []cloudstorage.Status{{Kind: cloudstorage.KindCopy, ID: bk.ID, Info: copyInfo(bk.ID, 5, 0)}})
		require.NoError(t, err)
		assert.Contains(t, prev, cloudstorage.StatusKey(cloudstorage.KindCopy, bk.ID))
		st, err := r.Storage.ListStatus(a, "c1")
		require.NoError(t, err)
		require.Len(t, st, 1)
	})

	t.Run("settings", func(t *testing.T) {
		r, l := setup(t)
		bs := r.Backups
		bk := NewBackup("c1", l.ID, "b/", 3)
		bk.Skip = []string{"*.tmp"}
		require.NoError(t, bs.InsertBackup(a, bk))
		require.NotEmpty(t, bk.ID)
		got, err := bs.GetBackup(a, bk.ID)
		require.NoError(t, err)
		require.NotNil(t, got)
		assert.True(t, got.CreatedAt.Equal(t0))
		assert.Equal(t, []string{"*.tmp"}, got.Skip)
		none, err := bs.GetBackup(b, bk.ID)
		require.NoError(t, err)
		assert.Nil(t, none, "of another tenant")
		list, err := bs.ListBackups(a, "c2")
		require.NoError(t, err)
		assert.Empty(t, list)

		got.KeepLatest, got.Name, got.UpdatedAt = 5, "Weekly", t0.Add(time.Minute)
		ok, err := bs.UpdateBackup(a, got)
		require.NoError(t, err)
		require.True(t, ok)
		assert.Equal(t, 5, got.KeepLatest)
		ok, err = bs.UpdateBackupFrom(a, got, t0)
		require.NoError(t, err)
		assert.False(t, ok, "changed since")
		moved := *got
		moved.ClientID = "c2"
		ok, err = bs.UpdateBackup(a, &moved)
		require.NoError(t, err)
		assert.False(t, ok, "its device can't change")
		bad := *got
		bad.KeepLatest, bad.KeepWeekly = 0, 0
		_, err = bs.UpdateBackup(a, &bad)
		assert.Error(t, err)

		p, err := bs.SetPaused(a, bk.ID, true, t0.Add(time.Hour), "admin")
		require.NoError(t, err)
		assert.True(t, p.Paused)
		p, err = bs.SetPaused(a, bk.ID, false, t0.Add(2*time.Hour), "admin")
		require.NoError(t, err)
		assert.False(t, p.Paused)
		require.NotNil(t, p.ResumedAt)
		assert.True(t, p.ResumedAt.Equal(t0.Add(2*time.Hour)))

		mark := cloudstorage.ProfileMark{ProfileID: "p", ProfileItemID: "i"}
		pb := NewBackup("c2", l.ID, "p/c2/", 3)
		pb.ProfileMark = mark
		require.NoError(t, bs.InsertBackup(a, pb))
		again := NewBackup("c2", l.ID, "p/c2/", 3)
		again.ProfileMark = mark
		assert.ErrorIs(t, bs.InsertBackup(a, again), cloudstorage.ErrProfileHas)

		ok, err = bs.DeleteBackup(a, bk.ID)
		require.NoError(t, err)
		assert.True(t, ok)
		ok, err = bs.DeleteBackup(a, bk.ID)
		require.NoError(t, err)
		assert.False(t, ok)

		// a device's backups go with it, with their runs
		require.NoError(t, bs.RequestRun(a, &cloudstorage.BackupRun{BackupID: pb.ID, RequestedAt: t0}))
		require.NoError(t, r.DeleteClients(a, []string{"c2"}))
		list, err = bs.ListBackups(a, "")
		require.NoError(t, err)
		assert.Empty(t, list)
		runs, err := bs.OpenRuns(a)
		require.NoError(t, err)
		assert.Empty(t, runs)
	})

	t.Run("runs", func(t *testing.T) {
		r, l := setup(t)
		bs := r.Backups
		bk := NewBackup("c1", l.ID, "b/", 3)
		require.NoError(t, bs.InsertBackup(a, bk))
		assert.ErrorIs(t, bs.RequestRun(a, &cloudstorage.BackupRun{BackupID: "nope", RequestedAt: t0}), cloudstorage.ErrNoBackup)
		run := &cloudstorage.BackupRun{BackupID: bk.ID, RequestedAt: t0.Add(123456789 * time.Nanosecond), RequestedBy: "admin"}
		require.NoError(t, bs.RequestRun(a, run))
		assert.Equal(t, cloudstorage.RunRequested, run.State)
		assert.Equal(t, "c1", run.ClientID)
		got, err := bs.GetBackup(a, bk.ID)
		require.NoError(t, err)
		require.NotNil(t, got.RunRequestedAt)
		assert.True(t, got.RunRequestedAt.Equal(run.RequestedAt), "in microseconds, as stored")
		assert.ErrorIs(t, bs.RequestRun(a, &cloudstorage.BackupRun{BackupID: bk.ID, RequestedAt: t0.Add(time.Hour)}), cloudstorage.ErrBackupRunning)

		started := *run
		started.State, started.StartedAt = cloudstorage.RunRunning, ptr(t0.Add(time.Minute))
		ok, err := bs.UpdateRun(a, &started, []string{cloudstorage.RunRequested}, nil)
		require.NoError(t, err)
		assert.True(t, ok)
		ok, err = bs.UpdateRun(a, &started, []string{cloudstorage.RunRequested}, nil)
		require.NoError(t, err)
		assert.False(t, ok, "not from running")

		// one claim at a time, also from two processes at once
		now := t0.Add(time.Hour)
		var wins atomic.Int32
		var wg sync.WaitGroup
		for range 8 {
			wg.Add(1)
			go func() {
				defer wg.Done()
				won, err := bs.ClaimRun(a, run.ID, []string{cloudstorage.RunRequested, cloudstorage.RunRunning, cloudstorage.RunVerifying},
					now.Add(10*time.Minute), now)
				assert.NoError(t, err)
				if won {
					wins.Add(1)
				}
			}()
		}
		wg.Wait()
		assert.Equal(t, int32(1), wins.Load())
		claim := now.Add(10 * time.Minute)
		ok, err = bs.ClaimRun(a, run.ID, []string{cloudstorage.RunVerifying}, now.Add(20*time.Minute), claim)
		require.NoError(t, err)
		assert.True(t, ok, "a claim that ended is taken over")
		claim = now.Add(20 * time.Minute)

		set := &cloudstorage.BackupSet{Name: "2026-12-25", Bucket: l.Bucket, Prefix: l.Prefix + bk.Prefix, MadeAt: t0, CompletedAt: now,
			Files: 2, Bytes: 300}
		objs := []cloudstorage.BackupObject{{Name: "procy/b/2026-12-25/a", Generation: 1, Size: 100}, {Name: "procy/b/2026-12-25/b", Generation: 2, Size: 200}}
		ok, _, err = bs.RecordSet(a, run.ID, now.Add(10*time.Minute), set, objs)
		require.NoError(t, err)
		assert.False(t, ok, "the old claim")
		ok, dup, err := bs.RecordSet(a, run.ID, claim, set, objs)
		require.NoError(t, err)
		assert.True(t, ok)
		assert.False(t, dup)
		assert.Equal(t, cloudstorage.SetComplete, set.State)
		got2, err := bs.GetRun(a, run.ID)
		require.NoError(t, err)
		assert.Equal(t, cloudstorage.RunSucceeded, got2.State)
		assert.Equal(t, "2026-12-25", got2.Set)
		ok, _, err = bs.RecordSet(a, run.ID, claim, set, objs)
		require.NoError(t, err)
		assert.False(t, ok, "a duplicate report records nothing")
		stored, err := bs.SetObjects(a, set.ID)
		require.NoError(t, err)
		assert.Equal(t, objs, stored)

		// the same set again, by a later run: nothing new
		run2 := &cloudstorage.BackupRun{BackupID: bk.ID, RequestedAt: t0.Add(2 * time.Hour)}
		require.NoError(t, bs.RequestRun(a, run2))
		ok, err = bs.ClaimRun(a, run2.ID, []string{cloudstorage.RunRequested}, claim, now)
		require.NoError(t, err)
		require.True(t, ok)
		again := &cloudstorage.BackupSet{Name: "2026-12-25", Bucket: l.Bucket, Prefix: l.Prefix + bk.Prefix, MadeAt: t0, CompletedAt: now, Files: 2, Bytes: 300}
		ok, dup, err = bs.RecordSet(a, run2.ID, claim, again, objs)
		require.NoError(t, err)
		assert.True(t, ok)
		assert.True(t, dup)
		assert.Equal(t, set.ID, again.ID)
		runs, err := bs.ListRuns(a, bk.ID, 10)
		require.NoError(t, err)
		require.Len(t, runs, 2)
		assert.Equal(t, run2.ID, runs[0].ID, "newest first")
		open, err := bs.OpenRuns(a)
		require.NoError(t, err)
		assert.Empty(t, open)
		open, err = bs.OpenRuns(b)
		require.NoError(t, err)
		assert.Empty(t, open)
	})

	// record makes a run of bk and records a set made at made with bytes, as the server does after its check.
	record := func(t *testing.T, bs cloudstorage.BackupStore, l *cloudstorage.Location, bk *cloudstorage.Backup, name string, made time.Time, bytes int64) *cloudstorage.BackupSet {
		t.Helper()
		run := &cloudstorage.BackupRun{BackupID: bk.ID, RequestedAt: made.Add(time.Minute)}
		require.NoError(t, bs.RequestRun(a, run))
		claim := made.Add(time.Hour)
		ok, err := bs.ClaimRun(a, run.ID, []string{cloudstorage.RunRequested}, claim, made)
		require.NoError(t, err)
		require.True(t, ok)
		set := &cloudstorage.BackupSet{Name: name, Bucket: l.Bucket, Prefix: l.Prefix + bk.Prefix, MadeAt: made,
			CompletedAt: made.Add(30 * time.Minute), Files: 1, Bytes: bytes}
		objs := []cloudstorage.BackupObject{{Name: set.Prefix + name + "/f", Generation: made.Unix(), Size: bytes}}
		ok, dup, err := bs.RecordSet(a, run.ID, claim, set, objs)
		require.NoError(t, err)
		require.True(t, ok)
		require.False(t, dup)
		return set
	}
	states := func(t *testing.T, bs cloudstorage.BackupStore, id string) map[string]string {
		t.Helper()
		sets, err := bs.ListSets(a, id)
		require.NoError(t, err)
		out := map[string]string{}
		for _, s := range sets {
			out[s.Name] = s.State + "/" + s.KeptAs
		}
		return out
	}

	t.Run("retention and deletion", func(t *testing.T) {
		r, l := setup(t)
		bs := r.Backups
		bk := NewBackup("c1", l.ID, "b/", 2)
		require.NoError(t, bs.InsertBackup(a, bk))
		var sets []*cloudstorage.BackupSet
		for i := range 3 {
			sets = append(sets, record(t, bs, l, bk, fmt.Sprintf("s%d", i), t0.Add(time.Duration(i)*48*time.Hour), 100))
		}
		now := t0.Add(7 * 24 * time.Hour)
		ret, err := bs.ApplyRetention(a, bk.ID, "", now)
		require.NoError(t, err)
		assert.Equal(t, []string{sets[0].ID}, ret.Delete)
		assert.Equal(t, map[string]string{"s0": "deleting/", "s1": "complete/latest", "s2": "complete/latest"}, states(t, bs, bk.ID))
		due, err := bs.SetsToDelete(a, now)
		require.NoError(t, err)
		require.Len(t, due, 1)
		none, err := bs.SetsToDelete(b, now)
		require.NoError(t, err)
		assert.Empty(t, none)

		// one process at a time
		var got []*cloudstorage.BackupSet
		var mu sync.Mutex
		var wg sync.WaitGroup
		for range 6 {
			wg.Add(1)
			go func() {
				defer wg.Done()
				s, err := bs.ClaimSetDeletion(a, sets[0].ID, now.Add(10*time.Minute), now)
				assert.NoError(t, err)
				if s != nil {
					mu.Lock()
					got = append(got, s)
					mu.Unlock()
				}
			}()
		}
		wg.Wait()
		require.Len(t, got, 1)
		claim := *got[0].ClaimUntil
		due, err = bs.SetsToDelete(a, now)
		require.NoError(t, err)
		assert.Empty(t, due, "claimed")
		objs, err := bs.SetObjects(a, sets[0].ID)
		require.NoError(t, err)
		require.Len(t, objs, 1)
		deleted, err := bs.EndSetDeletion(a, sets[0].ID, claim, "gcs: 503", now.Add(time.Hour), now)
		require.NoError(t, err)
		assert.False(t, deleted, "objects are left: tried again")
		due, err = bs.SetsToDelete(a, now.Add(time.Hour))
		require.NoError(t, err)
		require.Len(t, due, 1)
		assert.Equal(t, "gcs: 503", due[0].Message)
		s, err := bs.ClaimSetDeletion(a, sets[0].ID, now.Add(2*time.Hour), now.Add(time.Hour))
		require.NoError(t, err)
		require.NotNil(t, s)
		require.NoError(t, bs.ObjectDeleted(a, s.ID, objs[0]))
		deleted, err = bs.EndSetDeletion(a, s.ID, now.Add(time.Hour), "", now, now)
		require.NoError(t, err)
		assert.False(t, deleted, "an old claim")
		deleted, err = bs.EndSetDeletion(a, s.ID, now.Add(2*time.Hour), "", now, now.Add(time.Hour))
		require.NoError(t, err)
		assert.True(t, deleted)
		assert.Equal(t, "deleted/", states(t, bs, bk.ID)["s0"])
	})

	t.Run("runs end and their jobs are closed", func(t *testing.T) {
		r, l := setup(t)
		bs := r.Backups
		bk := NewBackup("c1", l.ID, "b/", 3)
		require.NoError(t, bs.InsertBackup(a, bk))
		run := &cloudstorage.BackupRun{BackupID: bk.ID, RequestedAt: t0, JobID: "multi", JobJID: "jid-1"}
		require.NoError(t, bs.RequestRun(a, run))

		// a check put off keeps the run verifying, claimed until the retry
		claim := t0.Add(10 * time.Minute)
		ok, err := bs.ClaimRun(a, run.ID, []string{cloudstorage.RunRequested}, claim, t0)
		require.NoError(t, err)
		require.True(t, ok)
		ok, err = bs.PostponeRun(a, run.ID, t0.Add(time.Minute), "later", t0.Add(time.Hour))
		require.NoError(t, err)
		assert.False(t, ok, "not the claim")
		ok, err = bs.PostponeRun(a, run.ID, claim, "checking the set again soon", t0.Add(time.Hour))
		require.NoError(t, err)
		require.True(t, ok)
		got, err := bs.GetRun(a, run.ID)
		require.NoError(t, err)
		assert.Equal(t, cloudstorage.RunVerifying, got.State)
		assert.Equal(t, "checking the set again soon", got.Message)
		require.NotNil(t, got.ClaimUntil)
		assert.True(t, got.ClaimUntil.Equal(t0.Add(time.Hour)))
		require.NotNil(t, got.VerifyingSince)
		assert.True(t, got.VerifyingSince.Equal(t0), "the server's time the check began")
		ok, err = bs.ClaimRun(a, run.ID, []string{cloudstorage.RunVerifying}, t0.Add(2*time.Hour), t0.Add(30*time.Minute))
		require.NoError(t, err)
		assert.False(t, ok, "not before the retry")
		ok, err = bs.ClaimRun(a, run.ID, []string{cloudstorage.RunVerifying}, t0.Add(2*time.Hour), t0.Add(61*time.Minute))
		require.NoError(t, err)
		require.True(t, ok)
		got, err = bs.GetRun(a, run.ID)
		require.NoError(t, err)
		assert.True(t, got.VerifyingSince.Equal(t0), "kept when checked again")
		jobs, err := bs.EndedJobs(a)
		require.NoError(t, err)
		assert.Empty(t, jobs, "still open")

		// pausing ends it; a paused backup isn't run
		_, err = bs.SetPaused(a, bk.ID, true, t0.Add(2*time.Hour), "admin")
		require.NoError(t, err)
		got, err = bs.GetRun(a, run.ID)
		require.NoError(t, err)
		assert.Equal(t, cloudstorage.RunFailed, got.State)
		assert.Equal(t, "the backup was paused", got.Message)
		assert.ErrorIs(t, bs.RequestRun(a, &cloudstorage.BackupRun{BackupID: bk.ID, RequestedAt: t0.Add(3 * time.Hour)}), cloudstorage.ErrBackupPaused)
		jobs, err = bs.EndedJobs(a)
		require.NoError(t, err)
		require.Len(t, jobs, 1)
		assert.Equal(t, "jid-1", jobs[0].JobJID)
		none, err := bs.EndedJobs(b)
		require.NoError(t, err)
		assert.Empty(t, none)
		require.NoError(t, bs.JobDone(a, run.ID))
		jobs, err = bs.EndedJobs(a)
		require.NoError(t, err)
		assert.Empty(t, jobs)

		// changing what a backup copies ends its open run
		p, err := bs.SetPaused(a, bk.ID, false, t0.Add(4*time.Hour), "admin")
		require.NoError(t, err)
		run2 := &cloudstorage.BackupRun{BackupID: bk.ID, RequestedAt: t0.Add(5 * time.Hour)}
		require.NoError(t, bs.RequestRun(a, run2))
		renamed := *p
		renamed.Name, renamed.UpdatedAt = "Other", t0.Add(6*time.Hour)
		ok, err = bs.UpdateBackup(a, &renamed)
		require.NoError(t, err)
		require.True(t, ok)
		got, err = bs.GetRun(a, run2.ID)
		require.NoError(t, err)
		assert.Equal(t, cloudstorage.RunRequested, got.State, "a name doesn't change the run")
		changed := renamed
		changed.Pattern, changed.UpdatedAt = "*.bak", t0.Add(7*time.Hour)
		ok, err = bs.UpdateBackup(a, &changed)
		require.NoError(t, err)
		require.True(t, ok)
		got, err = bs.GetRun(a, run2.ID)
		require.NoError(t, err)
		assert.Equal(t, cloudstorage.RunFailed, got.State)
		assert.Contains(t, got.Message, "pattern changed")
		jobs, err = bs.EndedJobs(a)
		require.NoError(t, err)
		assert.Empty(t, jobs, "Run now has no job")
	})

	t.Run("sets that share objects and partial deletions", func(t *testing.T) {
		r, l := setup(t)
		bs := r.Backups
		bk := NewBackup("c1", l.ID, "b/", 3)
		require.NoError(t, bs.InsertBackup(a, bk))
		// sets A and A/full of one backup list the same object
		recordObjs := func(name string, made time.Time, objs []cloudstorage.BackupObject) *cloudstorage.BackupSet {
			t.Helper()
			run := &cloudstorage.BackupRun{BackupID: bk.ID, RequestedAt: made}
			require.NoError(t, bs.RequestRun(a, run))
			claim := made.Add(time.Hour)
			ok, err := bs.ClaimRun(a, run.ID, []string{cloudstorage.RunRequested}, claim, made)
			require.NoError(t, err)
			require.True(t, ok)
			set := &cloudstorage.BackupSet{Name: name, Bucket: l.Bucket, Prefix: l.Prefix + bk.Prefix, MadeAt: made,
				CompletedAt: made.Add(time.Minute), Files: int64(len(objs)), Bytes: 100}
			ok, _, err = bs.RecordSet(a, run.ID, claim, set, objs)
			require.NoError(t, err)
			require.True(t, ok)
			return set
		}
		p := l.Prefix + bk.Prefix
		shared := cloudstorage.BackupObject{Name: p + "A/full/x", Generation: 7, Size: 50}
		own := cloudstorage.BackupObject{Name: p + "A/y", Generation: 8, Size: 50}
		setA := recordObjs("A", t0, []cloudstorage.BackupObject{shared, own})
		setFull := recordObjs("A/full", t0.Add(time.Hour), []cloudstorage.BackupObject{shared, {Name: p + "A/full/z", Generation: 9, Size: 50}})
		got, err := bs.SharedObjects(a, setA.ID)
		require.NoError(t, err)
		assert.Equal(t, []cloudstorage.BackupObject{shared}, got)
		got, err = bs.SharedObjects(a, setFull.ID)
		require.NoError(t, err)
		assert.Equal(t, []cloudstorage.BackupObject{shared}, got)
		none, err := bs.SharedObjects(b, setA.ID)
		require.NoError(t, err)
		assert.Empty(t, none)

		// sets are newest by when the server recorded them
		sets, err := bs.ListSets(a, bk.ID)
		require.NoError(t, err)
		require.Len(t, sets, 2)
		assert.Equal(t, "A/full", sets[0].Name)

		// a set of which an object was deleted is deleted to the end, even when kept again
		bk.KeepLatest = 1
		bk.UpdatedAt = t0.Add(2 * time.Hour)
		ok, err := bs.UpdateBackup(a, bk)
		require.NoError(t, err)
		require.True(t, ok)
		now := t0.Add(3 * time.Hour)
		ret, err := bs.ApplyRetention(a, bk.ID, "", now)
		require.NoError(t, err)
		require.Equal(t, []string{setA.ID}, ret.Delete)
		got, err = bs.SharedObjects(a, setFull.ID)
		require.NoError(t, err)
		assert.Empty(t, got, "a set being deleted doesn't keep objects")
		got, err = bs.SharedObjects(a, setA.ID)
		require.NoError(t, err)
		assert.Equal(t, []cloudstorage.BackupObject{shared}, got)
		page, err := bs.SetObjectsPage(a, setFull.ID, 1)
		require.NoError(t, err)
		assert.Equal(t, []cloudstorage.BackupObject{shared}, page, "by name")
		s, err := bs.ClaimSetDeletion(a, setA.ID, now.Add(time.Minute), now)
		require.NoError(t, err)
		require.NotNil(t, s)
		assert.False(t, s.Partial)
		require.NoError(t, bs.ObjectDeleted(a, setA.ID, own))
		_, err = bs.EndSetDeletion(a, setA.ID, now.Add(time.Minute), "gcs: 403", now.Add(time.Minute), now)
		require.NoError(t, err)
		bk.KeepLatest = 3
		bk.UpdatedAt = t0.Add(4 * time.Hour)
		ok, err = bs.UpdateBackup(a, bk)
		require.NoError(t, err)
		require.True(t, ok)
		s, err = bs.ClaimSetDeletion(a, setA.ID, now.Add(time.Hour), now.Add(30*time.Minute))
		require.NoError(t, err)
		require.NotNil(t, s, "not complete again")
		assert.True(t, s.Partial)
		assert.Equal(t, cloudstorage.SetDeleting, states(t, bs, bk.ID)["A"][:len(cloudstorage.SetDeleting)])
		// the shared object is only forgotten; then A/full has it alone
		require.NoError(t, bs.ObjectDeleted(a, setA.ID, shared))
		deleted, err := bs.EndSetDeletion(a, setA.ID, now.Add(time.Hour), "", now, now.Add(30*time.Minute))
		require.NoError(t, err)
		assert.True(t, deleted)
		got, err = bs.SharedObjects(a, setFull.ID)
		require.NoError(t, err)
		assert.Empty(t, got)
	})

	t.Run("objects gone and sets being deleted", func(t *testing.T) {
		r, l := setup(t)
		bs := r.Backups
		bk := NewBackup("c1", l.ID, "b/", 1)
		require.NoError(t, bs.InsertBackup(a, bk))
		p := l.Prefix + bk.Prefix
		shared := cloudstorage.BackupObject{Name: p + "X/o", Generation: 1, Size: 1}
		rec := func(name string, at time.Time, objs ...cloudstorage.BackupObject) (*cloudstorage.BackupRun, *cloudstorage.BackupSet, bool, bool) {
			t.Helper()
			run := &cloudstorage.BackupRun{BackupID: bk.ID, RequestedAt: at}
			require.NoError(t, bs.RequestRun(a, run))
			ok, err := bs.ClaimRun(a, run.ID, []string{cloudstorage.RunRequested}, at.Add(time.Hour), at)
			require.NoError(t, err)
			require.True(t, ok)
			set := &cloudstorage.BackupSet{Name: name, Bucket: l.Bucket, Prefix: p, MadeAt: at, CompletedAt: at, Files: int64(len(objs)), Bytes: 1}
			ok, dup, err := bs.RecordSet(a, run.ID, at.Add(time.Hour), set, objs)
			require.NoError(t, err)
			return run, set, ok, dup
		}
		_, x, _, _ := rec("X", t0, shared)
		_, y, _, _ := rec("X/full", t0.Add(time.Hour), shared, cloudstorage.BackupObject{Name: p + "X/full/z", Generation: 2, Size: 1})
		_, z, _, _ := rec("Z", t0.Add(2*time.Hour), cloudstorage.BackupObject{Name: p + "Z/z", Generation: 3, Size: 1})
		now := t0.Add(3 * time.Hour)
		ret, err := bs.ApplyRetention(a, bk.ID, "", now)
		require.NoError(t, err)
		assert.ElementsMatch(t, []string{x.ID, y.ID}, ret.Delete)

		// deleted with X: forgotten in X/full too, which is partial then
		require.NoError(t, bs.ObjectGone(a, x.ID, shared))
		for _, id := range []string{x.ID, y.ID} {
			objs, err := bs.SetObjects(a, id)
			require.NoError(t, err)
			for _, o := range objs {
				assert.NotEqual(t, shared, o)
			}
		}
		bk.KeepLatest = 5
		bk.UpdatedAt = now
		ok, err := bs.UpdateBackup(a, bk)
		require.NoError(t, err)
		require.True(t, ok)
		s, err := bs.ClaimSetDeletion(a, y.ID, now.Add(time.Hour), now)
		require.NoError(t, err)
		require.NotNil(t, s, "partial: deleted to the end")
		assert.True(t, s.Partial)
		zo, err := bs.SetObjects(a, z.ID)
		require.NoError(t, err)
		assert.Len(t, zo, 1)

		// a set being deleted isn't recorded again
		run, _, ok, dup := rec("X/full", now.Add(time.Minute), shared)
		assert.True(t, ok)
		assert.True(t, dup)
		got, err := bs.GetRun(a, run.ID)
		require.NoError(t, err)
		assert.Equal(t, cloudstorage.RunFailed, got.State)
		assert.Equal(t, cloudstorage.MsgSetDeleting, got.Message)
	})

	t.Run("a setting changed after the decision keeps the set", func(t *testing.T) {
		r, l := setup(t)
		bs := r.Backups
		bk := NewBackup("c1", l.ID, "b/", 1)
		require.NoError(t, bs.InsertBackup(a, bk))
		record(t, bs, l, bk, "s0", t0, 100)
		s1 := record(t, bs, l, bk, "s1", t0.Add(24*time.Hour), 100)
		now := t0.Add(48 * time.Hour)
		ret, err := bs.ApplyRetention(a, bk.ID, "", now)
		require.NoError(t, err)
		require.Len(t, ret.Delete, 1)
		got, err := bs.GetBackup(a, bk.ID)
		require.NoError(t, err)
		got.KeepLatest, got.UpdatedAt = 2, now
		_, err = bs.UpdateBackup(a, got)
		require.NoError(t, err)
		claimed, err := bs.ClaimSetDeletion(a, ret.Delete[0], now.Add(time.Minute), now)
		require.NoError(t, err)
		assert.Nil(t, claimed)
		assert.Equal(t, map[string]string{"s0": "complete/latest", "s1": "complete/latest"}, states(t, bs, bk.ID))
		_ = s1
	})

	t.Run("a changed location keeps the set", func(t *testing.T) {
		r, l := setup(t)
		bs := r.Backups
		bk := NewBackup("c1", l.ID, "b/", 1)
		require.NoError(t, bs.InsertBackup(a, bk))
		record(t, bs, l, bk, "s0", t0, 100)
		record(t, bs, l, bk, "s1", t0.Add(24*time.Hour), 100)
		now := t0.Add(48 * time.Hour)
		ret, err := bs.ApplyRetention(a, bk.ID, "", now)
		require.NoError(t, err)
		require.Len(t, ret.Delete, 1)
		other := NewAddOnly("Other", "example-other")
		require.NoError(t, r.Storage.InsertLocation(a, other))
		got, err := bs.GetBackup(a, bk.ID)
		require.NoError(t, err)
		got.LocationID, got.UpdatedAt = other.ID, now
		_, err = bs.UpdateBackup(a, got)
		require.NoError(t, err)
		claimed, err := bs.ClaimSetDeletion(a, ret.Delete[0], now.Add(time.Minute), now)
		require.NoError(t, err)
		assert.Nil(t, claimed)
		sets, err := bs.ListSets(a, bk.ID)
		require.NoError(t, err)
		for _, s := range sets {
			assert.NotEqual(t, cloudstorage.SetDeleting, s.State, s.Name)
		}
		ret, err = bs.ApplyRetention(a, bk.ID, "", now)
		require.NoError(t, err)
		assert.Empty(t, ret.Delete, "sets of another place are never decided on")
	})

	t.Run("smaller sets and alerts", func(t *testing.T) {
		r, l := setup(t)
		bs := r.Backups
		bk := NewBackup("c1", l.ID, "b/", 1)
		require.NoError(t, bs.InsertBackup(a, bk))
		record(t, bs, l, bk, "s0", t0, 1000)
		ok, err := bs.MarkLate(a, bk.ID, t0.Add(36*time.Hour), t0.Add(37*time.Hour))
		require.NoError(t, err)
		assert.True(t, ok)
		ok, err = bs.MarkLate(a, bk.ID, t0.Add(36*time.Hour), t0.Add(38*time.Hour))
		require.NoError(t, err)
		assert.False(t, ok, "once per incident")
		small := record(t, bs, l, bk, "s1", t0.Add(48*time.Hour), 100)
		assert.Equal(t, cloudstorage.SetSmaller, small.State)
		got, err := bs.GetBackup(a, bk.ID)
		require.NoError(t, err)
		assert.Nil(t, got.LateSince, "sets arrive again")
		now := t0.Add(49 * time.Hour)
		alerts, err := bs.PendingAlerts(a, now)
		require.NoError(t, err)
		var kinds []string
		for _, al := range alerts {
			kinds = append(kinds, al.Kind)
		}
		assert.ElementsMatch(t, []string{cloudstorage.AlertLate, cloudstorage.AlertSmaller, cloudstorage.AlertAgain}, kinds)
		// claimed by one process at a time: claimed ones aren't pending until the claim ends
		var wins atomic.Int32
		var wg sync.WaitGroup
		for range 6 {
			wg.Add(1)
			go func() {
				defer wg.Done()
				won, err := bs.ClaimAlert(a, alerts[0].ID, now.Add(10*time.Minute), now)
				assert.NoError(t, err)
				if won {
					wins.Add(1)
				}
			}()
		}
		wg.Wait()
		assert.Equal(t, int32(1), wins.Load())
		pending, err := bs.PendingAlerts(a, now)
		require.NoError(t, err)
		assert.Len(t, pending, 2)
		pending, err = bs.PendingAlerts(a, now.Add(10*time.Minute))
		require.NoError(t, err)
		assert.Len(t, pending, 3, "a claim that ended: pending again (the mail failed)")
		for _, al := range alerts {
			require.NoError(t, bs.AlertSent(a, al.ID, t0.Add(50*time.Hour)))
		}
		won, err := bs.ClaimAlert(a, alerts[0].ID, now.Add(time.Hour), now.Add(time.Hour))
		require.NoError(t, err)
		assert.False(t, won, "sent")
		alerts, err = bs.PendingAlerts(a, now)
		require.NoError(t, err)
		assert.Empty(t, alerts)

		ret, err := bs.ApplyRetention(a, bk.ID, "", t0.Add(50*time.Hour))
		require.NoError(t, err)
		assert.True(t, ret.Blocked)
		assert.Empty(t, ret.Delete)
		ok, err = bs.Accept(a, bk.ID)
		require.NoError(t, err)
		assert.True(t, ok)
		ok, err = bs.Accept(a, bk.ID)
		require.NoError(t, err)
		assert.False(t, ok)
		ret, err = bs.ApplyRetention(a, bk.ID, "", t0.Add(50*time.Hour))
		require.NoError(t, err)
		assert.Len(t, ret.Delete, 1)

		p, err := bs.SetPaused(a, bk.ID, true, t0, "admin")
		require.NoError(t, err)
		require.True(t, p.Paused)
		ok, err = bs.MarkLate(a, bk.ID, t0, t0)
		require.NoError(t, err)
		assert.False(t, ok, "paused")
	})
}

func ptr[T any](v T) *T { return &v }
