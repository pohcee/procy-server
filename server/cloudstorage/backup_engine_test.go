package cloudstorage_test

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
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
	"github.com/pohcee/procy-server/share/logger"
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
	fail    int // RunEnded calls that fail (a crash before the job was told)
}

func (h *fakeHooks) RunEnded(_ context.Context, _ *cloudstorage.Backup, r *cloudstorage.BackupRun) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.fail > 0 {
		h.fail--
		return fmt.Errorf("lost")
	}
	h.ended = append(h.ended, *r)
	return nil
}

func (h *fakeHooks) SetDeleted(_ context.Context, _ *cloudstorage.Backup, s *cloudstorage.BackupSet) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.deleted = append(h.deleted, s.Name)
}

// fakeMailer mails admins administrators (1 when 0), of which failing fail.
type fakeMailer struct {
	mu       sync.Mutex
	subjects []string
	calls    int
	fail     error
	admins   int
	failing  int
	onMail   func()
}

func (m *fakeMailer) MailAdmins(_ context.Context, _ tenant.ID, mail func(l i18n.Lang) (string, string)) (int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.calls++
	if m.onMail != nil {
		m.onMail()
	}
	if m.fail != nil {
		return 0, m.fail
	}
	subject, _ := mail(i18n.English)
	sent := max(m.admins, 1) - m.failing
	for range sent {
		m.subjects = append(m.subjects, subject)
	}
	if m.failing > 0 {
		return sent, fmt.Errorf("%d addresses failed", m.failing)
	}
	return sent, nil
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
	log    string
}

// newBackupHarness: backup Nightly of c1 into an add-only location with a key of the fake, kept as keep.
func newBackupHarness(t *testing.T, keepWeekly, keepLatest, alertAfterH int) *backupHarness {
	t.Helper()
	f := gcstest.New(t)
	f.UseForAuth(t)
	h := newHarness(t)
	c1 := h.devs.get("c1")
	c1.StorageVersion = storage.VersionBackup
	h.devs.set("c1", c1)
	bh := &backupHarness{harness: h, f: f, clock: &clock{now: time.Date(2026, 12, 28, 1, 0, 0, 0, time.UTC)}, hooks: &fakeHooks{},
		mailer: &fakeMailer{}, store: h.store.Backups(), log: filepath.Join(t.TempDir(), "log")}
	out := logger.NewLogOutput(bh.log)
	require.NoError(t, out.Start())
	t.Cleanup(out.Shutdown)
	var err error
	bh.svc, err = cloudstorage.NewService(context.Background(), cloudstorage.Options{Store: h.store, Vault: h.vault, Devices: h.devs,
		Pusher: h.pusher, Google: cloudstorage.GCS{Endpoint: f.URL}, Buckets: cloudstorage.GCS{Endpoint: f.URL},
		Backups: bh.store, BackupHooks: bh.hooks, BackupMailer: bh.mailer, Now: bh.clock.Now, Cluster: tenantA{},
		Log: logger.NewLogger("cloud-storage", out, logger.LogLevelDebug)})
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

// work does a round of the periodic work and waits for the checks it started.
func (bh *backupHarness) work() {
	bh.svc.BackupWork(ctxA)
	bh.svc.WaitBackups()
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
		bh.work()
	}
	assert.Empty(t, bh.mailer.sent(), "Monday 23:00 is 93 hours after Friday's set")

	// Monday's run made it: still not late on Tuesday
	mon := fri.AddDate(0, 0, 3)
	require.Equal(t, cloudstorage.RunSucceeded, bh.run(t, mon, "2027-01-04").State)
	bh.clock.set(mon.AddDate(0, 0, 1).Add(time.Hour))
	bh.work()
	assert.Empty(t, bh.mailer.sent())

	// nothing after Monday: late on Friday morning, mailed once
	bh.clock.set(mon.Add(97 * time.Hour))
	bh.work()
	bh.clock.set(mon.Add(98 * time.Hour))
	bh.work()
	require.Equal(t, []string{"Backup Nightly on web-01 is late"}, bh.mailer.sent())

	// a set again: "works again", once
	require.Equal(t, cloudstorage.RunSucceeded, bh.run(t, mon.Add(99*time.Hour), "2027-01-08").State)
	bh.work()
	bh.work()
	assert.Equal(t, []string{"Backup Nightly on web-01 is late", "Backup Nightly on web-01 works again"}, bh.mailer.sent())
}

// An alert that can't be mailed waits for the next round, and survives a restart (another service on the store).
func TestBackupAlertNotLost(t *testing.T) {
	bh := newBackupHarness(t, 0, 6, 24)
	bh.mailer.fail = fmt.Errorf("smtp down")
	bh.clock.set(bh.clock.Now().Add(25 * time.Hour))
	bh.work()
	assert.Empty(t, bh.mailer.sent())

	bh.clock.set(bh.clock.Now().Add(10 * time.Minute)) // the failed claim ends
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
	bh.work()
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
	bh.work()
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

// report sends rep for run r of the harness's backup.
func (bh *backupHarness) report(r *cloudstorage.BackupRun, rep storage.BackupRun) *cloudstorage.BackupRun {
	rep.Requested = r.RequestedAt
	bh.svc.ProcessBackup(ctxA, "c1", bh.b.ID, &rep)
	got, _ := bh.store.GetRun(ctxA, r.ID)
	return got
}

// saveStatus stores rep as the device's status of the backup, as a device process does.
func (bh *backupHarness) saveStatus(r *cloudstorage.BackupRun, rep storage.BackupRun) {
	rep.Requested = r.RequestedAt
	cloudstorage.SaveReport(ctxA, bh.harness.store, nil, nil, "c1", storage.Report{Copies: []storage.CopyStatus{{ID: bh.b.ID,
		State: "idle", Backup: &rep}}})
}

// A set the device dates in 2099, and runs dated in later weeks, decide nothing: sets are ordered by when the
// server found them complete, made_at is stored as at most that, and the set just recorded stays.
func TestBackupDeviceTimesNotTrusted(t *testing.T) {
	bh := newBackupHarness(t, 0, 2, 0)
	days := mwf()
	bh.clock.set(days[0])
	r := bh.request(t)
	n, size := bh.upload("future", map[string]string{"a": "aa"})
	got := bh.report(r, storage.BackupRun{State: storage.BackupUploaded, Set: "future", MadeAt: time.Date(2099, 1, 1, 0, 0, 0, 0, time.UTC),
		Files: n, Bytes: size})
	require.Equal(t, cloudstorage.RunSucceeded, got.State, got.Message)
	sets, err := bh.store.ListSets(ctxA, bh.b.ID)
	require.NoError(t, err)
	require.Len(t, sets, 1)
	assert.False(t, sets[0].MadeAt.After(sets[0].CompletedAt), "never a time to come")

	// later sets dated in later weeks still: the 2099 one is the oldest by completion and goes
	for i, at := range days[1:3] {
		bh.clock.set(at)
		r := bh.request(t)
		name := fmt.Sprintf("s%d", i)
		n, size := bh.upload(name, map[string]string{"a": "aa"})
		got := bh.report(r, storage.BackupRun{State: storage.BackupUploaded, Set: name, MadeAt: at.AddDate(0, 0, 7*(5-i)), Files: n, Bytes: size})
		require.Equal(t, cloudstorage.RunSucceeded, got.State, got.Message)
	}
	assert.Equal(t, map[string]string{"future": cloudstorage.SetDeleted, "s0": cloudstorage.SetComplete, "s1": cloudstorage.SetComplete},
		bh.states(t))
	assert.Equal(t, []string{"s0", "s1"}, bh.inBucket())
}

// A check that fails for a passing reason (the vault is locked) keeps the run verifying with a message; the periodic
// work checks again and records the set. A mismatch fails at once; passing errors fail after verifyGiveUp.
func TestBackupCheckRetried(t *testing.T) {
	bh := newBackupHarness(t, 0, 2, 0)
	r := bh.request(t)
	n, size := bh.upload("s1", map[string]string{"a": "aa"})
	rep := storage.BackupRun{State: storage.BackupUploaded, Set: "s1", MadeAt: bh.clock.Now(), Files: n, Bytes: size,
		Finished: bh.clock.Now()}
	bh.vault.locked = true
	got := bh.report(r, rep)
	bh.vault.locked = false
	assert.Equal(t, cloudstorage.RunVerifying, got.State)
	assert.Contains(t, got.Message, "checking the set again soon")
	bh.saveStatus(r, rep)
	bh.work()
	got, _ = bh.store.GetRun(ctxA, r.ID)
	assert.Equal(t, cloudstorage.RunVerifying, got.State, "not before the retry")
	bh.clock.set(bh.clock.Now().Add(3 * time.Minute))
	bh.work()
	got, _ = bh.store.GetRun(ctxA, r.ID)
	assert.Equal(t, cloudstorage.RunSucceeded, got.State, got.Message)

	bh.clock.set(bh.clock.Now().Add(time.Hour))
	r = bh.request(t)
	bh.upload("s2", map[string]string{"a": "aa"})
	got = bh.report(r, storage.BackupRun{State: storage.BackupUploaded, Set: "s2", MadeAt: bh.clock.Now(), Files: 2, Bytes: 4})
	assert.Equal(t, cloudstorage.RunFailed, got.State)

	bh.clock.set(bh.clock.Now().Add(time.Hour))
	r = bh.request(t)
	bh.upload("s3", map[string]string{"a": "aa"})
	// the device's clock is two days ahead: the day counts by the server's clock
	rep = storage.BackupRun{State: storage.BackupUploaded, Set: "s3", MadeAt: bh.clock.Now(), Files: 1, Bytes: 2,
		Finished: bh.clock.Now().Add(48 * time.Hour)}
	bh.vault.locked = true
	require.Equal(t, cloudstorage.RunVerifying, bh.report(r, rep).State)
	bh.clock.set(bh.clock.Now().Add(25 * time.Hour))
	got = bh.report(r, rep)
	bh.vault.locked = false
	assert.Equal(t, cloudstorage.RunFailed, got.State)
	assert.Contains(t, got.Message, "couldn't be checked for")

	// two days behind: still checked again, not failed at once
	bh.clock.set(bh.clock.Now().Add(time.Hour))
	r = bh.request(t)
	bh.upload("s4", map[string]string{"a": "aa"})
	rep = storage.BackupRun{State: storage.BackupUploaded, Set: "s4", MadeAt: bh.clock.Now(), Files: 1, Bytes: 2,
		Finished: bh.clock.Now().Add(-48 * time.Hour)}
	bh.vault.locked = true
	got = bh.report(r, rep)
	bh.vault.locked = false
	assert.Equal(t, cloudstorage.RunVerifying, got.State, got.Message)
}

// nothing_new of a set the server never recorded (the run that copied it ended otherwise) checks and records it.
func TestBackupNothingNewRecords(t *testing.T) {
	bh := newBackupHarness(t, 0, 2, 0)
	r := bh.request(t)
	n, size := bh.upload("s1", map[string]string{"a": "aa", "b": "b"})
	got := bh.report(r, storage.BackupRun{State: storage.BackupNothingNew, Set: "s1", MadeAt: bh.clock.Now(), Files: n, Bytes: size})
	assert.Equal(t, cloudstorage.RunSucceeded, got.State, got.Message)
	assert.Equal(t, map[string]string{"s1": cloudstorage.SetComplete}, bh.states(t))

	bh.clock.set(bh.clock.Now().Add(time.Hour))
	r = bh.request(t)
	got = bh.report(r, storage.BackupRun{State: storage.BackupNothingNew, Set: "s1", MadeAt: bh.clock.Now(), Files: n, Bytes: size})
	assert.Equal(t, cloudstorage.RunNothingNew, got.State, "recorded: nothing to do")
}

// No run stays open for good: a paused backup, a refusal, an old client or a changed backup end it.
func TestBackupRunsEnd(t *testing.T) {
	bh := newBackupHarness(t, 0, 2, 0)
	r := bh.request(t)
	_, err := bh.store.SetPaused(ctxA, bh.b.ID, true, bh.clock.Now(), "admin")
	require.NoError(t, err)
	got, _ := bh.store.GetRun(ctxA, r.ID)
	assert.Equal(t, cloudstorage.RunFailed, got.State)
	assert.Equal(t, "the backup was paused", got.Message)
	assert.ErrorIs(t, bh.store.RequestRun(ctxA, &cloudstorage.BackupRun{BackupID: bh.b.ID, RequestedAt: bh.clock.Now()}),
		cloudstorage.ErrBackupPaused)
	_, err = bh.store.SetPaused(ctxA, bh.b.ID, false, bh.clock.Now(), "admin")
	require.NoError(t, err)

	// the device refused it after the run was asked for
	bh.clock.set(bh.clock.Now().Add(time.Minute))
	r = bh.request(t)
	bh.clock.set(bh.clock.Now().Add(time.Minute))
	require.NoError(t, bh.harness.store.SaveAccepts(ctxA, "c1", []cloudstorage.Status{{Kind: cloudstorage.KindCopy, ID: bh.b.ID,
		Accept: []byte(`{"id":"` + bh.b.ID + `","refused":"config","message":"the bucket isn't in allowed_buckets"}`)}}))
	bh.work()
	got, _ = bh.store.GetRun(ctxA, r.ID)
	assert.Equal(t, cloudstorage.RunFailed, got.State)
	assert.Contains(t, got.Message, "allowed_buckets")
	require.NoError(t, bh.harness.store.SaveAccepts(ctxA, "c1", []cloudstorage.Status{{Kind: cloudstorage.KindCopy, ID: bh.b.ID,
		Accept: []byte(`{"id":"` + bh.b.ID + `","ok":true}`)}}))

	// the client is too old
	bh.clock.set(bh.clock.Now().Add(time.Minute))
	r = bh.request(t)
	c1 := bh.devs.get("c1")
	c1.StorageVersion = 1
	bh.devs.set("c1", c1)
	bh.work()
	got, _ = bh.store.GetRun(ctxA, r.ID)
	assert.Equal(t, cloudstorage.RunFailed, got.State)
	assert.Contains(t, got.Message, "too old")
	c1.StorageVersion = storage.VersionBackup
	bh.devs.set("c1", c1)

	// the backup changed under it
	bh.clock.set(bh.clock.Now().Add(time.Minute))
	r = bh.request(t)
	bh.store2Pattern(t, "*_nightly")
	got, _ = bh.store.GetRun(ctxA, r.ID)
	assert.Equal(t, cloudstorage.RunFailed, got.State)
	assert.Contains(t, got.Message, "changed during the run")
}

// A set A whose objects a later set A/full also recorded (the pattern changed) is deleted without them.
func TestBackupSharedObjectsKept(t *testing.T) {
	bh := newBackupHarness(t, 0, 1, 0)
	r := bh.request(t)
	bh.f.PutObject("procy/web-01/nightly/A/db.bak", []byte("aa"), time.Time{})
	bh.f.PutObject("procy/web-01/nightly/A/full/x", []byte("bbb"), time.Time{})
	got := bh.report(r, storage.BackupRun{State: storage.BackupUploaded, Set: "A", MadeAt: bh.clock.Now(), Files: 2, Bytes: 5})
	require.Equal(t, cloudstorage.RunSucceeded, got.State, got.Message)

	bh.store2Pattern(t, "*/*")
	r = bh.request(t)
	got = bh.report(r, storage.BackupRun{State: storage.BackupUploaded, Set: "A/full", MadeAt: bh.clock.Now(), Files: 1, Bytes: 3})
	require.Equal(t, cloudstorage.RunSucceeded, got.State, got.Message)
	st := bh.states(t)
	assert.Equal(t, cloudstorage.SetDeleted, st["A"])
	assert.Equal(t, cloudstorage.SetComplete, st["A/full"])
	_, _, ok := bh.f.Object("procy/web-01/nightly/A/full/x")
	assert.True(t, ok, "A/full's object stays")
	_, _, ok = bh.f.Object("procy/web-01/nightly/A/db.bak")
	assert.False(t, ok)
}

// A set of which files were deleted is never complete again, even when it would be kept now: its deletion is
// finished.
func TestBackupPartialDeletionFinished(t *testing.T) {
	bh := newBackupHarness(t, 0, 1, 0)
	r := bh.request(t)
	bh.upload("s1", map[string]string{"a": "a", "b": "b"})
	require.Equal(t, cloudstorage.RunSucceeded, bh.report(r, storage.BackupRun{State: storage.BackupUploaded, Set: "s1",
		MadeAt: bh.clock.Now(), Files: 2, Bytes: 2}).State)
	bh.clock.set(bh.clock.Now().Add(time.Hour))
	r = bh.request(t)
	bh.upload("s2", map[string]string{"a": "a", "b": "b"})
	bh.f.Fail(gcstest.OpDelete, 1, 403) // one is deleted, the other isn't
	require.Equal(t, cloudstorage.RunSucceeded, bh.report(r, storage.BackupRun{State: storage.BackupUploaded, Set: "s2",
		MadeAt: bh.clock.Now(), Files: 2, Bytes: 2}).State)
	require.Equal(t, cloudstorage.SetDeleting, bh.states(t)["s1"])

	b, err := bh.store.GetBackup(ctxA, bh.b.ID)
	require.NoError(t, err)
	b.KeepLatest = 10
	ok, err := bh.store.UpdateBackup(ctxA, b)
	require.NoError(t, err)
	require.True(t, ok)
	bh.clock.set(bh.clock.Now().Add(time.Hour))
	bh.work()
	assert.Equal(t, cloudstorage.SetDeleted, bh.states(t)["s1"])
	assert.Equal(t, []string{"s2"}, bh.inBucket())
}

// A round deletes at most maxDeletesPerRound (500) objects; the rest go in the next rounds.
func TestBackupDeletionsBounded(t *testing.T) {
	bh := newBackupHarness(t, 0, 1, 0)
	r := bh.request(t)
	files := map[string]string{}
	for i := range 700 {
		files[fmt.Sprintf("f%03d", i)] = "x"
	}
	n, size := bh.upload("big", files)
	require.Equal(t, cloudstorage.RunSucceeded, bh.report(r, storage.BackupRun{State: storage.BackupUploaded, Set: "big",
		MadeAt: bh.clock.Now(), Files: n, Bytes: size}).State)
	bh.clock.set(bh.clock.Now().Add(time.Hour))
	r = bh.request(t)
	bh.upload("small", map[string]string{"a": strings.Repeat("a", 700)})
	require.Equal(t, cloudstorage.RunSucceeded, bh.report(r, storage.BackupRun{State: storage.BackupUploaded, Set: "small",
		MadeAt: bh.clock.Now(), Files: 1, Bytes: 700}).State)
	assert.Equal(t, cloudstorage.SetDeleting, bh.states(t)["big"], "500 of 700 deleted")
	assert.Equal(t, 201, len(bh.f.Names()))
	bh.work()
	assert.Equal(t, cloudstorage.SetDeleted, bh.states(t)["big"])
	assert.Equal(t, []string{"small"}, bh.inBucket())
}

// An alert that reached some administrators is sent, once; a schedule's job whose end was lost is told later.
func TestBackupAlertsAndJobs(t *testing.T) {
	bh := newBackupHarness(t, 0, 6, 24)
	bh.mailer.admins, bh.mailer.failing = 3, 1
	bh.clock.set(bh.clock.Now().Add(25 * time.Hour))
	bh.work()
	bh.clock.set(bh.clock.Now().Add(time.Hour))
	bh.work()
	assert.Len(t, bh.mailer.sent(), 2, "two of three, and not again to all")
	assert.Equal(t, 1, bh.mailer.calls)

	bh.hooks.fail = 1
	r := &cloudstorage.BackupRun{BackupID: bh.b.ID, ClientID: "c1", RequestedAt: bh.clock.Now(), RequestedBy: "schedule", JobID: "mj", JobJID: "j1"}
	require.NoError(t, bh.store.RequestRun(ctxA, r))
	bh.report(r, storage.BackupRun{State: storage.BackupFailed, Message: "no set"})
	assert.Empty(t, bh.hooks.ended, "lost")
	open, err := bh.store.EndedJobs(ctxA)
	require.NoError(t, err)
	require.Len(t, open, 1)
	bh.work()
	require.Len(t, bh.hooks.ended, 1)
	assert.Equal(t, cloudstorage.RunFailed, bh.hooks.ended[0].State)
	open, err = bh.store.EndedJobs(ctxA)
	require.NoError(t, err)
	assert.Empty(t, open)
}

// nothing_new of a set that isn't in the backup's place any more (its folder changed) ends nothing_new, with a
// message; a set that is there with other counts still fails.
func TestBackupNothingNewNotHere(t *testing.T) {
	bh := newBackupHarness(t, 0, 2, 0)
	r := bh.request(t)
	got := bh.report(r, storage.BackupRun{State: storage.BackupNothingNew, Set: "s1", MadeAt: bh.clock.Now(), Files: 2, Bytes: 3})
	assert.Equal(t, cloudstorage.RunNothingNew, got.State, got.Message)
	assert.Equal(t, cloudstorage.MsgNotHere, got.Message)
	assert.Empty(t, bh.states(t))

	bh.clock.set(bh.clock.Now().Add(time.Hour))
	r = bh.request(t)
	bh.upload("s2", map[string]string{"a": "aa"})
	got = bh.report(r, storage.BackupRun{State: storage.BackupNothingNew, Set: "s2", MadeAt: bh.clock.Now(), Files: 2, Bytes: 3})
	assert.Equal(t, cloudstorage.RunFailed, got.State)
	assert.Contains(t, got.Message, "the bucket has 1 files")
}

// Two sets being deleted that share an object both go, with it; a set being deleted isn't recorded again.
func TestBackupDeletingSets(t *testing.T) {
	bh := newBackupHarness(t, 0, 1, 0)
	bh.f.PutObject("procy/web-01/nightly/A/db.bak", []byte("aa"), time.Time{})
	bh.f.PutObject("procy/web-01/nightly/A/full/x", []byte("bbb"), time.Time{})
	r := bh.request(t)
	require.Equal(t, cloudstorage.RunSucceeded, bh.report(r, storage.BackupRun{State: storage.BackupUploaded, Set: "A",
		MadeAt: bh.clock.Now(), Files: 2, Bytes: 5}).State)
	bh.store2Pattern(t, "*/*")
	bh.clock.set(bh.clock.Now().Add(time.Hour))
	r = bh.request(t)
	require.Equal(t, cloudstorage.RunSucceeded, bh.report(r, storage.BackupRun{State: storage.BackupUploaded, Set: "A/full",
		MadeAt: bh.clock.Now(), Files: 1, Bytes: 3}).State)
	bh.f.Fail(gcstest.OpDelete, 5, 403) // A stays deleting, holding the shared object
	bh.clock.set(bh.clock.Now().Add(time.Hour))
	r = bh.request(t)
	bh.upload("B/full", map[string]string{"y": "yy"})
	require.Equal(t, cloudstorage.RunSucceeded, bh.report(r, storage.BackupRun{State: storage.BackupUploaded, Set: "B/full",
		MadeAt: bh.clock.Now(), Files: 1, Bytes: 2}).State)
	st := bh.states(t)
	require.Equal(t, cloudstorage.SetDeleting, st["A/full"])

	// A/full again while it is being deleted: not recorded again
	bh.clock.set(bh.clock.Now().Add(time.Minute))
	r = bh.request(t)
	got := bh.report(r, storage.BackupRun{State: storage.BackupUploaded, Set: "A/full", MadeAt: bh.clock.Now(), Files: 1, Bytes: 3})
	assert.Equal(t, cloudstorage.RunFailed, got.State)
	assert.Equal(t, cloudstorage.MsgSetDeleting, got.Message)

	for range 6 {
		bh.clock.set(bh.clock.Now().Add(25 * time.Hour))
		bh.work()
	}
	st = bh.states(t)
	assert.Equal(t, cloudstorage.SetDeleted, st["A"])
	assert.Equal(t, cloudstorage.SetDeleted, st["A/full"])
	_, _, ok := bh.f.Object("procy/web-01/nightly/A/full/x")
	assert.False(t, ok, "shared only by sets being deleted: deleted")
	assert.Equal(t, []string{"B"}, bh.inBucket())
}

// Alerts and late backups come before deletions in a round; a server without email says so once.
func TestBackupAlertsBeforeDeletions(t *testing.T) {
	bh := newBackupHarness(t, 0, 1, 24)
	r := bh.request(t)
	bh.upload("s1", map[string]string{"a": "a"})
	require.Equal(t, cloudstorage.RunSucceeded, bh.report(r, storage.BackupRun{State: storage.BackupUploaded, Set: "s1",
		MadeAt: bh.clock.Now(), Files: 1, Bytes: 1}).State)
	bh.clock.set(bh.clock.Now().Add(time.Hour))
	r = bh.request(t)
	bh.upload("s2", map[string]string{"a": "a"})
	bh.f.Fail(gcstest.OpDelete, 1, 403)
	require.Equal(t, cloudstorage.RunSucceeded, bh.report(r, storage.BackupRun{State: storage.BackupUploaded, Set: "s2",
		MadeAt: bh.clock.Now(), Files: 1, Bytes: 1}).State)
	require.Equal(t, cloudstorage.SetDeleting, bh.states(t)["s1"])

	deletes := bh.f.Calls(gcstest.OpDelete)
	atMail := -1
	bh.mailer.onMail = func() { atMail = bh.f.Calls(gcstest.OpDelete) }
	bh.mailer.fail = cloudstorage.ErrNoEmail
	bh.clock.set(bh.clock.Now().Add(25 * time.Hour))
	bh.work()
	assert.Equal(t, deletes, atMail, "the alert came first")
	assert.Equal(t, cloudstorage.SetDeleted, bh.states(t)["s1"])
	for range 3 {
		bh.clock.set(bh.clock.Now().Add(15 * time.Minute))
		bh.work()
	}
	assert.Equal(t, 4, bh.mailer.calls, "tried again each claim")
	logs, err := os.ReadFile(bh.log)
	require.NoError(t, err)
	assert.Equal(t, 1, strings.Count(string(logs), "alerts wait until it does"), string(logs))
	pending, err := bh.store.PendingAlerts(ctxA, bh.clock.Now().Add(time.Hour))
	require.NoError(t, err)
	assert.Len(t, pending, 1, "kept")
}
