package chserver

import (
	"context"
	"net/http"
	"strings"

	"github.com/pohcee/procy-server/server/api"
	"github.com/pohcee/procy-server/server/chconfig"
	"github.com/pohcee/procy-server/server/notifications"
	"github.com/pohcee/procy-server/server/notifications/channels/rmailer"
	"github.com/pohcee/procy-server/server/operatoraccess"
)

// operatorAccess sends the operator access notices of a server with operators (Postgres) and marks the operators in
// the member list. Standalone servers have none.
type operatorAccess struct {
	backend operatoraccess.Backend
	worker  *operatoraccess.Worker
	stop    context.CancelFunc
	done    chan struct{}
	// mailReady: [smtp] is usable, so the notices are emailed
	mailReady bool
}

// initOperatorAccess prepares the notices' worker on b (nil: none); startOperatorAccess runs it.
func (al *APIListener) initOperatorAccess(b operatoraccess.Backend, config *chconfig.Config) {
	if b == nil {
		return
	}
	_, smtpErr := rmailer.ConfigFromSMTPConfig(config.SMTP)
	base := config.Signup.PublicURL
	if base == "" {
		base = config.API.BaseURL
	}
	log := al.Logger.Fork("operator-access")
	if smtpErr != nil {
		log.Errorf("no usable [smtp]: organizations' administrators are not emailed when a platform operator joins their organization, nor the operators when an operator is added, renamed or removed (only the audit logs and member lists show it)")
	}
	al.operatorAccess = &operatorAccess{backend: b, mailReady: smtpErr == nil, worker: operatoraccess.NewWorker(operatoraccess.Options{
		Store:      b,
		Dispatcher: notifications.NewDispatcher(al.notificationsStorage),
		Log:        al.notificationsStorage,
		MailReady:  smtpErr == nil,
		BaseURL:    strings.TrimRight(base, "/"),
		Language:   al.languages.Organization,
		Logger:     log,
	})}
}

// startOperatorAccess runs the worker until stopOperatorAccess.
func (al *APIListener) startOperatorAccess(ctx context.Context) {
	oa := al.operatorAccess
	if oa == nil || oa.stop != nil {
		return
	}
	ctx, oa.stop = context.WithCancel(context.WithoutCancel(ctx))
	oa.done = make(chan struct{})
	go func() {
		defer close(oa.done)
		oa.worker.Run(ctx)
	}()
}

// stopOperatorAccess stops the worker and waits for it, before the notifications queue closes.
func (al *APIListener) stopOperatorAccess() {
	if oa := al.operatorAccess; oa != nil && oa.stop != nil {
		oa.stop()
		<-oa.done
	}
}

// wakeOperatorAccess makes the worker send a notice just made now.
func (al *APIListener) wakeOperatorAccess() {
	if oa := al.operatorAccess; oa != nil {
		oa.worker.Wake()
	}
}

// operatorMarks returns the marks of the members among usernames of the organization of ctx (nil without
// operators). The member list never fails for them: a failed lookup is logged and leaves the marks out.
func (al *APIListener) operatorMarks(ctx context.Context, usernames []string) map[string]operatoraccess.Mark {
	if al.operatorAccess == nil {
		return nil
	}
	marks, err := al.operatorAccess.backend.Marks(ctx, usernames)
	if err != nil {
		al.Errorf("member list: the platform operator marks are left out: %v", err)
		return nil
	}
	return marks
}

// operatorExported tells the administrators of org that the operator by downloads its export, before it is handed
// out (signup's operator export).
func (al *APIListener) operatorExported(ctx context.Context, by, org, reason string) error {
	if al.operatorAccess == nil {
		return nil
	}
	if _, err := al.operatorAccess.backend.Exported(ctx, org, by, reason); err != nil {
		return err
	}
	al.wakeOperatorAccess()
	return nil
}

// wrapOperatorActing makes a membership change (members added, invited, changed or removed, groups deleted) of a
// platform operator inside an organization, in a session switched into it or with its API token, count as the
// operator API's, so the organization's administrators are told of it like any other operator change. Without
// operators it does nothing. When it can't be told whether the user is an operator, the change isn't made.
func (al *APIListener) wrapOperatorActing(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if al.operatorAccess == nil {
			next(w, r)
			return
		}
		ctx, err := al.operatorAccess.backend.ActingOperator(r.Context(), api.GetUser(r.Context(), al.Logger))
		if err != nil {
			al.jsonError(w, err)
			return
		}
		next(w, r.WithContext(ctx))
		al.wakeOperatorAccess()
	}
}
