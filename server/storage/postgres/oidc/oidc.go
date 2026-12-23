// Package oidc is the Postgres storage of OpenID Connect sign-in (migration 1700): pending sign-ins and sign-in
// codes (shared by every node), the identities pinned to accounts and the sign-in policy.
package oidc

import (
	"context"
	"crypto/subtle"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/jmoiron/sqlx"

	"github.com/pohcee/procy-server/server/oidc"
	"github.com/pohcee/procy-server/server/storage/postgres"
)

// Store is the Postgres oidc.Store and oidc.Policies, on the application connection.
type Store struct {
	db *sqlx.DB
}

var (
	_ oidc.Store    = (*Store)(nil)
	_ oidc.Policies = (*Store)(nil)
)

// New returns the store on db.
func New(db *sqlx.DB) *Store { return &Store{db: db} }

// SaveLogin implements oidc.Store. It deletes expired sign-ins and codes on the way.
func (s *Store) SaveLogin(ctx context.Context, l oidc.Login) error {
	if _, err := s.db.ExecContext(ctx, "DELETE FROM oidc_logins WHERE expires_at < now()"); err != nil {
		return fmt.Errorf("oidc: %w", err)
	}
	if _, err := s.db.ExecContext(ctx, "DELETE FROM oidc_tickets WHERE expires_at < now() - interval '1 hour'"); err != nil {
		return fmt.Errorf("oidc: %w", err)
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO oidc_logins (state_hash, nonce, verifier, binding_hash, return_to, expires_at, provider,
		connect_user, connect_session) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)`, l.StateHash, l.Nonce, l.Verifier, l.BindingHash, l.ReturnTo,
		l.ExpiresAt, l.Provider, l.ConnectUser, l.ConnectSession)
	if err != nil {
		return fmt.Errorf("oidc: save sign-in: %w", err)
	}
	return nil
}

// TakeLogin implements oidc.Store.
func (s *Store) TakeLogin(ctx context.Context, stateHash string, now time.Time) (*oidc.Login, error) {
	l := &oidc.Login{}
	err := s.db.GetContext(ctx, l, `DELETE FROM oidc_logins WHERE state_hash = $1
		RETURNING state_hash, nonce, verifier, binding_hash, return_to, expires_at, provider, connect_user, connect_session`, stateHash)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, oidc.ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("oidc: take sign-in: %w", err)
	}
	if !l.ExpiresAt.After(now) {
		return nil, oidc.ErrNotFound
	}
	return l, nil
}

// SaveTicket implements oidc.Store.
func (s *Store) SaveTicket(ctx context.Context, t oidc.Ticket) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO oidc_tickets (code_hash, username, binding_hash, expires_at, provider, purpose, session_id,
		return_to, id_issuer, id_subject, id_email, id_group, id_tenant) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13)`,
		t.CodeHash, t.Username, t.BindingHash, t.ExpiresAt, t.Provider, t.Purpose, t.SessionID, t.ReturnTo, t.IDIssuer, t.IDSubject, t.IDEmail,
		t.IDGroup, t.IDTenant)
	if err != nil {
		return fmt.Errorf("oidc: save sign-in code: %w", err)
	}
	return nil
}

// GetTicket implements oidc.Store.
func (s *Store) GetTicket(ctx context.Context, codeHash string, now time.Time) (*oidc.Ticket, error) {
	var row struct {
		oidc.Ticket
		UsedAt *time.Time `db:"used_at"`
	}
	err := s.db.GetContext(ctx, &row, `SELECT code_hash, username, binding_hash, expires_at, provider, purpose, session_id, return_to,
		id_issuer, id_subject, id_email, id_group, id_tenant, used_at FROM oidc_tickets WHERE code_hash = $1`, codeHash)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, oidc.ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("oidc: sign-in code: %w", err)
	}
	if row.UsedAt != nil || !row.ExpiresAt.After(now) {
		return nil, oidc.ErrExpired
	}
	return &row.Ticket, nil
}

// UseTicket implements oidc.Store.
func (s *Store) UseTicket(ctx context.Context, codeHash string, now time.Time) error {
	res, err := s.db.ExecContext(ctx, "UPDATE oidc_tickets SET used_at = $2 WHERE code_hash = $1 AND used_at IS NULL AND expires_at > $2",
		codeHash, now)
	if err != nil {
		return fmt.Errorf("oidc: use sign-in code: %w", err)
	}
	if n, err := res.RowsAffected(); err != nil || n != 1 {
		return oidc.ErrExpired
	}
	return nil
}

// Resolve implements oidc.Store (rport_oidc_resolve).
func (s *Store) Resolve(ctx context.Context, id oidc.Identity, pin bool) (oidc.Resolution, error) {
	var out struct {
		Login   sql.NullString `db:"login"`
		Outcome string         `db:"outcome"`
	}
	if err := s.db.GetContext(ctx, &out, "SELECT login, outcome FROM rport_oidc_resolve($1, $2, $3, $4, $5, $6)",
		id.Issuer, id.Subject, id.Email, id.Linkable, id.Group, pin); err != nil {
		return oidc.Resolution{}, fmt.Errorf("oidc: resolve identity: %w", err)
	}
	switch out.Outcome {
	case "pinned":
		return oidc.Resolution{Username: out.Login.String, Pinned: true}, nil
	case "linked":
		return oidc.Resolution{Username: out.Login.String, Linked: true}, nil
	case "linkable":
		return oidc.Resolution{Username: out.Login.String}, nil
	case "other_provider":
		return oidc.Resolution{Username: out.Login.String}, oidc.ErrOtherProvider
	case "ambiguous":
		return oidc.Resolution{}, oidc.ErrAmbiguous
	case "mismatch":
		return oidc.Resolution{}, oidc.ErrMismatch
	case "unlinkable":
		return oidc.Resolution{}, oidc.ErrNotLinkable
	}
	return oidc.Resolution{}, oidc.ErrUnknownAccount
}

// Link implements oidc.Store (rport_oidc_link).
func (s *Store) Link(ctx context.Context, username string, id oidc.Identity) error {
	var outcome string
	if err := s.db.GetContext(ctx, &outcome, "SELECT rport_oidc_link($1, $2, $3, $4, $5)", username, id.Issuer, id.Subject, id.Email,
		id.Group); err != nil {
		return fmt.Errorf("oidc: link identity: %w", err)
	}
	switch outcome {
	case "linked", "pinned":
		return nil
	case "mismatch":
		return oidc.ErrMismatch
	}
	return oidc.ErrUnknownAccount
}

// SaveConfirmation implements oidc.Store.
func (s *Store) SaveConfirmation(ctx context.Context, c oidc.Confirmation) error {
	if _, err := s.db.ExecContext(ctx, "DELETE FROM oidc_confirmations WHERE expires_at < now() - interval '1 day'"); err != nil {
		return fmt.Errorf("oidc: %w", err)
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO oidc_confirmations (token_hash, code_hash, binding_hash, provider, issuer, subject, email,
		issuer_group, idp_tenant, return_to, ip, created_at, expires_at) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13)`,
		c.TokenHash, c.CodeHash, c.BindingHash, c.Provider, c.Issuer, c.Subject, c.Email, c.Group, c.TenantID, c.ReturnTo, c.IP, c.CreatedAt,
		c.ExpiresAt)
	if err != nil {
		return fmt.Errorf("oidc: save confirmation: %w", err)
	}
	return nil
}

// CountConfirmations implements oidc.Store.
func (s *Store) CountConfirmations(ctx context.Context, since time.Time, email, issuer, subject, ip string) (oidc.ConfirmationCounts, error) {
	var c oidc.ConfirmationCounts
	err := s.db.GetContext(ctx, &c, `SELECT
			(SELECT count(*) FROM oidc_confirmations WHERE email = $2 AND created_at >= $1) AS email,
			(SELECT count(*) FROM oidc_confirmations WHERE issuer = $3 AND subject = $4 AND created_at >= $1) AS identity,
			(SELECT count(*) FROM oidc_confirmations WHERE ip = $5 AND created_at >= $1) AS ip`, since, email, issuer, subject, ip)
	if err != nil {
		return oidc.ConfirmationCounts{}, fmt.Errorf("oidc: confirmations: %w", err)
	}
	return c, nil
}

// TryConfirmation implements oidc.Store. The row is locked, so concurrent attempts on several nodes count one by one.
func (s *Store) TryConfirmation(ctx context.Context, tokenHash, bindingHash, codeHash string, now time.Time) (*oidc.Confirmation, int, error) {
	var (
		out  *oidc.Confirmation
		left int
	)
	err := inTx(ctx, s.db, func(tx *sqlx.Tx) error {
		c := &oidc.Confirmation{}
		err := tx.GetContext(ctx, c, `SELECT token_hash, code_hash, binding_hash, provider, issuer, subject, email, issuer_group, idp_tenant,
			return_to, ip, attempts, created_at, expires_at, used_at FROM oidc_confirmations WHERE token_hash = $1 FOR UPDATE`, tokenHash)
		if errors.Is(err, sql.ErrNoRows) || err == nil && subtle.ConstantTimeCompare([]byte(c.BindingHash), []byte(bindingHash)) != 1 {
			// another browser: as if there were none, and no attempt counted
			return oidc.ErrNotFound
		}
		if err != nil {
			return fmt.Errorf("oidc: confirmation: %w", err)
		}
		if c.CodeHash == "" {
			return oidc.ErrNotFound
		}
		if c.UsedAt != nil || !c.ExpiresAt.After(now) || c.Attempts >= oidc.ConfirmationAttempts {
			return oidc.ErrExpired
		}
		if subtle.ConstantTimeCompare([]byte(c.CodeHash), []byte(codeHash)) != 1 {
			if _, err := tx.ExecContext(ctx, "UPDATE oidc_confirmations SET attempts = attempts + 1 WHERE token_hash = $1", tokenHash); err != nil {
				return fmt.Errorf("oidc: confirmation: %w", err)
			}
			left = oidc.ConfirmationAttempts - c.Attempts - 1
			return nil
		}
		if _, err := tx.ExecContext(ctx, "UPDATE oidc_confirmations SET used_at = $2 WHERE token_hash = $1", tokenHash, now); err != nil {
			return fmt.Errorf("oidc: confirmation: %w", err)
		}
		out = c
		return nil
	})
	switch {
	case err != nil:
		return nil, 0, err
	case out != nil:
		return out, 0, nil
	case left <= 0:
		return nil, 0, oidc.ErrExpired
	}
	return nil, left, oidc.ErrWrongCode
}

// SetConfirmationEmail implements oidc.Store.
func (s *Store) SetConfirmationEmail(ctx context.Context, tokenHash, bindingHash, email, codeHash string, now time.Time) (*oidc.Confirmation, error) {
	c := &oidc.Confirmation{}
	err := inTx(ctx, s.db, func(tx *sqlx.Tx) error {
		err := tx.GetContext(ctx, c, `SELECT token_hash, code_hash, binding_hash, provider, issuer, subject, email, issuer_group, idp_tenant,
			return_to, ip, attempts, created_at, expires_at, used_at FROM oidc_confirmations WHERE token_hash = $1 AND email = '' AND code_hash = ''
			AND used_at IS NULL AND expires_at > $2 FOR UPDATE`, tokenHash, now)
		if errors.Is(err, sql.ErrNoRows) || err == nil && subtle.ConstantTimeCompare([]byte(c.BindingHash), []byte(bindingHash)) != 1 {
			return oidc.ErrNotFound
		}
		if err != nil {
			return fmt.Errorf("oidc: confirmation: %w", err)
		}
		if _, err := tx.ExecContext(ctx, "UPDATE oidc_confirmations SET email = $2, code_hash = $3 WHERE token_hash = $1", tokenHash, email,
			codeHash); err != nil {
			return fmt.Errorf("oidc: confirmation: %w", err)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	c.Email, c.CodeHash = email, codeHash
	return c, nil
}

// Linked implements oidc.Store.
func (s *Store) Linked(ctx context.Context, usernames []string) (map[string][]string, error) {
	out := map[string][]string{}
	if len(usernames) == 0 {
		return out, nil
	}
	var rows []struct {
		Username string `db:"username"`
		Group    string `db:"issuer_group"`
	}
	if err := s.db.SelectContext(ctx, &rows, `SELECT DISTINCT username, coalesce(nullif(issuer_group, ''), issuer) AS issuer_group
		FROM account_identities WHERE username = ANY($1) ORDER BY username, issuer_group`, usernames); err != nil {
		return nil, fmt.Errorf("oidc: identities: %w", err)
	}
	for _, r := range rows {
		out[r.Username] = append(out[r.Username], r.Group)
	}
	return out, nil
}

// Identities implements oidc.Store.
func (s *Store) Identities(ctx context.Context, username string) ([]oidc.PinnedIdentity, error) {
	out := []oidc.PinnedIdentity{}
	err := s.db.SelectContext(ctx, &out, `SELECT issuer, coalesce(nullif(issuer_group, ''), issuer) AS issuer_group, email, linked_at,
		last_login_at FROM account_identities WHERE username = $1 ORDER BY linked_at, issuer`, username)
	if err != nil {
		return nil, fmt.Errorf("oidc: identities: %w", err)
	}
	return out, nil
}

// Unlink implements oidc.Store: username must be a member of the tenant of ctx.
func (s *Store) Unlink(ctx context.Context, username, group string) error {
	return postgres.InTenant(ctx, s.db, func(tx *sqlx.Tx) error {
		var ok bool
		if err := tx.GetContext(ctx, &ok, "SELECT rport_oidc_unlink_group($1, $2)", username, group); err != nil {
			return fmt.Errorf("oidc: unlink: %w", err)
		}
		if !ok {
			return oidc.ErrNoSuchUser
		}
		return nil
	})
}

// Policy implements oidc.Policies.
func (s *Store) Policy(ctx context.Context, username string) (oidc.Policy, error) {
	var p struct {
		Require bool   `db:"require_oidc"`
		Method  string `db:"sign_in"`
	}
	err := postgres.InTenant(ctx, s.db, func(tx *sqlx.Tx) error {
		tid, err := postgres.TenantOf(ctx)
		if err != nil {
			return err
		}
		return tx.GetContext(ctx, &p, `SELECT t.require_oidc,
				coalesce((SELECT u.sign_in FROM users u WHERE u.tenant_id = t.id AND u.username = $2), 'both') AS sign_in
			FROM tenants t WHERE t.id = $1`, string(tid), username)
	})
	if errors.Is(err, sql.ErrNoRows) {
		return oidc.Policy{}, nil
	}
	if err != nil {
		return oidc.Policy{}, fmt.Errorf("oidc: sign-in policy: %w", err)
	}
	return oidc.Policy{RequireOIDC: p.Require, Method: oidc.Method(p.Method)}, nil
}

// RequireOIDC implements oidc.Policies.
func (s *Store) RequireOIDC(ctx context.Context) (bool, error) {
	tid, err := postgres.TenantOf(ctx)
	if err != nil {
		return false, err
	}
	var require bool
	err = s.db.GetContext(ctx, &require, "SELECT require_oidc FROM tenants WHERE id = $1", string(tid))
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("oidc: sign-in policy: %w", err)
	}
	return require, nil
}

// SetRequireOIDC implements oidc.Policies.
func (s *Store) SetRequireOIDC(ctx context.Context, require bool) error {
	return postgres.InTenant(ctx, s.db, func(tx *sqlx.Tx) error {
		tid, err := postgres.TenantOf(ctx)
		if err != nil {
			return err
		}
		var found bool
		if err := tx.GetContext(ctx, &found, "SELECT rport_set_require_oidc($1, $2)", string(tid), require); err != nil {
			return fmt.Errorf("oidc: set sign-in policy: %w", err)
		}
		if !found {
			return oidc.ErrNoSuchUser
		}
		return nil
	})
}

// SetMethod implements oidc.Policies.
func (s *Store) SetMethod(ctx context.Context, username string, m oidc.Method) error {
	return postgres.InTenant(ctx, s.db, func(tx *sqlx.Tx) error {
		tid, err := postgres.TenantOf(ctx)
		if err != nil {
			return err
		}
		res, err := tx.ExecContext(ctx, "UPDATE users SET sign_in = $3 WHERE tenant_id = $1 AND username = $2", string(tid), username, string(m))
		if err != nil {
			return fmt.Errorf("oidc: set sign-in method: %w", err)
		}
		if n, err := res.RowsAffected(); err != nil || n == 0 {
			return oidc.ErrNoSuchUser
		}
		return nil
	})
}

// Methods implements oidc.Policies.
func (s *Store) Methods(ctx context.Context) (map[string]oidc.Method, error) {
	out := map[string]oidc.Method{}
	err := postgres.InTenant(ctx, s.db, func(tx *sqlx.Tx) error {
		tid, err := postgres.TenantOf(ctx)
		if err != nil {
			return err
		}
		var rows []struct {
			Username string `db:"username"`
			Method   string `db:"sign_in"`
		}
		if err := tx.SelectContext(ctx, &rows, "SELECT username, sign_in FROM users WHERE tenant_id = $1", string(tid)); err != nil {
			return err
		}
		for _, r := range rows {
			out[r.Username] = oidc.Method(r.Method)
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("oidc: sign-in methods: %w", err)
	}
	return out, nil
}

// inTx runs fn in a transaction (no tenant: the tables of pending sign-ins aren't tenant data), committed when fn
// returns nil.
func inTx(ctx context.Context, db *sqlx.DB, fn func(tx *sqlx.Tx) error) (err error) {
	tx, err := db.BeginTxx(ctx, nil)
	if err != nil {
		return fmt.Errorf("oidc: %w", err)
	}
	defer func() {
		if err != nil {
			_ = tx.Rollback()
		}
	}()
	if err = fn(tx); err != nil {
		return err
	}
	if err = tx.Commit(); err != nil {
		return fmt.Errorf("oidc: commit: %w", err)
	}
	return nil
}
