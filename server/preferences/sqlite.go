package preferences

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/jmoiron/sqlx"

	"github.com/pohcee/procy-server/db/sqlite"
	"github.com/pohcee/procy-server/share/logger"
	"github.com/pohcee/procy-server/share/tenant"
)

// SQLiteStore is the Store in the clients database. It doesn't know the users, which a standalone server keeps
// elsewhere.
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
		return "", fmt.Errorf("preferences: %w", err)
	}
	return id, nil
}

const sqliteSelect = "SELECT document FROM user_preferences WHERE tenant_id = ? AND username = ?"

func (s *SQLiteStore) Get(ctx context.Context, username string) (json.RawMessage, error) {
	tid, err := tenantOf(ctx)
	if err != nil {
		return nil, err
	}
	var doc string
	err = s.db.GetContext(ctx, &doc, sqliteSelect, tid, username)
	if errors.Is(err, sql.ErrNoRows) {
		return json.RawMessage(Empty), nil
	}
	if err != nil {
		return nil, err
	}
	return json.RawMessage(doc), nil
}

func (s *SQLiteStore) Merge(ctx context.Context, username string, patch json.RawMessage) (json.RawMessage, error) {
	tid, err := tenantOf(ctx)
	if err != nil {
		return nil, err
	}
	var merged json.RawMessage
	err = sqlite.InTx(ctx, s.db, "save preferences", s.log, func(tx *sqlx.Tx) error {
		if _, err := tx.ExecContext(ctx, "INSERT OR IGNORE INTO user_preferences (tenant_id, username, document) VALUES (?, ?, ?)",
			tid, username, Empty); err != nil {
			return err
		}
		var doc string
		if err := tx.GetContext(ctx, &doc, sqliteSelect, tid, username); err != nil {
			return err
		}
		if merged, err = Apply(json.RawMessage(doc), patch); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, "UPDATE user_preferences SET document = ? WHERE tenant_id = ? AND username = ?", string(merged), tid, username)
		return err
	})
	if err != nil {
		return nil, err
	}
	return merged, nil
}

func (s *SQLiteStore) Delete(ctx context.Context, username string) error {
	tid, err := tenantOf(ctx)
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, "DELETE FROM user_preferences WHERE tenant_id = ? AND username = ?", tid, username)
	return err
}
