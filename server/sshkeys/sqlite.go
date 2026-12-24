package sshkeys

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/jmoiron/sqlx"

	"github.com/pohcee/procy-server/db/sqlite"
	"github.com/pohcee/procy-server/share/logger"
	"github.com/pohcee/procy-server/share/tenant"
)

// SQLiteStore is the Store in the clients database. It doesn't know the users: the caller deletes and renames with
// them.
type SQLiteStore struct {
	db  *sqlx.DB
	log *logger.Logger
}

var _ Store = (*SQLiteStore)(nil)

// NewSQLiteStore returns a store on an opened, migrated clients database.
func NewSQLiteStore(db *sqlx.DB, l *logger.Logger) *SQLiteStore {
	return &SQLiteStore{db: db, log: l}
}

func tenantOf(ctx context.Context) (tenant.ID, error) {
	id, err := tenant.FromContext(ctx)
	if err != nil {
		return "", fmt.Errorf("ssh keys: %w", err)
	}
	return id, nil
}

// Columns are the columns of a Key in the table user_ssh_keys.
const Columns = "id, name, login, public_key, fingerprint, has_passphrase, is_default, created_at, updated_at, last_used_at, choice, cli"

// Row is a record with the rest of its primary key, for named parameters.
type Row struct {
	TenantID tenant.ID `db:"tenant_id"`
	Username string    `db:"username"`
	Record
}

func (s *SQLiteStore) List(ctx context.Context, username string) ([]Key, error) {
	tid, err := tenantOf(ctx)
	if err != nil {
		return nil, err
	}
	res := []Key{}
	err = s.db.SelectContext(ctx, &res, "SELECT "+Columns+` FROM user_ssh_keys
		WHERE tenant_id = ? AND username = ? ORDER BY is_default DESC, id`, tid, username)
	return res, err
}

func (s *SQLiteStore) Get(ctx context.Context, username string, id int64) (*Record, error) {
	tid, err := tenantOf(ctx)
	if err != nil {
		return nil, err
	}
	r := &Record{}
	err = s.db.GetContext(ctx, r, "SELECT "+Columns+`, secret FROM user_ssh_keys
		WHERE tenant_id = ? AND username = ? AND id = ?`, tid, username, id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return r, nil
}

func (s *SQLiteStore) Insert(ctx context.Context, username string, r *Record) error {
	tid, err := tenantOf(ctx)
	if err != nil {
		return err
	}
	q := fmt.Sprintf(`INSERT INTO user_ssh_keys (tenant_id, username, name, login, public_key, fingerprint, has_passphrase,
			is_default, secret, created_at, updated_at, last_used_at, choice, cli)
		SELECT :tenant_id, :username, :name, :login, :public_key, :fingerprint, :has_passphrase, FALSE, :secret,
			:created_at, :updated_at, :last_used_at, :choice, :cli
		WHERE (SELECT count(*) FROM user_ssh_keys WHERE tenant_id = :tenant_id AND username = :username) < %d
			AND NOT EXISTS (SELECT 1 FROM user_ssh_keys
				WHERE tenant_id = :tenant_id AND username = :username AND fingerprint = :fingerprint)`, MaxPerUser)
	out := *r
	err = sqlite.InTx(ctx, s.db, "insert ssh key", s.log, func(tx *sqlx.Tx) error {
		out = *r
		res, err := tx.NamedExecContext(ctx, q, Row{TenantID: tid, Username: username, Record: *r})
		if err != nil {
			return err
		}
		n, err := res.RowsAffected()
		if err != nil {
			return err
		}
		if n == 0 {
			var exists bool
			if err := tx.GetContext(ctx, &exists, `SELECT EXISTS (SELECT 1 FROM user_ssh_keys
				WHERE tenant_id = ? AND username = ? AND fingerprint = ?)`, tid, username, r.Fingerprint); err != nil {
				return err
			}
			if exists {
				return ErrExists
			}
			return ErrTooMany
		}
		if out.ID, err = res.LastInsertId(); err != nil {
			return err
		}
		if r.Default {
			err = sqliteMoveDefault(ctx, tx, tid, username, out.ID)
		} else {
			err = sqliteFillDefault(ctx, tx, tid, username)
		}
		if err != nil {
			return err
		}
		return tx.GetContext(ctx, &out.Default, "SELECT is_default FROM user_ssh_keys WHERE id = ?", out.ID)
	})
	if err != nil {
		return err
	}
	*r = out
	return nil
}

// sqliteMoveDefault makes key id the default of the user.
func sqliteMoveDefault(ctx context.Context, tx *sqlx.Tx, tid tenant.ID, username string, id int64) error {
	for _, q := range []string{
		"UPDATE user_ssh_keys SET is_default = FALSE WHERE tenant_id = ?1 AND username = ?2 AND is_default AND id <> ?3",
		"UPDATE user_ssh_keys SET is_default = TRUE WHERE tenant_id = ?1 AND username = ?2 AND id = ?3",
	} {
		if _, err := tx.ExecContext(ctx, q, tid, username, id); err != nil {
			return err
		}
	}
	return nil
}

// sqliteFillDefault makes the oldest key the default if none is.
func sqliteFillDefault(ctx context.Context, tx *sqlx.Tx, tid tenant.ID, username string) error {
	_, err := tx.ExecContext(ctx, `UPDATE user_ssh_keys SET is_default = TRUE WHERE id = (
			SELECT min(id) FROM user_ssh_keys WHERE tenant_id = ? AND username = ? HAVING max(is_default) = 0)`, tid, username)
	return err
}

func (s *SQLiteStore) Update(ctx context.Context, username string, k *Key) (found bool, _ error) {
	tid, err := tenantOf(ctx)
	if err != nil {
		return false, err
	}
	err = sqlite.InTx(ctx, s.db, "update ssh key", s.log, func(tx *sqlx.Tx) error {
		n, err := affected(tx.ExecContext(ctx, `UPDATE user_ssh_keys SET name = ?, login = ?, cli = ?, updated_at = ?
			WHERE tenant_id = ? AND username = ? AND id = ?`, k.Name, k.Login, k.CLI, k.UpdatedAt, tid, username, k.ID))
		if err != nil {
			return err
		}
		if found = n > 0; found && k.Default {
			return sqliteMoveDefault(ctx, tx, tid, username, k.ID)
		}
		return nil
	})
	return found && err == nil, err
}

func affected(res sql.Result, err error) (int64, error) {
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

func (s *SQLiteStore) Delete(ctx context.Context, username string, id int64) (found bool, _ error) {
	tid, err := tenantOf(ctx)
	if err != nil {
		return false, err
	}
	err = sqlite.InTx(ctx, s.db, "delete ssh key", s.log, func(tx *sqlx.Tx) error {
		n, err := affected(tx.ExecContext(ctx, "DELETE FROM user_ssh_keys WHERE tenant_id = ? AND username = ? AND id = ?", tid, username, id))
		if err != nil {
			return err
		}
		found = n > 0
		return sqliteFillDefault(ctx, tx, tid, username)
	})
	return found && err == nil, err
}

func (s *SQLiteStore) DeleteAll(ctx context.Context, username string) ([]Key, error) {
	return s.deleteAll(ctx, username, sqliteForget, "true")
}

func (s *SQLiteStore) DeleteUnlocked(ctx context.Context, username, choice string) ([]Key, error) {
	return s.deleteAll(ctx, username, sqliteFillDefault, "NOT has_passphrase AND (? = '' OR choice <> ?)", choice, choice)
}

// deleteAll deletes the keys of a user that match where, and runs then.
func (s *SQLiteStore) deleteAll(ctx context.Context, username string, then func(context.Context, *sqlx.Tx, tenant.ID, string) error, where string, args ...any) ([]Key, error) {
	tid, err := tenantOf(ctx)
	if err != nil {
		return nil, err
	}
	var gone []Key
	err = sqlite.InTx(ctx, s.db, "delete ssh keys", s.log, func(tx *sqlx.Tx) error {
		gone = []Key{}
		if err := tx.SelectContext(ctx, &gone, `DELETE FROM user_ssh_keys WHERE tenant_id = ? AND username = ?
			AND (`+where+") RETURNING "+Columns, append([]any{tid, username}, args...)...); err != nil {
			return err
		}
		return then(ctx, tx, tid, username)
	})
	return gone, err
}

// sqliteForget deletes what is stored of a user besides the keys.
func sqliteForget(ctx context.Context, tx *sqlx.Tx, tid tenant.ID, username string) error {
	for _, table := range []string{"user_ssh_logins", "user_foreign_passwords"} {
		if _, err := tx.ExecContext(ctx, "DELETE FROM "+table+" WHERE tenant_id = ? AND username = ?", tid, username); err != nil {
			return err
		}
	}
	return nil
}

func (s *SQLiteStore) Touch(ctx context.Context, username string, id int64, at time.Time) (bool, error) {
	tid, err := tenantOf(ctx)
	if err != nil {
		return false, err
	}
	n, err := sqlite.WithRetryWhenBusy(func() (int64, error) {
		return affected(s.db.ExecContext(ctx, "UPDATE user_ssh_keys SET last_used_at = ? WHERE tenant_id = ? AND username = ? AND id = ?", at, tid, username, id))
	}, "touch ssh key", s.log)
	return n > 0, err
}

func (s *SQLiteStore) Rename(ctx context.Context, from, to string) error {
	tid, err := tenantOf(ctx)
	if err != nil || from == to {
		return err
	}
	return sqlite.InTx(ctx, s.db, "rename the user of ssh keys", s.log, func(tx *sqlx.Tx) error {
		if _, err := tx.ExecContext(ctx, "DELETE FROM user_ssh_keys WHERE tenant_id = ? AND username = ?", tid, to); err != nil {
			return err
		}
		if err := sqliteForget(ctx, tx, tid, to); err != nil {
			return err
		}
		for _, table := range []string{"user_ssh_keys", "user_ssh_logins", "user_foreign_passwords"} {
			if _, err := tx.ExecContext(ctx, "UPDATE "+table+" SET username = ? WHERE tenant_id = ? AND username = ?", to, tid, from); err != nil {
				return err
			}
		}
		return nil
	})
}

func (s *SQLiteStore) getString(ctx context.Context, q string, args ...any) (string, error) {
	var v string
	err := s.db.GetContext(ctx, &v, q, args...)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return v, err
}

func (s *SQLiteStore) exec(ctx context.Context, label, q string, args ...any) error {
	_, err := sqlite.WithRetryWhenBusy(func() (sql.Result, error) { return s.db.ExecContext(ctx, q, args...) }, label, s.log)
	return err
}

func (s *SQLiteStore) LastLogin(ctx context.Context, username string, t Target) (string, error) {
	tid, err := tenantOf(ctx)
	if err != nil {
		return "", err
	}
	return s.getString(ctx, "SELECT login FROM user_ssh_logins WHERE tenant_id = ? AND username = ? AND client_id = ? AND host = ? AND port = ?",
		tid, username, t.ClientID, t.Host, t.Port)
}

func (s *SQLiteStore) SetLastLogin(ctx context.Context, username string, t Target, login string) error {
	tid, err := tenantOf(ctx)
	if err != nil {
		return err
	}
	// selecting from clients stores nothing for a device that doesn't exist
	return s.exec(ctx, "save ssh login", `INSERT INTO user_ssh_logins (tenant_id, username, client_id, host, port, login)
		SELECT tenant_id, ?, id, ?, ?, ? FROM clients WHERE tenant_id = ? AND id = ?
		ON CONFLICT (tenant_id, username, client_id, host, port) DO UPDATE SET login = excluded.login`,
		username, t.Host, t.Port, login, tid, t.ClientID)
}

func (s *SQLiteStore) ForeignPassword(ctx context.Context, username string) (string, error) {
	tid, err := tenantOf(ctx)
	if err != nil {
		return "", err
	}
	return s.getString(ctx, "SELECT mark FROM user_foreign_passwords WHERE tenant_id = ? AND username = ?", tid, username)
}

func (s *SQLiteStore) SetForeignPassword(ctx context.Context, username, mark string) error {
	tid, err := tenantOf(ctx)
	if err != nil {
		return err
	}
	return s.exec(ctx, "save password mark", `INSERT INTO user_foreign_passwords (tenant_id, username, mark) VALUES (?, ?, ?)
		ON CONFLICT (tenant_id, username) DO UPDATE SET mark = excluded.mark`, tid, username, mark)
}

func (s *SQLiteStore) SwapForeignPassword(ctx context.Context, username, was, mark string) (bool, error) {
	tid, err := tenantOf(ctx)
	if err != nil {
		return false, err
	}
	n, err := sqlite.WithRetryWhenBusy(func() (int64, error) {
		if was == "" {
			return affected(s.db.ExecContext(ctx, `INSERT INTO user_foreign_passwords (tenant_id, username, mark) VALUES (?, ?, ?)
				ON CONFLICT (tenant_id, username) DO UPDATE SET mark = excluded.mark WHERE mark = ''`, tid, username, mark))
		}
		return affected(s.db.ExecContext(ctx, "UPDATE user_foreign_passwords SET mark = ? WHERE tenant_id = ? AND username = ? AND mark = ?",
			mark, tid, username, was))
	}, "swap password mark", s.log)
	return n > 0, err
}
