package chserver

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/pohcee/procy-server/server/accessrequests"
	"github.com/pohcee/procy-server/server/api"
	errors2 "github.com/pohcee/procy-server/server/api/errors"
	"github.com/pohcee/procy-server/server/api/users"
	"github.com/pohcee/procy-server/server/auditlog"
	"github.com/pohcee/procy-server/server/bearer"
	"github.com/pohcee/procy-server/server/clients"
	"github.com/pohcee/procy-server/server/clients/clientdata"
	"github.com/pohcee/procy-server/server/clients/clienttunnel"
	"github.com/pohcee/procy-server/server/credentials"
	"github.com/pohcee/procy-server/server/dispatch"
	"github.com/pohcee/procy-server/server/knownhosts"
	"github.com/pohcee/procy-server/server/publicports"
	"github.com/pohcee/procy-server/server/recordings"
	"github.com/pohcee/procy-server/server/remotedesktop"
	"github.com/pohcee/procy-server/server/remotesession"
	"github.com/pohcee/procy-server/server/sshkeys"
	"github.com/pohcee/procy-server/server/vault"
	chshare "github.com/pohcee/procy-server/share"
	"github.com/pohcee/procy-server/share/tenant"
)

const (
	// maxSavedSignIns is how many saved credentials a terminal tries; the session engine stops after three attempts.
	maxSavedSignIns = 3
	// keepLoginFor: a terminal extends the login session that opened it when less than this is left of it, since the
	// page makes no other requests. The limits of idle terminals bound it.
	keepLoginFor = bearer.DefaultTokenLifetime / 2
)

// initRemoteSessions sets al.remoteSessions if repos stores what browser terminals need. They end with ctx, so that the
// browser learns that the server stops, and not that the device is gone.
func (al *APIListener) initRemoteSessions(ctx context.Context, repos *Repositories) {
	if al.credentials == nil || repos.KnownHosts == nil {
		return
	}
	al.knownHosts = repos.KnownHosts
	desktops := al.config.RemoteDesktop
	if desktops.GuacdAddress != "" {
		al.guacd = remotedesktop.New(remotedesktop.Config{
			Address: desktops.GuacdAddress, BridgePorts: desktops.ParsedBridgePorts,
			Instances: desktops.ParsedInstances, RestartSocket: desktops.GuacdRestartSocket,
			BridgeHost: desktops.BridgeAddress, Log: al.Logger,
		})
	}
	al.remoteSessions = remotesession.New(remotesession.Options{
		IdleAfter:    al.config.Server.RemoteSessionIdleTimeout,
		NoInputAfter: al.config.Server.RemoteSessionInputTimeout,
		Log:          al.Logger,
		Guacd:        al.guacd,
		MaxDesktops:  desktops.MaxSessions,

		MaxDesktopsPerTenant: desktops.MaxSessionsPerOrganization,

		DriveOpeners:     al.driveOpeners(),
		MaxDrives:        al.config.Drives.MaxDrives,
		MaxDrivesPerUser: al.config.Drives.MaxPerUser,

		MaxDrivesPerTenant: al.config.Drives.MaxPerOrganization,

		Meter: al.meter,
	})
	al.shareDrives(ctx, repos.Drives)
	context.AfterFunc(ctx, al.remoteSessions.Close)
}

// CloseRemoteSessions ends the browser terminals. It must run while the audit log, the storage and the connections to
// the clients are still open.
func (al *APIListener) CloseRemoteSessions() {
	al.closeConnections()
	if al.remoteSessions != nil {
		al.remoteSessions.Close()
	}
	if al.recordings != nil { // the last parts of desktops, as far as time allows
		ctx, cancel := context.WithTimeout(context.Background(), desktopsStopTimeout)
		defer cancel()
		if err := al.recordings.WaitDesktops(ctx); err != nil {
			al.Errorf("Desktop recordings not sealed before the server stopped: %v", err)
		}
	}
}

// desktopsStopTimeout is how long a server that stops waits for desktop recordings to be stored and sealed.
const desktopsStopTimeout = 30 * time.Second

// handleRemoteSessionsWS serves one websocket of a browser terminal.
func (al *APIListener) handleRemoteSessionsWS(w http.ResponseWriter, req *http.Request) {
	b, err := al.newRemoteSessionBackend(req)
	if err != nil {
		al.jsonError(w, err)
		return
	}
	conn, err := apiUpgrader.Upgrade(w, req, nil)
	if err != nil {
		al.Errorf("Failed to establish WS connection: %v", err)
		return
	}
	al.remoteSessions.Serve(conn, b)
}

// remoteSessionBackend is what one websocket's user may do (remotesession.Backend). It outlives the request.
type remoteSessionBackend struct {
	al         *APIListener
	owner      remotesession.Owner
	remoteIP   string
	remotePort int // 0 behind a proxy
	// signedIn: the request has the token of a login session, and not that of a script.
	signedIn bool
	session  sshkeys.Session // that login session
	// recheck authenticates the request's login again.
	recheck func(ctx context.Context) error
	// drive: the websocket opened a drive, through which more than through a terminal may pass.
	drive atomic.Bool
}

func (al *APIListener) newRemoteSessionBackend(req *http.Request) (*remoteSessionBackend, error) {
	tid, err := tenant.FromContext(req.Context())
	if err != nil {
		return nil, err
	}
	user, err := al.getUserModelForAuth(req.Context())
	if err != nil {
		return nil, err
	}
	b := &remoteSessionBackend{
		al:       al,
		owner:    remotesession.Owner{Tenant: tid, Username: user.Username},
		remoteIP: chshare.RemoteIP(req),
		recheck:  al.loginRecheck(req),
	}
	if token := webSocketToken(req); token != "" { // goes first (wsAuth)
		parsed, err := bearer.ParseToken(token, al.config.API.JWTSecret)
		// not with a session of an older server that isn't found by the user's name (errOtherName)
		if err == nil && parsed.AppClaims.Username == user.Username {
			b.signedIn, b.session = true, keySession(parsed.AppClaims)
		}
	}
	if host, port, err := net.SplitHostPort(req.RemoteAddr); err == nil && host == b.remoteIP {
		b.remotePort, _ = strconv.Atoi(port)
	}
	return b, nil
}

// loginRecheck returns a function that tells whether a request that wsAuth let pass would still pass: its organization
// is active, and its login valid, whose session is extended then.
func (al *APIListener) loginRecheck(req *http.Request) func(ctx context.Context) error {
	login := al.credentialRecheck(req)
	if al.tenantResolver == nil {
		return login
	}
	was, err := tenant.FromContext(req.Context())
	if err != nil {
		return func(context.Context) error { return errUnauthorized }
	}
	again := req.Clone(context.WithoutCancel(req.Context()))
	again.Body = nil
	return func(ctx context.Context) error {
		switch id, err := al.tenantResolver.Resolve(again.WithContext(ctx)); {
		case err != nil:
			return checkFailed(err)
		case id != was:
			return errUnauthorized
		}
		return login(ctx)
	}
}

func (al *APIListener) credentialRecheck(req *http.Request) func(ctx context.Context) error {
	uri, method := req.URL.Path, req.Method
	access := bearer.Access{UserAgent: req.UserAgent(), RemoteAddr: req.RemoteAddr}
	token := webSocketToken(req)
	if token == "" {
		username, password, _ := req.BasicAuth()
		return func(ctx context.Context) error {
			// without the ban for failed logins: others can cause one, and it must not hide a revoked token
			ok, _, err := al.checkBasicAuth(ctx, method, uri, username, password)
			switch {
			case ok:
				return nil
			case err == nil, bearer.IsStale(err), errors.Is(err, ErrThatPasswordHasExpired), errors.Is(err, ErrInvalidScopeOfThatToken):
				return errUnauthorized
			}
			return checkFailed(err)
		}
	}
	return func(ctx context.Context) error {
		tok, err := bearer.ParseToken(token, al.config.API.JWTSecret)
		if err != nil {
			return errUnauthorized
		}
		ok, login, err := bearer.ValidateBearerToken(ctx, tok, uri, method, al.apiSessions, al.Logger)
		if err == nil && ok {
			ok, err = al.sessionAllowed(ctx, tok.AppClaims)
		}
		switch {
		case err != nil && !bearer.IsStale(err):
			return checkFailed(err)
		case err != nil || !ok:
			return errUnauthorized
		}
		if now := time.Now(); login.ExpiresAt.Before(now.Add(keepLoginFor)) {
			a := access
			a.At = now
			if err := bearer.TouchSession(ctx, al.apiSessions, login, a); err != nil {
				al.Errorf("Failed to update the login session: %v", err)
			}
		}
		return nil
	}
}

func checkFailed(err error) error { return fmt.Errorf("%w: %w", remotesession.ErrCheckFailed, err) }

// refusal returns err if it is the API's refusal, and otherwise that the check failed.
func refusal(err error) error {
	var refused errors2.APIError
	if err == nil || errors.As(err, &refused) && refused.HTTPStatus >= 400 && refused.HTTPStatus < 500 {
		return err
	}
	return checkFailed(err)
}

func (b *remoteSessionBackend) Owner() remotesession.Owner { return b.owner }

// user returns the user as stored now, and ctx for code that takes the user from it.
func (b *remoteSessionBackend) user(ctx context.Context) (context.Context, *users.User, error) {
	ctx = api.WithUser(ctx, b.owner.Username)
	u, err := b.al.getUserModelForAuth(ctx)
	return ctx, u, err
}

// may reports whether the user has a permission.
func (b *remoteSessionBackend) may(ctx context.Context, u *users.User, permission string) (bool, error) {
	err := b.al.checkAnyPermission(ctx, u, []string{permission})
	if err == nil {
		return true, nil
	}
	if err = refusal(err); errors.Is(err, remotesession.ErrCheckFailed) {
		return false, err
	}
	return false, nil
}

// accessFor returns the user if they may use the client so, and when an approved access request that this relies
// on ends (zero: none).
func (b *remoteSessionBackend) accessFor(ctx context.Context, clientID string, use clients.Use) (context.Context, *users.User, time.Time, error) {
	ctx, u, err := b.user(ctx)
	if err != nil {
		return ctx, nil, time.Time{}, refusal(err)
	}
	if err := b.al.checkAnyPermission(ctx, u, []string{users.PermissionTunnels}); err != nil {
		return ctx, nil, time.Time{}, refusal(err)
	}
	groups, err := b.al.clientGroupProvider.GetAll(ctx)
	if err != nil {
		return ctx, nil, time.Time{}, checkFailed(err)
	}
	until, err := b.al.clientService.CheckClientAccessFor(ctx, clientID, u, groups, use)
	return ctx, u, until, refusal(err)
}

// accessError is the websocket's answer to a refused access check.
func accessError(err error) error {
	if errors.Is(err, remotesession.ErrCheckFailed) {
		return err
	}
	if accessrequests.IsRefusal(err) {
		return &remotesession.Error{Code: remotesession.CodeAccessRequestRequired, Message: refusalMessage(err)}
	}
	return &remotesession.Error{Code: remotesession.CodeBadRequest, Message: "There is no such device, or you don't have access to it."}
}

// refusalMessage is the message of an API refusal.
func refusalMessage(err error) string {
	var ae errors2.APIError
	if errors.As(err, &ae) && ae.Message != "" {
		return ae.Message
	}
	return err.Error()
}

// serviceUse is a connection to t, for the access check.
func serviceUse(t remotesession.Target) clients.Use {
	return clients.Use{Kind: clients.UseService, Host: t.Host, Port: t.Port}
}

// recordedUse is a terminal or desktop (kind) to t that is recorded, as required, and has nothing else
// (accessrequests.Allows).
func recordedUse(kind string, t remotesession.Target) clients.Use {
	if kind == remotesession.KindRDP {
		return clients.Use{Kind: clients.UseRecordedDesktop, Host: t.Host, Port: t.Port}
	}
	return clients.Use{Kind: clients.UseRecordedTerminal, Host: t.Host, Port: t.Port}
}

func (b *remoteSessionBackend) Authorize(ctx context.Context, clientID string) error {
	_, err := b.authorizeUse(ctx, clientID, clients.Use{Kind: clients.UseDevice})
	return err
}

// AuthorizeTarget implements remotesession.TargetAuthorizer: an approved access request may be for one service only,
// and ends at a set time.
func (b *remoteSessionBackend) AuthorizeTarget(ctx context.Context, clientID string, t remotesession.Target) (time.Time, error) {
	return b.authorizeUse(ctx, clientID, serviceUse(t))
}

// AuthorizeRecorded implements remotesession.RecordedAuthorizer: a terminal or desktop that runs only because of an
// approval of recorded sessions.
func (b *remoteSessionBackend) AuthorizeRecorded(ctx context.Context, clientID, kind string, t remotesession.Target) (time.Time, error) {
	return b.authorizeUse(ctx, clientID, recordedUse(kind, t))
}

func (b *remoteSessionBackend) authorizeUse(ctx context.Context, clientID string, use clients.Use) (time.Time, error) {
	if err := b.recheck(ctx); err != nil {
		return time.Time{}, err
	}
	_, _, until, err := b.accessFor(ctx, clientID, use)
	if accessrequests.IsRefusal(err) {
		return time.Time{}, accessError(err) // ends the session with access_ended
	}
	if err != nil {
		return time.Time{}, err
	}
	if b.drive.Load() && b.al.billing != nil && b.al.billing.Enforcer != nil {
		return until, b.al.billing.Enforcer.Allow(b.owner.Tenant) // as transferGuard
	}
	return until, nil
}

func (b *remoteSessionBackend) Prepare(ctx context.Context, o remotesession.Open) (*remotesession.Plan, error) {
	b.drive.Store(isDrive(o.Kind))
	asked := targetOf(o.Kind, o.Host, o.Port)
	ctx, u, recordedOnly, err := b.terminalAccess(ctx, o, asked)
	if err != nil {
		return nil, accessError(err)
	}
	if err := b.al.checkUnrestrictedTunnels(ctx, u); err != nil {
		return nil, err
	}
	client, err := b.al.activeClient(ctx, o.ClientID)
	if err != nil {
		return nil, err
	}
	if client == nil {
		return nil, errDeviceOffline()
	}
	if client.IsPaused() {
		return nil, &remotesession.Error{Code: remotesession.CodeBadRequest,
			Message: "The device is paused (" + client.GetPausedReason() + "), so nothing can connect to it."}
	}
	if client.RefusesServer() { // its device would refuse the stream
		return nil, deviceRefusesError(client.GetName(), client.GetOSKernel(), o.Kind)
	}
	mayVault, err := b.may(ctx, u, users.PermissionVault)
	if err != nil {
		return nil, err
	}
	record, err := b.recordMode(ctx, o.Kind) // before anybody signs in for a session that can't start
	if recordedOnly {
		record, err = remotesession.RecordRequired, b.recordable(ctx, o.Kind)
	}
	if err != nil {
		return nil, err
	}
	// an approval of one service lets its holder sign in, and keep nothing for the device: no password, and no host
	// key, also not one seen the first time (everyone would trust it after)
	mayKeep, err := b.al.mayKeepForDevice(ctx, u, o.ClientID)
	if err != nil {
		return nil, checkFailed(err)
	}
	mayVault = mayVault && mayKeep
	p := &remotesession.Plan{CanSave: mayVault, CanAcceptHostKey: mayVault, Record: record}
	if !mayKeep {
		p.NoNewHostKey = "An approval of one service can't trust it: ask an administrator to connect to the device once first, or ask for access to the whole device."
	}
	if recordedOnly {
		p.CanSave, p.CanAcceptHostKey, p.RecordedOnly = false, false, true
		what, find := "a recorded terminal", b.al.accessRequests.RecordedTerminal
		if o.Kind == remotesession.KindRDP {
			what, find = "a recorded remote desktop", b.al.accessRequests.RecordedDesktop
		}
		p.NoNewHostKey = "An approval of " + what + " can't trust it: ask an administrator to connect to the device once first."
		g, ok, err := find(ctx, u.Username, o.ClientID, accessrequests.Service{Host: asked.Host, Port: asked.Port})
		if err != nil {
			return nil, checkFailed(err)
		}
		if !ok { // ended meanwhile
			return nil, accessError(accessrequests.Refusal("Your approval of " + what + " has ended."))
		}
		p.AccessRequestID = g.ID
	}
	switch {
	case o.CredentialID != 0 && o.KeyID != 0:
		return nil, &remotesession.Error{Code: remotesession.CodeBadRequest, Message: "Choose either a saved credential or an SSH key."}
	case o.KeyID != 0 && credentialType(o.Kind) != credentials.TypeSSH:
		return nil, &remotesession.Error{Code: remotesession.CodeBadRequest, Message: "SSH keys can only sign in to an SSH server."}
	case o.KeyID != 0:
		err = b.planKey(ctx, p, o, u)
	case o.CredentialID != 0:
		err = b.planCredential(ctx, p, o, u, client)
	case o.Username != "" || o.Password != "":
		if o.Username == "" {
			return nil, &remotesession.Error{Code: remotesession.CodeBadRequest, Message: "The username is missing."}
		}
		p.Explicit = true
		p.Target = targetOf(o.Kind, o.Host, o.Port)
		p.SignIns = []remotesession.SignIn{{Username: o.Username, Password: o.Password}}
	default:
		err = b.planSaved(ctx, p, o, u, client, mayVault)
	}
	if err != nil {
		return nil, err
	}
	if p.Target != asked { // a saved credential's own address: an approval for one service must cover it too
		use := serviceUse(p.Target)
		if recordedOnly {
			use = recordedUse(o.Kind, p.Target)
		}
		if _, _, _, err := b.accessFor(ctx, o.ClientID, use); err != nil {
			return nil, accessError(err)
		}
	}
	if o.Kind == remotesession.KindRDP {
		p.RequireNLA = requireNLA(o.Security, client, p.Target)
		if p.Explicit && o.CredentialID == 0 {
			p.SignIns[0].RequireNLA = p.RequireNLA
		}
	}
	return p, nil
}

// terminalAccess checks that the user may open the session o to asked: as a connection to that service (an approval of
// the device or of the service), or else, for a terminal or a desktop, as a recorded one (recordedOnly): an approval of
// recorded sessions of its kind, or of the device where a policy requires recorded sessions only. A wider approval
// wins.
func (b *remoteSessionBackend) terminalAccess(ctx context.Context, o remotesession.Open, asked remotesession.Target) (context.Context, *users.User, bool, error) {
	uctx, u, _, err := b.accessFor(ctx, o.ClientID, serviceUse(asked))
	recordable := o.Kind == remotesession.KindSSH || o.Kind == remotesession.KindRDP
	if err == nil || !recordable || !accessrequests.IsRefusal(err) || b.al.accessRequests == nil {
		return uctx, u, false, err
	}
	rctx, ru, _, rerr := b.accessFor(ctx, o.ClientID, recordedUse(o.Kind, asked))
	if rerr != nil {
		if accessrequests.IsRefusal(rerr) {
			return uctx, u, false, err // the first refusal says what is missing
		}
		return rctx, ru, false, rerr
	}
	return rctx, ru, true, nil
}

// recordable refuses a terminal or desktop (kind) that an approval of recorded sessions requires to be recorded, when it
// can't be now (whatever the organization's recording mode): before anybody signs in.
func (b *remoteSessionBackend) recordable(ctx context.Context, kind string) error {
	if b.al.recordings == nil {
		what := "a recorded terminal only, and this server doesn't record terminal sessions."
		if kind == remotesession.KindRDP {
			what = "a recorded remote desktop only, and this server doesn't record remote desktops."
		}
		return &remotesession.Error{Code: remotesession.CodeRecordingUnavailable, Message: "Your approval is for " + what}
	}
	check := b.al.recordings.CheckApproval
	if kind == remotesession.KindRDP { // this server's store, the vault, the limits: what would stop it here
		check = b.al.recordings.CheckDesktopApproval
	}
	err := check(ctx)
	var unavailable *recordings.Unavailable
	if errors.As(err, &unavailable) {
		return &remotesession.Error{Code: remotesession.CodeRecordingUnavailable, Message: unavailable.Message}
	}
	return err
}

// credentialType returns the type of the credentials for a kind of session.
func credentialType(kind string) credentials.Type {
	switch kind {
	case remotesession.KindRDP:
		return credentials.TypeRDP
	case remotesession.KindSMB:
		return credentials.TypeSMB
	}
	return credentials.TypeSSH
}

// asUsed returns a credential as a kind of session uses it, and false if it can't. The password for the desktop of a
// Windows device is that of its own shares too, so nobody has to save it twice; on other machines it isn't tried.
func asUsed(c credentials.Credential, kind string) (credentials.Credential, bool) {
	if host, _ := c.Address(); kind == remotesession.KindSMB && c.Type == credentials.TypeRDP && host == credentials.DeviceHost {
		c.Type, c.Settings = credentials.TypeSMB, credentials.Settings{}
	}
	return c, c.Type == credentialType(kind)
}

// isForShare is false for a credential that is saved for another share.
func isForShare(c credentials.Credential, o remotesession.Open) bool {
	return c.Settings.Share == "" || o.Drive != nil && strings.EqualFold(c.Settings.Share, o.Drive.Share)
}

func isDrive(kind string) bool {
	return kind == remotesession.KindSFTP || kind == remotesession.KindSMB
}

// targetOf returns the address a session connects to, written as credentials.Credential.Address writes it.
func targetOf(kind, host string, port int) remotesession.Target {
	return addressOf(credentials.Credential{Type: credentialType(kind), Settings: credentials.Settings{Host: host, Port: port}})
}

// requireNLA decides whether a desktop gets a password only with network level authentication. security is the choice
// for this sign-in (credentials.Settings.Security). Without one it is needed, except on a device that is known not to
// run Windows: xrdp doesn't have it.
func requireNLA(security string, client *clientdata.Client, t remotesession.Target) bool {
	switch security {
	case credentials.SecurityNLA:
		return true
	case credentials.SecurityTLS:
		return false
	}
	kernel := client.GetOSKernel()
	return t.Host != credentials.DeviceHost || kernel == "" || kernel == "windows"
}

// accountName is how a session shows a user, and takes one that a person types: DOMAIN\user with a domain.
func accountName(domain, username string) string {
	if domain == "" {
		return username
	}
	return domain + `\` + username
}

func addressOf(c credentials.Credential) remotesession.Target {
	host, port := c.Address()
	return remotesession.Target{Host: host, Port: port}
}

// planCredential signs in with one saved credential, at its own address only.
func (b *remoteSessionBackend) planCredential(ctx context.Context, p *remotesession.Plan, o remotesession.Open, u *users.User, client *clientdata.Client) error {
	list, err := b.al.credentials.List(ctx, o.ClientID, u)
	if err != nil {
		return err
	}
	for _, stored := range list {
		c, ok := asUsed(stored, o.Kind)
		if c.ID != o.CredentialID || !ok {
			continue
		}
		if !isForShare(c, o) {
			return &remotesession.Error{Code: remotesession.CodeCredentialWrongAddress,
				Message: "This credential is saved for the share " + c.Settings.Share + ", and is never used for another one."}
		}
		p.Target = addressOf(c)
		wanted := p.Target
		if o.Host != "" {
			wanted.Host = targetOf(o.Kind, o.Host, 0).Host
		}
		if o.Port != 0 {
			wanted.Port = o.Port
		}
		if wanted != p.Target {
			return &remotesession.Error{Code: remotesession.CodeCredentialWrongAddress,
				Message: "This credential is saved for " + p.Target.String() + ", and is never sent to another address."}
		}
		p.Explicit = true
		return b.addCredential(ctx, p, o, c, u, client)
	}
	return errCredentialNotFound()
}

// savedFor returns the address that o connects to, that of the first credential in list if it names none, and the
// credentials saved for it. Only those for the kind of session count. A drive that names no address is of the device.
func savedFor(list []credentials.Credential, o remotesession.Open) (target remotesession.Target, saved []credentials.Credential) {
	target = targetOf(o.Kind, o.Host, o.Port)
	chosen := o.Host != "" || o.Port != 0 || isDrive(o.Kind)
	for _, stored := range list {
		c, ok := asUsed(stored, o.Kind)
		if !ok || !isForShare(c, o) {
			continue
		}
		if !chosen {
			target, chosen = addressOf(c), true
		}
		if addressOf(c) == target {
			saved = append(saved, c)
		}
	}
	return target, saved
}

// planSaved chooses the target, and the sign-ins for it: the user's own keys, then what is saved for the device.
func (b *remoteSessionBackend) planSaved(ctx context.Context, p *remotesession.Plan, o remotesession.Open, u *users.User, client *clientdata.Client, mayVault bool) error {
	list, err := b.al.credentials.List(ctx, o.ClientID, u) // the default first
	if err != nil {
		return err
	}
	var saved []credentials.Credential
	p.Target, saved = savedFor(list, o)
	if err := b.planDevice(ctx, p, o, saved, u, client, mayVault); err != nil {
		return err
	}
	if credentialType(o.Kind) != credentials.TypeSSH {
		return nil
	}
	return b.addOwnKeys(ctx, p, o.ClientID, saved, u)
}

// planDevice adds the sign-ins saved for the device.
func (b *remoteSessionBackend) planDevice(ctx context.Context, p *remotesession.Plan, o remotesession.Open, saved []credentials.Credential, u *users.User, client *clientdata.Client, mayVault bool) error {
	for _, c := range saved[:min(len(saved), maxSavedSignIns)] {
		if err := b.addCredential(ctx, p, o, c, u, client); err != nil && !errors.Is(err, credentials.ErrNotFound) {
			return err
		}
	}
	// The old entries are for the SSH server of the device.
	if len(p.SignIns) > 0 || credentialType(o.Kind) != credentials.TypeSSH || p.Target != targetOf(remotesession.KindSSH, "", 0) {
		return nil
	}
	username, password, found, err := b.al.credentials.Legacy(ctx, o.ClientID, u, mayVault)
	switch {
	case errors.Is(err, vault.ErrLocked):
		p.AskReason, p.CanSave = remotesession.AskVaultLocked, false
	case err != nil:
		return err
	case found:
		p.SignIns = []remotesession.SignIn{{Username: username, Password: password}}
	}
	return nil
}

// addCredential adds a saved credential to p. If its secret can't be read, the person is asked for the password.
func (b *remoteSessionBackend) addCredential(ctx context.Context, p *remotesession.Plan, o remotesession.Open, c credentials.Credential, u *users.User, client *clientdata.Client) error {
	used, secret, err := b.al.credentials.Use(ctx, c.ClientID, c.ID, u)
	switch {
	case err == nil:
		now, ok := asUsed(*used, o.Kind)
		if !ok || addressOf(now) != p.Target || !isForShare(now, o) { // changed since it was listed
			return errCredentialNotFound()
		}
		si := signInOf(now, client)
		si.CredentialID, si.Label = used.ID, used.Label
		si.Password, si.PrivateKey, si.Passphrase = secret.Password, secret.PrivateKey, secret.Passphrase
		p.SignIns = append(p.SignIns, si)
		return nil
	case errors.Is(err, credentials.ErrNotFound):
		return errCredentialNotFound()
	case ctx.Err() != nil:
		return ctx.Err()
	case errors.Is(err, vault.ErrLocked):
		p.AskReason, p.CanSave = remotesession.AskVaultLocked, false
	default:
		b.al.Errorf("client %q: the secret of credential %d can't be read: %v", c.ClientID, c.ID, err)
	}
	p.SignIns = append(p.SignIns, signInOf(c, client))
	return nil
}

// signInOf returns what a credential says besides its secret.
func signInOf(c credentials.Credential, client *clientdata.Client) remotesession.SignIn {
	si := remotesession.SignIn{Username: accountName(c.Domain, c.Username), FirstCommand: c.Settings.FirstCommand}
	if c.Type == credentials.TypeRDP {
		si.Keyboard, si.Console = c.Settings.Keyboard, c.Settings.Console
		si.RequireNLA = requireNLA(c.Settings.Security, client, addressOf(c))
	}
	si.ReadOnly = c.Settings.ReadOnly
	return si
}

// deviceRefusesError is what the browser is told when device name (of OS kernel) refuses connections made by the
// server: for a terminal, desktop or files, device_refuses with the way in from the person's computer (procy ssh,
// procy rdp for a Windows device: never SSH there); for a drive (procy mount), ERR_CODE_DEVICE_REFUSES_SERVER.
func deviceRefusesError(name, kernel, kind string) *remotesession.Error {
	if isDrive(kind) {
		return &remotesession.Error{Code: publicports.ErrCodeDeviceRefusesServer,
			Message: fmt.Sprintf(publicports.MsgDeviceRefusesServer, name)}
	}
	return &remotesession.Error{Code: remotesession.CodeDeviceRefuses,
		Message: clienttunnel.WebsiteRefusedMessage(name, strings.EqualFold(kernel, "windows"))}
}

func errDeviceOffline() *remotesession.Error {
	return &remotesession.Error{Code: remotesession.CodeDeviceOffline, Message: "The device is not connected."}
}

func errCredentialNotFound() *remotesession.Error {
	return &remotesession.Error{Code: remotesession.CodeCredentialNotFound, Message: "The saved credential doesn't exist anymore, or you can't use it."}
}

func (b *remoteSessionBackend) Dial(ctx context.Context, clientID, kind string, t remotesession.Target) (io.ReadWriteCloser, error) {
	s, err := b.al.dispatcher.OpenStream(ctx, clientID, dispatch.StreamRequest{
		Host: t.Host, Port: t.Port, Scheme: kind, SourceIP: b.remoteIP, SourcePort: b.remotePort,
		Person: b.owner.Username,
	})
	if errors.Is(err, dispatch.ErrDeviceRefuses) {
		name, kernel := clientID, ""
		if c, cerr := b.al.clientService.GetByID(ctx, clientID); cerr == nil && c != nil {
			name, kernel = c.GetName(), c.GetOSKernel()
		}
		return nil, deviceRefusesError(name, kernel, kind)
	}
	if err != nil {
		return nil, streamError(err, kind, t)
	}
	return &remoteSessionStream{ReadWriteCloser: s, kind: kind, target: t}, nil
}

// remoteSessionStream explains the errors that a device stream reports only when it is read.
type remoteSessionStream struct {
	io.ReadWriteCloser
	kind   string
	target remotesession.Target
}

func (s *remoteSessionStream) Read(p []byte) (int, error) {
	n, err := s.ReadWriteCloser.Read(p)
	if err != nil && !errors.Is(err, io.EOF) {
		err = streamError(err, s.kind, s.target)
	}
	return n, err
}

// streamError returns the error the browser is told for one of a device stream; others are returned as they are.
func streamError(err error, kind string, t remotesession.Target) error {
	var refused errors2.APIError
	switch {
	case errors.Is(err, dispatch.ErrClientNotConnected):
		return errDeviceOffline()
	case errors.Is(err, dispatch.ErrTargetNotAllowed):
		return &remotesession.Error{Code: remotesession.CodeTargetNotAllowed,
			Message: "The device doesn't allow connections to " + t.String() + " (tunnel_allowed in its configuration)."}
	case errors.Is(err, dispatch.ErrTargetUnreachable):
		hint := "Check that an SSH server is running there."
		switch kind {
		case remotesession.KindRDP:
			hint = "Check that Remote Desktop is turned on there (Windows Home doesn't have it), or that xrdp is running."
		case remotesession.KindSMB:
			hint = "Check that file sharing is turned on there, and that its firewall allows it."
		}
		return &remotesession.Error{Code: remotesession.CodeTargetUnreachable, Message: "The device can't reach " + t.String() + ". " + hint}
	case errors.Is(err, dispatch.ErrStreamUnsupported):
		return &remotesession.Error{Code: remotesession.CodeServerUpdating, Message: "The server is being updated. Try again in a few minutes."}
	case errors.As(err, &refused) && refused.HTTPStatus < 500:
		return &remotesession.Error{Code: remotesession.CodeBadRequest, Message: refused.Error()}
	}
	return err
}

// CheckCredential compares a credential with what a session signed in with.
func (b *remoteSessionBackend) CheckCredential(ctx context.Context, clientID, kind string, t remotesession.Target, used remotesession.SignIn) error {
	changed := &remotesession.Error{Code: remotesession.CodeCredentialNotFound,
		Message: "The saved credential was changed or deleted, or you can't use it anymore. Connect again."}
	ctx, u, err := b.user(ctx)
	if err != nil {
		return checkFailed(err)
	}
	client, err := b.al.clientService.GetByID(ctx, clientID)
	if err != nil {
		return checkFailed(err)
	}
	list, err := b.al.credentials.List(ctx, clientID, u)
	if err != nil {
		return checkFailed(err)
	}
	i := slices.IndexFunc(list, func(c credentials.Credential) bool { return c.ID == used.CredentialID })
	if i < 0 || client == nil {
		return changed
	}
	c, ok := asUsed(list[i], kind)
	now := signInOf(c, client)
	if !ok || addressOf(c) != t || now.Username != used.Username || now.RequireNLA && !used.RequireNLA ||
		now.ReadOnly && !used.ReadOnly || c.Settings.Share != "" && !strings.EqualFold(c.Settings.Share, used.Share) {
		return changed
	}
	if used.Typed {
		return nil
	}
	_, secret, err := b.al.credentials.Use(ctx, clientID, used.CredentialID, u)
	switch {
	case errors.Is(err, credentials.ErrNotFound):
		return changed
	case err != nil:
		return checkFailed(err)
	case secret.Password != used.Password:
		return changed
	}
	return nil
}

func (b *remoteSessionBackend) KnownHost(ctx context.Context, clientID string, t remotesession.Target) (fingerprint, algorithm string, err error) {
	k, err := b.al.knownHosts.Get(ctx, clientID, t.Host, t.Port)
	if err != nil || k == nil {
		return "", "", err
	}
	return k.Fingerprint, k.Algorithm, nil
}

func (b *remoteSessionBackend) TrustHost(ctx context.Context, clientID string, t remotesession.Target, key remotesession.HostKey, old string) error {
	if old != "" {
		if err := b.requireVault(ctx); err != nil {
			return err
		}
	}
	// what is kept is for everyone: not on an approval of one service or of a recorded terminal (the plan says so
	// before; this holds if it didn't)
	if uctx, u, err := b.user(ctx); err != nil {
		return err
	} else if ok, err := b.al.mayKeepForDevice(uctx, u, clientID); err != nil || !ok {
		return errors.Join(err, &remotesession.Error{Code: remotesession.CodeHostKeyRejected,
			Message: "Your approval doesn't let you trust a host key for the device: ask an administrator to connect to it once first."})
	}
	err := b.al.knownHosts.Put(ctx, clientID, t.Host, t.Port, knownhosts.Key{
		Algorithm: key.Algorithm, Fingerprint: key.Fingerprint, PublicKey: key.Key,
		AddedBy: b.owner.Username, AddedAt: time.Now().UTC().Truncate(time.Second),
	}, old)
	if errors.Is(err, knownhosts.ErrChanged) {
		return remotesession.ErrOtherHostKey
	}
	if err != nil {
		return err
	}
	if old != "" {
		b.audit(auditlog.ApplicationClientRemoteSession, auditlog.ActionUpdate, clientID).
			WithRequest(map[string]any{"host": t.Host, "port": t.Port, "old_host_key": old, "new_host_key": key.Fingerprint}).
			Save()
	}
	return nil
}

// requireVault refuses users without the vault permission; they may have lost it since Prepare.
func (b *remoteSessionBackend) requireVault(ctx context.Context) error {
	ctx, u, err := b.user(ctx)
	if err != nil {
		return err
	}
	ok, err := b.may(ctx, u, users.PermissionVault)
	if err == nil && !ok {
		err = &remotesession.Error{Code: remotesession.CodeBadRequest, Message: `You don't have the "vault" permission.`}
	}
	return err
}

// Save keeps a password that worked: in the credential of the same user and address if there is one that has no key,
// otherwise in a new one. A credential that insists on network level authentication isn't changed to one that doesn't.
func (b *remoteSessionBackend) Save(ctx context.Context, clientID, kind string, t remotesession.Target, used remotesession.SignIn) error {
	if err := b.requireVault(ctx); err != nil {
		return err
	}
	ctx, u, err := b.user(ctx)
	if err != nil {
		return err
	}
	if ok, err := b.al.mayKeepForDevice(ctx, u, clientID); err != nil || !ok {
		return errors.Join(err, errors.New("an approval of one service doesn't let you save a password for the device"))
	}
	list, err := b.al.credentials.List(ctx, clientID, u)
	if err != nil {
		return err
	}
	client, err := b.al.clientService.GetByID(ctx, clientID)
	if err != nil {
		return err
	}
	if client == nil {
		return errDeviceOffline()
	}
	in := credentials.Input{Type: credentialType(kind), Username: used.Username}
	if in.Type != credentials.TypeSSH {
		if domain, username, ok := strings.Cut(used.Username, `\`); ok {
			in.Domain, in.Username = domain, username
		}
	}
	in.Settings.Share = used.Share
	if in.Type == credentials.TypeRDP {
		if !used.RequireNLA && requireNLA("", client, t) {
			in.Settings.Security = credentials.SecurityTLS
		}
	}
	if t.Host != credentials.DeviceHost {
		in.Settings.Host = t.Host
	}
	if t.Port != targetOf(kind, "", 0).Port {
		in.Settings.Port = t.Port
	}
	var id int64
	for _, c := range list {
		if c.Type == in.Type && c.Username == in.Username && strings.EqualFold(c.Domain, in.Domain) && addressOf(c) == t &&
			(c.Settings.Share == "" || strings.EqualFold(c.Settings.Share, in.Settings.Share)) &&
			c.SecretKind != credentials.SecretPrivateKey && signInOf(c, client).RequireNLA == used.RequireNLA {
			if used.Unverified && c.SecretKind == credentials.SecretPassword {
				return &remotesession.Error{Code: remotesession.CodeBadRequest, Message: "This machine doesn't tell Procy whether the " +
					"password was right, so the password saved before was kept. Change it on the device's Meta-data tab."}
			}
			id = c.ID
			in.Domain, in.Label, in.Default, in.RequiredGroup, in.Settings = c.Domain, c.Label, c.Default, c.RequiredGroup, c.Settings
			break
		}
	}
	in.SecretKind, in.Password = credentials.SecretPassword, used.Password
	var saved *credentials.Credential
	action := auditlog.ActionUpdate
	if id != 0 {
		saved, err = b.al.credentials.Update(ctx, clientID, id, in, u)
	} else {
		action = auditlog.ActionCreate
		saved, err = b.al.credentials.Create(ctx, clientID, in, u)
	}
	var refused errors2.APIError
	switch {
	case errors.As(err, &refused) && refused.HTTPStatus < 500:
		return &remotesession.Error{Code: remotesession.CodeBadRequest, Message: refused.Error()}
	case err != nil:
		return err
	}
	b.audit(auditlog.ApplicationClientCredential, action, clientID).WithID(saved.ID).WithRequest(saved).Save()
	return nil
}

// audit returns an entry for something the user did after the request. nil without an audit log, which is fine.
func (b *remoteSessionBackend) audit(application, action, clientID string) *auditlog.Entry {
	e := b.al.auditLog.Entry(application, action).WithContext(tenant.WithID(context.Background(), b.owner.Tenant))
	if e != nil {
		e.Username, e.RemoteIP = b.owner.Username, b.remoteIP
	}
	return e.WithClientID(clientID)
}

// remoteSessionAudit is what the audit log keeps of a terminal: never a secret, or what was typed or shown.
type remoteSessionAudit struct {
	Kind            string `json:"kind"`
	Host            string `json:"host"`
	Port            int    `json:"port"`
	Username        string `json:"username"`
	CredentialID    int64  `json:"credential_id,omitempty"`
	CredentialLabel string `json:"credential_label,omitempty"`
	KeyID           int64  `json:"key_id,omitempty"` // a personal key
	KeyName         string `json:"key_name,omitempty"`
	KeyFingerprint  string `json:"key_fingerprint,omitempty"`
	// an approval of a recorded terminal that the session runs under
	AccessRequestID string `json:"access_request_id,omitempty"`

	// of a drive
	Share     string `json:"share,omitempty"`
	Path      string `json:"path,omitempty"`
	ReadOnly  bool   `json:"read_only,omitempty"`
	Encrypted bool   `json:"encrypted,omitempty"`
	Computer  string `json:"computer,omitempty"`
	MountedAs string `json:"mounted_as,omitempty"`
	App       string `json:"app,omitempty"`
}

func (b *remoteSessionBackend) auditSession(action string, s remotesession.Info) *auditlog.Entry {
	application := auditlog.ApplicationClientRemoteSession
	what := remoteSessionAudit{
		Kind: s.Kind, Host: s.Target.Host, Port: s.Target.Port, Username: s.Username,
		CredentialID: s.CredentialID, CredentialLabel: s.CredentialLabel,
		KeyID: s.KeyID, KeyName: s.KeyName, KeyFingerprint: s.KeyFingerprint, AccessRequestID: s.AccessRequestID,
	}
	if d := s.Drive; d != nil {
		application = auditlog.ApplicationClientDrive
		what.Share, what.Path, what.ReadOnly, what.Encrypted = d.Share, d.Path, d.ReadOnly, d.Encrypted
		what.Computer, what.MountedAs, what.App = d.Computer, d.MountedAs, d.App
	}
	return b.audit(application, action, s.ClientID).WithID(s.SessionID).WithRequest(what)
}

func (b *remoteSessionBackend) Started(s remotesession.Info) {
	b.auditSession(auditlog.ActionStart, s).Save()
	if s.Drive != nil {
		b.al.driveStarted(s, b.owner)
	}
}

func (b *remoteSessionBackend) Ended(s remotesession.Info, reason string) {
	result := map[string]any{"reason": reason, "duration_sec": int(time.Since(s.StartedAt).Seconds())}
	if s.Drive != nil {
		b.al.driveEnded(s.SessionID, b.owner)
		result["bytes_read"], result["bytes_written"] = s.Drive.BytesRead, s.Drive.BytesWritten
	}
	b.auditSession(auditlog.ActionEnd, s).WithResponse(result).Save()
}
