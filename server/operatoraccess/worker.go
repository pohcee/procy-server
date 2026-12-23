package operatoraccess

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"time"

	"github.com/pohcee/procy-server/server/notifications"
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
	BaseURL  string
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
	for _, n := range ns {
		if err := w.handle(ctx, n); err != nil {
			// the notice stays claimed until its lease ends, then it is tried again
			w.o.Logger.Errorf("operator access notice %d (%s in %s): %v", n.ID, n.Operator, n.Organization, err)
		}
	}
	return len(ns), nil
}

func (w *Worker) handle(ctx context.Context, n Notice) error {
	if n.State == StateDispatched {
		return w.check(ctx, n)
	}
	if n.Kind == KindGroups && len(n.Groups) == 0 {
		return w.o.Store.Set(ctx, n.ID, Update{State: StateNoChange, NextTry: w.o.Now()})
	}
	answer := AnswerFor(n.Recipients, w.o.MailReady)
	if !n.Audited {
		if err := w.audit(ctx, n, answer); err != nil {
			return err
		}
	}
	switch answer.Email {
	case EmailNoRecipients:
		w.o.Logger.Infof("operator access: %s %s in %q: not emailed: %s", n.Operator, n.Kind, n.Organization, answer.Message)
		return w.o.Store.Set(ctx, n.ID, Update{State: StateNoRecipients, NextTry: w.o.Now(), Detail: answer.Message})
	case EmailNoMail:
		w.o.Logger.Errorf("operator access: %s %s in %q: not emailed: %s", n.Operator, n.Kind, n.Organization, answer.Message)
		return w.o.Store.Set(ctx, n.ID, Update{State: StateNoMail, NextTry: w.o.Now(), Detail: answer.Message})
	}
	return w.dispatch(ctx, n)
}

func (w *Worker) audit(ctx context.Context, n Notice, a *Answer) error {
	groups := n.Groups
	if groups == nil {
		groups = []string{}
	}
	b, err := json.Marshal(map[string]any{
		"operator":   n.Operator,
		"kind":       n.Kind,
		"groups":     groups,
		"reason":     n.Reason,
		"invited_by": n.InvitedBy,
		"email":      a.Email,
		"recipients": a.Recipients,
	})
	if err != nil {
		return err
	}
	_, err = w.o.Store.Audit(ctx, n.ID, string(b))
	return err
}

func (w *Worker) dispatch(ctx context.Context, n Notice) error {
	subject, body := Mail(n, w.o.BaseURL)
	tries := n.Tries + 1
	id, err := w.o.Dispatcher.Dispatch(tenant.WithID(ctx, tenant.ID(n.Organization)), refs.NewIdentifiable(RefType, strconv.FormatInt(n.ID, 10)),
		notifications.NotificationData{
			Target:      string(notifications.TargetMail),
			Recipients:  Addresses(n.Recipients),
			Subject:     subject,
			Content:     body,
			ContentType: notifications.ContentTypeTextPlain,
		})
	if err != nil {
		return w.failed(ctx, n, tries, fmt.Sprintf("queue: %v", err))
	}
	now := w.o.Now()
	w.o.Logger.Infof("operator access: %s %s in %q: emailing %d administrator(s)", n.Operator, n.Kind, n.Organization, len(Addresses(n.Recipients)))
	return w.o.Store.Set(ctx, n.ID, Update{State: StateDispatched, NotificationID: id.ID(), Tries: tries, NextTry: now.Add(CheckAfter), DispatchedAt: &now})
}

// failed records a failed try: tried again later, or failed for good after MaxTries.
func (w *Worker) failed(ctx context.Context, n Notice, tries int, why string) error {
	if tries >= MaxTries {
		w.o.Logger.Errorf("operator access: %s %s in %q: the email to the administrators failed %d times, giving up: %s",
			n.Operator, n.Kind, n.Organization, tries, why)
		return w.o.Store.Set(ctx, n.ID, Update{State: StateFailed, NotificationID: n.NotificationID, Tries: tries, NextTry: w.o.Now(), Detail: why})
	}
	w.o.Logger.Errorf("operator access: %s %s in %q: the email to the administrators failed (try %d of %d, again in %s): %s",
		n.Operator, n.Kind, n.Organization, tries, MaxTries, Backoff(tries), why)
	return w.o.Store.Set(ctx, n.ID, Update{State: StatePending, NotificationID: n.NotificationID, Tries: tries, NextTry: w.o.Now().Add(Backoff(tries)), Detail: why})
}

// check reads the outcome of a dispatched email.
func (w *Worker) check(ctx context.Context, n Notice) error {
	now := w.o.Now()
	d, found, err := w.o.Log.Details(tenant.WithID(ctx, tenant.ID(n.Organization)), n.NotificationID)
	if err != nil {
		return err
	}
	switch {
	case found && d.State == notifications.ProcessingStateDone:
		return w.o.Store.Set(ctx, n.ID, Update{State: StateSent, NotificationID: n.NotificationID, Tries: n.Tries, NextTry: now, DispatchedAt: n.DispatchedAt})
	case found && d.State == notifications.ProcessingStateError:
		return w.failed(ctx, n, n.Tries, d.Err)
	case !found && n.DispatchedAt != nil && now.Sub(*n.DispatchedAt) >= LostAfter:
		// the node that queued it stopped before processing it
		return w.dispatch(ctx, Notice{ID: n.ID, Organization: n.Organization, OrganizationName: n.OrganizationName, Operator: n.Operator,
			Kind: n.Kind, Groups: n.Groups, InvitedBy: n.InvitedBy, Reason: n.Reason, Recipients: n.Recipients, CreatedAt: n.CreatedAt,
			Tries: n.Tries - 1})
	default:
		return w.o.Store.Set(ctx, n.ID, Update{State: StateDispatched, NotificationID: n.NotificationID, Tries: n.Tries, NextTry: now.Add(CheckAfter), DispatchedAt: n.DispatchedAt})
	}
}
