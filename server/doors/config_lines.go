package doors

import (
	"fmt"
	"strings"
	"unicode"
)

// unknownKey stands for a key that isn't known yet.
const unknownKey = "SHA256:…"

// ConfigLines returns the TOML each site adds to its device's rport.conf for d (a client before
// FirstClientOnByLines also needs enabled = true under [doors]): a [[doors.entry]] for the entry, with the door's sources, and a [[doors.exit]] for the exit, with the other
// device's key. While that key isn't known, every line is a comment: a placeholder for the key isn't a valid setting.
// The values are normalized addresses and fingerprints, quoted as TOML literal strings.
func ConfigLines(d Door, entry, exit ClientView) (entryTOML, exitTOML string) {
	var e strings.Builder
	e.WriteString("[[doors.entry]]\n")
	fmt.Fprintf(&e, "  # tunnel %s, to the exit device %s\n", commentText(d.Name), commentText(exit.Name))
	fmt.Fprintf(&e, "  listen = %s\n", literal(d.Listen))
	fmt.Fprintf(&e, "  target = %s\n", literal(d.Target))
	fmt.Fprintf(&e, "  exit_key = %s\n", literal(keyOr(exit.DeviceKey)))
	if exit.DeviceKey == "" {
		fmt.Fprintf(&e, "  # the exit device's key: run rport --print-device-key on %s\n", commentText(exit.Name))
	}
	// the door's sources in the entry's own config too: the entry then allows only those, even should the server
	// send it wider ones
	quoted := make([]string, 0, len(d.Sources))
	for _, s := range d.Sources {
		quoted = append(quoted, literal(s))
	}
	if len(quoted) > 0 {
		fmt.Fprintf(&e, "  sources = [%s]\n", strings.Join(quoted, ", "))
	}

	var x strings.Builder
	x.WriteString("[[doors.exit]]\n")
	fmt.Fprintf(&x, "  # tunnel %s, from the entry device %s\n", commentText(d.Name), commentText(entry.Name))
	fmt.Fprintf(&x, "  target = %s\n", literal(d.Target))
	fmt.Fprintf(&x, "  entry_keys = [%s]\n", literal(keyOr(entry.DeviceKey)))
	if entry.DeviceKey == "" {
		fmt.Fprintf(&x, "  # the entry device's key: run rport --print-device-key on %s\n", commentText(entry.Name))
	}
	entryTOML, exitTOML = e.String(), x.String()
	if exit.DeviceKey == "" {
		entryTOML = commented(entryTOML)
	}
	if entry.DeviceKey == "" {
		exitTOML = commented(exitTOML)
	}
	return entryTOML, exitTOML
}

// commented is lines with each one a comment.
func commented(lines string) string {
	return "#" + strings.ReplaceAll(strings.TrimSuffix(lines, "\n"), "\n", "\n#") + "\n"
}

func keyOr(fp string) string {
	if fp == "" {
		return unknownKey
	}
	return fp
}

// literal is s as a TOML literal string; normalized addresses and fingerprints never hold a quote or a line break,
// anything else falls back to a basic string.
func literal(s string) string {
	if strings.ContainsAny(s, "'\r\n") {
		return fmt.Sprintf("%q", s)
	}
	return "'" + s + "'"
}

// commentText is s on one line, without control characters.
func commentText(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, s)
}
