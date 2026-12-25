package accessrequests_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	ar "github.com/pohcee/procy-server/server/accessrequests"
	"github.com/pohcee/procy-server/share/i18n"
)

// Every email is in its reader's language: two approvers of different languages each get theirs, and the
// requester's answer is in the requester's; a reader without one gets English.
func TestEmailsInEachReadersLanguage(t *testing.T) {
	h := newHarness(t, true)
	langs := map[string]i18n.Lang{"admin@example.com": i18n.German, "approver@example.com": i18n.French, "vendor@example.com": i18n.Spanish}
	h.m = ar.New(ar.Options{Store: h.store, Clients: h.clients,
		Groups: fakeGroups{group("site", "c1", "c2"), group("office", "c3")},
		Users:  fakeUsers{admin, vendor, approver, member}, Notify: h.mail, Audit: h.audit,
		LinkBase: func(context.Context) string { return "https://procy.example" }, Now: func() time.Time { return h.now },
		Language: func(_ context.Context, username string) i18n.Lang { return langs[username] }})

	r := h.ask(ctxA, t, member, "c1", nil, 30)
	bySubject := map[string]string{}
	h.mail.mu.Lock()
	for _, m := range h.mail.sent {
		bySubject[m.to] = m.subject
		assert.Contains(t, m.body, "https://procy.example", "the link in every language")
	}
	h.mail.sent = nil
	h.mail.mu.Unlock()
	require.Len(t, bySubject, 2, "the approver and the administrator")
	assert.True(t, strings.HasPrefix(bySubject["admin@example.com"], "Zugriffsanfrage: member möchte Zugriff auf "), bySubject)
	assert.True(t, strings.HasPrefix(bySubject["approver@example.com"], "Demande d’accès de member\u00a0: "), bySubject)

	h.approve(ctxA, t, approver, r.ID, 30)
	h.mail.mu.Lock()
	defer h.mail.mu.Unlock()
	require.Len(t, h.mail.sent, 1)
	assert.Equal(t, "member@example.com", h.mail.sent[0].to)
	assert.True(t, strings.HasPrefix(h.mail.sent[0].subject, "Access request approved: "), "member has no language: %s", h.mail.sent[0].subject)
}

// The requester's own language.
func TestRequesterInTheirLanguage(t *testing.T) {
	h := newHarness(t, true)
	h.m = ar.New(ar.Options{Store: h.store, Clients: h.clients,
		Groups: fakeGroups{group("site", "c1", "c2"), group("office", "c3")},
		Users:  fakeUsers{admin, vendor, approver}, Notify: h.mail, Audit: h.audit, Now: func() time.Time { return h.now },
		Language: func(_ context.Context, username string) i18n.Lang {
			if username == vendor.Username {
				return i18n.Spanish
			}
			return ""
		}})
	r := h.ask(ctxA, t, vendor, "c1", nil, 30)
	_, err := h.m.Decide(ctxA, signedIn(approver), r.ID, ar.Decision{Approve: false, Comment: "no"})
	require.NoError(t, err)
	h.mail.mu.Lock()
	defer h.mail.mu.Unlock()
	last := h.mail.sent[len(h.mail.sent)-1]
	assert.Equal(t, vendor.Username, last.to)
	assert.True(t, strings.HasPrefix(last.subject, "Solicitud de acceso denegada: "), last.subject)
	for _, m := range h.mail.sent[:len(h.mail.sent)-1] {
		assert.True(t, strings.HasPrefix(m.subject, "Access request: "), "approvers without a language: %s", m.subject)
	}
}
