package signup

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/server/chconfig"
	"github.com/pohcee/procy-server/server/notifications/channels/rmailer"
)

var _ tryAgainError = (*rmailer.NotSentError)(nil)

// notNow is the failure of an email that may be sent again at once, tries times in all.
type notNow struct{ tries int }

func (notNow) Error() string                             { return "not now" }
func (e notNow) NextTry(tried int) (time.Duration, bool) { return time.Millisecond, tried < e.tries }

// failingMailer fails with the next of errs, then succeeds.
type failingMailer struct {
	mu    sync.Mutex
	errs  []error
	sends []string
	block chan struct{}
}

func (m *failingMailer) Send(ctx context.Context, to, _, body string) error {
	if m.block != nil {
		<-m.block
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if ctx.Err() != nil {
		return ctx.Err()
	}
	m.sends = append(m.sends, to+": "+body)
	if len(m.errs) == 0 {
		return nil
	}
	err := m.errs[0]
	m.errs = m.errs[1:]
	return err
}

func (m *failingMailer) count() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.sends)
}

// memStore keeps the signups in memory; the methods the tests don't need are missing.
type memStore struct {
	Store
	rows []Signup
}

func (s *memStore) CountSince(_ context.Context, _ time.Time, ip, domain, email string) (c Counts, err error) {
	for _, r := range s.rows {
		if r.RemoteIP == ip {
			c.IP++
		}
		if r.Domain == domain {
			c.Domain++
		}
		if r.Email == email && r.Status != StatusExisting && (r.Status != StatusExpired || r.Reason != ReasonNotMailed) {
			c.Email++
		}
	}
	return c, nil
}

func (s *memStore) Insert(_ context.Context, r Signup) error {
	s.rows = append(s.rows, r)
	return nil
}

func (s *memStore) SetStatus(_ context.Context, id string, u Update) error {
	for i := range s.rows {
		if s.rows[i].ID == id {
			s.rows[i].Status, s.rows[i].Reason = u.Status, u.Reason
			return nil
		}
	}
	return ErrNotFound
}

func (s *memStore) Audit(context.Context, AuditEntry) error { return nil }

type accountsOf map[string]Account

func (a accountsOf) Account(_ context.Context, login string) (Account, error) { return a[login], nil }
func (accountsOf) SetPasswordHash(context.Context, string, string, string) error {
	return nil
}
func (accountsOf) MarkVerified(context.Context, string) error { return nil }
func (accountsOf) TakeOver(context.Context, string, string, string) (bool, error) {
	return false, nil
}

func mailService(t *testing.T, m Mailer, st *memStore) *Service {
	t.Helper()
	old := quickPause
	quickPause = time.Millisecond
	t.Cleanup(func() { quickPause = old })
	return New(Options{Mailer: m, Store: st, Accounts: accountsOf{"known@acme.example": {Exists: true, Verified: true}},
		Config: chconfig.SignupConfig{MaxPerEmailPerDay: 2, MaxPerIPPerDay: 5, TokenTTL: time.Hour, EmailNotice: "A notice."}})
}

func TestRequestTriesTheEmailOnceMore(t *testing.T) {
	m := &failingMailer{errs: []error{notNow{9}}}
	require.NoError(t, mailService(t, m, &memStore{}).Request(context.Background(), Request{Email: "a@acme.example", Organization: "Acme"}, "192.0.2.1"))
	assert.Equal(t, 2, m.count())

	m = &failingMailer{errs: []error{notNow{9}, notNow{9}, notNow{9}}}
	assert.ErrorIs(t, mailService(t, m, &memStore{}).Request(context.Background(), Request{Email: "a@acme.example", Organization: "Acme"}, "192.0.2.1"), ErrMail)
	assert.Equal(t, 2, m.count(), "a person waits: no third try")
}

// An email that certainly wasn't sent doesn't use up the address's daily limit, but still counts for its IP.
func TestUnsentEmailLeavesTheDailyLimit(t *testing.T) {
	ctx := context.Background()
	st := &memStore{}
	m := &failingMailer{}
	s := mailService(t, m, st)
	in := Request{Email: "a@acme.example", Organization: "Acme"}
	for range 3 {
		m.errs = []error{notNow{9}, notNow{9}}
		require.ErrorIs(t, s.Request(ctx, in, "192.0.2.1"), ErrMail)
	}
	assert.Equal(t, StatusExpired, st.rows[0].Status)
	require.NoError(t, s.Request(ctx, in, "192.0.2.1"))
	require.NoError(t, s.Request(ctx, in, "192.0.2.1"))
	assert.ErrorIs(t, s.Request(ctx, in, "192.0.2.2"), ErrRateLimited, "two emails were sent")
	assert.ErrorIs(t, s.Request(ctx, Request{Email: "b@acme.example", Organization: "Acme"}, "192.0.2.1"), ErrRateLimited, "five requests of the IP")
}

// After an ambiguous failure the email may have been sent: it isn't repeated, and it counts.
func TestAmbiguousFailureIsNotRepeatedAndCounts(t *testing.T) {
	ctx := context.Background()
	st := &memStore{}
	m := &failingMailer{errs: []error{errors.New("connection lost"), errors.New("connection lost")}}
	s := mailService(t, m, st)
	in := Request{Email: "a@acme.example", Organization: "Acme"}
	assert.ErrorIs(t, s.Request(ctx, in, "192.0.2.1"), ErrMail)
	assert.Equal(t, 1, m.count())
	assert.Equal(t, StatusPending, st.rows[0].Status, "the link may have arrived")
	assert.ErrorIs(t, s.Request(ctx, in, "192.0.2.1"), ErrMail)
	assert.ErrorIs(t, s.Request(ctx, in, "192.0.2.1"), ErrRateLimited)
	assert.Equal(t, 2, m.count())

	// nor is one that ends ambiguously after a try that wasn't sent
	m.errs = []error{notNow{9}, errors.New("connection lost")}
	assert.ErrorIs(t, s.Request(ctx, Request{Email: "b@acme.example", Organization: "Acme"}, "192.0.2.1"), ErrMail)
	assert.Equal(t, StatusPending, st.rows[2].Status)
	assert.Equal(t, 4, m.count())
}

// The same answer for an address with an account, whose signup keeps its status.
func TestUnsentEmailDoesNotRevealAnAccount(t *testing.T) {
	st := &memStore{}
	s := mailService(t, &failingMailer{errs: []error{notNow{9}, notNow{9}, notNow{9}, notNow{9}}}, st)
	known := s.Request(context.Background(), Request{Email: "known@acme.example", Organization: "Acme"}, "192.0.2.1")
	unknown := s.Request(context.Background(), Request{Email: "a@acme.example", Organization: "Acme"}, "192.0.2.1")
	require.Error(t, known)
	assert.Equal(t, known, unknown)
	assert.Equal(t, StatusExisting, st.rows[0].Status)
}

func TestSendInBackground(t *testing.T) {
	// the request doesn't wait, and its end doesn't end the email
	m := &failingMailer{errs: []error{notNow{3}, notNow{3}}, block: make(chan struct{})}
	s := mailService(t, m, &memStore{})
	ctx, cancel := context.WithCancel(context.Background())
	s.sendInBackground(ctx, "a@acme.example", s.withNotice(mail{"hi", "hello"}))
	cancel()
	close(m.block)
	assert.Eventually(t, func() bool { return m.count() == 3 }, 5*time.Second, time.Millisecond)
	assert.Equal(t, "a@acme.example: hello\n\n-- \nA notice.\n", m.sends[2])

	for name, errs := range map[string][]error{
		"gives up":                     {notNow{3}, notNow{3}, notNow{3}, notNow{3}},
		"no repeat when it is unclear": {notNow{9}, notNow{9}, errors.New("connection lost"), notNow{9}},
	} {
		t.Run(name, func(t *testing.T) {
			m := &failingMailer{errs: errs}
			mailService(t, m, &memStore{}).sendInBackground(context.Background(), "a@acme.example", mail{"hi", "hello"})
			assert.Eventually(t, func() bool { return m.count() == 3 }, 5*time.Second, time.Millisecond)
			time.Sleep(50 * time.Millisecond)
			assert.Equal(t, 3, m.count())
		})
	}
}
