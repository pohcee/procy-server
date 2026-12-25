package copy

import (
	"time"

	"github.com/pohcee/procy-server/share/storage"
)

// side is what one side has at a path when the plan is made.
type side struct {
	Exists bool
	Size   int64
	MTime  time.Time
	CRC    uint32
	HasCRC bool
	Gen    int64 // bucket only: the object's generation; for folders the placeholder's (0: none)
}

type opKind uint8

const (
	opNone              opKind = iota
	opRecord                   // both sides agree: write the index record
	opDrop                     // forget the index record
	opUpload                   // device → bucket, if the object is still at R.Gen (0: absent)
	opDownload                 // bucket → device, if the device file is still as L
	opDeleteRemote             // delete the object at R.Gen
	opDeleteLocal              // delete the device file if it is still as L
	opConflict                 // keep both: the bucket's version is copied aside, then the device's is uploaded
	opMkdir                    // make a device folder
	opPlaceholder              // make a "folder/" object
	opRmdir                    // remove a device folder if it is empty (after the files)
	opDeletePlaceholder        // delete a "folder/" object at R.Gen
)

var opNames = [...]string{"none", "record", "drop", "upload", "download", "delete in bucket", "delete on device",
	"conflict", "make folder", "make folder object", "remove folder", "delete folder object"}

func (o opKind) String() string { return opNames[o] }

// mode is how a copy decides.
type mode struct {
	direction string // storage.Upload, Download or BothWays
	mirror    bool   // one-way: deletions of recorded paths propagate
	conflicts string // BothWays
}

func modeOf(c storage.Copy) mode {
	m := mode{direction: c.Direction, mirror: c.Deletions == storage.DeletionsMirror, conflicts: c.Conflicts}
	if m.conflicts == "" {
		m.conflicts = storage.ConflictKeepBoth
	}
	return m
}

// crcFunc returns the device file's CRC32C, reading it the first time it is needed.
type crcFunc func() (uint32, error)

// fileView holds what the plan needs to know about one file path.
type fileView struct {
	L, R side
	I    record
	HasI bool
	crc  crcFunc
}

func (v *fileView) localCRC() (uint32, error) {
	if v.L.HasCRC {
		return v.L.CRC, nil
	}
	c, err := v.crc()
	if err != nil {
		return 0, err
	}
	v.L.CRC, v.L.HasCRC = c, true
	return c, nil
}

// unchangedL: the device file is the one in the index (cheap: size and time; else same size and content).
func (v *fileView) unchangedL() (bool, error) {
	if v.L.Size != v.I.Size {
		return false, nil
	}
	if v.L.MTime.UnixNano() == v.I.MTime {
		v.L.CRC, v.L.HasCRC = v.I.CRC, true
		return true, nil
	}
	c, err := v.localCRC()
	return c == v.I.CRC, err
}

// unchangedR: the object is the one in the index (same generation, or rewritten with the same content).
func (v *fileView) unchangedR() bool {
	return v.R.Gen == v.I.Gen || v.R.Size == v.I.Size && v.R.HasCRC && v.R.CRC == v.I.CRC
}

// sameLR: both sides have the same content.
func (v *fileView) sameLR() (bool, error) {
	if v.L.Size != v.R.Size || !v.R.HasCRC {
		return false, nil
	}
	c, err := v.localCRC()
	return c == v.R.CRC, err
}

// needsCRC tells whether deciding may read the device file (so the plan can do that in parallel).
func (v *fileView) needsCRC() bool {
	if !v.L.Exists || v.L.HasCRC {
		return false
	}
	if v.HasI && v.L.Size == v.I.Size && v.L.MTime.UnixNano() == v.I.MTime {
		return false
	}
	return v.HasI && v.L.Size == v.I.Size || v.R.Exists && v.L.Size == v.R.Size
}

// decideFile returns what to do with one file path.
func decideFile(m mode, v *fileView) (opKind, error) {
	switch m.direction {
	case storage.Upload:
		return decideOneWay(v, true, m.mirror)
	case storage.Download:
		return decideOneWay(v, false, m.mirror)
	}
	return decideBoth(m, v)
}

// keepOrRecord: both sides hold the same content; record it if the index is behind.
func keepOrRecord(v *fileView, lSame bool) opKind {
	if lSame && v.L.MTime.UnixNano() == v.I.MTime && v.R.Gen == v.I.Gen {
		return opNone
	}
	return opRecord
}

func decideOneWay(v *fileView, up bool, mirror bool) (opKind, error) {
	src, dst := v.L.Exists, v.R.Exists
	if !up {
		src, dst = dst, src
	}
	switch {
	case !src && !dst:
		if v.HasI {
			return opDrop, nil
		}
		return opNone, nil
	case !src:
		// Mirror deletes only what this copy copied or found equal (it has a record) and the source no longer has; a
		// destination file it never had a record of is left alone, as with Keep.
		if mirror && v.HasI {
			if up {
				return opDeleteRemote, nil
			}
			return opDeleteLocal, nil
		}
		if v.HasI {
			return opDrop, nil
		}
		return opNone, nil
	case !dst:
		if up {
			return opUpload, nil
		}
		return opDownload, nil
	}
	if v.HasI {
		lSame, err := v.unchangedL()
		if err != nil {
			return opNone, err
		}
		if lSame && v.unchangedR() {
			return keepOrRecord(v, lSame), nil
		}
	}
	same, err := v.sameLR()
	if err != nil {
		return opNone, err
	}
	switch {
	case same:
		return opRecord, nil
	case up:
		return opUpload, nil
	}
	return opDownload, nil
}

func decideBoth(m mode, v *fileView) (opKind, error) {
	if !v.HasI {
		switch {
		case v.L.Exists && v.R.Exists:
			same, err := v.sameLR()
			if err != nil || same {
				return opRecord, err
			}
			return resolveConflict(m, v), nil
		case v.L.Exists:
			return opUpload, nil
		case v.R.Exists:
			return opDownload, nil
		}
		return opNone, nil
	}
	// what each side did since the index: 0 unchanged, 1 changed, 2 deleted
	l, r := 2, 2
	if v.L.Exists {
		same, err := v.unchangedL()
		if err != nil {
			return opNone, err
		}
		l = 1
		if same {
			l = 0
		}
	}
	if v.R.Exists {
		r = 1
		if v.unchangedR() {
			r = 0
		}
	}
	switch {
	case l == 0 && r == 0:
		return keepOrRecord(v, true), nil
	case l == 1 && r == 0, l == 1 && r == 2:
		return opUpload, nil
	case l == 0 && r == 1, l == 2 && r == 1:
		return opDownload, nil
	case l == 1 && r == 1:
		same, err := v.sameLR()
		if err != nil || same {
			return opRecord, err
		}
		return resolveConflict(m, v), nil
	case l == 2 && r == 0:
		return opDeleteRemote, nil
	case l == 0 && r == 2:
		return opDeleteLocal, nil
	}
	return opDrop, nil // deleted on both sides
}

// resolveConflict: both sides have a different version (both exist).
func resolveConflict(m mode, v *fileView) opKind {
	switch m.conflicts {
	case storage.ConflictDeviceWins:
		return opUpload
	case storage.ConflictBucketWins:
		return opDownload
	case storage.ConflictNewer:
		if v.L.MTime.Unix() >= v.R.MTime.Unix() {
			return opUpload
		}
		return opDownload
	}
	return opConflict
}

// dirView holds what the plan knows about a folder path.
type dirView struct {
	D, Empty bool // the device has the folder; it has nothing that is copied
	R        bool // the bucket has a placeholder or objects in it
	P        int64
	HasI     bool
	IGen     int64 // the placeholder's generation when the folder was recorded (0: only implied by its files)
}

func decideDir(m mode, v dirView) opKind {
	switch {
	case v.D && v.R:
		if v.HasI {
			return opNone
		}
		return opRecord
	case !v.D && !v.R:
		if v.HasI {
			return opDrop
		}
		return opNone
	}
	switch m.direction {
	case storage.Upload:
		switch {
		case v.D && v.Empty:
			return opPlaceholder
		case v.D:
			return opNone // its files make it
		case v.P != 0 && m.mirror && v.HasI:
			return opDeletePlaceholder
		}
	case storage.Download:
		switch {
		case v.R:
			return opMkdir
		case m.mirror && v.HasI:
			return opRmdir
		}
	default:
		switch {
		case v.D && v.HasI && v.Empty && v.IGen == 0:
			// The folder was there only through its files, which are gone; the device keeps it, so the bucket gets it.
			return opPlaceholder
		case v.D && v.HasI:
			return opRmdir // deleted in the bucket
		case v.D && v.Empty:
			return opPlaceholder
		case v.D:
			return opNone
		case v.HasI && v.P != 0:
			return opDeletePlaceholder // deleted on the device
		case v.HasI:
			return opDrop
		}
		return opMkdir
	}
	if v.HasI {
		return opDrop
	}
	return opNone
}
