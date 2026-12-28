package deviceprofiles

import (
	"encoding/json"
	"fmt"
	"slices"
	"time"

	"github.com/pohcee/procy-server/share/devicesettings"
)

// ProfileRow is a Profile as both stores keep it, without the devices and groups it is for.
type ProfileRow struct {
	ID          string    `db:"id"`
	Name        string    `db:"name"`
	Description string    `db:"description"`
	Position    int       `db:"position"`
	Settings    string    `db:"settings"`
	Tunnels     string    `db:"tunnels"`
	Storage     string    `db:"storage"`
	CreatedAt   time.Time `db:"created_at"`
	CreatedBy   string    `db:"created_by"`
	UpdatedAt   time.Time `db:"updated_at"`
	UpdatedBy   string    `db:"updated_by"`
}

// ProfileColumns are the columns of ProfileRow.
const ProfileColumns = "id, name, description, position, settings, tunnels, storage, created_at, created_by, updated_at, updated_by"

// Target is a client group (Kind TargetGroup) or a device (TargetClient) that a profile is for.
type Target struct {
	ProfileID string `db:"profile_id"`
	Kind      string `db:"kind"`
	ID        string `db:"id"`
}

const (
	TargetGroup  = "group"
	TargetClient = "client"
)

// ToRow returns p as stored.
func ToRow(p *Profile) ProfileRow {
	return ProfileRow{ID: p.ID, Name: p.Name, Description: p.Description, Position: p.Position, Settings: string(mustJSON(p.Settings)),
		Tunnels: string(mustJSON(append([]Tunnel{}, p.Tunnels...))), Storage: string(mustJSON(p.Storage)),
		CreatedAt: p.CreatedAt.UTC(), CreatedBy: p.CreatedBy, UpdatedAt: p.UpdatedAt.UTC(), UpdatedBy: p.UpdatedBy}
}

// FromRows returns the profiles of rows, in their order, with their targets.
func FromRows(rows []ProfileRow, targets []Target) ([]Profile, error) {
	groups, clients := map[string][]string{}, map[string][]string{}
	for _, t := range targets {
		if t.Kind == TargetGroup {
			groups[t.ProfileID] = append(groups[t.ProfileID], t.ID)
		} else {
			clients[t.ProfileID] = append(clients[t.ProfileID], t.ID)
		}
	}
	out := make([]Profile, 0, len(rows))
	for _, r := range rows {
		p := Profile{ID: r.ID, Name: r.Name, Description: r.Description, Position: r.Position,
			ClientGroupIDs: sortedSet(groups[r.ID]), ClientIDs: sortedSet(clients[r.ID]), CreatedAt: r.CreatedAt.UTC(),
			CreatedBy: r.CreatedBy, UpdatedAt: r.UpdatedAt.UTC(), UpdatedBy: r.UpdatedBy}
		if err := json.Unmarshal([]byte(r.Settings), &p.Settings); err != nil {
			return nil, fmt.Errorf("device profile %s: settings: %w", r.ID, err)
		}
		if err := json.Unmarshal([]byte(r.Tunnels), &p.Tunnels); err != nil {
			return nil, fmt.Errorf("device profile %s: tunnels: %w", r.ID, err)
		}
		if err := json.Unmarshal([]byte(r.Storage), &p.Storage); err != nil {
			return nil, fmt.Errorf("device profile %s: storage: %w", r.ID, err)
		}
		p.Storage.lists()
		out = append(out, p)
	}
	return out, nil
}

// OwnRow is an Own as stored.
type OwnRow struct {
	ClientID  string    `db:"client_id"`
	Settings  string    `db:"settings"`
	UpdatedAt time.Time `db:"updated_at"`
	UpdatedBy string    `db:"updated_by"`
}

// SettingsJSON is s as stored.
func SettingsJSON(s Settings) string { return string(mustJSON(s)) }

// Own returns r as an Own.
func (r OwnRow) Own() (Own, error) {
	o := Own{ClientID: r.ClientID, UpdatedAt: r.UpdatedAt.UTC(), UpdatedBy: r.UpdatedBy}
	if err := json.Unmarshal([]byte(r.Settings), &o.Settings); err != nil {
		return Own{}, fmt.Errorf("settings of device %s: %w", r.ClientID, err)
	}
	return o, nil
}

// OwnFromRows returns rows as Owns.
func OwnFromRows(rows []OwnRow) ([]Own, error) {
	out := make([]Own, 0, len(rows))
	for _, r := range rows {
		o, err := r.Own()
		if err != nil {
			return nil, err
		}
		out = append(out, o)
	}
	return out, nil
}

// StatusRow is a Status as stored.
type StatusRow struct {
	ClientID  string     `db:"client_id"`
	Key       string     `db:"key"`
	Claim     string     `db:"claim"`
	SentAt    time.Time  `db:"sent_at"`
	Pending   bool       `db:"pending"`
	Error     string     `db:"error"`
	Reply     string     `db:"reply"`
	RepliedAt *time.Time `db:"replied_at"`
}

// StatusColumns are the columns of StatusRow.
const StatusColumns = "client_id, key, claim, sent_at, pending, error, reply, replied_at"

// StatusFromRows returns rows as Statuses.
func StatusFromRows(rows []StatusRow) ([]Status, error) {
	out := make([]Status, 0, len(rows))
	for _, r := range rows {
		s := Status{ClientID: r.ClientID, Key: r.Key, Claim: r.Claim, SentAt: r.SentAt.UTC(), Pending: r.Pending, Error: r.Error}
		if r.Reply != "" {
			s.Reply = &devicesettings.Reply{}
			if err := json.Unmarshal([]byte(r.Reply), s.Reply); err != nil {
				return nil, fmt.Errorf("answer of device %s: %w", r.ClientID, err)
			}
		}
		if r.RepliedAt != nil {
			at := r.RepliedAt.UTC()
			s.RepliedAt = &at
		}
		out = append(out, s)
	}
	return out, nil
}

// ReplyJSON is r as stored.
func ReplyJSON(r *devicesettings.Reply) string { return string(mustJSON(r)) }

// SameSet reports whether ids are the ids of have, each once.
func SameSet(have, ids []string) bool {
	a, b := slices.Clone(have), slices.Clone(ids)
	slices.Sort(a)
	slices.Sort(b)
	return slices.Equal(a, b)
}
