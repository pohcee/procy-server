package chserver

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/pohcee/procy-server/server/operatoraccess"
	"github.com/pohcee/procy-server/share/tenant"
)

// ClientMover moves a client (device) from one organization (tenant) to another (Postgres nodes): its record, the
// state it reported, its stored tunnels and its credential go to the target in one transaction, so the device logs in
// to the target with the credential it has, and nothing of it is left that would let it connect to the source.
// The credentials saved for it and the SSH host keys it was trusted with are deleted: they are the source's.
// History (jobs, audit log, monitoring, tunnel activity, usage) stays with the source.
type ClientMover interface {
	// MoveClient moves m.ClientID from m.From to m.To, or returns one of the ErrMove* errors (possibly wrapped).
	MoveClient(ctx context.Context, m ClientMove) (*MovedClient, error)
	// ReleaseMovedClient ends a session the client got in from after all (a device whose login raced the move: it
	// found its credential in from just before the commit) as MoveClient ended the one it had, unless its credential
	// (clientAuthID) is back in from.
	ReleaseMovedClient(ctx context.Context, from tenant.ID, clientID, clientAuthID string) error
}

// ClientMove is a request to move a client.
type ClientMove struct {
	ClientID string
	From, To tenant.ID
	// By is who moves the client, written to the audit logs.
	By MoveActor
	// Operator: a platform operator moves it (the operator API). Then By need not be a member of either
	// organization, the source may be suspended, and the move is also written to the system tenant's audit log.
	// Otherwise By must be an administrator of To (the API checked From).
	Operator bool
	// Reason is the operator's reason (Operator only), for the emails to the source's and the target's administrators.
	Reason string
}

// MoveActor is who moves a client.
type MoveActor struct {
	Username string
	RemoteIP string
}

// MovedClient is what a move did.
type MovedClient struct {
	ClientID     string    `json:"client_id"`
	ClientAuthID string    `json:"client_auth_id"`
	From         tenant.ID `json:"from"`
	To           tenant.ID `json:"to"`
	// StoredTunnels is how many stored tunnels moved with the client.
	StoredTunnels int `json:"stored_tunnels"`
	// AccessNotice (an operator's move): whether the source organization's administrators are emailed.
	AccessNotice *operatoraccess.Answer `json:"access_notice,omitempty"`
}

// MoveHasDoorsError is ErrMoveHasDoors with the names of the doors.
type MoveHasDoorsError struct{ Doors []string }

func (e *MoveHasDoorsError) Error() string {
	return fmt.Sprintf("%v: %s", ErrMoveHasDoors, strings.Join(e.Doors, ", "))
}

func (e *MoveHasDoorsError) Unwrap() error { return ErrMoveHasDoors }

// Errors of ClientMover.MoveClient.
var (
	// ErrMoveNotFound: the source has no client with the id.
	ErrMoveNotFound = errors.New("client not found")
	// ErrMoveSameOrganization: source and target are the same.
	ErrMoveSameOrganization = errors.New("the client is in this organization already")
	// ErrMoveNotAdmin: the user is not an administrator (or not a member) of the target.
	ErrMoveNotAdmin = errors.New("you are not an administrator of the target organization")
	// ErrMoveTargetUnknown: the target doesn't exist or is reserved (operators only; others get ErrMoveNotAdmin).
	ErrMoveTargetUnknown = errors.New("no such organization")
	// ErrMoveTargetInactive: the target is not active (suspended).
	ErrMoveTargetInactive = errors.New("the target organization is not active")
	// ErrMoveTargetLimit: the target has as many devices as its limit allows.
	ErrMoveTargetLimit = errors.New("the target organization has reached its device limit")
	// ErrMoveIDTaken: the target has a client with the same id.
	ErrMoveIDTaken = errors.New("the target organization has a client with the same id")
	// ErrMoveNoCredential: the client's credential (client auth id) is not one of the source's stored
	// credentials, so it can't be moved with the client.
	ErrMoveNoCredential = errors.New("the client's credential is not stored in this organization")
	// ErrMoveSharedCredential: other clients of the source log in with the same credential; moving it would move
	// their access too.
	ErrMoveSharedCredential = errors.New("the client's credential is shared with other clients")
	// ErrMoveHasDoors: a tunnel between devices of the source names the client as its entry or its exit (MoveHasDoorsError).
	ErrMoveHasDoors = errors.New("the client has tunnels to or from other devices")
)
