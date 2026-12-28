package cloudstorage

import (
	"fmt"
	"net/http"
	"net/netip"
	"path"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	errors2 "github.com/pohcee/procy-server/server/api/errors"
	"github.com/pohcee/procy-server/share/storage"
)

// Limits and defaults of the settings (the design's "Using it").
const (
	MaxNameLength   = 100
	MaxPrefixLength = 512
	MaxPathLength   = 1024

	MinIntervalS     = 60
	MaxIntervalS     = 86400
	DefaultIntervalS = 300
	MaxRateKbps      = 10_000_000 // 10 Gbit/s
	MaxSkipPatterns  = 100
	MaxSkipLength    = 256

	DefaultMaxDeletePct = 25

	DefaultCacheMaxMB     = 10240
	MinCacheMaxMB         = 64
	MaxCacheMaxMB         = 16 * 1024 * 1024 // 16 TiB
	DefaultCacheMinFreeMB = 1024
	DefaultCacheAgeH      = 7 * 24
	MaxCacheAgeH          = 365 * 24
	DefaultSaveAfterS     = 5
	MaxSaveAfterS         = 3600
	DefaultFreshS         = 60
	MaxFreshS             = 3600
)

// DefaultSkip are the patterns a copy skips unless it is given others.
func DefaultSkip() []string {
	return []string{"~$*", "*.tmp", "Thumbs.db", "desktop.ini", ".DS_Store"}
}

// ErrCodeInvalid is the error code of a setting that isn't valid (400).
const ErrCodeInvalid = "invalid_storage"

func invalid(field, format string, args ...any) error {
	return errors2.APIError{Message: field + ": " + fmt.Sprintf(format, args...), HTTPStatus: http.StatusBadRequest,
		ErrCode: ErrCodeInvalid}
}

// Validate normalizes l and checks it (not its ID, times or secret).
func (l *Location) Validate() error {
	l.Name = strings.TrimSpace(l.Name)
	if l.Name == "" || utf8.RuneCountInString(l.Name) > MaxNameLength || hasControl(l.Name) {
		return invalid("name", "1 to %d characters", MaxNameLength)
	}
	if l.Kind == "" {
		l.Kind = KindGCS
	}
	if l.Kind != KindGCS {
		return invalid("kind", `only "gcs" (Google Cloud Storage)`)
	}
	l.Bucket = strings.TrimSpace(l.Bucket)
	if err := CheckBucket(l.Bucket); err != nil {
		return invalid("bucket", "%v", err)
	}
	var err error
	if l.Prefix, err = NormalizePrefix(l.Prefix); err != nil {
		return invalid("prefix", "%v", err)
	}
	switch l.Access {
	case storage.AccessKey, storage.AccessDevice, AccessProcy:
	default:
		return invalid("access", `"key" (a service account key kept in the vault), "device" (the device's own Google `+
			`credentials) or "procy" (Procy's account for customers)`)
	}
	if l.AddOnly && l.Access == storage.AccessDevice {
		return invalid("add_only", `not for access "device": devices use their own credentials, which Procy can't limit`)
	}
	return nil
}

var bucketChars = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]*[a-z0-9]$`)

// CheckBucket checks a bucket name by Google's rules: 3 to 63 characters (222 with dots, each part at most 63),
// lower-case letters, digits, dashes, underscores and dots, starting and ending with a letter or digit; not an IP
// address, not starting with "goog", without "google".
func CheckBucket(b string) error {
	switch {
	case b == "":
		return fmt.Errorf("required")
	case len(b) < 3 || len(b) > 222 || (!strings.Contains(b, ".") && len(b) > 63):
		return fmt.Errorf("%q: 3 to 63 characters (222 with dots)", b)
	case !bucketChars.MatchString(b):
		return fmt.Errorf("%q: lower-case letters, digits, dashes, underscores and dots, starting and ending with a letter or digit", b)
	case strings.HasPrefix(b, "goog") || strings.Contains(b, "google") || strings.Contains(b, "g00gle"):
		return fmt.Errorf("%q: Google doesn't allow names that start with \"goog\" or contain \"google\"", b)
	case strings.Contains(b, ".."):
		return fmt.Errorf("%q: two dots in a row", b)
	}
	for _, part := range strings.Split(b, ".") {
		if len(part) > 63 {
			return fmt.Errorf("%q: each part between dots has at most 63 characters", b)
		}
	}
	if _, err := netip.ParseAddr(b); err == nil {
		return fmt.Errorf("%q: not an IP address", b)
	}
	return nil
}

// NormalizePrefix returns a folder in a bucket as stored: "" (the top) or "a/b/" — slashes for backslashes, no
// leading slash, one trailing slash, no empty, "." or ".." parts, no control characters, at most MaxPrefixLength
// bytes.
func NormalizePrefix(p string) (string, error) {
	p = strings.TrimSpace(strings.ReplaceAll(p, `\`, "/"))
	p = strings.Trim(p, "/")
	if p == "" {
		return "", nil
	}
	if hasControl(p) || !utf8.ValidString(p) {
		return "", fmt.Errorf("%q: no control characters", p)
	}
	for _, part := range strings.Split(p, "/") {
		switch part {
		case "":
			return "", fmt.Errorf("%q: an empty folder name (two slashes in a row)", p)
		case ".", "..":
			return "", fmt.Errorf("%q: no %q folders", p, part)
		}
	}
	p += "/"
	if len(p) > MaxPrefixLength {
		return "", fmt.Errorf("at most %d bytes", MaxPrefixLength)
	}
	return p, nil
}

func hasControl(s string) bool {
	return strings.IndexFunc(s, unicode.IsControl) >= 0
}

var (
	driveLetter   = regexp.MustCompile(`^[A-Za-z]:$`)
	windowsAbs    = regexp.MustCompile(`^[A-Za-z]:[\\/]`)
	windowsUNC    = regexp.MustCompile(`^\\\\[^\\/]+[\\/][^\\/]+`)
	hhmm          = regexp.MustCompile(`^([01][0-9]|2[0-3]):[0-5][0-9]$`)
	pathTraversal = regexp.MustCompile(`(^|[\\/])\.\.([\\/]|$)`)
)

// IsDriveLetter reports whether m is a drive letter ("Z:").
func IsDriveLetter(m string) bool { return driveLetter.MatchString(m) }

// checkAbsolute checks an absolute folder on a device: "/…" (Linux, macOS), "C:\…" or "\\host\share\…" (Windows);
// no ".." parts, no control characters.
// trimSeparators drops the trailing slashes of a folder ("/mnt/a/" is "/mnt/a"), not of a root ("/", `D:\`).
func trimSeparators(p string) string {
	for len(p) > 1 && (strings.HasSuffix(p, "/") || strings.HasSuffix(p, `\`)) && !windowsRoot.MatchString(p) {
		p = p[:len(p)-1]
	}
	return p
}

var windowsRoot = regexp.MustCompile(`^[A-Za-z]:[\\/]$`)

func checkAbsolute(p string) error {
	switch {
	case p == "":
		return fmt.Errorf("required")
	case len(p) > MaxPathLength:
		return fmt.Errorf("at most %d bytes", MaxPathLength)
	case hasControl(p) || !utf8.ValidString(p):
		return fmt.Errorf("%q: no control characters", p)
	case !strings.HasPrefix(p, "/") && !windowsAbs.MatchString(p) && !windowsUNC.MatchString(p):
		return fmt.Errorf(`%q: an absolute folder, such as D:\Exports or /srv/exports`, p)
	case pathTraversal.MatchString(p):
		return fmt.Errorf("%q: no \"..\" folders", p)
	}
	return nil
}

// SetDefaults fills in what c leaves out, but for its folder in the location, Skip and MaxDeletePct (0 is a value).
func (c *Copy) SetDefaults() {
	if c.SourceKind == "" {
		c.SourceKind = storage.SourceFolder
	}
	if c.Direction == "" {
		c.Direction = storage.Upload
	}
	if c.Direction == storage.BothWays {
		if c.Conflicts == "" {
			c.Conflicts = storage.ConflictKeepBoth
		}
	} else if c.Deletions == "" {
		c.Deletions = storage.DeletionsKeep
	}
	if c.IntervalS == 0 {
		c.IntervalS = DefaultIntervalS
	}
}

// SetDefaults fills in what d leaves out, but for Mount and CacheMinFreeMB (0 is a value).
func (d *Drive) SetDefaults() {
	if d.CacheMaxMB == 0 {
		d.CacheMaxMB = DefaultCacheMaxMB
	}
	if d.CacheAgeH == 0 {
		d.CacheAgeH = DefaultCacheAgeH
	}
	if d.SaveAfterS == 0 {
		d.SaveAfterS = DefaultSaveAfterS
	}
	if d.FreshS == 0 {
		d.FreshS = DefaultFreshS
	}
}

// maxFolderName is the most characters FolderName leaves.
const maxFolderName = 64

// FolderName is name (of a device) as the name of a folder in a location, that Windows takes too; "" when nothing usable is left.
func FolderName(name string) string {
	name = strings.TrimSpace(strings.Map(func(r rune) rune {
		if strings.ContainsRune(`/\:*?"<>|`, r) || unicode.IsControl(r) || r == utf8.RuneError {
			return '-'
		}
		return r
	}, strings.TrimSpace(name)))
	if r := []rune(name); len(r) > maxFolderName {
		name = strings.TrimSpace(string(r[:maxFolderName]))
	}
	return strings.TrimRight(name, ". ")
}

// Validate normalizes c and checks it (not its ID, client, location or credential, or times). Defaults are the API's
// to fill in.
func (c *Copy) Validate() error {
	if c.LocationID == "" {
		return invalid("location_id", "required")
	}
	switch c.SourceKind {
	case storage.SourceFolder:
		c.SourcePath = strings.TrimSpace(c.SourcePath)
		if err := checkAbsolute(c.SourcePath); err != nil {
			return invalid("source_path", "%v", err)
		}
		if c.CredentialID != 0 {
			return invalid("credential_id", `only for source_kind "share"`)
		}
	case storage.SourceShare:
		p, err := NormalizePrefix(c.SourcePath)
		if err != nil {
			return invalid("source_path", "%v", err)
		}
		c.SourcePath = strings.TrimSuffix(p, "/")
		if c.CredentialID <= 0 {
			return invalid("credential_id", "a saved shared drive (an smb credential of the device) is required")
		}
	default:
		return invalid("source_kind", `"folder" (a folder on the device) or "share" (a saved shared drive)`)
	}
	var err error
	if c.Prefix, err = NormalizePrefix(c.Prefix); err != nil {
		return invalid("prefix", "%v", err)
	}
	switch c.Direction {
	case storage.Upload, storage.Download:
		switch c.Deletions {
		case storage.DeletionsKeep, storage.DeletionsMirror:
		default:
			return invalid("deletions", `"keep" or "mirror"`)
		}
		if c.Conflicts != "" {
			return invalid("conflicts", `only for direction "both"`)
		}
	case storage.BothWays:
		if c.Deletions != "" {
			return invalid("deletions", `not for direction "both": deletions always go both ways`)
		}
		switch c.Conflicts {
		case storage.ConflictKeepBoth, storage.ConflictNewer, storage.ConflictDeviceWins, storage.ConflictBucketWins:
		default:
			return invalid("conflicts", `"keep_both", "newer", "device" or "bucket"`)
		}
	default:
		return invalid("direction", `"upload", "download" or "both"`)
	}
	if c.IntervalS < MinIntervalS || c.IntervalS > MaxIntervalS {
		return invalid("interval_s", "%d to %d seconds", MinIntervalS, MaxIntervalS)
	}
	if (c.WindowFrom == "") != (c.WindowTo == "") {
		return invalid("window_from", "give both window_from and window_to, or neither")
	}
	if c.WindowFrom != "" {
		if !hhmm.MatchString(c.WindowFrom) {
			return invalid("window_from", "%q: HH:MM", c.WindowFrom)
		}
		if !hhmm.MatchString(c.WindowTo) {
			return invalid("window_to", "%q: HH:MM", c.WindowTo)
		}
		if c.WindowFrom == c.WindowTo {
			return invalid("window_to", "the window must not start and end at the same time")
		}
	}
	if c.RateKbps < 0 || c.RateKbps > MaxRateKbps {
		return invalid("rate_kbps", "0 (no limit) to %d", MaxRateKbps)
	}
	if c.Skip == nil {
		c.Skip = []string{}
	}
	if len(c.Skip) > MaxSkipPatterns {
		return invalid("skip", "at most %d patterns", MaxSkipPatterns)
	}
	for i, p := range c.Skip {
		p = strings.TrimSpace(p)
		c.Skip[i] = p
		if err := CheckGlob(p); err != nil {
			return invalid("skip", "%v", err)
		}
	}
	if c.MaxDeletePct < 0 || c.MaxDeletePct > 100 {
		return invalid("max_delete_pct", "0 to 100")
	}
	return nil
}

// CheckGlob checks a skip pattern: a valid path.Match pattern of at most MaxSkipLength bytes.
func CheckGlob(p string) error {
	switch {
	case p == "":
		return fmt.Errorf("an empty pattern")
	case len(p) > MaxSkipLength:
		return fmt.Errorf("%q: at most %d bytes", p, MaxSkipLength)
	case hasControl(p):
		return fmt.Errorf("%q: no control characters", p)
	}
	if _, err := path.Match(p, ""); err != nil {
		return fmt.Errorf("%q: not a valid pattern: %v", p, err)
	}
	return nil
}

// Validate normalizes d and checks it (not its ID, client, location or times). A drive letter is stored in capitals.
func (d *Drive) Validate() error {
	if d.LocationID == "" {
		return invalid("location_id", "required")
	}
	var err error
	if d.Prefix, err = NormalizePrefix(d.Prefix); err != nil {
		return invalid("prefix", "%v", err)
	}
	d.Mount = trimSeparators(strings.TrimSpace(d.Mount))
	if IsDriveLetter(d.Mount) {
		d.Mount = strings.ToUpper(d.Mount)
	} else if err := checkAbsolute(d.Mount); err != nil {
		return invalid("mount", `%v; or a drive letter such as "Z:"`, err)
	} else if strings.HasPrefix(d.Mount, `\\`) {
		return invalid("mount", "%q: a folder on the device, not a network path", d.Mount)
	}
	switch {
	case d.CacheMaxMB < MinCacheMaxMB || d.CacheMaxMB > MaxCacheMaxMB:
		return invalid("cache_max_mb", "%d to %d", MinCacheMaxMB, MaxCacheMaxMB)
	case d.CacheMinFreeMB < 0 || d.CacheMinFreeMB > MaxCacheMaxMB:
		return invalid("cache_min_free_mb", "0 to %d", MaxCacheMaxMB)
	case d.CacheAgeH < 1 || d.CacheAgeH > MaxCacheAgeH:
		return invalid("cache_age_h", "1 to %d hours", MaxCacheAgeH)
	case d.SaveAfterS < 0 || d.SaveAfterS > MaxSaveAfterS:
		return invalid("save_after_s", "0 to %d seconds", MaxSaveAfterS)
	case d.FreshS < 0 || d.FreshS > MaxFreshS:
		return invalid("fresh_s", "0 to %d seconds", MaxFreshS)
	}
	return nil
}
