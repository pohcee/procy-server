package chserver

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/gorilla/mux"

	"github.com/pohcee/procy-server/server/accessrequests"
	"github.com/pohcee/procy-server/server/api"
	"github.com/pohcee/procy-server/server/bearer"
	"github.com/pohcee/procy-server/server/operator"
	"github.com/pohcee/procy-server/server/operatoraccess"
	"github.com/pohcee/procy-server/server/routes"
	chshare "github.com/pohcee/procy-server/share"
	"github.com/pohcee/procy-server/share/tenant"
)

// moveRecheckDelay is when a move checks once more that the device has no session left in the source: a device
// whose login found its credential there just before the commit registers its session after the move ended the
// old one. Well under a session renewal, so such a session never lives long.
var moveRecheckDelay = 5 * time.Second

// errCodeDeviceHasDoors is the error code of a move refused because a tunnel between devices names the device.
const errCodeDeviceHasDoors = "device_has_doors"

type moveClientRequest struct {
	// Organization is the id of the target organization.
	Organization string `json:"organization"`
	// Reason (platform operators only) is shown in the emails to both organizations' administrators.
	Reason string `json:"reason,omitempty"`
}

// handleMoveClient handles POST /clients/{client_id}/move (administrators, Postgres nodes): moves the client to
// another organization the user is an administrator of. Only a session token may move: API tokens and passwords sent
// with each request are bound to one organization. The target's sign-in policy applies as for switching to it.
func (al *APIListener) handleMoveClient(w http.ResponseWriter, req *http.Request) {
	ctx := req.Context()
	if _, _, basic := req.BasicAuth(); basic {
		al.jsonErrorResponseWithTitle(w, http.StatusForbidden, "moving a client to another organization needs a session token: API tokens and passwords sent with each request are bound to one organization")
		return
	}
	var in moveClientRequest
	if err := parseRequestBody(req.Body, &in); err != nil {
		al.jsonError(w, err)
		return
	}
	if in.Organization == "" {
		al.jsonErrorResponseWithTitle(w, http.StatusBadRequest, "organization is required")
		return
	}
	from, err := tenant.FromContext(ctx)
	if err != nil {
		al.jsonError(w, err)
		return
	}
	user, err := al.getUserModelForAuth(ctx)
	if err != nil {
		al.jsonError(w, err)
		return
	}
	to := tenant.ID(in.Organization)
	if to != from && al.memberships != nil {
		// as for switching to it: the target's sign-in policy must allow how this session signed in. Checked only for
		// an active organization the login is a member of; the mover refuses the others without saying more.
		orgs, err := al.memberships.Organizations(ctx, user.Username)
		if err != nil {
			al.jsonError(w, err)
			return
		}
		for _, o := range orgs {
			if o.ID != in.Organization {
				continue
			}
			policy, err := al.signInPolicy(tenant.WithID(ctx, to), user.Username)
			if err != nil {
				al.jsonError(w, err)
				return
			}
			if sessionAuthMethod(req, al.config.API.JWTSecret) == bearer.AuthMethodOIDC {
				if provider := al.sessionAuthProvider(req); !al.oidcAllowedVia(policy, provider) {
					al.jsonErrorResponseWithTitle(w, http.StatusForbidden, fmt.Sprintf("you can't use %s sign-in in %q: %s",
						al.oidcLogin.name(provider), in.Organization, al.otherSignIn(policy)))
					return
				}
			} else if !policy.PasswordAllowed() {
				al.respondSignInError(w, al.errOIDCRequired())
				return
			}
		}
	}
	al.moveClient(w, req, ClientMove{
		ClientID: mux.Vars(req)[routes.ParamClientID],
		From:     from,
		To:       to,
		By:       MoveActor{Username: user.Username, RemoteIP: chshare.RemoteIP(req)},
	})
}

// handleOperatorMoveClient handles POST /operator/organizations/{id}/clients/{client_id}/move (platform operators):
// moves a client of any organization (active or suspended) to another active one. Also written to the system
// tenant's audit log, and emailed to both organizations' administrators (operatoraccess; the target isn't told
// the source).
func (al *APIListener) handleOperatorMoveClient(w http.ResponseWriter, req *http.Request) {
	var in moveClientRequest
	if err := parseRequestBody(req.Body, &in); err != nil {
		al.jsonError(w, err)
		return
	}
	if in.Organization == "" {
		al.jsonErrorResponseWithTitle(w, http.StatusBadRequest, "organization is required")
		return
	}
	reason, err := operatoraccess.CheckReason(in.Reason)
	if err != nil {
		al.jsonErrorResponseWithTitle(w, http.StatusBadRequest, err.Error())
		return
	}
	by := operator.ActorOf(req)
	vars := mux.Vars(req)
	al.moveClient(w, req, ClientMove{
		ClientID: vars[routes.ParamClientID],
		From:     tenant.ID(vars["id"]),
		To:       tenant.ID(in.Organization),
		By:       MoveActor{Username: by.Username, RemoteIP: by.RemoteIP},
		Operator: true,
		Reason:   reason,
	})
}

func (al *APIListener) moveClient(w http.ResponseWriter, req *http.Request, m ClientMove) {
	moved, err := al.clientMover.MoveClient(req.Context(), m)
	if err != nil {
		if errors.Is(err, ErrMoveHasDoors) {
			al.jsonErrorResponseWithErrCode(w, http.StatusConflict, errCodeDeviceHasDoors, moveErrorMessage(err, m))
			return
		}
		if status := moveErrorStatus(err); status != 0 {
			al.jsonErrorResponseWithTitle(w, status, moveErrorMessage(err, m))
			return
		}
		al.jsonErrorResponse(w, http.StatusInternalServerError, err)
		return
	}
	al.afterClientMove(req.Context(), moved)
	if moved.AccessNotice != nil {
		al.wakeOperatorAccess()
	}
	al.Infof("client %q moved from organization %q to %q by %s", moved.ClientID, moved.From, moved.To, m.By.Username)
	al.writeJSONResponse(w, http.StatusOK, api.NewSuccessPayload(moved))
}

// afterClientMove brings this process's clients up to date at once (other processes follow the change feed): the
// client is dropped from the source, closing its connection if this process holds it, and read into the target.
// The node holding the connection elsewhere closes it on its next session renewal. A little later the source is
// checked once more for a session of a device whose login raced the move.
func (al *APIListener) afterClientMove(ctx context.Context, moved *MovedClient) {
	ctx = context.WithoutCancel(ctx)
	src, dst := tenant.WithID(ctx, moved.From), tenant.WithID(ctx, moved.To)
	repo := al.clientService.GetRepo()
	if c, err := repo.GetByID(src, moved.ClientID); err != nil {
		al.Errorf("moved client %q: %v", moved.ClientID, err)
	} else if c != nil {
		if err := al.clientService.ForceDelete(src, c); err != nil {
			al.Errorf("moved client %q: drop it from organization %q here: %v", moved.ClientID, moved.From, err)
		}
	}
	if err := repo.Refresh(dst, moved.ClientID); err != nil {
		al.Errorf("moved client %q: %v", moved.ClientID, err)
	}
	// approvals belong to the organization the device was in when they were given
	al.endAccessRequestsFor(src, accessrequests.Filter{ClientID: moved.ClientID})
	al.endAccessRequestsFor(dst, accessrequests.Filter{ClientID: moved.ClientID})
	mover := al.clientMover
	time.AfterFunc(moveRecheckDelay, func() {
		rctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		if err := mover.ReleaseMovedClient(rctx, moved.From, moved.ClientID, moved.ClientAuthID); err != nil {
			al.Errorf("moved client %q: recheck its sessions in organization %q: %v", moved.ClientID, moved.From, err)
		}
	})
}

// moveErrorStatus is the HTTP status of a refused move, 0 for an error that is not a refusal.
func moveErrorStatus(err error) int {
	switch {
	case errors.Is(err, ErrMoveNotFound), errors.Is(err, ErrMoveTargetUnknown):
		return http.StatusNotFound
	case errors.Is(err, ErrMoveSameOrganization):
		return http.StatusBadRequest
	case errors.Is(err, ErrMoveNotAdmin):
		return http.StatusForbidden
	case errors.Is(err, ErrMoveTargetInactive), errors.Is(err, ErrMoveTargetLimit), errors.Is(err, ErrMoveIDTaken),
		errors.Is(err, ErrMoveNoCredential), errors.Is(err, ErrMoveSharedCredential):
		return http.StatusConflict
	}
	return 0
}

// moveErrorMessage is the message of a refused move.
func moveErrorMessage(err error, m ClientMove) string {
	switch {
	case errors.Is(err, ErrMoveNotFound):
		return fmt.Sprintf("client with id %q not found", m.ClientID)
	case errors.Is(err, ErrMoveTargetUnknown):
		return fmt.Sprintf("organization %q not found", m.To)
	case errors.Is(err, ErrMoveNotAdmin):
		return fmt.Sprintf("you are not an administrator of organization %q: you must be an administrator of both organizations to move a client", m.To)
	case errors.Is(err, ErrMoveSharedCredential):
		return fmt.Sprintf("%v: other clients log in with the client's credential, which would move with it; give the client a credential of its own first", err)
	case errors.Is(err, ErrMoveHasDoors):
		return fmt.Sprintf("%v; delete these tunnels, or give them another device, first", err)
	case errors.Is(err, ErrMoveNoCredential):
		return fmt.Sprintf("%v: the client can't log in to the other organization without it", err)
	}
	return err.Error()
}
