package procystorage_test

import (
	"bytes"
	"context"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/server/metering"
	"github.com/pohcee/procy-server/server/procystorage"
	"github.com/pohcee/procy-server/share/i18n"
	"github.com/pohcee/procy-server/share/storage/gcs/gcstest"
	"github.com/pohcee/procy-server/share/tenant"
)

func procyTenant(s string) tenant.ID { return tenant.ID(s) }

type staticSource struct{ cfg procystorage.Config }

func (s staticSource) Token(context.Context) (string, error) { return "source-token", nil }
func (s staticSource) Bucket() string                        { return s.cfg.Bucket }
func (s staticSource) Prefix(tid tenant.ID) string           { return s.cfg.OrgPrefix(tid) }

type fakeFeatures struct {
	mu    sync.Mutex
	off   map[tenant.ID]bool
	limit map[tenant.ID]int64
}

func (f *fakeFeatures) ProcyStorage(_ context.Context, tid tenant.ID) (bool, *int64, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if l, ok := f.limit[tid]; ok {
		return !f.off[tid], &l, nil
	}
	return !f.off[tid], nil, nil
}

type mail struct {
	tid           tenant.ID
	subject, body string
}

type fakeMailer struct {
	mu    sync.Mutex
	mails []mail
}

func (m *fakeMailer) MailAdmins(_ context.Context, tid tenant.ID, f func(l i18n.Lang) (string, string)) error {
	s, b := f(i18n.English)
	m.mu.Lock()
	m.mails = append(m.mails, mail{tid, s, b})
	m.mu.Unlock()
	return nil
}

func (m *fakeMailer) subjects(tid tenant.ID) []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []string
	for _, x := range m.mails {
		if x.tid == tid {
			out = append(out, x.subject)
		}
	}
	return out
}

type entry struct {
	tid     tenant.ID
	gone    bool
	action  string
	details map[string]any
}

type fakeAudit struct {
	mu      sync.Mutex
	entries []entry
}

func (a *fakeAudit) Audit(_ context.Context, tid tenant.ID, gone bool, action string, details map[string]any) {
	a.mu.Lock()
	a.entries = append(a.entries, entry{tid, gone, action, details})
	a.mu.Unlock()
}

func (a *fakeAudit) actions(tid tenant.ID) []string {
	a.mu.Lock()
	defer a.mu.Unlock()
	var out []string
	for _, e := range a.entries {
		if e.tid == tid {
			out = append(out, e.action)
		}
	}
	return out
}

// fakeUsage adds each record once, by key, as ingest_usage does; gauges keep the highest value.
type fakeUsage struct {
	mu     sync.Mutex
	keys   map[string]bool
	values map[tenant.ID]map[metering.Metric]int64
	writes int
}

func (u *fakeUsage) WriteUsage(_ context.Context, recs []metering.Record) error {
	u.mu.Lock()
	defer u.mu.Unlock()
	u.writes++
	for _, r := range recs {
		if u.keys[r.Key] {
			continue
		}
		u.keys[r.Key] = true
		for _, d := range r.Deltas {
			if u.values[r.Tenant] == nil {
				u.values[r.Tenant] = map[metering.Metric]int64{}
			}
			if metering.IsGauge(d.Metric) {
				u.values[r.Tenant][d.Metric] = max(u.values[r.Tenant][d.Metric], d.Value)
			} else {
				u.values[r.Tenant][d.Metric] += d.Value
			}
		}
	}
	return nil
}

func (u *fakeUsage) get(tid tenant.ID, m metering.Metric) int64 {
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.values[tid][m]
}

type env struct {
	svc      *procystorage.Service
	store    procystorage.Store
	bucket   *gcstest.Fake
	logs     *gcstest.Fake
	features *fakeFeatures
	mailer   *fakeMailer
	audit    *fakeAudit
	usage    *fakeUsage
	full     *fullCalls
	// sharedOn: shared storage of the organization is on in Procy storage (true unless set); sharedOnErr fails the
	// check
	sharedMu    sync.Mutex
	sharedOn    map[tenant.ID]bool
	sharedCalls int
	sharedHook  func(calls int) // called with each check's number, before it answers
	sharedOnErr error

	mu  sync.Mutex
	now time.Time
}

type fullCalls struct {
	mu    sync.Mutex
	calls []string
}

func (f *fullCalls) add(_ context.Context, tid tenant.ID, full bool) {
	f.mu.Lock()
	f.calls = append(f.calls, fmt.Sprintf("%s:%v", tid, full))
	f.mu.Unlock()
}

func (f *fullCalls) list() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.calls...)
}

func (e *env) clock() time.Time {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.now
}

func (e *env) advance(d time.Duration) {
	e.mu.Lock()
	e.now = e.now.Add(d)
	e.mu.Unlock()
}

const testLimit = 1000

func newEnv(t *testing.T, mod ...func(o *procystorage.Options)) *env {
	t.Helper()
	e := &env{store: newSQLiteStore(t), bucket: gcstest.New(t), logs: gcstest.New(t), features: &fakeFeatures{off: map[tenant.ID]bool{},
		limit: map[tenant.ID]int64{}}, mailer: &fakeMailer{}, audit: &fakeAudit{},
		usage: &fakeUsage{keys: map[string]bool{}, values: map[tenant.ID]map[metering.Metric]int64{}}, full: &fullCalls{},
		sharedOn: map[tenant.ID]bool{}, now: time.Now().UTC().Truncate(time.Second)}
	e.logs.Bucket = "example-procy-logs"
	cfg := procystorage.Config{Bucket: e.bucket.Bucket, Prefix: "orgs/", DefaultLimit: testLimit, LogsBucket: e.logs.Bucket,
		AgentKey: procystorage.AgentKey("test-secret")}
	o := procystorage.Options{Config: cfg, Store: e.store, Source: staticSource{cfg}, Bucket: procystorage.GCSBucket{C: e.bucket.Client(t)},
		Logs: procystorage.GCSLogs{C: e.logs.Client(t)}, Features: e.features, Mailer: e.mailer, Audit: e.audit, Usage: e.usage,
		SharedOn: e.isSharedOn, Now: e.clock}
	for _, m := range mod {
		m(&o)
	}
	svc, err := procystorage.NewService(o)
	require.NoError(t, err)
	svc.OnFull(e.full.add)
	e.svc = svc
	return e
}

func (e *env) isSharedOn(_ context.Context, tid tenant.ID) (bool, error) {
	e.sharedMu.Lock()
	e.sharedCalls++
	n, hook := e.sharedCalls, e.sharedHook
	e.sharedMu.Unlock()
	if hook != nil {
		hook(n)
	}
	e.sharedMu.Lock()
	defer e.sharedMu.Unlock()
	on, ok := e.sharedOn[tid]
	if !ok {
		on = true // by default the organizations use Procy storage
	}
	return on, e.sharedOnErr
}

func (e *env) setSharedOn(tid tenant.ID, on bool) {
	e.sharedMu.Lock()
	e.sharedOn[tid] = on
	e.sharedMu.Unlock()
}

func (e *env) put(name string, size int) {
	e.bucket.PutObject(name, bytes.Repeat([]byte("x"), size), e.clock())
}

func (e *env) state(t *testing.T, tid tenant.ID) procystorage.State {
	t.Helper()
	st, err := e.store.Get(context.Background(), tid)
	require.NoError(t, err)
	return st
}

func TestHourlyMeasureSetsFull(t *testing.T) {
	ctx := context.Background()
	e := newEnv(t)
	e.put("orgs/t1/a", 600)
	e.put("orgs/t1/docs/b", 500)
	e.put("orgs/t2/x", 10)
	e.put("other/y", 5000)
	e.put("orgs/t10/z", 2000)
	e.features.limit["t10"] = 5000

	require.NoError(t, e.svc.Measure(ctx))
	st, err := e.svc.Status(ctx, "t1")
	require.NoError(t, err)
	assert.Equal(t, int64(1100), st.Bytes)
	assert.Equal(t, int64(testLimit), st.LimitBytes)
	assert.True(t, st.Full)
	require.NotNil(t, st.MeasuredAt)
	full, err := e.svc.Full(ctx, "t1")
	require.NoError(t, err)
	assert.True(t, full, "shared storage tokens drop write access")
	assert.Equal(t, []string{"t1:true"}, e.full.list(), "devices are sent their settings again")
	assert.False(t, e.state(t, "t2").Full)
	assert.False(t, e.state(t, "t10").Full, "the operator's limit, not the default")
	assert.Equal(t, int64(2000), e.state(t, "t10").MeasuredBytes, "t1's folder is not t10's")
	assert.Equal(t, []string{"Procy storage is full"}, e.mailer.subjects("t1"))
	assert.Equal(t, []string{procystorage.ActionFull}, e.audit.actions("t1"))

	// metered as the day's highest value
	assert.Equal(t, int64(1100), e.usage.get("t1", metering.SharedStorageBytes))
	assert.Equal(t, int64(10), e.usage.get("t2", metering.SharedStorageBytes))

	// files deleted: under the limit again at the next measurement
	e.bucket.DeleteObject("orgs/t1/docs/b")
	e.advance(time.Hour)
	require.NoError(t, e.svc.Measure(ctx))
	assert.False(t, e.state(t, "t1").Full)
	assert.Equal(t, []string{"t1:true", "t1:false"}, e.full.list())
	assert.Equal(t, int64(1100), e.usage.get("t1", metering.SharedStorageBytes), "the day's highest stays")
}

func TestReportedBytesFlipFullEarly(t *testing.T) {
	ctx := context.Background()
	e := newEnv(t)
	e.put("orgs/t1/a", 500)
	require.NoError(t, e.svc.Measure(ctx))
	assert.False(t, e.state(t, "t1").Full)

	require.NoError(t, e.svc.AddWritten(ctx, "t1", 300))
	assert.False(t, e.state(t, "t1").Full)
	assert.Equal(t, []string{"Procy storage is almost full"}, e.mailer.subjects("t1"))
	require.NoError(t, e.svc.AddWritten(ctx, "t1", 250))
	st := e.state(t, "t1")
	assert.True(t, st.Full, "full before the next measurement")
	assert.Equal(t, int64(1050), st.Bytes())
	assert.Equal(t, []string{"t1:true"}, e.full.list())
	assert.Equal(t, []string{"Procy storage is almost full", "Procy storage is full"}, e.mailer.subjects("t1"))

	// the measurement counts what was really written: here the writes failed or were deleted
	require.NoError(t, e.svc.Measure(ctx))
	assert.False(t, e.state(t, "t1").Full)

	require.NoError(t, e.svc.AddWritten(ctx, "", 5000), "no organization: nothing")
	require.NoError(t, e.svc.AddWritten(ctx, "t1", -5))
}

func TestFullEmails80And100(t *testing.T) {
	ctx := context.Background()
	e := newEnv(t)
	measure := func(size int) {
		t.Helper()
		e.bucket.DeleteObject("orgs/t1/a")
		e.put("orgs/t1/a", size)
		require.NoError(t, e.svc.Measure(ctx))
	}
	measure(850)
	measure(860)
	assert.Equal(t, []string{"Procy storage is almost full"}, e.mailer.subjects("t1"), "once per crossing")
	measure(1000)
	measure(1200)
	assert.Equal(t, []string{"Procy storage is almost full", "Procy storage is full"}, e.mailer.subjects("t1"))
	measure(900) // back under the limit, but not 10% under: still full, no mail
	assert.True(t, e.state(t, "t1").Full)
	measure(100) // well under
	assert.Len(t, e.mailer.subjects("t1"), 2)
	measure(900) // a new crossing
	assert.Equal(t, []string{"Procy storage is almost full", "Procy storage is full", "Procy storage is almost full"}, e.mailer.subjects("t1"))
	e.mailer.mu.Lock()
	body := e.mailer.mails[0].body
	e.mailer.mu.Unlock()
	assert.Contains(t, body, "850 B")
	assert.Contains(t, body, "1.0 kB")
	assert.Contains(t, body, "t1")

	// straight over the limit: one mail, the full one
	e.put("orgs/t2/a", 5000)
	require.NoError(t, e.svc.Measure(ctx))
	assert.Equal(t, []string{"Procy storage is full"}, e.mailer.subjects("t2"))
}

// An organization near its limit that overwrites files: its reports (which only add up) find it full, the next
// measurement under the limit doesn't clear it, so nothing flaps every hour.
func TestNoFlappingNearLimit(t *testing.T) {
	ctx := context.Background()
	e := newEnv(t)
	e.put("orgs/t1/a", 950)
	require.NoError(t, e.svc.Measure(ctx))
	require.NoError(t, e.svc.AddWritten(ctx, "t1", 100))
	assert.True(t, e.state(t, "t1").Full)
	for range 3 {
		require.NoError(t, e.svc.Measure(ctx))
		require.NoError(t, e.svc.AddWritten(ctx, "t1", 100))
	}
	assert.True(t, e.state(t, "t1").Full)
	assert.Equal(t, []string{"t1:true"}, e.full.list())
	assert.Equal(t, []string{"Procy storage is almost full", "Procy storage is full"}, e.mailer.subjects("t1"))
	assert.Equal(t, []string{procystorage.ActionFull}, e.audit.actions("t1"))

	e.bucket.DeleteObject("orgs/t1/a")
	e.put("orgs/t1/a", 850)
	require.NoError(t, e.svc.Measure(ctx))
	assert.False(t, e.state(t, "t1").Full, "under 90%")
	assert.Len(t, e.mailer.subjects("t1"), 2, "still over 80%: not mailed again")
}

// goneStore knows deleted organizations, as the Postgres store does.
type goneStore struct {
	procystorage.Store
	gone map[tenant.ID]bool
}

func (g goneStore) Gone(_ context.Context, org tenant.ID) (bool, error) { return g.gone[org], nil }

// A folder of a deleted organization that its deletion missed is found by the measuring and scheduled.
func TestMeasureSchedulesFoldersOfDeletedOrganizations(t *testing.T) {
	ctx := context.Background()
	gs := goneStore{gone: map[tenant.ID]bool{"t9": true}}
	e := newEnv(t, func(o *procystorage.Options) {
		gs.Store = o.Store
		o.Store = gs
	})
	e.put("orgs/t9/late", 5000)
	e.put("orgs/t1/a", 10)
	require.NoError(t, e.svc.Measure(ctx))
	st := e.state(t, "t9")
	require.NotNil(t, st.DeleteAfter)
	assert.Equal(t, procystorage.ReasonOrganizationDeleted, st.DeleteReason)
	assert.False(t, st.Full)
	assert.Empty(t, e.mailer.subjects("t9"))
	assert.Zero(t, e.usage.get("t9", metering.SharedStorageBytes))
	assert.Nil(t, e.state(t, "t1").DeleteAfter)
}

// staleDue answers Due with what was due before a deletion was canceled.
type staleDue struct {
	procystorage.Store
	due []procystorage.State
}

func (s staleDue) Due(context.Context, time.Time) ([]procystorage.State, error) { return s.due, nil }

func TestDeleteDueSkipsCanceled(t *testing.T) {
	ctx := context.Background()
	sd := &staleDue{}
	e := newEnv(t, func(o *procystorage.Options) {
		sd.Store = o.Store
		o.Store = sd
	})
	e.put("orgs/t1/a", 10)
	require.NoError(t, e.svc.ScheduleDeletion(ctx, "t1", procystorage.ReasonTurnedOff))
	st := e.state(t, "t1")
	sd.due = []procystorage.State{st}
	require.NoError(t, e.svc.CancelDeletion(ctx, "t1"))
	e.advance(31 * 24 * time.Hour)
	require.NoError(t, e.svc.DeleteDue(ctx))
	assert.Equal(t, []string{"orgs/t1/a"}, e.bucket.Names(), "canceled meanwhile: kept")
}

func TestDeletionAfter30Days(t *testing.T) {
	ctx := context.Background()
	e := newEnv(t)
	e.put("orgs/t1/a", 10)
	e.put("orgs/t1/b/c", 10)
	e.put("orgs/t10/a", 10)
	e.put("orgs/t2/a", 10)
	start := e.clock()
	e.setSharedOn("t1", false)

	require.NoError(t, e.svc.ScheduleDeletion(ctx, "t1", procystorage.ReasonTurnedOff))
	st, err := e.svc.Status(ctx, "t1")
	require.NoError(t, err)
	require.NotNil(t, st.DeleteAfter)
	assert.True(t, start.Add(30*24*time.Hour).Equal(*st.DeleteAfter))
	assert.Equal(t, []string{procystorage.ActionDeleteSchedule}, e.audit.actions("t1"))

	e.advance(30*24*time.Hour - time.Minute)
	require.NoError(t, e.svc.DeleteDue(ctx))
	assert.Len(t, e.bucket.Names(), 4, "not yet")

	e.advance(time.Minute)
	require.NoError(t, e.svc.DeleteDue(ctx))
	assert.ElementsMatch(t, []string{"orgs/t10/a", "orgs/t2/a"}, e.bucket.Names(), "only t1's folder")
	assert.Equal(t, []string{procystorage.ActionDeleteSchedule, procystorage.ActionDelete}, e.audit.actions("t1"))
	e.audit.mu.Lock()
	last := e.audit.entries[len(e.audit.entries)-1]
	e.audit.mu.Unlock()
	assert.Equal(t, int64(2), last.details["files"])
	assert.False(t, last.gone)
	st, err = e.svc.Status(ctx, "t1")
	require.NoError(t, err)
	assert.Nil(t, st.DeleteAfter)
	assert.Zero(t, st.Bytes)

	require.NoError(t, e.svc.DeleteDue(ctx), "nothing more to do")
	assert.Len(t, e.audit.actions("t1"), 2)
}

func usageLog(rows ...string) []byte {
	head := `"time_micros","c_ip","c_ip_type","c_ip_region","cs_method","cs_uri","sc_status","cs_bytes","sc_bytes","time_taken_micros","cs_host","cs_referer","cs_user_agent","s_request_id","cs_operation","cs_bucket","cs_object"`
	return []byte(head + "\n" + strings.Join(rows, "\n") + "\n")
}

func logRow(at time.Time, method, uri string, scBytes int, bucket, object string) string {
	return logRowBy("procy/1.16.0", at, method, uri, scBytes, bucket, object)
}

func logRowBy(agent string, at time.Time, method, uri string, scBytes int, bucket, object string) string {
	return logRowStatus(agent, 200, at, method, uri, scBytes, bucket, object)
}

func logRowStatus(agent string, status int, at time.Time, method, uri string, scBytes int, bucket, object string) string {
	return fmt.Sprintf(`"%d","192.0.2.1","1","","%s","%s","%d","0","%d","1000","storage.googleapis.com","","%s","id","op","%s","%s"`,
		at.UnixMicro(), method, uri, status, scBytes, agent, bucket, object)
}

func TestUsageLogIngestOnce(t *testing.T) {
	ctx := context.Background()
	e := newEnv(t)
	b := e.bucket.Bucket
	h := e.clock().Truncate(time.Hour)
	e.logs.PutObject("example-procy_usage_2026_12_25_10_00_00_0001_v0", usageLog(
		logRow(h.Add(time.Minute), "GET", "/download/storage/v1/b/"+b+"/o/orgs%2Ft1%2Fa?alt=media", 1000, b, "orgs/t1/a"),
		logRow(h.Add(2*time.Minute), "GET", "/storage/v1/b/"+b+"/o?prefix=orgs%2Ft1%2Fdocs%2F&delimiter=%2F", 200, b, ""),
		logRow(h.Add(3*time.Minute), "GET", "/storage/v1/b/"+b+"/o/orgs%2Ft2%2Fx?alt=media", 50, b, "orgs/t2/x"),
		logRow(h.Add(61*time.Minute), "PUT", "/upload/storage/v1/b/"+b+"/o", 0, b, "orgs/t2/y"),
		logRow(h.Add(4*time.Minute), "GET", "/storage/v1/b/other/o/orgs%2Ft1%2Fa", 999, "other-bucket", "orgs/t1/a"),
		logRow(h.Add(5*time.Minute), "GET", "/storage/v1/b/"+b+"/o/shared%2Fa", 999, b, "shared/a"),
		logRow(h.Add(6*time.Minute), "GET", "/storage/v1/b/"+b+"/o?prefix=orgs%2F", 999, b, ""),
		// the server measuring t1's folder: not t1's use
		logRowBy(e.svc.Config().UserAgent()+" (gzip)", h.Add(7*time.Minute), "GET", "/storage/v1/b/"+b+"/o?prefix=orgs%2Ft1%2F", 5000, b, ""),
		// an object name written escaped
		logRow(h.Add(8*time.Minute), "GET", "/storage/v1/b/"+b+"/o/orgs%2Ft3%2Fa?alt=media", 30, b, "orgs%2Ft3%2Fa"),
		// older than metering takes: left out, the rest of t4's use is counted
		logRow(h.Add(-8*24*time.Hour), "GET", "/storage/v1/b/"+b+"/o/orgs%2Ft4%2Fa?alt=media", 99, b, "orgs/t4/a"),
		logRow(h.Add(9*time.Minute), "GET", "/storage/v1/b/"+b+"/o/orgs%2Ft4%2Fa?alt=media", 11, b, "orgs/t4/a"),
	), h)
	e.logs.PutObject("example_usage_logs_usage_2026_12_25_00_00_00_0003_v0.tmp", []byte("x"), h)
	e.logs.PutObject("example-procy_storage_2026_12_25_00_00_00_0002_v0", []byte(`"bucket","storage_byte_hours"`+"\n"), h)

	require.NoError(t, e.svc.IngestLogs(ctx))
	check := func() {
		t.Helper()
		assert.Equal(t, int64(1200), e.usage.get("t1", metering.SharedStorageDownloadBytes))
		assert.Equal(t, int64(2), e.usage.get("t1", metering.SharedStorageRequests))
		assert.Equal(t, int64(50), e.usage.get("t2", metering.SharedStorageDownloadBytes))
		assert.Equal(t, int64(2), e.usage.get("t2", metering.SharedStorageRequests), "two hours")
		assert.Equal(t, int64(30), e.usage.get("t3", metering.SharedStorageDownloadBytes))
		assert.Equal(t, int64(11), e.usage.get("t4", metering.SharedStorageDownloadBytes))
		assert.Equal(t, int64(1), e.usage.get("t4", metering.SharedStorageRequests))
	}
	check()
	writes := e.usage.writes

	require.NoError(t, e.svc.IngestLogs(ctx))
	check()
	assert.Equal(t, writes, e.usage.writes, "a counted log is not read again")

	// a node that lost the mark (it stopped after storing the records): the keys keep it counted once
	e2 := newEnv(t, func(o *procystorage.Options) {
		o.Logs = procystorage.GCSLogs{C: e.logs.Client(t)}
		o.Usage = e.usage
	})
	require.NoError(t, e2.svc.IngestLogs(ctx))
	check()
}

func TestParseUsageLog(t *testing.T) {
	cfg := procystorage.Config{Bucket: "example-procy", Prefix: "orgs/"}
	got, err := procystorage.ParseUsageLog(strings.NewReader(""), cfg)
	require.NoError(t, err)
	assert.Empty(t, got)
	_, err = procystorage.ParseUsageLog(strings.NewReader("\"a\",\"b\"\n1,2\n"), cfg)
	assert.Error(t, err, "not a usage log")
}

func TestJobsTakeLease(t *testing.T) {
	ctx := context.Background()
	held := false
	var names []string
	var ttls []time.Duration
	e := newEnv(t, func(o *procystorage.Options) {
		o.Lease = func(_ context.Context, name string, ttl time.Duration) (bool, error) {
			names, ttls = append(names, name), append(ttls, ttl)
			return held, nil
		}
	})
	e.put("orgs/t1/a", 10)
	require.NoError(t, e.svc.RunOnce(ctx))
	assert.Nil(t, e.state(t, "t1").MeasuredAt, "another node runs the jobs")

	held = true
	require.NoError(t, e.svc.RunOnce(ctx))
	assert.NotNil(t, e.state(t, "t1").MeasuredAt)
	assert.Equal(t, []string{procystorage.JobLease, procystorage.JobLease}, names)
	assert.Greater(t, ttls[0], procystorage.JobInterval, "held until after the next run")
}

func TestOrgDeletionSchedules(t *testing.T) {
	ctx := context.Background()
	e := newEnv(t)
	e.put("orgs/t1/a", 10)
	start := e.clock()

	require.NoError(t, e.svc.OrganizationDeleted(ctx, "t1"))
	st := e.state(t, "t1")
	require.NotNil(t, st.DeleteAfter)
	assert.True(t, start.Add(30*24*time.Hour).Equal(*st.DeleteAfter))
	assert.Equal(t, procystorage.ReasonOrganizationDeleted, st.DeleteReason)
	e.audit.mu.Lock()
	assert.True(t, e.audit.entries[0].gone, "the organization's own log goes with it")
	e.audit.mu.Unlock()

	require.NoError(t, e.svc.CancelDeletion(ctx, "t1"))
	e.setSharedOn("t1", true)
	require.NoError(t, e.svc.FeatureChanged(ctx, "t1", true))
	require.NoError(t, e.svc.Measure(ctx))
	assert.NotNil(t, e.state(t, "t1").DeleteAfter, "nothing cancels it")

	// its folder is not measured, limited or metered any more
	require.NoError(t, e.svc.Measure(ctx))
	assert.Zero(t, e.usage.get("t1", metering.SharedStorageBytes))

	e.advance(30 * 24 * time.Hour)
	require.NoError(t, e.svc.DeleteDue(ctx))
	assert.Empty(t, e.bucket.Names())
	assert.Equal(t, []string{procystorage.ActionDeleteSchedule, procystorage.ActionDelete}, e.audit.actions("t1"))

	// an organization that never kept anything is scheduled all the same: a token handed out before may still write
	require.NoError(t, e.svc.OrganizationDeleted(ctx, "t3"))
	assert.NotNil(t, e.state(t, "t3").DeleteAfter)
	assert.Error(t, e.svc.OrganizationDeleted(ctx, "a/b"))
}

func TestTurnOffSchedules(t *testing.T) {
	ctx := context.Background()
	e := newEnv(t)
	e.put("orgs/t1/a", 10)

	// the administrators turn shared storage off (or move it away from Procy storage), then use it again
	require.NoError(t, e.svc.ScheduleDeletion(ctx, "t1", procystorage.ReasonTurnedOff))
	first := e.state(t, "t1").DeleteAfter
	require.NotNil(t, first)
	e.advance(time.Hour)
	require.NoError(t, e.svc.ScheduleDeletion(ctx, "t1", procystorage.ReasonTurnedOff))
	assert.Equal(t, first, e.state(t, "t1").DeleteAfter, "the earlier date stays")
	require.NoError(t, e.svc.CancelDeletion(ctx, "t1"))
	assert.Nil(t, e.state(t, "t1").DeleteAfter)
	assert.Equal(t, []string{procystorage.ActionDeleteSchedule, procystorage.ActionDeleteCancel}, e.audit.actions("t1"))

	// the operator turns Procy storage off while shared storage is in it: scheduled (the features service mails); on
	// again: canceled
	e.setSharedOn("t1", true)
	e.features.off["t1"] = true
	require.NoError(t, e.svc.FeatureChanged(ctx, "t1", false))
	st := e.state(t, "t1")
	require.NotNil(t, st.DeleteAfter)
	assert.Equal(t, procystorage.ReasonFeatureOff, st.DeleteReason)
	assert.Empty(t, e.mailer.subjects("t1"), "no second email")
	enabled, err := e.svc.Enabled(ctx, "t1")
	require.NoError(t, err)
	assert.False(t, enabled)
	e.features.off["t1"] = false
	require.NoError(t, e.svc.FeatureChanged(ctx, "t1", true))
	assert.Nil(t, e.state(t, "t1").DeleteAfter)

	// turned off by the administrators: the operator turning the feature on doesn't keep the files
	e.setSharedOn("t1", false)
	require.NoError(t, e.svc.ScheduleDeletion(ctx, "t1", procystorage.ReasonTurnedOff))
	require.NoError(t, e.svc.FeatureChanged(ctx, "t1", true))
	assert.NotNil(t, e.state(t, "t1").DeleteAfter)
	// the operator turning it off as well keeps the first reason: using it again cancels
	require.NoError(t, e.svc.FeatureChanged(ctx, "t1", false))
	assert.Equal(t, procystorage.ReasonTurnedOff, e.state(t, "t1").DeleteReason)
	require.NoError(t, e.svc.CancelDeletion(ctx, "t1"))
	assert.Nil(t, e.state(t, "t1").DeleteAfter)
}

func TestLimitRaisedClearsFull(t *testing.T) {
	ctx := context.Background()
	e := newEnv(t)
	e.put("orgs/t1/a", 1500)
	require.NoError(t, e.svc.Measure(ctx))
	assert.True(t, e.state(t, "t1").Full)
	e.features.limit["t1"] = 10_000
	require.NoError(t, e.svc.FeatureChanged(ctx, "t1", true))
	assert.False(t, e.state(t, "t1").Full, "the operator raised the limit")
	assert.Equal(t, []string{"t1:true", "t1:false"}, e.full.list())
}

func TestFormatBytes(t *testing.T) {
	assert.Equal(t, "0 B", procystorage.FormatBytes(0))
	assert.Equal(t, "999 B", procystorage.FormatBytes(999))
	assert.Equal(t, "1.0 kB", procystorage.FormatBytes(1000))
	assert.Equal(t, "8.0 GB", procystorage.FormatBytes(8e9))
	assert.Equal(t, "1.5 TB", procystorage.FormatBytes(1.5e12))
}

// I1: a deletion still due is checked again just before the folder goes: an organization that uses Procy storage
// (the operator's switch on, shared storage on in it) keeps its files, whatever made the cancel get lost.
func TestDeleteDueKeepsFolderInUse(t *testing.T) {
	ctx := context.Background()
	e := newEnv(t)
	e.put("orgs/t1/a", 10)
	e.put("orgs/t2/a", 10)
	require.NoError(t, e.svc.ScheduleDeletion(ctx, "t1", procystorage.ReasonFeatureOff))
	require.NoError(t, e.svc.ScheduleDeletion(ctx, "t2", procystorage.ReasonTurnedOff))
	e.setSharedOn("t1", true) // the operator turned it on again, and the cancel failed
	e.setSharedOn("t2", true) // the administrators chose Procy storage again, and the cancel failed
	e.advance(31 * 24 * time.Hour)
	require.NoError(t, e.svc.DeleteDue(ctx))
	assert.ElementsMatch(t, []string{"orgs/t1/a", "orgs/t2/a"}, e.bucket.Names(), "in use: kept")
	assert.Nil(t, e.state(t, "t1").DeleteAfter, "the schedule is cleared")
	assert.Nil(t, e.state(t, "t2").DeleteAfter)
	assert.Equal(t, []string{procystorage.ActionDeleteSchedule, procystorage.ActionDeleteCancel}, e.audit.actions("t1"))

	// the operator's switch off: not in use, whatever the settings say
	e.features.off["t1"] = true
	require.NoError(t, e.svc.ScheduleDeletion(ctx, "t1", procystorage.ReasonFeatureOff))
	e.advance(31 * 24 * time.Hour)
	require.NoError(t, e.svc.DeleteDue(ctx))
	assert.Equal(t, []string{"orgs/t2/a"}, e.bucket.Names())

	// a deleted organization's folder goes all the same
	require.NoError(t, e.svc.OrganizationDeleted(ctx, "t2"))
	e.advance(31 * 24 * time.Hour)
	require.NoError(t, e.svc.DeleteDue(ctx))
	assert.Empty(t, e.bucket.Names())
}

// I1: when whether the organization uses Procy storage can't be told, nothing is deleted.
func TestDeleteDueKeepsFolderWhenUseUnknown(t *testing.T) {
	ctx := context.Background()
	e := newEnv(t)
	e.put("orgs/t1/a", 10)
	require.NoError(t, e.svc.ScheduleDeletion(ctx, "t1", procystorage.ReasonTurnedOff))
	e.sharedOnErr = fmt.Errorf("database down")
	e.advance(31 * 24 * time.Hour)
	assert.Error(t, e.svc.DeleteDue(ctx))
	assert.Equal(t, []string{"orgs/t1/a"}, e.bucket.Names())
	assert.NotNil(t, e.state(t, "t1").DeleteAfter, "tried again at the next run")
}

// I2: the operator turning Procy storage on again cancels a deletion only when the organization uses it: one its
// administrators asked for (turning shared storage off) stays, in either order.
func TestFeatureOnKeepsDeletionStillNeeded(t *testing.T) {
	ctx := context.Background()
	for _, order := range []string{"feature first", "settings first"} {
		t.Run(order, func(t *testing.T) {
			e := newEnv(t)
			e.put("orgs/t1/a", 10)
			e.setSharedOn("t1", true)
			featureOff := func() {
				e.features.off["t1"] = true
				require.NoError(t, e.svc.FeatureChanged(ctx, "t1", false))
			}
			settingsOff := func() {
				e.setSharedOn("t1", false)
				require.NoError(t, e.svc.ScheduleDeletion(ctx, "t1", procystorage.ReasonTurnedOff))
			}
			if order == "feature first" {
				featureOff()
				settingsOff()
			} else {
				settingsOff()
				featureOff()
			}
			e.features.off["t1"] = false
			require.NoError(t, e.svc.FeatureChanged(ctx, "t1", true))
			require.NotNil(t, e.state(t, "t1").DeleteAfter, "shared storage is still off: the files still go")
			e.advance(31 * 24 * time.Hour)
			require.NoError(t, e.svc.DeleteDue(ctx))
			assert.Empty(t, e.bucket.Names())
		})
	}
}

// M3: a deletion canceled while the folder is being deleted stops, and the state isn't cleared.
func TestDeleteDueStopsWhenCanceledMidway(t *testing.T) {
	ctx := context.Background()
	e := newEnv(t)
	for i := range 10 {
		e.put(fmt.Sprintf("orgs/t1/f%02d", i), 10)
	}
	e.setSharedOn("t1", false)
	require.NoError(t, e.svc.ScheduleDeletion(ctx, "t1", procystorage.ReasonTurnedOff))
	defer procystorage.SetDeleteCheckEvery(3)()
	e.sharedHook = func(n int) {
		if n == 2 { // the first check during the deletion: the administrators chose Procy storage again
			e.setSharedOn("t1", true)
		}
	}
	e.advance(31 * 24 * time.Hour)
	require.NoError(t, e.svc.DeleteDue(ctx))
	left := len(e.bucket.Names())
	assert.Positive(t, left, "stopped")
	assert.Less(t, left, 10)
	st := e.state(t, "t1")
	assert.Nil(t, st.DeleteAfter, "canceled")
	assert.Nil(t, st.DeletedAt, "not recorded as deleted")
	assert.NotContains(t, e.audit.actions("t1"), procystorage.ActionDelete)
}

// M4: an empty folder is scheduled too (a token handed out before may write afterwards); deleting it records it.
func TestEmptyFolderScheduled(t *testing.T) {
	ctx := context.Background()
	e := newEnv(t)
	e.setSharedOn("t1", false)
	require.NoError(t, e.svc.ScheduleDeletion(ctx, "t1", procystorage.ReasonTurnedOff))
	require.NotNil(t, e.state(t, "t1").DeleteAfter)
	e.put("orgs/t1/late", 10) // written afterwards with an older token
	e.advance(31 * 24 * time.Hour)
	require.NoError(t, e.svc.DeleteDue(ctx))
	assert.Empty(t, e.bucket.Names())
	require.NotNil(t, e.state(t, "t1").DeletedAt)
}

// M8 backstop: the hourly measuring schedules the deletion of a folder that nobody uses and that nothing scheduled
// (a failed schedule), and clears one of a folder in use.
func TestMeasureReconcilesSchedules(t *testing.T) {
	ctx := context.Background()
	e := newEnv(t)
	e.put("orgs/t1/a", 10) // shared storage left Procy storage; the schedule failed
	e.put("orgs/t2/a", 10) // in use
	e.put("orgs/t3/a", 10) // the operator's switch is off
	e.setSharedOn("t1", false)
	e.setSharedOn("t3", true)
	e.features.off["t3"] = true
	require.NoError(t, e.svc.ScheduleDeletion(ctx, "t2", procystorage.ReasonTurnedOff)) // a stale schedule
	require.NoError(t, e.svc.Measure(ctx))
	st := e.state(t, "t1")
	require.NotNil(t, st.DeleteAfter)
	assert.Equal(t, procystorage.ReasonTurnedOff, st.DeleteReason)
	assert.Nil(t, e.state(t, "t2").DeleteAfter)
	st = e.state(t, "t3")
	require.NotNil(t, st.DeleteAfter)
	assert.Equal(t, procystorage.ReasonFeatureOff, st.DeleteReason)
}

// M1: only the server's own requests, with its secret key in the user agent, are left out of the usage; anyone can
// write the name of the server's agent. M2: refused requests count for nobody (anyone may ask for another's
// objects); partial and not-modified answers count.
func TestUsageLogCountsOwnAndRefused(t *testing.T) {
	cfg := procystorage.Config{Bucket: "example-procy", Prefix: "orgs/", AgentKey: procystorage.AgentKey("secret")}
	b := cfg.Bucket
	h := time.Now().UTC().Truncate(time.Hour)
	uri := "/storage/v1/b/" + b + "/o/orgs%2Ft1%2Fa?alt=media"
	log := usageLog(
		logRowBy("procy-server-storage/1 (gzip)", h, "GET", uri, 100, b, "orgs/t1/a"),
		logRowBy("x "+cfg.UserAgent()+"-not (gzip)", h, "GET", uri, 100, b, "orgs/t1/a"),
		logRowBy(cfg.UserAgent()+" (gzip)", h, "GET", uri, 5000, b, "orgs/t1/a"),
		logRowBy(cfg.UserAgent()+",gzip(gfe)", h, "GET", uri, 5000, b, "orgs/t1/a"),
		logRowBy(cfg.UserAgent()+"0,gzip(gfe)", h, "GET", uri, 100, b, "orgs/t1/a"),
		logRowBy(procystorage.AgentKey("other")+" (gzip)", h, "GET", uri, 100, b, "orgs/t1/a"),
		logRowStatus("procy/1.16.0", 403, h, "GET", uri, 300, b, "orgs/t1/a"),
		logRowStatus("procy/1.16.0", 404, h, "GET", uri, 300, b, "orgs/t1/a"),
		logRowStatus("procy/1.16.0", 500, h, "GET", uri, 300, b, "orgs/t1/a"),
		logRowStatus("procy/1.16.0", 206, h, "GET", uri, 10, b, "orgs/t1/a"),
		logRowStatus("procy/1.16.0", 304, h, "GET", uri, 0, b, "orgs/t1/a"),
	)
	got, err := procystorage.ParseUsageLog(bytes.NewReader(log), cfg)
	require.NoError(t, err)
	require.Len(t, got["t1"], 1)
	assert.Equal(t, int64(6), got["t1"][0].Requests, "spoofed agents count; the server's and refused ones don't")
	assert.Equal(t, int64(410), got["t1"][0].Bytes)
	assert.NotEqual(t, procystorage.AgentKey("secret"), procystorage.AgentKey("other"))
	assert.Equal(t, procystorage.AgentKey("secret"), procystorage.AgentKey("secret"), "the same on every node")
	assert.NotContains(t, cfg.UserAgent(), "secret")
}

// A file written after the folder was listed for its deletion (a new generation) is not deleted: only what was
// listed goes.
func TestDeleteDueKeepsFilesWrittenMeanwhile(t *testing.T) {
	ctx := context.Background()
	e := newEnv(t)
	for i := range 6 {
		e.put(fmt.Sprintf("orgs/t1/f%02d", i), 10)
	}
	e.setSharedOn("t1", false)
	require.NoError(t, e.svc.ScheduleDeletion(ctx, "t1", procystorage.ReasonTurnedOff))
	defer procystorage.SetDeleteCheckEvery(3)()
	e.sharedHook = func(n int) {
		if n == 2 { // during the deletion: an earlier token overwrites a file not deleted yet
			e.put("orgs/t1/f05", 20)
		}
	}
	e.advance(31 * 24 * time.Hour)
	require.NoError(t, e.svc.DeleteDue(ctx))
	assert.Equal(t, []string{"orgs/t1/f05"}, e.bucket.Names())
}

// A change of the limit alone, while the operator's switch is off, sets the full flag again and schedules nothing.
func TestLimitChangedOnlyEvaluates(t *testing.T) {
	ctx := context.Background()
	e := newEnv(t)
	e.put("orgs/t1/a", 1500)
	require.NoError(t, e.svc.Measure(ctx))
	require.True(t, e.state(t, "t1").Full)
	e.features.off["t1"] = true
	e.features.limit["t1"] = 10_000
	require.NoError(t, e.svc.LimitChanged(ctx, "t1"))
	st := e.state(t, "t1")
	assert.False(t, st.Full)
	assert.Nil(t, st.DeleteAfter, "nothing scheduled")
	assert.Equal(t, []string{"t1:true", "t1:false"}, e.full.list(),
		"the devices are sent their settings (and fresh write tokens) at once, not after the next measuring")
}
