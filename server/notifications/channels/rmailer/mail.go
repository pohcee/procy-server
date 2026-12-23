package rmailer

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/wneessen/go-mail"

	"github.com/pohcee/procy-server/server/chconfig"
	"github.com/pohcee/procy-server/share/logger"
)

// Mailer sends a mail, once. A failure that is a *NotSentError may be repeated.
type Mailer interface {
	Send(ctx context.Context, to []string, subject string, contentType ContentType, body string) error
}

const MaxHangingMailSends = 20

// ContentType represents a content type for the Msg
type ContentType string

func (t ContentType) Valid() error {
	switch t {
	case ContentTypeTextHTML:
		return nil
	case ContentTypeTextPlain:
		return nil
	default:
		return fmt.Errorf("bad content type: %v", t)
	}

}

// List of common content types
const (
	ContentTypeTextPlain ContentType = "text/plain"
	ContentTypeTextHTML  ContentType = "text/html"
)

type AuthType string

// List of common content types
const (
	AuthTypeNone     AuthType = "none"
	AuthTypeUserPass AuthType = "user-pass"
)

// errNonResponsive: too many sends are hanging already, so this one isn't started.
var errNonResponsive = &NotSentError{err: errors.New("smtp server non-responsive")}

type rMailer struct {
	config    Config
	doomQueue chan struct{}

	l *logger.Logger
}

func (rm rMailer) Send(ctx context.Context, to []string, subject string, contentType ContentType, body string) error {

	if err := contentType.Valid(); err != nil {
		return fmt.Errorf("invalid content type: %v", err)
	}

	select {
	case rm.doomQueue <- struct{}{}:
	default:
		return errNonResponsive
	}
	mailerOut := rm.startSend(ctx, to, subject, contentType, body)

	select {
	case <-ctx.Done():
		select {
		case <-time.After(time.Millisecond):
			// it goes on, and may still succeed
			return fmt.Errorf("timeout sending mail")
		case err := <-mailerOut:
			return err
		}

	case err := <-mailerOut:
		return err
	}

}

func (rm rMailer) send(ctx context.Context, to []string, subject string, contentType ContentType, body string) error {
	m := mail.NewMsg()

	if err := m.From(rm.config.From); err != nil {
		return fmt.Errorf("failed to set From address: %s", err)
	}
	if err := m.To(to...); err != nil {
		return fmt.Errorf("failed to set To address: %s", err)
	}
	if rm.config.ReplyTo != "" {
		if err := m.ReplyTo(rm.config.ReplyTo); err != nil {
			return fmt.Errorf("failed to set Reply-To address: %s", err)
		}
	}

	m.Subject(subject)
	m.SetBodyString(mail.ContentType(contentType), body)

	client, err := rm.buildClient(ctx)
	if err != nil {
		return fmt.Errorf("failed to create mail client: %s", err)
	}

	rm.l.Debugf("dialing and sending mail message")
	err = client.DialAndSendWithContext(ctx, m)
	if err != nil && m.IsDelivered() {
		// the server accepted the mail; only the goodbye failed
		rm.l.Debugf("mail sent, but closing the connection failed: %v", err)
		err = nil
	}
	if err != nil {
		return failed(ctx, fmt.Errorf("failed to send mail: %w", err))
	}

	rm.l.Debugf("sent smtp message: %v", m)
	return nil
}

func (rm rMailer) buildClient(ctx context.Context) (*mail.Client, error) {

	options := []mail.Option{
		mail.WithHELO(rm.config.Domain),
	}

	// a server that doesn't answer is given up a little before ctx ends, so it is known how far the mail got
	if deadline, ok := ctx.Deadline(); ok {
		if wait := time.Until(deadline) * 9 / 10; wait > 0 && wait < mail.DefaultTimeout {
			options = append(options, mail.WithTimeout(wait))
		}
	}

	// as [smtp] documents it and its startup check (chconfig.SMTPConfig.Validate) connects: secure = true is implicit
	// TLS (e.g. port 465); otherwise STARTTLS whenever the server offers it (e.g. a relay on port 587)
	if rm.config.TLS {
		options = append(options, mail.WithSSL(), mail.WithTLSPolicy(mail.TLSMandatory))
	} else {
		options = append(options, mail.WithTLSPolicy(mail.TLSOpportunistic))
	}

	// PLAIN, as the startup check; it is refused without TLS, except to this computer
	if u := rm.config.AuthUserPass; rm.config.AuthType == AuthTypeUserPass && (u.User != "" || u.Pass != "") {
		options = append(options, mail.WithSMTPAuth(mail.SMTPAuthPlain), mail.WithUsername(u.User), mail.WithPassword(u.Pass))
	}

	if rm.config.NoNoop {
		options = append(options, mail.WithoutNoop())
	}

	if rm.config.Port > 0 { // if we have Port, don't let library guess but enforce Port
		options = append(options, mail.WithPort(rm.config.Port))
	}

	client, err := mail.NewClient(
		rm.config.Host,
		options...,
	)

	return client, err
}

// startSend sends the mail on another goroutine, which holds a slot of doomQueue (taken by the caller) until it is done.
func (rm rMailer) startSend(ctx context.Context, to []string, subject string, contentType ContentType, body string) chan error {
	done := make(chan error, 1)
	go func() {
		defer func() { <-rm.doomQueue }()
		done <- rm.send(ctx, to, subject, contentType, body)
		close(done)
	}()

	return done
}

type AuthUserPass struct {
	User string
	Pass string
}

func NewRMailer(config Config, l *logger.Logger) Mailer {
	return rMailer{
		config:    config,
		doomQueue: make(chan struct{}, MaxHangingMailSends),
		l:         l,
	}
}

type Config struct {
	Host         string
	Port         int
	Domain       string
	From         string
	ReplyTo      string // "": answers go to From
	TLS          bool
	AuthType     AuthType
	AuthUserPass AuthUserPass
	NoNoop       bool
}

// smtpHostPort splits an SMTP server address: host, host:port, [ipv6]:port, a bare IPv6 address or a URL
// (scheme://host[:port]). The port is -1 when not given.
func smtpHostPort(server string) (string, int, error) {
	hostport := server
	if strings.Contains(server, "://") {
		u, err := url.Parse(server)
		if err != nil {
			return "", 0, fmt.Errorf("can't parse host from SMTP config: %v", err)
		}
		hostport = u.Host
	}
	host, sPort, err := net.SplitHostPort(hostport)
	if err != nil {
		// no port (or a bare IPv6 address)
		return strings.TrimSuffix(strings.TrimPrefix(hostport, "["), "]"), -1, nil
	}
	if sPort == "" {
		return host, -1, nil
	}
	port, err := strconv.Atoi(sPort)
	if err != nil {
		return "", 0, fmt.Errorf("can't parse port number: %v", err)
	}
	return host, port, nil
}

func ConfigFromSMTPConfig(config chconfig.SMTPConfig) (Config, error) {
	host, port, err := smtpHostPort(config.Server)
	if err != nil {
		return Config{}, err
	}

	emailSplit := strings.Split(config.SenderEmail, "@")
	if len(emailSplit) != 2 {
		return Config{}, fmt.Errorf("can't parse email from SMTP config")
	}

	return Config{
		Host:     host,
		Port:     port,
		Domain:   emailSplit[1],
		From:     config.SenderEmail,
		ReplyTo:  config.ReplyTo,
		TLS:      config.Secure,
		AuthType: AuthTypeUserPass,
		AuthUserPass: AuthUserPass{
			User: config.AuthUsername,
			Pass: config.AuthPassword,
		},
	}, nil
}
