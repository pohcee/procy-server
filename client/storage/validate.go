package storage

import (
	"errors"
	"fmt"
	"path"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/pohcee/procy-server/share/clientconfig"
	"github.com/pohcee/procy-server/share/storage"
)

// Refusal reasons of storage.ItemAccept.
const (
	RefusedConfig      = "config"
	RefusedDisabled    = "disabled"
	RefusedUnsupported = "unsupported"
	RefusedInvalid     = "invalid"
)

// MinInterval and MaxInterval bound a copy's interval_s.
const (
	MinInterval = time.Minute
	MaxInterval = 24 * time.Hour
)

// MinSettle and MaxSettle bound a backup's settle_s; MaxPatternParts its pattern.
const (
	MinSettle       = time.Minute
	MaxSettle       = 24 * time.Hour
	MaxPatternParts = 4
)

// invalid is an item the client can't use as sent.
type invalid struct{ error }

func invalidf(format string, a ...any) error { return invalid{fmt.Errorf(format, a...)} }

// refusal turns an item's error into its ItemAccept.
func refusal(id string, err error) storage.ItemAccept {
	if err == nil {
		return storage.ItemAccept{ID: id, OK: true}
	}
	a := storage.ItemAccept{ID: id, Refused: RefusedInvalid, Message: err.Error()}
	switch {
	case errors.Is(err, errNotAllowed):
		a.Refused = RefusedConfig
	case errors.Is(err, errUnsupported):
		a.Refused = RefusedUnsupported
	}
	return a
}

var errUnsupported = errors.New("unsupported")

func checkLocation(l storage.Location, r rules) error {
	if l.Kind != "gcs" {
		return invalidf("storage kind %q isn't known to this client", l.Kind)
	}
	if !clientconfig.ValidBucketName(l.Bucket) {
		return invalidf("%q isn't a bucket name", l.Bucket)
	}
	if err := checkPrefix(l.Prefix); err != nil {
		return err
	}
	if l.Access != storage.AccessKey && l.Access != storage.AccessDevice {
		return invalidf("access %q isn't known to this client", l.Access)
	}
	return r.bucket(l.Bucket)
}

// checkPrefix: "" or a slash path ending with "/", without empty, . or .. parts.
func checkPrefix(p string) error {
	if p == "" {
		return nil
	}
	if !strings.HasSuffix(p, "/") || strings.HasPrefix(p, "/") {
		return invalidf("folder %q in the bucket must end with / and not start with it", p)
	}
	for part := range strings.SplitSeq(strings.TrimSuffix(p, "/"), "/") {
		if part == "" || part == "." || part == ".." {
			return invalidf("folder %q in the bucket has an empty, . or .. part", p)
		}
	}
	return nil
}

func checkCopy(c storage.Copy, locs map[string]storage.Location, r rules) error {
	if !safeID.MatchString(c.ID) {
		return invalidf("id %q can't be used", c.ID)
	}
	loc, ok := locs[c.LocationID]
	if !ok {
		return invalidf("storage location %q isn't in the request", c.LocationID)
	}
	if err := checkLocation(loc, r); err != nil {
		return err
	}
	if err := checkPrefix(c.Prefix); err != nil {
		return err
	}
	switch c.Direction {
	case storage.Upload, storage.Download:
		if c.Deletions != "" && c.Deletions != storage.DeletionsKeep && c.Deletions != storage.DeletionsMirror {
			return invalidf("deletions %q isn't known to this client", c.Deletions)
		}
	case storage.BothWays:
		switch c.Conflicts {
		case "", storage.ConflictKeepBoth, storage.ConflictNewer, storage.ConflictDeviceWins, storage.ConflictBucketWins:
		default:
			return invalidf("conflicts %q isn't known to this client", c.Conflicts)
		}
	default:
		return invalidf("direction %q isn't known to this client", c.Direction)
	}
	if c.Direction != storage.Upload && r.noReceive {
		return fmt.Errorf("%w: this device doesn't take files ([file-reception] enabled = false), so a copy from the "+
			"bucket to it (download or both ways) can't be used", errNotAllowed)
	}
	if c.Backup != nil {
		// a backup runs only when asked: its interval and window aren't used
		if err := checkBackup(c); err != nil {
			return err
		}
	} else if iv := time.Duration(c.IntervalS) * time.Second; iv < MinInterval || iv > MaxInterval {
		return invalidf("interval_s %d: from %d to %d", c.IntervalS, int(MinInterval.Seconds()), int(MaxInterval.Seconds()))
	}
	if (c.WindowFrom == "") != (c.WindowTo == "") {
		return invalidf("a window needs window_from and window_to")
	}
	if c.WindowFrom != "" {
		if _, err := parseClock(c.WindowFrom); err != nil {
			return err
		}
		if _, err := parseClock(c.WindowTo); err != nil {
			return err
		}
	}
	if c.RateKbps < 0 {
		return invalidf("rate_kbps %d", c.RateKbps)
	}
	if c.MaxDeletePct < 0 || c.MaxDeletePct > 100 {
		return invalidf("max_delete_pct %d: from 0 to 100", c.MaxDeletePct)
	}
	for _, s := range c.Skip {
		if _, err := path.Match(s, ""); err != nil || s == "" {
			return invalidf("skip pattern %q can't be used", s)
		}
	}
	return checkSource(c, r)
}

// checkBackup checks what a backup adds to a copy: it uploads from a folder and keeps what it uploaded.
func checkBackup(c storage.Copy) error {
	b := c.Backup
	if c.SourceKind != storage.SourceFolder || c.Direction != storage.Upload ||
		c.Deletions != "" && c.Deletions != storage.DeletionsKeep {
		return invalidf("a backup uploads from a folder on the device and keeps what it uploaded")
	}
	if s := time.Duration(b.SettleS) * time.Second; s < MinSettle || s > MaxSettle {
		return invalidf("settle_s %d: from %d to %d", b.SettleS, int(MinSettle.Seconds()), int(MaxSettle.Seconds()))
	}
	parts := strings.Split(b.Pattern, "/")
	if len(parts) > MaxPatternParts {
		return invalidf("pattern %q has more than %d parts", b.Pattern, MaxPatternParts)
	}
	for _, p := range parts {
		if _, err := path.Match(p, ""); err != nil || p == "" || p == "." || p == ".." {
			return invalidf("pattern %q can't be used", b.Pattern)
		}
	}
	return nil
}

// checkSource checks a copy's folder or shared drive.
func checkSource(c storage.Copy, r rules) error {
	switch c.SourceKind {
	case storage.SourceFolder:
		if c.Share != nil {
			return invalidf("a folder source has no share")
		}
		if !filepath.IsAbs(c.SourcePath) {
			return invalidf("%q isn't an absolute path on this device", c.SourcePath)
		}
		return r.folder(c.SourcePath, c.Direction != storage.Upload)
	case storage.SourceShare:
		s := c.Share
		if s == nil || s.Share == "" || strings.ContainsAny(s.Share, `\/`) || s.Username == "" {
			return invalidf("a shared drive needs a share name and a username")
		}
		if s.Share == "." || s.Share == ".." || s.Host == "." || s.Host == ".." {
			return invalidf("%q isn't a share", s.Share)
		}
		if strings.ContainsAny(s.Host, `\/ `) || s.Port < 0 || s.Port > 65535 {
			return invalidf("%q:%d isn't a host and port", s.Host, s.Port)
		}
		for part := range strings.FieldsFuncSeq(c.SourcePath, func(r rune) bool { return r == '/' || r == '\\' }) {
			if part == "." || part == ".." {
				return invalidf("folder %q in the share has a . or .. part", c.SourcePath)
			}
		}
		host := s.Host
		if host == "" {
			host = "localhost"
		}
		return r.share(host, s.Share, c.SourcePath)
	}
	return invalidf("source kind %q isn't known to this client", c.SourceKind)
}

func checkDrive(d storage.Drive, locs map[string]storage.Location, r rules) error {
	if !safeID.MatchString(d.ID) {
		return invalidf("id %q can't be used", d.ID)
	}
	loc, ok := locs[d.LocationID]
	if !ok {
		return invalidf("storage location %q isn't in the request", d.LocationID)
	}
	if err := checkLocation(loc, r); err != nil {
		return err
	}
	if err := checkPrefix(d.Prefix); err != nil {
		return err
	}
	switch {
	case isLetter(d.Mount):
		if runtime.GOOS != "windows" {
			return invalidf("a drive letter is only for Windows; give a folder")
		}
	case !filepath.IsAbs(d.Mount):
		return invalidf("%q isn't a drive letter or an absolute folder", d.Mount)
	}
	if !d.ReadOnly && r.noReceive {
		return fmt.Errorf("%w: this device doesn't take files ([file-reception] enabled = false), so a cloud drive "+
			"can only be read-only", errNotAllowed)
	}
	if d.CacheMaxMB < 0 || d.CacheMinFreeMB < 0 || d.CacheAgeH < 0 || d.SaveAfterS < 0 || d.FreshS < 0 {
		return invalidf("cache settings can't be negative")
	}
	return r.folder(d.Mount, true) // a mount hides what the folder holds
}

// parseClock parses "HH:MM" into minutes after midnight.
func parseClock(s string) (int, error) {
	t, err := time.Parse("15:04", s)
	if err != nil || len(s) != 5 {
		return 0, invalidf("%q isn't a time of day (HH:MM)", s)
	}
	return t.Hour()*60 + t.Minute(), nil
}
