package credentials

import (
	"fmt"
	"net/http"
	"net/netip"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	errors2 "github.com/pohcee/procy-server/server/api/errors"
	"github.com/pohcee/procy-server/server/remotedesktop"
)

// Limits of the fields, in bytes.
const (
	maxName         = 255
	maxLabel        = 200
	maxHost         = 253
	maxFirstCommand = 4096
	maxPassword     = 4096
	maxShare        = 80
	maxPrivateKey   = 32 << 10
)

// MaxInputBytes is enough for the JSON of any valid Input: a private key of the largest size with every line break
// escaped, and the other fields.
const MaxInputBytes = 96 << 10

func badRequest(format string, args ...any) error {
	return errors2.APIError{Message: fmt.Sprintf(format, args...), HTTPStatus: http.StatusBadRequest}
}

var hostname = regexp.MustCompile(`^[a-z0-9_]([a-z0-9_-]*[a-z0-9_])?(\.[a-z0-9_]([a-z0-9_-]*[a-z0-9_])?)*\.?$`)

// checkLine checks a one-line text field of at most limit bytes. The error doesn't repeat the value.
func checkLine(field, v string, limit int) error {
	if len(v) > limit {
		return badRequest("%s is too long: at most %d bytes", field, limit)
	}
	if !utf8.ValidString(v) || strings.ContainsFunc(v, unicode.IsControl) {
		return badRequest("%s must not contain control characters", field)
	}
	return nil
}

func checkUsername(v string) error {
	if v == "" {
		return badRequest("username is required")
	}
	return checkLine("username", v, maxName)
}

// clean returns in with its text fields trimmed and its host in a uniform notation, or a 400 that names the field
// that is wrong. The secret is checked by newSecret.
func (in Input) clean() (Input, error) {
	if in.Type != TypeSSH && in.Type != TypeRDP && in.Type != TypeSMB {
		return in, badRequest(`type must be "ssh", "rdp" or "smb"`)
	}
	in.Username = strings.TrimSpace(in.Username)
	if err := checkUsername(in.Username); err != nil {
		return in, err
	}
	for _, f := range []struct {
		name  string
		value *string
		limit int
	}{
		{"domain", &in.Domain, maxName}, {"label", &in.Label, maxLabel}, {"required_group", &in.RequiredGroup, maxName},
	} {
		*f.value = strings.TrimSpace(*f.value)
		if err := checkLine(f.name, *f.value, f.limit); err != nil {
			return in, err
		}
	}
	if in.Domain != "" && in.Type == TypeSSH {
		return in, badRequest("a domain is only for types rdp and smb")
	}
	var err error
	in.Settings, err = in.Settings.clean(in.Type)
	return in, err
}

func (s Settings) clean(t Type) (Settings, error) {
	s.Host = strings.ToLower(strings.TrimSpace(s.Host))
	if addr, err := netip.ParseAddr(s.Host); err == nil && addr.Zone() == "" {
		s.Host = addr.Unmap().String()
	} else if s.Host != "" && (len(s.Host) > maxHost || !hostname.MatchString(s.Host)) {
		return s, badRequest("settings.host must be a host name or an IP address")
	}
	if s.Port < 0 || s.Port > 65535 {
		return s, badRequest("settings.port must be between 1 and 65535, or 0 for the default")
	}
	if err := s.checkRDP(t); err != nil {
		return s, err
	}
	s.Share = strings.TrimSpace(s.Share)
	if err := s.checkSMB(t); err != nil {
		return s, err
	}
	s.FirstCommand = strings.TrimSpace(strings.ReplaceAll(s.FirstCommand, "\r\n", "\n"))
	if s.FirstCommand == "" {
		return s, nil
	}
	if t != TypeSSH {
		return s, badRequest("settings.first_command is only for type ssh")
	}
	if len(s.FirstCommand) > maxFirstCommand {
		return s, badRequest("settings.first_command is too long: at most %d bytes", maxFirstCommand)
	}
	if strings.ContainsFunc(s.FirstCommand, func(r rune) bool { return unicode.IsControl(r) && r != '\n' && r != '\t' }) {
		return s, badRequest("settings.first_command must not contain control characters")
	}
	return s, nil
}

// checkRDP checks the settings that only remote desktops have.
func (s Settings) checkRDP(t Type) error {
	switch {
	case t != TypeRDP && (s.Security != "" || s.Keyboard != "" || s.Console):
		return badRequest("settings.security, settings.keyboard and settings.console are only for type rdp")
	case s.Security != "" && s.Security != SecurityNLA && s.Security != SecurityTLS:
		return badRequest(`settings.security must be "nla", "tls" or empty`)
	case s.Keyboard != "" && !slices.Contains(remotedesktop.Keyboards, s.Keyboard):
		return badRequest("settings.keyboard must be one of %s, or empty", strings.Join(remotedesktop.Keyboards, ", "))
	}
	return nil
}

// checkSMB checks the settings that only shares have.
func (s Settings) checkSMB(t Type) error {
	switch {
	case t != TypeSMB && (s.Share != "" || s.ReadOnly):
		return badRequest("settings.share and settings.read_only are only for type smb")
	case strings.ContainsAny(s.Share, `\/:*?"<>|`):
		return badRequest("settings.share must be the name of a share, without slashes")
	}
	return checkLine("settings.share", s.Share, maxShare)
}
