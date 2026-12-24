package accessrequests

import "github.com/pohcee/procy-server/server/clients"

// Kinds of approval (Request.Kind).
const (
	// KindDevice is the approval of release 1: the whole device, or one service on it (Request.Service).
	KindDevice = "device"
	// KindRecordedTerminal lets its holder open the device's terminal in the browser, recorded as required whatever
	// the organization's recording mode, and nothing else (Allows).
	KindRecordedTerminal = "recorded_terminal"
	// KindRecordedDesktop lets its holder open the device's remote desktop on the website, recorded as required
	// whatever the organization's recording mode, and nothing else (Allows).
	KindRecordedDesktop = "recorded_desktop"
	// KindRecordedSession is both: a recorded terminal or a recorded desktop.
	KindRecordedSession = "recorded_session"
	// KindNone is no kind: what a device's groups allow together when one allows recorded terminals only and another
	// recorded desktops only (DeviceStatus.RecordedKind). It is never stored, and allows nothing.
	KindNone = "none"
)

// allowed is, for each kind of approval, the ways into a device it lets a person use. It is the only place that says
// so: a kind or a way that isn't here (a kind of a newer server in a mixed cluster, a way in added later) allows
// nothing. Schedules and public ports aren't here: no approval allows them.
var allowed = map[string]map[clients.UseKind]bool{
	KindDevice: {
		clients.UseDevice:           true,
		clients.UseService:          true,
		clients.UseRecordedTerminal: true,
		clients.UseRecordedDesktop:  true,
	},
	KindRecordedTerminal: {
		clients.UseRecordedTerminal: true,
	},
	KindRecordedDesktop: {
		clients.UseRecordedDesktop: true,
	},
	KindRecordedSession: {
		clients.UseRecordedTerminal: true,
		clients.UseRecordedDesktop:  true,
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

// The recorded ways a recorded kind is made of, as bits: what kinds have in common is the kind of their common bits.
const (
	recTerminal = 1 << iota
	recDesktop
	recAll = recTerminal | recDesktop
)

// recordedBits are the recorded ways of kind: none for a kind that isn't recorded, or that this release doesn't know.
func recordedBits(kind string) int {
	switch kind {
	case KindRecordedTerminal:
		return recTerminal
	case KindRecordedDesktop:
		return recDesktop
	case KindRecordedSession:
		return recAll
	}
	return 0
}

// recordedKind is the kind of bits; "" for none, which allows nothing.
func recordedKind(bits int) string {
	switch bits {
	case recTerminal:
		return KindRecordedTerminal
	case recDesktop:
		return KindRecordedDesktop
	case recAll:
		return KindRecordedSession
	}
	return ""
}

// IsRecordedKind reports whether kind is one of the recorded kinds this release knows.
func IsRecordedKind(kind string) bool { return recordedBits(kind) != 0 }

// HasDesktop reports whether an approval of kind may be for a recorded desktop (KindRecordedDesktop or
// KindRecordedSession).
func HasDesktop(kind string) bool { return recordedBits(kind)&recDesktop != 0 }

// RequiredKind is the kind the approvals of a device that policies apply to are of: restricted when any of them
// requires recorded sessions, and then the kind every one of those allows ("" when they allow nothing together: a
// group of recorded terminals only and one of recorded desktops only).
func RequiredKind(policies []Policy) (kind string, restricted bool) {
	bits := recAll
	for _, p := range policies {
		if k := p.Recorded(); k != "" {
			restricted = true
			bits &= recordedBits(k)
		}
	}
	if !restricted {
		return "", false
	}
	return recordedKind(bits), true
}

// EffectiveKind is what an approval of kind is for on a device that policies apply to: where any of them requires
// recorded sessions, a device approval is one of the kind they require together (RequiredKind), and a recorded one
// keeps only what they allow too. "" allows nothing. A kind this release doesn't know stays as it is: it allows
// nothing anyway.
func EffectiveKind(kind string, policies []Policy) string {
	required, restricted := RequiredKind(policies)
	switch {
	case !restricted || !KnownKind(kind):
		return kind
	case kind == KindDevice:
		return required
	}
	return recordedKind(recordedBits(kind) & recordedBits(required))
}

// RecordedOnly reports whether any of policies requires approvals of recorded sessions only.
func RecordedOnly(policies []Policy) bool {
	_, restricted := RequiredKind(policies)
	return restricted
}

// Narrower is narrower, for the stores.
func Narrower(from, to string) bool { return narrower(from, to) }

// narrower reports whether an approval of kind to is never more than one of kind from: the same, a recorded kind
// instead of the device, or a part of recorded sessions.
func narrower(from, to string) bool {
	switch {
	case from == to:
		return true
	case from == KindDevice:
		return IsRecordedKind(to)
	}
	f, t := recordedBits(from), recordedBits(to)
	return f != 0 && t != 0 && f&t == t
}
