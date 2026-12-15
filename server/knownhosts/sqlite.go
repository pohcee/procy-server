package knownhosts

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

// SQLiteStore is the Store in the clients database, whose trigger deletes the keys of a deleted client.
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
		return "", fmt.Errorf("known hosts: %w", err)
	}
	return id, nil
}

func (s *SQLiteStore) Get(ctx context.Context, clientID, host string, port int) (*Key, error) {
	tid, err := tenantOf(ctx)
	if err != nil {
		return nil, err
	}
	k := &Key{}
	err = s.db.GetContext(ctx, k, `SELECT algorithm, fingerprint, public_key, added_by, added_at FROM client_known_hosts
		WHERE tenant_id = ? AND client_id = ? AND host = ? AND port = ?`, tid, clientID, host, port)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return k, nil
}

func (s *SQLiteStore) Put(ctx context.Context, clientID, host string, port int, k Key, old string) error {
	tid, err := tenantOf(ctx)
	if err != nil {
		return err
	}
	return sqlite.InTx(ctx, s.db, "save known host", s.log, func(tx *sqlx.Tx) error {
		var found bool
		if err := tx.GetContext(ctx, &found, "SELECT EXISTS (SELECT 1 FROM clients WHERE tenant_id = ? AND id = ?)", tid, clientID); err != nil {
			return err
		}
		if !found {
			return ErrClientNotFound
		}
		// selecting from clients stores nothing for a device that doesn't exist
		res, err := tx.ExecContext(ctx, `INSERT INTO client_known_hosts
				(tenant_id, client_id, host, port, algorithm, fingerprint, public_key, added_by, added_at)
			SELECT tenant_id, id, ?, ?, ?, ?, ?, ?, ? FROM clients WHERE tenant_id = ? AND id = ? AND (? = '' OR EXISTS
				(SELECT 1 FROM client_known_hosts WHERE tenant_id = ? AND client_id = ? AND host = ? AND port = ?))
			ON CONFLICT (tenant_id, client_id, host, port) DO UPDATE SET algorithm = excluded.algorithm,
				fingerprint = excluded.fingerprint, public_key = excluded.public_key, added_by = excluded.added_by,
				added_at = excluded.added_at WHERE client_known_hosts.fingerprint = ?`,
			host, port, k.Algorithm, k.Fingerprint, k.PublicKey, k.AddedBy, k.AddedAt, tid, clientID,
			old, tid, clientID, host, port, old)
		if err != nil {
			return err
		}
		n, err := res.RowsAffected()
		if err != nil {
			return err
		}
		if n == 0 {
			return ErrChanged
		}
		return nil
	})
}
