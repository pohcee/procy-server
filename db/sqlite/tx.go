package sqlite

import (
	"context"

	"github.com/jmoiron/sqlx"

	"github.com/pohcee/procy-server/share/logger"
)

// InTx runs fn in a transaction that commits when fn returns nil and rolls back otherwise. While the database is busy
// the whole transaction is tried again, so fn may run more than once. The first statement of fn must be a write: a
// transaction that reads first and writes later fails as busy when another connection wrote in between, whatever the
// busy timeout.
func InTx(ctx context.Context, db *sqlx.DB, label string, l *logger.Logger, fn func(tx *sqlx.Tx) error) error {
	_, err := WithRetryWhenBusy(func() (struct{}, error) {
		tx, err := db.BeginTxx(ctx, nil)
		if err != nil {
			return struct{}{}, err
		}
		defer func() { _ = tx.Rollback() }() // does nothing after the commit
		if err := fn(tx); err != nil {
			return struct{}{}, err
		}
		return struct{}{}, tx.Commit()
	}, label, l)
	return err
}
