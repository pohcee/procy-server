package operatoraccess

import (
	"context"
	"encoding/json"
	"errors"
	"sort"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/server/notifications"
	"github.com/pohcee/procy-server/share/logger"
	"github.com/pohcee/procy-server/share/refs"
	"github.com/pohcee/procy-server/share/tenant"
)

type fakeStore struct {
	mu      sync.Mutex
	now     func() time.Time
	notices map[int64]*Notice
	next    map[int64]time.Time
	audits  map[int64]string
}

func newFakeStore(now func() time.Time, ns ...Notice) *fakeStore {
	s := &fakeStore{now: now, notices: map[int64]*Notice{}, next: map[int64]time.Time{}, audits: map[int64]string{}}
	for i := range ns {
		n := ns[i]
		if n.State == "" {
			n.State = StatePending
		}
		s.notices[n.ID] = &n
		s.next[n.ID] = now()
	}
	return s
}

func (s *fakeStore) Claim(_ context.Context, limit int, lease time.Duration) ([]Notice, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var ids []int64
	for id, n := range s.notices {
		if (n.State == StatePending || n.State == StateDispatched) && !s.next[id].After(s.now()) {
			ids = append(ids, id)
		}
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	var out []Notice
	for _, id := range ids {
		if len(out) == limit {
			break
		}
		s.next[id] = s.now().Add(lease)
		out = append(out, *s.notices[id])
	}
	return out, nil
}

func (s *fakeStore) Audit(_ context.Context, id int64, request string) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := s.notices[id]
	if n.Audited {
		return false, nil
	}
	n.Audited = true
	s.audits[id] = request
	return true, nil
}

func (s *fakeStore) Set(_ context.Context, id int64, u Update) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := s.notices[id]
	n.State, n.NotificationID, n.Tries, n.DispatchedAt, n.Detail = u.State, u.NotificationID, u.Tries, u.DispatchedAt, u.Detail
	s.next[id] = u.NextTry
	return nil
}

func (s *fakeStore) get(id int64) Notice {
	s.mu.Lock()
	defer s.mu.Unlock()
	return *s.notices[id]
}

type sent struct {
	tenant tenant.ID
	ref    refs.Identifiable
	data   notifications.NotificationData
	id     string
}

type fakeDispatcher struct {
	mu   sync.Mutex
	sent []sent
	err  error
	n    int
}

func (d *fakeDispatcher) Dispatch(ctx context.Context, ref refs.Identifiable, data notifications.NotificationData) (refs.Identifiable, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.err != nil {
		return nil, d.err
	}
	tid, _ := tenant.FromContext(ctx)
	d.n++
	id := refs.NewIdentifiable(notifications.NotificationType, "n"+strconv.Itoa(d.n))
	d.sent = append(d.sent, sent{tenant: tid, ref: ref, data: data, id: id.ID()})
	return id, nil
}

type fakeLog struct {
	mu    sync.Mutex
	state map[string]notifications.ProcessingState
	err   map[string]string
}

func (l *fakeLog) Details(_ context.Context, nid string) (notifications.NotificationDetails, bool, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	st, ok := l.state[nid]
	if !ok {
		return notifications.NotificationDetails{}, false, nil
	}
	return notifications.NotificationDetails{State: st, Err: l.err[nid]}, true, nil
}

type clock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *clock) now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

func (c *clock) add(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.t = c.t.Add(d)
}

type fixture struct {
	clock *clock
	store *fakeStore
	disp  *fakeDispatcher
	log   *fakeLog
	w     *Worker
}

func newFixture(t *testing.T, mailReady bool, ns ...Notice) *fixture {
	t.Helper()
	c := &clock{t: joinedAt}
	f := &fixture{clock: c, store: newFakeStore(c.now, ns...), disp: &fakeDispatcher{},
		log: &fakeLog{state: map[string]notifications.ProcessingState{}, err: map[string]string{}}}
	f.w = NewWorker(Options{Store: f.store, Dispatcher: f.disp, Log: f.log, MailReady: mailReady, BaseURL: "https://ui.example.com",
		Logger: logger.NewLogger("test", logger.LogOutput{}, logger.LogLevelError), Now: c.now})
	return f
}

func (f *fixture) run(t *testing.T) {
	t.Helper()
	_, err := f.w.RunOnce(context.Background())
	require.NoError(t, err)
}

func auditOf(t *testing.T, f *fixture, id int64) map[string]any {
	t.Helper()
	raw, ok := f.store.audits[id]
	require.True(t, ok, "audited")
	m := map[string]any{}
	require.NoError(t, json.Unmarshal([]byte(raw), &m))
	return m
}

var joined = Notice{ID: 1, Organization: "acme", OrganizationName: "Acme", Operator: "ops@example.com", Kind: KindJoined,
	Groups: []string{"Administrators"}, InvitedBy: "operator:ops@example.com", Reason: "ticket 1",
	Recipients: []string{"alice@example.com", "bob", "carol@example.com"}, CreatedAt: joinedAt}

func TestWorkerEmailsTheAdministratorsAndConfirmsDelivery(t *testing.T) {
	f := newFixture(t, true, joined)
	f.run(t)

	require.Len(t, f.disp.sent, 1)
	s := f.disp.sent[0]
	assert.Equal(t, tenant.ID("acme"), s.tenant, "sent and logged in the organization")
	assert.Equal(t, []string{"alice@example.com", "carol@example.com"}, s.data.Recipients, "logins that are email addresses")
	assert.Equal(t, string(notifications.TargetMail), s.data.Target)
	assert.Equal(t, notifications.ContentTypeTextPlain, s.data.ContentType)
	assert.Equal(t, `A platform operator joined "Acme"`, s.data.Subject)
	assert.Equal(t, "1", s.ref.ID())

	a := auditOf(t, f, 1)
	assert.Equal(t, "ops@example.com", a["operator"])
	assert.Equal(t, "queued", a["email"])
	assert.EqualValues(t, 2, a["recipients"])
	assert.Equal(t, "ticket 1", a["reason"])
	assert.Equal(t, []any{"Administrators"}, a["groups"])

	n := f.store.get(1)
	assert.Equal(t, StateDispatched, n.State)
	assert.Equal(t, s.id, n.NotificationID)

	// not processed yet: checked again later, not sent twice
	f.clock.add(CheckAfter)
	f.run(t)
	assert.Len(t, f.disp.sent, 1)
	assert.Equal(t, StateDispatched, f.store.get(1).State)

	f.log.state[s.id] = notifications.ProcessingStateDone
	f.clock.add(CheckAfter)
	f.run(t)
	assert.Equal(t, StateSent, f.store.get(1).State)
	assert.Len(t, f.disp.sent, 1)
	assert.Len(t, f.store.audits, 1, "one audit log entry")
}

func TestWorkerSendsAgainWhatARestartLost(t *testing.T) {
	f := newFixture(t, true, joined)
	f.run(t)
	require.Len(t, f.disp.sent, 1)
	// the notification never reached the log: the node stopped before it was processed
	f.clock.add(LostAfter + CheckAfter)
	f.run(t)
	require.Len(t, f.disp.sent, 2)
	assert.Equal(t, StateDispatched, f.store.get(1).State)
	assert.Len(t, f.store.audits, 1)
}

func TestWorkerRetriesAFailedEmailThenGivesUp(t *testing.T) {
	f := newFixture(t, true, joined)
	for try := 1; try <= MaxTries; try++ {
		f.run(t)
		require.Len(t, f.disp.sent, try)
		f.log.state[f.disp.sent[try-1].id] = notifications.ProcessingStateError
		f.log.err[f.disp.sent[try-1].id] = "550 no such user"
		f.clock.add(CheckAfter)
		f.run(t)
		f.clock.add(24 * time.Hour)
	}
	n := f.store.get(1)
	assert.Equal(t, StateFailed, n.State)
	assert.Contains(t, n.Detail, "550 no such user")
	f.run(t)
	assert.Len(t, f.disp.sent, MaxTries)
}

func TestWorkerRetriesWhenTheQueueRefuses(t *testing.T) {
	f := newFixture(t, true, joined)
	f.disp.err = errors.New("too many queued notifications")
	f.run(t)
	n := f.store.get(1)
	assert.Equal(t, StatePending, n.State)
	assert.Equal(t, 1, n.Tries)
	assert.True(t, n.Audited, "the audit log entry doesn't wait for the email")
	f.disp.err = nil
	f.run(t)
	assert.Empty(t, f.disp.sent, "waits for its next try")
	f.clock.add(Backoff(1))
	f.run(t)
	assert.Len(t, f.disp.sent, 1)
	assert.Len(t, f.store.audits, 1)
}

func TestWorkerWithoutMailOrRecipients(t *testing.T) {
	noAdmins := joined
	noAdmins.ID, noAdmins.Recipients = 2, []string{"bob"}
	f := newFixture(t, false, joined)
	f.run(t)
	assert.Empty(t, f.disp.sent)
	assert.Equal(t, StateNoMail, f.store.get(1).State)
	assert.Equal(t, "no_mail", auditOf(t, f, 1)["email"])

	f = newFixture(t, true, noAdmins)
	f.run(t)
	assert.Empty(t, f.disp.sent)
	assert.Equal(t, StateNoRecipients, f.store.get(2).State)
	assert.Equal(t, "no_recipients", auditOf(t, f, 2)["email"])
}

func TestWorkerSkipsGroupRewritesThatGainNothing(t *testing.T) {
	same := Notice{ID: 3, Organization: "acme", Operator: "ops@example.com", Kind: KindGroups, Recipients: []string{"alice@example.com"}}
	f := newFixture(t, true, same)
	f.run(t)
	assert.Empty(t, f.disp.sent)
	assert.Empty(t, f.store.audits)
	assert.Equal(t, StateNoChange, f.store.get(3).State)
}

func TestWorkerRunWakesAndStops(t *testing.T) {
	c := &clock{t: time.Now()}
	store := newFakeStore(c.now)
	disp := &fakeDispatcher{}
	w := NewWorker(Options{Store: store, Dispatcher: disp, Log: &fakeLog{}, MailReady: true, Interval: time.Hour,
		Logger: logger.NewLogger("test", logger.LogOutput{}, logger.LogLevelError), Now: c.now})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { w.Run(ctx); close(done) }()
	n := joined
	n.State = StatePending
	store.mu.Lock()
	store.notices[1], store.next[1] = &n, c.now()
	store.mu.Unlock()
	w.Wake()
	require.Eventually(t, func() bool { disp.mu.Lock(); defer disp.mu.Unlock(); return len(disp.sent) == 1 }, 5*time.Second, 10*time.Millisecond)
	cancel()
	<-done
}
