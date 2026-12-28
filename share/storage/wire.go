package storage

import "time"

// Version is the cloud storage protocol version. A client reports it as ConnectionRequest.StorageVersion; the server
// sends put_storage only to clients that report >= 1 and a SecretsKey.
const Version = 1

// VersionFull is the protocol version whose clients understand Location.Full (and hold copies with HeldStorageFull).
// Version stays the lowest version a server talks to; a client that knows Full reports VersionFull.
const VersionFull = 2

// VersionBackup is the protocol version whose clients understand Copy.Backup. The server never sends a copy with Backup
// to an older client, which would take it for an ordinary copy.
const VersionBackup = 3

// SSH request types on the device's connection.
const (
	// PutStorageRequest (server → client) carries Put; the client replies with PutReply.
	PutStorageRequest = "put_storage"
	// StatusRequest (client → server, no reply wanted) carries Report.
	StatusRequest = "storage_status"
	// SecretsRequest (client → server, no reply wanted) carries NeedSecrets: the client wants fresh sealed secrets
	// (a token that expires soon, or a share password after a restart). An API process answers with a new put_storage.
	SecretsRequest = "storage_secrets"
)

// Access says how the device reaches a bucket.
const (
	// AccessKey: a service-account key in the Procy vault; the device receives only short-lived, bucket-limited tokens.
	AccessKey = "key"
	// AccessDevice: the device's own Google credentials ([storage] google_credentials, GOOGLE_APPLICATION_CREDENTIALS,
	// or the metadata server of a Google VM).
	AccessDevice = "device"
)

// Direction of a copy.
const (
	Upload   = "upload"   // device → bucket
	Download = "download" // bucket → device
	BothWays = "both"     // two-way; deletions always propagate
)

// Deletions for one-way copies.
const (
	DeletionsKeep   = "keep"   // a file deleted at the source stays at the destination
	DeletionsMirror = "mirror" // ... is deleted at the destination too, if this copy copied it (or found it equal):
	// a destination file the copy never had is never deleted
)

// Conflict policies for two-way copies.
const (
	ConflictKeepBoth   = "keep_both"
	ConflictNewer      = "newer"
	ConflictDeviceWins = "device"
	ConflictBucketWins = "bucket"
)

// Source kinds.
const (
	SourceFolder = "folder" // a path on the device (may be an OS-mounted share)
	SourceShare  = "share"  // an SMB share on the device's network, read by the device with a saved credential
)

// Put is the whole desired cloud storage set of one device. Items not in it are stopped and forgotten (copies keep
// their index for 7 days in case they come back; cloud drives unmount after uploading what waits).
type Put struct {
	Locations []Location `json:"locations"`
	Copies    []Copy     `json:"copies"`
	Drives    []Drive    `json:"drives"`
	// Sealed holds secrets: nacl/box.SealAnonymous to the device's SecretsKey of the JSON of Secrets. Empty when no
	// item needs one.
	Sealed []byte `json:"sealed,omitempty"`
}

// Location is a bucket and how to reach it.
type Location struct {
	ID     string `json:"id"`
	Kind   string `json:"kind"` // "gcs"
	Bucket string `json:"bucket"`
	Prefix string `json:"prefix,omitempty"` // "" or ends with "/"
	Access string `json:"access"`           // AccessKey or AccessDevice
	// Full: the location is over its size limit (Procy storage). The client uploads nothing new to it (copies that
	// write to it show HeldStorageFull) but still deletes, so space can be freed: the tokens sent keep their write
	// access (since 0.45.0; servers before sent read-only ones). Only sent to clients reporting VersionFull or later.
	Full bool `json:"full,omitempty"`
}

// Copy is one replication between a device location and a bucket location.
type Copy struct {
	ID         string `json:"id"`
	LocationID string `json:"location_id"`
	Prefix     string `json:"prefix"` // inside the location's prefix; "" or ends with "/"

	SourceKind string `json:"source_kind"` // SourceFolder or SourceShare
	// SourcePath: SourceFolder: absolute path on the device. SourceShare: folder inside the share ("" = its root).
	SourcePath string `json:"source_path"`
	// Share is set for SourceShare; its password is in Secrets.Shares[ID].
	Share *Share `json:"share,omitempty"`

	Direction    string   `json:"direction"`
	Deletions    string   `json:"deletions,omitempty"` // one-way only
	Conflicts    string   `json:"conflicts,omitempty"` // BothWays only
	IntervalS    int      `json:"interval_s"`
	WindowFrom   string   `json:"window_from,omitempty"` // "HH:MM" device local time; both empty = always
	WindowTo     string   `json:"window_to,omitempty"`
	RateKbps     int      `json:"rate_kbps,omitempty"` // 0 = no limit
	Skip         []string `json:"skip,omitempty"`      // glob patterns on names and slash paths
	MaxDeletePct int      `json:"max_delete_pct"`      // a run that would delete more is Held; 0 = never hold, 100 = off
	Paused       bool     `json:"paused,omitempty"`
	// RunRequested and ContinueRequested change when someone presses Run now or Continue; the client acts once per
	// new value.
	RunRequested      time.Time `json:"run_requested,omitzero"`
	ContinueRequested time.Time `json:"continue_requested,omitzero"`

	// Backup makes this a backup: it runs only when RunRequested changes, and uploads only the newest set of the source
	// folder (VersionBackup). Direction is Upload, Deletions is DeletionsKeep, SourceKind is SourceFolder.
	Backup *Backup `json:"backup,omitempty"`
}

// Backup is what a backup adds to a copy. A set is one backup that the site made: an entry (folder or file) of the source
// folder that matches Pattern.
type Backup struct {
	Pattern string `json:"pattern"`  // slash glob (path.Match by part) relative to the source folder; "*" = each entry
	SettleS int    `json:"settle_s"` // a set is finished when nothing in it changed for this long
}

// States of a BackupRun.
const (
	BackupRunning    = "running"     // looking, waiting for the set to be finished, uploading, or waiting to try again
	BackupUploaded   = "uploaded"    // every file of the set is in the bucket
	BackupNothingNew = "nothing_new" // the newest set was uploaded by an earlier run
	BackupFailed     = "failed"      // won't be tried again until the next run (e.g. no set, or it changed)
)

// BackupRun is the state of a backup's last run. Files and Bytes are the set's files as they are in the bucket: the
// objects below prefix + Set (+ "/" for a folder) whose names don't end with "/", and the sum of their sizes; skipped
// files and links aren't uploaded or counted. An empty folder in the set gets a "folder/" object of 0 bytes, as with
// copies; those aren't counted. Each RunRequested is acted on once; a newer one that comes while a run goes is taken
// by that run (Requested changes). MadeAt and Files/Bytes are set while the run waits for the set to be finished.
type BackupRun struct {
	// Requested is the RunRequested that started it: which run of the server's this is.
	Requested time.Time `json:"requested"`
	State     string    `json:"state"`
	Set       string    `json:"set,omitempty"`     // slash path of the set in the source folder, "" until found
	MadeAt    time.Time `json:"made_at,omitzero"`  // the newest trusted modified time in the set, never after the clock
	Files     int64     `json:"files,omitempty"`   // of the set, without skipped ones
	Bytes     int64     `json:"bytes,omitempty"`   // of the set
	Finished  time.Time `json:"finished,omitzero"` // when State stopped being BackupRunning
	Message   string    `json:"message,omitempty"` // why it failed, or what it waits for
}

// Share is an SMB share on the device's network.
type Share struct {
	Host     string `json:"host"` // "" = the device itself
	Port     int    `json:"port,omitempty"`
	Share    string `json:"share"`
	Username string `json:"username"`
	Domain   string `json:"domain,omitempty"`
}

// Drive is a cloud drive on the device.
type Drive struct {
	ID         string `json:"id"`
	LocationID string `json:"location_id"`
	Prefix     string `json:"prefix"`
	Mount      string `json:"mount"` // "Z:" or an absolute folder
	ReadOnly   bool   `json:"read_only,omitempty"`
	AllUsers   bool   `json:"all_users"`

	CacheMaxMB     int `json:"cache_max_mb"`
	CacheMinFreeMB int `json:"cache_min_free_mb"`
	CacheAgeH      int `json:"cache_age_h"`
	SaveAfterS     int `json:"save_after_s"`
	FreshS         int `json:"fresh_s"`
}

// Secrets is what Put.Sealed opens to.
type Secrets struct {
	// Tokens by location ID and use: key "<location id>/ro" or "<location id>/rw".
	Tokens map[string]Token `json:"tokens,omitempty"`
	// Shares: SMB passwords by copy ID.
	Shares map[string]string `json:"shares,omitempty"`
}

// Token is a short-lived OAuth2 access token limited to one bucket and prefix.
type Token struct {
	AccessToken string    `json:"access_token"`
	Expires     time.Time `json:"expires"`
}

// TokenKey is the Secrets.Tokens key for a location and use.
func TokenKey(locationID string, write bool) string {
	if write {
		return locationID + "/rw"
	}
	return locationID + "/ro"
}

// PutReply is the client's answer to Put.
type PutReply struct {
	Items []ItemAccept `json:"items"`
}

// ItemAccept says whether the client took an item.
type ItemAccept struct {
	ID string `json:"id"`
	OK bool   `json:"ok"`
	// Refused: "config" (not allowed by the device's settings: [storage] allowed_paths and allowed_buckets, a system
	// or [file-reception] protected folder, [file-reception] enabled = false for anything that writes on the device),
	// "disabled" (storage is off: [storage] enabled = false, or remote commands off without [storage] enabled = true),
	// "unsupported" (e.g. a cloud drive without a usable procy program), "invalid".
	Refused string `json:"refused,omitempty"`
	Message string `json:"message,omitempty"`
}

// NeedSecrets asks for a new put_storage with fresh secrets.
type NeedSecrets struct {
	Reason string `json:"reason"` // "start", "expiring", "rejected"
}

// HeldStorageFull is the HeldReason of a copy that writes to a Full location (upload or two-way): its new and changed
// files wait (deletions and downloads still apply); it resumes on its own when the location is no longer full.
const HeldStorageFull = "storage_full"

// Copy states.
const (
	StateWaiting  = "waiting"  // until the next run or the window opens
	StateScanning = "scanning" // comparing the two sides
	StateCopying  = "copying"
	StateUpToDate = "up_to_date"
	StateHeld     = "held" // safety check stopped the run; needs Continue
	StatePaused   = "paused"
	StateError    = "error"
	StateRefused  = "refused"
)

// Drive states.
const (
	DriveMounted    = "mounted"
	DriveMounting   = "mounting"
	DriveNotMounted = "not_mounted"
	DriveStopping   = "stopping"
)

// Report is the client's status of every item.
type Report struct {
	Copies []CopyStatus  `json:"copies"`
	Drives []DriveStatus `json:"drives"`
	// Features the device supports: "copy", "drive". "drive" only with a usable procy program.
	Features []string `json:"features"`
	// Procy is the version of the procy program next to the client, "" if none was found.
	Procy string `json:"procy,omitempty"`
}

// CopyStatus is one copy's state.
type CopyStatus struct {
	ID    string `json:"id"`
	State string `json:"state"`
	// Held: why ("source_missing", "source_empty", "bucket_empty", "new_index", "too_many_deletes", HeldStorageFull) and how many deletions were
	// planned.
	HeldReason  string `json:"held_reason,omitempty"`
	HeldDeletes int64  `json:"held_deletes,omitempty"`

	LastRunStarted  time.Time `json:"last_run_started,omitzero"`
	LastRunFinished time.Time `json:"last_run_finished,omitzero"` // last run that completed without a fatal error
	NextRun         time.Time `json:"next_run,omitzero"`

	Files int64 `json:"files"` // in sync
	Bytes int64 `json:"bytes"`
	// Work left in the current run.
	PendingFiles int64 `json:"pending_files,omitempty"`
	PendingBytes int64 `json:"pending_bytes,omitempty"`
	BytesPerSec  int64 `json:"bytes_per_sec,omitempty"`

	// Totals since the client started, for metering (the server counts the increase).
	UploadedBytes   int64 `json:"uploaded_bytes"`
	DownloadedBytes int64 `json:"downloaded_bytes"`

	Conflicts int64       `json:"conflicts,omitempty"` // conflict copies made, ever
	Errors    []PathError `json:"errors,omitempty"`    // last run's, at most 20
	Message   string      `json:"message,omitempty"`   // for StateError / StateRefused

	Backup *BackupRun `json:"backup,omitempty"` // of a copy with Backup, once it ran
}

// PathError is a file that could not be copied.
type PathError struct {
	Path    string `json:"path"`
	Message string `json:"message"`
}

// DriveStatus is one cloud drive's state.
type DriveStatus struct {
	ID          string      `json:"id"`
	State       string      `json:"state"`
	Message     string      `json:"message,omitempty"`   // why not mounted, or "only visible to the client's account"
	CacheBytes  int64       `json:"cache_bytes"`         // used by the local cache
	UnsavedN    int64       `json:"unsaved_files"`       // waiting to be uploaded
	UnsavedB    int64       `json:"unsaved_bytes"`       //
	Conflicts   int64       `json:"conflicts,omitempty"` // conflict copies made, ever
	UploadedB   int64       `json:"uploaded_bytes"`      // totals since the client started
	DownloadedB int64       `json:"downloaded_bytes"`    //
	Errors      []PathError `json:"errors,omitempty"`    // recent, at most 20
}
