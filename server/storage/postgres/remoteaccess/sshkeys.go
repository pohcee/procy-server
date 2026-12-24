package remoteaccess

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jmoiron/sqlx"

	"github.com/pohcee/procy-server/server/sshkeys"
	"github.com/pohcee/procy-server/share/tenant"

	"github.com/pohcee/procy-server/server/storage/postgres"
)

// SSHKeys is a sshkeys.Store on the tables user_ssh_keys and user_ssh_logins, whose rows are deleted and renamed with
// their user, and on accounts.
type SSHKeys struct{ db *sqlx.DB }

var _ sshkeys.Store = (*SSHKeys)(nil)

// NewSSHKeys returns a store on db (migrated).
func NewSSHKeys(db *sqlx.DB) *SSHKeys { return &SSHKeys{db: db} }

// lockUser locks the membership of a user until tx ends, which serializes the writes of the user's keys, and reports
// whether it exists.
func lockUser(ctx context.Context, tx *sqlx.Tx, tid tenant.ID, username string) (bool, error) {
	var one int
	err := tx.GetContext(ctx, &one, "SELECT 1 FROM users WHERE tenant_id = $1 AND username = $2 FOR NO KEY UPDATE", string(tid), username)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	return err == nil, err
}

func affected(res sql.Result, err error) (int64, error) {
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

func (s *SSHKeys) List(ctx context.Context, username string) ([]sshkeys.Key, error) {
	tid, err := postgres.TenantOf(ctx)
	if err != nil {
		return nil, err
	}
	res := []sshkeys.Key{}
	err = postgres.InTenantID(ctx, s.db, tid, func(tx *sqlx.Tx) error {
		return tx.SelectContext(ctx, &res, "SELECT "+sshkeys.Columns+` FROM user_ssh_keys
			WHERE tenant_id = $1 AND username = $2 ORDER BY is_default DESC, id`, string(tid), username)
	})
	return res, err
}

func (s *SSHKeys) Get(ctx context.Context, username string, id int64) (*sshkeys.Record, error) {
	tid, err := postgres.TenantOf(ctx)
	if err != nil {
		return nil, err
	}
	r := &sshkeys.Record{}
	err = postgres.InTenantID(ctx, s.db, tid, func(tx *sqlx.Tx) error {
		return tx.GetContext(ctx, r, "SELECT "+sshkeys.Columns+`, secret FROM user_ssh_keys
			WHERE tenant_id = $1 AND username = $2 AND id = $3`, string(tid), username, id)
	})
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return r, nil
}

func (s *SSHKeys) Insert(ctx context.Context, username string, r *sshkeys.Record) error {
	tid, err := postgres.TenantOf(ctx)
	if err != nil {
		return err
	}
	out := *r
	err = postgres.InTenantID(ctx, s.db, tid, func(tx *sqlx.Tx) error {
		ok, err := lockUser(ctx, tx, tid, username)
		if err != nil {
			return err
		}
		if !ok {
			return sshkeys.ErrUserNotFound
		}
		// the lock is held: what is read now stays until the commit
		var have []string
		if err := tx.SelectContext(ctx, &have, "SELECT fingerprint FROM user_ssh_keys WHERE tenant_id = $1 AND username = $2",
			string(tid), username); err != nil {
			return err
		}
		for _, f := range have {
			if f == r.Fingerprint {
				return sshkeys.ErrExists
			}
		}
		if len(have) >= sshkeys.MaxPerUser {
			return sshkeys.ErrTooMany
		}
		out.Default = r.Default || len(have) == 0
		if out.Default {
			if err := clearDefaultKey(ctx, tx, tid, username); err != nil {
				return err
			}
		}
		rows, err := sqlx.NamedQueryContext(ctx, tx, `INSERT INTO user_ssh_keys (tenant_id, username, name, login, public_key,
				fingerprint, has_passphrase, is_default, secret, created_at, updated_at, last_used_at, choice, cli)
			VALUES (:tenant_id, :username, :name, :login, :public_key, :fingerprint, :has_passphrase, :is_default, :secret,
				:created_at, :updated_at, :last_used_at, :choice, :cli)
			RETURNING id`, sshkeys.Row{TenantID: tid, Username: username, Record: out})
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			if err := rows.Scan(&out.ID); err != nil {
				return err
			}
		}
		return rows.Err()
	})
	if err != nil {
		return err
	}
	*r = out
	return nil
}

func clearDefaultKey(ctx context.Context, tx *sqlx.Tx, tid tenant.ID, username string) error {
	_, err := tx.ExecContext(ctx, "UPDATE user_ssh_keys SET is_default = false WHERE tenant_id = $1 AND username = $2 AND is_default",
		string(tid), username)
	return err
}

// fillDefaultKey makes the oldest key the default if none is.
func fillDefaultKey(ctx context.Context, tx *sqlx.Tx, tid tenant.ID, username string) error {
	_, err := tx.ExecContext(ctx, `UPDATE user_ssh_keys SET is_default = true WHERE tenant_id = $1 AND id = (
			SELECT min(id) FROM user_ssh_keys WHERE tenant_id = $1 AND username = $2 HAVING NOT bool_or(is_default))`,
		string(tid), username)
	return err
}

func (s *SSHKeys) Update(ctx context.Context, username string, k *sshkeys.Key) (bool, error) {
	tid, err := postgres.TenantOf(ctx)
	if err != nil {
		return false, err
	}
	found := false
	err = postgres.InTenantID(ctx, s.db, tid, func(tx *sqlx.Tx) error {
		ok, err := lockUser(ctx, tx, tid, username)
		if err != nil || !ok {
			return err
		}
		n, err := affected(tx.ExecContext(ctx, `UPDATE user_ssh_keys SET name = $1, login = $2, updated_at = $3, cli = $7
			WHERE tenant_id = $4 AND username = $5 AND id = $6`, k.Name, k.Login, k.UpdatedAt, string(tid), username, k.ID, k.CLI))
		if err != nil {
			return err
		}
		if found = n > 0; !found || !k.Default {
			return nil
		}
		if err := clearDefaultKey(ctx, tx, tid, username); err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, "UPDATE user_ssh_keys SET is_default = true WHERE tenant_id = $1 AND username = $2 AND id = $3",
			string(tid), username, k.ID)
		return err
	})
	return found && err == nil, err
}

func (s *SSHKeys) Delete(ctx context.Context, username string, id int64) (bool, error) {
	tid, err := postgres.TenantOf(ctx)
	if err != nil {
		return false, err
	}
	found := false
	err = postgres.InTenantID(ctx, s.db, tid, func(tx *sqlx.Tx) error {
		ok, err := lockUser(ctx, tx, tid, username)
		if err != nil || !ok {
			return err
		}
		n, err := affected(tx.ExecContext(ctx, "DELETE FROM user_ssh_keys WHERE tenant_id = $1 AND username = $2 AND id = $3",
			string(tid), username, id))
		if err != nil {
			return err
		}
		found = n > 0
		return fillDefaultKey(ctx, tx, tid, username)
	})
	return found && err == nil, err
}

// DeleteAll implements sshkeys.Store. The mark of the password stays: it belongs to the account, which may be a member of
// other organizations.
func (s *SSHKeys) DeleteAll(ctx context.Context, username string) ([]sshkeys.Key, error) {
	return s.deleteAll(ctx, username, func(ctx context.Context, tx *sqlx.Tx, tid tenant.ID, username string) error {
		_, err := tx.ExecContext(ctx, "DELETE FROM user_ssh_logins WHERE tenant_id = $1 AND username = $2", string(tid), username)
		return err
	}, "true")
}

func (s *SSHKeys) DeleteUnlocked(ctx context.Context, username, choice string) ([]sshkeys.Key, error) {
	return s.deleteAll(ctx, username, fillDefaultKey, "NOT has_passphrase AND ($3::text = '' OR choice <> $3::text)", choice)
}

// deleteAll deletes the keys of a user that match where, and runs then.
func (s *SSHKeys) deleteAll(ctx context.Context, username string, then func(context.Context, *sqlx.Tx, tenant.ID, string) error, where string, args ...any) ([]sshkeys.Key, error) {
	tid, err := postgres.TenantOf(ctx)
	if err != nil {
		return nil, err
	}
	gone := []sshkeys.Key{}
	err = postgres.InTenantID(ctx, s.db, tid, func(tx *sqlx.Tx) error {
		ok, err := lockUser(ctx, tx, tid, username)
		if err != nil || !ok {
			return err
		}
		if err := tx.SelectContext(ctx, &gone, `DELETE FROM user_ssh_keys WHERE tenant_id = $1 AND username = $2
			AND (`+where+") RETURNING "+sshkeys.Columns, append([]any{string(tid), username}, args...)...); err != nil {
			return err
		}
		return then(ctx, tx, tid, username)
	})
	return gone, err
}

func (s *SSHKeys) Touch(ctx context.Context, username string, id int64, at time.Time) (bool, error) {
	tid, err := postgres.TenantOf(ctx)
	if err != nil {
		return false, err
	}
	var n int64
	err = postgres.InTenantID(ctx, s.db, tid, func(tx *sqlx.Tx) error {
		n, err = affected(tx.ExecContext(ctx, "UPDATE user_ssh_keys SET last_used_at = $1 WHERE tenant_id = $2 AND username = $3 AND id = $4",
			at, string(tid), username, id))
		return err
	})
	return n > 0 && err == nil, err
}

// Rename implements sshkeys.Store: the foreign keys have renamed the rows already.
func (s *SSHKeys) Rename(ctx context.Context, _, _ string) error {
	_, err := postgres.TenantOf(ctx)
	return err
}

func (s *SSHKeys) getString(ctx context.Context, tid tenant.ID, q string, args ...any) (string, error) {
	var v string
	err := postgres.InTenantID(ctx, s.db, tid, func(tx *sqlx.Tx) error { return tx.GetContext(ctx, &v, q, args...) })
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return v, err
}

func (s *SSHKeys) LastLogin(ctx context.Context, username string, t sshkeys.Target) (string, error) {
	tid, err := postgres.TenantOf(ctx)
	if err != nil {
		return "", err
	}
	return s.getString(ctx, tid, `SELECT login FROM user_ssh_logins
		WHERE tenant_id = $1 AND username = $2 AND client_id = $3 AND host = $4 AND port = $5`,
		string(tid), username, t.ClientID, t.Host, t.Port)
}

func (s *SSHKeys) SetLastLogin(ctx context.Context, username string, t sshkeys.Target, login string) error {
	tid, err := postgres.TenantOf(ctx)
	if err != nil {
		return err
	}
	err = postgres.InTenantID(ctx, s.db, tid, func(tx *sqlx.Tx) error {
		ok, err := postgres.LockClient(ctx, tx, tid, t.ClientID)
		if err != nil || !ok {
			return err
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO user_ssh_logins (tenant_id, username, client_id, host, port, login)
			VALUES ($1, $2, $3, $4, $5, $6)
			ON CONFLICT (tenant_id, username, client_id, host, port) DO UPDATE SET login = excluded.login`,
			string(tid), username, t.ClientID, t.Host, t.Port, login)
		return err
	})
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23503" { // foreign_key_violation: the user is gone
		return nil
	}
	return err
}

func (s *SSHKeys) ForeignPassword(ctx context.Context, username string) (string, error) {
	tid, err := postgres.TenantOf(ctx)
	if err != nil {
		return "", err
	}
	return s.getString(ctx, tid, "SELECT foreign_password FROM accounts WHERE username = $1", username)
}

func (s *SSHKeys) SetForeignPassword(ctx context.Context, username, mark string) error {
	_, err := s.markPassword(ctx, username, mark, func(string) bool { return true })
	return err
}

func (s *SSHKeys) SwapForeignPassword(ctx context.Context, username, was, mark string) (bool, error) {
	return s.markPassword(ctx, username, mark, func(now string) bool { return now == was })
}

// markPassword stores mark if may allows it for what is stored now, and reports whether it did. A login that isn't a
// member keeps what it has.
func (s *SSHKeys) markPassword(ctx context.Context, username, mark string, may func(now string) bool) (done bool, err error) {
	tid, err := postgres.TenantOf(ctx)
	if err != nil {
		return false, err
	}
	err = postgres.InTenantID(ctx, s.db, tid, func(tx *sqlx.Tx) error {
		// One at a time: the application may not lock the row of accounts. What is read after that stays until the commit.
		if _, err := tx.ExecContext(ctx, "SELECT pg_advisory_xact_lock(hashtextextended('foreign_password ' || $1::text, 0))", username); err != nil {
			return err
		}
		var now string
		if err := tx.GetContext(ctx, &now, "SELECT foreign_password FROM accounts WHERE username = $1", username); err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		if done = may(now); !done {
			return nil
		}
		_, err := tx.ExecContext(ctx, "SELECT rport_set_foreign_password($1, $2)", username, mark)
		return err
	})
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "42501" { // insufficient_privilege: granted before migration 1980
		err = fmt.Errorf("%w (give the application role the new privileges: run \"rportd migrate --grant-to ROLE\" as the schema owner)", err)
	}
	return done && err == nil, err
}
