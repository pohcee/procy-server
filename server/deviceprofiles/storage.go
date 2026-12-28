package deviceprofiles

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"path"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"

	errors2 "github.com/pohcee/procy-server/server/api/errors"
	"github.com/pohcee/procy-server/server/cgroups"
	"github.com/pohcee/procy-server/server/clients/clientdata"
	"github.com/pohcee/procy-server/server/cloudstorage"
	"github.com/pohcee/procy-server/share/storage"
	"github.com/pohcee/procy-server/share/tenant"
)

// Limits of the storage of a profile.
const (
	MaxCopies = 20
	MaxDrives = 20
	// maxItemPrefix leaves room for a device's folder in cloudstorage.MaxPrefixLength.
	maxItemPrefix = 200
	// maxFolders is how many folders are tried for a device: "x", "x 2" … "x 100".
	maxFolders = 100
)

// DeviceFolder in a prefix is the device's own folder: its name when the copy or drive is made. It stays that folder.
const DeviceFolder = "{device}"

// Storage is the cloud storage that each device of a profile gets: a copy or drive (server/cloudstorage) of each.
type Storage struct {
	Copies []StorageCopy  `json:"copies"`
	Drives []StorageDrive `json:"drives"`
}

// lists makes lists of what isn't there.
func (s *Storage) lists() {
	if s.Copies == nil {
		s.Copies = []StorageCopy{}
	}
	if s.Drives == nil {
		s.Drives = []StorageDrive{}
	}
}

// Empty reports whether there is neither a copy nor a drive.
func (s *Storage) Empty() bool { return len(s.Copies) == 0 && len(s.Drives) == 0 }

// StorageCopy is a copy of a folder that each device has (cloudstorage.Copy, of SourceFolder). What is left out gets
// the defaults of copies.
type StorageCopy struct {
	// ID stays the same for as long as the profile has it: the copies made of it follow its changes.
	ID         string `json:"id"`
	LocationID string `json:"location_id"`
	SourcePath string `json:"source_path"`
	// Prefix may have DeviceFolder as one of its folders, and must when the copy writes to the location.
	Prefix       string    `json:"prefix"`
	Direction    string    `json:"direction"`
	Deletions    string    `json:"deletions"`
	Conflicts    string    `json:"conflicts"`
	IntervalS    int       `json:"interval_s"`
	WindowFrom   string    `json:"window_from"`
	WindowTo     string    `json:"window_to"`
	RateKbps     int       `json:"rate_kbps"`
	Skip         *[]string `json:"skip"`
	MaxDeletePct *int      `json:"max_delete_pct"`
}

// StorageDrive is a cloud drive (cloudstorage.Drive).
type StorageDrive struct {
	ID         string `json:"id"`
	LocationID string `json:"location_id"`
	Prefix     string `json:"prefix"` // as of a StorageCopy
	// Mount is a drive letter or a folder; "" the first free drive letter from Z: down, on Windows devices only.
	Mount          string `json:"mount"`
	ReadOnly       bool   `json:"read_only"`
	CacheMaxMB     int    `json:"cache_max_mb"`
	CacheMinFreeMB *int   `json:"cache_min_free_mb"`
	CacheAgeH      int    `json:"cache_age_h"`
	SaveAfterS     int    `json:"save_after_s"`
	FreshS         int    `json:"fresh_s"`
	AllUsers       *bool  `json:"all_users"`
}

func ownFolder(prefix string) bool { return slices.Contains(strings.Split(prefix, "/"), DeviceFolder) }

func inFolder(prefix, folder string) string {
	parts := strings.Split(prefix, "/")
	for i := range parts {
		if parts[i] == DeviceFolder {
			parts[i] = folder
		}
	}
	return strings.Join(parts, "/")
}

// validate normalizes s, fills in the defaults, gives new entries their IDs and checks them.
func (s *Storage) validate() error {
	s.lists()
	if len(s.Copies) > MaxCopies || len(s.Drives) > MaxDrives {
		return badRequest("invalid_storage", "a device profile can have at most %d copies and %d cloud drives", MaxCopies, MaxDrives)
	}
	ids := map[string]bool{}
	check := func(what string, i int, id *string, prefix string, writes bool, err error) error {
		var ae errors2.APIError
		if errors.As(err, &ae) {
			return badRequest("invalid_storage", "storage.%s[%d]: %s", what, i, ae.Message)
		}
		if err != nil {
			return err
		}
		if *id == "" {
			*id = uuid.NewString()
		}
		if _, err := uuid.Parse(*id); err != nil || ids[*id] {
			return badRequest("invalid_storage", "storage.%s[%d]: id: leave it out for a new one", what, i)
		}
		ids[*id] = true
		switch n := strings.Count(prefix, DeviceFolder); {
		case len(prefix) > maxItemPrefix:
			return badRequest("invalid_storage", "storage.%s[%d]: prefix: at most %d bytes", what, i, maxItemPrefix)
		case n > 1 || n == 1 && !ownFolder(prefix):
			return badRequest("invalid_storage", "storage.%s[%d]: prefix: %s once, as the whole name of a folder", what, i, DeviceFolder)
		case n == 0 && writes:
			return badRequest("device_folder", "storage.%s[%d]: prefix: %s must be one of its folders, so that each device writes to "+
				"a folder of its own", what, i, DeviceFolder)
		}
		return nil
	}
	s.Copies, s.Drives = slices.Clone(s.Copies), slices.Clone(s.Drives)
	for i := range s.Copies {
		e := &s.Copies[i]
		c := e.copy()
		err := c.Validate()
		if err := check("copies", i, &e.ID, c.Prefix, c.Writes(), err); err != nil {
			return err
		}
		*e = StorageCopy{ID: e.ID, LocationID: c.LocationID, SourcePath: c.SourcePath, Prefix: c.Prefix, Direction: c.Direction,
			Deletions: c.Deletions, Conflicts: c.Conflicts, IntervalS: c.IntervalS, WindowFrom: c.WindowFrom, WindowTo: c.WindowTo,
			RateKbps: c.RateKbps, Skip: &c.Skip, MaxDeletePct: &c.MaxDeletePct}
	}
	for i := range s.Drives {
		e := &s.Drives[i]
		d := e.drive()
		auto := strings.TrimSpace(e.Mount) == ""
		if auto {
			d.Mount = "Z:" // any, for the check
		}
		err := d.Validate()
		if err := check("drives", i, &e.ID, d.Prefix, d.Writes(), err); err != nil {
			return err
		}
		if auto {
			d.Mount = ""
		}
		*e = StorageDrive{ID: e.ID, LocationID: d.LocationID, Prefix: d.Prefix, Mount: d.Mount, ReadOnly: d.ReadOnly,
			CacheMaxMB: d.CacheMaxMB, CacheMinFreeMB: &d.CacheMinFreeMB, CacheAgeH: d.CacheAgeH, SaveAfterS: d.SaveAfterS,
			FreshS: d.FreshS, AllUsers: &d.AllUsers}
	}
	return nil
}

func (e *StorageCopy) copy() cloudstorage.Copy {
	c := cloudstorage.Copy{LocationID: e.LocationID, SourceKind: storage.SourceFolder, SourcePath: e.SourcePath, Prefix: e.Prefix,
		Direction: e.Direction, Deletions: e.Deletions, Conflicts: e.Conflicts, IntervalS: e.IntervalS, WindowFrom: e.WindowFrom,
		WindowTo: e.WindowTo, RateKbps: e.RateKbps, Skip: cloudstorage.DefaultSkip(), MaxDeletePct: cloudstorage.DefaultMaxDeletePct}
	if e.Skip != nil {
		c.Skip = slices.Clone(*e.Skip)
	}
	if e.MaxDeletePct != nil {
		c.MaxDeletePct = *e.MaxDeletePct
	}
	c.SetDefaults()
	return c
}

func (e *StorageDrive) drive() cloudstorage.Drive {
	d := cloudstorage.Drive{LocationID: e.LocationID, Prefix: e.Prefix, Mount: e.Mount, ReadOnly: e.ReadOnly, CacheMaxMB: e.CacheMaxMB,
		CacheMinFreeMB: cloudstorage.DefaultCacheMinFreeMB, CacheAgeH: e.CacheAgeH, SaveAfterS: e.SaveAfterS, FreshS: e.FreshS,
		AllUsers: e.AllUsers == nil || *e.AllUsers}
	if e.CacheMinFreeMB != nil {
		d.CacheMinFreeMB = *e.CacheMinFreeMB
	}
	d.SetDefaults()
	return d
}

// Why a device doesn't have a copy or drive, or not the one the profile says (besides ProblemPending).
const (
	ProblemNoLocation = "no_location"  // the storage location was deleted, or shared storage is off
	ProblemFolder     = "folder_used"  // another copy or drive uses the folder in the location, and one of them writes
	ProblemMount      = "mount_taken"  // another cloud drive of the device has the drive letter or folder
	ProblemNoLetter   = "no_letter"    // no drive letter is free, or the device isn't a Windows one and mount is ""
	ProblemSystem     = "wrong_system" // a Windows path for another device, or the other way round
	// ProblemUnsupported: it has it, but its client doesn't take cloud storage (the API says it, not this package).
	ProblemUnsupported = "unsupported"
)

// StorageDevice is what became of a profile's copy or drive for one device.
type StorageDevice struct {
	ProfileID string `json:"-"`
	Kind      string `json:"kind"` // cloudstorage.KindCopy or KindDrive
	// ItemID is the profile's copy or drive; ID the device's (/clients/{id}/storage), "" without one.
	ItemID   string `json:"item_id"`
	ClientID string `json:"client_id"`
	ID       string `json:"id"`
	Prefix   string `json:"prefix"`
	Mount    string `json:"mount"`   // of a drive
	Problem  string `json:"problem"` // "": none
}

// item is a copy or a drive of a device: one of the two.
type item struct {
	copy  *cloudstorage.Copy
	drive *cloudstorage.Drive
}

type itemKey struct{ profile, kind, item, client string }

func (i item) mark() *cloudstorage.ProfileMark {
	if i.copy != nil {
		return &i.copy.ProfileMark
	}
	return &i.drive.ProfileMark
}

func (i item) placement() cloudstorage.Placement {
	if i.copy != nil {
		return cloudstorage.PlacementOfCopy(i.copy)
	}
	return cloudstorage.PlacementOfDrive(i.drive)
}

func (i item) id() string       { return i.placement().ID }
func (i item) clientID() string { return i.placement().ClientID }

func (i item) location() string {
	if i.copy != nil {
		return i.copy.LocationID
	}
	return i.drive.LocationID
}

func (i item) updatedAt() time.Time {
	if i.copy != nil {
		return i.copy.UpdatedAt
	}
	return i.drive.UpdatedAt
}

func (i item) key() itemKey {
	m := i.mark()
	return itemKey{m.ProfileID, i.placement().Kind, m.ProfileItemID, i.clientID()}
}

func (i item) setPrefix(p, folder string) {
	if i.copy != nil {
		i.copy.Prefix = p
	} else {
		i.drive.Prefix = p
	}
	i.mark().ProfileFolder = folder
}

// path is the folder on the device ("" for a drive letter that is still to be found).
func (i item) path() string {
	if i.copy != nil {
		return i.copy.SourcePath
	}
	return i.drive.Mount
}

// same reports whether two items of a device are the same but for what people do with one (pause, run now).
func (i item) same(o item) bool {
	if i.copy != nil {
		a, b := *i.copy, *o.copy
		if !slices.Equal(a.Skip, b.Skip) {
			return false
		}
		return a.LocationID == b.LocationID && a.SourceKind == b.SourceKind && a.SourcePath == b.SourcePath && a.Prefix == b.Prefix &&
			a.Direction == b.Direction && a.Deletions == b.Deletions && a.Conflicts == b.Conflicts && a.IntervalS == b.IntervalS &&
			a.WindowFrom == b.WindowFrom && a.WindowTo == b.WindowTo && a.RateKbps == b.RateKbps && a.MaxDeletePct == b.MaxDeletePct &&
			a.ProfileMark == b.ProfileMark
	}
	a, b := *i.drive, *o.drive
	a.CreatedAt, a.CreatedBy, a.UpdatedAt, a.UpdatedBy, a.TenantID, a.ID = b.CreatedAt, b.CreatedBy, b.UpdatedAt, b.UpdatedBy, b.TenantID, b.ID
	return a == b
}

// storagePlan is what has to be done so that the devices have the copies and drives of their profiles.
type storagePlan struct {
	remove, change, add []item
	before              map[string]item                // what the items of change are, by id
	folders             map[string]cloudstorage.Folder // that an item's device has to be given first, by the item's id
	later               bool                           // as of a tunnelPlan
	devices             []StorageDevice
}

type storageInput struct {
	have      []item // every copy and drive of the tenant
	profiles  []Profile
	groups    map[string]*cgroups.ClientGroup
	devices   []Device
	folders   []cloudstorage.Folder // that devices were given, the oldest first
	locations map[string]bool       // those that can be used, cloudstorage.SharedID among them
	// check reports whether something other than copies and drives is in the way (shared storage in a location's folder).
	check   func(locationID string, p cloudstorage.Placement) error
	settled time.Time // as of a tunnelsInput
}

// wantedItem is what one device has to have of an entry of a profile.
type wantedItem struct {
	key itemKey
	d   *Device
	it  item // as the profile has it: without id and folder
}

// wantedItems returns what the devices have to have, in the order in which they get it, and the entries (keys without a client)
// there are.
func wantedItems(in *storageInput, devices []Device) (want []wantedItem, entries map[itemKey]bool) {
	entries = map[itemKey]bool{}
	for i := range in.profiles {
		pr := &in.profiles[i]
		if pr.Storage.Empty() {
			continue
		}
		for _, e := range pr.Storage.Copies {
			entries[itemKey{pr.ID, cloudstorage.KindCopy, e.ID, ""}] = true
		}
		for _, e := range pr.Storage.Drives {
			entries[itemKey{pr.ID, cloudstorage.KindDrive, e.ID, ""}] = true
		}
		for j := range devices {
			d := &devices[j]
			subject := d.Subject
			subject.ConnectionState = string(clientdata.Connected) // a device keeps them while it is away
			if !pr.isFor(&subject, in.groups) {
				continue
			}
			add := func(id string, it item) {
				key := itemKey{pr.ID, it.placement().Kind, id, d.ID}
				*it.mark() = cloudstorage.ProfileMark{ProfileID: pr.ID, ProfileItemID: id}
				want = append(want, wantedItem{key, d, it})
			}
			for k := range pr.Storage.Copies {
				c := pr.Storage.Copies[k].copy()
				c.ClientID = d.ID
				add(pr.Storage.Copies[k].ID, item{copy: &c})
			}
			for k := range pr.Storage.Drives {
				dr := pr.Storage.Drives[k].drive()
				dr.ClientID = d.ID
				add(pr.Storage.Drives[k].ID, item{drive: &dr})
			}
		}
	}
	// drives that take any letter come after those that say theirs
	slices.SortStableFunc(want, func(a, b wantedItem) int {
		anyLetter := func(w wantedItem) int {
			if w.it.path() == "" {
				return 1
			}
			return 0
		}
		return anyLetter(a) - anyLetter(b)
	})
	return want, entries
}

// folderIn is a parent folder of a location.
type folderIn struct{ location, parent string }

// storagePlaces is what is taken: the folders of the locations, and the drive letters and folders of the devices.
type storagePlaces struct {
	in     *storageInput
	used   map[string]map[string]cloudstorage.Placement // of a location, by id
	mounts map[string]string                            // "client mount" to the drive's id
	owners map[folderIn]map[string]string               // the device that was given a folder, by its name in lower case
	own    map[folderIn]map[string][]string             // the folders that a device was given
}

func newStoragePlaces(in *storageInput) *storagePlaces {
	s := &storagePlaces{in: in, used: map[string]map[string]cloudstorage.Placement{}, mounts: map[string]string{},
		owners: map[folderIn]map[string]string{}, own: map[folderIn]map[string][]string{}}
	for _, f := range in.folders {
		s.give(folderIn{f.LocationID, f.Parent}, f.Name, f.ClientID)
	}
	return s
}

func (s *storagePlaces) give(in folderIn, name, client string) {
	if s.owners[in] == nil {
		s.owners[in], s.own[in] = map[string]string{}, map[string][]string{}
	}
	s.owners[in][strings.ToLower(name)] = client
	s.own[in][client] = append(s.own[in][client], name)
}

// claim adds the folder that it writes to to claims, by its id, unless the device was given it before.
func (s *storagePlaces) claim(in folderIn, it item, claims map[string]cloudstorage.Folder) {
	name := it.mark().ProfileFolder
	if name == "" || !it.placement().Writes || s.owners[in][strings.ToLower(name)] != "" {
		return
	}
	s.give(in, name, it.clientID())
	claims[it.id()] = cloudstorage.Folder{LocationID: in.location, Parent: in.parent, Name: name, ClientID: it.clientID()}
}

// ofAnother reports whether another device than client was given the folder.
func (s *storagePlaces) ofAnother(in folderIn, name, client string) bool {
	owner := s.owners[in][strings.ToLower(name)]
	return owner != "" && owner != client
}

// folderNames returns the names that w's own folder in may have, the best first: the one it has (old), those it was given
// before, and its name, with a number for one that writes. None that another device was given: its files are there.
func (s *storagePlaces) folderNames(in folderIn, w wantedItem, old *item) []string {
	names := []string{}
	if old != nil && old.mark().ProfileFolder != "" {
		names = append(names, old.mark().ProfileFolder)
	}
	names = append(names, s.own[in][w.d.ID]...)
	name := cmp.Or(cloudstorage.FolderName(w.d.Name), cloudstorage.FolderName(w.d.ID), "device")
	names = append(names, name)
	if w.it.placement().Writes {
		for n := 2; n <= maxFolders; n++ {
			names = append(names, fmt.Sprintf("%s %d", name, n))
		}
	}
	return slices.DeleteFunc(names, func(n string) bool { return s.ofAnother(in, n, w.d.ID) })
}

func (s *storagePlaces) occupy(it item) {
	if s.used[it.location()] == nil {
		s.used[it.location()] = map[string]cloudstorage.Placement{}
	}
	s.used[it.location()][it.id()] = it.placement()
	if it.drive != nil {
		s.mounts[it.clientID()+" "+it.drive.Mount] = it.id()
	}
}

func (s *storagePlaces) leave(it item) {
	delete(s.used[it.location()], it.id())
	if it.drive != nil && s.mounts[it.clientID()+" "+it.drive.Mount] == it.id() {
		delete(s.mounts, it.clientID()+" "+it.drive.Mount)
	}
}

func (s *storagePlaces) folderFree(it item) (bool, error) {
	pl := it.placement()
	for _, o := range s.used[it.location()] {
		if (pl.Writes || o.Writes) && cloudstorage.PrefixesOverlap(pl.Prefix, o.Prefix) {
			return false, nil
		}
	}
	err := s.in.check(it.location(), pl)
	if errors.Is(err, cloudstorage.ErrPrefixOverlap) {
		return false, nil
	}
	return err == nil, err
}

// mount gives a drive its letter; "" or why there is none.
func (s *storagePlaces) mount(w wantedItem, it item, old *item, windows bool) string {
	taken := func(m string) bool { return s.mounts[w.d.ID+" "+m] != "" }
	switch {
	case it.drive.Mount != "":
		if taken(it.drive.Mount) {
			return ProblemMount
		}
	case !windows:
		return ProblemNoLetter
	case old != nil && cloudstorage.IsDriveLetter(old.drive.Mount) && !taken(old.drive.Mount):
		it.drive.Mount = old.drive.Mount // a device keeps its letter
	default:
		for l := 'Z'; l >= 'D' && it.drive.Mount == ""; l-- {
			if m := string(l) + ":"; !taken(m) {
				it.drive.Mount = m
			}
		}
		if it.drive.Mount == "" {
			return ProblemNoLetter
		}
	}
	return ""
}

// place gives w.it its folder and drive letter; "" or why there is none. old is what the device has.
func (s *storagePlaces) place(w wantedItem, old *item) (string, error) {
	it := w.it
	if !s.in.locations[it.location()] {
		return ProblemNoLocation, nil
	}
	windows := strings.EqualFold(w.d.Subject.OSKernel, "windows")
	if it.path() != "" && w.d.Subject.OSKernel != "" && strings.HasPrefix(it.path(), "/") == windows {
		return ProblemSystem, nil
	}
	if it.drive != nil {
		if problem := s.mount(w, it, old, windows); problem != "" {
			return problem, nil
		}
	}
	prefix, names := it.placement().Prefix, []string{""}
	if ownFolder(prefix) {
		names = s.folderNames(parentOf(it), w, old)
	}
	for i, n := range names {
		if i == 1 {
			// is it the folder's name that is in the way, or something that is for every name?
			it.setPrefix(inFolder(prefix, "\x00"), "")
			if ok, err := s.folderFree(it); err != nil || !ok {
				return ProblemFolder, err
			}
		}
		it.setPrefix(inFolder(prefix, n), n)
		if old != nil && old.location() == it.location() && old.placement() == withID(it.placement(), old.id()) {
			return "", nil // where it is
		}
		if ok, err := s.folderFree(it); err != nil {
			return "", err
		} else if ok {
			return "", nil
		}
	}
	return ProblemFolder, nil
}

// parentOf is where the devices' own folders are, of an item as a profile has it.
func parentOf(it item) folderIn {
	parent, _, _ := strings.Cut(it.placement().Prefix, DeviceFolder)
	return folderIn{it.location(), parent}
}

// planStorage compares the copies and drives there are with those of the profiles, by the rules of planTunnels.
func planStorage(in storageInput) (storagePlan, error) {
	p := storagePlan{before: map[string]item{}, folders: map[string]cloudstorage.Folder{}}
	devices := slices.Clone(in.devices)
	slices.SortFunc(devices, func(a, b Device) int { return strings.Compare(a.ID, b.ID) })
	known := map[string]bool{}
	for _, d := range devices {
		known[d.ID] = true
	}
	want, entries := wantedItems(&in, devices)
	wants := map[itemKey]bool{}
	for _, w := range want {
		wants[w.key] = true
	}
	places := newStoragePlaces(&in)
	mine := map[itemKey]item{}
	for _, it := range in.have {
		if key := it.key(); key.profile != "" {
			if gone := !entries[itemKey{key.profile, key.kind, key.item, ""}]; gone || !wants[key] && known[key.client] {
				if gone || !it.updatedAt().After(in.settled) {
					p.remove = append(p.remove, it)
					continue
				}
				p.later = true
			}
			mine[key] = it
		}
		places.occupy(it)
	}

	for _, w := range want {
		info := StorageDevice{ProfileID: w.key.profile, Kind: w.it.placement().Kind, ItemID: w.key.item, ClientID: w.key.client}
		show := func(it item) {
			info.ID, info.Prefix = it.id(), it.placement().Prefix
			if it.drive != nil {
				info.Mount = it.drive.Mount
			}
		}
		var old *item
		if o, ok := mine[w.key]; ok && (o.copy == nil) == (w.it.copy == nil) {
			old = &o
			show(o)
			places.leave(o)
		}
		parent := parentOf(w.it)
		problem, err := places.place(w, old)
		if err != nil {
			return storagePlan{}, err
		}
		switch {
		case problem != "":
			info.Problem = problem
			if old != nil {
				places.occupy(*old) // stays as it is
			}
		case old == nil:
			next := w.it.with(nil)
			p.add = append(p.add, next)
			places.claim(parent, next, p.folders)
			places.occupy(next)
			show(next)
			info.ID, info.Problem = "", ProblemPending
		case !old.same(w.it):
			next := w.it.with(old)
			p.before[old.id()] = *old
			p.change = append(p.change, next)
			places.claim(parent, next, p.folders)
			places.occupy(next)
			show(next)
			info.Problem = ProblemPending
		default:
			places.occupy(*old)
		}
		p.devices = append(p.devices, info)
	}
	return p, nil
}

func withID(p cloudstorage.Placement, id string) cloudstorage.Placement {
	p.ID = id
	return p
}

// with is i with what stays of old: its id, who made it, and what people did with it; a new one without old.
func (i item) with(old *item) item {
	if old == nil {
		if i.copy != nil {
			i.copy.ID = uuid.NewString()
		} else {
			i.drive.ID = uuid.NewString()
		}
		return i
	}
	if i.copy != nil {
		c, o := i.copy, old.copy
		c.ID, c.CreatedAt, c.CreatedBy, c.Paused = o.ID, o.CreatedAt, o.CreatedBy, o.Paused
		c.RunRequestedAt, c.ContinueRequestedAt = o.RunRequestedAt, o.ContinueRequestedAt
		return i
	}
	i.drive.ID, i.drive.CreatedAt, i.drive.CreatedBy = old.drive.ID, old.drive.CreatedAt, old.drive.CreatedBy
	return i
}

// StorageItems makes the copies and drives of profiles.
type StorageItems struct {
	Store cloudstorage.Store
	// SharedOn reports whether the organization's shared storage can be used.
	SharedOn func(ctx context.Context) (bool, error)
	// Check returns cloudstorage.ErrPrefixOverlap when something other than copies and drives is in the way of p.
	Check func(ctx context.Context, locationID string, p cloudstorage.Placement) error
	// Changed has a device sent its copies and drives.
	Changed func(ctx context.Context, clientID string)
	// Audit records a change of a copy or drive (*cloudstorage.Copy, *cloudstorage.Drive); before is nil for a new one,
	// after for one that was deleted.
	Audit func(ctx context.Context, before, after any)
}

// StorageOn reports whether profiles can have copies and drives here.
func (s *Service) StorageOn() bool { return s.o.Storage != nil }

func (s *Service) planStorage(ctx context.Context) (storagePlan, []Profile, error) {
	// the items first, as of planTunnels
	st := s.o.Storage
	copies, err := st.Store.ListCopies(ctx, "")
	if err != nil {
		return storagePlan{}, nil, err
	}
	drives, err := st.Store.ListDrives(ctx, "")
	if err != nil {
		return storagePlan{}, nil, err
	}
	profiles, err := s.o.Store.List(ctx)
	if err != nil {
		return storagePlan{}, nil, err
	}
	in := storageInput{profiles: profiles, locations: map[string]bool{}, settled: s.settled()}
	needed := slices.ContainsFunc(profiles, func(p Profile) bool { return !p.Storage.Empty() })
	for i := range copies {
		in.have = append(in.have, item{copy: &copies[i]})
		needed = needed || copies[i].ProfileID != ""
	}
	for i := range drives {
		in.have = append(in.have, item{drive: &drives[i]})
		needed = needed || drives[i].ProfileID != ""
	}
	if !needed {
		return storagePlan{}, profiles, nil
	}
	if in.groups, in.devices, err = s.groupsAndDevices(ctx); err != nil {
		return storagePlan{}, nil, err
	}
	locations, err := st.Store.ListLocations(ctx)
	if err != nil {
		return storagePlan{}, nil, err
	}
	for _, l := range locations {
		in.locations[l.ID] = true
	}
	if in.folders, err = st.Store.ListFolders(ctx); err != nil {
		return storagePlan{}, nil, err
	}
	if in.locations[cloudstorage.SharedID], err = st.SharedOn(ctx); err != nil {
		return storagePlan{}, nil, err
	}
	in.check = func(id string, p cloudstorage.Placement) error { return st.Check(ctx, id, p) }
	p, err := planStorage(in)
	return p, profiles, err
}

// SyncStorage makes, changes and takes away copies and cloud drives of the devices of the tenant of ctx as the profiles
// say; of several processes that do it at once, one does each (see SyncTunnels).
func (s *Service) SyncStorage(ctx context.Context) error {
	p, profiles, err := s.planStorage(ctx)
	if err != nil {
		return err
	}
	by := map[string]string{}
	for _, pr := range profiles {
		by[pr.ID] = pr.UpdatedBy
	}
	st, now := s.o.Storage, s.o.Now().UTC()
	var failed error
	raced := false
	told := map[string]bool{}
	did := func(it item, before, after any, ok bool, err error) {
		switch {
		case errors.Is(err, cloudstorage.ErrProfileHas):
			raced = true
		case err != nil:
			if failed == nil {
				failed = fmt.Errorf("%s %s of device %s: %w", it.placement().Kind, path.Clean("/"+it.placement().Prefix), it.clientID(), err)
			}
		case !ok:
			raced = true // another process did, perhaps from an older profile than this one's
		default:
			st.Audit(ctx, before, after)
			told[it.clientID()] = true
		}
	}
	for _, it := range p.remove {
		if it.copy != nil {
			ok, err := st.Store.DeleteCopy(ctx, it.clientID(), it.id())
			did(it, it.copy, nil, ok, err)
		} else {
			ok, err := st.Store.DeleteDrive(ctx, it.clientID(), it.id())
			did(it, it.drive, nil, ok, err)
		}
	}
	// mayUse gives the item's device its folder; false when another process gave it to another device meanwhile
	mayUse := func(it item) bool {
		f, ok := p.folders[it.id()]
		if !ok {
			return true
		}
		f.CreatedAt = now
		ok, err := st.Store.ClaimFolder(ctx, &f)
		if err != nil || !ok {
			did(it, nil, nil, false, err)
			return false
		}
		return true
	}
	for _, it := range p.change {
		if !mayUse(it) {
			continue
		}
		user, was := by[it.mark().ProfileID], p.before[it.id()]
		if it.copy != nil {
			it.copy.UpdatedAt, it.copy.UpdatedBy = now, user
			ok, err := st.Store.UpdateCopyFrom(ctx, it.copy, was.updatedAt())
			did(it, was.copy, it.copy, ok, err)
		} else {
			it.drive.UpdatedAt, it.drive.UpdatedBy = now, user
			ok, err := st.Store.UpdateDriveFrom(ctx, it.drive, was.updatedAt())
			did(it, was.drive, it.drive, ok, err)
		}
	}
	for _, it := range p.add {
		if !mayUse(it) {
			continue
		}
		user := by[it.mark().ProfileID]
		if c := it.copy; c != nil {
			c.CreatedAt, c.UpdatedAt, c.CreatedBy, c.UpdatedBy = now, now, user, user
			did(it, nil, c, true, st.Store.InsertCopy(ctx, c))
		} else {
			d := it.drive
			d.CreatedAt, d.UpdatedAt, d.CreatedBy, d.UpdatedBy = now, now, user, user
			did(it, nil, d, true, st.Store.InsertDrive(ctx, d))
		}
	}
	for id := range told {
		st.Changed(ctx, id)
	}
	if tid, err := tenant.FromContext(ctx); err == nil {
		s.lookAgain(tid, raced, p.later)
	}
	return failed
}

// StorageDevices returns what became of the copies and drives of each profile of the tenant of ctx, by the profile's id.
func (s *Service) StorageDevices(ctx context.Context) (map[string][]StorageDevice, error) {
	out := map[string][]StorageDevice{}
	if s.o.Storage == nil {
		return out, nil
	}
	p, _, err := s.planStorage(ctx)
	for _, d := range p.devices {
		out[d.ProfileID] = append(out[d.ProfileID], d)
	}
	return out, err
}
