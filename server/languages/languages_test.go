package languages

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/pohcee/procy-server/share/i18n"
	"github.com/pohcee/procy-server/share/tenant"
)

// prefs is a preferences.Store of documents by tenant and username.
type prefs struct {
	docs map[string]string
	err  error
}

func (p prefs) Get(ctx context.Context, username string) (json.RawMessage, error) {
	if p.err != nil {
		return nil, p.err
	}
	tid, err := tenant.FromContext(ctx)
	if err != nil {
		return nil, err
	}
	if d, ok := p.docs[string(tid)+"/"+username]; ok {
		return json.RawMessage(d), nil
	}
	return json.RawMessage("{}"), nil
}

func (prefs) Merge(context.Context, string, json.RawMessage) (json.RawMessage, error) {
	return nil, errors.New("no")
}
func (prefs) Delete(context.Context, string) error { return nil }

// orgs is a Store in memory.
type orgs struct {
	langs map[tenant.ID]i18n.Lang
	err   error
}

func (o *orgs) Get(ctx context.Context) (i18n.Lang, error) {
	if o.err != nil {
		return "", o.err
	}
	tid, err := tenant.FromContext(ctx)
	if err != nil {
		return "", err
	}
	return o.langs[tid], nil
}

func (o *orgs) Set(ctx context.Context, l i18n.Lang, _ string) error {
	tid, err := tenant.FromContext(ctx)
	if err != nil {
		return err
	}
	o.langs[tid] = l
	return nil
}

func TestResolverOrder(t *testing.T) {
	p := prefs{docs: map[string]string{
		"acme/de@x.io":    `{"language":"de-AT","theme":"dark"}`,
		"acme/auto@x.io":  `{"language":"auto"}`,
		"acme/nl@x.io":    `{"language":"nl"}`,
		"acme/bad@x.io":   `{"language":7}`,
		"beta/de@x.io":    `{"language":"ja"}`,
		"_system/op@x.io": `{"language":"fr"}`,
	}}
	o := &orgs{langs: map[tenant.ID]i18n.Lang{"acme": i18n.Spanish, "_system": i18n.Italian}}
	r := &Resolver{Preferences: p, Organizations: o}
	ctx := context.Background()
	for _, c := range []struct {
		org, user string
		want      i18n.Lang
	}{
		{"acme", "de@x.io", i18n.German},      // their own choice
		{"beta", "de@x.io", i18n.Japanese},    // their choice in that organization
		{"acme", "auto@x.io", i18n.Spanish},   // auto: the organization's
		{"acme", "nl@x.io", i18n.Spanish},     // not ours: the organization's
		{"acme", "bad@x.io", i18n.Spanish},    // unreadable: the organization's
		{"acme", "nobody@x.io", i18n.Spanish}, // no document
		{"beta", "nobody@x.io", i18n.English}, // no default
		{"_system", "op@x.io", i18n.English},  // the operators' emails stay English
	} {
		assert.Equal(t, c.want, r.UserIn(ctx, c.org, c.user), "%s %s", c.org, c.user)
	}
	assert.Equal(t, i18n.English, r.User(ctx, "de@x.io"), "no tenant")
	assert.Equal(t, i18n.Spanish, r.OrganizationOf(ctx, "acme"))
	assert.Equal(t, i18n.English, r.OrganizationOf(ctx, "_system"))

	// every failure gives the next step
	broken := &Resolver{Preferences: prefs{err: errors.New("down")}, Organizations: o}
	assert.Equal(t, i18n.Spanish, broken.UserIn(ctx, "acme", "de@x.io"))
	worse := &Resolver{Preferences: prefs{err: errors.New("down")}, Organizations: &orgs{err: errors.New("down")}}
	assert.Equal(t, i18n.English, worse.UserIn(ctx, "acme", "de@x.io"))
	assert.Equal(t, i18n.German, (&Resolver{Preferences: p}).UserIn(ctx, "acme", "de@x.io"), "no store of defaults")
	assert.Equal(t, i18n.Spanish, (&Resolver{Organizations: o}).UserIn(ctx, "acme", "de@x.io"), "no preferences")
	var none *Resolver
	assert.Equal(t, i18n.English, none.UserIn(ctx, "acme", "de@x.io"))
	assert.Equal(t, i18n.English, none.OrganizationOf(ctx, "acme"))
}

func TestGroup(t *testing.T) {
	p := prefs{docs: map[string]string{
		"acme/de@x.io":  `{"language":"de"}`,
		"acme/admin":    `{"language":"fr"}`,
		"acme/de2@x.io": `{"language":"de"}`,
		"acme/en@x.io":  `{"language":"en"}`,
	}}
	r := &Resolver{Preferences: p, Organizations: &orgs{langs: map[tenant.ID]i18n.Lang{"acme": i18n.Italian}}}
	got := r.Group(context.Background(), "acme", []Recipient{
		{Address: "de@x.io", Login: "de@x.io"},
		{Address: "billing@x.io"},               // no login: the organization's default
		{Address: "admin@x.io", Login: "admin"}, // a 2FA address: its login's choice
		{Address: "DE@x.io", Login: "de@x.io"},  // once
		{Address: "de2@x.io", Login: "de2@x.io"},
		{Address: "en@x.io", Login: "en@x.io"},
		{Address: "other@x.io", Login: "other@x.io"}, // no choice
	})
	assert.Equal(t, []Group{
		{Lang: i18n.German, To: []string{"de@x.io", "de2@x.io"}},
		{Lang: i18n.Italian, To: []string{"billing@x.io", "other@x.io"}},
		{Lang: i18n.French, To: []string{"admin@x.io"}},
		{Lang: i18n.English, To: []string{"en@x.io"}},
	}, got)
	var none *Resolver
	assert.Equal(t, []Group{{Lang: i18n.English, To: []string{"a@x.io", "b@x.io"}}},
		none.Group(context.Background(), "acme", []Recipient{{Address: "a@x.io", Login: "a@x.io"}, {Address: "b@x.io"}}))
}
