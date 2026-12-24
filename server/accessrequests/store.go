package accessrequests

import (
	"context"
	"time"
)

// Filter selects requests for List. Zero fields select everything.
type Filter struct {
	RequestedBy string
	ClientID    string
	ClientIDs   []string // any of these devices
	Kind        string
	States      []string
	// Running: only approvals that run now (by the store's clock).
	Running bool
	Limit   int // 0: DefaultListLimit
}

// DefaultListLimit is the most requests List returns, newest first.
const DefaultListLimit = 500

// Store keeps policies and requests of the organization of ctx (tenant). Every time it sets or compares is by its
// own clock: the database's in a cluster, so that nodes whose clocks differ agree on when an approval ends.
type Store interface {
	Policies(ctx context.Context) ([]Policy, error)
	SetPolicy(ctx context.Context, p Policy) (Policy, error)
	// DeletePolicy reports whether there was one.
	DeletePolicy(ctx context.Context, groupID string) (bool, error)

	// Create stores a new pending request; it sets CreatedAt.
	Create(ctx context.Context, r *Request) error
	// Get returns ErrNotFound for none.
	Get(ctx context.Context, id string) (*Request, error)
	List(ctx context.Context, f Filter) ([]Request, error)

	// Approve approves a pending request that hasn't waited longer than pendingFor, from now for minutes. kind "" keeps
	// the kind asked for; a recorded kind narrows a device request to it (its service is kept), KindRecordedTerminal or
	// KindRecordedDesktop one of KindRecordedSession. ErrConflict when it isn't pending (any more); ErrWider for a kind
	// that isn't narrower than the one asked for.
	Approve(ctx context.Context, id, by string, minutes int, comment string, pendingFor time.Duration, kind string) (*Request, error)
	// Deny denies a pending request. ErrConflict when it isn't pending.
	Deny(ctx context.Context, id, by, comment string) (*Request, error)
	// Cancel withdraws a pending request. ErrConflict when it isn't pending.
	Cancel(ctx context.Context, id, by string) (*Request, error)
	// End ends a running approval now, with reason. ErrConflict when it doesn't run.
	End(ctx context.Context, id, by, reason string) (*Request, error)

	// Running returns the approvals of username for clientID ("": every device) that run now, with what is left of
	// each.
	Running(ctx context.Context, username, clientID string) ([]Grant, error)
	// MarkUsed records the first use of a request, and reports whether this was it.
	MarkUsed(ctx context.Context, id string) (bool, error)
	// NarrowToRecorded rewrites the device requests (of the device or one service) of clientIDs that wait or run to
	// kind, a recorded kind, with NarrowSQL, and returns them as they are now. Nodes of release 1 then read them as
	// nothing (release 2 the new kinds too), and turning the policy off doesn't widen them again.
	NarrowToRecorded(ctx context.Context, kind string, clientIDs []string) ([]Request, error)

	// Gating returns the policies, and the groups with a policy each of clientIDs is held in (Gating.Held; nil
	// clientIDs: every client), in one read. A client is held in a group by its own membership (not released), or,
	// without a row of its own in the group, by a membership of another client with the same credential that wasn't
	// shared (Member.AuthShared): the credential is read from the stored clients.
	Gating(ctx context.Context, clientIDs []string) (Gating, error)
	// NoteMembers records that each client (key) matches the groups (value); only groups with a policy are kept, a
	// membership already recorded is left as it is, and a released one is a membership again. A new membership keeps
	// the client's stored credential, and whether another client that isn't held in any group (by a membership of its
	// own or through the credential) uses it too.
	NoteMembers(ctx context.Context, matching map[string][]string) error
	// DeviceGating is NoteMembers for one client, then Gating for it: what a device process does at a device's
	// connect and before a public port (GatingSource).
	DeviceGating(ctx context.Context, clientID string, matching []string) (Gating, error)
	// HoldByAuth records the clients that Gating holds by another client's credential as members of their own
	// (ViaAuth, LeftAt now), and returns them: for the audit log, the administrators' mail and a release.
	HoldByAuth(ctx context.Context) ([]Member, error)
	// Members returns every membership of the organization, released ones included.
	Members(ctx context.Context) ([]Member, error)
	// SetLeft records that the client no longer matches the group (left) or matches it again, and reports whether
	// that changed anything. Released memberships aren't changed.
	SetLeft(ctx context.Context, clientID, groupID string, left bool) (bool, error)
	// SetNotice records what the sweep told about a membership (Member.MailedOn, AuditDay, AuditCount).
	SetNotice(ctx context.Context, m Member) error
	// ReleaseMember lets a member go (an administrator released the device), and reports whether it was held.
	ReleaseMember(ctx context.Context, clientID, groupID string) (bool, error)
	// ClientKnown reports whether the client has, or had, a membership or a request.
	ClientKnown(ctx context.Context, clientID string) (bool, error)
	// DeviceExists reports whether the server stores the device clientID (the clients table next to this store's):
	// what decides that a device is gone (Manager.EndGone). Any failure is an error, never false.
	DeviceExists(ctx context.Context, clientID string) (bool, error)

	// Sweep expires the pending requests older than pendingFor, and claims the approvals that ended (by time or
	// early) and whose end wasn't recorded yet: it sets ended_at and end_reason of those that ran out. Each request
	// is returned once, on one node.
	Sweep(ctx context.Context, pendingFor time.Duration) (expired, ended []Request, err error)
}
