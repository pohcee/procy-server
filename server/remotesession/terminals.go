package remotesession

import (
	"cmp"
	"slices"
	"strings"
	"time"

	"github.com/pohcee/procy-server/share/tenant"
)

// ReasonRecordingRequired ends a terminal that isn't recorded, in an organization that now requires recording.
const ReasonRecordingRequired = "recording_required"

// Terminal is an open terminal session (SSH, in the browser) on this server.
type Terminal struct {
	Info
	Owner    Owner
	Recorded bool
}

func (s *session) terminal() bool {
	return s.info.Kind == KindSSH && s.drive == nil && s.desktop == nil
}

// Terminals returns the open terminal sessions of an organization on this server, oldest first; of all organizations
// for "".
func (m *Manager) Terminals(id tenant.ID) []Terminal {
	var list []Terminal
	for _, s := range m.those(func(s *session) bool { return s.terminal() && (id == "" || s.owner.Tenant == id) }) {
		list = append(list, Terminal{s.snapshot(), s.owner, s.recording.Load()})
	}
	slices.SortFunc(list, func(a, b Terminal) int {
		return cmp.Or(a.StartedAt.Compare(b.StartedAt), strings.Compare(a.SessionID, b.SessionID))
	})
	return list
}

// EndUnrecorded ends the terminal sessions of an organization on this server that aren't recorded and started before
// then. It returns how many it ended.
func (m *Manager) EndUnrecorded(id tenant.ID, before time.Time) int {
	n := 0
	for _, s := range m.those(func(s *session) bool { return s.terminal() && s.owner.Tenant == id }) {
		if !s.recording.Load() && s.snapshot().StartedAt.Before(before) {
			s.end(ReasonRecordingRequired, nil)
			n++
		}
	}
	return n
}

func (s *session) isDesktop() bool { return s.info.Kind == KindRDP && s.desktop != nil }

// Desktops is Terminals for the remote desktops on the website.
func (m *Manager) Desktops(id tenant.ID) []Terminal {
	var list []Terminal
	for _, s := range m.those(func(s *session) bool { return s.isDesktop() && (id == "" || s.owner.Tenant == id) }) {
		list = append(list, Terminal{s.snapshot(), s.owner, s.recording.Load()})
	}
	slices.SortFunc(list, func(a, b Terminal) int {
		return cmp.Or(a.StartedAt.Compare(b.StartedAt), strings.Compare(a.SessionID, b.SessionID))
	})
	return list
}

// EndUnrecordedDesktops is EndUnrecorded for the remote desktops.
func (m *Manager) EndUnrecordedDesktops(id tenant.ID, before time.Time) int {
	n := 0
	for _, s := range m.those(func(s *session) bool { return s.isDesktop() && s.owner.Tenant == id }) {
		if !s.recording.Load() && s.snapshot().StartedAt.Before(before) {
			s.end(ReasonRecordingRequired, nil)
			n++
		}
	}
	return n
}
