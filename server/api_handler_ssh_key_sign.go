package chserver

import (
	"errors"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/pohcee/procy-server/server/api"
	errors2 "github.com/pohcee/procy-server/server/api/errors"
	"github.com/pohcee/procy-server/server/auditlog"
	"github.com/pohcee/procy-server/server/clients"
	"github.com/pohcee/procy-server/server/sshkeys"
	"github.com/pohcee/procy-server/share/tenant"
)

// The procy command line runs the OpenSSH client end to end through a connection, with an ssh-agent of its own whose
// signatures the server makes with a stored key (POST /me/ssh-keys/{id}/sign): the private key never leaves the server.
// A stolen login session must not make that a way to use the key elsewhere, so only a key that its owner allowed for the
// command line signs, only a request of an SSH client to sign in with it, only for a device that the session may
// connect to now (as procy connect), and only so often.

// Signatures per user and key in signWindow, on each node: a sign-in takes one or two.
const (
	signsPerWindow = 20
	signWindow     = time.Minute
)

// The target of the connection that a signature is for if the request doesn't say: that of procy ssh.
const (
	defaultSignHost = "127.0.0.1"
	defaultSignPort = 22
)

// codeKeyNotForCLI refuses a key that its owner hasn't allowed for the command line.
const codeKeyNotForCLI = "ssh_key_not_for_cli"

type signSSHKeyRequest struct {
	// ClientID is the device whose SSH server the signature signs in to.
	ClientID string `json:"client_id"`
	// Host and Port are the address that the connection to the device goes to, 127.0.0.1:22 if not given, as for
	// procy connect: an approved access request may be for that service only.
	Host string `json:"host"`
	Port int    `json:"port"`
	// Data is what the SSH client asks to sign (sshkeys.ParseUserAuthRequest); base64 in JSON.
	Data []byte `json:"data"`
	// Flags are ssh-agent's sign flags.
	Flags uint32 `json:"flags"`
	// Passphrase unlocks a key that has one. It is neither logged nor kept.
	Passphrase string `json:"passphrase"`
}

// signedSSH is the signature: the fields of ssh.Signature, the blobs in base64.
type signedSSH struct {
	Format string `json:"format"`
	Blob   []byte `json:"blob"`
	Rest   []byte `json:"rest,omitempty"`
}

func (al *APIListener) handleSignWithMySSHKey(w http.ResponseWriter, req *http.Request) {
	ctx := req.Context()
	u, session, id, err := al.sshKeyOwner(req)
	if err != nil {
		al.jsonError(w, err)
		return
	}
	var in signSSHKeyRequest
	if err := parseRequestBody(req.Body, &in); err != nil {
		al.jsonError(w, err)
		return
	}
	in.Host = strings.TrimSpace(in.Host)
	if in.Host == "" {
		in.Host = defaultSignHost
	}
	if in.Port == 0 {
		in.Port = defaultSignPort
	}
	switch {
	case in.ClientID == "":
		al.jsonError(w, errors2.APIError{HTTPStatus: http.StatusBadRequest, Message: "client_id is required"})
		return
	case in.Port < 1 || in.Port > 65535:
		al.jsonError(w, errors2.APIError{HTTPStatus: http.StatusBadRequest, Message: "port must be between 1 and 65535"})
		return
	case len(in.Data) == 0:
		al.jsonError(w, errors2.APIError{HTTPStatus: http.StatusBadRequest, Message: "data is required"})
		return
	}
	k, err := al.sshKeys.Get(ctx, u.Username, id)
	if err != nil {
		al.jsonError(w, err)
		return
	}
	if !k.CLI {
		al.jsonError(w, errors2.APIError{HTTPStatus: http.StatusForbidden, ErrCode: codeKeyNotForCLI,
			Message: "this SSH key isn't for the procy command line: turn on “Use with procy ssh” for the key in your SSH keys on procy.sh"})
		return
	}
	public, _, _, _, err := ssh.ParseAuthorizedKey([]byte(k.PublicKey))
	if err != nil {
		al.Errorf("SSH key %d of %q can't be read: %v", k.ID, u.Username, err)
		al.jsonError(w, errors.New("the SSH key can't be read"))
		return
	}
	asked, err := sshkeys.ParseUserAuthRequest(in.Data, public, in.Flags)
	if err != nil {
		al.jsonError(w, err)
		return
	}
	// what procy connect checks for a connection to that address
	use := clients.Use{Kind: clients.UseService, Host: in.Host, Port: in.Port}
	if _, _, err := al.connectChecks(ctx, u.Username, in.ClientID, use); err != nil {
		al.connectError(w, err)
		return
	}
	if k.HasPassphrase && in.Passphrase == "" {
		al.jsonError(w, sshkeys.ErrSignPassphraseNeeded)
		return
	}
	tid, err := tenant.FromContext(ctx)
	if err != nil {
		al.jsonError(w, err)
		return
	}
	if wait := al.sshKeySigns.take(signKey{tenant: tid, username: u.Username, id: k.ID}, time.Now()); wait > 0 {
		w.Header().Set("Retry-After", strconv.Itoa(int(wait.Seconds())+1))
		al.jsonError(w, errors2.APIError{HTTPStatus: http.StatusTooManyRequests, ErrCode: "too_many_signatures",
			Message: "this SSH key signed too often in the last minute: try again later"})
		return
	}
	// the check that counts, as for a browser terminal
	if err := al.sshKeys.Use(ctx, u, k.ID, keySession(session)); err != nil {
		al.jsonError(w, err)
		return
	}
	private, err := al.sshKeys.PrivateKey(ctx, u.Username, k.ID)
	if err != nil {
		al.jsonError(w, err)
		return
	}
	sig, err := sshkeys.SignUserAuth(private, k.HasPassphrase, in.Passphrase, public, asked, in.Data)
	if err != nil {
		var refused errors2.APIError
		if !errors.As(err, &refused) {
			al.Errorf("SSH key %d of %q can't sign: %v", k.ID, u.Username, err)
			err = errors.New("the SSH key can't be read: delete it and add it again")
		}
		al.jsonError(w, err)
		return
	}
	al.auditLog.Entry(auditlog.ApplicationUserSSHKey, auditlog.ActionUse).
		WithHTTPRequest(req).
		WithContext(ctx).
		WithID(k.ID).
		WithClientID(in.ClientID).
		WithRequest(sshKeyAudit{User: u.Username, Name: k.Name, Fingerprint: k.Fingerprint,
			Host: in.Host, Port: in.Port, Username: asked.User, Via: sshKeyViaCLI, HostKey: hostKeyOf(asked)}).
		Save()
	al.writeJSONResponse(w, http.StatusOK, api.NewSuccessPayload(signedSSH{Format: sig.Format, Blob: sig.Blob, Rest: sig.Rest}))
}

// sshKeyViaCLI is sshKeyAudit.Via of a signature for the procy command line.
const sshKeyViaCLI = "cli"

func hostKeyOf(r *sshkeys.UserAuthRequest) string {
	if r.HostKey == nil {
		return ""
	}
	return ssh.FingerprintSHA256(r.HostKey)
}

type signKey struct {
	tenant   tenant.ID
	username string
	id       int64
}

// signLimiter counts the signatures of each key in a sliding window. Each node counts its own: behind a load balancer
// a key may sign that often on each.
type signLimiter struct {
	mu    sync.Mutex
	times map[signKey][]time.Time
}

// take counts a signature at now if the key may make one, and otherwise returns how long until it may.
func (l *signLimiter) take(k signKey, now time.Time) time.Duration {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.times == nil {
		l.times = map[signKey][]time.Time{}
	}
	from := now.Add(-signWindow)
	for other, times := range l.times { // few keys sign at a time
		if !times[len(times)-1].After(from) {
			delete(l.times, other)
		}
	}
	times := l.times[k]
	for len(times) > 0 && !times[0].After(from) {
		times = times[1:]
	}
	if len(times) >= signsPerWindow {
		l.times[k] = times
		return times[0].Sub(from)
	}
	l.times[k] = append(times, now)
	return 0
}
