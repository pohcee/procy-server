package cloudstorage

import (
	"errors"
	"fmt"
)

// ErrLocationOverlap: an add-only location and another location of the organization are in the same bucket, one's
// folder the same as the other's, inside it or around it (409 location_overlap). The stores return a
// *LocationOverlapError. Devices with the other location could replace or delete what the add-only one's backups
// rely on.
var ErrLocationOverlap = errors.New("an add-only storage location can't share its folder with another location " +
	"in the same bucket")

// ErrCodeLocationOverlap is the error code of ErrLocationOverlap.
const ErrCodeLocationOverlap = "location_overlap"

// LocationOverlapError is ErrLocationOverlap with the other location.
type LocationOverlapError struct {
	ID, Name string
}

func (e *LocationOverlapError) Error() string {
	return fmt.Sprintf("%v: storage location %q (id %s) is in the same bucket at this folder, one inside it or one around it",
		ErrLocationOverlap, e.Name, e.ID)
}

// Is makes errors.Is(err, ErrLocationOverlap) true.
func (e *LocationOverlapError) Is(target error) bool { return target == ErrLocationOverlap }

// LocationMoves reports whether an update from old to l needs CheckLocationOverlap: bucket, folder or add-only
// changed.
func LocationMoves(old, l *Location) bool {
	return old.Bucket != l.Bucket || old.Prefix != l.Prefix || old.AddOnly != l.AddOnly
}

// CheckLocationOverlap returns a *LocationOverlapError naming the first of others (l itself and SharedID left out)
// in l's bucket whose folder overlaps l's when one of the two is add-only.
func CheckLocationOverlap(l *Location, others []Location) error {
	for _, o := range others {
		if o.ID == l.ID || o.ID == SharedID || o.Bucket != l.Bucket || !(l.AddOnly || o.AddOnly) {
			continue
		}
		if PrefixesOverlap(l.Prefix, o.Prefix) {
			return &LocationOverlapError{ID: o.ID, Name: o.Name}
		}
	}
	return nil
}
