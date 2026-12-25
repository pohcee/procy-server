package operatoraccess

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/pohcee/procy-server/server/notifications"
	"github.com/pohcee/procy-server/server/notifications/channels/rmailer"
	"github.com/pohcee/procy-server/share/i18n"
	"github.com/pohcee/procy-server/share/logger"
	"github.com/pohcee/procy-server/share/refs"
	"github.com/pohcee/procy-server/share/tenant"
)

const (
	// DefaultInterval is how often a Worker looks for due notices.
	DefaultInterval = 10 * time.Second
	// ClaimLease is how long a claimed notice is left to its node.
	ClaimLease = 2 * time.Minute
	// CheckAfter is how long after a dispatch (and between checks) the notification log is read for the outcome.
	CheckAfter = time.Minute
	// LostAfter is how long a dispatched email may stay out of the notification log before it counts as lost (its
	// node stopped before processing it) and is dispatched again. The notifications processor gives up on an email
	// within minutes.
	LostAfter = 30 * time.Minute
	// MaxTries is how often an email is tried before the notice is failed.
	MaxTries = 6
	// batch is how many notices a Worker claims at once.
	batch = 20
)

// RefType is the reference type of the notifications a Worker dispatches (their id is the notice's).
const RefType refs.IdentifiableType = "operator_access"

var backoff = []time.Duration{time.Minute, 5 * time.Minute, 30 * time.Minute, 2 * time.Hour, 6 * time.Hour}

// Backoff is the pause before the next try after tries failed ones.
func Backoff(tries int) time.Duration {
	if tries < 1 {
		return 0
	}
	if tries > len(backoff) {
		return backoff[len(backoff)-1]
	}
	return backoff[tries-1]
}

// NotificationLog reads the outcome of a dispatched notification, in the tenant of ctx.
type NotificationLog interface {
	Details(ctx context.Context, nid string) (notifications.NotificationDetails, bool, error)
}

// Options are a Worker's dependencies.
type Options struct {
	Store Store
	// Dispatcher queues the emails (the server's notifications, [smtp]).
	Dispatcher notifications.Dispatcher
	Log        NotificationLog
	// MailReady: the server has a usable [smtp]. Without it nothing is dispatched (the notifications would only be
	// logged as if sent).
	MailReady bool
	// BaseURL is the web UI's address for the links in the emails; "" leaves them out.
	BaseURL string
	// Language is the default language of the organization of ctx: an email has several recipients (and one
	// notification), so it is in the organization's language. nil: English. The operators' emails are in English.
	Language func(ctx context.Context) i18n.Lang
	Logger   *logger.Logger
	Interval time.Duration
	Now      func() time.Time
}

// Worker sends the notices.
type Worker struct {
	o    Options
	wake chan struct{}
}

// NewWorker returns a Worker; Run starts it.
func NewWorker(o Options) *Worker {
	if o.Interval <= 0 {
		o.Interval = DefaultInterval
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	return &Worker{o: o, wake: make(chan struct{}, 1)}
}

// Wake makes a running Worker look for due notices now.
func (w *Worker) Wake() {
	select {
	case w.wake <- struct{}{}:
	default:
	}
}

// Run sends due notices until ctx ends.
func (w *Worker) Run(ctx context.Context) {
	t := time.NewTicker(w.o.Interval)
	defer t.Stop()
	for {
		for {
			n, err := w.RunOnce(ctx)
			if err != nil {
				if ctx.Err() == nil {
					w.o.Logger.Errorf("operator access notices: %v", err)
				}
				break
			}
			if n < batch {
				break
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		case <-w.wake:
		}
	}
}

// RunOnce handles the notices that are due now and returns how many it claimed.
func (w *Worker) RunOnce(ctx context.Context) (int, error) {
	ns, err := w.o.Store.Claim(ctx, batch, ClaimLease)
	if err != nil {
		return 0, err
	}
	gathered := map[int64]bool{}
	for i, n := range ns {
		if gathered[n.ID] {
			continue
		}
		var err error
		if others := w.together(n, ns[i+1:]); len(others) > 0 {
			for _, o := range others {
				gathered[o.ID] = true
			}
			err = w.gather(ctx, n, others)
		} else {
			err = w.handle(ctx, n)
		}
		switch {
		case errors.Is(err, ErrSuperseded):
			w.o.Logger.Infof("operator access notice %d (%s in %s): %v", n.ID, n.Operator, n.Organization, err)
		case err != nil:
			// the notice stays claimed until its lease ends, then it is tried again
			w.o.Logger.Errorf("operator access notice %d (%s in %s): %v", n.ID, n.Operator, n.Organization, err)
		}
	}
	return len(ns), nil
}

// fresh: n is a notice of its own that nobody tried yet, not too old for its own email, and tells of something.
func (w *Worker) fresh(n Notice) bool {
	return n.State == StatePending && n.Tries == 0 && !n.Summary && !gainsNothing(n) && w.o.Now().Sub(n.CreatedAt) <= StaleAfter
}

// together are the notices among rest that go in one email with n: fresh ones of the same transaction.
func (w *Worker) together(n Notice, rest []Notice) []Notice {
	if n.TxID == 0 || !w.fresh(n) {
		return nil
	}
	var out []Notice
	for _, o := range rest {
		if o.Organization == n.Organization && o.TxID == n.TxID && w.fresh(o) {
			out = append(out, o)
		}
	}
	return out
}

// gather sends n and others, notices of one transaction, in one email: each gets its audit entry. The email goes to
// all of their recipients, and so shows each recipient every change of the transaction. That is right while a
// transaction changes one member, or tells only administrators (a group deleted with its members). A route that
// changes several members in one transaction and tells a member of their own change must not be gathered like this:
// it would show that member the others' changes (send such notices on their own, or per recipient).
func (w *Worker) gather(ctx context.Context, n Notice, others []Notice) error {
	ns, err := w.o.Store.Gather(ctx, n, others)
	if err != nil {
		return err
	}
	switch len(ns) {
	case 0:
		return ErrSuperseded
	case 1:
		return w.handle(ctx, ns[0])
	}
	for _, m := range ns {
		if err := w.audit(ctx, m); err != nil {
			return w.troubled(ctx, n, "audit log", err)
		}
		if m.ID == n.ID {
			n = m
		}
	}
	return w.send(ctx, n, ns)
}

func (w *Worker) handle(ctx context.Context, n Notice) error {
	if n.State == StatePending && (n.Summary || (n.Tries == 0 && w.o.Now().Sub(n.CreatedAt) > StaleAfter)) {
		return w.summarize(ctx, n)
	}
	if n.State == StateDispatched {
		return w.check(ctx, n)
	}
	if gainsNothing(n) {
		return w.set(ctx, n, Update{State: StateNoChange, NextTry: w.o.Now()})
	}
	if err := w.audit(ctx, n); err != nil {
		return w.troubled(ctx, n, "audit log", err)
	}
	return w.send(ctx, n, []Notice{n})
}

// troubled records that n's audit entry or its email's outcome couldn't be written or read: it counts as a try, so
// the notice comes to an end (failed after MaxTries) even while that lasts.
func (w *Worker) troubled(ctx context.Context, n Notice, what string, err error) error {
	tries := n.Tries + 1
	why := fmt.Sprintf("%s: %v", what, err)
	if tries >= MaxTries {
		w.o.Logger.Errorf("operator access: %s %s in %q: the %s failed (try %d), giving up; the administrators may not be told: %v",
			n.Operator, n.Kind, n.Organization, what, tries, err)
		return w.set(ctx, n, Update{State: StateFailed, NotificationID: n.NotificationID, Tries: tries, NextTry: w.o.Now(),
			DispatchedAt: n.DispatchedAt, Detail: why})
	}
	w.o.Logger.Errorf("operator access: %s %s in %q: the %s failed (try %d of %d, again in %s): %v",
		n.Operator, n.Kind, n.Organization, what, tries, MaxTries, Backoff(tries), err)
	return w.set(ctx, n, Update{State: n.State, NotificationID: n.NotificationID, Tries: tries, NextTry: w.o.Now().Add(Backoff(tries)),
		DispatchedAt: n.DispatchedAt, Detail: why})
}

// summarize sends n, a notice older than StaleAfter, with its organization's other such notices: each gets its audit
// entry, all go in one email.
func (w *Worker) summarize(ctx context.Context, n Notice) error {
	ns, err := w.o.Store.Summarize(ctx, n, w.o.Now().Add(-StaleAfter))
	if err != nil {
		return err
	}
	if len(ns) == 0 {
		return ErrSuperseded
	}
	for _, m := range ns {
		if gainsNothing(m) {
			continue
		}
		if err := w.audit(ctx, m); err != nil {
			return w.troubled(ctx, n, "audit log", err)
		}
	}
	n.Summary = true
	return w.send(ctx, n, ns)
}

// recipientsOf are whom the email about ns (n's own, or n's summary) goes to.
func recipientsOf(n Notice, ns []Notice) []string {
	if n.Summary {
		for _, m := range ns {
			if m.ID == n.ID {
				return m.SummaryTo
			}
		}
		return n.SummaryTo
	}
	return n.Recipients
}

// send emails the notices ns (n's own, or n's summary) unless there is nobody to email or no mail.
func (w *Worker) send(ctx context.Context, n Notice, ns []Notice) error {
	answer := AnswerFor(recipientsOf(n, ns), w.o.MailReady)
	switch answer.Email {
	case EmailNoRecipients:
		w.o.Logger.Infof("operator access: %s %s in %q: not emailed: %s", n.Operator, n.Kind, n.Organization, answer.Message)
		return w.set(ctx, n, Update{State: StateNoRecipients, NextTry: w.o.Now(), Detail: answer.Message})
	case EmailNoMail:
		w.o.Logger.Errorf("operator access: %s %s in %q: not emailed: %s", n.Operator, n.Kind, n.Organization, answer.Message)
		return w.set(ctx, n, Update{State: StateNoMail, NextTry: w.o.Now(), Detail: answer.Message})
	}
	return w.dispatch(ctx, n, ns)
}

func (w *Worker) set(ctx context.Context, n Notice, u Update) error {
	u.Claim = n.Claim
	return w.o.Store.Set(ctx, n.ID, u)
}

// audit writes n's entry in its organization's audit log (once; a move has its own entries). It is written before
// the email goes out, so it names whom the email is for, not whether it arrived (the organization's notification log
// shows that).
func (w *Worker) audit(ctx context.Context, n Notice) error {
	if n.Audited || n.Kind == KindMoved {
		return nil
	}
	groups := n.Groups
	if groups == nil {
		groups = []string{}
	}
	to := Addresses(n.Recipients)
	if to == nil {
		to = []string{}
	}
	request := map[string]any{
		"operator":   n.Operator,
		"kind":       n.Kind,
		"groups":     groups,
		"reason":     n.Reason,
		"invited_by": n.InvitedBy,
		"by":         n.Actor,
		"email_to":   to,
	}
	if lostByOperator(n) {
		request["removed"] = n.Removed
	}
	if forOperators(n) && groupOnly(n) {
		request["changes"] = n.Changes
	}
	if n.Kind == KindAccount {
		// what changed, never a secret
		request["changes"] = n.Changes
		if n.OldLogin != "" {
			request["old_login"] = n.OldLogin
		}
	}
	b, err := json.Marshal(request)
	if err != nil {
		return err
	}
	_, err = w.o.Store.Audit(ctx, n.ID, string(b))
	return err
}

// dispatch queues the email about ns (n's, or its summary). Every send counts towards MaxTries, also one that got
// lost.
func (w *Worker) dispatch(ctx context.Context, n Notice, ns []Notice) error {
	l := i18n.English
	if w.o.Language != nil && !forOperators(n) {
		l = w.o.Language(tenant.WithID(ctx, tenant.ID(n.Organization))).OrEnglish()
	}
	var subject, body string
	if n.Summary {
		subject, body = MailSummaryIn(l, ns, w.o.BaseURL, w.stale(ns))
	} else {
		subject, body = MailIn(l, n, w.o.BaseURL)
	}
	to := Addresses(recipientsOf(n, ns))
	tries := n.Tries + 1
	id, err := w.o.Dispatcher.Dispatch(tenant.WithID(ctx, tenant.ID(n.Organization)), refs.NewIdentifiable(RefType, strconv.FormatInt(n.ID, 10)),
		notifications.NotificationData{
			Target:      string(notifications.TargetMail),
			Recipients:  to,
			Subject:     subject,
			Content:     body,
			ContentType: notifications.ContentTypeTextPlain,
		})
	if err != nil {
		// the queue didn't take it: certainly not sent
		return w.failed(ctx, n, tries, fmt.Sprintf("queue: %v", err), true)
	}
	now := w.o.Now()
	w.o.Logger.Infof("operator access: %s %s in %q: emailing %d administrator(s)", n.Operator, n.Kind, n.Organization, len(to))
	return w.set(ctx, n, Update{State: StateDispatched, NotificationID: id.ID(), Tries: tries, NextTry: now.Add(CheckAfter), DispatchedAt: &now})
}

// stale: the oldest of ns is older than StaleAfter (a summary of held-up notices, not of one transaction).
func (w *Worker) stale(ns []Notice) bool {
	for _, m := range ns {
		if w.o.Now().Sub(m.CreatedAt) > StaleAfter {
			return true
		}
	}
	return false
}

// failed records a failed try: tried again later when the email certainly wasn't sent (again), or failed for good
// after MaxTries or when it may have been sent.
func (w *Worker) failed(ctx context.Context, n Notice, tries int, why string, again bool) error {
	if !again || tries >= MaxTries {
		w.o.Logger.Errorf("operator access: %s %s in %q: the email to the administrators failed (try %d), giving up: %s",
			n.Operator, n.Kind, n.Organization, tries, why)
		return w.set(ctx, n, Update{State: StateFailed, NotificationID: n.NotificationID, Tries: tries, NextTry: w.o.Now(), Detail: why})
	}
	w.o.Logger.Errorf("operator access: %s %s in %q: the email to the administrators failed (try %d of %d, again in %s): %s",
		n.Operator, n.Kind, n.Organization, tries, MaxTries, Backoff(tries), why)
	return w.set(ctx, n, Update{State: StatePending, NotificationID: n.NotificationID, Tries: tries, NextTry: w.o.Now().Add(Backoff(tries)), Detail: why})
}

// check reads the outcome of a dispatched email.
func (w *Worker) check(ctx context.Context, n Notice) error {
	now := w.o.Now()
	d, found, err := w.o.Log.Details(tenant.WithID(ctx, tenant.ID(n.Organization)), n.NotificationID)
	if err != nil {
		return w.troubled(ctx, n, "notification log", err)
	}
	switch {
	case found && d.State == notifications.ProcessingStateDone:
		return w.set(ctx, n, Update{State: StateSent, NotificationID: n.NotificationID, Tries: n.Tries, NextTry: now, DispatchedAt: n.DispatchedAt})
	case found && d.State == notifications.ProcessingStateError:
		// only a failure the mailer knows the server didn't accept is sent again: anything else may have arrived
		return w.failed(ctx, n, n.Tries, d.Err, strings.HasPrefix(d.Err, rmailer.NotSentPrefix))
	case !found && n.DispatchedAt != nil && now.Sub(*n.DispatchedAt) >= LostAfter:
		// the node that queued it stopped before processing it (or before logging that it did): sent again, at least
		// once in all, within MaxTries
		if n.Tries >= MaxTries {
			return w.failed(ctx, n, n.Tries, "lost: not in the notification log after "+LostAfter.String(), false)
		}
		if !n.Summary {
			return w.dispatch(ctx, n, []Notice{n})
		}
		ns, err := w.o.Store.Summarize(ctx, Notice{ID: n.ID, Claim: n.Claim}, now.Add(-StaleAfter))
		if err != nil {
			return err
		}
		return w.dispatch(ctx, n, ns)
	default:
		return w.set(ctx, n, Update{State: StateDispatched, NotificationID: n.NotificationID, Tries: n.Tries, NextTry: now.Add(CheckAfter), DispatchedAt: n.DispatchedAt})
	}
}
