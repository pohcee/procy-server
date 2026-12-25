package chserver

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/mail"
	"strings"
	"time"

	"github.com/gorilla/mux"

	"github.com/pohcee/procy-server/server/api"
	errors2 "github.com/pohcee/procy-server/server/api/errors"
	"github.com/pohcee/procy-server/server/features"
	"github.com/pohcee/procy-server/server/notifications"
	"github.com/pohcee/procy-server/server/operator"
	"github.com/pohcee/procy-server/server/recordings"
	chshare "github.com/pohcee/procy-server/share"
	"github.com/pohcee/procy-server/share/refs"
	"github.com/pohcee/procy-server/share/tenant"
)

// Operator-enabled features (pohcee/procy#91, #99): on a server with platform operators, Procy storage and desktop
// recordings are turned on per organization by the operators (features.Service). Here: the routes of the
// organizations (GET /features, asking for a feature and withdrawing the request) and of the operators (each
// organization's features, the requests), the audit log, the emails, and the gate of desktop recordings.

// Audit log applications of the features: the organization's log, and the operators' (system tenant's).
const (
	ApplicationOrganizationFeature = "organization.feature"
	ApplicationOperatorFeature     = "operator.organization.feature"
)

// Error codes of the features API.
const (
	// ErrCodeFeatureOff: the organization asked for something a feature that is off allows (the detail names it).
	ErrCodeFeatureOff = "feature_off"
)

const paramFeatureKey = "feature_key"

// initFeatures makes the features service on repos; without a store there is none (and every feature is on).
// ops is the operator API's service (nil on a standalone server).
func (al *APIListener) initFeatures(repos *Repositories, ops operator.Service) {
	if repos == nil || repos.Features == nil {
		return
	}
	var mailer features.Notifier
	if al.notificationsStorage != nil {
		mailer = featureMailer{d: notifications.NewDispatcher(al.notificationsStorage)}
	}
	o := features.Options{
		Store:       repos.Features,
		MultiTenant: ops != nil,
		Members:     al.featureMembers,
		Notify:      mailer,
		Language:    al.languages.User,
		LinkBase:    al.webUIBase,
		Audit:       featureAudit{al: al},
		Log:         al.Fork("features"),
	}
	if ops != nil {
		o.OrgName = func(ctx context.Context, tid tenant.ID) string {
			org, err := ops.Get(tenant.WithID(ctx, operator.SystemTenant), string(tid))
			if err != nil || org == nil {
				return ""
			}
			return org.Name
		}
	}
	al.features = features.New(o)
	al.featureOps = ops
}

// operatorAPIService is the operator API's service; nil on a standalone server.
func (al *APIListener) operatorAPIService() operator.Service { return al.featureOps }

// optional is a JSON member that may be absent (Set false), null (Value nil) or a value.
type optional[T any] struct {
	Set   bool
	Value *T
}

func (o *optional[T]) UnmarshalJSON(b []byte) error {
	o.Set = true
	if string(b) == "null" {
		o.Value = nil
		return nil
	}
	var v T
	if err := json.Unmarshal(b, &v); err != nil {
		return err
	}
	o.Value = &v
	return nil
}

// featureMembers lists the members of the organization of ctx with their addresses.
func (al *APIListener) featureMembers(ctx context.Context) ([]features.Member, error) {
	all, err := al.userService.GetAll(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]features.Member, 0, len(all))
	for _, u := range all {
		m := features.Member{Username: u.Username, Admin: u.IsAdmin()}
		for _, a := range []string{u.Username, u.TwoFASendTo} {
			if parsed, err := mail.ParseAddress(a); err == nil && parsed.Address == a && strings.Contains(a, "@") {
				m.Email = a
				break
			}
		}
		out = append(out, m)
	}
	return out, nil
}

type featureMailer struct {
	d notifications.Dispatcher
}

func (m featureMailer) Mail(ctx context.Context, to, subject, body string) error {
	_, err := m.d.Dispatch(ctx, refs.GenerateIdentifiable("feature"), notifications.NotificationData{
		Target:      string(notifications.TargetMail),
		Recipients:  []string{to},
		Subject:     subject,
		Content:     body,
		ContentType: notifications.ContentTypeTextPlain,
	})
	return err
}

// featureAudit records the events of features in the audit log of the context's tenant.
type featureAudit struct{ al *APIListener }

// featureAuditEntry is what the audit log keeps of an event.
type featureAuditEntry struct {
	Organization string            `json:"organization"`
	Feature      string            `json:"feature"`
	Enabled      *bool             `json:"enabled,omitempty"`
	LimitBytes   *int64            `json:"limit_bytes,omitempty"`
	Request      *features.Request `json:"request,omitempty"`
}

func (a featureAudit) Record(ctx context.Context, e features.Event) {
	if a.al.auditLog == nil {
		return
	}
	app := ApplicationOrganizationFeature
	if tid, _ := tenant.FromContext(ctx); tid == features.SystemTenant {
		app = ApplicationOperatorFeature
	}
	entry := a.al.auditLog.Entry(app, e.Action).WithContext(ctx).WithID(string(e.Key)).
		WithRequest(featureAuditEntry{Organization: string(e.Organization), Feature: string(e.Key), Enabled: e.Enabled,
			LimitBytes: e.LimitBytes, Request: e.Request})
	if entry == nil {
		return
	}
	entry.Username, entry.RemoteIP = e.By, e.RemoteIP
	entry.Save()
}

// featureView is a feature as the API shows it.
type featureView struct {
	Key                string            `json:"key"`
	Enabled            bool              `json:"enabled"`
	OperatorControlled bool              `json:"operator_controlled"`
	Settings           featureSettings   `json:"settings"`
	Request            *features.Request `json:"request"`
	ChangedAt          *time.Time        `json:"changed_at,omitempty"`
	ChangedBy          string            `json:"changed_by,omitempty"`
}

type featureSettings struct {
	// LimitBytes is the organization's own limit (features with a limit); absent: the server's default.
	LimitBytes *int64 `json:"limit_bytes,omitempty"`
}

func viewFeature(st features.State, operatorView bool) featureView {
	v := featureView{Key: string(st.Key), Enabled: st.Enabled, OperatorControlled: st.OperatorControlled,
		Settings: featureSettings{LimitBytes: st.LimitBytes}, Request: st.Request}
	if operatorView && !st.ChangedAt.IsZero() {
		at := st.ChangedAt
		v.ChangedAt, v.ChangedBy = &at, st.ChangedBy
	}
	return v
}

func viewFeatures(list []features.State, operatorView bool) []featureView {
	out := make([]featureView, 0, len(list))
	for _, st := range list {
		out = append(out, viewFeature(st, operatorView))
	}
	return out
}

// addFeatureRoutes adds the routes of the features: the organization's to secureAPI and adminOnly, the operators' to
// operatorRouter (nil without the operator API).
func (al *APIListener) addFeatureRoutes(secureAPI, adminOnly, operatorRouter *mux.Router) {
	if al.features == nil {
		return
	}
	secureAPI.HandleFunc("/features", al.handleGetFeatures).Methods(http.MethodGet)
	adminOnly.HandleFunc("/features/{"+paramFeatureKey+"}/requests", al.handlePostFeatureRequest).Methods(http.MethodPost)
	adminOnly.HandleFunc("/features/{"+paramFeatureKey+"}/requests", al.handleDeleteFeatureRequest).Methods(http.MethodDelete)
	if operatorRouter != nil {
		// behind the operator check of operatorRouter (operator.Handler.Mount)
		operatorRouter.HandleFunc("/organizations/{id}/features", al.handleOperatorGetFeatures).Methods(http.MethodGet)
		operatorRouter.HandleFunc("/organizations/{id}/features/{"+paramFeatureKey+"}", al.handleOperatorPutFeature).Methods(http.MethodPut)
		operatorRouter.HandleFunc("/feature-requests", al.handleOperatorFeatureRequests).Methods(http.MethodGet)
		operatorRouter.HandleFunc("/feature-requests/{id}/decline", al.handleOperatorDeclineFeatureRequest).Methods(http.MethodPost)
	}
}

// featureError is the API error of err.
func featureError(err error) error {
	switch {
	case errors.Is(err, features.ErrUnknown):
		return errors2.APIError{Message: err.Error(), HTTPStatus: http.StatusNotFound, ErrCode: "unknown_feature"}
	case errors.Is(err, features.ErrNotControlled):
		return errors2.APIError{Message: err.Error(), HTTPStatus: http.StatusConflict, ErrCode: "not_operator_controlled"}
	case errors.Is(err, features.ErrAlreadyOn):
		return errors2.APIError{Message: err.Error(), HTTPStatus: http.StatusConflict, ErrCode: "already_on"}
	case errors.Is(err, features.ErrRequestOpen):
		return errors2.APIError{Message: err.Error(), HTTPStatus: http.StatusConflict, ErrCode: "request_open"}
	case errors.Is(err, features.ErrNoRequest):
		return errors2.APIError{Message: err.Error(), HTTPStatus: http.StatusNotFound, ErrCode: "no_request"}
	case errors.Is(err, features.ErrNotApplied):
		return errors2.APIError{Message: err.Error(), HTTPStatus: http.StatusInternalServerError, ErrCode: "not_applied"}
	case errors.Is(err, features.ErrInvalid):
		return errors2.APIError{Message: err.Error(), HTTPStatus: http.StatusBadRequest, ErrCode: "invalid"}
	case errors.Is(err, operator.ErrNotFound):
		return errors2.APIError{Message: err.Error(), HTTPStatus: http.StatusNotFound}
	}
	return err
}

// featureContext is the request's context with its address, for the audit log.
func featureContext(req *http.Request) context.Context {
	return features.WithRemoteIP(req.Context(), chshare.RemoteIP(req))
}

// handleGetFeatures handles GET /features: the organization's features (every member; the requests to
// administrators only).
func (al *APIListener) handleGetFeatures(w http.ResponseWriter, req *http.Request) {
	ctx := req.Context()
	tid, err := tenant.FromContext(ctx)
	if err != nil {
		al.jsonError(w, err)
		return
	}
	list, err := al.features.List(ctx, tid)
	if err != nil {
		al.jsonError(w, featureError(err))
		return
	}
	if user, err := al.getUserModelForAuth(ctx); err != nil || !user.IsAdmin() {
		// a request (its message, an operator's answer) is the administrators' business
		for i := range list {
			list[i].Request = nil
		}
	}
	for i := range list {
		if list[i].Request != nil {
			// which operator decided is theirs to know
			r := *list[i].Request
			r.DecidedBy = ""
			list[i].Request = &r
		}
	}
	al.writeJSONResponse(w, http.StatusOK, api.NewSuccessPayload(viewFeatures(list, false)))
}

// handlePostFeatureRequest handles POST /features/{key}/requests {message} (administrators): asks the operators to
// turn the feature on.
func (al *APIListener) handlePostFeatureRequest(w http.ResponseWriter, req *http.Request) {
	ctx := featureContext(req)
	var in struct {
		Message string `json:"message"`
	}
	if err := parseRequestBody(req.Body, &in); err != nil {
		al.jsonError(w, err)
		return
	}
	tid, err := tenant.FromContext(ctx)
	if err != nil {
		al.jsonError(w, err)
		return
	}
	user, err := al.getUserModelForAuth(ctx)
	if err != nil {
		al.jsonError(w, err)
		return
	}
	r, err := al.features.Ask(ctx, tid, features.Key(mux.Vars(req)[paramFeatureKey]), in.Message, user.Username)
	if err != nil {
		al.jsonError(w, featureError(err))
		return
	}
	al.writeJSONResponse(w, http.StatusCreated, api.NewSuccessPayload(r))
}

// handleDeleteFeatureRequest handles DELETE /features/{key}/requests (administrators): withdraws the open request.
func (al *APIListener) handleDeleteFeatureRequest(w http.ResponseWriter, req *http.Request) {
	ctx := featureContext(req)
	tid, err := tenant.FromContext(ctx)
	if err != nil {
		al.jsonError(w, err)
		return
	}
	user, err := al.getUserModelForAuth(ctx)
	if err != nil {
		al.jsonError(w, err)
		return
	}
	if err := al.features.Withdraw(ctx, tid, features.Key(mux.Vars(req)[paramFeatureKey]), user.Username); err != nil {
		al.jsonError(w, featureError(err))
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// operatorOrganization returns the organization {id} of an operator's request; an error when there is none.
func (al *APIListener) operatorOrganization(req *http.Request) (tenant.ID, error) {
	id := mux.Vars(req)["id"]
	if strings.HasPrefix(id, "_") {
		return "", operator.ErrNotFound
	}
	if ops := al.operatorAPIService(); ops != nil {
		if _, err := ops.Get(req.Context(), id); err != nil {
			return "", err
		}
	}
	return tenant.ID(id), nil
}

// handleOperatorGetFeatures handles GET /operator/organizations/{id}/features.
func (al *APIListener) handleOperatorGetFeatures(w http.ResponseWriter, req *http.Request) {
	tid, err := al.operatorOrganization(req)
	if err != nil {
		al.jsonError(w, featureError(err))
		return
	}
	list, err := al.features.List(req.Context(), tid)
	if err != nil {
		al.jsonError(w, featureError(err))
		return
	}
	al.writeJSONResponse(w, http.StatusOK, api.NewSuccessPayload(viewFeatures(list, true)))
}

// handleOperatorPutFeature handles PUT /operator/organizations/{id}/features/{key} {enabled, limit_bytes}: turns the
// feature on or off (on approves an open request). limit_bytes absent keeps the organization's limit, null removes
// it (the server's default applies).
func (al *APIListener) handleOperatorPutFeature(w http.ResponseWriter, req *http.Request) {
	ctx := featureContext(req)
	var in struct {
		Enabled    *bool           `json:"enabled"`
		LimitBytes optional[int64] `json:"limit_bytes"`
	}
	if err := parseRequestBody(req.Body, &in); err != nil {
		al.jsonError(w, err)
		return
	}
	if in.Enabled == nil {
		al.jsonError(w, errors2.APIError{Message: "enabled is required", HTTPStatus: http.StatusBadRequest, ErrCode: "invalid"})
		return
	}
	tid, err := al.operatorOrganization(req)
	if err != nil {
		al.jsonError(w, featureError(err))
		return
	}
	user, err := al.getUserModelForAuth(ctx)
	if err != nil {
		al.jsonError(w, err)
		return
	}
	var limit *int64
	switch {
	case in.LimitBytes.Set && in.LimitBytes.Value == nil:
		reset := features.ResetLimit
		limit = &reset
	case in.LimitBytes.Set:
		if *in.LimitBytes.Value <= 0 {
			al.jsonError(w, errors2.APIError{Message: "limit_bytes must be at least 1 (null: the server's default)",
				HTTPStatus: http.StatusBadRequest, ErrCode: "invalid"})
			return
		}
		limit = in.LimitBytes.Value
	}
	k := features.Key(mux.Vars(req)[paramFeatureKey])
	if err := al.features.Set(ctx, tid, k, *in.Enabled, limit, user.Username); err != nil {
		al.jsonError(w, featureError(err))
		return
	}
	st, err := al.features.State(ctx, tid, k)
	if err != nil {
		al.jsonError(w, featureError(err))
		return
	}
	al.writeJSONResponse(w, http.StatusOK, api.NewSuccessPayload(viewFeature(st, true)))
}

// featureRequestView is a request as the operators see it, with the organization's name.
type featureRequestView struct {
	features.Request
	// Feature is the request's key again, under the name the operator clients read.
	Feature          string `json:"feature"`
	OrganizationName string `json:"organization_name"`
}

// handleOperatorFeatureRequests handles GET /operator/feature-requests?status=open (the default; "all" for every
// status).
func (al *APIListener) handleOperatorFeatureRequests(w http.ResponseWriter, req *http.Request) {
	ctx := req.Context()
	status := req.URL.Query().Get("status")
	switch status {
	case "":
		status = features.StatusOpen
	case "all":
		status = ""
	}
	list, err := al.features.Requests(ctx, status)
	if err != nil {
		al.jsonError(w, featureError(err))
		return
	}
	names := map[tenant.ID]string{}
	ops := al.operatorAPIService()
	out := make([]featureRequestView, 0, len(list))
	for _, r := range list {
		n, ok := names[r.Organization]
		if !ok && ops != nil {
			if org, err := ops.Get(ctx, string(r.Organization)); err == nil && org != nil {
				n = org.Name
			}
			names[r.Organization] = n
		}
		out = append(out, featureRequestView{Request: r, Feature: string(r.Key), OrganizationName: n})
	}
	al.writeJSONResponse(w, http.StatusOK, api.NewSuccessPayload(out))
}

// handleOperatorDeclineFeatureRequest handles POST /operator/feature-requests/{id}/decline {answer}.
func (al *APIListener) handleOperatorDeclineFeatureRequest(w http.ResponseWriter, req *http.Request) {
	ctx := featureContext(req)
	var in struct {
		Answer string `json:"answer"`
	}
	if err := parseRequestBody(req.Body, &in); err != nil {
		al.jsonError(w, err)
		return
	}
	user, err := al.getUserModelForAuth(ctx)
	if err != nil {
		al.jsonError(w, err)
		return
	}
	r, err := al.features.Decline(ctx, mux.Vars(req)["id"], in.Answer, user.Username)
	if err != nil {
		al.jsonError(w, featureError(err))
		return
	}
	al.writeJSONResponse(w, http.StatusOK, api.NewSuccessPayload(r))
}

// desktopModeAllowed refuses to set the desktops' recording mode to anything but off, or what it is now (before),
// while desktop recordings are off for the organization of ctx (a server with operators).
func (al *APIListener) desktopModeAllowed(ctx context.Context, mode string, before recordings.Mode) error {
	if al.features == nil {
		return nil
	}
	m, err := recordings.ParseMode(mode)
	if err != nil || m == recordings.Off || m == before {
		// an invalid mode is refused by the setting itself
		return nil
	}
	tid, err := tenant.FromContext(ctx)
	if err != nil {
		return err
	}
	on, err := al.features.Enabled(ctx, tid, features.DesktopRecordings)
	if err != nil || on {
		return err
	}
	return errFeatureOff{feature: features.DesktopRecordings}
}

// errFeatureOff refuses what a feature that is off allows: 403 with the code feature_off, the feature in the detail
// and in meta.feature.
type errFeatureOff struct{ feature features.Key }

func (e errFeatureOff) Error() string {
	return featureName(e.feature) + " are turned on by Procy's operators: an administrator can ask for them"
}

func featureName(k features.Key) string {
	if k == features.DesktopRecordings {
		return "desktop recordings"
	}
	return string(k)
}

// writeFeatureOff writes e as the API error.
func (al *APIListener) writeFeatureOff(w http.ResponseWriter, e errFeatureOff) {
	al.writeJSONResponse(w, http.StatusForbidden, api.ErrorPayload{Errors: []api.ErrorPayloadItem{{
		Code: ErrCodeFeatureOff, Title: e.Error(), Detail: string(e.feature), Meta: map[string]any{"feature": string(e.feature)},
	}}})
}

// desktopFeatureOff says why desktops of the organization of ctx can't be recorded by the features: desktop
// recordings off (a server with operators). Empty if they can.
func (al *APIListener) desktopFeatureOff(ctx context.Context) (string, string) {
	if al.features == nil {
		return "", ""
	}
	tid, err := tenant.FromContext(ctx)
	if err != nil {
		return "", ""
	}
	on, err := al.features.Enabled(ctx, tid, features.DesktopRecordings)
	if err != nil {
		al.Errorf("features: desktop recordings of %s: %v", tid, err)
		return ErrCodeFeatureOff, "Whether desktop recordings are turned on for this organization can't be checked now. Try again later."
	}
	if !on {
		return ErrCodeFeatureOff, "Desktop recordings are turned on by Procy's operators. An administrator can ask for them."
	}
	return "", ""
}
