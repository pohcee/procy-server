package remotesession

import (
	"context"
	"errors"
	"net"
	"slices"
	"strconv"
	"strings"
	"time"

	"golang.org/x/crypto/ssh"
)

const (
	maxAttempts    = 3
	personTimeout  = 5 * time.Minute
	prepareTimeout = 30 * time.Second
	storeTimeout   = 15 * time.Second
	terminalType   = "xterm-256color"
)

var errNobodyAnswered = &Error{CodeSignInFailed, "Nobody answered for five minutes."}

// flow takes a websocket from its open frame to a shell.
type flow struct {
	m      *Manager
	k      *socket
	b      Backend
	open   Open
	plan   *Plan
	target Target

	algorithm string // of the remembered host key
	accepted  string // fingerprint of a changed key that the person has accepted
	replaces  string // fingerprint of the key that it was compared with

	attempts int
	refused  []string // usernames of saved sign-ins that weren't accepted
	notice   string
	said     string // by the server that refused the last attempt
	retry    bool   // the next attempt repeats one with refused answers

	automatic  bool                 // signed in with a sign-in that nobody chose
	unlocked   map[int64]ssh.Signer // personal keys that were used, until the person is signed in
	canSkip    bool                 // the person may go on without the key that is tried now
	keyTrouble []string             // sentences about keys that didn't work
}

func (t Target) String() string { return net.JoinHostPort(t.Host, strconv.Itoa(t.Port)) }

// run returns a session with a shell, which isn't attached or running yet.
func (f *flow) run() (*session, error) {
	ctx, cancel := context.WithTimeout(f.k.ctx, prepareTimeout)
	defer cancel()
	f.unlocked = map[int64]ssh.Signer{}
	defer clear(f.unlocked)
	typed := SignIn{Username: f.open.Username, Password: f.open.Password}
	plan, err := f.b.Prepare(ctx, f.open)
	f.open.Password = ""
	if err != nil {
		return nil, err
	}
	if plan == nil {
		return nil, errors.New("there is no plan")
	}
	f.plan = plan
	f.target = plan.Target
	if f.target.Host == "" {
		f.target.Host = "127.0.0.1"
	}
	if f.target.Port == 0 {
		f.target.Port = 22
	}
	if _, f.algorithm, err = f.b.KnownHost(ctx, f.open.ClientID, f.target); err != nil {
		return nil, err
	}

	s, used, err := f.signIn()
	if err != nil {
		return nil, err
	}
	if f.open.Save && used.CredentialID == 0 && typed.Password != "" &&
		used.Username == typed.Username && used.Password == typed.Password {
		f.save(used)
	}
	if used.Key != nil || used.CredentialID == 0 && !f.automatic {
		f.remember(used.Username, true)
	}
	if f.notice == "" && f.automatic {
		f.notice = f.troubleNotice(used)
	}
	return s, nil
}

func (f *flow) savedRefused() string {
	return "The saved sign-in for " + strings.Join(f.refused, " and ") + " was not accepted."
}

// troubleNotice says which saved sign-ins didn't work before the one that did.
func (f *flow) troubleNotice(used SignIn) string {
	told := slices.Clone(f.keyTrouble)
	if len(f.refused) > 0 {
		told = append(told, f.savedRefused())
	}
	if len(told) == 0 {
		return ""
	}
	with := ""
	switch {
	case used.Key != nil:
		with = " with your key “" + used.Key.Name + "”"
	case len(f.keyTrouble) > 0:
		with = " with the device credential"
	}
	return strings.Join(told, " ") + " Signed in as " + used.Username + with + "."
}

func (f *flow) save(used SignIn) {
	if !f.plan.CanSave || used.Password == "" {
		return
	}
	ctx, cancel := context.WithTimeout(f.k.ctx, storeTimeout)
	defer cancel()
	err := f.b.Save(ctx, f.open.ClientID, f.target, used.Username, used.Password)
	if err == nil {
		return
	}
	f.notice = "The sign-in could not be saved."
	var known *Error
	if errors.As(err, &known) {
		f.notice += " " + known.Message
	} else {
		f.m.log.Errorf("saving a credential: %v", err)
	}
}

// signIn tries the saved or chosen sign-ins, then asks.
func (f *flow) signIn() (*session, SignIn, error) {
	queue := f.plan.SignIns
	f.plan.SignIns = nil
	if f.plan.Explicit && len(queue) > 1 {
		queue = queue[:1]
	}
	form := SignIn{Username: f.plan.AskUsername}
	reason := f.plan.AskReason
	if reason == "" {
		reason = AskNoneSaved
	}

	for len(queue) > 0 {
		next := queue[0]
		queue[0] = SignIn{}
		queue = queue[1:]
		if next.Password == "" && len(next.PrivateKey) == 0 && (next.Key == nil || next.Username == "") {
			if next.Key != nil {
				// Nobody knows whom this key signs in as. Another one may.
				if form.Key == nil {
					form = next
				}
				continue
			}
			// Only a username is saved. It isn't skipped for another account.
			form = next
			break
		}
		f.canSkip = !f.plan.Explicit
		s, answered, err := f.try(next)
		if errors.Is(err, errRefused) && answered && f.attempts < maxAttempts {
			// A mistyped one-time code doesn't mean that the saved password is wrong.
			f.retry = true
			s, _, err = f.try(next)
		}
		var skip *keySkipped
		if errors.As(err, &skip) {
			f.tell(skip.why)
			if skip.byPerson { // who wants none of the other keys either
				queue = slices.DeleteFunc(queue, func(si SignIn) bool { return si.Key != nil })
			}
			if form.Username == "" {
				form.Username = next.Username
			}
			continue
		}
		if !errors.Is(err, errRefused) {
			f.automatic = err == nil && !f.plan.Explicit
			return s, next, err
		}
		reason = AskRefused
		if next.Key != nil {
			f.keyRefused(next)
		}
		if form.Username == "" {
			form.Username = next.Username
		}
		if next.Key == nil && !slices.Contains(f.refused, next.Username) {
			f.refused = append(f.refused, next.Username)
		}
		if f.attempts >= maxAttempts {
			return nil, SignIn{}, f.signInFailed(next.Username)
		}
	}
	f.canSkip = false
	if len(f.keyTrouble) > 0 && len(f.refused) > 0 {
		f.tell(f.savedRefused())
	}
	return f.askForSignIn(form, reason)
}

func (f *flow) keyRefused(si SignIn) {
	f.tell("Your key wasn't accepted for " + si.Username + ".")
	f.remember(si.Username, false)
}

// askForSignIn shows the sign-in form until a sign-in works or there were too many attempts. form
// holds the suggested username, and the credential it is from, if any.
func (f *flow) askForSignIn(form SignIn, reason string) (*session, SignIn, error) {
	var wrong SignIn // the last one that was refused
	for {
		question := authRequiredFrame{
			Type: "auth_required", Username: form.Username, CanSave: f.plan.CanSave, Reason: reason, Said: f.said,
			Notice: strings.Join(f.keyTrouble, " "),
		}
		if form.Key != nil {
			question.KeyID = form.Key.ID
		}
		reply, err := f.k.ask(question, "auth", nil)
		if err != nil {
			return nil, SignIn{}, err
		}
		f.keyTrouble = nil
		typed := SignIn{Username: reply.Username, Password: reply.Password}
		if reply.KeyID != 0 {
			typed.Password = ""
			if typed.Key, err = f.key(reply.KeyID); err != nil {
				return nil, SignIn{}, err
			}
			if typed.Username == "" {
				typed.Username = typed.Key.Login
			}
		}
		if typed.Username == "" {
			typed.Username = form.Username
		}
		if typed.Username == "" {
			return nil, SignIn{}, &Error{CodeBadRequest, "The username is missing."}
		}
		if typed.Username == form.Username {
			typed.FirstCommand = form.FirstCommand
			if typed.Key == nil {
				typed.CredentialID, typed.Label = form.CredentialID, form.Label
			}
		}
		if typed.Key == nil && typed.Username == wrong.Username && typed.Password == wrong.Password {
			// It is still wrong. This may be the second half of a double click, too.
			reason = AskRefused
			continue
		}
		s, answered, err := f.try(typed)
		var skip *keySkipped
		if errors.As(err, &skip) {
			f.tell(skip.why)
		} else if !errors.Is(err, errRefused) {
			if err == nil && reply.Save {
				f.save(typed)
			}
			return s, typed, err
		}
		switch {
		case f.attempts >= maxAttempts && skip != nil:
			return nil, SignIn{}, &Error{CodeSignInFailed, skip.why}
		case f.attempts >= maxAttempts:
			return nil, SignIn{}, f.signInFailed(typed.Username)
		case typed.Key != nil:
			if skip == nil {
				reason = AskRefused
				f.keyRefused(typed)
			}
			form.Key = nil
			continue
		}
		reason = AskRefused
		wrong = typed
		if answered { // perhaps it was only the one-time code
			wrong = SignIn{}
		}
		if typed.Username != form.Username {
			form = SignIn{Username: typed.Username}
		}
	}
}

func (f *flow) signInFailed(username string) *Error {
	return &Error{CodeSignInFailed, saying("The SSH server at "+f.target.String()+" did not accept the sign-in for "+
		username+".", f.said)}
}

// key returns a personal key that the person has chosen.
func (f *flow) key(id int64) (*Key, error) {
	ctx, cancel := context.WithTimeout(f.k.ctx, storeTimeout)
	defer cancel()
	return f.b.Key(ctx, id)
}

// try makes one attempt. If the host key has changed and a person accepts the new one, it connects
// once more; nothing secret was sent before that, so it is still the same attempt. answered is true
// if a person answered questions of the server.
func (f *flow) try(si SignIn) (s *session, answered bool, err error) {
	f.attempts++
	s, answered, err = f.connectOnce(si)
	var changed *hostKeyChanged
	if !errors.As(err, &changed) {
		return s, answered, err
	}
	question := hostKeyChangedFrame{
		Type: "host_key_changed", OldFingerprint: changed.old, NewFingerprint: changed.new, CanAccept: f.plan.CanAcceptHostKey,
	}
	if !f.plan.CanAcceptHostKey {
		f.k.send(question)
		return nil, false, &Error{CodeHostKeyRejected, "The host key of " + f.target.String() +
			" has changed, and you don't have the permission to accept a new one."}
	}
	reply, err := f.k.ask(question, "accept_host_key", nil)
	switch {
	case errors.Is(err, errNobodyAnswered):
		return nil, false, &Error{CodeHostKeyRejected, "Nobody accepted the changed host key within five minutes."}
	case err != nil:
		return nil, false, err
	case reply.Fingerprint != changed.new:
		return nil, false, &Error{CodeHostKeyRejected, "The accepted fingerprint is not that of the server's new host key."}
	}
	f.accepted, f.replaces, f.algorithm = changed.new, changed.old, changed.algorithm
	s, answered, err = f.connectOnce(si)
	if errors.As(err, &changed) {
		err = &Error{CodeHostKeyRejected, "Somebody else accepted another host key in the meantime. Connect again to compare them."}
	}
	return s, answered, err
}

// ErrOtherHostKey is returned by Backend.TrustHost.
var ErrOtherHostKey = errors.New("another host key is remembered by now")

// checkHostKey decides whether to go on with a server. It runs before anything secret is sent. What is
// remembered is read again each time: a person may have taken minutes to answer, and somebody else may
// have connected meanwhile.
func (f *flow) checkHostKey(ctx context.Context, key ssh.PublicKey) error {
	fingerprint := ssh.FingerprintSHA256(key)
	if f.accepted != "" && fingerprint != f.accepted {
		return &Error{CodeHostKeyRejected, "The server's host key changed again: it is not the one you accepted."}
	}
	ctx, cancel := context.WithTimeout(ctx, storeTimeout)
	defer cancel()
	for range 3 {
		known, _, err := f.b.KnownHost(ctx, f.open.ClientID, f.target)
		switch {
		case err != nil:
			return err
		case fingerprint == known:
			return nil
		case known != "" && (f.accepted == "" || known != f.replaces):
			// Also if a key was accepted: it was to replace another one than this.
			return &hostKeyChanged{algorithm: key.Type(), old: known, new: fingerprint}
		}
		if err = f.b.TrustHost(ctx, f.open.ClientID, f.target, key, known); !errors.Is(err, ErrOtherHostKey) {
			return err
		}
	}
	return ErrOtherHostKey
}

// connectOnce is connect, again if the server hung up while the person typed the passphrase of their key.
func (f *flow) connectOnce(si SignIn) (s *session, answered bool, err error) {
	if s, answered, err = f.connect(si); errors.Is(err, errReconnect) {
		s, answered, err = f.connect(si)
	}
	return s, answered, err
}

// connect signs in once and opens a shell.
func (f *flow) connect(si SignIn) (s *session, answered bool, err error) {
	var signer ssh.Signer
	if len(si.PrivateKey) > 0 {
		if signer, err = parseKey(si.PrivateKey, si.Passphrase); err != nil {
			f.m.log.Errorf("credential %d: its private key can't be used", si.CredentialID)
			return nil, false, errRefused
		}
	}

	// The connection outlives the websocket, but not while signing in.
	ctx, cancel := context.WithCancel(f.m.ctxFor(f.b))
	unlink := context.AfterFunc(f.k.ctx, cancel)
	defer func() {
		if s == nil {
			unlink()
			cancel()
		}
	}()
	a := &attempt{
		flow: f, target: f.target.String(), ctx: ctx, dog: newWatchdog(handshakeTimeout, cancel),
		user: si.Username, password: si.Password, signer: signer, retry: f.retry,
	}
	f.retry = false
	if si.Key != nil {
		a.signer = &keySigner{a: a, key: si.Key}
	}
	defer a.dog.stop()
	defer a.forgetSecrets()

	f.k.send(statusFrame{Type: "status", Stage: stageConnecting})
	stream, err := f.b.Dial(ctx, f.open.ClientID, f.target)
	if err != nil {
		var known *Error
		switch {
		case f.k.ctx.Err() != nil:
			return nil, false, f.k.ctx.Err()
		case !a.dog.stop():
			return nil, false, &Error{CodeTargetUnreachable, "The device did not reach " + a.target + " in time."}
		case errors.As(err, &known):
			return nil, false, known
		}
		f.m.log.Errorf("client %q: connecting to %s: %v", f.open.ClientID, a.target, err)
		return nil, false, &Error{CodeTargetUnreachable, "The device could not connect to " + a.target + "."}
	}
	a.conn = newStreamConn(stream)
	context.AfterFunc(ctx, func() { _ = a.conn.Close() })

	conn, channels, requests, err := ssh.NewClientConn(a.conn, a.target, &ssh.ClientConfig{
		Config:            ssh.Config{KeyExchanges: keyExchanges()},
		User:              si.Username,
		ClientVersion:     clientVersion,
		HostKeyCallback:   a.checkHostKey,
		HostKeyAlgorithms: hostKeyAlgorithms(f.algorithm),
		AuthCallback:      a.nextMethod,
		BannerCallback:    a.note,
	})
	f.said = a.notes()
	if err != nil {
		return nil, a.prompted, a.failure(err)
	}
	key, _ := a.hostKeyResult()
	f.algorithm, f.accepted = key.Type(), ""

	s, err = f.shell(ssh.NewClient(conn, channels, requests), si)
	inTime := a.dog.stop()
	switch {
	case !inTime:
		s, err = nil, &Error{CodeTargetUnreachable, "The SSH server at " + a.target + " did not answer in time."}
	case err != nil:
		f.m.log.Infof("client %q: opening a shell at %s: %v", f.open.ClientID, a.target, err)
		s, err = nil, &Error{CodeSignInFailed, "Signed in as " + si.Username + ", but the SSH server at " + a.target +
			" did not open a terminal."}
	case !unlink():
		s, err = nil, context.Canceled
	default:
		s.conn, s.ctx, s.cancel = a.conn, ctx, cancel
	}
	return s, a.prompted, err
}

// shell starts a login shell in a terminal. Its output is kept from the start.
func (f *flow) shell(client *ssh.Client, si SignIn) (*session, error) {
	shell, err := client.NewSession()
	if err != nil {
		return nil, err
	}
	at := f.k.getSize()
	err = shell.RequestPty(terminalType, at.rows, at.cols, ssh.TerminalModes{
		ssh.ECHO: 1, ssh.IUTF8: 1, ssh.TTY_OP_ISPEED: 38400, ssh.TTY_OP_OSPEED: 38400,
	})
	if err != nil {
		return nil, err
	}
	info := Info{
		SessionID: randomText(sessionIDBytes), ClientID: f.open.ClientID, Kind: KindSSH, Target: f.target,
		Username: si.Username, CredentialID: si.CredentialID, CredentialLabel: si.Label, StartedAt: time.Now(),
	}
	if si.Key != nil {
		info.KeyID, info.KeyName, info.KeyFingerprint = si.Key.ID, si.Key.Name, ssh.FingerprintSHA256(si.Key.Public)
	}
	s := newSession(f.m, f.b, info, at)
	s.client, s.shell = client, shell
	shell.Stdout, shell.Stderr = s, s
	if s.stdin, err = shell.StdinPipe(); err != nil {
		return nil, err
	}
	if err = shell.Shell(); err != nil {
		return nil, err
	}
	if command := strings.TrimSpace(si.FirstCommand); command != "" {
		s.in = []byte(strings.NewReplacer("\r\n", "\r", "\n", "\r").Replace(command) + "\r")
		signal(s.inReady)
	}
	return s, nil
}
