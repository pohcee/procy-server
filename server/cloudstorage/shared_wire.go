//go:build !sharedstorage_full

package cloudstorage

import "github.com/pohcee/procy-server/share/storage"

// wireShared is the shared storage location as a device gets it.
//
// TODO(shared storage): share/storage v0.2.0 adds Location.Full (understood by clients reporting StorageVersion 2).
// Once it is merged, delete this file and the build constraint of shared_wire_full.go.
func wireShared(l *Location, _ bool, _ int) storage.Location {
	return l.Wire()
}
