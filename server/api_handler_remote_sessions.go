package chserver

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strconv"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/pohcee/procy-server/server/api"
	errors2 "github.com/pohcee/procy-server/server/api/errors"
	"github.com/pohcee/procy-server/server/api/users"
	"github.com/pohcee/procy-server/server/auditlog"
	"github.com/pohcee/procy-server/server/bearer"
	"github.com/pohcee/procy-server/server/credentials"
	"github.com/pohcee/procy-server/server/dispatch"
	"github.com/pohcee/procy-server/server/knownhosts"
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
	al.remoteSessions = remotesession.New(remotesession.Options{
		IdleAfter:    al.config.Server.RemoteSessionIdleTimeout,
		NoInputAfter: al.config.Server.RemoteSessionInputTimeout,
		Log:          al.Logger,
	})
	context.AfterFunc(ctx, al.remoteSessions.Close)
}

// CloseRemoteSessions ends the browser terminals. It must run while the audit log, the storage and the connections to
// the clients are still open.
func (al *APIListener) CloseRemoteSessions() {
	if al.remoteSessions != nil {
		al.remoteSessions.Close()
	}
}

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
	if token := req.URL.Query().Get(WebSocketAccessTokenQueryParam); token != "" { // goes first (wsAuth)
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
	token := req.URL.Query().Get(WebSocketAccessTokenQueryParam)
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

// access returns the user if they may open terminals on the client.
func (b *remoteSessionBackend) access(ctx context.Context, clientID string) (context.Context, *users.User, error) {
	ctx, u, err := b.user(ctx)
	if err != nil {
		return ctx, nil, refusal(err)
	}
	if err := b.al.checkAnyPermission(ctx, u, []string{users.PermissionTunnels}); err != nil {
		return ctx, nil, refusal(err)
	}
	groups, err := b.al.clientGroupProvider.GetAll(ctx)
	if err != nil {
		return ctx, nil, checkFailed(err)
	}
	return ctx, u, refusal(b.al.clientService.CheckClientAccess(ctx, clientID, u, groups))
}

func (b *remoteSessionBackend) Authorize(ctx context.Context, clientID string) error {
	if err := b.recheck(ctx); err != nil {
		return err
	}
	_, _, err := b.access(ctx, clientID)
	return err
}

func (b *remoteSessionBackend) Prepare(ctx context.Context, o remotesession.Open) (*remotesession.Plan, error) {
	ctx, u, err := b.access(ctx, o.ClientID)
	if err != nil {
		if errors.Is(err, remotesession.ErrCheckFailed) {
			return nil, err
		}
		return nil, &remotesession.Error{Code: remotesession.CodeBadRequest, Message: "There is no such device, or you don't have access to it."}
	}
	if err := b.al.checkUnrestrictedTunnels(ctx, u); err != nil {
		return nil, err
	}
	client, err := b.al.clientService.GetActiveByID(ctx, o.ClientID)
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
	mayVault, err := b.may(ctx, u, users.PermissionVault)
	if err != nil {
		return nil, err
	}
	p := &remotesession.Plan{CanSave: mayVault, CanAcceptHostKey: mayVault}
	switch {
	case o.CredentialID != 0 && o.KeyID != 0:
		return nil, &remotesession.Error{Code: remotesession.CodeBadRequest, Message: "Choose either a saved credential or an SSH key."}
	case o.KeyID != 0:
		err = b.planKey(ctx, p, o, u)
	case o.CredentialID != 0:
		err = b.planCredential(ctx, p, o, u)
	case o.Username != "" || o.Password != "":
		if o.Username == "" {
			return nil, &remotesession.Error{Code: remotesession.CodeBadRequest, Message: "The username is missing."}
		}
		p.Explicit = true
		p.Target = targetOf(o.Host, o.Port)
		p.SignIns = []remotesession.SignIn{{Username: o.Username, Password: o.Password}}
	default:
		err = b.planSaved(ctx, p, o, u, mayVault)
	}
	if err != nil {
		return nil, err
	}
	return p, nil
}

// targetOf returns the address a terminal connects to, written as credentials.Credential.Address writes it.
func targetOf(host string, port int) remotesession.Target {
	return addressOf(credentials.Credential{Type: credentials.TypeSSH, Settings: credentials.Settings{Host: host, Port: port}})
}

func addressOf(c credentials.Credential) remotesession.Target {
	host, port := c.Address()
	return remotesession.Target{Host: host, Port: port}
}

// planCredential signs in with one saved credential, at its own address only.
func (b *remoteSessionBackend) planCredential(ctx context.Context, p *remotesession.Plan, o remotesession.Open, u *users.User) error {
	list, err := b.al.credentials.List(ctx, o.ClientID, u)
	if err != nil {
		return err
	}
	for _, c := range list {
		if c.ID != o.CredentialID || c.Type != credentials.TypeSSH {
			continue
		}
		p.Target = addressOf(c)
		wanted := p.Target
		if o.Host != "" {
			wanted.Host = targetOf(o.Host, 0).Host
		}
		if o.Port != 0 {
			wanted.Port = o.Port
		}
		if wanted != p.Target {
			return &remotesession.Error{Code: remotesession.CodeCredentialWrongAddress,
				Message: "This credential is saved for " + p.Target.String() + ", and is never sent to another address."}
		}
		p.Explicit = true
		return b.addCredential(ctx, p, c, u)
	}
	return errCredentialNotFound()
}

// savedFor returns the address that o connects to, that of the first SSH credential in list if it names none, and the
// SSH credentials saved for it.
func savedFor(list []credentials.Credential, o remotesession.Open) (target remotesession.Target, saved []credentials.Credential) {
	target = targetOf(o.Host, o.Port)
	chosen := o.Host != "" || o.Port != 0
	for _, c := range list {
		if c.Type != credentials.TypeSSH {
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
func (b *remoteSessionBackend) planSaved(ctx context.Context, p *remotesession.Plan, o remotesession.Open, u *users.User, mayVault bool) error {
	list, err := b.al.credentials.List(ctx, o.ClientID, u) // the default first
	if err != nil {
		return err
	}
	var saved []credentials.Credential
	p.Target, saved = savedFor(list, o)
	if err := b.planDevice(ctx, p, o, saved, u, mayVault); err != nil {
		return err
	}
	return b.addOwnKeys(ctx, p, o.ClientID, saved, u)
}

// planDevice adds the sign-ins saved for the device.
func (b *remoteSessionBackend) planDevice(ctx context.Context, p *remotesession.Plan, o remotesession.Open, saved []credentials.Credential, u *users.User, mayVault bool) error {
	for _, c := range saved[:min(len(saved), maxSavedSignIns)] {
		if err := b.addCredential(ctx, p, c, u); err != nil && !errors.Is(err, credentials.ErrNotFound) {
			return err
		}
	}
	if len(p.SignIns) > 0 || p.Target != targetOf("", 0) {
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
func (b *remoteSessionBackend) addCredential(ctx context.Context, p *remotesession.Plan, c credentials.Credential, u *users.User) error {
	used, secret, err := b.al.credentials.Use(ctx, c.ClientID, c.ID, u)
	switch {
	case err == nil:
		if addressOf(*used) != p.Target { // changed since it was listed
			return errCredentialNotFound()
		}
		p.SignIns = append(p.SignIns, remotesession.SignIn{
			CredentialID: used.ID, Label: used.Label, Username: used.Username, Password: secret.Password,
			PrivateKey: secret.PrivateKey, Passphrase: secret.Passphrase, FirstCommand: used.Settings.FirstCommand,
		})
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
	p.SignIns = append(p.SignIns, remotesession.SignIn{Username: c.Username})
	return nil
}

func errDeviceOffline() *remotesession.Error {
	return &remotesession.Error{Code: remotesession.CodeDeviceOffline, Message: "The device is not connected."}
}

func errCredentialNotFound() *remotesession.Error {
	return &remotesession.Error{Code: remotesession.CodeCredentialNotFound, Message: "The saved credential doesn't exist anymore, or you can't use it."}
}

func (b *remoteSessionBackend) Dial(ctx context.Context, clientID string, t remotesession.Target) (io.ReadWriteCloser, error) {
	s, err := b.al.dispatcher.OpenStream(ctx, clientID, dispatch.StreamRequest{
		Host: t.Host, Port: t.Port, Scheme: "ssh", SourceIP: b.remoteIP, SourcePort: b.remotePort,
	})
	if err != nil {
		return nil, streamError(err, t)
	}
	return &remoteSessionStream{ReadWriteCloser: s, target: t}, nil
}

// remoteSessionStream explains the errors that a device stream reports only when it is read.
type remoteSessionStream struct {
	io.ReadWriteCloser
	target remotesession.Target
}

func (s *remoteSessionStream) Read(p []byte) (int, error) {
	n, err := s.ReadWriteCloser.Read(p)
	if err != nil && !errors.Is(err, io.EOF) {
		err = streamError(err, s.target)
	}
	return n, err
}

// streamError returns the error the browser is told for one of a device stream; others are returned as they are.
func streamError(err error, t remotesession.Target) error {
	var refused errors2.APIError
	switch {
	case errors.Is(err, dispatch.ErrClientNotConnected):
		return errDeviceOffline()
	case errors.Is(err, dispatch.ErrTargetNotAllowed):
		return &remotesession.Error{Code: remotesession.CodeTargetNotAllowed,
			Message: "The device doesn't allow connections to " + t.String() + " (tunnel_allowed in its configuration)."}
	case errors.Is(err, dispatch.ErrTargetUnreachable):
		return &remotesession.Error{Code: remotesession.CodeTargetUnreachable,
			Message: "The device can't reach " + t.String() + ". Check that an SSH server is running there."}
	case errors.Is(err, dispatch.ErrStreamUnsupported):
		return &remotesession.Error{Code: remotesession.CodeServerUpdating, Message: "The server is being updated. Try again in a few minutes."}
	case errors.As(err, &refused) && refused.HTTPStatus < 500:
		return &remotesession.Error{Code: remotesession.CodeBadRequest, Message: refused.Error()}
	}
	return err
}

func (b *remoteSessionBackend) KnownHost(ctx context.Context, clientID string, t remotesession.Target) (fingerprint, algorithm string, err error) {
	k, err := b.al.knownHosts.Get(ctx, clientID, t.Host, t.Port)
	if err != nil || k == nil {
		return "", "", err
	}
	return k.Fingerprint, k.Algorithm, nil
}

func (b *remoteSessionBackend) TrustHost(ctx context.Context, clientID string, t remotesession.Target, key ssh.PublicKey, old string) error {
	if old != "" {
		if err := b.requireVault(ctx); err != nil {
			return err
		}
	}
	fingerprint := ssh.FingerprintSHA256(key)
	err := b.al.knownHosts.Put(ctx, clientID, t.Host, t.Port, knownhosts.Key{
		Algorithm: key.Type(), Fingerprint: fingerprint, PublicKey: key.Marshal(),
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
			WithRequest(map[string]any{"host": t.Host, "port": t.Port, "old_host_key": old, "new_host_key": fingerprint}).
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
// otherwise in a new one.
func (b *remoteSessionBackend) Save(ctx context.Context, clientID string, t remotesession.Target, username, password string) error {
	if err := b.requireVault(ctx); err != nil {
		return err
	}
	ctx, u, err := b.user(ctx)
	if err != nil {
		return err
	}
	list, err := b.al.credentials.List(ctx, clientID, u)
	if err != nil {
		return err
	}
	in := credentials.Input{Type: credentials.TypeSSH, Username: username}
	if t.Host != credentials.DeviceHost {
		in.Settings.Host = t.Host
	}
	if t.Port != targetOf("", 0).Port {
		in.Settings.Port = t.Port
	}
	var id int64
	for _, c := range list {
		if c.Type == credentials.TypeSSH && c.Username == username && addressOf(c) == t && c.SecretKind != credentials.SecretPrivateKey {
			id = c.ID
			in.Domain, in.Label, in.Default, in.RequiredGroup, in.Settings = c.Domain, c.Label, c.Default, c.RequiredGroup, c.Settings
			break
		}
	}
	in.SecretKind, in.Password = credentials.SecretPassword, password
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
}

func (b *remoteSessionBackend) auditSession(action string, s remotesession.Info) *auditlog.Entry {
	return b.audit(auditlog.ApplicationClientRemoteSession, action, s.ClientID).WithID(s.SessionID).WithRequest(remoteSessionAudit{
		Kind: s.Kind, Host: s.Target.Host, Port: s.Target.Port, Username: s.Username,
		CredentialID: s.CredentialID, CredentialLabel: s.CredentialLabel,
		KeyID: s.KeyID, KeyName: s.KeyName, KeyFingerprint: s.KeyFingerprint,
	})
}

func (b *remoteSessionBackend) Started(s remotesession.Info) {
	b.auditSession(auditlog.ActionStart, s).Save()
}

func (b *remoteSessionBackend) Ended(s remotesession.Info, reason string) {
	b.auditSession(auditlog.ActionEnd, s).WithResponse(map[string]any{
		"reason": reason, "duration_sec": int(time.Since(s.StartedAt).Seconds()),
	}).Save()
}
