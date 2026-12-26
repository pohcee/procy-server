package cloudstorage

import (
	"context"

	"github.com/pohcee/procy-server/share/storage"
)

// SharedID is the location id of the copies and cloud drives into the organization's shared storage
// (server/sharedstorage): they follow where shared storage is, which an administrator may change. The stores keep a
// row of this id in storage_locations (made by the first copy or drive into it, bucket "") so that the folders of its
// items are checked as those of any location; ListLocations and GetLocation never return it.
const SharedID = "shared"

// SharedPlace is where an organization's shared storage is now, for its devices.
type SharedPlace struct {
	// Name is shared storage's name.
	Name string
	// Bucket and Prefix are the root of shared storage: the bucket, and the folder in it ("" or ending with "/").
	Bucket, Prefix string
	// Full: the organization is over its Procy storage limit; nothing new may be written (deletions may).
	Full bool
	// Token mints a token for the folders (relative to Prefix) that the device's items of one use reach: read and
	// write when write, else read only.
	Token func(ctx context.Context, folders []string, write bool) (storage.Token, error)
}

// SharedStorage is the organization's shared storage for its devices (sharedstorage.Service).
type SharedStorage interface {
	// DevicePlace returns where shared storage of the tenant of ctx is now; nil when it is off or has no place.
	DevicePlace(ctx context.Context) (*SharedPlace, error)
	// DeviceWrote counts bytes a device's copies and cloud drives uploaded into shared storage of the tenant of ctx
	// since they last reported (Procy storage's limit).
	DeviceWrote(ctx context.Context, bytes int64)
	// InProcy reports whether shared storage of the tenant of ctx is in Procy storage: what devices report of their
	// items in it hides Google's words and service accounts (HideProcyMessage).
	InProcy(ctx context.Context) bool
}

// sharedLocation is the location of p as devices get it.
func sharedLocation(p *SharedPlace) *Location {
	return &Location{ID: SharedID, Name: p.Name, Kind: KindGCS, Bucket: p.Bucket, Prefix: p.Prefix, Access: storage.AccessKey}
}

// SharedChanged sends every device with a copy or drive in shared storage of the tenant of ctx its settings again
// (shared storage moved, was turned on or off, or became full or not).
func (s *Service) SharedChanged(ctx context.Context) {
	s.LocationChanged(ctx, SharedID)
}

// sharedToken mints the token of one use of shared storage for a device: for the folders its items of that use
// reach (a read-and-write token also reads, so the read-only folders' token is separate). While shared storage is
// full, a client that knows Location.Full (storageVersion >= storage.VersionFull) keeps its read-and-write token: it
// holds its uploads itself, and its deletions still free space. An older client gets a read-only one, so it can't
// write either.
func (s *Service) sharedToken(ctx context.Context, p *SharedPlace, roFolders, rwFolders []string, write bool,
	storageVersion int) (storage.Token, error) {
	folders := roFolders
	if write {
		folders = rwFolders
	}
	if p.Token == nil {
		return storage.Token{}, ErrNoGoogle
	}
	tok, err := p.Token(ctx, folders, write && (!p.Full || storageVersion >= storage.VersionFull))
	if err != nil {
		return storage.Token{}, err
	}
	if limit := s.o.Now().Add(s.o.TokenLifetime); tok.Expires.IsZero() || tok.Expires.After(limit) {
		tok.Expires = limit
	}
	return tok, nil
}
