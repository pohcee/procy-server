// Package cloudstorage keeps the cloud storage settings of each organization — storage locations (a Google Cloud
// Storage bucket and how to reach it), copies (a folder or shared drive of a device replicated to a location) and
// cloud drives (a location as a drive on a device) — tells the devices about them (put_storage, share/storage), hands
// them short-lived, sealed secrets, and keeps what they report. File contents never pass through the server.
//
// The design is docs/superpowers/specs/2026-12-25-cloud-storage-design.md of the umbrella repository; the wire types
// are share/storage (wire.go).
package cloudstorage

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	errors2 "github.com/pohcee/procy-server/server/api/errors"
	"github.com/pohcee/procy-server/share/storage"
	"github.com/pohcee/procy-server/share/tenant"
)

// KindGCS is the only kind of location: a Google Cloud Storage bucket.
const KindGCS = "gcs"

// Location is a storage location of an organization: a bucket, a folder in it, and how devices reach it.
type Location struct {
	TenantID tenant.ID `json:"-" db:"tenant_id"`
	ID       string    `json:"id" db:"id"`
	Name     string    `json:"name" db:"name"`
	Kind     string    `json:"kind" db:"kind"`
	Bucket   string    `json:"bucket" db:"bucket"`
	Prefix   string    `json:"prefix" db:"prefix"` // "" or ends with "/"
	Access   string    `json:"access" db:"access"` // storage.AccessKey, storage.AccessDevice or AccessProcy
	// Secret is the service-account key (JSON), encrypted with the organization's vault key; "" for AccessDevice.
	// Never in an API answer, a log or the audit log.
	Secret string `json:"-" db:"secret"`
	// KeyEmail is the client_email of the key (who it acts as), to show; "" without a key.
	KeyEmail  string    `json:"key_email" db:"key_email"`
	CreatedAt time.Time `json:"created_at" db:"created_at"`
	CreatedBy string    `json:"created_by" db:"created_by"`
	UpdatedAt time.Time `json:"updated_at" db:"updated_at"`
	UpdatedBy string    `json:"updated_by" db:"updated_by"`
	// AddOnly: devices' write tokens may add and read objects, never replace or delete one.
	AddOnly bool `json:"add_only" db:"add_only"`
	// Keyless is how the stores keep AccessProcy: access 'key' (the CHECK of before stays) without a key. Only set in
	// what Stored returns.
	Keyless bool `json:"-" db:"keyless"`
}

// AccessProcy is the access of a location without a key: the server mints the tokens of its own account for
// customers ([cloud_storage] customer_account). Devices see it as storage.AccessKey.
const AccessProcy = "procy"

// Wire is l as devices get it.
func (l Location) Wire() storage.Location {
	access := l.Access
	if access == AccessProcy {
		access = storage.AccessKey
	}
	return storage.Location{ID: l.ID, Kind: l.Kind, Bucket: l.Bucket, Prefix: l.Prefix, Access: access}
}

// Stored is l as the stores write it: AccessProcy as storage.AccessKey with Keyless.
func (l Location) Stored() Location {
	l.Keyless = l.Access == AccessProcy
	if l.Keyless {
		l.Access, l.Secret = storage.AccessKey, ""
	}
	return l
}

// ServerAccess reports whether the server itself can reach l's bucket (a key, or its account for customers).
func (l Location) ServerAccess() bool {
	return l.Access == storage.AccessKey || l.Access == AccessProcy
}

// Copy replicates a folder of a device, or a shared drive it reaches, with a folder of a location.
type Copy struct {
	TenantID   tenant.ID `json:"-" db:"tenant_id"`
	ID         string    `json:"id" db:"id"`
	ClientID   string    `json:"client_id" db:"client_id"`
	LocationID string    `json:"location_id" db:"location_id"`
	SourceKind string    `json:"source_kind" db:"source_kind"` // storage.SourceFolder or storage.SourceShare
	// SourcePath: SourceFolder, the absolute folder on the device; SourceShare, the folder in the share ("" its root).
	SourcePath string `json:"source_path" db:"source_path"`
	// CredentialID is the device's smb credential of a SourceShare copy (its settings name the share); 0 otherwise.
	CredentialID int64  `json:"credential_id" db:"credential_id"`
	Prefix       string `json:"prefix" db:"prefix"` // inside the location's prefix; "" or ends with "/"
	Direction    string `json:"direction" db:"direction"`
	Deletions    string `json:"deletions" db:"deletions"` // one-way copies only; "" for BothWays
	Conflicts    string `json:"conflicts" db:"conflicts"` // BothWays only; "" otherwise
	IntervalS    int    `json:"interval_s" db:"interval_s"`
	WindowFrom   string `json:"window_from" db:"window_from"` // "HH:MM" device local time; both "" = always
	WindowTo     string `json:"window_to" db:"window_to"`
	RateKbps     int    `json:"rate_kbps" db:"rate_kbps"` // 0 = no limit
	// Skip are glob patterns; stored as JSON text.
	Skip         []string `json:"skip" db:"-"`
	MaxDeletePct int      `json:"max_delete_pct" db:"max_delete_pct"`
	Paused       bool     `json:"paused" db:"paused"`
	// RunRequestedAt and ContinueRequestedAt are set by Run now and Continue; the device acts once per new value.
	RunRequestedAt      *time.Time `json:"run_requested_at" db:"run_requested_at"`
	ContinueRequestedAt *time.Time `json:"continue_requested_at" db:"continue_requested_at"`
	CreatedAt           time.Time  `json:"created_at" db:"created_at"`
	CreatedBy           string     `json:"created_by" db:"created_by"`
	UpdatedAt           time.Time  `json:"updated_at" db:"updated_at"`
	UpdatedBy           string     `json:"updated_by" db:"updated_by"`
	ProfileMark
}

// ProfileMark says which device profile (server/deviceprofiles) made a copy or drive; empty for one that people keep.
type ProfileMark struct {
	ProfileID string `json:"profile_id,omitempty" db:"profile_id"`
	// ProfileItemID is the profile's copy or drive that it was made of.
	ProfileItemID string `json:"profile_item_id,omitempty" db:"profile_item_id"`
	// ProfileFolder is the device's own folder in Prefix, which it keeps when it is renamed; "" without one.
	ProfileFolder string `json:"profile_folder,omitempty" db:"profile_folder"`
}

// Writes reports whether c writes to its location (not a Download copy).
func (c Copy) Writes() bool { return c.Direction != storage.Download }

// Drive is a location as a drive on a device.
type Drive struct {
	TenantID       tenant.ID `json:"-" db:"tenant_id"`
	ID             string    `json:"id" db:"id"`
	ClientID       string    `json:"client_id" db:"client_id"`
	LocationID     string    `json:"location_id" db:"location_id"`
	Prefix         string    `json:"prefix" db:"prefix"`
	Mount          string    `json:"mount" db:"mount"` // "Z:" or an absolute folder
	ReadOnly       bool      `json:"read_only" db:"read_only"`
	CacheMaxMB     int       `json:"cache_max_mb" db:"cache_max_mb"`
	CacheMinFreeMB int       `json:"cache_min_free_mb" db:"cache_min_free_mb"`
	CacheAgeH      int       `json:"cache_age_h" db:"cache_age_h"`
	SaveAfterS     int       `json:"save_after_s" db:"save_after_s"`
	FreshS         int       `json:"fresh_s" db:"fresh_s"`
	AllUsers       bool      `json:"all_users" db:"all_users"`
	CreatedAt      time.Time `json:"created_at" db:"created_at"`
	CreatedBy      string    `json:"created_by" db:"created_by"`
	UpdatedAt      time.Time `json:"updated_at" db:"updated_at"`
	UpdatedBy      string    `json:"updated_by" db:"updated_by"`
	ProfileMark
}

// Writes reports whether d writes to its location (not read only).
func (d Drive) Writes() bool { return !d.ReadOnly }

// Folder is a folder of a location that a device of a device profile was given as its own: Name in Parent ("" or ending
// with a slash). No other device gets it while the location exists, also when its device no longer has a copy or drive
// there or was deleted: its files are still in it.
type Folder struct {
	LocationID string    `db:"location_id"`
	Parent     string    `db:"parent"`
	Name       string    `db:"name"`
	ClientID   string    `db:"client_id"`
	CreatedAt  time.Time `db:"created_at"`
}

// Kinds of a Status.
const (
	KindCopy  = "copy"
	KindDrive = "drive"
	// KindDevice is the row of a device itself (ID is the client id): DeviceInfo.
	KindDevice = "device"
)

// Status is what a device last said of one item (table storage_status): its report (Info, at SeenAt) and its answer
// to the last put_storage (Accept, at AcceptedAt).
type Status struct {
	ClientID string `json:"client_id" db:"client_id"`
	Kind     string `json:"kind" db:"kind"`
	ID       string `json:"id" db:"id"`
	// Info is the JSON of storage.CopyStatus, storage.DriveStatus or DeviceInfo; nil when the device sent none yet.
	Info   json.RawMessage `json:"info" db:"-"`
	SeenAt *time.Time      `json:"seen_at" db:"seen_at"`
	// Accept is the JSON of storage.ItemAccept; nil when the device didn't answer yet.
	Accept     json.RawMessage `json:"accept" db:"-"`
	AcceptedAt *time.Time      `json:"accepted_at" db:"accepted_at"`
}

// DeviceInfo is a device's own status row (KindDevice): what it said it can do with cloud storage.
type DeviceInfo struct {
	Features []string `json:"features"`
	Procy    string   `json:"procy,omitempty"`
}

// Totals are the bytes a device said it moved for an item since its client started (storage.CopyStatus
// UploadedBytes, DownloadedBytes; the same of a DriveStatus).
type Totals struct {
	Up, Down int64
}

// StatusKey is the key of an item in maps of statuses.
func StatusKey(kind, id string) string { return kind + "/" + id }

// TotalsOf returns the totals in the Info of an item.
func TotalsOf(kind string, info json.RawMessage) Totals {
	if len(info) == 0 {
		return Totals{}
	}
	switch kind {
	case KindCopy:
		var s storage.CopyStatus
		if json.Unmarshal(info, &s) == nil {
			return Totals{Up: s.UploadedBytes, Down: s.DownloadedBytes}
		}
	case KindDrive:
		var s storage.DriveStatus
		if json.Unmarshal(info, &s) == nil {
			return Totals{Up: s.UploadedB, Down: s.DownloadedB}
		}
	}
	return Totals{}
}

// Use is an item that uses a location.
type Use struct {
	Kind     string `json:"kind" db:"kind"` // KindCopy or KindDrive
	ID       string `json:"id" db:"id"`
	ClientID string `json:"client_id" db:"client_id"`
}

// Placement is where an item of a location reads or writes: its folder in the location, and whether it writes there.
type Placement struct {
	Use
	Prefix string `db:"prefix"`
	Writes bool   `db:"writes"`
}

// PlacementOfCopy is where c reads or writes.
func PlacementOfCopy(c *Copy) Placement {
	return Placement{Use: Use{Kind: KindCopy, ID: c.ID, ClientID: c.ClientID}, Prefix: c.Prefix, Writes: c.Writes()}
}

// PlacementOfDrive is where d reads or writes.
func PlacementOfDrive(d *Drive) Placement {
	return Placement{Use: Use{Kind: KindDrive, ID: d.ID, ClientID: d.ClientID}, Prefix: d.Prefix, Writes: d.Writes()}
}

// PrefixesOverlap reports whether two folders of a location ("" or ending with "/") are the same or one holds the
// other ("" holds every folder).
func PrefixesOverlap(p, q string) bool {
	return strings.HasPrefix(p, q) || strings.HasPrefix(q, p)
}

// Overlapping returns the others (p itself left out) whose folders overlap p's where at least one of the two writes:
// two of them would delete or overwrite each other's files.
func Overlapping(p Placement, others []Placement) []Use {
	var out []Use
	for _, o := range others {
		if o.Kind == p.Kind && o.ID == p.ID {
			continue
		}
		if (p.Writes || o.Writes) && PrefixesOverlap(p.Prefix, o.Prefix) {
			out = append(out, o.Use)
		}
	}
	return out
}

// CheckOverlap returns a *PrefixOverlapError when p overlaps others (Overlapping).
func CheckOverlap(p Placement, others []Placement) error {
	if used := Overlapping(p, others); len(used) > 0 {
		return &PrefixOverlapError{UsedBy: used}
	}
	return nil
}

// PrefixOverlapError is ErrPrefixOverlap with the copies and drives in the way.
type PrefixOverlapError struct {
	UsedBy []Use
}

func (e *PrefixOverlapError) Error() string { return ErrPrefixOverlap.Error() }

// Is makes errors.Is(err, ErrPrefixOverlap) true.
func (e *PrefixOverlapError) Is(target error) bool { return target == ErrPrefixOverlap }

// Errors of the stores.
var (
	// ErrPrefixOverlap: in one location, another copy or drive has the same folder, one inside it or one around it,
	// and one of the two writes to the bucket (409 prefix_overlap). The stores return a *PrefixOverlapError.
	ErrPrefixOverlap = errors.New("another copy or cloud drive uses the same folder of the storage location, " +
		"a folder inside it or one around it")
	// ErrLocationInUse: a location that copies or drives use can't be deleted (409 location_in_use).
	ErrLocationInUse = errors.New("the storage location is in use")
	// ErrMountTaken: another cloud drive of the device has the mount (409 mount_taken).
	ErrMountTaken = errors.New("another cloud drive of the device has this drive letter or folder")
	// ErrProfileHas: the device has the copy or drive of the profile's (ProfileMark) already.
	ErrProfileHas = errors.New("the device has this copy or cloud drive of the device profile already")
	// ErrNoLocation: the location of a copy or drive doesn't exist (400).
	ErrNoLocation = errors2.APIError{Message: "location_id: no such storage location", HTTPStatus: http.StatusBadRequest,
		ErrCode: "invalid_storage"}
	// ErrNoDevice: the device of a copy or drive doesn't exist (404).
	ErrNoDevice = errors2.APIError{Message: "no such device in this organization", HTTPStatus: http.StatusNotFound}
)

// Store keeps the cloud storage settings and statuses of the organizations. The tenant comes from ctx; without one,
// an error. Get* return nil, nil for an unknown id. Insert* give an item an ID when it has none and validate it
// (Validate); a copy or drive of a client the organization doesn't have is ErrNoDevice, of a location it doesn't have
// ErrNoLocation. Deleting a client deletes its copies, drives and statuses.
type Store interface {
	ListLocations(ctx context.Context) ([]Location, error)
	GetLocation(ctx context.Context, id string) (*Location, error)
	InsertLocation(ctx context.Context, l *Location) error
	// UpdateLocation stores l over the location of its ID; CreatedAt and CreatedBy stay. ErrLocationInUse when the
	// bucket or prefix changes while a copy or drive uses the location (checked in the same transaction).
	UpdateLocation(ctx context.Context, l *Location) (found bool, err error)
	// DeleteLocation: ErrLocationInUse while a copy or drive uses it.
	DeleteLocation(ctx context.Context, id string) (found bool, err error)
	// LocationUses lists the copies and drives that use location id.
	LocationUses(ctx context.Context, id string) ([]Use, error)

	// ListCopies lists the copies of clientID; all with "".
	ListCopies(ctx context.Context, clientID string) ([]Copy, error)
	GetCopy(ctx context.Context, clientID, id string) (*Copy, error)
	// InsertCopy, UpdateCopy, InsertDrive and UpdateDrive: a *PrefixOverlapError (ErrPrefixOverlap) when the item
	// overlaps another of its location (Overlapping), checked in the same transaction as the write, one item of a
	// location at a time.
	// ErrProfileHas goes before it.
	InsertCopy(ctx context.Context, c *Copy) error
	UpdateCopy(ctx context.Context, c *Copy) (found bool, err error)
	// UpdateCopyFrom is UpdateCopy of a copy whose UpdatedAt is still was; false when it was changed or deleted since.
	UpdateCopyFrom(ctx context.Context, c *Copy, was time.Time) (bool, error)
	DeleteCopy(ctx context.Context, clientID, id string) (found bool, err error)

	// ListDrives lists the drives of clientID; all with "".
	ListDrives(ctx context.Context, clientID string) ([]Drive, error)
	GetDrive(ctx context.Context, clientID, id string) (*Drive, error)
	// InsertDrive and UpdateDrive: ErrMountTaken.
	InsertDrive(ctx context.Context, d *Drive) error
	UpdateDrive(ctx context.Context, d *Drive) (found bool, err error)
	// UpdateDriveFrom is UpdateDrive of a drive whose UpdatedAt is still was.
	UpdateDriveFrom(ctx context.Context, d *Drive, was time.Time) (bool, error)
	DeleteDrive(ctx context.Context, clientID, id string) (found bool, err error)

	// ListFolders lists the folders that devices were given (Folder), the oldest first.
	ListFolders(ctx context.Context) ([]Folder, error)
	// ClaimFolder gives f to its device for good; false when it is another's.
	ClaimFolder(ctx context.Context, f *Folder) (bool, error)

	// ClientsWithItems lists the clients that have a copy or a drive.
	ClientsWithItems(ctx context.Context) ([]string, error)

	// ListStatus lists the statuses of clientID's items and of the device itself; all with "".
	ListStatus(ctx context.Context, clientID string) ([]Status, error)
	// SaveAccepts stores the device's answers to a put_storage (Kind, ID, Accept of each; AcceptedAt is now).
	SaveAccepts(ctx context.Context, clientID string, items []Status) error
	// DeleteStatus forgets an item's status (it was deleted).
	DeleteStatus(ctx context.Context, clientID, kind, id string) error
	// PruneStatus forgets the statuses neither reported nor answered since before, of every client of the tenant.
	PruneStatus(ctx context.Context, before time.Time) (int64, error)

	ReportStore
}

// ReportStore is what keeps the reports of devices: the Store of a standalone server, the device functions of a
// device process (Postgres).
type ReportStore interface {
	// SaveReport stores the device's reports (Kind, ID, Info of each; SeenAt is now) and returns the totals each item
	// had before (StatusKey), for metering. An item the organization doesn't have is skipped.
	SaveReport(ctx context.Context, clientID string, items []Status) (map[string]Totals, error)
}

// PushRequests are the requests of device processes for a put_storage to a device (Postgres: table storage_pushes),
// which only processes with the vault make. RequestPush is what a device process calls; Claim takes the requests of
// a client, each by one process only.
type PushRequests interface {
	RequestPush(ctx context.Context, clientID, reason string) error
}

// PushClaimer takes the pending push requests of the tenant of ctx: each is returned to one caller only.
type PushClaimer interface {
	ClaimPushes(ctx context.Context, clientID string) ([]string, error) // the reasons; none when another took them
	PendingPushes(ctx context.Context) ([]string, error)                // the clients with a request
}
