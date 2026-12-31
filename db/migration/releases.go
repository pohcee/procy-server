package migration

import (
	"fmt"
	"sort"
	"strings"
)

// releases holds, for each earlier release that "rportd migrate --back-to" can take the SQLite databases back to,
// the version of every migration set that release migrates to. A set it doesn't name is one the release doesn't
// open: its file is kept at the version of the first later release that opens it (see KeptFor), for going forward
// again.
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
	// release 2: agent access (clients 13 to 15) and the approval of a recorded terminal (recordings 2)
	"0.36": {
		"clients":         15,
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
		"recordings":      2,
	},
	// 0.37 changed no database
	"0.37": {
		"clients":         15,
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
		"recordings":      2,
	},
	// 0.38 added access request kinds (clients 16) and desktop recordings (recordings 3)
	"0.38": {
		"clients":         16,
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
		"recordings":      3,
	},
	// 0.39 added clients 17; 0.40 to 0.43 changed no database
	"0.43": {
		"clients":         17,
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
		"recordings":      3,
	},
	// 0.44 added cloud storage locations (clients 18)
	"0.44": {
		"clients":         18,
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
		"recordings":      3,
	},
	// 0.46: features, shared storage and Procy storage (clients 22), before device profiles (23)
	"0.46": {
		"clients":         22,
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
		"recordings":      3,
	},
	// 0.47: device profiles (clients 23), before tunnels in them (24)
	"0.47": {
		"clients":         23,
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
		"recordings":      3,
	},
	// 0.48: tunnels in device profiles (clients 24), before storage in them (25)
	"0.48": {
		"clients":         24,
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
		"recordings":      3,
	},
	// 0.49: storage in device profiles (clients 25), before backups (26)
	"0.49": {
		"clients":         25,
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
		"recordings":      3,
	},
	// 0.51: backups (clients 26), before direct connections (clients 27, tunnel_activity 6)
	"0.51": {
		"clients":         26,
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
		"recordings":      3,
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

// KeptFor returns, for a set the given release doesn't open, the version of the first later release that does: going
// back to the release keeps the set's file there, so that each later release can start on it again (one that finds a
// version it doesn't know runs without the set). False if the release opens the set, or no release does.
func KeptFor(release, set string) (uint, bool) {
	if _, opens := releases[release][set]; opens {
		return 0, false
	}
	for _, later := range Releases() {
		if later <= release {
			continue
		}
		if v, ok := releases[later][set]; ok {
			return v, true
		}
	}
	return 0, false
}
