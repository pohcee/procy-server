package chserver

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/gorilla/mux"

	rportplus "github.com/pohcee/procy-server/plus"
	"github.com/pohcee/procy-server/server/api"
	errors2 "github.com/pohcee/procy-server/server/api/errors"
	"github.com/pohcee/procy-server/server/api/users"
	"github.com/pohcee/procy-server/server/bearer"
	"github.com/pohcee/procy-server/server/clients/clienttunnel"
	"github.com/pohcee/procy-server/server/remotesession"
	"github.com/pohcee/procy-server/server/routes"
	"github.com/pohcee/procy-server/share/enums"
	"github.com/pohcee/procy-server/share/logger"
)

func (al *APIListener) wrapStaticPassModeMiddleware(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if al.userService.GetProviderType() == enums.ProviderSourceStatic {
			al.jsonError(w, errors2.APIError{
				HTTPStatus: http.StatusBadRequest,
				Message:    "server runs on a static user-password pair, please use JSON file or database for user data",
			})
			return
		}
		next.ServeHTTP(w, r)
	}
}

func (al *APIListener) wrapAdminAccessMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if al.insecureForTests {
			next.ServeHTTP(w, r)
			return
		}

		user, err := al.getUserModelForAuth(r.Context())
		if err != nil {
			al.jsonError(w, err)
			return
		}

		if user.IsAdmin() {
			next.ServeHTTP(w, r)
			return
		}

		al.jsonError(w, errors2.APIError{
			Message: fmt.Sprintf(
				"current user should belong to %s group to access this resource",
				users.Administrators,
			),
			HTTPStatus: http.StatusForbidden,
		})
	})
}

func (al *APIListener) wrapTotPEnabledMiddleware(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !al.config.API.TotPEnabled {
			al.jsonErrorResponseWithTitle(w, http.StatusBadRequest, "TotP is disabled")
			return
		}

		next.ServeHTTP(w, r)
	}
}

func (al *APIListener) wrapWithAuthMiddleware(isBearerOnly bool) mux.MiddlewareFunc {
	return func(f http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			authorized, username, err := al.lookupUser(r, isBearerOnly)
			if bearer.IsStale(err) {
				// a token of ours whose session expired: not a failed login, no ban
				al.jsonErrorResponse(w, http.StatusUnauthorized, errors.New("unauthorized"))
				return
			}
			if errors.Is(err, ErrThatPasswordHasExpired) {
				// the right password, but expired: sign in and change it (not a server error)
				al.jsonErrorResponseWithTitle(w, http.StatusUnauthorized, err.Error())
				return
			}
			if err != nil {
				al.Logf(logger.LogLevelError, err.Error())
				if errors.Is(err, ErrTooManyRequests) {
					al.jsonErrorResponse(w, http.StatusTooManyRequests, err)
					return
				}
				al.jsonErrorResponse(w, http.StatusInternalServerError, err)
				return
			}

			if !al.handleBannedIPs(r, authorized) {
				return
			}

			if !authorized || username == "" {
				al.banUser(r.Context(), username)
				al.jsonErrorResponse(w, http.StatusUnauthorized, errors.New("unauthorized"))
				return
			}

			// a bearer token's session was extended and recorded the access while it was checked (checkBearerToken)
			newCtx := api.WithUser(r.Context(), username)

			f.ServeHTTP(w, r.WithContext(newCtx))
		})
	}
}

// isClientDetailsRead: r is GET /clients/{client_id} itself, the device's details.
func isClientDetailsRead(r *http.Request) bool {
	if r.Method != http.MethodGet {
		return false
	}
	route := mux.CurrentRoute(r)
	if route == nil {
		return false
	}
	tpl, err := route.GetPathTemplate()
	return err == nil && (strings.HasSuffix(tpl, "/clients/{"+routes.ParamClientID+"}") ||
		strings.HasSuffix(tpl, "/clients/{"+routes.ParamClientID+"}/access"))
}

func (al *APIListener) wrapClientAccessMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if al.insecureForTests {
			next.ServeHTTP(w, r)
			return
		}

		vars := mux.Vars(r)
		clientID := vars[routes.ParamClientID]
		if clientID == "" {
			al.jsonErrorResponseWithTitle(w, http.StatusBadRequest, fmt.Sprintf("Missing %q route param.", routes.ParamClientID))
			return
		}

		curUser, err := al.getUserModelForAuth(r.Context())
		if err != nil {
			al.jsonError(w, err)
			return
		}

		clientGroups, err := al.clientGroupProvider.GetAll(r.Context())
		if err != nil {
			al.jsonError(w, err)
			return
		}
		if isClientDetailsRead(r) {
			// reading what a device is needs no approved access request: the person sees what they ask for
			err = al.clientService.CheckClientVisible(r.Context(), clientID, curUser, clientGroups)
		} else {
			err = vncRefusal(r, al.clientService.CheckClientAccess(r.Context(), clientID, curUser, clientGroups))
		}
		if err != nil {
			al.jsonError(w, err)
			return
		}

		next.ServeHTTP(w, r)
	})
}

func (al *APIListener) extendedPermissionDeleteTunnelRaw(ctx context.Context, tunnel *clienttunnel.Tunnel, currUser *users.User) error {
	// TODO: this should be moved in the permission middleware
	if rportplus.IsPlusEnabled(al.config.PlusConfig) && !currUser.IsAdmin() && tunnel.Owner != currUser.Username {
		plusPermissionCapability := al.plusManager.GetExtendedPermissionCapabilityEx()
		tr, _ := al.userService.GetEffectiveUserExtendedPermissions(ctx, currUser)
		if tr != nil {
			err := plusPermissionCapability.ValidateExtendedDeleteNonOwnedTunnelPermissionRaw(tr)
			if err != nil {
				return err
			}
		}
	}
	return nil
}

func (al *APIListener) extendedPermissionCommandRaw(ctx context.Context, cmd string, currUser *users.User) error {
	if rportplus.IsPlusEnabled(al.config.PlusConfig) {
		// check only if plus is enabled, no error otherwise
		plusPermissionCapability := al.plusManager.GetExtendedPermissionCapabilityEx()
		_, cr := al.userService.GetEffectiveUserExtendedPermissions(ctx, currUser)
		if cr != nil {
			err := plusPermissionCapability.ValidateExtendedCommandPermissionRaw(cmd, false, cr)
			if err != nil {
				return err
			}
		}
	}
	return nil
}

// anyPermissionMiddleware lets users with at least one of permissions pass. Like permissionsMiddleware it lets only
// administrators pass when the user store can't evaluate group permissions. It doesn't know the extended permissions
// of the plus plugin, which restrict tunnel and command requests by what is in them.
func (al *APIListener) anyPermissionMiddleware(permissions ...string) mux.MiddlewareFunc {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if al.insecureForTests {
				next.ServeHTTP(w, r)
				return
			}
			currUser, err := al.getUserModelForAuth(r.Context())
			if err != nil {
				al.jsonError(w, err)
				return
			}
			if err := al.checkAnyPermission(r.Context(), currUser, permissions); err != nil {
				al.jsonError(w, err)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

func (al *APIListener) checkAnyPermission(ctx context.Context, user *users.User, permissions []string) error {
	if !al.userService.SupportsGroupPermissions() {
		if user.IsAdmin() {
			return nil
		}
		return errors2.APIError{
			Message:    fmt.Sprintf("permission %q requires group permissions, which the configured user store does not support", strings.Join(permissions, `" or "`)),
			HTTPStatus: http.StatusForbidden,
		}
	}
	has, err := al.userService.GetEffectiveUserPermissions(ctx, user)
	if err != nil {
		return err
	}
	for _, p := range permissions {
		if has[p] {
			return nil
		}
	}
	return errors2.APIError{
		Message:    fmt.Sprintf("user does not have %s permission", `"`+strings.Join(permissions, `" or "`)+`"`),
		HTTPStatus: http.StatusForbidden,
	}
}

// checkUnrestrictedTunnels refuses users whose tunnels the plus plugin restricts (to ports, schemes, ...): it judges
// tunnel requests only, so a terminal would get around it.
func (al *APIListener) checkUnrestrictedTunnels(ctx context.Context, user *users.User) error {
	if !rportplus.IsPlusEnabled(al.config.PlusConfig) {
		return nil
	}
	if restrictions, _ := al.userService.GetEffectiveUserExtendedPermissions(ctx, user); restrictions != nil {
		return &remotesession.Error{Code: remotesession.CodeTargetNotAllowed,
			Message: "Your tunnel permission is restricted, so you can't open terminals. Open a tunnel instead."}
	}
	return nil
}

func (al *APIListener) permissionsMiddleware(permission string) mux.MiddlewareFunc {
	return al.permissionsMiddlewareSaying(permission, "")
}

// permissionsMiddlewareSaying is permissionsMiddleware; a user without the permission gets message, when set, in
// place of the store's (the same status and error code).
func (al *APIListener) permissionsMiddlewareSaying(permission, message string) mux.MiddlewareFunc {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if al.insecureForTests {
				next.ServeHTTP(w, r)
				return
			}

			currUser, err := al.getUserModelForAuth(r.Context())
			if err != nil {
				al.jsonError(w, err)
				return
			}

			if !al.userService.SupportsGroupPermissions() {
				// The user store can't evaluate group permissions (JSON auth_file, or a database
				// without auth_group_details_table): deny by default, only administrators pass.
				if !currUser.IsAdmin() {
					al.jsonErrorResponseWithTitle(w, http.StatusForbidden,
						fmt.Sprintf("permission %q requires group permissions, which the configured user store does not support", permission))
					return
				}
			} else {
				err = al.userService.CheckPermission(r.Context(), currUser, permission)
				var refused errors2.APIError
				if err != nil && message != "" && errors.As(err, &refused) && refused.HTTPStatus == http.StatusForbidden {
					refused.Message = message
					err = refused
				}
				if err != nil {
					al.jsonError(w, err)
					return
				}
				if rportplus.IsPlusEnabled(al.config.PlusConfig) &&
					(permission == users.PermissionTunnels ||
						permission == users.PermissionCommands ||
						permission == users.PermissionScheduler) {
					plusPermissionCapability := al.plusManager.GetExtendedPermissionCapabilityEx()
					al.Debugf("extended \"%s\" permission middleware: %v %v", permission, r.Method, r.URL.Path)
					tr, cr := al.userService.GetEffectiveUserExtendedPermissions(r.Context(), currUser)
					switch permission {
					case users.PermissionTunnels:
						if tr != nil {
							err = plusPermissionCapability.ValidateExtendedTunnelPermission(r, tr)
						}
					case users.PermissionCommands, users.PermissionScheduler:
						if cr != nil {
							err = plusPermissionCapability.ValidateExtendedCommandPermission(r, cr)
						}
					}
					if err != nil {
						al.jsonErrorResponseWithDetail(w, http.StatusBadRequest, "", err.Error(), "")
						return
					}
				}
			}
			next.ServeHTTP(w, r)
		})
	}
}
