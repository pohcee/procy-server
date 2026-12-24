// Package languages decides the language of the emails the server sends to people: the language a member chose
// (`language` in their preferences document), else their organization's default language, else English. The
// organization's default is stored on Postgres only (table organization_languages); a standalone server has none.
//
// Emails to the platform operators stay English, as do logs, audit entries and API errors.
package languages

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/pohcee/procy-server/server/preferences"
	"github.com/pohcee/procy-server/share/i18n"
	"github.com/pohcee/procy-server/share/logger"
	"github.com/pohcee/procy-server/share/tenant"
)

// PreferenceKey is the member of a user's preferences document that holds their language ("auto" or absent: none).
const PreferenceKey = "language"

// Store keeps the organizations' default languages. Every method works in the tenant of its context.
type Store interface {
	// Get returns the default language of the organization; "" when it has none (English).
	Get(ctx context.Context) (i18n.Lang, error)
	// Set makes lang the organization's default; "" or English removes it. by is who changed it.
	Set(ctx context.Context, lang i18n.Lang, by string) error
}

// Resolver finds the language of an email. Its fields may be nil, and so may a *Resolver: whatever it can't read
// gives the next choice, down to English, never an error.
type Resolver struct {
	// Preferences are the users' preferences (nil: none read).
	Preferences preferences.Store
	// Organizations are the organizations' defaults (nil: none, English).
	Organizations Store
	Log           *logger.Logger
}

// reserved: the tenant is the platform operators' (or another reserved one): its emails stay English.
func reserved(ctx context.Context) bool {
	tid, err := tenant.FromContext(ctx)
	return err != nil || strings.HasPrefix(string(tid), "_")
}

func (r *Resolver) logf(format string, args ...any) {
	if r != nil && r.Log != nil {
		r.Log.Debugf(format, args...)
	}
}

// User returns the language of username, a member of the organization of ctx: their own choice, else the
// organization's default, else English.
func (r *Resolver) User(ctx context.Context, username string) i18n.Lang {
	if r == nil || reserved(ctx) {
		return i18n.English
	}
	if l := r.Chosen(ctx, username); l != "" {
		return l
	}
	return r.Organization(ctx)
}

// Chosen returns the language username chose in the organization of ctx; "" when none.
func (r *Resolver) Chosen(ctx context.Context, username string) i18n.Lang {
	if r == nil || r.Preferences == nil || username == "" || reserved(ctx) {
		return ""
	}
	doc, err := r.Preferences.Get(ctx, username)
	if err != nil {
		r.logf("language of %q: preferences: %v", username, err)
		return ""
	}
	return FromPreferences(doc)
}

// Organization returns the default language of the organization of ctx, else English.
func (r *Resolver) Organization(ctx context.Context) i18n.Lang {
	if r == nil || r.Organizations == nil || reserved(ctx) {
		return i18n.English
	}
	l, err := r.Organizations.Get(ctx)
	if err != nil {
		r.logf("language of the organization: %v", err)
		return i18n.English
	}
	return l.OrEnglish()
}

// UserIn is User in the organization org.
func (r *Resolver) UserIn(ctx context.Context, org, username string) i18n.Lang {
	return r.User(tenant.WithID(ctx, tenant.ID(org)), username)
}

// OrganizationOf is Organization of org.
func (r *Resolver) OrganizationOf(ctx context.Context, org string) i18n.Lang {
	return r.Organization(tenant.WithID(ctx, tenant.ID(org)))
}

// FromPreferences returns the language of a preferences document; "" when it names none of ours (or "auto").
func FromPreferences(doc json.RawMessage) i18n.Lang {
	var members map[string]json.RawMessage
	if json.Unmarshal(doc, &members) != nil {
		return ""
	}
	var s string
	if json.Unmarshal(members[PreferenceKey], &s) != nil {
		return ""
	}
	return i18n.Parse(s)
}

// Recipient is an email address and the login it belongs to ("": an address that is no member's, such as a billing
// address).
type Recipient struct {
	Address, Login string
}

// Group is the addresses an email in one language goes to.
type Group struct {
	Lang i18n.Lang
	To   []string
}

// Group sorts recipients of the organization org by their language (an address that is no login has the
// organization's default), in the order the languages first appear. An address is in one group only.
func (r *Resolver) Group(ctx context.Context, org string, recipients []Recipient) []Group {
	ctx = tenant.WithID(ctx, tenant.ID(org))
	var out []Group
	at := map[i18n.Lang]int{}
	seen := map[string]bool{}
	var orgLang i18n.Lang
	for _, rc := range recipients {
		key := strings.ToLower(rc.Address)
		if rc.Address == "" || seen[key] {
			continue
		}
		seen[key] = true
		l := r.Chosen(ctx, rc.Login)
		if l == "" {
			if orgLang == "" {
				orgLang = r.Organization(ctx)
			}
			l = orgLang
		}
		i, ok := at[l]
		if !ok {
			i = len(out)
			at[l] = i
			out = append(out, Group{Lang: l})
		}
		out[i].To = append(out[i].To, rc.Address)
	}
	return out
}
