package clientsessions

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/jmoiron/sqlx"

	"github.com/pohcee/procy-server/server/peer"
	"github.com/pohcee/procy-server/server/storage/postgres"
)

type deviceLocator struct{ db *sqlx.DB }

// NewDeviceLocator returns the Locator of a device process on db (the device role), through device_client_node
// (migration 2110). It answers as Store.Locate does and caches nothing.
func NewDeviceLocator(db *sqlx.DB) peer.Locator { return deviceLocator{db: db} }

// Locate implements peer.Locator.
func (l deviceLocator) Locate(ctx context.Context, clientID string) (*peer.Location, error) {
	tid, err := postgres.TenantOf(ctx)
	if err != nil {
		return nil, err
	}
	var loc peer.Location
	err = l.db.QueryRowxContext(ctx, "SELECT node_id, peer_address FROM device_client_node($1, $2)", string(tid), clientID).
		Scan(&loc.NodeID, &loc.PeerAddress)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("registry: locate client %q: %w", clientID, err)
	}
	return &loc, nil
}
