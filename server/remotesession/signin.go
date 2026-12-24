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

	"github.com/pohcee/procy-server/server/remotedesktop"
	"github.com/pohcee/procy-server/server/sessionfiles"
)

const (
	maxAttempts    = 3
	maxReconnects  = 4 // because the server hung up while the person thought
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
	made   *session // once the person is signed in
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

	identity *remotedesktop.Identity // of a desktop's machine, checked and remembered

	automatic  bool                 // signed in with a sign-in that nobody chose
	unlocked   map[int64]ssh.Signer // personal keys that were used, until the person is signed in
	canSkip    bool                 // the person may go on without the key that is tried now
	noKeys     bool                 // they did
	asking     bool                 // the form was shown
	keyTrouble []string             // sentences about keys that didn't work
	turn       func()               // gives back the turn at the server, nil without one
	waitUntil  time.Time            // for turns
	reserved   *failure             // the next connection, or the current one, if it may fail
	recordNote string               // why a session that was to be recorded isn't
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
	if plan.RecordedOnly && f.open.Kind != KindSSH && f.open.Kind != KindRDP {
		return nil, errRecordedOnly("", "it doesn't allow this kind of session.")
	}
	f.plan = plan
	f.target = plan.Target
	if f.target.Host == "" {
		f.target.Host = "127.0.0.1"
	}
	if f.target.Port == 0 {
		f.target.Port = defaultPort(f.open.Kind)
	}
	if f.open.Kind != KindSMB {
		if _, f.algorithm, err = f.b.KnownHost(ctx, f.open.ClientID, f.target); err != nil {
			return nil, err
		}
	}
	if f.open.Kind == KindRDP {
		if err := f.identify(); err != nil {
			return nil, err
		}
	}

	s, used, err := f.signIn()
	if err != nil {
		return nil, err
	}
	if f.open.Save && used.CredentialID == 0 && typed.Password != "" &&
		used.Username == typed.Username && used.Password == typed.Password {
		f.save(used)
	}
	if usesSSH(f.open.Kind) && (used.Key != nil || used.CredentialID == 0 && !f.automatic) {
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
	used.Unverified = f.identity != nil && !f.identity.NLA
	if f.open.Drive != nil {
		used.Share = f.open.Drive.Share
	}
	err := f.b.Save(ctx, f.open.ClientID, f.open.Kind, f.target, used)
	if err == nil {
		if used.Unverified {
			f.notice = "The sign-in is saved. If the desktop now asks for a password itself, the one you typed was wrong."
		}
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

// offer is what one connection signs in with: personal keys first, then a saved or typed sign-in, all for the same
// username. A server counts each connection that ends without a sign-in as a failure, and OpenSSH locks out the address
// after a few. That is the device's own, so everybody who connects through it would be locked out.
type offer struct {
	username string
	keys     []SignIn // the personal keys that are left to try
	then     *SignIn  // nil without one

	tried    bool     // then was offered
	refused  []SignIn // personal keys that the server didn't accept
	used     SignIn   // what it accepted first, with the personal key that it accepted at any time
	accepted bool     // it accepted something
}

func offerOf(si SignIn) *offer {
	if si.Key != nil {
		return &offer{username: si.Username, keys: []SignIn{si}}
	}
	return &offer{username: si.Username, then: &si}
}

func (si SignIn) hasSecret() bool { return si.Password != "" || len(si.PrivateKey) > 0 }

// share moves the personal keys in queue for the same username to o, and the saved sign-in after them if it is for it
// too and nothing would be tried before it.
func (o *offer) share(queue []SignIn) []SignIn {
	if len(o.keys) == 0 {
		return queue
	}
	var rest []SignIn
	for i, si := range queue {
		switch {
		case si.Key != nil && si.Username == o.username:
			o.keys = append(o.keys, si)
		case si.Key == nil && len(rest) == 0 && si.Username == o.username && si.hasSecret():
			o.then = &si
			return queue[i+1:]
		case si.Key == nil:
			return append(rest, queue[i:]...)
		default:
			rest = append(rest, si)
		}
	}
	return rest
}

// again makes o offer once more what the server accepted before it refused the rest.
func (o *offer) again() {
	if o.used.Key != nil {
		o.keys = []SignIn{{Key: o.used.Key, Username: o.username}}
	}
	o.used, o.accepted, o.tried = SignIn{}, false, false
}

func (o *offer) onlyKeys() bool { return o.then == nil }

// signIn tries the saved or chosen sign-ins, then asks.
func (f *flow) signIn() (*session, SignIn, error) {
	queue := f.plan.SignIns
	f.plan.SignIns = nil
	if f.plan.Explicit && len(queue) > 1 {
		queue = queue[:1]
	}
	form := SignIn{Username: f.plan.AskUsername, RequireNLA: f.plan.RequireNLA}
	reason := f.plan.AskReason
	if reason == "" {
		reason = AskNoneSaved
	}

	for len(queue) > 0 {
		next := queue[0]
		queue[0] = SignIn{}
		queue = queue[1:]
		if !next.hasSecret() && (next.Key == nil || next.Username == "") {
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
		o := offerOf(next)
		if !f.plan.Explicit {
			queue = o.share(queue)
		}
		s, answered, err := f.try(o)
		if errors.Is(err, errRefused) && answered && f.attempts < maxAttempts {
			// A mistyped one-time code doesn't mean that the saved password is wrong.
			f.retry = true
			o.again()
			s, _, err = f.try(o)
		}
		if f.noKeys { // who skips one wants none of the others either
			queue = slices.DeleteFunc(queue, func(si SignIn) bool { return si.Key != nil })
		}
		if err == nil || !errors.Is(err, errRefused) && !errors.Is(err, errSkipped) {
			f.automatic = err == nil && !f.plan.Explicit
			return s, o.used, err
		}
		if form.Username == "" {
			form.Username = next.Username // but not its settings: they are for its own password
		}
		if o.used.Key != nil && o.then != nil && !o.tried {
			// The key was only the first factor. What is saved may do without the second.
			f.tell("Your key was accepted for " + o.username + ", but what the device asked for after it was not.")
			queue = slices.Insert(queue, 0, *o.then)
		}
		if errors.Is(err, errSkipped) {
			continue
		}
		reason = AskRefused
		if o.tried && !slices.Contains(f.refused, o.username) {
			f.refused = append(f.refused, o.username)
		}
		if f.attempts >= maxAttempts {
			break
		}
	}
	f.canSkip = false
	f.attempts = min(f.attempts, maxAttempts-1) // what is saved may be wrong, but the person knows better
	if len(f.keyTrouble) > 0 && len(f.refused) > 0 {
		f.tell(f.savedRefused())
	}
	return f.askForSignIn(form, reason)
}

func (f *flow) place() place { return place{f.b.Owner().Tenant, f.open.ClientID, f.target} }

func (f *flow) keyAt(username string, k *Key) keyAt {
	return keyAt{f.place(), username, string(k.Public.Marshal())}
}

// hangsUp stands for a server in refusals: it closed a connection before it had seen the saved sign-in, so it allows
// few tries, and offering keys in front of that may cost a failure.
func (f *flow) hangsUp() keyAt { return keyAt{place: f.place()} }

func (f *flow) giveTurn() {
	if f.turn != nil {
		f.turn()
		f.turn = nil
	}
}

// prepareKeys takes the personal keys from o that had better not be offered now: OpenSSH would lock everybody out
// after some more failures. It may wait until others have tried theirs, but not while a passphrase is asked. A key that
// the person has chosen is always offered.
func (f *flow) prepareKeys(o *offer) error {
	byHand := f.plan.Explicit || f.asking
	for len(o.keys) > 0 {
		if !byHand {
			o.keys = slices.DeleteFunc(o.keys, func(si SignIn) bool {
				if !f.m.refusals.has(f.keyAt(o.username, si.Key)) {
					return false
				}
				f.tell("Your key wasn't tried: the device refused it for " + o.username + " a few minutes ago.")
				return true
			})
		}
		i := slices.IndexFunc(o.keys, func(si SignIn) bool { return f.m.known.has(f.keyAt(o.username, si.Key)) })
		if i >= 0 && o.keys[i].Key.HasPassphrase && f.unlocked[o.keys[i].Key.ID] == nil {
			// No connection has to wait for the passphrase, and nobody for this one.
			f.giveTurn()
			_, err := f.unlock(f.k.ctx, o.keys[i].Key)
			var skip *keySkipped
			switch {
			case err == nil:
				continue // it may have been removed from the device meanwhile
			case !errors.As(err, &skip):
				return err
			}
			f.tell(skip.why)
			o.keys = slices.Delete(o.keys, i, i+1)
			if skip.byPerson {
				o.keys, f.noKeys = nil, true
			}
			continue
		}
		if byHand || len(o.keys) == 0 {
			break
		}
		if f.turn == nil {
			if f.waitUntil.IsZero() {
				f.waitUntil = time.Now().Add(turnTimeout)
			}
			ctx, cancel := context.WithDeadline(f.k.ctx, f.waitUntil)
			turn, err := f.m.turns.wait(ctx, f.place())
			cancel()
			switch {
			case f.k.ctx.Err() != nil:
				if turn != nil {
					turn()
				}
				return f.k.ctx.Err()
			case err != nil:
				f.tell("Your key wasn't tried: others are signing in on this device.")
				o.keys = nil
			default:
				f.turn = turn
			}
			continue // the others may have learned something
		}
		if o.onlyKeys() || f.m.refusals.has(f.hangsUp()) {
			// a key that worked is worth a moment
			if err := f.reserve(i >= 0); err != nil {
				return err
			}
			if f.reserved == nil {
				f.tell("Your key wasn't tried: too many sign-ins have just failed on this device.")
				o.keys = nil
			}
		}
		break
	}
	if len(o.keys) > 0 {
		return nil
	}
	f.giveTurn()
	if o.then == nil {
		return errSkipped
	}
	return nil
}

// prepare is called before each connection that offers personal keys, or what the person has just typed or chosen. A
// desktop or share needs none of it: it is about the refusals of SSH servers.
func (f *flow) prepare(o *offer) error {
	if !usesSSH(f.open.Kind) {
		return nil
	}
	if err := f.prepareKeys(o); err != nil {
		return err
	}
	if !f.plan.Explicit && !f.asking && !f.retry || f.reserved != nil {
		return nil
	}
	if err := f.reserve(true); err != nil {
		return err
	}
	if f.reserved == nil { // the person knows better
		f.reserved = f.m.turns.reserve(f.place(), anytime)
	}
	return nil
}

// reserve counts the next connection as one that may fail, unless there were too many. With wait, it waits a little
// until it would do no harm.
func (f *flow) reserve(wait bool) error {
	when := few
	if wait {
		when = spaced
	}
	told := false
	for start := time.Now(); ; {
		f.reserved = f.m.turns.reserve(f.place(), when)
		if f.reserved != nil || !wait || time.Since(start) >= paceTimeout {
			return nil
		}
		if !told {
			f.k.send(statusFrame{Type: "status", Stage: stageConnecting})
			told = true
		}
		select {
		case <-time.After(paceCheck):
		case <-f.k.ctx.Done():
			return f.k.ctx.Err()
		}
	}
}

// finish tells the others how the connection ended.
func (f *flow) finish(failed bool) {
	if f.reserved != nil || failed {
		f.m.turns.finish(f.place(), f.reserved, failed)
		f.reserved = nil
	}
}

// learn remembers what became of the personal keys of o. hungUp is true if the server closed the connection before it
// had seen the rest.
func (f *flow) learn(o *offer, hungUp bool, err error) {
	for _, si := range o.refused {
		k := f.keyAt(o.username, si.Key)
		f.m.known.forget(k)
		if hungUp || o.onlyKeys() && errors.Is(err, errRefused) {
			f.m.refusals.add(k)
		}
	}
	if hungUp {
		f.m.refusals.add(f.hangsUp())
	}
	if err == nil && o.used.Key != nil {
		f.m.refusals.forget(f.keyAt(o.username, o.used.Key))
	}
}

// settle tells the person what became of the personal keys of o. err is how the connection ended.
func (f *flow) settle(o *offer, err error) {
	for range o.refused {
		f.tell("Your key wasn't accepted for " + o.username + ".")
	}
	if len(o.refused) > 0 && errors.Is(err, errRefused) {
		f.remember(o.username, false)
	}
	o.refused = nil
}

// askForSignIn shows the sign-in form until a sign-in works or there were too many attempts. form
// holds the suggested username, and the credential it is from, if any.
func (f *flow) askForSignIn(form SignIn, reason string) (*session, SignIn, error) {
	f.asking = true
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
		typed := SignIn{Username: reply.Username, Password: reply.Password, Typed: true, RequireNLA: f.plan.RequireNLA}
		if reply.KeyID != 0 {
			if !usesSSH(f.open.Kind) {
				return nil, SignIn{}, errKeysAreForSSH()
			}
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
			if typed.Key == nil {
				password := typed.Password
				typed = form // with the settings of its credential
				typed.Password, typed.Typed = password, true
				typed.Key, typed.FirstCommand = nil, ""
			}
		}
		if typed.Key == nil && typed.Username == wrong.Username && typed.Password == wrong.Password {
			// It is still wrong. This may be the second half of a double click, too.
			reason = AskRefused
			continue
		}
		s, answered, err := f.try(offerOf(typed))
		skipped := errors.Is(err, errSkipped)
		if !skipped && !errors.Is(err, errRefused) {
			if err == nil && reply.Save {
				f.save(typed)
			}
			return s, typed, err
		}
		switch {
		case f.attempts >= maxAttempts && skipped:
			return nil, SignIn{}, &Error{CodeSignInFailed, strings.Join(f.keyTrouble, " ")}
		case f.attempts >= maxAttempts:
			return nil, SignIn{}, f.signInFailed(typed.Username)
		case typed.Key != nil:
			if !skipped {
				reason = AskRefused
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
			form = SignIn{Username: typed.Username, RequireNLA: f.plan.RequireNLA}
		}
	}
}

func (f *flow) signInFailed(username string) *Error {
	return &Error{CodeSignInFailed, saying(serverName(f.open.Kind)+f.target.String()+" did not accept the sign-in for "+username+".",
		f.said)}
}

// key returns a personal key that the person has chosen.
func (f *flow) key(id int64) (*Key, error) {
	ctx, cancel := context.WithTimeout(f.k.ctx, storeTimeout)
	defer cancel()
	return f.b.Key(ctx, id)
}

// try makes one attempt. If the host key has changed and a person accepts the new one, it connects
// once more; nothing secret was sent before that, so it is still the same attempt. answered is true
// if a person answered questions of the server. A personal key that the server doesn't know is no attempt,
// unless the person chose it in the form.
func (f *flow) try(o *offer) (s *session, answered bool, err error) {
	defer func() {
		if o.tried || answered || f.asking {
			f.attempts++
		}
		f.settle(o, err)
	}()
	defer f.giveTurn()
	defer f.finish(false)
	if err = f.prepare(o); err != nil {
		return nil, false, err
	}
	s, answered, err = f.connectOnce(o)
	var changed *hostKeyChanged
	if !errors.As(err, &changed) {
		return s, answered, err
	}
	if err = f.acceptHostKey(changed); err != nil {
		return nil, false, err
	}
	if err = f.prepare(o); err != nil {
		return nil, false, err
	}
	s, answered, err = f.connectOnce(o)
	if errors.As(err, &changed) {
		err = errKeyChangedAgain()
	}
	return s, answered, err
}

func errKeysAreForSSH() *Error {
	return &Error{CodeBadRequest, "SSH keys can only sign in to an SSH server."}
}

func errKeyChangedAgain() *Error {
	return &Error{CodeHostKeyRejected, "Somebody else accepted another host key in the meantime. Connect again to compare them."}
}

// acceptHostKey asks the person whether to go on with a changed key.
func (f *flow) acceptHostKey(changed *hostKeyChanged) error {
	what := f.hostKeyWord()
	question := hostKeyChangedFrame{
		Type: "host_key_changed", OldFingerprint: changed.old, NewFingerprint: changed.new, CanAccept: f.plan.CanAcceptHostKey,
	}
	if !f.plan.CanAcceptHostKey {
		f.k.send(question)
		msg := "The " + what + " of " + f.target.String() + " has changed, and you don't have the permission to accept a new one."
		if f.plan.NoNewHostKey != "" {
			msg += " " + f.plan.NoNewHostKey
		}
		return &Error{CodeHostKeyRejected, msg}
	}
	reply, err := f.k.ask(question, "accept_host_key", nil)
	switch {
	case errors.Is(err, errNobodyAnswered):
		return &Error{CodeHostKeyRejected, "Nobody accepted the changed " + what + " within five minutes."}
	case err != nil:
		return err
	case reply.Fingerprint != changed.new:
		return &Error{CodeHostKeyRejected, "The accepted fingerprint is not that of the server's new " + what + "."}
	}
	f.accepted, f.replaces, f.algorithm = changed.new, changed.old, changed.algorithm
	return nil
}

// hostKeyWord is what the server of the session proves its identity with.
func (f *flow) hostKeyWord() string {
	if f.open.Kind == KindRDP {
		return "certificate"
	}
	return "host key"
}

// ErrOtherHostKey is returned by Backend.TrustHost.
var ErrOtherHostKey = errors.New("another host key is remembered by now")

// checkHostKey decides whether to go on with a server. It runs before anything secret is sent. What is
// remembered is read again each time: a person may have taken minutes to answer, and somebody else may
// have connected meanwhile.
func (f *flow) checkHostKey(ctx context.Context, key HostKey) error {
	fingerprint := key.Fingerprint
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
			return &hostKeyChanged{algorithm: key.Algorithm, old: known, new: fingerprint}
		case known == "" && f.plan.NoNewHostKey != "":
			return &Error{CodeHostKeyRejected, "The " + f.hostKeyWord() + " of " + f.target.String() +
				" isn't known yet, and you may not trust a new one. " + f.plan.NoNewHostKey}
		}
		if err = f.b.TrustHost(ctx, f.open.ClientID, f.target, key, known); !errors.Is(err, ErrOtherHostKey) {
			return err
		}
	}
	return ErrOtherHostKey
}

// connectOnce is connect, again if the server hung up before everything of o was offered: while the person typed the
// passphrase of their key, or because it doesn't let anybody try that often.
func (f *flow) connectOnce(o *offer) (s *session, answered bool, err error) {
	if !usesSSH(f.open.Kind) {
		// Only a saved or typed password: personal keys never get here.
		o.tried = true
		open := f.openDesktop
		if f.open.Kind == KindSMB {
			open = f.openSMB
		}
		if s, err = open(*o.then); err == nil {
			o.accepted, o.used = true, *o.then
		}
		return s, false, err
	}
	for try := 1; ; try++ {
		if s, answered, err = f.connect(o); !errors.Is(err, errReconnect) || try == maxReconnects {
			break
		}
		if err = f.prepare(o); err != nil {
			return nil, answered, err
		}
	}
	if errors.Is(err, errReconnect) {
		err = errRefused
	}
	failed := errors.Is(err, errRefused) || errors.Is(err, errHungUp)
	hungUp := failed && !o.accepted && !o.tried && o.then != nil
	f.learn(o, hungUp, err)
	f.giveTurn()
	if hungUp {
		o.keys = nil
		s, answered, err = f.connect(o)
	}
	if errors.Is(err, errHungUp) {
		err = errRefused
	}
	return s, answered, err
}

// connect signs in once and opens a shell.
func (f *flow) connect(o *offer) (s *session, answered bool, err error) {
	a := &attempt{flow: f, target: f.target.String(), user: o.username, offer: o, retry: f.retry}
	if o.then != nil {
		a.password = o.then.Password
		if len(o.then.PrivateKey) > 0 {
			if a.signer, err = parseKey(o.then.PrivateKey, o.then.Passphrase); err != nil {
				f.m.log.Errorf("credential %d: its private key can't be used", o.then.CredentialID)
				if len(o.keys) == 0 {
					o.tried = true
					return nil, false, errRefused
				}
			}
		}
	}
	f.retry = false

	// The connection outlives the websocket, but not while signing in.
	ctx, cancel := context.WithCancel(f.m.ctxFor(f.b))
	unlink := context.AfterFunc(f.k.ctx, cancel)
	opened := false
	defer func() {
		if !opened {
			unlink()
			cancel()
		}
	}()
	a.ctx, a.dog = ctx, newWatchdog(handshakeTimeout, cancel)
	defer a.dog.stop()
	defer a.forgetSecrets()

	f.k.send(statusFrame{Type: "status", Stage: stageConnecting})
	stream, err := f.b.Dial(ctx, f.open.ClientID, f.open.Kind, f.target)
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
	a.conn = newStreamConn(guardedStream{stream, a.crash})
	context.AfterFunc(ctx, func() { _ = a.conn.Close() })

	conn, channels, requests, err := ssh.NewClientConn(a.conn, a.target, &ssh.ClientConfig{
		Config:            ssh.Config{KeyExchanges: keyExchanges()},
		User:              o.username,
		ClientVersion:     clientVersion,
		HostKeyCallback:   a.checkHostKey,
		HostKeyAlgorithms: hostKeyAlgorithms(f.algorithm),
		AuthCallback:      a.nextMethod,
		BannerCallback:    a.note,
	})
	f.said = a.notes()
	a.closeOffer(err)
	if err != nil {
		key, _ := a.hostKeyResult()
		f.finish(key != nil && !a.counted)
		return nil, a.prompted, a.failure(err)
	}
	f.finish(false)
	si := o.used
	if !a.mayRunCommand() {
		si.FirstCommand = "" // others chose it, and it would run as this person
	}
	key, _ := a.hostKeyResult()
	f.algorithm, f.accepted = key.Type(), ""

	client := ssh.NewClient(conn, channels, requests)
	if f.open.Kind == KindSFTP {
		s, err = f.openSFTP(ctx, a, client, si)
	} else {
		s, err = f.shell(client, si)
	}
	a.hand(s)
	if made := s; made != nil && made.recorder != nil {
		defer func() {
			if s == nil { // it won't run
				made.recorder.Close(ReasonNotStarted)
			}
		}()
	}
	inTime := a.dog.stop()
	switch {
	case a.hasCrashed() != nil:
		s, err = nil, a.hasCrashed()
	case !inTime:
		s, err = nil, &Error{CodeTargetUnreachable, "The SSH server at " + a.target + " did not answer in time."}
	case err != nil && f.open.Kind == KindSFTP:
		f.m.log.Infof("client %q: opening a drive at %s: %v", f.open.ClientID, a.target, err)
		s = nil
		if known := driveError(err); known != nil {
			err = known
		} else {
			err = &Error{CodeSignInFailed, "Signed in as " + si.Username + ", but the SSH server at " + a.target +
				" doesn't offer its files (SFTP)."}
		}
	case errors.As(err, new(*Error)):
		s = nil
	case err != nil:
		f.m.log.Infof("client %q: opening a shell at %s: %v", f.open.ClientID, a.target, err)
		s, err = nil, &Error{CodeSignInFailed, "Signed in as " + si.Username + ", but the SSH server at " + a.target +
			" did not open a terminal."}
	case !unlink():
		s, err = nil, context.Canceled
	default:
		s.conn, s.ctx = a.conn, ctx
		if s.drive != nil {
			s.client, s.drive.hangUp = client, cancel
			f.made, opened = s, true
			break
		}
		if !s.info.RecordedOnly { // the files panel isn't recorded
			s.files = sessionfiles.New(ctx, s.client, s.movedFiles, s.crash)
		}
		if !s.whenEnded(cancel) { // something has panicked
			return nil, a.prompted, errInternal()
		}
		f.made, opened = s, true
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
		RecordedOnly: f.plan.RecordedOnly, AccessRequestID: f.plan.AccessRequestID,
	}
	if si.Key != nil {
		info.KeyID, info.KeyName, info.KeyFingerprint = si.Key.ID, si.Key.Name, ssh.FingerprintSHA256(si.Key.Public)
	}
	s := newSession(f.m, f.b, info, at)
	s.client, s.shell = client, shell
	shell.Stdout, shell.Stderr = guardedWriter{s, s}, guardedWriter{s, s}
	if s.stdin, err = shell.StdinPipe(); err != nil {
		return nil, err
	}
	if err = f.record(s, at); err != nil {
		return nil, err
	}
	if err = shell.Shell(); err != nil {
		if s.recorder != nil {
			s.recorder.Close(ReasonNotStarted)
		}
		return nil, err
	}
	if command := strings.TrimSpace(si.FirstCommand); command != "" {
		s.in = []byte(strings.NewReplacer("\r\n", "\r", "\n", "\r").Replace(command) + "\r")
		signal(s.inReady)
	}
	return s, nil
}

// ReasonNotStarted closes the recording of a shell that didn't start.
const ReasonNotStarted = "not_started"

// record starts the recording of a terminal whose plan asks for one, before its first output. One that is required and
// can't start stops the session; another one only adds to the notice.
func (f *flow) record(s *session, at size) error {
	mode := f.plan.Record
	if f.plan.RecordedOnly {
		mode = RecordRequired // whatever the organization's mode
	}
	if mode != RecordOn && mode != RecordRequired {
		return nil
	}
	required := mode == RecordRequired
	rec, err := f.b.Record(f.m.ctxFor(f.b), s.info, at.cols, at.rows, required)
	if err != nil {
		var known *Error
		if !errors.As(err, &known) {
			f.m.log.Errorf("client %q: starting a recording: %v", f.open.ClientID, err)
			known = &Error{CodeRecordingUnavailable, "The session can't be recorded now. Try again later."}
		}
		if required {
			if known.Code != CodeRecordingUnavailable {
				known = &Error{CodeRecordingUnavailable, known.Message}
			}
			return known
		}
		f.recordNote = "This session is not recorded: " + known.Message
		return nil
	}
	s.recorder, s.recordRequired = rec, required
	s.recording.Store(true)
	return nil
}
