package postgres

import (
	"context"
	"database/sql"
	"errors"

	"github.com/jmoiron/sqlx"

	"github.com/pohcee/procy-server/share/tenant"
)

// LockClient locks the clients row of a device until tx ends, which serializes the writes of what belongs to it, and
// reports whether the device exists. A device that only a device process reported (client_state) gets its clients row
// here, as when an administrator sets its groups: credentials, known hosts and doors belong to that row.
func LockClient(ctx context.Context, tx *sqlx.Tx, tid tenant.ID, clientID string) (bool, error) {
	const lock = "SELECT 1 FROM clients WHERE tenant_id = $1 AND id = $2 FOR NO KEY UPDATE"
	var one int
	err := tx.GetContext(ctx, &one, lock, string(tid), clientID)
	if !errors.Is(err, sql.ErrNoRows) {
		return err == nil, err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO clients (tenant_id, id, client_auth_id, disconnected_at, details)
		SELECT tenant_id, id, client_auth_id, disconnected_at, details FROM client_records WHERE tenant_id = $1 AND id = $2
		ON CONFLICT (tenant_id, id) DO NOTHING`, string(tid), clientID); err != nil {
		return false, err
	}
	err = tx.GetContext(ctx, &one, lock, string(tid), clientID)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	return err == nil, err
}
