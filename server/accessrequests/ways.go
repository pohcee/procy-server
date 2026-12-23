package accessrequests

import "github.com/pohcee/procy-server/server/clients"

// Kinds of approval (Request.Kind).
const (
	// KindDevice is the approval of release 1: the whole device, or one service on it (Request.Service).
	KindDevice = "device"
	// KindRecordedTerminal lets its holder open the device's terminal in the browser, recorded as required whatever
	// the organization's recording mode, and nothing else (Allows).
	KindRecordedTerminal = "recorded_terminal"
)

// allowed is, for each kind of approval, the ways into a device it lets a person use. It is the only place that says
// so: a kind or a way that isn't here (a kind of a newer server in a mixed cluster, a way in added later) allows
// nothing. Schedules and public ports aren't here: no approval allows them.
var allowed = map[string]map[clients.UseKind]bool{
	KindDevice: {
		clients.UseDevice:           true,
		clients.UseService:          true,
		clients.UseRecordedTerminal: true,
	},
	KindRecordedTerminal: {
		clients.UseRecordedTerminal: true,
	},
}

// Allows reports whether an approval of kind lets its holder use a device by way (the scope, Request.Covers, is
// checked apart).
func Allows(kind string, way clients.UseKind) bool {
	return allowed[kind][way]
}

// KnownKind reports whether this release knows kind.
func KnownKind(kind string) bool {
	_, ok := allowed[kind]
	return ok
}

// EffectiveKind is what an approval of kind is for on a device that policies apply to: a device approval is a recorded
// terminal one there when any of them requires that (a group that requires it wins over one that doesn't).
func EffectiveKind(kind string, policies []Policy) string {
	if kind == KindDevice && RecordedOnly(policies) {
		return KindRecordedTerminal
	}
	return kind
}

// RecordedOnly reports whether any of policies requires approvals of recorded terminals only.
func RecordedOnly(policies []Policy) bool {
	for _, p := range policies {
		if p.RecordedTerminalOnly {
			return true
		}
	}
	return false
}

// narrower reports whether an approval of kind to is never more than one of kind from: the same, or a recorded
// terminal instead of the device.
func narrower(from, to string) bool {
	return from == to || from == KindDevice && to == KindRecordedTerminal
}
