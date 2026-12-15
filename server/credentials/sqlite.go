package credentials

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/jmoiron/sqlx"

	"github.com/pohcee/procy-server/db/sqlite"
	"github.com/pohcee/procy-server/share/logger"
	"github.com/pohcee/procy-server/share/tenant"
)

// SQLiteStore is the Store in the clients database, whose trigger deletes the credentials of a deleted client.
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
		return "", fmt.Errorf("credentials: %w", err)
	}
	return id, nil
}

const sqliteColumns = `id, client_id, type, username, domain, label, secret_kind, has_passphrase, fingerprint, is_default,
	required_group, settings, secret, created_at, created_by, updated_at, updated_by`

// tenantRecord adds the tenant to the named parameters of a Record.
type tenantRecord struct {
	TenantID tenant.ID `db:"tenant_id"`
	Record
}

func (s *SQLiteStore) List(ctx context.Context, clientID string) ([]Record, error) {
	tid, err := tenantOf(ctx)
	if err != nil {
		return nil, err
	}
	res := []Record{}
	err = s.db.SelectContext(ctx, &res, "SELECT "+sqliteColumns+` FROM client_credentials
		WHERE tenant_id = ? AND client_id = ? ORDER BY is_default DESC, id`, tid, clientID)
	return res, err
}

func (s *SQLiteStore) Get(ctx context.Context, clientID string, id int64) (*Record, error) {
	tid, err := tenantOf(ctx)
	if err != nil {
		return nil, err
	}
	r := &Record{}
	err = s.db.GetContext(ctx, r, "SELECT "+sqliteColumns+` FROM client_credentials
		WHERE tenant_id = ? AND client_id = ? AND id = ?`, tid, clientID, id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return r, nil
}

func (s *SQLiteStore) Insert(ctx context.Context, r *Record) error {
	_, err := s.insert(ctx, r, false)
	return err
}

func (s *SQLiteStore) InsertFirst(ctx context.Context, r *Record) (bool, error) {
	return s.insert(ctx, r, true)
}

func (s *SQLiteStore) insert(ctx context.Context, r *Record, onlyFirst bool) (stored bool, _ error) {
	tid, err := tenantOf(ctx)
	if err != nil {
		return false, err
	}
	// selecting from clients stores nothing for a device that doesn't exist
	q := `INSERT INTO client_credentials (tenant_id, client_id, type, username, domain, label, secret_kind, has_passphrase,
			fingerprint, is_default, required_group, settings, secret, created_at, created_by, updated_at, updated_by)
		SELECT :tenant_id, :client_id, :type, :username, :domain, :label, :secret_kind, :has_passphrase,
			:fingerprint, FALSE, :required_group, :settings, :secret, :created_at, :created_by, :updated_at, :updated_by
		FROM clients WHERE tenant_id = :tenant_id AND id = :client_id`
	if onlyFirst {
		q += ` AND NOT EXISTS (SELECT 1 FROM client_credentials
			WHERE tenant_id = :tenant_id AND client_id = :client_id AND type = :type)`
	}
	out := *r
	err = sqlite.InTx(ctx, s.db, "insert credential", s.log, func(tx *sqlx.Tx) error {
		out, stored = *r, false
		res, err := tx.NamedExecContext(ctx, q, tenantRecord{TenantID: tid, Record: *r})
		if err != nil {
			return err
		}
		n, err := res.RowsAffected()
		if err != nil {
			return err
		}
		if n == 0 {
			var exists bool
			if err := tx.GetContext(ctx, &exists, "SELECT EXISTS (SELECT 1 FROM clients WHERE tenant_id = ? AND id = ?)", tid, r.ClientID); err != nil {
				return err
			}
			if !exists {
				return ErrClientNotFound
			}
			return nil
		}
		stored = true
		if out.ID, err = res.LastInsertId(); err != nil {
			return err
		}
		if r.Default {
			if err := sqliteMoveDefault(ctx, tx, tid, r.ClientID, out.ID); err != nil {
				return err
			}
		} else if err := sqliteFillDefaults(ctx, tx, tid, r.ClientID); err != nil {
			return err
		}
		return tx.GetContext(ctx, &out.Default, "SELECT is_default FROM client_credentials WHERE id = ?", out.ID)
	})
	if err != nil {
		return false, err
	}
	if stored {
		*r = out
	}
	return stored, nil
}

// sqliteMoveDefault makes credential id the default of its type.
func sqliteMoveDefault(ctx context.Context, tx *sqlx.Tx, tid tenant.ID, clientID string, id int64) error {
	for _, q := range []string{
		`UPDATE client_credentials SET is_default = FALSE WHERE tenant_id = ?1 AND client_id = ?2 AND is_default AND id <> ?3
			AND type = (SELECT type FROM client_credentials WHERE id = ?3)`,
		"UPDATE client_credentials SET is_default = TRUE WHERE tenant_id = ?1 AND client_id = ?2 AND id = ?3",
	} {
		if _, err := tx.ExecContext(ctx, q, tid, clientID, id); err != nil {
			return err
		}
	}
	return nil
}

// sqliteFillDefaults makes the oldest credential of each type without a default the default.
func sqliteFillDefaults(ctx context.Context, tx *sqlx.Tx, tid tenant.ID, clientID string) error {
	_, err := tx.ExecContext(ctx, `UPDATE client_credentials SET is_default = TRUE WHERE id IN (
			SELECT min(id) FROM client_credentials WHERE tenant_id = ? AND client_id = ? GROUP BY type HAVING max(is_default) = 0)`,
		tid, clientID)
	return err
}

func (s *SQLiteStore) Update(ctx context.Context, r *Record, withSecret bool) (found bool, _ error) {
	tid, err := tenantOf(ctx)
	if err != nil {
		return false, err
	}
	q := `UPDATE client_credentials SET username = :username, domain = :domain, label = :label,
			required_group = :required_group, settings = :settings, updated_at = :updated_at, updated_by = :updated_by`
	if withSecret {
		q += ", secret = :secret, secret_kind = :secret_kind, has_passphrase = :has_passphrase, fingerprint = :fingerprint"
	}
	q += " WHERE tenant_id = :tenant_id AND client_id = :client_id AND id = :id"
	err = sqlite.InTx(ctx, s.db, "update credential", s.log, func(tx *sqlx.Tx) error {
		res, err := tx.NamedExecContext(ctx, q, tenantRecord{TenantID: tid, Record: *r})
		if err != nil {
			return err
		}
		n, err := res.RowsAffected()
		if err != nil {
			return err
		}
		if found = n > 0; found && r.Default {
			return sqliteMoveDefault(ctx, tx, tid, r.ClientID, r.ID)
		}
		return nil
	})
	return found && err == nil, err
}

func (s *SQLiteStore) Delete(ctx context.Context, clientID string, id int64) (found bool, _ error) {
	tid, err := tenantOf(ctx)
	if err != nil {
		return false, err
	}
	err = sqlite.InTx(ctx, s.db, "delete credential", s.log, func(tx *sqlx.Tx) error {
		res, err := tx.ExecContext(ctx, "DELETE FROM client_credentials WHERE tenant_id = ? AND client_id = ? AND id = ?", tid, clientID, id)
		if err != nil {
			return err
		}
		n, err := res.RowsAffected()
		if err != nil {
			return err
		}
		found = n > 0
		return sqliteFillDefaults(ctx, tx, tid, clientID)
	})
	return found && err == nil, err
}
