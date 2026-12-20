package publicports

import (
	"context"
	"errors"

	"github.com/pohcee/procy-server/share/tenant"
)

// EntityChanges is the entity of the change feed rows of a changed setting (cluster.Change.Entity, Postgres); the
// key is the tenant.
const EntityChanges = "public_ports"

// ErrNotOnDeviceProcess is the error of a write through a device process's store, which only reads.
var ErrNotOnDeviceProcess = errors.New("public ports: a device process doesn't change the setting")

// NodesChecker is a Store that knows the nodes of a cluster (Postgres).
type NodesChecker interface {
	// NodesUpdating reports whether a node is still on a release before this one: a live node that reports no
	// version or one older than version (this node's), or a device role that may not read the setting yet
	// (device_public_ports isn't granted, so its device processes read every organization as open). Lowering a mode
	// waits until it is false.
	NodesUpdating(ctx context.Context, version string) (bool, error)
}

// InitOrganization gives the organization tid its first mode unless it has one (Store.Init), for a store that may be
// nil.
func InitOrganization(ctx context.Context, s Store, tid tenant.ID, mode Mode) error {
	if s == nil {
		return nil
	}
	return s.Init(ctx, tid, mode)
}
