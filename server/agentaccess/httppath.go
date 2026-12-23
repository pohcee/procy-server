package agentaccess

import (
	"net/url"
	"strings"
)

// MaxPathLength is the longest path, query included, an agent may send.
const MaxPathLength = 2048

// cleanSegments checks a decoded path: ASCII, absolute, no empty, "." or ".." segments, no "\" or "%" (a second decoding by
// the service would see what we didn't), no control characters.
func cleanSegments(p string) bool {
	if !strings.HasPrefix(p, "/") || strings.ContainsAny(p, "\\%") || hasControl(p) || strings.ContainsRune(p, 0) {
		return false
	}
	// ASCII only: overlong or invalid UTF-8 and lookalikes (a fullwidth full stop) could mean ".." to a service
	for i := 0; i < len(p); i++ {
		if p[i] >= 0x7f {
			return false
		}
	}
	segs := strings.Split(p[1:], "/")
	for i, s := range segs {
		switch {
		case s == "." || s == "..":
			return false
		case s == "" && i != len(segs)-1: // "//": only a trailing "/" is allowed
			return false
		}
	}
	return true
}

// CheckPrefix checks a published path prefix and returns it.
func CheckPrefix(p string) (string, error) {
	p = strings.TrimSpace(p)
	if len(p) > 512 || strings.ContainsAny(p, "?#;") || !cleanSegments(p) {
		return "", invalid("a path prefix starts with / and has no //, ., .., \\, %%, ?, #, ; or control characters: %q", p)
	}
	return p, nil
}

// underPrefix reports whether path is prefix or below it, at a segment boundary.
func underPrefix(path, prefix string) bool {
	if strings.HasSuffix(prefix, "/") {
		return strings.HasPrefix(path, prefix) || path == strings.TrimSuffix(prefix, "/")
	}
	return path == prefix || strings.HasPrefix(path, prefix+"/")
}

// CheckPath checks the path (with its query) an agent asks for against the published prefixes, and returns the
// request URI to send. The path must be under a prefix after decoding it once, without anything a service could
// read differently (dot segments, encoded slashes or backslashes, double encoding, matrix parameters).
func CheckPath(raw string, prefixes []string) (string, error) {
	if raw == "" || len(raw) > MaxPathLength {
		return "", invalid("the path is 1 to %d characters", MaxPathLength)
	}
	if !strings.HasPrefix(raw, "/") || strings.HasPrefix(raw, "//") {
		return "", invalid("the path must start with a single /, such as /api/status")
	}
	if strings.ContainsAny(raw, "#\\ \t") || hasControl(raw) || strings.ContainsFunc(raw, func(r rune) bool { return r > 0x7e }) {
		return "", invalid("the path may not contain #, \\, spaces, control or non-ASCII characters; percent-encode them in the query")
	}
	rawPath, rawQuery, _ := strings.Cut(raw, "?")
	if strings.Contains(rawPath, ";") {
		return "", invalid("the path may not contain ;")
	}
	decoded, err := url.PathUnescape(rawPath)
	if err != nil || !cleanSegments(decoded) {
		return "", invalid("the path may not contain encoded /, \\ or %%, nor ., .. or empty segments")
	}
	// the path as sent must decode to itself apart from encoding of safe characters: re-encode what we checked
	sent := (&url.URL{Path: decoded}).EscapedPath()
	if rawQuery != "" {
		if _, err := url.ParseQuery(rawQuery); err != nil {
			return "", invalid("the query isn't valid")
		}
	}
	for _, p := range prefixes {
		if underPrefix(decoded, p) {
			if rawQuery != "" || strings.HasSuffix(raw, "?") {
				return sent + "?" + rawQuery, nil
			}
			return sent, nil
		}
	}
	return "", invalid("the path isn't under the published paths: %s", strings.Join(prefixes, ", "))
}
