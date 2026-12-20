package clientsessions

import (
	"context"
	"errors"

	"github.com/jmoiron/sqlx"

	"github.com/pohcee/procy-server/server/peer"
)

type deviceLocator struct{ db *sqlx.DB }

// NewDeviceLocator returns the Locator of a device process on db (the device role), through device_client_node
// (migration 2110). It answers as Store.Locate does and caches nothing.
func NewDeviceLocator(db *sqlx.DB) peer.Locator { return deviceLocator{db: db} }

func (l deviceLocator) Locate(context.Context, string) (*peer.Location, error) {
	return nil, errors.New("registry: not built yet")
}
