package oidc

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
)

const sqliteCLIColumns = `device_code_hash, user_code_hash, client_name, ip, user_agent, created_at, expires_at, poll_interval,
	last_poll_at, approved_by, tenant_id, auth_method, auth_provider, denied, used, approved_session, approver_signed_in_at`

// SaveCLILogin implements Store.
func (s *SQLiteStore) SaveCLILogin(ctx context.Context, l CLILogin) error {
	s.cliMu.Lock()
	defer s.cliMu.Unlock()
	if _, err := s.db.ExecContext(ctx, "DELETE FROM cli_logins WHERE expires_at < ?", time.Now().UTC().Add(-CLILoginGrace)); err != nil {
		return fmt.Errorf("oidc: %w", err)
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO cli_logins (device_code_hash, user_code_hash, client_name, ip, user_agent,
			created_at, expires_at, poll_interval) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		l.DeviceCodeHash, l.UserCodeHash, l.ClientName, l.IP, l.UserAgent, l.CreatedAt.UTC(), l.ExpiresAt.UTC(), l.Interval)
	if err != nil && strings.Contains(err.Error(), "UNIQUE constraint failed") {
		return ErrConflict
	}
	if err != nil {
		return fmt.Errorf("oidc: save CLI sign-in: %w", err)
	}
	return nil
}

func (s *SQLiteStore) cliLogin(ctx context.Context, column, hash string) (*CLILogin, error) {
	l := &CLILogin{}
	err := s.db.GetContext(ctx, l, "SELECT "+sqliteCLIColumns+" FROM cli_logins WHERE "+column+" = ?", hash)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("oidc: CLI sign-in: %w", err)
	}
	return l, nil
}

// CLILoginByUserCode implements Store.
func (s *SQLiteStore) CLILoginByUserCode(ctx context.Context, userCodeHash string) (*CLILogin, error) {
	return s.cliLogin(ctx, "user_code_hash", userCodeHash)
}

// DecideCLILogin implements Store.
func (s *SQLiteStore) DecideCLILogin(ctx context.Context, userCodeHash string, d CLIDecision, now time.Time) error {
	s.cliMu.Lock()
	defer s.cliMu.Unlock()
	res, err := s.db.ExecContext(ctx, `UPDATE cli_logins SET approved_by = ?, tenant_id = ?, auth_method = ?, denied = ?, approved_session = ?,
			approver_signed_in_at = ?, auth_provider = ?
		WHERE user_code_hash = ? AND approved_by = '' AND NOT denied AND expires_at > ?`,
		d.ApprovedBy, d.TenantID, d.AuthMethod, d.Denied, d.SessionID, d.SignedInAt, d.AuthProvider, userCodeHash, now.UTC())
	if err != nil {
		return fmt.Errorf("oidc: decide CLI sign-in: %w", err)
	}
	if n, err := res.RowsAffected(); err == nil && n == 1 {
		return nil
	}
	l, err := s.cliLogin(ctx, "user_code_hash", userCodeHash)
	if err != nil {
		return err
	}
	return undecidable(l, now)
}

// undecidable says why the CLI sign-in l can't be approved or denied at now.
func undecidable(l *CLILogin, now time.Time) error {
	if l.Denied || l.ApprovedBy != "" {
		return ErrDecided
	}
	if !l.ExpiresAt.After(now) {
		return ErrExpired
	}
	return ErrDecided
}

// PollCLILogin implements Store. A standalone server is one process: its clock is the store's.
func (s *SQLiteStore) PollCLILogin(ctx context.Context, deviceCodeHash string) (*CLILogin, bool, error) {
	s.cliMu.Lock()
	defer s.cliMu.Unlock()
	l, err := s.cliLogin(ctx, "device_code_hash", deviceCodeHash)
	if err != nil {
		return nil, false, err
	}
	now := time.Now().UTC()
	if l.PollTooSoon(now) {
		return l, true, nil
	}
	if _, err := s.db.ExecContext(ctx, "UPDATE cli_logins SET last_poll_at = ? WHERE device_code_hash = ?", now, deviceCodeHash); err != nil {
		return nil, false, fmt.Errorf("oidc: poll CLI sign-in: %w", err)
	}
	return l, false, nil
}

// UseCLILogin implements Store.
func (s *SQLiteStore) UseCLILogin(ctx context.Context, deviceCodeHash string, now time.Time) error {
	s.cliMu.Lock()
	defer s.cliMu.Unlock()
	res, err := s.db.ExecContext(ctx, `UPDATE cli_logins SET used = true
		WHERE device_code_hash = ? AND NOT used AND NOT denied AND approved_by <> '' AND expires_at > ?`, deviceCodeHash, now.UTC())
	if err != nil {
		return fmt.Errorf("oidc: use CLI sign-in: %w", err)
	}
	if n, err := res.RowsAffected(); err != nil || n != 1 {
		return ErrExpired
	}
	return nil
}

// EndSignIns implements Store.
func (s *SQLiteStore) EndSignIns(ctx context.Context, username, tenantID string) error {
	s.cliMu.Lock()
	defer s.cliMu.Unlock()
	if _, err := s.db.ExecContext(ctx, "UPDATE cli_logins SET used = true WHERE approved_by = ? AND (? = '' OR tenant_id = ?) AND NOT used",
		username, tenantID, tenantID); err != nil {
		return fmt.Errorf("oidc: end CLI sign-ins: %w", err)
	}
	if tenantID != "" {
		return nil
	}
	if _, err := s.db.ExecContext(ctx, "UPDATE oidc_tickets SET used_at = ? WHERE username = ? AND used_at IS NULL", time.Now().UTC(), username); err != nil {
		return fmt.Errorf("oidc: end sign-in codes: %w", err)
	}
	return nil
}
