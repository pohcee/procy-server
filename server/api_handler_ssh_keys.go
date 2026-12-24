package chserver

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"time"

	"github.com/gorilla/mux"

	"github.com/pohcee/procy-server/server/api"
	errors2 "github.com/pohcee/procy-server/server/api/errors"
	"github.com/pohcee/procy-server/server/api/users"
	"github.com/pohcee/procy-server/server/auditlog"
	"github.com/pohcee/procy-server/server/bearer"
	"github.com/pohcee/procy-server/server/membership"
	"github.com/pohcee/procy-server/server/operator"
	"github.com/pohcee/procy-server/server/routes"
	"github.com/pohcee/procy-server/server/sshkeys"
	"github.com/pohcee/procy-server/server/vault"
	"github.com/pohcee/procy-server/share/tenant"
)

// initSSHKeys sets al.sshKeys if repos stores the personal SSH keys of users, which the browser terminals use. Every
// change of a user through userService and others then protects them.
func (al *APIListener) initSSHKeys(repos *Repositories, userService *users.APIService, others ...any) {
	if repos.SSHKeys == nil || al.remoteSessions == nil {
		return
	}
	al.sshKeys = sshkeys.NewService(repos.SSHKeys, al.vaultManager, sshkeys.Events{
		Removed: func(ctx context.Context, username string, keys []sshkeys.Key, reason string) {
			for _, k := range keys {
				e := al.auditLog.Entry(auditlog.ApplicationUserSSHKey, auditlog.ActionDelete).WithContext(ctx)
				if e != nil {
					e.Username = api.GetUser(ctx, al.Logger)
				}
				e.WithID(k.ID).WithRequest(sshKeyAudit{User: username, Name: k.Name, Fingerprint: k.Fingerprint, Reason: reason}).Save()
			}
		},
		User:         userService.GetByUsername,
		Unrecorded:   al.passwordUnrecorded,
		EndSessions:  al.endSessions,
		SessionEnded: al.sessionIDEnded,
		EndAccess:    al.endAccess,
	})
	userService.Guard = al.sshKeys
	for _, s := range others { // they add users too
		if s, ok := s.(interface{ SetUserGuard(g users.Guard) }); ok {
			s.SetUserGuard(al.sshKeys)
		}
	}
}

// passwordUnrecorded is sshkeys.Events.Unrecorded.
func (al *APIListener) passwordUnrecorded(_ context.Context, username string, err error) {
	al.Errorf("can't record who knows the password of %q, who can't use SSH keys without a passphrase until that works and they signed in again: %v",
		username, err)
}

// addSSHKeyRoutes adds the routes of the personal SSH keys. No answer has a private key.
func (al *APIListener) addSSHKeyRoutes(secureAPI, adminOnly *mux.Router) {
	one := "/{" + routes.ParamSSHKeyID + "}"
	secureAPI.HandleFunc("/me/ssh-keys", al.handleGetMySSHKeys).Methods(http.MethodGet)
	secureAPI.HandleFunc("/me/ssh-keys", al.handlePostMySSHKey).Methods(http.MethodPost).Name(routes.SSHKeyWriteRouteName)
	secureAPI.HandleFunc("/me/ssh-keys"+one, al.handlePutMySSHKey).Methods(http.MethodPut)
	secureAPI.HandleFunc("/me/ssh-keys"+one, al.handleDeleteMySSHKey).Methods(http.MethodDelete)
	secureAPI.HandleFunc("/me/ssh-keys"+one+"/sign", al.handleSignWithMySSHKey).Methods(http.MethodPost)
	adminOnly.HandleFunc("/users/{user_id}/ssh-keys", al.handleGetUserSSHKeys).Methods(http.MethodGet)
	adminOnly.HandleFunc("/users/{user_id}/ssh-keys"+one, al.wrapOperatorActing(al.handleDeleteUserSSHKey)).Methods(http.MethodDelete)
}

// loginSession returns the login session that req was authenticated with, nil when it was with a password or an API
// token.
func (al *APIListener) loginSession(req *http.Request) *bearer.AppTokenClaims {
	// basic auth goes first (lookupUser)
	if _, _, basic := req.BasicAuth(); basic {
		return nil
	}
	token, ok := bearer.GetBearerToken(req)
	if !ok {
		return nil
	}
	parsed, err := bearer.ParseToken(token, al.config.API.JWTSecret)
	if err != nil || parsed.AppClaims.Username != api.GetUser(req.Context(), al.Logger) {
		return nil
	}
	return parsed.AppClaims
}

// asOwner returns the context of req, as made by the owner of username (users.AsOwner) if it comes from their own
// login session. An API token isn't enough: administrators make those of service accounts, and scripts keep them.
func (al *APIListener) asOwner(req *http.Request, username string) context.Context {
	ctx := req.Context()
	if s := al.loginSession(req); s != nil && s.Username == username {
		return users.AsOwner(ctx, users.Owner{WithPassword: !s.IsOIDC(), SessionID: s.SessionID, SignedInAt: s.SignedInAt})
	}
	return ctx
}

// protectSSHKeys deletes the keys without a passphrase of a user as whom somebody else could sign in after a change
// that doesn't go through the user service. It must run before the change.
func (al *APIListener) protectSSHKeys(ctx context.Context, username string) error {
	if al.sshKeys == nil {
		return nil
	}
	u, err := al.userService.GetByUsername(ctx, username)
	if err != nil || u == nil {
		return err
	}
	return al.sshKeys.Protect(ctx, u)
}

// endAccess is sshkeys.Events.EndAccess.
func (al *APIListener) endAccess(ctx context.Context, username string, gone bool) error {
	al.unlinkStandalone(ctx, username)
	here := ""
	if al.memberships != nil && !gone {
		id, err := tenant.FromContext(ctx)
		if err != nil {
			return err
		}
		here = string(id)
	}
	return al.endSignIns(ctx, username, here, func() error { return al.revokeUserAccess(ctx, username) })
}

// endSignIns ends the sign-ins of username (oidc.Store.EndSignIns) and, with endSessions, the sessions. A session can
// approve a sign-in, and a sign-in becomes a session: so the sessions go first, for that nothing is approved, and last,
// for those that were made of an approved sign-in meanwhile.
func (al *APIListener) endSignIns(ctx context.Context, username, tenantID string, endSessions func() error) error {
	if err := endSessions(); err != nil || al.cliLogin == nil {
		return err
	}
	if err := al.cliLogin.store.EndSignIns(ctx, username, tenantID); err != nil {
		return err
	}
	return endSessions()
}

// sessionEnded reports whether the login session of req was ended while req is being served. A request that makes
// another session out of it asks after that, so that nobody escapes endSessions.
func (al *APIListener) sessionEnded(req *http.Request) (bool, error) {
	s := al.loginSession(req)
	if s == nil {
		return false, nil
	}
	ctx, cancel := afterRequest(req.Context())
	defer cancel()
	return al.sessionIDEnded(ctx, s.SessionID)
}

// afterRequest returns a context for steps that must be made although the client may have hung up.
func afterRequest(ctx context.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
}

// fromSession returns ctx for a session that is made of the login session of req.
func (al *APIListener) fromSession(ctx context.Context, req *http.Request) context.Context {
	if s := al.loginSession(req); s != nil {
		ctx = bearer.WithSignedInAt(ctx, s.SignedInAt)
		if s.Web {
			ctx = bearer.WithWeb(ctx)
		}
	}
	return ctx
}

// sessionIDEnded is sshkeys.Events.SessionEnded.
func (al *APIListener) sessionIDEnded(ctx context.Context, id int64) (bool, error) {
	tid, err := tenant.FromContext(ctx)
	if err != nil {
		return false, err
	}
	al.apiSessions.Forget(tid, id) // another node may have ended it
	found, _, err := al.apiSessions.Get(ctx, id)
	return !found, err
}

// continueSession tells the SSH keys that the session of token, in the organization of ctx, belongs to whoever the
// session from belonged to (sshkeys.Service.Continue). Without that they need a passphrase more often.
func (al *APIListener) continueSession(ctx context.Context, u *users.User, from int64, token string) {
	if al.sshKeys == nil {
		return
	}
	parsed, err := bearer.ParseToken(token, al.config.API.JWTSecret)
	if err == nil {
		err = al.sshKeys.Continue(ctx, u, from, parsed.AppClaims.SessionID)
	}
	if err != nil {
		al.Errorf("remember the session that chose the password of %q: %v", u.Username, err)
	}
}

// dropSession deletes the session of a token that is not given out.
func (al *APIListener) dropSession(ctx context.Context, token string) error {
	parsed, err := bearer.ParseToken(token, al.config.API.JWTSecret)
	if err != nil {
		return err
	}
	return al.apiSessions.Delete(ctx, parsed.AppClaims.SessionID)
}

// endSessions ends the login sessions of a user but one, in all their organizations, and what would become another
// one.
func (al *APIListener) endSessions(ctx context.Context, username string, but int64) error {
	tenants, err := al.organizationsOf(ctx, username)
	if err != nil {
		return err
	}
	return al.endSignIns(ctx, username, "", func() error { return al.endSessionsIn(ctx, tenants, username, but) })
}

// organizationsOf returns the organization of ctx and then the others of a user, suspended ones too.
func (al *APIListener) organizationsOf(ctx context.Context, username string) ([]tenant.ID, error) {
	here, err := tenant.FromContext(ctx)
	if err != nil {
		return nil, err
	}
	tenants := []tenant.ID{here}
	if al.memberships == nil {
		return tenants, nil
	}
	ids, err := al.memberships.AllOrganizationIDs(ctx, username)
	if err != nil {
		return nil, err
	}
	for _, id := range ids {
		if id := tenant.ID(id); id != here {
			tenants = append(tenants, id)
		}
	}
	return tenants, nil
}

// endSessionsIn ends the sessions of a user in tenants, but one.
func (al *APIListener) endSessionsIn(ctx context.Context, tenants []tenant.ID, username string, but int64) error {
	for _, id := range tenants {
		there := tenant.WithID(ctx, id)
		sessions, err := al.apiSessions.GetAllByUser(there, username)
		if err != nil {
			return err
		}
		for _, s := range sessions {
			if s.SessionID == but {
				continue
			}
			if err := al.apiSessions.DeleteByID(there, username, s.SessionID); err != nil {
				return err
			}
		}
	}
	return nil
}

// sshKeyAudit is what the audit log keeps of a key.
type sshKeyAudit struct {
	User        string `json:"user"`
	Name        string `json:"name"`
	Fingerprint string `json:"fingerprint"`
	// Reason: the server deleted it
	Reason string `json:"reason,omitempty"`
	// Host, Port and Username: it signed in there
	Host     string `json:"host,omitempty"`
	Port     int    `json:"port,omitempty"`
	Username string `json:"username,omitempty"`
	// Via is "cli" for a signature for the procy command line, whose SSH client signs in to Host and Port of the device
	// as Username, and to a server with the host key HostKey (its fingerprint) if the request names one.
	Via     string `json:"via,omitempty"`
	HostKey string `json:"host_key,omitempty"`
}

func (al *APIListener) auditSSHKey(ctx context.Context, req *http.Request, action, username string, k *sshkeys.Key) {
	al.auditLog.Entry(auditlog.ApplicationUserSSHKey, action).
		WithHTTPRequest(req).
		WithContext(ctx).
		WithID(k.ID).
		WithRequest(sshKeyAudit{User: username, Name: k.Name, Fingerprint: k.Fingerprint}).
		Save()
}

var errSSHKeysNeedSession = errors2.APIError{HTTPStatus: http.StatusForbidden,
	Message: "SSH keys belong to the person who signs in: API tokens and passwords sent with each request can't see or change them"}

// sshKeyOwner returns the user of req, who must have signed in, and the key id of the route, 0 without one.
func (al *APIListener) sshKeyOwner(req *http.Request) (u *users.User, s *bearer.AppTokenClaims, id int64, err error) {
	if s = al.loginSession(req); s == nil {
		return nil, nil, 0, errSSHKeysNeedSession
	}
	if al.inSystemTenant(req.Context()) {
		return nil, nil, 0, errors2.APIError{HTTPStatus: http.StatusForbidden, Message: "there are no SSH keys in the system organization"}
	}
	if id, err = sshKeyID(req); err != nil {
		return nil, nil, 0, err
	}
	u, err = al.getUserModelForAuth(req.Context())
	if err == nil && u.Username != s.Username {
		return nil, nil, 0, errOtherName
	}
	return u, s, id, err
}

// errOtherName refuses a session of an older server that has the username as it was typed, where the user database
// ignores the case: it isn't found when the sessions of the user are ended.
var errOtherName = errors2.APIError{HTTPStatus: http.StatusForbidden, Message: "sign out and in again to use SSH keys"}

func sshKeyID(req *http.Request) (int64, error) {
	s, ok := mux.Vars(req)[routes.ParamSSHKeyID]
	if !ok {
		return 0, nil
	}
	id, err := strconv.ParseInt(s, 10, 64)
	if err != nil {
		return 0, errors2.APIError{HTTPStatus: http.StatusBadRequest, Message: "the SSH key id must be a number"}
	}
	return id, nil
}

func (al *APIListener) handleGetMySSHKeys(w http.ResponseWriter, req *http.Request) {
	u, session, _, err := al.sshKeyOwner(req)
	if err != nil {
		al.jsonError(w, err)
		return
	}
	keys, err := al.currentSSHKeys(req.Context(), u)
	if err != nil {
		al.jsonError(w, err)
		return
	}
	elsewhere, err := al.sshKeysElsewhere(req.Context(), u.Username)
	if err != nil {
		al.jsonError(w, err)
		return
	}
	ends := func(sshkeys.Key) bool { return false }
	if slices.ContainsFunc(slices.Concat(keys, elsewhere), func(k sshkeys.Key) bool { return !k.HasPassphrase }) {
		owner, _ := users.OwnerOf(al.asOwner(req, u.Username))
		if ends, err = al.sshKeys.EndWithPassword(req.Context(), u, owner); err != nil {
			al.jsonError(w, err)
			return
		}
	}
	res := mySSHKeys{Data: make([]mySSHKey, len(keys))}
	for i, k := range keys {
		res.Data[i] = mySSHKey{Key: k, EndsWithPasswordChange: ends(k)}
	}
	for _, k := range elsewhere {
		if ends(k) {
			res.Meta.EndElsewhere++
		}
	}
	if res.Meta.PassphraseReason, err = al.sshKeys.PassphraseReason(req.Context(), u, keySession(session)); err != nil {
		al.jsonError(w, err)
		return
	}
	res.Meta.PassphraseRequired = res.Meta.PassphraseReason != ""
	al.writeJSONResponse(w, http.StatusOK, res)
}

// sshKeysElsewhere returns the keys of a user in their other organizations, suspended ones too.
func (al *APIListener) sshKeysElsewhere(ctx context.Context, username string) ([]sshkeys.Key, error) {
	tenants, err := al.organizationsOf(ctx, username)
	if err != nil {
		return nil, err
	}
	var res []sshkeys.Key
	for _, id := range tenants[1:] {
		keys, err := al.sshKeys.List(tenant.WithID(ctx, id), username)
		if err != nil {
			return nil, err
		}
		res = append(res, keys...)
	}
	return res, nil
}

type mySSHKeys struct {
	Data []mySSHKey `json:"data"`
	Meta struct {
		// EndElsewhere is how many keys in the user's other organizations are deleted if they change the password in this
		// session. It doesn't say which: not every session may see those.
		EndElsewhere int `json:"ends_with_password_change_elsewhere,omitempty"`
		// PassphraseRequired: a key that this session adds needs a passphrase, for PassphraseReason
		// (sshkeys.PassphraseFor…).
		PassphraseRequired bool   `json:"passphrase_required"`
		PassphraseReason   string `json:"passphrase_reason"`
	} `json:"meta"`
}

type mySSHKey struct {
	sshkeys.Key
	// EndsWithPasswordChange: if the user changes the password in this session, the key is deleted.
	EndsWithPasswordChange bool `json:"ends_with_password_change,omitempty"`
}

// currentSSHKeys returns the keys that u can still use.
func (al *APIListener) currentSSHKeys(ctx context.Context, u *users.User) ([]sshkeys.Key, error) {
	if err := al.sshKeys.Check(ctx, u); err != nil {
		return nil, err
	}
	return al.sshKeys.List(ctx, u.Username)
}

type addSSHKeyRequest struct {
	sshkeys.Input
	// AllOrganizations adds the key to the user's other organizations too.
	AllOrganizations bool `json:"all_organizations"`
}

// addedSSHKey is a new key, with what became of it in the user's other organizations if that was asked for.
type addedSSHKey struct {
	sshkeys.Key
	Organizations []sshKeyOrganization `json:"organizations,omitempty"`
}

type sshKeyOrganization struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Added bool   `json:"added"`
	// Reason says why it wasn't added.
	Reason string `json:"reason,omitempty"`
}

func (al *APIListener) handlePostMySSHKey(w http.ResponseWriter, req *http.Request) {
	ctx := req.Context()
	u, _, _, err := al.sshKeyOwner(req)
	if err != nil {
		al.jsonError(w, err)
		return
	}
	var in addSSHKeyRequest
	if err := parseRequestBody(req.Body, &in); err != nil {
		al.jsonError(w, err)
		return
	}
	key, err := sshkeys.Prepare(ctx, u.Username, in.Input)
	if err != nil {
		al.jsonError(w, err)
		return
	}
	// that may have taken a while: reading the request, waiting for other imports, and unlocking the key
	u, session, _, err := al.sshKeyOwner(req)
	if err != nil {
		al.jsonError(w, err)
		return
	}
	added, err := al.addSSHKey(ctx, ctx, u, session, key)
	if err != nil {
		al.jsonError(w, err)
		return
	}
	al.auditSSHKey(ctx, req, auditlog.ActionCreate, u.Username, added)
	res := addedSSHKey{Key: *added}
	if in.AllOrganizations && al.memberships != nil {
		res.Organizations = al.addSSHKeyElsewhere(req, u.Username, session, key)
	}
	al.writeJSONResponse(w, http.StatusCreated, api.NewSuccessPayload(res))
}

// addSSHKeyElsewhere adds key to the other organizations of the user, each with its own encrypted copy. The key exists
// already, so what fails is told per organization.
func (al *APIListener) addSSHKeyElsewhere(req *http.Request, username string, session *bearer.AppTokenClaims, key *sshkeys.Prepared) []sshKeyOrganization {
	ctx := req.Context()
	res := []sshKeyOrganization{}
	here, err := tenant.FromContext(ctx)
	var orgs []membership.Organization
	if err == nil {
		orgs, err = al.memberships.Organizations(ctx, username)
	}
	if err != nil {
		al.Errorf("add an SSH key to the other organizations of %q: %v", username, err)
		return append(res, sshKeyOrganization{Reason: "your other organizations can't be read: try again later"})
	}
	for _, o := range orgs {
		if o.ID == string(here) || o.ID == string(operator.SystemTenant) {
			continue
		}
		entry := sshKeyOrganization{ID: o.ID, Name: o.Name}
		there := tenant.WithID(ctx, tenant.ID(o.ID))
		added, err := al.addSSHKeyIn(there, ctx, username, session, key)
		var refused errors2.APIError
		switch {
		case err == nil:
			entry.Added = true
			al.auditSSHKey(there, req, auditlog.ActionCreate, username, added)
		case errors.Is(err, vault.ErrLocked):
			entry.Reason = "the vault of the organization is locked"
		case errors.As(err, &refused) && refused.HTTPStatus < 500:
			entry.Reason = refused.Error()
		default:
			al.Errorf("add an SSH key of %q to organization %q: %v", username, o.ID, err)
			entry.Reason = "something went wrong: try again later"
		}
		res = append(res, entry)
	}
	return res
}

func (al *APIListener) addSSHKeyIn(ctx, here context.Context, username string, session *bearer.AppTokenClaims, key *sshkeys.Prepared) (*sshkeys.Key, error) {
	// as for switching to the organization: the session must be good enough for it
	policy, err := al.signInPolicy(ctx, username)
	if err != nil {
		return nil, err
	}
	provider := session.IDP
	if session.IsOIDC() && provider == "" && al.oidcLogin != nil {
		provider = al.oidcLogin.legacyID()
	}
	if session.IsOIDC() && !al.oidcAllowedVia(policy, provider) || !session.IsOIDC() && !policy.PasswordAllowed() {
		return nil, errors2.APIError{HTTPStatus: http.StatusForbidden, Message: "the organization requires another way to sign in"}
	}
	u, err := al.userService.GetByUsername(ctx, username)
	if err != nil {
		return nil, err
	}
	if u == nil {
		return nil, sshkeys.ErrUserNotFound
	}
	return al.addSSHKey(ctx, here, u, session, key)
}

// addSSHKey adds key to the organization of ctx, for a session in that of here.
func (al *APIListener) addSSHKey(ctx, here context.Context, u *users.User, session *bearer.AppTokenClaims, key *sshkeys.Prepared) (*sshkeys.Key, error) {
	return al.sshKeys.Add(ctx, u, key, keySession(session), func(ctx context.Context) (*users.User, error) {
		at, err := tenant.FromContext(here)
		if err != nil {
			return nil, err
		}
		if ended, err := al.sessionIDEnded(tenant.WithID(ctx, at), session.SessionID); err != nil {
			return nil, err
		} else if ended {
			return nil, errors2.APIError{HTTPStatus: http.StatusUnauthorized, Message: "you were signed out"}
		}
		return al.userService.GetByUsername(ctx, u.Username)
	})
}

func keySession(c *bearer.AppTokenClaims) sshkeys.Session {
	return sshkeys.Session{ID: c.SessionID, SignedInAt: c.SignedInAt}
}

func (al *APIListener) handlePutMySSHKey(w http.ResponseWriter, req *http.Request) {
	u, _, id, err := al.sshKeyOwner(req)
	if err != nil {
		al.jsonError(w, err)
		return
	}
	var in sshkeys.Change
	if err := parseRequestBody(req.Body, &in); err != nil {
		al.jsonError(w, err)
		return
	}
	k, err := al.sshKeys.Update(req.Context(), u.Username, id, in)
	if err != nil {
		al.jsonError(w, err)
		return
	}
	al.auditSSHKey(req.Context(), req, auditlog.ActionUpdate, u.Username, k)
	al.writeJSONResponse(w, http.StatusOK, api.NewSuccessPayload(k))
}

func (al *APIListener) handleDeleteMySSHKey(w http.ResponseWriter, req *http.Request) {
	u, _, id, err := al.sshKeyOwner(req)
	if err != nil {
		al.jsonError(w, err)
		return
	}
	al.deleteSSHKey(w, req, u.Username, id)
}

func (al *APIListener) deleteSSHKey(w http.ResponseWriter, req *http.Request, username string, id int64) {
	k, err := al.sshKeys.Delete(req.Context(), username, id)
	if err != nil {
		al.jsonError(w, err)
		return
	}
	al.auditSSHKey(req.Context(), req, auditlog.ActionDelete, username, k)
	w.WriteHeader(http.StatusNoContent)
}

// handleGetUserSSHKeys lists the keys of a member for administrators, who can't use or change them.
func (al *APIListener) handleGetUserSSHKeys(w http.ResponseWriter, req *http.Request) {
	u, err := al.sshKeyMember(req)
	if err != nil {
		al.jsonError(w, err)
		return
	}
	keys, err := al.currentSSHKeys(req.Context(), u)
	if err != nil {
		al.jsonError(w, err)
		return
	}
	res := make([]sshkeys.Summary, 0, len(keys))
	for _, k := range keys {
		res = append(res, k.Summary())
	}
	al.writeJSONResponse(w, http.StatusOK, api.NewSuccessPayload(res))
}

// sshKeyMember returns the user of an administrator's route.
func (al *APIListener) sshKeyMember(req *http.Request) (*users.User, error) {
	u, err := al.userService.GetByUsername(req.Context(), mux.Vars(req)[routes.ParamUserID])
	if err == nil && u == nil {
		err = sshkeys.ErrUserNotFound
	}
	return u, err
}

func (al *APIListener) handleDeleteUserSSHKey(w http.ResponseWriter, req *http.Request) {
	id, err := sshKeyID(req)
	if err != nil {
		al.jsonError(w, err)
		return
	}
	u, err := al.sshKeyMember(req)
	if err != nil {
		al.jsonError(w, err)
		return
	}
	al.deleteSSHKey(w, req, u.Username, id)
}
