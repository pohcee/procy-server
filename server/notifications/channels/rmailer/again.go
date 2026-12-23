package rmailer

import (
	"context"
	"errors"
	"io"
	"math/rand"
	"net"
	"net/textproto"
	"time"

	"github.com/wneessen/go-mail"
)

// The pauses before a mail that wasn't accepted is sent again. A server that answered "not now" (a 4xx reply) may be
// greylisting, which takes minutes, so it gets one more try later.
var (
	againPauses     = []time.Duration{10 * time.Second, 20 * time.Second}
	againLaterPause = 5 * time.Minute
)

// NotSentError is the failure of a mail that the SMTP server certainly didn't accept, for a reason that may pass: the
// same mail may be sent again without arriving twice. Every other failure of Send is final or leaves it open whether
// the mail was accepted, and must not be repeated.
type NotSentError struct {
	err error
	// replied: the server answered with a 4xx reply
	replied bool
}

// NotSentPrefix starts the message of a NotSentError, so the notification log tells such a failure from one that may
// have reached the server (operator access notices send only those again).
const NotSentPrefix = "not sent: "

func (e *NotSentError) Error() string { return NotSentPrefix + e.err.Error() }

func (e *NotSentError) Unwrap() error { return e.err }

// NextTry returns the pause before the mail may be sent again after tried tries, and false when it is time to give up.
func (e *NotSentError) NextTry(tried int) (time.Duration, bool) {
	var pause time.Duration
	switch {
	case tried >= 1 && tried <= len(againPauses):
		pause = againPauses[tried-1]
	case tried == len(againPauses)+1 && e.replied:
		pause = againLaterPause
	default:
		return 0, false
	}
	return pause + time.Duration(rand.Int63n(int64(pause/4)+1)), true //nolint:gosec // G404: only spreads the tries
}

// failed wraps err, the failure of sending m, in a NotSentError when m may be sent again.
func failed(ctx context.Context, err error) error {
	if ctx.Err() != nil {
		return err
	}
	if again, replied := maySendAgain(err); again {
		return &NotSentError{err: err, replied: replied}
	}
	return err
}

// maySendAgain reports whether err (of DialAndSendWithContext, for a message that isn't delivered) means that the
// server certainly didn't accept the message and may do so later, and whether it said so with a 4xx reply.
//
// SendError.IsTemp alone doesn't tell: it is also true for a 4xx reply to the RSET after a message that was accepted,
// and false for a connection lost before the message was sent.
func maySendAgain(err error) (again, replied bool) {
	var sendErr *mail.SendError
	if errors.As(err, &sendErr) {
		code := sendErr.ErrorCode() // 0: not a reply of the server
		switch sendErr.Reason {
		case mail.ErrConnCheck, mail.ErrSMTPMailFrom, mail.ErrSMTPRcptTo:
			return code == 0 || code/100 == 4, code/100 == 4
		case mail.ErrSMTPData, mail.ErrSMTPDataClose:
			// without a reply the server may have taken the message
			return code/100 == 4, code/100 == 4
		}
		return false, false
	}

	// connecting, the greeting, TLS or the login
	var reply *textproto.Error
	if errors.As(err, &reply) {
		return reply.Code/100 == 4, reply.Code/100 == 4
	}
	// a certificate that isn't trusted is none of these
	var netErr net.Error
	return errors.As(err, &netErr) || errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF), false
}
