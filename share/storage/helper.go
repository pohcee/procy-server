package storage

// The device client (rport) runs one `procy storage drive` per cloud drive and talks to it in JSON lines: one
// HelperMessage per line on the helper's stdin (from rport) and stdout (from the helper). Stderr is the helper's log.
// `procy storage capabilities` prints HelperCapabilities as JSON and exits 0; rport uses it to find a usable helper.

// HelperVersion is the version of this helper protocol.
const HelperVersion = 1

// Helper message types.
const (
	HelperConfig = "config" // rport → helper: HelperMessage.Drive and .Location; first message, then on change
	HelperToken  = "token"  // rport → helper: HelperMessage.Token (AccessKey locations)
	HelperStop   = "stop"   // rport → helper: upload what waits (up to DeadlineS seconds), unmount, exit 0
	HelperStatus = "status" // helper → rport: HelperMessage.Status, every 10 s and on change
)

// HelperMessage is one line of the helper protocol.
type HelperMessage struct {
	Type              string       `json:"type"`
	Drive             *Drive       `json:"drive,omitempty"`
	Location          *Location    `json:"location,omitempty"`
	CacheDir          string       `json:"cache_dir,omitempty"`          // with config: where the helper keeps its cache
	GoogleCredentials string       `json:"google_credentials,omitempty"` // with config, AccessDevice: key file path or ""
	Token             *Token       `json:"token,omitempty"`
	DeadlineS         int          `json:"deadline_s,omitempty"`
	Status            *DriveStatus `json:"status,omitempty"`
}

// HelperCapabilities is what `procy storage capabilities` prints.
type HelperCapabilities struct {
	Version  int      `json:"version"`  // HelperVersion
	Procy    string   `json:"procy"`    // the program's version
	Features []string `json:"features"` // "drive" where mounting works on this platform
}
