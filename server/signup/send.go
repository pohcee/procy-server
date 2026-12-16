package signup

import (
	"context"
	"errors"
	"fmt"
	"math/rand"
	"strings"
	"time"
)

const (
	// quickTryWithin: an email a person waits for gets its second try only when the first failed this soon.
	quickTryWithin = 5 * time.Second
	// backgroundTryTimeout is how long one try of an email nobody waits for may take.
	backgroundTryTimeout = 30 * time.Second
)

// quickPause is the least pause before the second try of an email a person waits for.
var quickPause = time.Second

// ReasonNotMailed is the reason of an expired signup whose link certainly wasn't mailed: it doesn't count for
// [signup] max_per_email_per_day.
const ReasonNotMailed = "the email could not be sent"

// errMailNotSent is the ErrMail of an email the mail server certainly didn't accept, for a reason that may pass.
var errMailNotSent = fmt.Errorf("%w", ErrMail)

// tryAgainError is the failure of an email that certainly wasn't accepted and may be sent again (rmailer.NotSentError):
// NextTry returns the pause before that, and false when tried tries are enough.
type tryAgainError interface {
	error
	NextTry(tried int) (time.Duration, bool)
}

// withNotice adds [signup] email_notice, as every email to a person who signs up (or an organization's
// administrators) has it.
func (s *Service) withNotice(m mail) mail {
	if n := s.o.Config.EmailNotice; n != "" {
		m.body = strings.TrimRight(m.body, "\n") + "\n\n-- \n" + n + "\n"
	}
	return m
}

// send mails m, with the notice, while a person waits for the answer: a failure that may pass gets one quick second
// try. The error is ErrMail, or errMailNotSent.
func (s *Service) send(ctx context.Context, to string, m mail) error {
	m = s.withNotice(m)
	start := time.Now()
	err := s.o.Mailer.Send(ctx, to, m.subject, m.body)
	var again tryAgainError
	if errors.As(err, &again) && time.Since(start) < quickTryWithin {
		s.o.Log.Infof("signup: send %q to %s: trying again: %v", m.subject, to, err)
		pause := time.NewTimer(quickPause + time.Duration(rand.Int63n(int64(quickPause/2)+1))) //nolint:gosec // G404: only spreads the tries
		defer pause.Stop()
		select {
		case <-ctx.Done():
		case <-pause.C:
			err = s.o.Mailer.Send(ctx, to, m.subject, m.body)
		}
	}
	if err == nil {
		return nil
	}
	s.o.Log.Errorf("signup: send %q to %s: %v", m.subject, to, err)
	if errors.As(err, &again) {
		return errMailNotSent
	}
	return ErrMail
}

// sendInBackground mails m without holding up the request: it returns at once and goes on when ctx ends. A failure
// that may pass is tried again as often as the mailer says; the last one is logged.
func (s *Service) sendInBackground(ctx context.Context, to string, m mail) {
	ctx = context.WithoutCancel(ctx)
	go func() {
		for tried := 1; ; tried++ {
			tryCtx, cancel := context.WithTimeout(ctx, backgroundTryTimeout)
			err := s.o.Mailer.Send(tryCtx, to, m.subject, m.body)
			cancel()
			if err == nil {
				return
			}
			var again tryAgainError
			if errors.As(err, &again) {
				if pause, ok := again.NextTry(tried); ok {
					s.o.Log.Infof("signup: send %q to %s: trying again in %s: %v", m.subject, to, pause.Round(time.Second), err)
					time.Sleep(pause)
					continue
				}
			}
			s.o.Log.Errorf("signup: send %q to %s: %v", m.subject, to, err)
			return
		}
	}()
}

// dontCount closes the signup id whose email certainly wasn't sent, so it doesn't use up the address's daily limit.
// It still counts for the limits of its IP and domain. One of an existing account, which doesn't count anyway, keeps
// its status and takes the same work, so the answer doesn't reveal it.
func (s *Service) dontCount(ctx context.Context, id, status string) {
	if status != StatusExisting {
		status = StatusExpired
	}
	if err := s.o.Store.SetStatus(context.WithoutCancel(ctx), id, Update{Status: status, Reason: ReasonNotMailed}); err != nil {
		s.o.Log.Errorf("signup %s: %v", id, err)
	}
}
