package directconn

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/pohcee/procy-server/share/direct/introduce"
	"github.com/pohcee/procy-server/share/session"
)

const (
	MaxApplications    = 10
	maxApplicationKeys = 2
	maxTargets         = 10
)

var applicationID = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,62}[a-z0-9])?$`)

// Application is a program that an administrator let set up direct tunnels by itself. It signs what it asks for, and the
// tokens of its pages, with its own keys. It only ever changes the tunnels that it made.
type Application struct {
	ID      string   `json:"id"`
	Name    string   `json:"name"`
	Keys    []Key    `json:"keys"`
	Origins []string `json:"origins"`
	// Targets are the addresses on devices that it may set tunnels to.
	Targets []string `json:"targets"`
	// Path is the most that its tunnels may allow: session.PathDirect, or session.PathDirectFirst, with which its data may
	// also go through the server.
	Path       string    `json:"path"`
	Enabled    bool      `json:"enabled"`
	ApprovedAt time.Time `json:"approved_at"`
	ApprovedBy string    `json:"approved_by"`
}

// Validate checks a and writes it as it is kept.
func (a *Application) Validate() error {
	a.ID, a.Name = strings.TrimSpace(a.ID), strings.TrimSpace(a.Name)
	if !applicationID.MatchString(a.ID) {
		return errors.New("id: 1 to 64 small letters, digits and hyphens")
	}
	if a.Name == "" || utf8.RuneCountInString(a.Name) > maxName || strings.ContainsFunc(a.Name, unicode.IsControl) {
		return fmt.Errorf("name: 1 to %d characters", maxName)
	}
	if len(a.Keys) == 0 || len(a.Keys) > maxApplicationKeys {
		return fmt.Errorf("keys: 1 to %d", maxApplicationKeys)
	}
	s, err := normalKeysAndOrigins(a.Keys, a.Origins)
	if err != nil {
		return err
	}
	a.Keys, a.Origins = s.Keys, s.Origins
	if len(a.Targets) == 0 || len(a.Targets) > maxTargets {
		return fmt.Errorf("targets: 1 to %d", maxTargets)
	}
	a.Targets = slices.Clone(a.Targets)
	for i, t := range a.Targets {
		a.Targets[i] = strings.TrimSpace(t)
		if err := introduce.ValidateTarget(a.Targets[i]); err != nil {
			return err
		}
	}
	switch a.Path {
	case "":
		a.Path = session.PathDirect
	case session.PathDirect, session.PathDirectFirst:
	case session.PathRelay:
		a.Path = session.PathDirectFirst // both may go through the server
	default:
		_, err = NormalPath(a.Path)
	}
	return err
}

// Allows says whether the application may set a tunnel to go by path.
func (a Application) Allows(path string) bool {
	return path == session.PathDirect || a.Path != session.PathDirect
}

// Application returns the one with the ID; nil without.
func (s Setting) Application(id string) *Application {
	for i := range s.Applications {
		if s.Applications[i].ID == id {
			return &s.Applications[i]
		}
	}
	return nil
}

// WithApplication returns s with a in place of the one with its ID, or added.
func (s Setting) WithApplication(a Application) (Setting, error) {
	if err := a.Validate(); err != nil {
		return s, err
	}
	out := s.WithoutApplication(a.ID)
	if len(out.Applications) >= MaxApplications {
		return s, fmt.Errorf("at most %d applications", MaxApplications)
	}
	// a token names its key by the ID alone
	taken := slices.Clone(out.Keys)
	for _, o := range out.Applications {
		taken = append(taken, o.Keys...)
	}
	for _, k := range a.Keys {
		if slices.ContainsFunc(taken, func(o Key) bool { return o.ID == k.ID }) {
			return s, fmt.Errorf("keys: there is another key with the ID %q", k.ID)
		}
	}
	out.Applications = append(out.Applications, a)
	slices.SortFunc(out.Applications, func(a, b Application) int { return strings.Compare(a.ID, b.ID) })
	return out, nil
}

// WithoutApplication returns s without the one with the ID.
func (s Setting) WithoutApplication(id string) Setting {
	s.Applications = slices.DeleteFunc(slices.Clone(s.Applications), func(a Application) bool { return a.ID == id })
	return s
}

// KeysOf are the keys of whoever may send browsers to the device's tunnel: those of the application that made it, or the
// organization's. None: nobody.
func (s Setting) KeysOf(d Device) []Key {
	if d.Web == nil || d.Web.Application == "" {
		return s.Keys
	}
	if a := s.Application(d.Web.Application); a != nil && a.Enabled {
		return a.Keys
	}
	return nil
}

// Verifier has the keys of everybody who may send browsers.
func (s Setting) Verifier() (introduce.Keys, error) {
	keys := slices.Clone(s.Keys)
	for _, a := range s.Applications {
		if a.Enabled {
			keys = append(keys, a.Keys...)
		}
	}
	return verifier(keys)
}

// VerifierOf has the keys for the one device.
func (s Setting) VerifierOf(d Device) (introduce.Keys, error) { return verifier(s.KeysOf(d)) }

// Verifier has the application's keys.
func (a Application) Verifier() (introduce.Keys, error) { return verifier(a.Keys) }

func verifier(keys []Key) (introduce.Keys, error) {
	if len(keys) == 0 {
		return nil, errors.New("no keys")
	}
	m := map[string]string{}
	for _, k := range keys {
		m[k.ID] = k.Key
	}
	return introduce.ParseKeys(m)
}
