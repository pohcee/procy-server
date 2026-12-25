package message

import (
	"context"
	"crypto/tls"
	"fmt"
	"net"
	"net/smtp"

	"github.com/jordan-wright/email"

	email2 "github.com/pohcee/procy-server/share/email"
	"github.com/pohcee/procy-server/share/i18n"
)

type SMTPService struct {
	Auth      smtp.Auth
	HostPort  string
	From      string
	TLSConfig *tls.Config
}

func NewSMTPService(hostPort, username, password, fromEmail string, withTLS bool) (*SMTPService, error) {
	host, _, err := net.SplitHostPort(hostPort)
	if err != nil {
		return nil, err
	}

	s := &SMTPService{
		HostPort: hostPort,
		From:     fromEmail,
	}
	if username != "" || password != "" {
		s.Auth = smtp.PlainAuth("", username, password, host)
	}
	if withTLS {
		s.TLSConfig = &tls.Config{
			ServerName: host,
			MinVersion: tls.VersionTLS12,
		}
	}
	return s, nil
}

// twoFAMail is the email of a two-factor code, in data.Lang.
func twoFAMail(data Data) (subject, body string) {
	body = i18n.Sprintf(data.Lang, `You have requested a token for the login to your RPort server.
The token is: %s

The token has been requested from %s
with user agent %s.
Token is valid for %.0f seconds.`, data.Token, data.RemoteAddress, data.UserAgent, data.TTL.Seconds())
	subject = data.Title
	if subject == TwoFATitle {
		subject = i18n.T(data.Lang, "🔐 RRort Two-Factor Token")
	}
	return subject, body
}

func (s *SMTPService) Send(_ context.Context, data Data) error {
	subject, message := twoFAMail(data)
	e := &email.Email{
		From:    s.From,
		To:      []string{data.SendTo},
		Subject: subject,
		Text:    []byte(message),
	}

	if s.TLSConfig != nil {
		err := e.SendWithTLS(s.HostPort, s.Auth, s.TLSConfig)
		if err != nil {
			return fmt.Errorf("failed to send email using TLS: %v", err)
		}
	} else {
		err := e.Send(s.HostPort, s.Auth)
		if err != nil {
			return fmt.Errorf("failed to send email: %v", err)
		}
	}

	return nil
}

func (s *SMTPService) DeliveryMethod() string {
	return "email"
}

func (s *SMTPService) ValidateReceiver(_ context.Context, email string) error {
	return email2.Validate(email)
}
