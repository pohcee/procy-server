package message

import (
	"context"
	"time"

	"github.com/pohcee/procy-server/share/i18n"
)

// TwoFATitle is the title of a two-factor code's message.
const TwoFATitle = "🔐 RRort Two-Factor Token"

type Data struct {
	Title         string
	SendTo        string
	Token         string
	UserAgent     string
	RemoteAddress string
	TTL           time.Duration
	// Lang is the language of an email to a person (SMTPService); "" is English. The other services get English.
	Lang i18n.Lang
}

type Service interface {
	Send(ctx context.Context, data Data) error
	DeliveryMethod() string
	ValidateReceiver(ctx context.Context, receiver string) error
}

type ServiceMock struct {
	ReturnError error
}

func (s *ServiceMock) Send(_ context.Context, _ Data) error {
	return nil
}

func (s *ServiceMock) DeliveryMethod() string {
	return "mock"
}

func (s *ServiceMock) ValidateReceiver(_ context.Context, _ string) error {
	return s.ReturnError
}
