// Package featurestest holds the tests of the features service that every Store runs (SQLite and Postgres).
package featurestest

import (
	"context"
	"errors"
	"sort"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/server/features"
	"github.com/pohcee/procy-server/share/i18n"
	"github.com/pohcee/procy-server/share/tenant"
)

// The organizations a store of the tests knows: NewStore must make them exist.
const (
	Acme tenant.ID = "acme"
	Beta tenant.ID = "beta"
)

// NewStore returns an empty store for t.
type NewStore func(t *testing.T) features.Store

// operators makes a store's HasOperators answer has (a SQLite store never has operators).
type operators struct {
	features.Store
	mu  sync.Mutex
	has bool
	n   int
}

func (o *operators) HasOperators(context.Context) (bool, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.n++
	return o.has, nil
}

// Mail is an email sent.
type Mail struct{ To, Subject, Body string }

// Fakes are what a service of the tests reports to.
type Fakes struct {
	mu     sync.Mutex
	Mails  []Mail
	Audits []Audit
	Now    time.Time
}

// Audit is an event recorded, with the tenant of its log.
type Audit struct {
	Log tenant.ID
	features.Event
}

// Mail implements features.Notifier.
func (f *Fakes) Mail(_ context.Context, to, subject, body string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.Mails = append(f.Mails, Mail{to, subject, body})
	return nil
}

// Record implements features.Auditor.
func (f *Fakes) Record(ctx context.Context, e features.Event) {
	tid, _ := tenant.FromContext(ctx)
	f.mu.Lock()
	defer f.mu.Unlock()
	f.Audits = append(f.Audits, Audit{tid, e})
}

func (f *Fakes) reset() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.Mails, f.Audits = nil, nil
}

func (f *Fakes) mailsTo() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []string
	for _, m := range f.Mails {
		out = append(out, m.To)
	}
	sort.Strings(out)
	return out
}

var members = map[tenant.ID][]features.Member{
	features.SystemTenant: {{Username: "op@example.com", Email: "op@example.com", Admin: true},
		{Username: "op2", Email: "", Admin: true}},
	Acme: {{Username: "admin@acme.example", Email: "admin@acme.example", Admin: true},
		{Username: "user@acme.example", Email: "user@acme.example"},
		{Username: "de@acme.example", Email: "de@acme.example", Admin: true}},
	Beta: {{Username: "admin@beta.example", Email: "admin@beta.example", Admin: true}},
}

// Service returns a service on store; multiTenant and hasOperators as a server with the operator API and operators.
func Service(store features.Store, multiTenant, hasOperators bool) (*features.Service, *Fakes) {
	f := &Fakes{Now: time.Date(2026, 12, 25, 10, 0, 0, 0, time.UTC)}
	s := features.New(features.Options{
		Store:       &operators{Store: store, has: hasOperators},
		MultiTenant: multiTenant,
		Members: func(ctx context.Context) ([]features.Member, error) {
			tid, err := tenant.FromContext(ctx)
			return members[tid], err
		},
		Notify: f,
		Language: func(_ context.Context, username string) i18n.Lang {
			if username == "de@acme.example" {
				return i18n.German
			}
			return ""
		},
		LinkBase: func(context.Context) string { return "https://procy.example/" },
		OrgName:  func(_ context.Context, tid tenant.ID) string { return "Org " + string(tid) },
		Audit:    f,
		Now: func() time.Time {
			f.mu.Lock()
			defer f.mu.Unlock()
			f.Now = f.Now.Add(time.Second)
			return f.Now
		},
	})
	return s, f
}

var ctx = context.Background()

// StandaloneAllOn: a server without the operator API, or without operators, has every feature on, never controlled.
func StandaloneAllOn(t *testing.T, newStore NewStore) {
	for _, c := range []struct {
		name               string
		multi, hasOperator bool
	}{{"standalone", false, false}, {"no operators", true, false}} {
		t.Run(c.name, func(t *testing.T) {
			s, _ := Service(newStore(t), c.multi, c.hasOperator)
			for _, k := range features.Keys {
				on, err := s.Enabled(ctx, Acme, k)
				require.NoError(t, err)
				assert.True(t, on, k)
			}
			list, err := s.List(ctx, Acme)
			require.NoError(t, err)
			require.Len(t, list, len(features.Keys))
			for _, st := range list {
				assert.True(t, st.Enabled)
				assert.False(t, st.OperatorControlled)
				assert.Nil(t, st.Request)
			}
			_, err = s.Ask(ctx, Acme, features.ProcyStorage, "please", "admin@acme.example")
			assert.ErrorIs(t, err, features.ErrNotControlled)
			assert.ErrorIs(t, s.Set(ctx, Acme, features.ProcyStorage, false, nil, "op"), features.ErrNotControlled)
			c, err := s.Controlled(ctx)
			require.NoError(t, err)
			assert.False(t, c)
			_, err = s.Enabled(ctx, Acme, "nope")
			assert.ErrorIs(t, err, features.ErrUnknown)
		})
	}
}

// SetAndList: an operator's switches and limits, per organization; no switch is off.
func SetAndList(t *testing.T, newStore NewStore) {
	s, f := Service(newStore(t), true, true)
	for _, k := range features.Keys {
		on, err := s.Enabled(ctx, Acme, k)
		require.NoError(t, err)
		assert.False(t, on, "no switch: off")
	}
	var changes []string
	s.OnChange(func(_ context.Context, c features.Change) error {
		what := map[bool]string{true: "on", false: "off"}[c.Enabled]
		if !c.Switched {
			what = "limit"
		}
		changes = append(changes, string(c.Org)+"/"+string(c.Key)+"/"+what)
		return nil
	})
	limit := int64(50 << 30)
	require.NoError(t, s.Set(ctx, Acme, features.ProcyStorage, true, &limit, "op@example.com"))
	on, err := s.Enabled(ctx, Acme, features.ProcyStorage)
	require.NoError(t, err)
	assert.True(t, on)
	on, err = s.Enabled(ctx, Beta, features.ProcyStorage)
	require.NoError(t, err)
	assert.False(t, on, "one organization's switch is its own")

	st, err := s.State(ctx, Acme, features.ProcyStorage)
	require.NoError(t, err)
	assert.True(t, st.Enabled)
	assert.True(t, st.OperatorControlled)
	require.NotNil(t, st.LimitBytes)
	assert.Equal(t, limit, *st.LimitBytes)
	assert.Equal(t, "op@example.com", st.ChangedBy)
	assert.False(t, st.ChangedAt.IsZero())

	// nil keeps the limit; ResetLimit removes it
	require.NoError(t, s.Set(ctx, Acme, features.ProcyStorage, true, nil, "op@example.com"))
	st, err = s.State(ctx, Acme, features.ProcyStorage)
	require.NoError(t, err)
	require.NotNil(t, st.LimitBytes)
	assert.Equal(t, limit, *st.LimitBytes)
	reset := features.ResetLimit
	require.NoError(t, s.Set(ctx, Acme, features.ProcyStorage, true, &reset, "op@example.com"))
	st, err = s.State(ctx, Acme, features.ProcyStorage)
	require.NoError(t, err)
	assert.Nil(t, st.LimitBytes)

	// a limit only where the feature has one; never negative
	assert.ErrorIs(t, s.Set(ctx, Acme, features.DesktopRecordings, true, &limit, "op"), features.ErrInvalid)
	neg := int64(-5)
	assert.ErrorIs(t, s.Set(ctx, Acme, features.ProcyStorage, true, &neg, "op"), features.ErrInvalid)
	zero := int64(0)
	assert.ErrorIs(t, s.Set(ctx, Acme, features.ProcyStorage, true, &zero, "op"), features.ErrInvalid, "no limit of 0 bytes")
	assert.ErrorIs(t, s.Set(ctx, Acme, "nope", true, nil, "op"), features.ErrUnknown)
	assert.ErrorIs(t, s.Set(ctx, "_system", features.ProcyStorage, true, nil, "op"), features.ErrInvalid)

	require.NoError(t, s.Set(ctx, Acme, features.ProcyStorage, false, nil, "op@example.com"))
	on, err = s.Enabled(ctx, Acme, features.ProcyStorage)
	require.NoError(t, err)
	assert.False(t, on)
	assert.Equal(t, []string{"acme/procy_storage/on", "acme/procy_storage/limit", "acme/procy_storage/off"}, changes,
		"subscribers hear of on and off, and of a change of the limit")

	// turned on and off: the administrators are emailed, in their language; the off email says when files go
	var subjects []string
	for _, m := range f.Mails {
		subjects = append(subjects, m.To+": "+m.Subject)
	}
	assert.ElementsMatch(t, []string{
		"admin@acme.example: Procy's operators turned on Procy storage",
		"de@acme.example: " + i18n.Sprintf(i18n.German, "Procy's operators turned on %s", i18n.T(i18n.German, "Procy storage")),
		"admin@acme.example: Procy's operators turned off Procy storage",
		"de@acme.example: " + i18n.Sprintf(i18n.German, "Procy's operators turned off %s", i18n.T(i18n.German, "Procy storage")),
	}, subjects)
	assert.Contains(t, f.Mails[len(f.Mails)-1].Body+f.Mails[len(f.Mails)-2].Body, "30 days")

	// every change in both audit logs
	var logs []tenant.ID
	for _, a := range f.Audits {
		logs = append(logs, a.Log)
		assert.Equal(t, features.ActionUpdate, a.Action)
		assert.Equal(t, Acme, a.Organization)
	}
	assert.Len(t, logs, 8)
	assert.Equal(t, []tenant.ID{Acme, features.SystemTenant}, logs[:2])
}

// RequestLifecycle: open → declined with an answer → a new request; one open request per feature; withdrawn; turned
// on by an operator approves it.
func RequestLifecycle(t *testing.T, newStore NewStore) {
	s, f := Service(newStore(t), true, true)
	r, err := s.Ask(ctx, Acme, features.ProcyStorage, "  We have no cloud account.  ", "admin@acme.example")
	require.NoError(t, err)
	assert.Equal(t, features.StatusOpen, r.Status)
	assert.Equal(t, "We have no cloud account.", r.Message)
	_, err = s.Ask(ctx, Acme, features.ProcyStorage, "again", "admin@acme.example")
	assert.ErrorIs(t, err, features.ErrRequestOpen, "one open request per feature")
	_, err = s.Ask(ctx, Beta, features.ProcyStorage, "", "admin@beta.example")
	require.NoError(t, err, "another organization's request is its own")
	_, err = s.Ask(ctx, Acme, features.DesktopRecordings, "", "admin@acme.example")
	require.NoError(t, err, "another feature's request is its own")
	_, err = s.Ask(ctx, Acme, features.ProcyStorage, string(make([]byte, features.MaxText+1)), "x")
	assert.ErrorIs(t, err, features.ErrInvalid)

	st, err := s.State(ctx, Acme, features.ProcyStorage)
	require.NoError(t, err)
	require.NotNil(t, st.Request)
	assert.Equal(t, r.ID, st.Request.ID)
	assert.Equal(t, features.StatusOpen, st.Request.Status)
	assert.Equal(t, "admin@acme.example", st.Request.CreatedBy)

	// the operators see every organization's open requests, oldest first
	open, err := s.Requests(ctx, features.StatusOpen)
	require.NoError(t, err)
	require.Len(t, open, 3)
	assert.Equal(t, r.ID, open[0].ID)
	assert.Equal(t, Acme, open[0].Organization)
	assert.Equal(t, Beta, open[1].Organization)
	_, err = s.Requests(ctx, "nope")
	assert.ErrorIs(t, err, features.ErrInvalid)

	// declined with an answer: shown to the organization; a new request may be filed
	f.reset()
	d, err := s.Decline(ctx, r.ID, "Not in your region yet.", "op@example.com")
	require.NoError(t, err)
	assert.Equal(t, features.StatusDeclined, d.Status)
	assert.Equal(t, "Not in your region yet.", d.Answer)
	assert.Equal(t, "op@example.com", d.DecidedBy)
	require.NotNil(t, d.DecidedAt)
	_, err = s.Decline(ctx, r.ID, "again", "op@example.com")
	assert.ErrorIs(t, err, features.ErrNoRequest)
	st, err = s.State(ctx, Acme, features.ProcyStorage)
	require.NoError(t, err)
	require.NotNil(t, st.Request)
	assert.Equal(t, features.StatusDeclined, st.Request.Status)
	assert.Equal(t, "Not in your region yet.", st.Request.Answer)
	assert.False(t, st.Enabled)
	assert.Equal(t, []string{"admin@acme.example", "de@acme.example"}, f.mailsTo(), "the administrators are told")
	for _, m := range f.Mails {
		assert.Contains(t, m.Body, "Not in your region yet.")
	}
	assert.Len(t, f.Audits, 2)

	r2, err := s.Ask(ctx, Acme, features.ProcyStorage, "", "admin@acme.example")
	require.NoError(t, err)
	st, err = s.State(ctx, Acme, features.ProcyStorage)
	require.NoError(t, err)
	assert.Equal(t, r2.ID, st.Request.ID, "the latest request shows")

	// withdrawn: no request shows
	require.NoError(t, s.Withdraw(ctx, Acme, features.ProcyStorage, "admin@acme.example"))
	assert.ErrorIs(t, s.Withdraw(ctx, Acme, features.ProcyStorage, "admin@acme.example"), features.ErrNoRequest)
	st, err = s.State(ctx, Acme, features.ProcyStorage)
	require.NoError(t, err)
	assert.Nil(t, st.Request)

	// approved by turning it on
	r3, err := s.Ask(ctx, Acme, features.ProcyStorage, "", "admin@acme.example")
	require.NoError(t, err)
	f.reset()
	require.NoError(t, s.Set(ctx, Acme, features.ProcyStorage, true, nil, "op@example.com"))
	st, err = s.State(ctx, Acme, features.ProcyStorage)
	require.NoError(t, err)
	assert.True(t, st.Enabled)
	assert.Nil(t, st.Request, "approved: no request shows")
	all, err := s.Requests(ctx, "")
	require.NoError(t, err)
	var approved *features.Request
	for i := range all {
		if all[i].ID == r3.ID {
			approved = &all[i]
		}
	}
	require.NotNil(t, approved)
	assert.Equal(t, features.StatusApproved, approved.Status)
	require.Len(t, f.Audits, 2)
	assert.Equal(t, features.ActionApprove, f.Audits[0].Action)
	require.NotNil(t, f.Audits[0].Request)
	assert.Equal(t, r3.ID, f.Audits[0].Request.ID)
	open, err = s.Requests(ctx, features.StatusOpen)
	require.NoError(t, err)
	assert.Len(t, open, 2, "beta's and acme's desktop recordings request")

	// on: nothing to ask for
	_, err = s.Ask(ctx, Acme, features.ProcyStorage, "", "admin@acme.example")
	assert.ErrorIs(t, err, features.ErrAlreadyOn)
}

// RequestEmailsOperators: a request is mailed to the operators (with an address), in English, and recorded in the
// organization's audit log and the system tenant's.
func RequestEmailsOperators(t *testing.T, newStore NewStore) {
	s, f := Service(newStore(t), true, true)
	r, err := s.Ask(features.WithRemoteIP(ctx, "192.0.2.7"), Acme, features.DesktopRecordings, "For audits.", "de@acme.example")
	require.NoError(t, err)
	require.Len(t, f.Mails, 1)
	m := f.Mails[0]
	assert.Equal(t, "op@example.com", m.To)
	assert.Equal(t, "Feature request: Org acme (acme) asks for desktop recordings", m.Subject)
	assert.Contains(t, m.Body, "de@acme.example, an administrator of the organization Org acme (acme)")
	assert.Contains(t, m.Body, "For audits.")
	assert.Contains(t, m.Body, "https://procy.example/operator")
	require.Len(t, f.Audits, 2)
	assert.Equal(t, Acme, f.Audits[0].Log)
	assert.Equal(t, features.SystemTenant, f.Audits[1].Log)
	for _, a := range f.Audits {
		assert.Equal(t, features.ActionRequest, a.Action)
		assert.Equal(t, "de@acme.example", a.By)
		assert.Equal(t, "192.0.2.7", a.RemoteIP)
		assert.Equal(t, r.ID, a.Request.ID)
	}
}

// OffNotifiesSubscribers: the subscribers hear, in the operator's request, when an operator turns a feature off (or
// on) or changes its limit, and the administrators are told when Procy storage's files go. A subscriber's failure is
// the operator's error, after the change was saved.
func OffNotifiesSubscribers(t *testing.T, newStore NewStore) {
	s, f := Service(newStore(t), true, true)
	var got []features.Change
	var fail error
	s.OnChange(func(_ context.Context, c features.Change) error {
		got = append(got, c)
		return fail
	})
	require.NoError(t, s.Set(ctx, Beta, features.ProcyStorage, false, nil, "op"))
	assert.Empty(t, got, "off and off: no change")
	require.NoError(t, s.Set(ctx, Beta, features.ProcyStorage, true, nil, "op"))
	limit := int64(1 << 30)
	require.NoError(t, s.Set(ctx, Beta, features.ProcyStorage, true, &limit, "op"))
	require.NoError(t, s.Set(ctx, Beta, features.ProcyStorage, true, &limit, "op"))
	f.reset()
	require.NoError(t, s.Set(ctx, Beta, features.ProcyStorage, false, nil, "op"))
	assert.Equal(t, []features.Change{
		{Org: Beta, Key: features.ProcyStorage, Enabled: true, Switched: true},
		{Org: Beta, Key: features.ProcyStorage, Enabled: true, LimitChanged: true},
		{Org: Beta, Key: features.ProcyStorage, Enabled: false, Switched: true},
	}, got, "the same limit again: no change")
	require.Len(t, f.Mails, 1)
	assert.Equal(t, "admin@beta.example", f.Mails[0].To)
	assert.Contains(t, f.Mails[0].Body, "deleted 30 days from now")

	fail = errors.New("the folder can't be kept")
	err := s.Set(ctx, Beta, features.ProcyStorage, true, nil, "op")
	require.ErrorIs(t, err, features.ErrNotApplied)
	assert.Contains(t, err.Error(), "the folder can't be kept")
	on, err := s.Enabled(ctx, Beta, features.ProcyStorage)
	require.NoError(t, err)
	assert.True(t, on, "saved all the same")
}

// DeclineOnlyThatRequest: closing a request by its id leaves another open request of the feature (filed after the
// first was withdrawn) open; requests of reserved tenants are refused; whether the server has operators is kept for a
// while, either way.
func DeclineOnlyThatRequest(t *testing.T, newStore NewStore) {
	store := newStore(t)
	s, _ := Service(store, true, true)
	a, err := s.Ask(ctx, Acme, features.ProcyStorage, "", "admin@acme.example")
	require.NoError(t, err)
	require.NoError(t, s.Withdraw(ctx, Acme, features.ProcyStorage, "admin@acme.example"))
	b, err := s.Ask(ctx, Acme, features.ProcyStorage, "", "admin@acme.example")
	require.NoError(t, err)
	actx := tenant.WithID(ctx, Acme)
	r, err := store.CloseRequest(actx, features.ProcyStorage, a.ID, features.StatusDeclined, "no", "op", time.Now())
	require.NoError(t, err)
	assert.Nil(t, r, "the old request is closed already")
	_, err = s.Decline(ctx, a.ID, "no", "op")
	assert.ErrorIs(t, err, features.ErrNoRequest)
	st, err := s.State(ctx, Acme, features.ProcyStorage)
	require.NoError(t, err)
	require.NotNil(t, st.Request)
	assert.Equal(t, b.ID, st.Request.ID)
	assert.Equal(t, features.StatusOpen, st.Request.Status)

	_, err = s.Ask(ctx, features.SystemTenant, features.ProcyStorage, "", "op")
	assert.ErrorIs(t, err, features.ErrInvalid)

	for _, has := range []bool{false, true} {
		o := &operators{Store: store, has: has}
		s := features.New(features.Options{Store: o, MultiTenant: true})
		for range 3 {
			on, err := s.Enabled(ctx, Acme, features.DesktopRecordings)
			require.NoError(t, err)
			assert.Equal(t, !has, on)
		}
		assert.Equal(t, 1, o.n, "asked once")
	}
}
