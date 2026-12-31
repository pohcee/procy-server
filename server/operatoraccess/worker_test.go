package operatoraccess

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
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
	// summaryOf: the summary notice of a summarized one
	summaryOf map[int64]int64
	// admins are an organization's administrators now (Summarize's SummaryTo)
	admins map[string][]string
	// auditErr, the error of Audit
	auditErr error
}

func newFakeStore(now func() time.Time, ns ...Notice) *fakeStore {
	s := &fakeStore{now: now, notices: map[int64]*Notice{}, next: map[int64]time.Time{}, audits: map[int64]string{}, summaryOf: map[int64]int64{}}
	for i := range ns {
		n := ns[i]
		if n.State == "" {
			n.State = StatePending
		}
		s.notices[n.ID] = &n
		s.next[n.ID] = now()
		if n.CreatedAt.IsZero() {
			s.notices[n.ID].CreatedAt = now()
		}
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
		s.notices[id].Claim++
		out = append(out, *s.notices[id])
	}
	// and the other untried notices of their transactions
	claimed := map[int64]bool{}
	for _, n := range out {
		claimed[n.ID] = true
	}
	var more []int64
	for _, n := range out {
		for id, o := range s.notices {
			if !claimed[id] && n.TxID != 0 && o.TxID == n.TxID && o.Organization == n.Organization && o.State == StatePending &&
				o.Tries == 0 && !o.Summary {
				claimed[id] = true
				more = append(more, id)
			}
		}
	}
	sort.Slice(more, func(i, j int) bool { return more[i] < more[j] })
	for _, id := range more {
		s.next[id] = s.now().Add(lease)
		s.notices[id].Claim++
		out = append(out, *s.notices[id])
	}
	return out, nil
}

func (s *fakeStore) Audit(_ context.Context, id int64, request string) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.auditErr != nil {
		return false, s.auditErr
	}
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
	if n.Claim != u.Claim {
		return ErrSuperseded
	}
	ok := map[string][]string{
		StatePending:    {StatePending, StateDispatched, StateFailed, StateNoMail, StateNoRecipients, StateNoChange},
		StateDispatched: {StateDispatched, StateSent, StateFailed, StatePending},
	}[n.State]
	if !slices.Contains(ok, u.State) {
		return fmt.Errorf("invalid state change from %s to %s", n.State, u.State)
	}
	n.State, n.NotificationID, n.Tries, n.DispatchedAt, n.Detail = u.State, u.NotificationID, u.Tries, u.DispatchedAt, u.Detail
	s.next[id] = u.NextTry
	return nil
}

func (s *fakeStore) Summarize(_ context.Context, lead Notice, before time.Time) ([]Notice, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	l := s.notices[lead.ID]
	if l.Claim != lead.Claim || (l.State != StatePending && l.State != StateDispatched) {
		return nil, nil
	}
	again := l.Summary
	if l.State == StatePending && !again {
		l.SummaryTo = s.admins[l.Organization]
	}
	l.Summary = true
	var out []Notice
	for id, n := range s.notices {
		if l.State == StatePending && !again && id != lead.ID && n.Organization == l.Organization && n.State == StatePending && !n.Summary && n.Tries == 0 &&
			n.CreatedAt.Before(before) {
			n.State, n.Claim = StateSummarized, n.Claim+1
			s.summaryOf[id] = lead.ID
		}
	}
	for id, n := range s.notices {
		if id == lead.ID || s.summaryOf[id] == lead.ID {
			out = append(out, *n)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, nil
}

func (s *fakeStore) Gather(_ context.Context, lead Notice, others []Notice) ([]Notice, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	l := s.notices[lead.ID]
	if l.Claim != lead.Claim || l.State != StatePending || l.Tries != 0 || l.Summary {
		return nil, nil
	}
	var to []string
	gathered := false
	for _, o := range others {
		n := s.notices[o.ID]
		if n.Claim == o.Claim && n.State == StatePending && n.Tries == 0 && !n.Summary && n.TxID == l.TxID && n.Organization == l.Organization {
			n.State, n.Claim = StateSummarized, n.Claim+1
			s.summaryOf[o.ID] = lead.ID
			gathered = true
		}
	}
	if gathered {
		seen := map[string]bool{}
		for id, n := range s.notices {
			if id == lead.ID || s.summaryOf[id] == lead.ID {
				for _, r := range n.Recipients {
					if !seen[r] {
						seen[r] = true
						to = append(to, r)
					}
				}
			}
		}
		sort.Strings(to)
		l.Summary, l.SummaryTo = true, to
	}
	var out []Notice
	for id, n := range s.notices {
		if id == lead.ID || s.summaryOf[id] == lead.ID {
			out = append(out, *n)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, nil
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
	fail  error
}

func (l *fakeLog) Details(_ context.Context, nid string) (notifications.NotificationDetails, bool, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.fail != nil {
		return notifications.NotificationDetails{}, false, l.fail
	}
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
	assert.NotContains(t, a, "email", "the entry is written before the email goes out: it doesn't claim an outcome")
	assert.Equal(t, []any{"alice@example.com", "carol@example.com"}, a["email_to"])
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
	assert.Equal(t, 2, f.store.get(1).Tries, "every send counts")
	assert.Len(t, f.store.audits, 1)
}

func TestWorkerGivesUpOnAnEmailThatKeepsGettingLost(t *testing.T) {
	f := newFixture(t, true, joined)
	for i := 0; i < 3*MaxTries; i++ {
		f.run(t)
		f.clock.add(LostAfter + CheckAfter)
	}
	assert.Len(t, f.disp.sent, MaxTries, "sent at most MaxTries times")
	n := f.store.get(1)
	assert.Equal(t, StateFailed, n.State)
	assert.Contains(t, n.Detail, "lost")
}

func TestWorkerRetriesOnlyEmailsThatCertainlyWerentSent(t *testing.T) {
	f := newFixture(t, true, joined)
	f.run(t)
	id := f.disp.sent[0].id
	// the server may have taken it: sending it again could make a second copy
	f.log.state[id], f.log.err[id] = notifications.ProcessingStateError, "failed to send mail: connection reset"
	f.clock.add(CheckAfter)
	f.run(t)
	n := f.store.get(1)
	assert.Equal(t, StateFailed, n.State)
	assert.Contains(t, n.Detail, "connection reset")
	f.clock.add(24 * time.Hour)
	f.run(t)
	assert.Len(t, f.disp.sent, 1)
}

func TestWorkerDropsTheOutcomeOfANodeWhoseClaimIsOutOfDate(t *testing.T) {
	f := newFixture(t, true, joined)
	stale, err := f.store.Claim(context.Background(), 1, ClaimLease)
	require.NoError(t, err)
	f.clock.add(ClaimLease)
	f.run(t) // another node claims it again and sends it
	require.Len(t, f.disp.sent, 1)
	err = f.store.Set(context.Background(), 1, Update{Claim: stale[0].Claim, State: StateFailed})
	assert.ErrorIs(t, err, ErrSuperseded)
	assert.Equal(t, StateDispatched, f.store.get(1).State)
}

func TestWorkerSumsUpOldNotices(t *testing.T) {
	old := joinedAt.Add(-StaleAfter - time.Hour)
	a1, a2, a3, b1 := joined, joined, joined, joined
	a1.ID, a1.CreatedAt = 11, old
	a2.ID, a2.CreatedAt, a2.Operator, a2.Recipients = 12, old.Add(time.Minute), "ops2@example.com", []string{"dave@example.com"}
	a3.ID, a3.CreatedAt, a3.Kind, a3.DeviceID, a3.DeviceName, a3.Target, a3.TargetName, a3.Audited =
		13, old.Add(2*time.Minute), KindMoved, "dev-1", "Front desk", "other", "Other Org", true
	b1.ID, b1.CreatedAt, b1.Organization, b1.OrganizationName = 14, old, "beta", "Beta"
	fresh := joined
	fresh.ID = 15
	f := newFixture(t, true, a1, a2, a3, b1, fresh)
	f.store.admins = map[string][]string{"acme": {"alice@example.com", "erin@example.com", "frank"}, "beta": {"bob@example.com"}}
	f.run(t)

	byOrg := map[tenant.ID][]sent{}
	for _, s := range f.disp.sent {
		byOrg[s.tenant] = append(byOrg[s.tenant], s)
	}
	require.Len(t, byOrg["acme"], 2, "one summary and the recent notice on its own")
	require.Len(t, byOrg["beta"], 1)
	var summary sent
	for _, s := range byOrg["acme"] {
		if s.ref.ID() == "11" {
			summary = s
		}
	}
	require.NotEmpty(t, summary.id, "the oldest notice carries the summary")
	assert.Contains(t, summary.data.Subject, "3 changes")
	assert.Contains(t, summary.data.Content, "ops2@example.com")
	assert.Contains(t, summary.data.Content, "Front desk")
	assert.Equal(t, []string{"alice@example.com", "erin@example.com"}, summary.data.Recipients,
		"those who are administrators now (Summarize's SummaryTo), not those of the old notices")
	for _, id := range []int64{11, 12, 14, 15} {
		_, ok := f.store.audits[id]
		assert.True(t, ok, "notice %d audited", id)
	}
	_, ok := f.store.audits[13]
	assert.False(t, ok, "a move has its own audit entries")
	assert.Equal(t, StateSummarized, f.store.get(12).State)
	assert.Equal(t, StateSummarized, f.store.get(13).State)
	assert.Equal(t, StateDispatched, f.store.get(11).State)

	// lost and sent again: the same summary
	before := len(f.disp.sent)
	f.clock.add(LostAfter + CheckAfter)
	f.run(t)
	var again []sent
	for _, s := range f.disp.sent[before:] {
		if s.ref.ID() == "11" {
			again = append(again, s)
		}
	}
	require.Len(t, again, 1)
	assert.Equal(t, summary.data.Subject, again[0].data.Subject)
	assert.Equal(t, summary.data.Content, again[0].data.Content)
}

func TestWorkerRetriesAFailedEmailThenGivesUp(t *testing.T) {
	f := newFixture(t, true, joined)
	for try := 1; try <= MaxTries; try++ {
		f.run(t)
		require.Len(t, f.disp.sent, try)
		f.log.state[f.disp.sent[try-1].id] = notifications.ProcessingStateError
		f.log.err[f.disp.sent[try-1].id] = "not sent: 450 mailbox busy"
		f.clock.add(CheckAfter)
		f.run(t)
		f.clock.add(24 * time.Hour)
	}
	n := f.store.get(1)
	assert.Equal(t, StateFailed, n.State)
	assert.Contains(t, n.Detail, "450 mailbox busy")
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
	assert.NotContains(t, auditOf(t, f, 1), "email")

	f = newFixture(t, true, noAdmins)
	f.run(t)
	assert.Empty(t, f.disp.sent)
	assert.Equal(t, StateNoRecipients, f.store.get(2).State)
	assert.Equal(t, []any{}, auditOf(t, f, 2)["email_to"])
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
	n.State, n.CreatedAt = StatePending, c.now() // not joined's date: a notice older than StaleAfter isn't sent
	store.mu.Lock()
	store.notices[1], store.next[1] = &n, c.now()
	store.mu.Unlock()
	w.Wake()
	require.Eventually(t, func() bool { disp.mu.Lock(); defer disp.mu.Unlock(); return len(disp.sent) == 1 }, 5*time.Second, 10*time.Millisecond)
	cancel()
	<-done
}

// N5: a notice whose audit entry or notification log can't be written or read still comes to an end: each failure
// counts as a try.
func TestWorkerCountsAuditAndLogFailuresAsTries(t *testing.T) {
	f := newFixture(t, true, joined)
	f.store.auditErr = errors.New("audit log: disk full")
	for i := 0; i < 3*MaxTries; i++ {
		f.run(t)
		f.clock.add(24 * time.Hour)
	}
	n := f.store.get(1)
	assert.Equal(t, StateFailed, n.State)
	assert.Equal(t, MaxTries, n.Tries)
	assert.Contains(t, n.Detail, "disk full")
	assert.Empty(t, f.disp.sent, "nothing is emailed without its audit entry")

	f = newFixture(t, true, joined)
	f.run(t)
	require.Len(t, f.disp.sent, 1)
	f.log.fail = errors.New("notification log: connection refused")
	for i := 0; i < 3*MaxTries; i++ {
		f.clock.add(24 * time.Hour)
		f.run(t)
	}
	n = f.store.get(1)
	assert.Equal(t, StateFailed, n.State)
	assert.Contains(t, n.Detail, "connection refused")
	assert.Len(t, f.disp.sent, 1, "not sent again: it may have arrived")
}

// P4: a group rewrite in which an operator took Administrators away is emailed; one by an administrator that gained
// nothing isn't.
func TestWorkerTellsOfGroupsAnOperatorTookAway(t *testing.T) {
	demoted := Notice{ID: 4, Organization: "acme", Operator: "admin2@example.com", Kind: KindGroups, Removed: []string{"Administrators"},
		Actor: "ops@example.com", Recipients: []string{"alice@example.com", "admin2@example.com"}}
	byAdmin := Notice{ID: 5, Organization: "acme", Operator: "ops@example.com", Kind: KindGroups, Removed: []string{"Administrators"},
		Recipients: []string{"alice@example.com"}}
	f := newFixture(t, true, demoted, byAdmin)
	f.run(t)
	require.Len(t, f.disp.sent, 1)
	assert.Equal(t, []string{"alice@example.com", "admin2@example.com"}, f.disp.sent[0].data.Recipients)
	assert.Equal(t, []any{"Administrators"}, auditOf(t, f, 4)["removed"])
	assert.Equal(t, StateNoChange, f.store.get(5).State)
}

// L1: the notices of one transaction are one email, to all of their recipients; each has its audit entry.
func TestWorkerSendsATransactionsNoticesInOneEmail(t *testing.T) {
	var ns []Notice
	for i := range 31 {
		ns = append(ns, Notice{ID: int64(i + 1), Organization: "acme", OrganizationName: "Acme", Operator: fmt.Sprintf("m%d@example.com", i),
			Kind: KindGroups, Removed: []string{"Team"}, Actor: "ops@example.com", TxID: 77,
			Recipients: []string{"alice@example.com", "carol@example.com"}})
	}
	other := Notice{ID: 40, Organization: "acme", OrganizationName: "Acme", Operator: "dev@example.com", Kind: KindAccount,
		Changes: []string{ChangePassword}, Actor: "ops@example.com", TxID: 78, Recipients: []string{"alice@example.com", "dev@example.com"}}
	f := newFixture(t, true, append(ns, other)...)
	for range 3 {
		f.run(t)
	}
	require.Len(t, f.disp.sent, 2, "one email per transaction")
	sum := f.disp.sent[0]
	assert.Equal(t, []string{"alice@example.com", "carol@example.com"}, sum.data.Recipients)
	assert.Contains(t, sum.data.Content, "at once")
	assert.NotContains(t, sum.data.Content, "days ago")
	for i := range 31 {
		assert.Contains(t, sum.data.Content, fmt.Sprintf("m%d@example.com", i))
	}
	assert.Len(t, f.store.audits, 32)
	acc := f.disp.sent[1]
	assert.Equal(t, []string{"alice@example.com", "dev@example.com"}, acc.data.Recipients)
	a := auditOf(t, f, 40)
	assert.Equal(t, []any{"password"}, a["changes"])
	assert.Equal(t, "account", a["kind"])
}
