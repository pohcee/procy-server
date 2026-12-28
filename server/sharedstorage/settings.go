package sharedstorage

import (
	"context"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/pohcee/procy-server/server/cloudstorage"
	"github.com/pohcee/procy-server/share/storage"
	"github.com/pohcee/procy-server/share/tenant"
)

// MaxNameLength bounds the name of shared storage.
const MaxNameLength = 100

// Update is what an administrator sets (PUT /shared-storage).
type Update struct {
	Enabled    bool   `json:"enabled"`
	Name       string `json:"name"`
	Place      string `json:"place"`
	LocationID string `json:"location_id"`
	Folder     string `json:"folder"`
	// Confirm: the administrator saw what changing the place affects (PlaceChange).
	Confirm bool `json:"confirm"`
}

// PlaceChange is what moving shared storage to another place affects: nothing is moved; copies start again in the
// new place (with a fresh index), drives and sessions get it with their next token.
type PlaceChange struct {
	Copies   int `json:"copies"`
	Drives   int `json:"drives"`
	Sessions int `json:"sessions"`
	// SchedulesProcyDeletion: shared storage leaves Procy storage, whose folder is deleted after 30 days unless
	// Procy storage is chosen again before then.
	SchedulesProcyDeletion bool `json:"schedules_procy_deletion"`
}

// ConfirmError: the place changes and Update.Confirm wasn't set (409 confirm_place_change).
type ConfirmError struct {
	PlaceChange
}

func (e *ConfirmError) Error() string {
	return "changing where shared storage is affects copies, drives and open sessions: confirm it"
}

// Changed says what an update changed, for the audit log and the devices.
type Changed struct {
	Old, New Settings
	// Moved: the place changed (or shared storage was turned on or off).
	Moved bool
}

// Set stores u for the organization, by username: a place change needs u.Confirm (else a *ConfirmError with what it
// affects). Leaving Procy storage (another place, or turning shared storage off) schedules the deletion of the
// organization's Procy storage folder; choosing it again cancels that. Devices that use shared storage get their
// settings again when the place or the switch changed.
func (s *Service) Set(ctx context.Context, u Update, username string) (*Changed, error) {
	tid, err := tenant.FromContext(ctx)
	if err != nil {
		return nil, err
	}
	old, err := s.Settings(ctx)
	if err != nil {
		return nil, err
	}
	next, err := s.validate(ctx, tid, u, old)
	if err != nil {
		return nil, err
	}
	wasProcy := old.Enabled && old.Place == PlaceProcy
	isProcy := next.Enabled && next.Place == PlaceProcy
	if old.Place != PlaceNone && !old.SamePlace(next) && !u.Confirm {
		pc, err := s.placeChange(ctx, wasProcy && !isProcy)
		if err != nil {
			return nil, err
		}
		return nil, &ConfirmError{PlaceChange: pc}
	}
	now := s.o.Now().UTC()
	next.CreatedAt, next.CreatedBy = old.CreatedAt, old.CreatedBy
	if next.CreatedBy == "" {
		next.CreatedAt, next.CreatedBy = now, username
	}
	next.UpdatedAt, next.UpdatedBy = now, username
	switch {
	case !next.Enabled && old.Enabled:
		next.OffSince = &now
	case !next.Enabled:
		next.OffSince = old.OffSince
	default:
		next.OffSince = nil
	}
	// choosing Procy storage again cancels its deletion before anything is saved (a failed cancel must not leave a
	// deletion pending under live data); leaving it schedules the deletion only once the move is saved
	procy := s.o.Procy != nil
	if procy && isProcy && !wasProcy {
		if err := s.o.Procy.CancelDeletion(ctx, tid); err != nil {
			return nil, fmt.Errorf("canceling the deletion of the Procy storage folder: %w", err)
		}
	}
	if err := s.o.Store.SaveSettings(ctx, &next); err != nil {
		return nil, err
	}
	if procy && wasProcy && !isProcy {
		// the change is saved: it succeeds (audited, devices told); the hourly measuring of Procy storage schedules
		// the deletion of a folder nobody uses
		if err := s.o.Procy.ScheduleDeletion(ctx, tid); err != nil {
			s.o.Log.Errorf("shared storage of %s left Procy storage: scheduling the deletion of its folder: %v "+
				"(the hourly job schedules it)", tid, err)
		}
	}
	c := &Changed{Old: old, New: next, Moved: old.Enabled != next.Enabled || !old.SamePlace(next)}
	if c.Moved {
		s.o.Changed(ctx)
	}
	return c, nil
}

// validate returns the settings u makes of old.
func (s *Service) validate(ctx context.Context, tid tenant.ID, u Update, old Settings) (Settings, error) {
	next := Settings{Enabled: u.Enabled, Name: strings.TrimSpace(u.Name), Place: u.Place, Folder: u.Folder}
	if next.Name == "" {
		next.Name = DefaultName
	}
	if utf8.RuneCountInString(next.Name) > MaxNameLength || hasControl(next.Name) {
		return Settings{}, invalid("name: at most %d characters, no control characters", MaxNameLength)
	}
	folder, err := NormalizeFolder(u.Folder)
	if err != nil {
		return Settings{}, invalid("folder %v", err)
	}
	next.Folder = folder
	switch next.Place {
	case PlaceNone:
		if next.Enabled {
			return Settings{}, invalid("place: choose where shared storage is (procy or location) to turn it on")
		}
		next.Folder = ""
	case PlaceProcy:
		if s.o.Procy == nil {
			return Settings{}, invalid("place: this server doesn't offer Procy storage")
		}
		// keeping Procy storage while the operator turned it off is allowed (e.g. renaming); choosing it isn't
		if old.Place != PlaceProcy || (next.Enabled && !old.Enabled) {
			on, err := s.procyEnabled(ctx, tid)
			if err != nil {
				return Settings{}, err
			}
			if !on {
				return Settings{}, ErrProcyOff
			}
		}
	case PlaceLocation:
		l, err := s.o.Locations.GetLocation(ctx, u.LocationID)
		if err != nil {
			return Settings{}, err
		}
		if l == nil {
			return Settings{}, invalid("location_id: no such storage location")
		}
		if l.Access != storage.AccessKey {
			return Settings{}, invalid("location_id: shared storage needs a location with a service account key: " +
				"people's computers can't use a device's own Google access")
		}
		if l.AddOnly {
			return Settings{}, invalid("location_id: shared storage can't be in an add-only location: people replace " +
				"and delete files there")
		}
		next.LocationID = l.ID
		if err := s.checkLocationOverlap(ctx, l, next.Folder); err != nil {
			return Settings{}, err
		}
	default:
		return Settings{}, invalid(`place: "procy" or "location"`)
	}
	return next, nil
}

// checkLocationOverlap returns a *cloudstorage.PrefixOverlapError when copies or drives of location l use folder,
// one inside it or one around it, and write (shared storage writes everywhere in its folder), or when another
// location of the organization is in the same bucket at that folder, inside it or around it (people with access to
// shared storage would reach its files, and its copies delete theirs).
func (s *Service) checkLocationOverlap(ctx context.Context, l *cloudstorage.Location, folder string) error {
	others, err := LocationPlacements(ctx, s.o.Locations, l.ID)
	if err != nil {
		return err
	}
	if err := cloudstorage.CheckOverlap(cloudstorage.Placement{Use: SharedUse, Prefix: folder, Writes: true}, others); err != nil {
		return err
	}
	return s.bucketOverlap(ctx, l.Bucket, l.Prefix+folder, l.ID)
}

// bucketOverlap returns a *cloudstorage.PrefixOverlapError naming the locations (but except) in bucket whose folder
// is root, inside it or around it.
func (s *Service) bucketOverlap(ctx context.Context, bucket, root, except string) error {
	locs, err := s.o.Locations.ListLocations(ctx)
	if err != nil {
		return err
	}
	var used []cloudstorage.Use
	for _, o := range locs {
		if o.ID != except && o.Bucket == bucket && cloudstorage.PrefixesOverlap(o.Prefix, root) {
			used = append(used, cloudstorage.Use{Kind: "location", ID: o.ID})
		}
	}
	if len(used) > 0 {
		return &cloudstorage.PrefixOverlapError{UsedBy: used}
	}
	return nil
}

// OverlapsShared returns a *cloudstorage.PrefixOverlapError (used by SharedUse) when location l, another than the one
// shared storage is in, is in the same bucket at shared storage's folder, inside it or around it.
func (s *Service) OverlapsShared(ctx context.Context, l cloudstorage.Location) error {
	st, err := s.Settings(ctx)
	if err != nil || st.Place != PlaceLocation || st.LocationID == l.ID {
		return err
	}
	in, err := s.o.Locations.GetLocation(ctx, st.LocationID)
	if err != nil || in == nil {
		return err
	}
	if in.Bucket == l.Bucket && cloudstorage.PrefixesOverlap(l.Prefix, in.Prefix+st.Folder) {
		return &cloudstorage.PrefixOverlapError{UsedBy: []cloudstorage.Use{SharedUse}}
	}
	return nil
}

// SharedUse is shared storage as a user of a location's folder (in a 409 prefix_overlap or location_in_use).
var SharedUse = cloudstorage.Use{Kind: "shared_storage", ID: cloudstorage.SharedID}

// LocationPlacements are the copies and drives of location id.
func LocationPlacements(ctx context.Context, locs Locations, id string) ([]cloudstorage.Placement, error) {
	var out []cloudstorage.Placement
	copies, err := locs.ListCopies(ctx, "")
	if err != nil {
		return nil, err
	}
	for i := range copies {
		if copies[i].LocationID == id {
			out = append(out, cloudstorage.PlacementOfCopy(&copies[i]))
		}
	}
	drives, err := locs.ListDrives(ctx, "")
	if err != nil {
		return nil, err
	}
	for i := range drives {
		if drives[i].LocationID == id {
			out = append(out, cloudstorage.PlacementOfDrive(&drives[i]))
		}
	}
	return out, nil
}

// placeChange counts what a place change affects.
func (s *Service) placeChange(ctx context.Context, leavesProcy bool) (PlaceChange, error) {
	pc := PlaceChange{SchedulesProcyDeletion: leavesProcy && s.o.Procy != nil}
	uses, err := s.o.Locations.LocationUses(ctx, cloudstorage.SharedID)
	if err != nil {
		return pc, err
	}
	for _, u := range uses {
		switch u.Kind {
		case cloudstorage.KindCopy:
			pc.Copies++
		case cloudstorage.KindDrive:
			pc.Drives++
		}
	}
	sessions, err := s.OpenSessions(ctx, "")
	if err != nil {
		return pc, err
	}
	for _, sess := range sessions {
		if !sess.Stale {
			pc.Sessions++
		}
	}
	return pc, nil
}

// UsesLocation reports whether shared storage is on in location id: then the location can't be deleted, nor its
// bucket or folder changed.
func (s *Service) UsesLocation(ctx context.Context, id string) (bool, error) {
	st, err := s.Settings(ctx)
	if err != nil {
		return false, err
	}
	return st.Enabled && st.Place == PlaceLocation && st.LocationID == id, nil
}

// OverlapsLocation returns a *cloudstorage.PrefixOverlapError (used by SharedUse) when p, an item of location id,
// overlaps the folder of shared storage there and one of the two writes (shared storage always does).
func (s *Service) OverlapsLocation(ctx context.Context, id string, p cloudstorage.Placement) error {
	st, err := s.Settings(ctx)
	if err != nil {
		return err
	}
	if st.Place != PlaceLocation || st.LocationID != id {
		return nil
	}
	return cloudstorage.CheckOverlap(p, []cloudstorage.Placement{{Use: SharedUse, Prefix: st.Folder, Writes: true}})
}

// SetRules replaces the organization's rules: normalized, and refused with a *TooManyRulesError when any of users
// would get more than MaxGrants folders. It returns the rules as stored and those before.
func (s *Service) SetRules(ctx context.Context, rules []Rule, users []UserGroups) (stored, old []Rule, err error) {
	rules, err = NormalizeRules(rules)
	if err != nil {
		return nil, nil, err
	}
	if err := CheckRules(rules, users); err != nil {
		return nil, nil, err
	}
	old, err = s.o.Store.ListRules(ctx)
	if err != nil {
		return nil, nil, err
	}
	for i := range rules {
		rules[i].ID = ""
	}
	if err := s.o.Store.ReplaceRules(ctx, rules); err != nil {
		return nil, nil, err
	}
	return rules, old, nil
}

// Rules lists the organization's rules.
func (s *Service) Rules(ctx context.Context) ([]Rule, error) {
	return s.o.Store.ListRules(ctx)
}

func hasControl(s string) bool {
	return strings.IndexFunc(s, func(r rune) bool { return r < 0x20 || r == 0x7f }) >= 0
}
