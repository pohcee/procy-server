package chserver

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/gorilla/mux"

	"github.com/pohcee/procy-server/server/accessrequests"
	"github.com/pohcee/procy-server/server/api"
	errors2 "github.com/pohcee/procy-server/server/api/errors"
	"github.com/pohcee/procy-server/server/api/users"
	"github.com/pohcee/procy-server/server/cgroups"
	"github.com/pohcee/procy-server/server/clients"
	"github.com/pohcee/procy-server/server/clients/clientdata"
	"github.com/pohcee/procy-server/server/clients/clienttunnel"
	"github.com/pohcee/procy-server/server/connect"
	"github.com/pohcee/procy-server/server/directconn"
	"github.com/pohcee/procy-server/server/dispatch"
	"github.com/pohcee/procy-server/server/remotesession"
	"github.com/pohcee/procy-server/server/routes"
	chshare "github.com/pohcee/procy-server/share"
	procysession "github.com/pohcee/procy-server/share/session"
	"github.com/pohcee/procy-server/share/tenant"
)

// headerProcyConnect is on every answer of the connect routes, refusals of the auth middleware included: procy tells
// this server from an old one (404 without it) and from a proxy (anything else without it).
const headerProcyConnect = "Procy-Connect"

// addConnectRoutes adds the preflight and the websocket of people's connections (share/session/PROTOCOL.md,
// section 5), unless [connect] disabled: then both answer 404 without Procy-Connect, as an old server.
func (al *APIListener) addConnectRoutes(r *mux.Router, systemGuard mux.MiddlewareFunc) {
	if al.config.Connect.Disabled {
		return
	}
	al.connectStopper = connect.NewStopper()
	al.connectOptions = connect.Options{
		Limits:   connect.NewLimits(al.config.Connect.MaxPerUser, al.config.Connect.MaxPerOrganization),
		Resume:   al.config.Connect.Resume,
		Attempts: connect.NewAttempts(al.config.Connect.ResumeAttemptsPerMinute, al.config.Connect.MaxPerUser),
		Stopper:  al.connectStopper,
		Log:      al.Logger,
	}
	// The preflight accepts only the credentials that could open the connection: it checks them as the websocket
	// does (a read-only token is 403 forbidden), so that procy says nothing about a connection that can't open.
	auth := al.connectPreflightAuth
	if al.insecureForTests {
		auth = func(next http.Handler) http.Handler { return next }
	}
	tunnels := al.permissionsMiddleware(users.PermissionTunnels)
	r.Handle("/connect", connectHeader(auth(systemGuard(al.billingReadOnly(tunnels(http.HandlerFunc(al.handleConnectPreflight))))))).
		Methods(http.MethodGet)
	r.Handle("/ws/connect", connectHeader(al.wsAuth(systemGuard(al.billingReadOnly(tunnels(al.transferGuard(http.HandlerFunc(al.handleConnectWS)))))))).
		Methods(http.MethodGet)
	// an attachment of a resumable connection: every check of a new one ([connect] resume = false: 404 with
	// Procy-Connect, so that procy ends the streams it holds)
	resume := http.HandlerFunc(al.handleResumeWS)
	if !al.config.Connect.Resume {
		resume = func(w http.ResponseWriter, _ *http.Request) {
			al.jsonErrorResponseWithErrCode(w, http.StatusNotFound, connect.CodeResumeUnknown, "This server doesn't continue connections.")
		}
	}
	// a person whose permission went while the connection was paused is told so plainly
	resumeTunnels := al.permissionsMiddlewareSaying(users.PermissionTunnels, msgNoPermissionAnymore)
	r.Handle("/ws/resume", connectHeader(al.wsAuth(systemGuard(al.billingReadOnly(resumeTunnels(al.transferGuard(resume))))))).
		Methods(http.MethodGet)
}

// connectWSPath is the path of the connection's websocket.
const connectWSPath = routes.AllRoutesPrefix + "/ws/connect"

// connectPreflightAuth checks the preflight's credentials as wsAuth checks those of /ws/connect: the scope of an API
// token is checked for that route.
func (al *APIListener) connectPreflightAuth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path, rawPath := r.URL.Path, r.URL.RawPath
		asWS := r.Clone(r.Context())
		asWS.URL.Path, asWS.URL.RawPath = connectWSPath, ""
		al.wsAuth(http.HandlerFunc(func(w http.ResponseWriter, authed *http.Request) {
			authed.URL.Path, authed.URL.RawPath = path, rawPath
			next.ServeHTTP(w, authed)
		})).ServeHTTP(w, asWS)
	})
}

func connectHeader(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set(headerProcyConnect, "1")
		next.ServeHTTP(&codedErrors{ResponseWriter: w}, r)
	})
}

// codedErrors gives an answer of a connect route of status 500 or more a code: server_error. Command line clients
// before automatic retry take an error without a code as final (forbidden), and stop procy forward; with
// server_error they try again. Refusals keep their codes.
type codedErrors struct {
	http.ResponseWriter
	rewrite bool // the body is replaced
}

func (c *codedErrors) WriteHeader(status int) {
	if status < http.StatusInternalServerError {
		c.ResponseWriter.WriteHeader(status)
		return
	}
	c.rewrite = true
	c.Header().Del("Content-Length")
	c.Header().Set("Content-Type", "application/json; charset=UTF-8")
	c.ResponseWriter.WriteHeader(status)
}

func (c *codedErrors) Write(b []byte) (int, error) {
	if !c.rewrite {
		return c.ResponseWriter.Write(b)
	}
	var e struct {
		Errors []struct {
			Code string `json:"code"`
		} `json:"errors"`
	}
	if json.Unmarshal(b, &e) == nil && len(e.Errors) > 0 && e.Errors[0].Code != "" {
		c.rewrite = false
		return c.ResponseWriter.Write(b)
	}
	body, err := json.Marshal(api.NewErrAPIPayloadFromMessage(connect.CodeServerError,
		"The server couldn't check or open the connection. Try again later.", ""))
	if err != nil {
		return 0, err
	}
	c.rewrite = false
	if _, err := c.ResponseWriter.Write(body); err != nil {
		return 0, err
	}
	return len(b), nil
}

// Hijack lets the websocket upgrade through.
func (c *codedErrors) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	return http.NewResponseController(c.ResponseWriter).Hijack()
}

func (c *codedErrors) Flush() { _ = http.NewResponseController(c.ResponseWriter).Flush() }

func (c *codedErrors) Unwrap() http.ResponseWriter { return c.ResponseWriter }

// connectStopWait bounds how long a stopping server waits for connections to tell procy (pause or end) and for its
// close: a paused connection continues elsewhere only when procy knows.
const connectStopWait = 7 * time.Second

// closeConnections ends the open connections (resumable ones are paused) and waits until procy knows.
func (al *APIListener) closeConnections() {
	if al.connectStopper != nil {
		al.connectStopper.Stop(connectStopWait)
	}
}

// connectTarget is a connection's target from the query.
type connectTarget struct {
	clientID string
	req      dispatch.SessionRequest
}

func connectTargetOf(r *http.Request) (connectTarget, error) {
	q := r.URL.Query()
	t := connectTarget{clientID: q.Get("client_id")}
	t.req.Host = q.Get("host")
	if t.req.Host == "" {
		t.req.Host = "127.0.0.1"
	}
	t.req.Scheme = q.Get("scheme")
	t.req.PersonKey = q.Get("key")
	t.req.EndToEnd = q.Get("end_to_end") == "1"
	port, err := strconv.Atoi(q.Get("port"))
	bad := func(msg string) (connectTarget, error) {
		return t, &connect.Refusal{Code: connect.CodeBadRequest, Message: msg}
	}
	switch {
	case t.clientID == "":
		return bad("client_id is required")
	case err != nil || port < 1 || port > 65535:
		return bad("port must be between 1 and 65535")
	case t.req.PersonKey != "" && !validPersonKey(t.req.PersonKey):
		return bad("key must be a key's fingerprint (SHA256:…)")
	}
	t.req.Port = port
	if err := dispatch.CheckStreamRequest(t.req.StreamRequest); err != nil {
		return bad(err.Error())
	}
	return t, nil
}

func validPersonKey(s string) bool {
	_, err := procysession.ParseFingerprint(s)
	return err == nil
}

// connectError answers a refusal before the upgrade, with the code of PROTOCOL.md.
func (al *APIListener) connectError(w http.ResponseWriter, err error) {
	var r *connect.Refusal
	if !errors.As(err, &r) {
		al.jsonError(w, err)
		return
	}
	status := http.StatusForbidden
	switch r.Code {
	case connect.CodeBadRequest:
		status = http.StatusBadRequest
	case connect.CodeUnauthorized:
		status = http.StatusUnauthorized
	}
	al.jsonErrorResponseWithErrCode(w, status, r.Code, r.Message)
}

var (
	errConnectNoAccess = &connect.Refusal{Code: connect.CodeNoAccess, Message: "There is no such device, or you don't have access to it."}
	// errConnectNoDeviceAccess is errConnectNoAccess where the device exists: the person has no access to it.
	errConnectNoDeviceAccess = &connect.Refusal{Code: connect.CodeNoAccess, Message: errConnectNoAccess.Message}
)

// What an attachment of a paused connection is told when the person lost the permission or the access meanwhile.
const (
	msgNoPermissionAnymore = "You no longer have permission to connect to devices."
	msgNoAccessAnymore     = "You no longer have access to this device."
	// errNoTunnelsPermission is checkAnyPermission's refusal for a person without the tunnels permission.
	errNoTunnelsPermission = `user does not have "tunnels" permission`
)

// connectChecks checks what a connection to clientID needs besides the sign-in: the tunnels permission, no Plus
// tunnel rules, access to the device (or, through an approved access request, to the service of use), which isn't
// paused, and the transfer limit. A refusal is a *connect.Refusal; another error is a failure to check. It returns
// when an approved access request that the access relies on ends (zero: none).
func (al *APIListener) connectChecks(ctx context.Context, username, clientID string, use clients.Use) (*clientdata.Client, time.Time, error) {
	ctx, u, err := al.connectPerson(ctx, username)
	if err != nil {
		return nil, time.Time{}, err
	}
	groups, err := al.clientGroupProvider.GetAll(ctx)
	if err != nil {
		return nil, time.Time{}, err
	}
	until, err := al.connectAccess(ctx, u, groups, clientID, use)
	if err != nil {
		return nil, time.Time{}, err
	}
	client, err := al.connectDevice(ctx, clientID)
	if err != nil {
		return nil, time.Time{}, err
	}
	return client, until, nil
}

// connectPerson checks the person's part of connectChecks: signed in, the tunnels permission, no Plus tunnel rules.
// It returns ctx with the person.
func (al *APIListener) connectPerson(ctx context.Context, username string) (context.Context, *users.User, error) {
	ctx = api.WithUser(ctx, username)
	u, err := al.getUserModelForAuth(ctx)
	if err != nil {
		if isRefusal(err) {
			return ctx, nil, &connect.Refusal{Code: connect.CodeUnauthorized, Message: "Your sign-in isn't valid anymore."}
		}
		return ctx, nil, err
	}
	if err := al.checkAnyPermission(ctx, u, []string{users.PermissionTunnels}); err != nil {
		if isRefusal(err) {
			if al.userService.SupportsGroupPermissions() {
				err = errors.New(errNoTunnelsPermission) // the permission is missing (not a store without group permissions)
			}
			return ctx, nil, &connect.Refusal{Code: connect.CodeForbidden, Message: err.Error()}
		}
		return ctx, nil, err
	}
	if err := al.checkUnrestrictedTunnels(ctx, u); err != nil {
		return ctx, nil, &connect.Refusal{Code: connect.CodeRestrictedTunnels,
			Message: "Your tunnel permission is restricted, so you can't connect this way. Use procy tunnel instead."}
	}
	return ctx, u, nil
}

// connectAccess checks u's access to the device (or, through an approved access request, to the service of use).
func (al *APIListener) connectAccess(ctx context.Context, u *users.User, groups []*cgroups.ClientGroup, clientID string, use clients.Use) (time.Time, error) {
	until, err := al.clientService.CheckClientAccessFor(ctx, clientID, u, groups, use)
	if err != nil {
		if accessrequests.IsRefusal(err) {
			// no_access, which every procy shows with this message and doesn't try again
			return time.Time{}, &connect.Refusal{Code: connect.CodeNoAccess, Message: refusalMessage(err)}
		}
		var ae errors2.APIError
		if errors.As(err, &ae) && ae.HTTPStatus == http.StatusForbidden {
			return time.Time{}, errConnectNoDeviceAccess // the device exists
		}
		if isRefusal(err) {
			return time.Time{}, errConnectNoAccess
		}
		return time.Time{}, err
	}
	return until, nil
}

// connectDevice checks the device's part of connectChecks: it exists, isn't paused, accepts people, and the transfer
// limit allows.
func (al *APIListener) connectDevice(ctx context.Context, clientID string) (*clientdata.Client, error) {
	client, err := al.clientService.GetByID(ctx, clientID)
	switch {
	case err != nil:
		return nil, err
	case client == nil:
		return nil, errConnectNoAccess
	case client.IsPaused():
		return nil, &connect.Refusal{Code: connect.CodeDevicePaused,
			Message: "The device is paused (" + client.GetPausedReason() + "), so nothing can connect to it."}
	case client.RefusesPeople():
		return nil, connect.DeviceRefusal(client.GetName(), chshare.RefusePeople)
	}
	if al.billing != nil && al.billing.Enforcer != nil {
		if tid, err := tenant.FromContext(ctx); err == nil {
			if err := al.billing.Enforcer.Allow(tid); err != nil {
				return nil, &connect.Refusal{Code: connect.CodeTransferLimit, Message: err.Error()}
			}
		}
	}
	return client, nil
}

// connectUse is a connection to the target of t, for the access check.
func connectUse(t connectTarget) clients.Use {
	return clients.Use{Kind: clients.UseService, Host: t.req.Host, Port: t.req.Port}
}

// isRefusal: err is the API's 4xx refusal, and not a failure to check.
func isRefusal(err error) bool {
	var ae errors2.APIError
	return errors.As(err, &ae) && ae.HTTPStatus >= 400 && ae.HTTPStatus < 500
}

// connectPreflight is the answer of GET /connect.
type connectPreflight struct {
	Version    int    `json:"version"`
	ClientID   string `json:"client_id"`
	ClientName string `json:"client_name"`
	User       string `json:"user"`
	Encrypted  bool   `json:"encrypted"`
	DeviceKey  string `json:"device_key"`
	Online     bool   `json:"online"`
	// Reason says why it isn't encrypted to the device (device_old, device_key_missing, node_old); "" when it is.
	// Optional: a server before it leaves it out.
	Reason string `json:"reason,omitempty"`
	// Direct is the answer's of the connection. A connection that isn't encrypted to the device can't be direct; its path
	// still says whether the organization allows another.
	Direct *connect.Direct `json:"direct,omitempty"`
}

// sessionsProber is a dispatcher that can tell whether the node holding a client can open sessions (peer.Dispatcher).
type sessionsProber interface {
	SessionsSupported(ctx context.Context, clientID string) (bool, error)
}

// preflightProbeTimeout bounds asking the node holding the device.
const preflightProbeTimeout = 10 * time.Second

// notEncryptedReason is why a connection to client wouldn't be encrypted to it: its node can't open sessions (a
// rolling update; it opens nothing to ask), else what the device said at connect.
func (al *APIListener) notEncryptedReason(ctx context.Context, client *clientdata.Client, version int) string {
	if p, ok := al.dispatcher.(sessionsProber); ok && client.IsConnected() {
		probeCtx, cancel := context.WithTimeout(ctx, preflightProbeTimeout)
		supported, err := p.SessionsSupported(probeCtx, client.GetID())
		cancel()
		if err == nil && !supported {
			return clienttunnel.ReasonNodeOld
		}
	}
	if version >= procysession.Version {
		return clienttunnel.ReasonDeviceKeyMissing
	}
	return clienttunnel.ReasonDeviceOld
}

// handleConnectPreflight says what a connection would be, without touching the device.
func (al *APIListener) handleConnectPreflight(w http.ResponseWriter, r *http.Request) {
	t, err := connectTargetOf(r)
	if err != nil {
		al.connectError(w, err)
		return
	}
	user, err := al.getUserModelForAuth(r.Context())
	if err != nil {
		al.jsonError(w, err)
		return
	}
	client, _, err := al.connectChecks(r.Context(), user.Username, t.clientID, connectUse(t))
	if err != nil {
		al.connectError(w, err)
		return
	}
	version, key := client.GetConnectCapability()
	p := connectPreflight{
		Version: connect.Version, ClientID: client.GetID(), ClientName: client.GetName(), User: user.Username,
		Online: client.IsConnected(), Direct: al.connectDirect(r.Context(), t.clientID),
	}
	if version >= procysession.Version && key != "" {
		p.Encrypted, p.DeviceKey = true, key
	} else if client.RefusesServer() {
		// only a connection that the server could read is possible, and the device refuses those
		al.connectError(w, connect.DeviceRefusal(client.GetName(), chshare.RefuseServer))
		return
	} else {
		p.Reason = al.notEncryptedReason(r.Context(), client, version)
	}
	al.writeJSONResponse(w, http.StatusOK, api.NewSuccessPayload(p))
}

// handleConnectWS serves one connection.
func (al *APIListener) handleConnectWS(w http.ResponseWriter, r *http.Request) {
	t, err := connectTargetOf(r)
	if err != nil {
		al.connectError(w, err)
		return
	}
	b, err := al.newRemoteSessionBackend(r)
	if err != nil {
		al.jsonError(w, err)
		return
	}
	al.serveConnection(w, r, t, b)
}

// handleResumeWS serves an attachment of a resumable connection (/ws/resume): as a new connection, to the device
// itself only.
func (al *APIListener) handleResumeWS(w http.ResponseWriter, r *http.Request) {
	t, err := connectTargetOf(r)
	if err == nil {
		t.req.ResumeOf = r.URL.Query().Get("resume_of")
		switch {
		case !clienttunnel.ValidConnectionID(t.req.ResumeOf):
			err = &connect.Refusal{Code: connect.CodeBadRequest, Message: "resume_of must be a connection's id"}
		case t.req.PersonKey == "":
			err = &connect.Refusal{Code: connect.CodeBadRequest, Message: "key is required"}
		case t.req.EndToEnd:
			t.req.EndToEnd = false // an attachment is to the device only anyway
		}
	}
	if err != nil {
		al.connectError(w, err)
		return
	}
	b, err := al.newRemoteSessionBackend(r)
	if err != nil {
		al.jsonError(w, err)
		return
	}
	al.serveConnection(w, r, t, b)
}

// serveConnection upgrades and serves the connection to t.
func (al *APIListener) serveConnection(w http.ResponseWriter, r *http.Request, t connectTarget, b *remoteSessionBackend) {
	t.req.Username = b.owner.Username
	t.req.SourceIP, t.req.SourcePort = b.remoteIP, b.remotePort
	cb := &connectBackend{al: al, rs: b, clientID: t.clientID, use: connectUse(t), resume: t.req.ResumeOf != ""}
	name, refusesServer := "", false
	if c, err := al.clientService.GetByID(r.Context(), t.clientID); err == nil && c != nil {
		name, refusesServer = c.GetName(), c.RefusesServer()
	}
	ws, err := connect.Upgrader.Upgrade(w, r, http.Header{headerProcyConnect: {"1"}})
	if err != nil {
		al.Errorf("Failed to establish WS connection: %v", err)
		return
	}
	o := al.connectOptions
	connect.Serve(context.WithoutCancel(r.Context()), ws, cb, connect.Request{
		Tenant: b.owner.Tenant, Username: b.owner.Username, ClientID: t.clientID, ClientName: name, Session: t.req,
		RefusesServer: refusesServer, Direct: al.connectDirect(r.Context(), t.clientID),
	}, o)
}

// connectDirect is what procy needs for direct connections with the device in the organization of ctx; nil: they aren't offered.
func (al *APIListener) connectDirect(ctx context.Context, clientID string) *connect.Direct {
	if al.direct == nil || al.direct.service == nil {
		return nil
	}
	st, err := al.direct.store.Get(ctx)
	if err != nil { // the connection goes through the server, as always
		al.Errorf("direct connections: reading the setting: %v", err)
		return nil
	}
	path, err := directconn.NormalPath(st.ProcyPath)
	if err != nil {
		return nil
	}
	return &connect.Direct{Path: path, STUN: al.stunServers(),
		Unlikely: al.direct.service.Outlook(ctx, clientID).State == directconn.DirectUnlikely}
}

// connectBackend checks a connection's person as a browser terminal's (connect.Backend).
type connectBackend struct {
	al       *APIListener
	rs       *remoteSessionBackend
	clientID string
	use      clients.Use // the connection's target
	resume   bool        // an attachment of a resumable connection (/ws/resume)
	mu       sync.Mutex
	until    time.Time // when an approved access request ends, as of the last check; zero: none
}

func (b *connectBackend) Recheck(ctx context.Context) error {
	if err := b.rs.recheck(ctx); err != nil {
		if errors.Is(err, remotesession.ErrCheckFailed) {
			return err
		}
		return &connect.Refusal{Code: connect.CodeUnauthorized, Message: "Your sign-in isn't valid anymore."}
	}
	_, until, err := b.al.connectChecks(ctx, b.rs.owner.Username, b.clientID, b.use)
	if err == nil {
		b.mu.Lock()
		b.until = until
		b.mu.Unlock()
	}
	if b.resume {
		err = attachmentRefusal(err)
	}
	return err
}

// attachmentRefusal says plainly why an attachment of a paused connection is refused when the person lost the
// tunnels permission or the access to the device meanwhile; the code stays.
func attachmentRefusal(err error) error {
	var r *connect.Refusal
	switch {
	case err == nil || !errors.As(err, &r):
		return err
	case r == errConnectNoDeviceAccess:
		return &connect.Refusal{Code: r.Code, Message: msgNoAccessAnymore}
	case r.Code == connect.CodeForbidden && r.Message == errNoTunnelsPermission:
		return &connect.Refusal{Code: r.Code, Message: msgNoPermissionAnymore}
	}
	return err
}

// AccessEnds implements connect.Deadliner.
func (b *connectBackend) AccessEnds() time.Time {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.until
}

func (b *connectBackend) OpenSession(ctx context.Context, clientID string, req dispatch.SessionRequest) (*dispatch.Session, error) {
	return b.al.dispatcher.OpenSession(ctx, clientID, req)
}

func (b *connectBackend) DropHeld(ctx context.Context, clientID, person string, drops []procysession.Drop) error {
	return b.al.dispatcher.DropHeld(ctx, clientID, person, drops)
}

func (b *connectBackend) OpenStream(ctx context.Context, clientID string, req dispatch.StreamRequest) (io.ReadWriteCloser, error) {
	req.Person = b.rs.owner.Username
	return b.al.dispatcher.OpenStream(ctx, clientID, req)
}
