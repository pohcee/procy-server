package chserver

import (
	"context"
	"errors"
	"net/http"
	"strconv"

	"github.com/gorilla/mux"

	"github.com/pohcee/procy-server/server/api"
	"github.com/pohcee/procy-server/server/auditlog"
	"github.com/pohcee/procy-server/server/cloudstorage"
	"github.com/pohcee/procy-server/server/sharedstorage"
)

// sharedStorageAPI serves /shared-storage: the organization's shared storage (server/sharedstorage,
// docs/superpowers/specs/2026-12-25-shared-storage-design.md of the umbrella repository). The JSON shapes are in
// server/sharedstorage/API.md.
type sharedStorageAPI struct {
	service *sharedstorage.Service
}

// paramSessionID is the route parameter of a shared storage session.
const paramSessionID = "session_id"

// addSharedStorageRoutes adds /shared-storage (with cloud storage and a shared storage store only). Administrators
// change the settings and rules, list and restore deleted files and disconnect anyone's session; every user may read
// the settings and their own access, and open sessions and ask tokens when a rule gives them access.
func (al *APIListener) addSharedStorageRoutes(secureAPI *mux.Router) {
	if al.shared == nil {
		return
	}
	admin := func(h http.HandlerFunc) http.Handler { return al.wrapAdminAccessMiddleware(h) }
	secureAPI.HandleFunc("/shared-storage", al.handleGetSharedStorage).Methods(http.MethodGet)
	secureAPI.Handle("/shared-storage", admin(al.handlePutSharedStorage)).Methods(http.MethodPut)
	secureAPI.Handle("/shared-storage/rules", admin(al.handleGetSharedStorageRules)).Methods(http.MethodGet)
	secureAPI.Handle("/shared-storage/rules", admin(al.handlePutSharedStorageRules)).Methods(http.MethodPut)
	secureAPI.HandleFunc("/shared-storage/sessions", al.handleGetSharedStorageSessions).Methods(http.MethodGet)
	secureAPI.HandleFunc("/shared-storage/sessions", al.handlePostSharedStorageSession).Methods(http.MethodPost)
	one := "/shared-storage/sessions/{" + paramSessionID + "}"
	secureAPI.HandleFunc(one, al.handlePutSharedStorageSession).Methods(http.MethodPut)
	secureAPI.HandleFunc(one, al.handleDeleteSharedStorageSession).Methods(http.MethodDelete)
	secureAPI.HandleFunc("/shared-storage/token", al.handlePostSharedStorageToken).Methods(http.MethodPost)
	secureAPI.Handle("/shared-storage/deleted", admin(al.handleGetSharedStorageDeleted)).Methods(http.MethodGet)
	secureAPI.Handle("/shared-storage/deleted/restore", admin(al.handleRestoreSharedStorage)).Methods(http.MethodPost)
}

// sharedPerson is the user of a request as shared storage sees them.
func (al *APIListener) sharedPerson(ctx context.Context) (sharedstorage.Person, error) {
	u, err := al.getUserModelForAuth(ctx)
	if err != nil {
		return sharedstorage.Person{}, err
	}
	return sharedstorage.Person{Username: u.Username, Groups: u.Groups, Admin: u.IsAdmin()}, nil
}

// ErrCodeSharedUnusable: shared storage is on, but its place can't be used as set up (409).
const ErrCodeSharedUnusable = "shared_storage_unusable"

// ErrCodeSharedUnavailable: a passing failure of Google's (503).
const ErrCodeSharedUnavailable = "shared_storage_unavailable"

// writeSharedError answers the errors of shared storage that carry more than a message.
func (al *APIListener) writeSharedError(ctx context.Context, w http.ResponseWriter, err error) {
	var tooMany *sharedstorage.TooManyRulesError
	var confirm *sharedstorage.ConfirmError
	var off sharedstorage.FeatureOffError
	var unusable sharedstorage.UnusableError
	var passing *sharedstorage.PassingError
	switch {
	case errors.As(err, &tooMany):
		al.writeJSONResponse(w, http.StatusUnprocessableEntity, struct {
			api.ErrorPayload
			User  string `json:"user"`
			Count int    `json:"count"`
		}{api.NewErrAPIPayloadFromMessage("too_many_rules", tooMany.Error(),
			"give fewer folders to the groups of this user, or a folder around several of them"), tooMany.User, tooMany.Count})
	case errors.As(err, &confirm):
		al.writeJSONResponse(w, http.StatusConflict, struct {
			api.ErrorPayload
			sharedstorage.PlaceChange
		}{api.NewErrAPIPayloadFromMessage("confirm_place_change", confirm.Error(),
			"send the change again with confirm: true; nothing is moved"), confirm.PlaceChange})
	case errors.As(err, &off):
		// as errFeatureOff: code feature_off, the feature in detail and meta.feature
		al.writeJSONResponse(w, http.StatusForbidden, api.ErrorPayload{Errors: []api.ErrorPayloadItem{{
			Code: ErrCodeFeatureOff, Title: off.Error(), Detail: off.Feature, Meta: map[string]any{"feature": off.Feature}}}})
	case errors.As(err, &unusable):
		// a settled problem of its place an administrator fixes (its location is gone, has no key, ...), or Procy's
		// operators do
		hint := "an administrator can fix the place of shared storage in its settings"
		if unusable.Operators {
			hint = "Procy's operators need to fix it"
		}
		al.writeJSONResponse(w, http.StatusConflict, api.NewErrAPIPayloadFromMessage(ErrCodeSharedUnusable,
			unusable.Error(), hint))
	case errors.As(err, &passing):
		al.writeJSONResponse(w, http.StatusServiceUnavailable, api.NewErrAPIPayloadFromMessage(ErrCodeSharedUnavailable,
			passing.Error(), "try again shortly"))
	default:
		al.writeStorageError(ctx, w, err)
	}
}

// sharedStorageView is GET /shared-storage. Users without access see whether it is on, its name and their access;
// administrators and users with access see where it is too.
type sharedStorageView struct {
	Enabled    bool                      `json:"enabled"`
	Name       string                    `json:"name"`
	Place      string                    `json:"place"`
	LocationID string                    `json:"location_id"`
	Folder     string                    `json:"folder"`
	MyAccess   string                    `json:"my_access"`
	MyRules    []sharedstorage.Grant     `json:"my_rules"`
	Procy      *sharedstorage.ProcyUsage `json:"procy"`
	// ProcyOffered: this server offers Procy storage.
	ProcyOffered bool `json:"procy_offered"`
	// Problem says why shared storage, turned on, can't be used now ("" when it can).
	Problem string `json:"problem,omitempty"`
}

func (al *APIListener) sharedView(ctx context.Context, p sharedstorage.Person) (sharedStorageView, error) {
	svc := al.shared.service
	st, err := svc.Settings(ctx)
	if err != nil {
		return sharedStorageView{}, err
	}
	grants := []sharedstorage.Grant{}
	if st.Enabled {
		if grants, err = svc.Grants(ctx, p); err != nil {
			return sharedStorageView{}, err
		}
	}
	v := sharedStorageView{Enabled: st.Enabled, Name: st.Name, MyAccess: sharedstorage.AccessOf(grants), MyRules: grants,
		ProcyOffered: svc.ProcyOffered()}
	if !p.Admin && len(grants) == 0 {
		return v, nil
	}
	v.Place, v.LocationID, v.Folder = st.Place, st.LocationID, st.Folder
	if st.Enabled {
		if _, err := svc.Resolve(ctx); err != nil {
			v.Problem = "shared storage can't be used now; an administrator can see why in its settings"
			if p.Admin || sharedstorage.Unusable(err) {
				v.Problem = err.Error()
			}
		} else if err := svc.TokenProblem(ctx); err != nil && p.Admin {
			// the place resolves, but people's tokens can't be made (e.g. a key's account may not make short ones)
			v.Problem = err.Error()
		}
	}
	if p.Admin && st.Place == sharedstorage.PlaceProcy {
		if v.Procy, err = svc.ProcyUsage(ctx); err != nil {
			return sharedStorageView{}, err
		}
	}
	return v, nil
}

func (al *APIListener) handleGetSharedStorage(w http.ResponseWriter, req *http.Request) {
	ctx := req.Context()
	p, err := al.sharedPerson(ctx)
	if err != nil {
		al.jsonError(w, err)
		return
	}
	v, err := al.sharedView(ctx, p)
	if err != nil {
		al.jsonError(w, err)
		return
	}
	al.writeJSONResponse(w, http.StatusOK, api.NewSuccessPayload(v))
}

// sharedSettingsAudit is shared storage's settings in the audit log.
type sharedSettingsAudit struct {
	Enabled    bool   `json:"enabled"`
	Name       string `json:"name"`
	Place      string `json:"place"`
	LocationID string `json:"location_id,omitempty"`
	Folder     string `json:"folder"`
}

func auditOfShared(s sharedstorage.Settings) sharedSettingsAudit {
	return sharedSettingsAudit{Enabled: s.Enabled, Name: s.Name, Place: s.Place, LocationID: s.LocationID, Folder: s.Folder}
}

func (al *APIListener) handlePutSharedStorage(w http.ResponseWriter, req *http.Request) {
	ctx := req.Context()
	p, err := al.sharedPerson(ctx)
	if err != nil {
		al.jsonError(w, err)
		return
	}
	var in sharedstorage.Update
	if err := parseRequestBody(req.Body, &in); err != nil {
		al.jsonError(w, err)
		return
	}
	c, err := al.shared.service.Set(ctx, in, p.Username)
	if err != nil {
		al.writeSharedError(ctx, w, err)
		return
	}
	if c.Old != c.New || c.Moved {
		al.auditStorage(req, auditlog.ApplicationSharedStorage, auditlog.ActionUpdate, cloudstorage.SharedID, "",
			storageAuditValues{Old: auditOfShared(c.Old), New: auditOfShared(c.New)})
	}
	v, err := al.sharedView(ctx, p)
	if err != nil {
		al.jsonError(w, err)
		return
	}
	al.writeJSONResponse(w, http.StatusOK, api.NewSuccessPayload(v))
}

func (al *APIListener) handleGetSharedStorageRules(w http.ResponseWriter, req *http.Request) {
	rules, err := al.shared.service.Rules(req.Context())
	if err != nil {
		al.jsonError(w, err)
		return
	}
	al.writeJSONResponse(w, http.StatusOK, api.NewSuccessPayload(rules))
}

// sharedUserGroups lists the organization's users with their groups, to check rules.
func (al *APIListener) sharedUserGroups(ctx context.Context) ([]sharedstorage.UserGroups, error) {
	list, err := al.userService.GetAll(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]sharedstorage.UserGroups, 0, len(list))
	for _, u := range list {
		out = append(out, sharedstorage.UserGroups{Username: u.Username, Groups: u.Groups, Admin: u.IsAdmin()})
	}
	return out, nil
}

func (al *APIListener) handlePutSharedStorageRules(w http.ResponseWriter, req *http.Request) {
	ctx := req.Context()
	var in []sharedstorage.Rule
	if err := parseRequestBody(req.Body, &in); err != nil {
		al.jsonError(w, err)
		return
	}
	// a rule may name a group nobody is in yet: it gives nothing until someone is
	people, err := al.sharedUserGroups(ctx)
	if err != nil {
		al.jsonError(w, err)
		return
	}
	stored, old, err := al.shared.service.SetRules(ctx, in, people)
	if err != nil {
		al.writeSharedError(ctx, w, err)
		return
	}
	al.auditStorage(req, auditlog.ApplicationSharedStorageRules, auditlog.ActionUpdate, cloudstorage.SharedID, "",
		storageAuditValues{Old: old, New: stored})
	al.writeJSONResponse(w, http.StatusOK, api.NewSuccessPayload(stored))
}

// ---- sessions

// sharedSessionInput opens a session (POST) or reports on it (PUT).
type sharedSessionInput struct {
	Computer     string `json:"computer"`
	Mount        string `json:"mount"`
	ReadOnly     bool   `json:"read_only"`
	BytesWritten int64  `json:"bytes_written"`
	BytesRead    int64  `json:"bytes_read"`
	// Capabilities the client understands (sharedstorage.CapStorageFull); old clients send none.
	Capabilities []string `json:"capabilities"`
}

func (al *APIListener) handleGetSharedStorageSessions(w http.ResponseWriter, req *http.Request) {
	ctx := req.Context()
	p, err := al.sharedPerson(ctx)
	if err != nil {
		al.jsonError(w, err)
		return
	}
	who := p.Username
	if p.Admin {
		who = ""
	}
	list, err := al.shared.service.OpenSessions(ctx, who)
	if err != nil {
		al.jsonError(w, err)
		return
	}
	al.writeJSONResponse(w, http.StatusOK, api.NewSuccessPayload(list))
}

func (al *APIListener) handlePostSharedStorageSession(w http.ResponseWriter, req *http.Request) {
	ctx := req.Context()
	p, err := al.sharedPerson(ctx)
	if err != nil {
		al.jsonError(w, err)
		return
	}
	var in sharedSessionInput
	if err := parseRequestBody(req.Body, &in); err != nil {
		al.jsonError(w, err)
		return
	}
	s, err := al.shared.service.OpenSession(ctx, p, in.Computer, in.Mount, in.ReadOnly, in.Capabilities)
	if err != nil {
		al.writeSharedError(ctx, w, err)
		return
	}
	al.auditStorage(req, auditlog.ApplicationSharedStorageSession, auditlog.ActionStart, s.ID, "", s)
	al.writeJSONResponse(w, http.StatusCreated, api.NewSuccessPayload(s))
}

func (al *APIListener) handlePutSharedStorageSession(w http.ResponseWriter, req *http.Request) {
	ctx := req.Context()
	p, err := al.sharedPerson(ctx)
	if err != nil {
		al.jsonError(w, err)
		return
	}
	var in sharedSessionInput
	if err := parseRequestBody(req.Body, &in); err != nil {
		al.jsonError(w, err)
		return
	}
	if err := al.shared.service.TouchSession(ctx, p, mux.Vars(req)[paramSessionID], in.BytesWritten, in.BytesRead); err != nil {
		al.writeSharedError(ctx, w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (al *APIListener) handleDeleteSharedStorageSession(w http.ResponseWriter, req *http.Request) {
	ctx := req.Context()
	p, err := al.sharedPerson(ctx)
	if err != nil {
		al.jsonError(w, err)
		return
	}
	s, err := al.shared.service.EndSession(ctx, p, mux.Vars(req)[paramSessionID])
	if err != nil {
		al.writeSharedError(ctx, w, err)
		return
	}
	action := auditlog.ActionEnd
	if s.Username != p.Username {
		action = auditlog.ActionDisconnect
	}
	if s.EndedAt == nil {
		al.auditStorage(req, auditlog.ApplicationSharedStorageSession, action, s.ID, "",
			map[string]string{"username": s.Username, "computer": s.Computer, "mount": s.Mount})
	}
	w.WriteHeader(http.StatusNoContent)
}

// sharedTokenInput asks a token for a session.
type sharedTokenInput struct {
	SessionID string `json:"session_id"`
	ReadOnly  bool   `json:"read_only"`
}

func (al *APIListener) handlePostSharedStorageToken(w http.ResponseWriter, req *http.Request) {
	ctx := req.Context()
	p, err := al.sharedPerson(ctx)
	if err != nil {
		al.jsonError(w, err)
		return
	}
	var in sharedTokenInput
	if err := parseRequestBody(req.Body, &in); err != nil {
		al.jsonError(w, err)
		return
	}
	tok, err := al.shared.service.Token(ctx, p, in.SessionID, in.ReadOnly)
	if err != nil {
		al.writeSharedError(ctx, w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	al.writeJSONResponse(w, http.StatusOK, api.NewSuccessPayload(tok))
}

// ---- recently deleted

func (al *APIListener) handleGetSharedStorageDeleted(w http.ResponseWriter, req *http.Request) {
	list, err := al.shared.service.ListDeleted(req.Context(), req.URL.Query().Get("folder"))
	if err != nil {
		al.writeSharedError(req.Context(), w, err)
		return
	}
	al.writeJSONResponse(w, http.StatusOK, api.NewSuccessPayload(list))
}

// sharedRestoreInput names a deleted file to bring back.
type sharedRestoreInput struct {
	Name       string `json:"name"`
	Generation int64  `json:"generation"`
}

func (al *APIListener) handleRestoreSharedStorage(w http.ResponseWriter, req *http.Request) {
	ctx := req.Context()
	var in sharedRestoreInput
	if err := parseRequestBody(req.Body, &in); err != nil {
		al.jsonError(w, err)
		return
	}
	if err := al.shared.service.Restore(ctx, in.Name, in.Generation); err != nil {
		al.writeSharedError(ctx, w, err)
		return
	}
	al.auditStorage(req, auditlog.ApplicationSharedStorageFile, auditlog.ActionRestore, in.Name, "",
		map[string]string{"name": in.Name, "generation": strconv.FormatInt(in.Generation, 10)})
	w.WriteHeader(http.StatusNoContent)
}

// ---- cloud storage beside shared storage

// sharedBlocksLocation answers 409 location_in_use when shared storage is on in location l (it can't be deleted, nor
// its bucket or folder changed); false when it isn't.
func (al *APIListener) sharedBlocksLocation(ctx context.Context, w http.ResponseWriter, l cloudstorage.Location) bool {
	if al.shared == nil {
		return false
	}
	uses, err := al.shared.service.UsesLocation(ctx, l.ID)
	if err != nil {
		al.jsonError(w, err)
		return true
	}
	if !uses {
		return false
	}
	al.writeJSONResponse(w, http.StatusConflict, usedByPayload{
		ErrorPayload: api.NewErrAPIPayloadFromMessage("location_in_use", "shared storage is in this storage location",
			"move shared storage to another place, or turn it off, first"),
		UsedBy: []locationUse{{Use: sharedstorage.SharedUse}}})
	return true
}

// checkSharedItem checks a copy or drive into shared storage (on, and the default folder devices/<device>/…), or one
// in the location shared storage is in (not overlapping shared storage's folder).
func (al *APIListener) checkSharedItem(ctx context.Context, locationID string, p cloudstorage.Placement) error {
	if locationID == cloudstorage.SharedID {
		if al.shared == nil {
			return cloudstorage.ErrNoLocation
		}
		st, err := al.shared.service.Settings(ctx)
		if err != nil {
			return err
		}
		if !st.Enabled {
			return storageInvalid("location_id", "shared storage is off: an administrator turns it on in the settings")
		}
		return nil
	}
	if al.shared == nil {
		return nil
	}
	return al.shared.service.OverlapsLocation(ctx, locationID, p)
}
