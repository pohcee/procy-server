package billing_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/pohcee/procy-server/server/billing"
	"github.com/pohcee/procy-server/server/billing/stripe/stripetest"
	"github.com/pohcee/procy-server/server/languages"
	"github.com/pohcee/procy-server/share/i18n"
	"github.com/pohcee/procy-server/share/tenant"
)

// prefs are preferences documents by login.
type prefs map[string]string

func (p prefs) Get(_ context.Context, username string) (json.RawMessage, error) {
	if d, ok := p[username]; ok {
		return json.RawMessage(d), nil
	}
	return json.RawMessage("{}"), nil
}
func (prefs) Merge(context.Context, string, json.RawMessage) (json.RawMessage, error) {
	return nil, errors.New("no")
}
func (prefs) Delete(context.Context, string) error { return nil }

// orgLang is every organization's default language.
type orgLang i18n.Lang

func (o orgLang) Get(ctx context.Context) (i18n.Lang, error) {
	if _, err := tenant.FromContext(ctx); err != nil {
		return "", err
	}
	return i18n.Lang(o), nil
}
func (orgLang) Set(context.Context, i18n.Lang, string) error { return errors.New("no") }

// One notice is one email per language: an administrator in theirs, the others and the billing address (no login) in
// the organization's; the notice is claimed once.
func TestNoticesInEachRecipientsLanguage(t *testing.T) {
	e := newEnvWith(t, func(o *billing.Options) {
		o.Languages = &languages.Resolver{Preferences: prefs{"admin@acme.test": `{"language":"de"}`}, Organizations: orgLang(i18n.French)}
	})
	e.link("acme", "cus_1")
	e.store.Emails["acme"] = append(e.store.Emails["acme"], "boss@acme.test")
	a := e.store.Accts["acme"]
	a.BillingEmail = "pay@acme.test"
	e.store.Accts["acme"] = a
	sub := e.fake.SubscriptionJSON(&stripetest.Subscription{ID: "sub_acme", Customer: "cus_1", Status: "trialing"})
	e.webhook(t, "evt_t", "customer.subscription.trial_will_end", sub)
	e.webhook(t, "evt_t2", "customer.subscription.trial_will_end", sub)
	e.notes.mu.Lock()
	defer e.notes.mu.Unlock()
	assert.Equal(t, []notice{
		{"acme", "Procy-Abrechnung: Ihre Testphase endet bald", []string{"admin@acme.test"}},
		{"acme", "Facturation Procy\u00a0: votre essai se termine bientôt", []string{"boss@acme.test", "pay@acme.test"}},
	}, e.notes.sent)
}
