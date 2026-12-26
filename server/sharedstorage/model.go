// Package sharedstorage keeps an organization's shared storage: one storage place (Procy storage, or one of the
// organization's key-based storage locations and a folder in it) that its devices copy into and its people open as a
// drive (procy mount shared), the rules of who may read or write which folder, and the people's open drives
// (sessions). It hands out short-lived tokens limited to the folders a person's rules give; file contents never pass
// through the server.
//
// The design is docs/superpowers/specs/2026-12-25-shared-storage-design.md of the umbrella repository.
package sharedstorage

import (
	"context"
	"database/sql/driver"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/pohcee/procy-server/share/tenant"
)

// Access of a rule.
type Access string

// Accesses.
const (
	Read  Access = "read"
	Write Access = "write"
)

// Places of shared storage.
const (
	// PlaceNone: not chosen yet.
	PlaceNone = ""
	// PlaceProcy is Procy storage: a folder of the operator's bucket.
	PlaceProcy = "procy"
	// PlaceLocation is one of the organization's key-based storage locations (Settings.LocationID).
	PlaceLocation = "location"
)

// DefaultName is the name of shared storage until an administrator gives another.
const DefaultName = "Shared storage"

// Settings are an organization's shared storage settings (table shared_storage, one row per organization).
type Settings struct {
	TenantID tenant.ID `json:"-" db:"tenant_id"`
	Enabled  bool      `json:"enabled" db:"enabled"`
	Name     string    `json:"name" db:"name"`
	// Place is PlaceNone, PlaceProcy or PlaceLocation.
	Place string `json:"place" db:"place"`
	// LocationID is the storage location of PlaceLocation; "" otherwise.
	LocationID string `json:"location_id" db:"location_id"`
	// Folder is the folder in the place: "" or ends with "/".
	Folder string `json:"folder" db:"folder"`
	// OffSince is when shared storage was turned off; nil while on or never on.
	OffSince  *time.Time `json:"off_since" db:"off_since"`
	CreatedAt time.Time  `json:"created_at" db:"created_at"`
	CreatedBy string     `json:"created_by" db:"created_by"`
	UpdatedAt time.Time  `json:"updated_at" db:"updated_at"`
	UpdatedBy string     `json:"updated_by" db:"updated_by"`
}

// SamePlace reports whether s and o are the same place (place, location and folder).
func (s Settings) SamePlace(o Settings) bool {
	return s.Place == o.Place && s.LocationID == o.LocationID && s.Folder == o.Folder
}

// Rule gives the members of a user group read or write access to a folder of shared storage ("" = everything).
type Rule struct {
	ID     string `json:"id" db:"id"`
	Group  string `json:"group" db:"group_name"`
	Folder string `json:"folder" db:"folder"`
	Access Access `json:"access" db:"access"`
}

// Session is a person's shared storage drive on their computer (procy mount shared).
type Session struct {
	TenantID tenant.ID `json:"-" db:"tenant_id"`
	ID       string    `json:"id" db:"id"`
	Username string    `json:"username" db:"username"`
	Computer string    `json:"computer" db:"computer"`
	Mount    string    `json:"mount" db:"mount"`
	// ReadOnly: the session can't write, because procy asked (AskedReadOnly) or the person's rules give read access
	// only; brought up to date with each token.
	ReadOnly bool `json:"read_only" db:"read_only"`
	// AskedReadOnly: procy opened it read only (procy mount --read-only).
	AskedReadOnly bool `json:"-" db:"asked_read_only"`
	// Capabilities are what the client said it understands (CapStorageFull); none for old clients.
	Capabilities Capabilities `json:"capabilities" db:"capabilities"`
	BytesWritten int64        `json:"bytes_written" db:"bytes_written"`
	BytesRead    int64        `json:"bytes_read" db:"bytes_read"`
	OpenedAt     time.Time    `json:"opened_at" db:"opened_at"`
	SeenAt       time.Time    `json:"seen_at" db:"seen_at"`
	EndedAt      *time.Time   `json:"ended_at" db:"ended_at"`
	// EndedBy is who ended it: its user, or the administrator who disconnected it.
	EndedBy string `json:"ended_by" db:"ended_by"`
	// Stale: not heard of for SessionFresh (its computer may be asleep, or gone); it may still come back with its
	// next token, until an administrator disconnects it. Set by OpenSessions.
	Stale bool `json:"stale" db:"-"`
}

// Store keeps the shared storage of the organizations; the tenant comes from ctx.
type Store interface {
	// GetSettings returns nil, nil for an organization that never set shared storage up.
	GetSettings(ctx context.Context) (*Settings, error)
	// SaveSettings stores s (CreatedAt and CreatedBy stay those of the first save).
	SaveSettings(ctx context.Context, s *Settings) error

	ListRules(ctx context.Context) ([]Rule, error)
	// ReplaceRules stores rules in place of all, giving those without an ID one.
	ReplaceRules(ctx context.Context, rules []Rule) error

	InsertSession(ctx context.Context, s *Session) error
	// GetSession returns nil, nil for an unknown id.
	GetSession(ctx context.Context, id string) (*Session, error)
	// SetSessionReadOnly sets ReadOnly of an open session; false when it isn't open.
	SetSessionReadOnly(ctx context.Context, id string, readOnly bool) (bool, error)
	// TouchSession sets the totals (only ever higher) and SeenAt of an open session; false when it isn't open.
	TouchSession(ctx context.Context, id string, written, read int64, at time.Time) (bool, error)
	// EndSession ends an open session; false when it isn't open.
	EndSession(ctx context.Context, id, by string, at time.Time) (bool, error)
	// ListSessions lists the sessions seen since (ended or not), of username ("" all), newest first.
	ListSessions(ctx context.Context, username string, since time.Time) ([]Session, error)
	// PruneSessions forgets the sessions not seen since before.
	PruneSessions(ctx context.Context, before time.Time) (int64, error)
}

// ErrNoTenant: a call without a tenant in its context.
var ErrNoTenant = errors.New("shared storage: no organization in the context")

// CapStorageFull: the client understands POST /shared-storage/token's storage_full and refuses new writes itself
// while Procy storage is full, so its tokens keep their write rules then (people can still delete to free space).
const CapStorageFull = "storage_full"

// knownCapabilities are the capabilities a session keeps (others are dropped).
var knownCapabilities = []string{CapStorageFull}

// Capabilities of a session's client; stored as a comma-separated text.
type Capabilities []string

// Has reports whether c holds capability.
func (c Capabilities) Has(capability string) bool { return slices.Contains(c, capability) }

// knownOnly returns the known capabilities of in, once each, in the order of knownCapabilities.
func knownOnly(in []string) Capabilities {
	out := Capabilities{}
	for _, k := range knownCapabilities {
		if slices.Contains(in, k) {
			out = append(out, k)
		}
	}
	return out
}

// Value implements driver.Valuer.
func (c Capabilities) Value() (driver.Value, error) { return strings.Join(c, ","), nil }

// Scan implements sql.Scanner.
func (c *Capabilities) Scan(src any) error {
	var s string
	switch v := src.(type) {
	case nil:
	case string:
		s = v
	case []byte:
		s = string(v)
	default:
		return fmt.Errorf("shared storage session capabilities: can't scan %T", src)
	}
	*c = Capabilities{}
	for _, f := range strings.Split(s, ",") {
		if f != "" {
			*c = append(*c, f)
		}
	}
	return nil
}
