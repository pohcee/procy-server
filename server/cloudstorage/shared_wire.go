package cloudstorage

import "github.com/pohcee/procy-server/share/storage"

// wireShared is the shared storage location as a device gets it: Full only to clients that understand it (an older
// client gets read-only tokens for it instead, see build).
func wireShared(l *Location, full bool, storageVersion int) storage.Location {
	w := l.Wire()
	w.Full = full && storageVersion >= storage.VersionFull
	return w
}
