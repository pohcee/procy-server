package directconn

import (
	"time"

	"github.com/pohcee/procy-server/share/direct/introduce"
	"github.com/pohcee/procy-server/share/session"
)

// States of an Outlook.
const (
	DirectWorks    = "works"    // most others can connect directly
	DirectDepends  = "depends"  // it depends on the other end's network
	DirectUnlikely = "unlikely" // connections will go through the server
	DirectUnknown  = "unknown"  // not checked lately
)

// Reasons of an Outlook beside those of a Check.
const (
	ReasonFailed = "failed" // the last connection that was tried couldn't be made directly
	ReasonMixed  = "mixed"  // some were made directly and some weren't
)

const (
	// outlookLife is how long a check says anything: networks change.
	outlookLife = 3 * time.Hour
	// failureLife is how long a failure does, so that one doesn't keep a device on the server for good; madeLife is for a
	// connection that was made.
	failureLife = time.Hour
	madeLife    = 24 * time.Hour
)

// Outlook is whether a direct connection with a device is to be expected. It is a hint, as the other end's network matters
// as much: who goes by it still tries the direct way, and only waits for it less.
type Outlook struct {
	State  string `json:"state"`
	Reason string `json:"reason,omitempty"`
	// CheckedAt is when the device was asked last, LastDirect when a direct connection with it was made last.
	CheckedAt  *time.Time `json:"checked_at"`
	LastDirect *time.Time `json:"last_direct_at"`
}

// OutlookOf judges what is known of the device.
func OutlookOf(c *Client, r Report, now time.Time) Outlook {
	o := Outlook{State: DirectUnknown, Reason: ReasonNotChecked}
	say := func(state, reason string) Outlook {
		o.State, o.Reason = state, reason
		return o
	}
	k := r.Checked
	if k != nil {
		at := r.CheckedAt
		o.CheckedAt, o.LastDirect = &at, k.LastDirect
	}
	if c == nil || !c.Connected {
		return say(DirectUnknown, ReasonOffline)
	}
	if c.Version < introduce.DeviceVersion {
		return say(DirectUnlikely, ReasonUpdateNeeded)
	}
	if k == nil || now.Sub(r.CheckedAt) > outlookLife {
		return o
	}
	within := func(t *time.Time, d time.Duration) bool { return t != nil && now.Sub(*t) < d }
	is := func(b *bool, v bool) bool { return b != nil && *b == v }
	made, failed := within(k.LastDirect, madeLife), within(k.LastFailed, failureLife)
	// Without UDP to the outside only the device's own network reaches it directly, and the last attempt says whether it does.
	noUDP := is(k.STUN, false) && !is(k.PortReached, true)
	switch {
	case k.Reason == ReasonRefused || k.Reason == ReasonDevice:
		return say(DirectUnlikely, k.Reason)
	case k.Reason == ReasonNoAnswer:
		return say(DirectUnknown, k.Reason)
	case noUDP && (!made || failed && k.LastFailed.After(*k.LastDirect)):
		return say(DirectUnlikely, ReasonDeviceUDP)
	case made && failed:
		return say(DirectDepends, ReasonMixed)
	case failed:
		return say(DirectUnlikely, ReasonFailed)
	case made, is(k.PortReached, true):
		return say(DirectWorks, "")
	case is(k.SamePort, true):
		return say(DirectWorks, "")
	}
	return say(DirectDepends, ReasonNetwork)
}

// Prefers says that people's connections are tried directly unless they say otherwise.
func (s Setting) Prefers() bool {
	return s.ProcyPath == session.PathDirectFirst || s.ProcyPath == session.PathDirect
}
