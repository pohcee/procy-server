package cloudstorage_test

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/server/cloudstorage"
	"github.com/pohcee/procy-server/server/cloudstorage/storetest"
	"github.com/pohcee/procy-server/server/cluster"
	"github.com/pohcee/procy-server/share/i18n"
	"github.com/pohcee/procy-server/share/storage"
	"github.com/pohcee/procy-server/share/storage/gcs/gcstest"
	"github.com/pohcee/procy-server/share/tenant"
)

// clock is a time tests move.
type clock struct {
	mu  sync.Mutex
	now time.Time
}

func (c *clock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *clock) set(t time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = t
}

// tenantA is a standalone server of tenant a.
type tenantA struct{ cluster.Standalone }

func (tenantA) Tenants(context.Context) ([]tenant.ID, error) { return []tenant.ID{"a"}, nil }

type fakeHooks struct {
	mu      sync.Mutex
	ended   []cloudstorage.BackupRun
	deleted []string
}

func (h *fakeHooks) RunEnded(_ context.Context, _ *cloudstorage.Backup, r *cloudstorage.BackupRun) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.ended = append(h.ended, *r)
}

func (h *fakeHooks) SetDeleted(_ context.Context, _ *cloudstorage.Backup, s *cloudstorage.BackupSet) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.deleted = append(h.deleted, s.Name)
}

type fakeMailer struct {
	mu       sync.Mutex
	subjects []string
	fail     error
}

func (m *fakeMailer) MailAdmins(_ context.Context, _ tenant.ID, mail func(l i18n.Lang) (string, string)) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.fail != nil {
		return m.fail
	}
	subject, body := mail(i18n.English)
	m.subjects = append(m.subjects, subject)
	_ = body
	return nil
}

func (m *fakeMailer) sent() []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]string(nil), m.subjects...)
}

type backupHarness struct {
	*harness
	f      *gcstest.Fake
	svc    *cloudstorage.Service
	clock  *clock
	hooks  *fakeHooks
	mailer *fakeMailer
	b      *cloudstorage.Backup
	store  cloudstorage.BackupStore
}

// newBackupHarness: backup Nightly of c1 into an add-only location with a key of the fake, kept as keep.
func newBackupHarness(t *testing.T, keepWeekly, keepLatest, alertAfterH int) *backupHarness {
	t.Helper()
	f := gcstest.New(t)
	f.UseForAuth(t)
	h := newHarness(t)
	bh := &backupHarness{harness: h, f: f, clock: &clock{now: time.Date(2026, 12, 28, 1, 0, 0, 0, time.UTC)}, hooks: &fakeHooks{},
		mailer: &fakeMailer{}, store: h.store.Backups()}
	var err error
	bh.svc, err = cloudstorage.NewService(context.Background(), cloudstorage.Options{Store: h.store, Vault: h.vault, Devices: h.devs,
		Pusher: h.pusher, Google: cloudstorage.GCS{Endpoint: f.URL}, Buckets: cloudstorage.GCS{Endpoint: f.URL},
		Backups: bh.store, BackupHooks: bh.hooks, BackupMailer: bh.mailer, Now: bh.clock.Now, Cluster: tenantA{}})
	require.NoError(t, err)
	l := storetest.NewAddOnly("Vault", f.Bucket)
	l.Secret = "enc:" + string(f.ServiceAccountKeyJSON())
	require.NoError(t, h.store.InsertLocation(ctxA, l))
	b := storetest.NewBackup("c1", l.ID, "web-01/nightly/", keepLatest)
	b.KeepWeekly, b.AlertAfterH = keepWeekly, alertAfterH
	b.CreatedAt = bh.clock.Now()
	require.NoError(t, bh.store.InsertBackup(ctxA, b))
	bh.b = b
	return bh
}

// request asks for a run at the clock's time.
func (bh *backupHarness) request(t *testing.T) *cloudstorage.BackupRun {
	t.Helper()
	r := &cloudstorage.BackupRun{BackupID: bh.b.ID, ClientID: "c1", RequestedAt: bh.clock.Now(), RequestedBy: "schedule"}
	require.NoError(t, bh.store.RequestRun(ctxA, r))
	return r
}

// upload puts set name with files (name -> content) in the bucket as a device does.
func (bh *backupHarness) upload(name string, files map[string]string) (n, size int64) {
	for f, data := range files {
		bh.f.PutObject("procy/web-01/nightly/"+name+"/"+f, []byte(data), time.Time{})
		n++
		size += int64(len(data))
	}
	return n, size
}

// run asks for a run at at, uploads set name and reports it uploaded.
func (bh *backupHarness) run(t *testing.T, at time.Time, name string) *cloudstorage.BackupRun {
	t.Helper()
	bh.clock.set(at)
	r := bh.request(t)
	n, size := bh.upload(name, map[string]string{"db.bak": strings.Repeat("x", 100), "logs/1.trn": "trn"})
	bh.clock.set(at.Add(20 * time.Minute))
	bh.svc.ProcessBackup(ctxA, "c1", bh.b.ID, &storage.BackupRun{Requested: r.RequestedAt, State: storage.BackupUploaded, Set: name,
		MadeAt: at.Add(-time.Hour), Files: n, Bytes: size, Finished: bh.clock.Now()})
	got, err := bh.store.GetRun(ctxA, r.ID)
	require.NoError(t, err)
	return got
}

func (bh *backupHarness) states(t *testing.T) map[string]string {
	t.Helper()
	sets, err := bh.store.ListSets(ctxA, bh.b.ID)
	require.NoError(t, err)
	out := map[string]string{}
	for _, s := range sets {
		out[s.Name] = s.State
	}
	return out
}

func (bh *backupHarness) inBucket() []string {
	seen := map[string]bool{}
	for _, n := range bh.f.Names() {
		rest := strings.TrimPrefix(n, "procy/web-01/nightly/")
		seen[strings.SplitN(rest, "/", 2)[0]] = true
	}
	var out []string
	for s := range seen {
		out = append(out, s)
	}
	sort.Strings(out)
	return out
}

// mwf are 7 Monday, Wednesday and Friday runs from 2026-12-28 at 02:00.
func mwf() []time.Time {
	var out []time.Time
	for d := time.Date(2026, 12, 28, 2, 0, 0, 0, time.UTC); len(out) < 7; d = d.AddDate(0, 0, 1) {
		switch d.Weekday() {
		case time.Monday, time.Wednesday, time.Friday:
			out = append(out, d)
		}
	}
	return out
}

// The first real deployment: Monday, Wednesday and Friday, keep_latest 6, keep_weekly 0. The seventh complete set
// removes only the oldest, from the bucket too.
func TestBackupKeepLatestSix(t *testing.T) {
	bh := newBackupHarness(t, 0, 6, 96)
	var names []string
	for i, at := range mwf() {
		name := at.Format("2006-01-02") + "_nightly"
		names = append(names, name)
		r := bh.run(t, at, name)
		require.Equal(t, cloudstorage.RunSucceeded, r.State, r.Message)
		assert.Equal(t, int64(2), r.Files)
		if i < 6 {
			assert.Len(t, bh.inBucket(), i+1, "nothing deleted before the seventh")
		}
	}
	assert.Equal(t, names[1:], bh.inBucket(), "only the oldest is gone")
	st := bh.states(t)
	assert.Equal(t, cloudstorage.SetDeleted, st[names[0]])
	for _, n := range names[1:] {
		assert.Equal(t, cloudstorage.SetComplete, st[n], n)
	}
	assert.Equal(t, []string{names[0]}, bh.hooks.deleted)
	assert.Len(t, bh.hooks.ended, 7)
	assert.Contains(t, cloudstorage.RunSummary(&bh.hooks.ended[6]), names[6]+": 2 files, 103 B")
}

// A failed run, or one whose set isn't all in the bucket, removes nothing.
func TestBackupFailedRemovesNothing(t *testing.T) {
	bh := newBackupHarness(t, 0, 6, 0)
	days := mwf()
	for _, at := range days[:6] {
		require.Equal(t, cloudstorage.RunSucceeded, bh.run(t, at, at.Format("2006-01-02")).State)
	}
	before := bh.inBucket()
	require.Len(t, before, 6)

	// the device says it failed
	bh.clock.set(days[6])
	r := bh.request(t)
	bh.svc.ProcessBackup(ctxA, "c1", bh.b.ID, &storage.BackupRun{Requested: r.RequestedAt, State: storage.BackupFailed, Message: "the set changed"})
	got, err := bh.store.GetRun(ctxA, r.ID)
	require.NoError(t, err)
	assert.Equal(t, cloudstorage.RunFailed, got.State)
	assert.Equal(t, "the set changed", got.Message)
	assert.Equal(t, before, bh.inBucket())

	// the device says uploaded, but a file is missing in the bucket
	bh.clock.set(days[6].Add(time.Hour))
	r = bh.request(t)
	n, size := bh.upload("incomplete", map[string]string{"db.bak": "data"})
	bh.svc.ProcessBackup(ctxA, "c1", bh.b.ID, &storage.BackupRun{Requested: r.RequestedAt, State: storage.BackupUploaded, Set: "incomplete",
		MadeAt: days[6], Files: n + 1, Bytes: size + 10})
	got, err = bh.store.GetRun(ctxA, r.ID)
	require.NoError(t, err)
	assert.Equal(t, cloudstorage.RunFailed, got.State)
	assert.Contains(t, got.Message, "the bucket has 1 files")
	assert.NotContains(t, bh.states(t), "incomplete", "not recorded")
	assert.Len(t, bh.inBucket(), 7, "nothing deleted, the incomplete set stays")

	// a set name that doesn't match the pattern
	bh.store2Pattern(t, "????-??-??")
	r = bh.request(t)
	bh.upload("other", map[string]string{"a": "a"})
	bh.svc.ProcessBackup(ctxA, "c1", bh.b.ID, &storage.BackupRun{Requested: r.RequestedAt, State: storage.BackupUploaded, Set: "other",
		MadeAt: days[6], Files: 1, Bytes: 1})
	got, err = bh.store.GetRun(ctxA, r.ID)
	require.NoError(t, err)
	assert.Equal(t, cloudstorage.RunFailed, got.State)
	assert.Contains(t, got.Message, "pattern")
	assert.Empty(t, bh.hooks.deleted)
}

func (bh *backupHarness) store2Pattern(t *testing.T, pattern string) {
	t.Helper()
	b, err := bh.store.GetBackup(ctxA, bh.b.ID)
	require.NoError(t, err)
	b.Pattern = pattern
	ok, err := bh.store.UpdateBackup(ctxA, b)
	require.NoError(t, err)
	require.True(t, ok)
	bh.clock.set(bh.clock.Now().Add(time.Minute))
}

// alert_after_h 96 doesn't fire over a weekend of Monday, Wednesday and Friday runs, but does when Monday's is missed.
func TestBackupLateNotOverWeekend(t *testing.T) {
	bh := newBackupHarness(t, 0, 6, 96)
	fri := time.Date(2027, 1, 1, 2, 0, 0, 0, time.UTC)
	require.Equal(t, time.Friday, fri.Weekday())
	require.Equal(t, cloudstorage.RunSucceeded, bh.run(t, fri, "2027-01-01").State)

	for _, at := range []time.Time{fri.AddDate(0, 0, 1), fri.AddDate(0, 0, 2), fri.Add(3*24*time.Hour + 21*time.Hour)} {
		bh.clock.set(at)
		bh.svc.BackupWork(ctxA)
	}
	assert.Empty(t, bh.mailer.sent(), "Monday 23:00 is 93 hours after Friday's set")

	// Monday's run made it: still not late on Tuesday
	mon := fri.AddDate(0, 0, 3)
	require.Equal(t, cloudstorage.RunSucceeded, bh.run(t, mon, "2027-01-04").State)
	bh.clock.set(mon.AddDate(0, 0, 1).Add(time.Hour))
	bh.svc.BackupWork(ctxA)
	assert.Empty(t, bh.mailer.sent())

	// nothing after Monday: late on Friday morning, mailed once
	bh.clock.set(mon.Add(97 * time.Hour))
	bh.svc.BackupWork(ctxA)
	bh.clock.set(mon.Add(98 * time.Hour))
	bh.svc.BackupWork(ctxA)
	require.Equal(t, []string{"Backup Nightly on web-01 is late"}, bh.mailer.sent())

	// a set again: "works again", once
	require.Equal(t, cloudstorage.RunSucceeded, bh.run(t, mon.Add(99*time.Hour), "2027-01-08").State)
	bh.svc.BackupWork(ctxA)
	bh.svc.BackupWork(ctxA)
	assert.Equal(t, []string{"Backup Nightly on web-01 is late", "Backup Nightly on web-01 works again"}, bh.mailer.sent())
}

// An alert that can't be mailed waits for the next round, and survives a restart (another service on the store).
func TestBackupAlertNotLost(t *testing.T) {
	bh := newBackupHarness(t, 0, 6, 24)
	bh.mailer.fail = fmt.Errorf("smtp down")
	bh.clock.set(bh.clock.Now().Add(25 * time.Hour))
	bh.svc.BackupWork(ctxA)
	assert.Empty(t, bh.mailer.sent())

	m := &fakeMailer{}
	again, err := cloudstorage.NewService(context.Background(), cloudstorage.Options{Store: bh.harness.store, Devices: bh.devs,
		Pusher: bh.pusher, Backups: bh.store, BackupMailer: m, Now: bh.clock.Now, Cluster: tenantA{}})
	require.NoError(t, err)
	again.BackupWork(ctxA)
	again.BackupWork(ctxA)
	assert.Equal(t, []string{"Backup Nightly on web-01 is late"}, m.sent())
}

// Reports that come twice, or at once from two processes, record one set; deletions run once.
func TestBackupDuplicateReports(t *testing.T) {
	bh := newBackupHarness(t, 0, 1, 0)
	require.Equal(t, cloudstorage.RunSucceeded, bh.run(t, time.Date(2026, 12, 28, 2, 0, 0, 0, time.UTC), "first").State)

	at := time.Date(2026, 12, 30, 2, 0, 0, 0, time.UTC)
	bh.clock.set(at)
	r := bh.request(t)
	n, size := bh.upload("second", map[string]string{"db.bak": strings.Repeat("y", 100)})
	rep := &storage.BackupRun{Requested: r.RequestedAt, State: storage.BackupUploaded, Set: "second", MadeAt: at, Files: n, Bytes: size}
	other, err := cloudstorage.NewService(context.Background(), cloudstorage.Options{Store: bh.harness.store, Vault: bh.vault,
		Devices: bh.devs, Pusher: bh.pusher, Buckets: cloudstorage.GCS{Endpoint: bh.f.URL}, Backups: bh.store, BackupHooks: bh.hooks,
		Now: bh.clock.Now, Cluster: tenantA{}})
	require.NoError(t, err)
	var wg sync.WaitGroup
	for i := range 6 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			svc := bh.svc
			if i%2 == 1 {
				svc = other
			}
			svc.ProcessBackup(ctxA, "c1", bh.b.ID, rep)
		}()
	}
	wg.Wait()
	bh.svc.ProcessBackup(ctxA, "c1", bh.b.ID, rep)
	assert.Equal(t, map[string]string{"first": cloudstorage.SetDeleted, "second": cloudstorage.SetComplete}, bh.states(t))
	assert.Equal(t, []string{"second"}, bh.inBucket())
	assert.Equal(t, []string{"first"}, bh.hooks.deleted)
	ended := 0
	for _, e := range bh.hooks.ended {
		if e.ID == r.ID {
			ended++
		}
	}
	assert.Equal(t, 1, ended, "the run ends once")
}

// A deletion Google refuses is tried again later; folder objects don't count as files.
func TestBackupDeleteRetried(t *testing.T) {
	bh := newBackupHarness(t, 0, 1, 0)
	at := time.Date(2026, 12, 28, 2, 0, 0, 0, time.UTC)
	bh.clock.set(at)
	r := bh.request(t)
	bh.f.PutObject("procy/web-01/nightly/first/", nil, time.Time{})
	n, size := bh.upload("first", map[string]string{"a": "aa"})
	bh.svc.ProcessBackup(ctxA, "c1", bh.b.ID, &storage.BackupRun{Requested: r.RequestedAt, State: storage.BackupUploaded, Set: "first",
		MadeAt: at, Files: n, Bytes: size})
	got, err := bh.store.GetRun(ctxA, r.ID)
	require.NoError(t, err)
	require.Equal(t, cloudstorage.RunSucceeded, got.State, got.Message)
	objs, err := bh.store.ListSets(ctxA, bh.b.ID)
	require.NoError(t, err)
	require.Len(t, objs, 1)
	recorded, err := bh.store.SetObjects(ctxA, objs[0].ID)
	require.NoError(t, err)
	assert.Len(t, recorded, 2, "the folder object is recorded, to be deleted with the set")

	bh.f.Fail(gcstest.OpDelete, 1, 403)
	require.Equal(t, cloudstorage.RunSucceeded, bh.run(t, at.AddDate(0, 0, 2), "second").State)
	assert.Equal(t, cloudstorage.SetDeleting, bh.states(t)["first"])
	sets, err := bh.store.ListSets(ctxA, bh.b.ID)
	require.NoError(t, err)
	for _, s := range sets {
		if s.Name == "first" {
			assert.Contains(t, s.Message, "tried again later")
		}
	}
	bh.clock.set(bh.clock.Now().Add(time.Hour))
	bh.svc.BackupWork(ctxA)
	assert.Equal(t, cloudstorage.SetDeleted, bh.states(t)["first"])
	assert.Equal(t, []string{"second"}, bh.inBucket())
}

// Reports of other runs change nothing; running, nothing new; a run waits for its device.
func TestBackupRunStates(t *testing.T) {
	bh := newBackupHarness(t, 0, 1, 0)
	r := bh.request(t)
	bh.svc.ProcessBackup(ctxA, "c1", bh.b.ID, &storage.BackupRun{Requested: r.RequestedAt.Add(-time.Hour), State: storage.BackupFailed})
	got, _ := bh.store.GetRun(ctxA, r.ID)
	assert.Equal(t, cloudstorage.RunRequested, got.State, "a report of another run changes nothing")

	bh.svc.ProcessBackup(ctxA, "c1", bh.b.ID, &storage.BackupRun{Requested: r.RequestedAt, State: storage.BackupRunning, Set: "s1"})
	got, _ = bh.store.GetRun(ctxA, r.ID)
	assert.Equal(t, cloudstorage.RunRunning, got.State)
	assert.NotNil(t, got.StartedAt)
	bh.svc.ProcessBackup(ctxA, "c1", bh.b.ID, &storage.BackupRun{Requested: r.RequestedAt, State: storage.BackupRunning, Set: "s1",
		Message: "waiting to try again: the bucket answered 503"})
	got, _ = bh.store.GetRun(ctxA, r.ID)
	assert.Equal(t, cloudstorage.RunRunning, got.State, "still running while the device waits to try again")
	assert.Equal(t, "waiting to try again: the bucket answered 503", got.Message)
	bh.svc.ProcessBackup(ctxA, "c1", bh.b.ID, &storage.BackupRun{Requested: r.RequestedAt, State: storage.BackupNothingNew, Set: "s1"})
	got, _ = bh.store.GetRun(ctxA, r.ID)
	assert.Equal(t, cloudstorage.RunNothingNew, got.State)
	assert.Equal(t, "nothing new: s1 was copied before", cloudstorage.RunSummary(got))

	// a run waits for the device as long as it takes
	bh.clock.set(bh.clock.Now().Add(time.Hour))
	r = bh.request(t)
	bh.clock.set(bh.clock.Now().Add(72 * time.Hour))
	bh.svc.BackupWork(ctxA)
	got, _ = bh.store.GetRun(ctxA, r.ID)
	assert.Equal(t, cloudstorage.RunRequested, got.State)
}

// The server reads a stored report when told only that there is one (a device process stored it).
func TestBackupFromStoredReport(t *testing.T) {
	bh := newBackupHarness(t, 0, 1, 0)
	r := bh.request(t)
	n, size := bh.upload("s1", map[string]string{"a": "abc"})
	rep := storage.Report{Copies: []storage.CopyStatus{{ID: bh.b.ID, State: "idle", Backup: &storage.BackupRun{Requested: r.RequestedAt,
		State: storage.BackupUploaded, Set: "s1", MadeAt: bh.clock.Now(), Files: n, Bytes: size}}}}
	cloudstorage.SaveReport(ctxA, bh.harness.store, nil, nil, "c1", rep)
	bh.svc.ProcessBackup(ctxA, "", bh.b.ID, nil)
	got, err := bh.store.GetRun(ctxA, r.ID)
	require.NoError(t, err)
	assert.Equal(t, cloudstorage.RunSucceeded, got.State, got.Message)
}
