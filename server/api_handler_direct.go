package chserver

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gorilla/mux"

	"github.com/pohcee/procy-server/server/api"
	apierrors "github.com/pohcee/procy-server/server/api/errors"
	"github.com/pohcee/procy-server/server/auditlog"
	"github.com/pohcee/procy-server/server/directconn"
	"github.com/pohcee/procy-server/server/dispatch"
	"github.com/pohcee/procy-server/server/routes"
	chshare "github.com/pohcee/procy-server/share"
	"github.com/pohcee/procy-server/share/direct/introduce"
	"github.com/pohcee/procy-server/share/session"
	"github.com/pohcee/procy-server/share/tenant"
)

// Direct connections (share/direct/PROTOCOL.md): a web page of an organization's application sends its offers with a
// token that the application signed, and this server brings them to the one device that the token names. Nobody is
// signed in to Procy here; the token is good for nothing else. Tokens and addresses are never logged, and the requests
// are left out of the access log.

const (
	directRoutePrefix = "/direct/"
	directRoute       = directRoutePrefix + "{organization}/connect"
	// attempts per minute and server node: of one network (people behind one address share it), of one browser key and
	// to one device
	directPerNetwork = 300
	directPerBrowser = 10
	directPerDevice  = 120
	directTimeout    = 15 * time.Second
	// maxDirectSetting is more than MaxKeys and MaxOrigins take.
	maxDirectSetting = 32 << 10
)

// codes of the answers, as the browser's client knows them
const (
	directRefused     = "refused"
	directBadRequest  = "bad_request"
	directRateLimited = "rate_limited"
	directUnavailable = "unavailable"
	directOffline     = "offline"
	directUpdate      = "update_needed"
)

// directAPI is nil without a store.
type directAPI struct {
	store                      directconn.Store
	service                    *directconn.Service // sends devices their settings; nil: this process doesn't
	networks, browsers, device *windowCounter
	applications               *windowCounter
	now                        func() time.Time
}

func newDirectAPI(repos *Repositories) *directAPI {
	if repos == nil || repos.DirectConnections == nil {
		return nil
	}
	return &directAPI{store: repos.DirectConnections, now: time.Now, networks: newWindowCounter(directPerNetwork, time.Minute),
		browsers: newWindowCounter(directPerBrowser, time.Minute), device: newWindowCounter(directPerDevice, time.Minute),
		applications: newWindowCounter(directPerApplication, time.Minute)}
}

func (al *APIListener) addDirectRoutes(public, secureAPI, adminOnly, clientDetails *mux.Router) {
	if al.direct == nil {
		return
	}
	public.HandleFunc(directRoute, al.handleDirectConnect).Methods(http.MethodPost).Name(routes.DirectConnectRouteName)
	public.HandleFunc(directRoute, al.handleDirectPreflight).Methods(http.MethodOptions)
	public.HandleFunc(directRelayRoute, al.handleDirectRelay).Methods(http.MethodGet)
	al.addDirectApplicationRoutes(public, adminOnly)
	adminOnly.HandleFunc("/organization/direct", al.handleGetDirect).Methods(http.MethodGet)
	adminOnly.HandleFunc("/organization/direct", al.handlePutDirect).Methods(http.MethodPut)
	al.addDirectDeviceRoutes(secureAPI, clientDetails)
}

func (al *APIListener) addDirectTestSocket(api *mux.Router, systemGuard mux.MiddlewareFunc) {
	if al.direct != nil && al.direct.service != nil {
		api.HandleFunc("/ws/clients/{"+routes.ParamClientID+"}/direct/test", al.wsAuth(systemGuard(al.billingReadOnly(al.wrapAdminAccessMiddleware(http.HandlerFunc(al.handleDirectTestWS)))))).Methods(http.MethodGet)
	}
}

// isDirectRequest: these have origins of their own and aren't in the access log.
func isDirectRequest(r *http.Request) bool {
	return strings.HasPrefix(r.URL.Path, routes.AllRoutesPrefix+directRoutePrefix)
}

// exceptDirect is mw for all other requests.
func exceptDirect(mw mux.MiddlewareFunc) mux.MiddlewareFunc {
	return func(next http.Handler) http.Handler {
		with := mw(next)
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if isDirectRequest(r) {
				next.ServeHTTP(w, r)
				return
			}
			with.ServeHTTP(w, r)
		})
	}
}

func directError(w http.ResponseWriter, status int, code, message string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{"code": code, "message": message})
}

func directTooMany(w http.ResponseWriter) {
	w.Header().Set("Retry-After", strconv.Itoa(int(time.Minute/time.Second)))
	directError(w, http.StatusTooManyRequests, directRateLimited, "too many attempts")
}

// directSetting counts the request, reads the setting of the organization in the path and lets the page read the
// answer if its origin may ask. ok is false when the request is answered.
func (al *APIListener) directSetting(w http.ResponseWriter, req *http.Request, kind string) (ctx context.Context, st directconn.Setting, ok bool) {
	d := al.direct
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Add("Vary", "Origin")
	origin := req.Header.Get("Origin")
	if !d.networks.allow(kind+networkOf(chshare.RemoteIP(req)), d.now()) {
		// without reading the setting: a page may read that it is to wait, whoever it is
		if origin != "" {
			w.Header().Set("Access-Control-Allow-Origin", origin)
			w.Header().Set("Access-Control-Expose-Headers", "Retry-After")
		}
		directTooMany(w)
		return nil, st, false
	}
	ctx = tenant.WithID(req.Context(), tenant.ID(mux.Vars(req)["organization"]))
	st, err := d.store.Get(ctx)
	if err != nil {
		al.Errorf("direct connections: reading the setting: %v", err)
		directError(w, http.StatusServiceUnavailable, directUnavailable, "try again later")
		return nil, st, false
	}
	if origin != "" {
		if !st.Allows(origin) {
			directError(w, http.StatusForbidden, directRefused, "this page may not ask")
			return nil, st, false
		}
		w.Header().Set("Access-Control-Allow-Origin", origin)
		w.Header().Set("Access-Control-Expose-Headers", "Retry-After")
	}
	return ctx, st, true
}

// handleDirectPreflight answers a browser that asks before it sends the request of a page (CORS).
func (al *APIListener) handleDirectPreflight(w http.ResponseWriter, req *http.Request) {
	if _, _, ok := al.directSetting(w, req, "preflight "); !ok {
		return
	}
	w.Header().Set("Access-Control-Allow-Methods", http.MethodPost)
	w.Header().Set("Access-Control-Allow-Headers", "Content-Type")
	w.Header().Set("Access-Control-Max-Age", "600")
	w.WriteHeader(http.StatusNoContent)
}

// handleDirectConnect handles POST /direct/{organization}/connect (public; the token says who may).
func (al *APIListener) handleDirectConnect(w http.ResponseWriter, req *http.Request) {
	ctx, st, ok := al.directSetting(w, req, "")
	if !ok {
		return
	}
	var in introduce.OfferRequest
	if err := json.NewDecoder(req.Body).Decode(&in); err != nil || len(in.Offers) == 0 || len(in.Offers) > introduce.MaxOffers {
		directError(w, http.StatusBadRequest, directBadRequest, "the request can't be read")
		return
	}
	fp, err := introduce.OfferFingerprint(in.Offers)
	if err != nil {
		directError(w, http.StatusBadRequest, directBadRequest, err.Error())
		return
	}
	claims, set, why := al.directClaims(ctx, st, in.Token, fp)
	if why != nil {
		status := http.StatusForbidden
		if why.Code == directUnavailable {
			status = http.StatusServiceUnavailable
		}
		directError(w, status, why.Code, why.Message)
		return
	}
	d, now, org := al.direct, al.direct.now(), mux.Vars(req)["organization"]
	if !d.browsers.allow(org+"\x00"+fp, now) || !d.device.allow(org+"\x00"+claims.Device, now) {
		directTooMany(w)
		return
	}
	if claims.Path == introduce.PathRelay || set.Web != nil && set.Web.Path == session.PathRelay {
		directError(w, http.StatusConflict, directRelayOnly, "this connection goes through the server")
		return
	}
	if claims.Relayable() {
		// a client from before this choice would refuse such a token
		if c, err := (directClients{al.clientService}).Client(ctx, claims.Device); err == nil && c != nil && c.Connected && c.Version < introduce.RelayVersion {
			directError(w, http.StatusBadGateway, directUpdate, "the device's Procy client is from before connections through the server")
			return
		}
	}
	ctx, cancel := context.WithTimeout(ctx, directTimeout)
	defer cancel()
	in.Test = false // only this server says so (handlePostDirectTest)
	answer, err := al.dispatcher.DirectOffer(ctx, claims.Device, in)
	switch {
	case err == nil:
	case errors.Is(err, dispatch.ErrDirectUnsupported):
		directError(w, http.StatusBadGateway, directUpdate, "the device's Procy client is from before direct connections")
		return
	case errors.Is(err, dispatch.ErrClientNotConnected):
		directError(w, http.StatusBadGateway, directOffline, "the device isn't connected")
		return
	default:
		al.Infof("direct connections: device %q of %q: %v", claims.Device, org, err)
		directError(w, http.StatusBadGateway, directUnavailable, "the device can't be reached")
		return
	}
	if answer.Status == http.StatusOK {
		al.directTried(ctx, claims.Device)
		var res introduce.OfferResponse
		if claims.Relayable() && d.service != nil && json.Unmarshal(answer.Body, &res) == nil {
			res.Unlikely = d.service.Outlook(ctx, claims.Device).State == directconn.DirectUnlikely
			if b, err := json.Marshal(res); err == nil {
				answer.Body = b
			}
		}
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(answer.Status)
	_, _ = w.Write(answer.Body)
}

type directSettingPayload struct {
	directconn.Setting
	// Path is where pages send their offers, below the address of this server.
	Path string `json:"path"`
	// STUNServers are what those pages need too, "host:port".
	STUNServers []string   `json:"stun_servers"`
	UpdatedAt   *time.Time `json:"updated_at"`
	UpdatedBy   string     `json:"updated_by"`
}

func (al *APIListener) writeDirectSetting(w http.ResponseWriter, req *http.Request, st directconn.Setting) {
	tid, err := tenant.FromContext(req.Context())
	if err != nil {
		al.jsonError(w, err)
		return
	}
	if st.Keys == nil {
		st.Keys = []directconn.Key{}
	}
	if st.Origins == nil {
		st.Origins = []string{}
	}
	p := directSettingPayload{Setting: st, UpdatedBy: st.UpdatedBy, STUNServers: al.stunServers(),
		Path: routes.AllRoutesPrefix + strings.Replace(directRoute, "{organization}", string(tid), 1)}
	if !st.UpdatedAt.IsZero() {
		p.UpdatedAt = &st.UpdatedAt
	}
	al.writeJSONResponse(w, http.StatusOK, api.NewSuccessPayload(p))
}

// handleGetDirect handles GET /organization/direct (administrators).
func (al *APIListener) handleGetDirect(w http.ResponseWriter, req *http.Request) {
	st, err := al.direct.store.Get(req.Context())
	if err != nil {
		al.jsonError(w, err)
		return
	}
	al.writeDirectSetting(w, req, st)
}

// directSettingInput: without procy_path, it stays as it is.
type directSettingInput struct {
	directconn.Setting
	ProcyPath *string `json:"procy_path"`
}

// handlePutDirect handles PUT /organization/direct {"keys": [{"id", "key"}], "origins": [...], "procy_path"}
// (administrators).
func (al *APIListener) handlePutDirect(w http.ResponseWriter, req *http.Request) {
	ctx := req.Context()
	var in directSettingInput
	if err := parseRequestBody(http.MaxBytesReader(w, req.Body, maxDirectSetting), &in); err != nil {
		al.jsonError(w, err)
		return
	}
	old, err := al.direct.store.Get(ctx)
	if err != nil {
		al.jsonError(w, err)
		return
	}
	in.Setting.ProcyPath, in.Applications = old.ProcyPath, old.Applications // those have routes of their own
	if in.ProcyPath != nil {
		in.Setting.ProcyPath = *in.ProcyPath
	}
	st, err := directconn.Normalize(in.Setting)
	if err != nil {
		al.jsonError(w, apierrors.APIError{HTTPStatus: http.StatusBadRequest, Message: err.Error()})
		return
	}
	user, err := al.getUserModelForAuth(ctx)
	if err != nil {
		al.jsonError(w, err)
		return
	}
	if st, err = al.direct.store.Set(ctx, st, user.Username); err != nil {
		al.jsonError(w, err)
		return
	}
	al.auditLog.Entry(auditlog.ApplicationOrganizationDirect, auditlog.ActionUpdate).WithHTTPRequest(req).
		WithRequest(map[string]directconn.Setting{"old": old, "new": st}).Save()
	al.directChanged(ctx, "")
	al.writeDirectSetting(w, req, st)
}
