package doors

import (
	"context"

	"github.com/jmoiron/sqlx"

	"github.com/pohcee/procy-server/server/doors"
	"github.com/pohcee/procy-server/share/logger"
	"github.com/pohcee/procy-server/share/tenant"
)

// DeviceStore reads the doors in a device process (storage role "device") through device_entry_doors and device_door
// (migration 2110), and keeps what it read for at most 5 s.
type DeviceStore struct {
	db  *sqlx.DB
	log *logger.Logger
}

var (
	_ doors.DeviceStore = (*DeviceStore)(nil)
	_ doors.Forgetter   = (*DeviceStore)(nil)
)

// NewDeviceStore returns a store on db, connected as the device role.
func NewDeviceStore(db *sqlx.DB, log *logger.Logger) *DeviceStore {
	return &DeviceStore{db: db, log: log}
}

// EntryDoors returns the doors whose entry is entryClientID.
func (s *DeviceStore) EntryDoors(context.Context, string) ([]doors.Door, error) {
	return nil, errNotBuilt
}

// Door returns the door id, nil when unknown.
func (s *DeviceStore) Door(context.Context, string) (*doors.Door, error) { return nil, errNotBuilt }

// Forget implements doors.Forgetter.
func (s *DeviceStore) Forget(tenant.ID, string) {}
