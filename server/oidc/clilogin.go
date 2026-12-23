package oidc

import (
	"crypto/rand"
	"errors"
	"fmt"
	"math/big"
	"strings"
	"time"
)

// CLI sign-in ("procy login", a device authorization grant in the style of RFC 8628): the CLI asks for a pending
// sign-in (POST /cli-login) and shows a short user code; the person approves it in the web UI with a session of the
// organization the CLI is to use; the CLI polls with its device code (POST /cli-login/token) and gets a session.
// Both codes are stored as hashes only (Hash). The records live in the shared store, so any node serves any step.

// Lifetimes and pacing of a CLI sign-in.
const (
	// CLILoginTTL is how long a pending CLI sign-in may be approved and its session fetched.
	CLILoginTTL = 10 * time.Minute
	// CLILoginInterval is the polling interval the CLI is told.
	CLILoginInterval = 5 * time.Second
	// CLILoginGrace is how long an expired CLI sign-in is kept, so that a late poll learns it expired.
	CLILoginGrace = time.Hour
	// CLIPollSlack is the share of the interval a poll must wait after the last accepted one (network jitter).
	CLIPollSlack = 0.8
	// CLIClientNameMax bounds the client name a CLI gives.
	CLIClientNameMax = 64
	// userCodeLen is the length of a user code (without the dash).
	userCodeLen = 8
	// userCodeAlphabet has no characters that read alike: no 0/O, 1/I/L.
	userCodeAlphabet = "ABCDEFGHJKMNPQRSTUVWXYZ23456789"
)

// States of a CLI sign-in (CLILogin.State).
const (
	CLIStatePending  = "pending"
	CLIStateApproved = "approved"
	CLIStateDenied   = "denied"
	CLIStateExpired  = "expired"
)

var (
	// ErrConflict: a CLI sign-in with the same device or user code exists (a new code is drawn).
	ErrConflict = errors.New("oidc: code in use")
	// ErrDecided: the CLI sign-in was approved or denied already.
	ErrDecided = errors.New("oidc: CLI sign-in approved or denied already")
)

// CLILogin is a CLI sign-in. Until it is approved it belongs to no organization.
type CLILogin struct {
	DeviceCodeHash string    `db:"device_code_hash"`
	UserCodeHash   string    `db:"user_code_hash"`
	ClientName     string    `db:"client_name"`
	IP             string    `db:"ip"`
	UserAgent      string    `db:"user_agent"`
	CreatedAt      time.Time `db:"created_at"`
	ExpiresAt      time.Time `db:"expires_at"`
	// Interval is the polling interval in seconds.
	Interval   int        `db:"poll_interval"`
	LastPollAt *time.Time `db:"last_poll_at"`
	// ApprovedBy is the login that approved it, "" while pending (or denied).
	ApprovedBy string `db:"approved_by"`
	// TenantID is the organization of the approving session; AuthMethod how that session signed in.
	TenantID   string `db:"tenant_id"`
	AuthMethod string `db:"auth_method"`
	// AuthProvider is the provider the approving session signed in through ("" for a password, or the first
	// provider when approved by an earlier release).
	AuthProvider string `db:"auth_provider"`
	// SessionID is the approving session, 0 for one approved by an older server; SignedInAt when its user signed in.
	SessionID  int64 `db:"approved_session"`
	SignedInAt int64 `db:"approver_signed_in_at"`
	Denied     bool  `db:"denied"`
	// Used: the session was issued (the sign-in is consumed).
	Used bool `db:"used"`
}

// State is the state of l at now, for the confirmation page.
func (l *CLILogin) State(now time.Time) string {
	switch {
	case l.Denied:
		return CLIStateDenied
	case l.ApprovedBy != "":
		return CLIStateApproved
	case !l.ExpiresAt.After(now):
		return CLIStateExpired
	}
	return CLIStatePending
}

// CLIDecision is the approval (or denial) of a CLI sign-in.
type CLIDecision struct {
	// All but Denied bind an approval to the approving session; empty for a denial.
	ApprovedBy   string
	TenantID     string
	AuthMethod   string
	AuthProvider string
	SessionID    int64
	SignedInAt   int64
	Denied       bool
}

// PollTooSoon reports whether a poll at now comes too soon after the last accepted poll of l.
func (l *CLILogin) PollTooSoon(now time.Time) bool {
	if l.LastPollAt == nil {
		return false
	}
	return now.Sub(*l.LastPollAt) < time.Duration(float64(l.Interval)*CLIPollSlack*float64(time.Second))
}

// NewUserCode returns a random user code: userCodeLen characters of userCodeAlphabet, without the dash.
func NewUserCode() (string, error) {
	var b strings.Builder
	alphabet := big.NewInt(int64(len(userCodeAlphabet)))
	for i := 0; i < userCodeLen; i++ {
		n, err := rand.Int(rand.Reader, alphabet)
		if err != nil {
			return "", fmt.Errorf("oidc: random: %w", err)
		}
		b.WriteByte(userCodeAlphabet[n.Int64()])
	}
	return b.String(), nil
}

// FormatUserCode shows a user code as people type it: ABCD-EFGH.
func FormatUserCode(code string) string {
	if len(code) != userCodeLen {
		return code
	}
	return code[:userCodeLen/2] + "-" + code[userCodeLen/2:]
}

// NormalizeUserCode returns the user code s as typed (any case, with or without the dash or spaces) in the form
// that is hashed; false when s can't be a user code.
func NormalizeUserCode(s string) (string, bool) {
	s = strings.ToUpper(strings.NewReplacer("-", "", " ", "").Replace(strings.TrimSpace(s)))
	if len(s) != userCodeLen {
		return "", false
	}
	for i := 0; i < len(s); i++ {
		if !strings.ContainsRune(userCodeAlphabet, rune(s[i])) {
			return "", false
		}
	}
	return s, true
}
