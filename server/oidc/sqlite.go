package oidc

import (
	"context"
	"crypto/subtle"
	"database/sql"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/jmoiron/sqlx"
)

// SQLiteStore is the Store of a standalone server (api_sessions.db, migration 004). Logins lists the API users,
// whose usernames the email of a sign-in is matched against.
type SQLiteStore struct {
	db *sqlx.DB
	// mu serializes Resolve: the lookup and the pin are one step
	mu     sync.Mutex
	logins func(ctx context.Context) ([]string, error)
	// cliMu serializes the read-then-write steps of CLI sign-ins
	cliMu sync.Mutex
}

var _ Store = (*SQLiteStore)(nil)

// NewSQLiteStore returns the store on db (the api_sessions database).
func NewSQLiteStore(db *sqlx.DB) *SQLiteStore { return &SQLiteStore{db: db} }

// SetLogins sets the list of the API users' usernames.
func (s *SQLiteStore) SetLogins(fn func(ctx context.Context) ([]string, error)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.logins = fn
}

// SaveLogin implements Store.
func (s *SQLiteStore) SaveLogin(ctx context.Context, l Login) error {
	if _, err := s.db.ExecContext(ctx, "DELETE FROM oidc_logins WHERE expires_at < ?", time.Now().UTC()); err != nil {
		return fmt.Errorf("oidc: %w", err)
	}
	if _, err := s.db.ExecContext(ctx, "DELETE FROM oidc_tickets WHERE expires_at < ?", time.Now().UTC().Add(-time.Hour)); err != nil {
		return fmt.Errorf("oidc: %w", err)
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO oidc_logins (state_hash, nonce, verifier, binding_hash, return_to, expires_at, provider,
		connect_user, connect_session) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`, l.StateHash, l.Nonce, l.Verifier, l.BindingHash, l.ReturnTo,
		l.ExpiresAt.UTC(), l.Provider, l.ConnectUser, l.ConnectSession)
	if err != nil {
		return fmt.Errorf("oidc: save sign-in: %w", err)
	}
	return nil
}

// TakeLogin implements Store.
func (s *SQLiteStore) TakeLogin(ctx context.Context, stateHash string, now time.Time) (*Login, error) {
	l := &Login{}
	err := s.db.GetContext(ctx, l, `DELETE FROM oidc_logins WHERE state_hash = ?
		RETURNING state_hash, nonce, verifier, binding_hash, return_to, expires_at, provider, connect_user, connect_session`, stateHash)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("oidc: take sign-in: %w", err)
	}
	if !l.ExpiresAt.After(now) {
		return nil, ErrNotFound
	}
	return l, nil
}

// SaveTicket implements Store.
func (s *SQLiteStore) SaveTicket(ctx context.Context, t Ticket) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO oidc_tickets (code_hash, username, binding_hash, expires_at, provider, purpose, session_id,
		return_to, id_issuer, id_subject, id_email, id_group, id_tenant, id_account, id_name) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		t.CodeHash, t.Username, t.BindingHash, t.ExpiresAt.UTC(), t.Provider, t.Purpose, t.SessionID, t.ReturnTo, t.IDIssuer, t.IDSubject,
		t.IDEmail, t.IDGroup, t.IDTenant, t.IDAccount, t.IDName)
	if err != nil {
		return fmt.Errorf("oidc: save sign-in code: %w", err)
	}
	return nil
}

// GetTicket implements Store.
func (s *SQLiteStore) GetTicket(ctx context.Context, codeHash string, now time.Time) (*Ticket, error) {
	var row struct {
		Ticket
		UsedAt *time.Time `db:"used_at"`
	}
	err := s.db.GetContext(ctx, &row, `SELECT code_hash, username, binding_hash, expires_at, provider, purpose, session_id, return_to,
		id_issuer, id_subject, id_email, id_group, id_tenant, id_account, id_name, used_at FROM oidc_tickets WHERE code_hash = ?`, codeHash)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("oidc: sign-in code: %w", err)
	}
	if row.UsedAt != nil || !row.ExpiresAt.After(now) {
		return nil, ErrExpired
	}
	return &row.Ticket, nil
}

// UseTicket implements Store.
func (s *SQLiteStore) UseTicket(ctx context.Context, codeHash string, now time.Time) error {
	res, err := s.db.ExecContext(ctx, "UPDATE oidc_tickets SET used_at = ? WHERE code_hash = ? AND used_at IS NULL AND expires_at > ?",
		now.UTC(), codeHash, now.UTC())
	if err != nil {
		return fmt.Errorf("oidc: use sign-in code: %w", err)
	}
	if n, err := res.RowsAffected(); err != nil || n != 1 {
		return ErrExpired
	}
	return nil
}

// Resolve implements Store.
func (s *SQLiteStore) Resolve(ctx context.Context, id Identity, pin bool, groups []string) (Resolution, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.logins == nil {
		return Resolution{}, ErrUnknownAccount
	}
	all, err := s.logins(ctx)
	if err != nil {
		return Resolution{}, err
	}
	id.Issuer = NormalizeIssuer(id.Issuer)
	iss, bare := issuerForms(id.Issuer)
	var username string
	err = s.db.GetContext(ctx, &username, "SELECT username FROM oidc_identities WHERE issuer IN (?, ?) AND subject = ? LIMIT 1", iss, bare, id.Subject)
	if err == nil && !contains(all, username) {
		// the login was deleted or renamed: the pin was for its former owner
		if _, err := s.db.ExecContext(ctx, "DELETE FROM oidc_identities WHERE username = ?", username); err != nil {
			return Resolution{}, fmt.Errorf("oidc: %w", err)
		}
		err = sql.ErrNoRows
	}
	switch {
	case err == nil:
		_, err := s.db.ExecContext(ctx, "UPDATE oidc_identities SET last_login_at = ?, email = ? WHERE issuer IN (?, ?) AND subject = ?",
			time.Now().UTC(), id.Email, iss, bare, id.Subject)
		if err != nil {
			return Resolution{}, fmt.Errorf("oidc: %w", err)
		}
		return Resolution{Username: username, Pinned: true}, nil
	case !errors.Is(err, sql.ErrNoRows):
		return Resolution{}, fmt.Errorf("oidc: identity: %w", err)
	}
	if !id.Linkable {
		return Resolution{}, ErrNotLinkable
	}
	username, err = matchEmail(all, id.Email)
	if err != nil {
		return Resolution{}, err
	}
	group := groupOf(id)
	var pins []struct {
		Issuer   string `db:"issuer"`
		Group    string `db:"issuer_group"`
		Released bool   `db:"released"`
	}
	if err := s.db.SelectContext(ctx, &pins, `SELECT issuer, `+PinGroupSQL+` AS issuer_group, issuer_group = '' AS released
			FROM oidc_identities WHERE username = ?`, username); err != nil {
		return Resolution{}, fmt.Errorf("oidc: identity: %w", err)
	}
	for _, p := range pins {
		if p.Issuer == id.Issuer || p.Group == group {
			return Resolution{}, ErrMismatch
		}
	}
	if len(pins) > 0 {
		for _, p := range pins {
			if groups == nil || contains(groups, p.Group) {
				return Resolution{Username: username}, ErrOtherProvider
			}
		}
		// only providers no longer configured: the address is confirmed first, unless the released version would
		// have linked it (Identity.ReleasedLink, every pin the released version's)
		released := id.ReleasedLink
		for _, p := range pins {
			released = released && p.Released
		}
		if !id.Confirmed && !released {
			return Resolution{Username: username}, ErrConfirmFirst
		}
	}
	if !pin {
		return Resolution{Username: username}, nil
	}
	if err := s.insertPin(ctx, username, id); err != nil {
		return Resolution{}, err
	}
	return Resolution{Username: username, Linked: true}, nil
}

func (s *SQLiteStore) insertPin(ctx context.Context, username string, id Identity) error {
	now := time.Now().UTC()
	_, err := s.db.ExecContext(ctx, `INSERT INTO oidc_identities (issuer, subject, username, email, linked_at, last_login_at, issuer_group)
		VALUES (?, ?, ?, ?, ?, ?, ?)`, id.Issuer, id.Subject, username, id.Email, now, now, groupOf(id))
	if err != nil {
		return fmt.Errorf("oidc: pin identity: %w", err)
	}
	return nil
}

// groupOf is the group id is pinned under ("" is its issuer).
func groupOf(id Identity) string {
	if id.Group != "" {
		return id.Group
	}
	return id.Issuer
}

// Link implements Store.
func (s *SQLiteStore) Link(ctx context.Context, username string, id Identity) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	id.Issuer = NormalizeIssuer(id.Issuer)
	iss, bare := issuerForms(id.Issuer)
	var owner string
	err := s.db.GetContext(ctx, &owner, "SELECT username FROM oidc_identities WHERE issuer IN (?, ?) AND subject = ? LIMIT 1", iss, bare, id.Subject)
	switch {
	case err == nil && owner == username:
		return nil
	case err == nil:
		return ErrMismatch
	case !errors.Is(err, sql.ErrNoRows):
		return fmt.Errorf("oidc: identity: %w", err)
	}
	var n int
	if err := s.db.GetContext(ctx, &n, `SELECT count(*) FROM oidc_identities WHERE username = ?
			AND (issuer = ? OR `+PinGroupSQL+` = ?)`, username, id.Issuer, groupOf(id)); err != nil {
		return fmt.Errorf("oidc: identity: %w", err)
	}
	if n > 0 {
		return ErrMismatch
	}
	return s.insertPin(ctx, username, id)
}

const confirmationColumns = `token_hash, code_hash, binding_hash, provider, issuer, subject, email, issuer_group, idp_tenant,
	return_to, ip, account, display_name, attempts, created_at, expires_at, used_at`

// confirmationsLimited reports whether a limit of l is reached by the confirmations other than tokenHash (all for
// "") of email (when not ""), of the identity and from ip.
func (s *SQLiteStore) confirmationsLimited(ctx context.Context, tx *sqlx.Tx, tokenHash, email, issuer, subject, ip string,
	l ConfirmationLimits) (bool, error) {
	since := l.Since.UTC()
	var n int
	if email != "" {
		if err := tx.GetContext(ctx, &n, "SELECT count(*) FROM oidc_confirmations WHERE email = ? AND created_at >= ? AND token_hash != ?",
			email, since, tokenHash); err != nil {
			return false, err
		}
		if n >= l.Email {
			return true, nil
		}
	}
	if err := tx.GetContext(ctx, &n, `SELECT count(*) FROM oidc_confirmations WHERE issuer = ? AND subject = ? AND created_at >= ?
		AND token_hash != ?`, issuer, subject, since, tokenHash); err != nil {
		return false, err
	}
	if n >= l.Identity {
		return true, nil
	}
	if err := tx.GetContext(ctx, &n, "SELECT count(*) FROM oidc_confirmations WHERE ip = ? AND created_at >= ? AND token_hash != ?",
		ip, since, tokenHash); err != nil {
		return false, err
	}
	return n >= l.IP, nil
}

// ReserveConfirmation implements Store. The store's lock and a transaction make the count and the insert one step
// (one process uses a SQLite database).
func (s *SQLiteStore) ReserveConfirmation(ctx context.Context, c Confirmation, l ConfirmationLimits) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, err := s.db.BeginTxx(ctx, nil)
	if err != nil {
		return fmt.Errorf("oidc: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, "DELETE FROM oidc_confirmations WHERE expires_at < ?", time.Now().UTC().Add(-24*time.Hour)); err != nil {
		return fmt.Errorf("oidc: %w", err)
	}
	limited, err := s.confirmationsLimited(ctx, tx, "", c.Email, c.Issuer, c.Subject, c.IP, l)
	if err != nil {
		return fmt.Errorf("oidc: count confirmations: %w", err)
	}
	if limited {
		return ErrLimited
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO oidc_confirmations (token_hash, code_hash, binding_hash, provider, issuer, subject, email,
		issuer_group, idp_tenant, return_to, ip, account, display_name, attempts, created_at, expires_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 0, ?, ?)`,
		c.TokenHash, c.CodeHash, c.BindingHash, c.Provider, c.Issuer, c.Subject, c.Email, c.Group, c.TenantID, c.ReturnTo, c.IP,
		c.Account, c.DisplayName, c.CreatedAt.UTC(), c.ExpiresAt.UTC())
	if err != nil {
		return fmt.Errorf("oidc: save confirmation: %w", err)
	}
	return tx.Commit()
}

// GetConfirmation implements Store.
func (s *SQLiteStore) GetConfirmation(ctx context.Context, tokenHash, bindingHash string, now time.Time) (*Confirmation, error) {
	c := &Confirmation{}
	err := s.db.GetContext(ctx, c, "SELECT "+confirmationColumns+" FROM oidc_confirmations WHERE token_hash = ?", tokenHash)
	if err == nil && subtle.ConstantTimeCompare([]byte(c.BindingHash), []byte(bindingHash)) != 1 {
		return nil, ErrOtherBrowser
	}
	if errors.Is(err, sql.ErrNoRows) || err == nil && (c.UsedAt != nil || !c.ExpiresAt.After(now) || c.Attempts >= ConfirmationAttempts) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("oidc: confirmation: %w", err)
	}
	return c, nil
}

// TryConfirmation implements Store.
func (s *SQLiteStore) TryConfirmation(ctx context.Context, tokenHash, bindingHash, codeHash string, now time.Time) (*Confirmation, int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	c := &Confirmation{}
	err := s.db.GetContext(ctx, c, "SELECT "+confirmationColumns+" FROM oidc_confirmations WHERE token_hash = ?", tokenHash)
	if err == nil && subtle.ConstantTimeCompare([]byte(c.BindingHash), []byte(bindingHash)) != 1 {
		// another browser (or its cookie expired): no attempt counted
		return nil, 0, ErrOtherBrowser
	}
	if errors.Is(err, sql.ErrNoRows) {
		return nil, 0, ErrNotFound
	}
	if err != nil {
		return nil, 0, fmt.Errorf("oidc: confirmation: %w", err)
	}
	if c.CodeHash == "" {
		// no address yet (SetConfirmationEmail), so no code was sent
		return nil, 0, ErrNotFound
	}
	if c.UsedAt != nil || !c.ExpiresAt.After(now) || c.Attempts >= ConfirmationAttempts {
		return nil, 0, ErrExpired
	}
	if subtle.ConstantTimeCompare([]byte(c.CodeHash), []byte(codeHash)) != 1 {
		if _, err := s.db.ExecContext(ctx, "UPDATE oidc_confirmations SET attempts = attempts + 1 WHERE token_hash = ?", tokenHash); err != nil {
			return nil, 0, fmt.Errorf("oidc: confirmation: %w", err)
		}
		left := ConfirmationAttempts - c.Attempts - 1
		if left <= 0 {
			return nil, 0, ErrExpired
		}
		return nil, left, ErrWrongCode
	}
	if _, err := s.db.ExecContext(ctx, "UPDATE oidc_confirmations SET used_at = ? WHERE token_hash = ?", now.UTC(), tokenHash); err != nil {
		return nil, 0, fmt.Errorf("oidc: confirmation: %w", err)
	}
	return c, 0, nil
}

// SetConfirmationEmail implements Store.
func (s *SQLiteStore) SetConfirmationEmail(ctx context.Context, tokenHash, bindingHash, email, codeHash, ip string, now time.Time,
	l ConfirmationLimits) (*Confirmation, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, err := s.db.BeginTxx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("oidc: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	c := &Confirmation{}
	err = tx.GetContext(ctx, c, "SELECT "+confirmationColumns+` FROM oidc_confirmations WHERE token_hash = ? AND email = '' AND code_hash = ''
		AND used_at IS NULL AND expires_at > ?`, tokenHash, now.UTC())
	if err == nil && subtle.ConstantTimeCompare([]byte(c.BindingHash), []byte(bindingHash)) != 1 {
		return nil, ErrOtherBrowser
	}
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("oidc: confirmation: %w", err)
	}
	limited, err := s.confirmationsLimited(ctx, tx, tokenHash, email, c.Issuer, c.Subject, ip, l)
	if err != nil {
		return nil, fmt.Errorf("oidc: count confirmations: %w", err)
	}
	if limited {
		return nil, ErrLimited
	}
	res, err := tx.ExecContext(ctx, "UPDATE oidc_confirmations SET email = ?, code_hash = ? WHERE token_hash = ? AND email = '' AND code_hash = ''",
		email, codeHash, tokenHash)
	if err != nil {
		return nil, fmt.Errorf("oidc: confirmation: %w", err)
	}
	if n, _ := res.RowsAffected(); n != 1 {
		return nil, ErrNotFound
	}
	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("oidc: confirmation: %w", err)
	}
	c.Email, c.CodeHash = email, codeHash
	return c, nil
}

func contains(list []string, s string) bool {
	for _, l := range list {
		if l == s {
			return true
		}
	}
	return false
}

// matchEmail returns the one login of logins equal to email ignoring case.
func matchEmail(logins []string, email string) (string, error) {
	want, ok := NormalizeEmail(email)
	if !ok {
		return "", ErrUnknownAccount
	}
	var found []string
	for _, l := range logins {
		if n, ok := NormalizeEmail(l); ok && n == want {
			found = append(found, l)
		}
	}
	switch len(found) {
	case 0:
		return "", ErrUnknownAccount
	case 1:
		return found[0], nil
	}
	return "", ErrAmbiguous
}

// Linked implements Store.
func (s *SQLiteStore) Linked(ctx context.Context, usernames []string) (map[string][]string, error) {
	out := map[string][]string{}
	if len(usernames) == 0 {
		return out, nil
	}
	q, args, err := sqlx.In(`SELECT DISTINCT username, `+PinGroupSQL+` AS issuer_group FROM oidc_identities
		WHERE username IN (?) ORDER BY username, issuer_group`, usernames)
	if err != nil {
		return nil, err
	}
	var rows []struct {
		Username string `db:"username"`
		Group    string `db:"issuer_group"`
	}
	if err := s.db.SelectContext(ctx, &rows, s.db.Rebind(q), args...); err != nil {
		return nil, fmt.Errorf("oidc: identities: %w", err)
	}
	for _, r := range rows {
		out[r.Username] = append(out[r.Username], r.Group)
	}
	return out, nil
}

// Identities implements Store.
func (s *SQLiteStore) Identities(ctx context.Context, username string) ([]PinnedIdentity, error) {
	out := []PinnedIdentity{}
	err := s.db.SelectContext(ctx, &out, `SELECT issuer, `+PinGroupSQL+` AS issuer_group, email, linked_at,
		last_login_at FROM oidc_identities WHERE username = ? ORDER BY linked_at, issuer`, username)
	if err != nil {
		return nil, fmt.Errorf("oidc: identities: %w", err)
	}
	return out, nil
}

// Unlink implements Store.
func (s *SQLiteStore) Unlink(ctx context.Context, username, group string) error {
	if _, err := s.db.ExecContext(ctx, `DELETE FROM oidc_identities WHERE username = ?
			AND (? = '' OR `+PinGroupSQL+` = ?)`, username, group, group); err != nil {
		return fmt.Errorf("oidc: unlink: %w", err)
	}
	return nil
}
