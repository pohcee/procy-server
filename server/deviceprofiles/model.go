// Package deviceprofiles keeps settings of devices on the server: device profiles, which are for client groups and
// single devices, and each device's own settings. It works out the settings of each device and sends them
// (share/devicesettings).
package deviceprofiles

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	errors2 "github.com/pohcee/procy-server/server/api/errors"
	"github.com/pohcee/procy-server/share/devicesettings"
)

// Limits.
const (
	MaxProfiles       = 100
	MaxTargets        = 1000 // client groups, and devices, of a profile
	maxNameLen        = 100
	maxDescriptionLen = 1000
)

// Settings are what a profile or a device sets; what isn't set is left to the next (see Resolve).
type Settings = devicesettings.Put

// Profile is a named set of settings with the devices it is for: those in ClientGroupIDs and those in ClientIDs.
type Profile struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	// Position is its place among the organization's profiles, from 1: of two that set the same, the first counts.
	Position       int      `json:"position"`
	ClientGroupIDs []string `json:"client_group_ids"`
	ClientIDs      []string `json:"client_ids"`
	Settings       Settings `json:"settings"`
	// Tunnels are the tunnels between devices that each of its devices gets one of.
	Tunnels []Tunnel `json:"tunnels"`
	// Storage are the copies and cloud drives that each of its devices gets one of.
	Storage   Storage   `json:"storage"`
	CreatedAt time.Time `json:"created_at"`
	CreatedBy string    `json:"created_by"`
	UpdatedAt time.Time `json:"updated_at"`
	UpdatedBy string    `json:"updated_by"`
}

// Own are a device's own settings.
type Own struct {
	ClientID  string    `json:"-"`
	Settings  Settings  `json:"settings"`
	UpdatedAt time.Time `json:"updated_at"`
	UpdatedBy string    `json:"updated_by"`
}

// Status is what a device was sent last and what it said.
type Status struct {
	ClientID string
	// Key names the connection and the settings that were sent (keyOf); Claim the send itself.
	Key, Claim string
	SentAt     time.Time
	// Pending: no answer yet. Error: why there is none ("" none).
	Pending bool
	Error   string
	// Reply is the device's last answer (also of an earlier send); nil: none yet.
	Reply     *devicesettings.Reply
	RepliedAt *time.Time
}

// Store keeps the profiles, own settings and statuses of the tenant of its context.
type Store interface {
	// List returns the profiles in their order.
	List(ctx context.Context) ([]Profile, error)
	// Get returns nil without the profile.
	Get(ctx context.Context, id string) (*Profile, error)
	// Insert adds p as the last, and sets its ID and Position. ErrNameTaken, ErrTooMany.
	Insert(ctx context.Context, p *Profile) error
	// Update changes everything but Position, CreatedAt and CreatedBy; false without the profile. ErrNameTaken.
	Update(ctx context.Context, p *Profile) (bool, error)
	Delete(ctx context.Context, id string) (bool, error)
	// SetOrder puts the profiles in the order of ids, which must be all of them (else ErrOrder).
	SetOrder(ctx context.Context, ids []string) error
	// ForgetGroup takes a deleted client group out of the profiles.
	ForgetGroup(ctx context.Context, groupID string) error

	// ListOwn returns the settings of every device that has some.
	ListOwn(ctx context.Context) ([]Own, error)
	// GetOwn returns nil when the device has none.
	GetOwn(ctx context.Context, clientID string) (*Own, error)
	// SaveOwn keeps o; settings that set nothing are deleted. false without the device.
	SaveOwn(ctx context.Context, o Own) (bool, error)

	ListStatus(ctx context.Context) ([]Status, error)
	// GetStatus returns nil when nothing was sent yet.
	GetStatus(ctx context.Context, clientID string) (*Status, error)
	// Claim takes the send of key to the device for claim (a new id), so that one process sends it: false when
	// another did, unless that one failed or didn't end before stale. force takes it in any case. false without the
	// device.
	Claim(ctx context.Context, clientID, key, claim string, stale time.Time, force bool) (bool, error)
	// Finish stores what came of the send claim: the device's answer, or errText. false: another send was claimed
	// since.
	Finish(ctx context.Context, clientID, claim string, reply *devicesettings.Reply, errText string) (bool, error)
}

func badRequest(code, format string, args ...any) error {
	return errors2.APIError{Message: fmt.Sprintf(format, args...), HTTPStatus: http.StatusBadRequest, ErrCode: code}
}

// Errors of the store that the API answers.
var (
	ErrNameTaken = errors2.APIError{Message: "another device profile has this name", HTTPStatus: http.StatusConflict,
		ErrCode: "name_taken"}
	ErrTooMany = errors2.APIError{Message: fmt.Sprintf("an organization can have at most %d device profiles", MaxProfiles),
		HTTPStatus: http.StatusUnprocessableEntity, ErrCode: "too_many"}
	ErrOrder = errors2.APIError{Message: "ids must be every device profile, each once: the list changed", HTTPStatus: http.StatusConflict,
		ErrCode: "order_changed"}
)

// Validate checks p and normalizes its name, description and lists.
func (p *Profile) Validate() error {
	p.Name, p.Description = strings.TrimSpace(p.Name), strings.TrimSpace(p.Description)
	switch {
	case p.Name == "":
		return badRequest("invalid_name", "the name is missing")
	case utf8.RuneCountInString(p.Name) > maxNameLen:
		return badRequest("invalid_name", "the name is longer than %d characters", maxNameLen)
	case strings.ContainsFunc(p.Name, unicode.IsControl):
		return badRequest("invalid_name", "the name has a control character")
	case utf8.RuneCountInString(p.Description) > maxDescriptionLen:
		return badRequest("invalid_description", "the description is longer than %d characters", maxDescriptionLen)
	}
	p.ClientGroupIDs, p.ClientIDs = sortedSet(p.ClientGroupIDs), sortedSet(p.ClientIDs)
	if len(p.ClientGroupIDs) > MaxTargets || len(p.ClientIDs) > MaxTargets {
		return badRequest("too_many_targets", "a device profile can be for at most %d groups and %d devices", MaxTargets, MaxTargets)
	}
	var err error
	if p.Tunnels, err = validateTunnels(p.Tunnels); err != nil {
		return err
	}
	if err := p.Storage.validate(); err != nil {
		return err
	}
	return ValidateSettings(&p.Settings)
}

// ValidateSettings checks s; monitoring that sets nothing becomes absent.
func ValidateSettings(s *Settings) error {
	if s.Monitoring.IsZero() {
		s.Monitoring = nil
	}
	err := s.Validate()
	var se *devicesettings.Error
	if errors.As(err, &se) {
		return badRequest("invalid_setting", "%s", se.Error())
	}
	return err
}

func sortedSet(in []string) []string {
	out := []string{}
	for _, v := range in {
		if v != "" {
			out = append(out, v)
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

func mustJSON(v any) []byte {
	b, err := json.Marshal(v)
	if err != nil {
		panic(err) // plain structs
	}
	return b
}
