package migration

import (
	"fmt"
	"sort"
	"strings"
)

// releases holds, for each earlier release that "rportd migrate --back-to" can take the SQLite databases back to,
// the version of every migration set that release migrates to. A set it doesn't name is one the release doesn't
// open: its file is left as it is, for going forward again.
//
// Add the release before the one that first adds a migration to a set, with every set's version at that release.
var releases = map[string]map[string]uint{
	"0.34": {
		"clients":         9,
		"jobs":            4,
		"client_groups":   3,
		"monitoring":      5,
		"notifications":   2,
		"library":         6,
		"api_token":       4,
		"api_sessions":    6,
		"vaults":          2,
		"auditlog":        2,
		"tunnel_activity": 5,
	},
	// release 1 of the on-premises bridge: access requests and their members, sign-in identities (clients 10 to 12),
	// browser sessions (api_sessions 7), and terminal recordings, which it is the first to open
	"0.35": {
		"clients":         12,
		"jobs":            4,
		"client_groups":   3,
		"monitoring":      5,
		"notifications":   2,
		"library":         6,
		"api_token":       4,
		"api_sessions":    7,
		"vaults":          2,
		"auditlog":        2,
		"tunnel_activity": 5,
		"recordings":      1,
	},
}

// Releases returns the releases Release knows, in order.
func Releases() []string {
	names := make([]string, 0, len(releases))
	for name := range releases {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

// Release returns the version of each migration set the given release migrates to (see releases).
func Release(name string) (map[string]uint, error) {
	versions, ok := releases[name]
	if !ok {
		return nil, fmt.Errorf("can't go back to %q: the releases to go back to are %s", name, strings.Join(Releases(), ", "))
	}
	return versions, nil
}
