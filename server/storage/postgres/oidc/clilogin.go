package oidc

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jmoiron/sqlx"

	"github.com/pohcee/procy-server/server/oidc"
)

// CLI sign-ins (migration 1950): not tenant data until approved, on the application connection without a tenant.

const cliColumns = `device_code_hash, user_code_hash, client_name, ip, user_agent, created_at, expires_at, poll_interval,
	last_poll_at, approved_by, coalesce(tenant_id, '') AS tenant_id, auth_method, auth_provider, denied, used, approved_session, approver_signed_in_at`

// SaveCLILogin implements oidc.Store. It deletes CLI sign-ins expired for longer than oidc.CLILoginGrace.
func (s *Store) SaveCLILogin(ctx context.Context, l oidc.CLILogin) error {
	if _, err := s.db.ExecContext(ctx, "DELETE FROM cli_logins WHERE expires_at < $1", time.Now().Add(-oidc.CLILoginGrace)); err != nil {
		return fmt.Errorf("oidc: %w", err)
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO cli_logins (device_code_hash, user_code_hash, client_name, ip, user_agent,
			created_at, expires_at, poll_interval) VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`,
		l.DeviceCodeHash, l.UserCodeHash, l.ClientName, l.IP, l.UserAgent, l.CreatedAt, l.ExpiresAt, l.Interval)
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" {
		return oidc.ErrConflict
	}
	if err != nil {
		return fmt.Errorf("oidc: save CLI sign-in: %w", err)
	}
	return nil
}

func cliLogin(ctx context.Context, q sqlx.QueryerContext, where, hash string) (*oidc.CLILogin, error) {
	l := &oidc.CLILogin{}
	err := sqlx.GetContext(ctx, q, l, "SELECT "+cliColumns+" FROM cli_logins WHERE "+where, hash)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, oidc.ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("oidc: CLI sign-in: %w", err)
	}
	return l, nil
}

// CLILoginByUserCode implements oidc.Store.
func (s *Store) CLILoginByUserCode(ctx context.Context, userCodeHash string) (*oidc.CLILogin, error) {
	return cliLogin(ctx, s.db, "user_code_hash = $1", userCodeHash)
}

// DecideCLILogin implements oidc.Store.
func (s *Store) DecideCLILogin(ctx context.Context, userCodeHash string, d oidc.CLIDecision, now time.Time) error {
	res, err := s.db.ExecContext(ctx, `UPDATE cli_logins SET approved_by = $2, tenant_id = NULLIF($3, ''), auth_method = $4, denied = $5,
			approved_session = $7, approver_signed_in_at = $8, auth_provider = $9
		WHERE user_code_hash = $1 AND approved_by = '' AND NOT denied AND expires_at > $6`,
		userCodeHash, d.ApprovedBy, d.TenantID, d.AuthMethod, d.Denied, now, d.SessionID, d.SignedInAt, d.AuthProvider)
	if err != nil {
		return fmt.Errorf("oidc: decide CLI sign-in: %w", err)
	}
	if n, err := res.RowsAffected(); err == nil && n == 1 {
		return nil
	}
	l, err := cliLogin(ctx, s.db, "user_code_hash = $1", userCodeHash)
	if err != nil {
		return err
	}
	if l.Denied || l.ApprovedBy != "" || l.ExpiresAt.After(now) {
		return oidc.ErrDecided
	}
	return oidc.ErrExpired
}

// PollCLILogin implements oidc.Store. Whether a poll comes too soon is decided on the database's clock, so the
// clocks of the nodes don't matter; a poll too soon writes nothing.
func (s *Store) PollCLILogin(ctx context.Context, deviceCodeHash string) (*oidc.CLILogin, bool, error) {
	tx, err := s.db.BeginTxx(ctx, nil)
	if err != nil {
		return nil, false, fmt.Errorf("oidc: poll CLI sign-in: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	var row struct {
		oidc.CLILogin
		TooSoon bool `db:"too_soon"`
	}
	err = tx.GetContext(ctx, &row, "SELECT "+cliColumns+`,
			coalesce(clock_timestamp() - last_poll_at < make_interval(secs => poll_interval * $2::float8), false) AS too_soon
		FROM cli_logins WHERE device_code_hash = $1 FOR UPDATE`, deviceCodeHash, oidc.CLIPollSlack)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, false, oidc.ErrNotFound
	}
	if err != nil {
		return nil, false, fmt.Errorf("oidc: poll CLI sign-in: %w", err)
	}
	if row.TooSoon {
		return &row.CLILogin, true, nil
	}
	if _, err := tx.ExecContext(ctx, "UPDATE cli_logins SET last_poll_at = clock_timestamp() WHERE device_code_hash = $1", deviceCodeHash); err != nil {
		return nil, false, fmt.Errorf("oidc: poll CLI sign-in: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return nil, false, fmt.Errorf("oidc: poll CLI sign-in: %w", err)
	}
	return &row.CLILogin, false, nil
}

// UseCLILogin implements oidc.Store.
func (s *Store) UseCLILogin(ctx context.Context, deviceCodeHash string, now time.Time) error {
	res, err := s.db.ExecContext(ctx, `UPDATE cli_logins SET used = true
		WHERE device_code_hash = $1 AND NOT used AND NOT denied AND approved_by <> '' AND expires_at > $2`, deviceCodeHash, now)
	if err != nil {
		return fmt.Errorf("oidc: use CLI sign-in: %w", err)
	}
	if n, err := res.RowsAffected(); err != nil || n != 1 {
		return oidc.ErrExpired
	}
	return nil
}

// EndSignIns implements oidc.Store.
func (s *Store) EndSignIns(ctx context.Context, username, tenantID string) error {
	if _, err := s.db.ExecContext(ctx, "UPDATE cli_logins SET used = true WHERE approved_by = $1 AND ($2 = '' OR tenant_id = $2) AND NOT used",
		username, tenantID); err != nil {
		return fmt.Errorf("oidc: end CLI sign-ins: %w", err)
	}
	if tenantID != "" {
		return nil
	}
	if _, err := s.db.ExecContext(ctx, "UPDATE oidc_tickets SET used_at = now() WHERE username = $1 AND used_at IS NULL", username); err != nil {
		return fmt.Errorf("oidc: end sign-in codes: %w", err)
	}
	return nil
}
