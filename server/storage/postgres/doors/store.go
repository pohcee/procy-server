// Package doors is the Postgres storage of the local doors (table doors, migration 2100): the application role's
// Store, and the read-only DeviceStore of device processes.
package doors

import (
	"errors"

	"github.com/jmoiron/sqlx"

	"github.com/pohcee/procy-server/server/doors"
)

var errNotBuilt = errors.New("doors: not built yet")

// NewStore returns a doors.Store on db (the application role, migrated) that keeps at most maxPerClient doors per
// entry client.
func NewStore(db *sqlx.DB, maxPerClient int) doors.Store {
	return &store{db: db, maxPerClient: maxPerClient}
}
