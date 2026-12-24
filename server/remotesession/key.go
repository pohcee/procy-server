package remotesession

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/pohcee/procy-server/server/contain"
)

const (
	maxPassphraseTries = 3
	addKeyTimeout      = 15 * time.Second
	maxAddKeyOutput    = 4 << 10
)

// Key is a personal SSH key of a session's owner, without its private half. That is asked of the Backend only after
// the server has accepted the public half.
type Key struct {
	ID            int64
	Name          string
	Login         string // the username that the key signs in with everywhere, if any
	Public        ssh.PublicKey
	HasPassphrase bool
}

// KeyError is returned by a Backend for a personal key that can't be used, while other sign-ins may work. Message
// completes "Your key wasn't used: " and is shown to the person.
type KeyError struct{ Message string }

func (e *KeyError) Error() string { return "the SSH key can't be used: " + e.Message }

// keySkipped means that a key wasn't tried to the end. Nothing was refused by the server.
type keySkipped struct {
	why      string // a sentence for the person
	byPerson bool
}

func (e *keySkipped) Error() string { return e.why }

// errReconnect means that the server hung up while the person typed a passphrase, which is known now.
var errReconnect = errors.New("the device closed the connection while a passphrase was asked for")

// keySigner signs with a personal key. The ssh package shows the public half to the server first, so a key that the
// server doesn't know is never decrypted, and its passphrase not asked for.
type keySigner struct {
	a    *attempt
	key  *Key
	skip *keySkipped // why it didn't sign, if another way to sign in may follow
}

func (s *keySigner) PublicKey() ssh.PublicKey { return s.key.Public }

func (s *keySigner) Sign(rand io.Reader, data []byte) (*ssh.Signature, error) {
	return s.SignWithAlgorithm(rand, data, "")
}

func (s *keySigner) SignWithAlgorithm(rand io.Reader, data []byte, algorithm string) (*ssh.Signature, error) {
	a := s.a
	a.flow.m.known.add(a.flow.keyAt(a.user, s.key))
	a.flow.giveTurn()
	a.flow.finish(false) // it will work, if the person goes on
	signer, err := a.unlock(s.key)
	if err != nil {
		if !errors.As(err, &s.skip) {
			a.err = err
		}
		return nil, err
	}
	if with, ok := signer.(ssh.AlgorithmSigner); ok && algorithm != "" {
		return with.SignWithAlgorithm(rand, data, algorithm)
	}
	return signer.Sign(rand, data)
}

// unlock returns the private half of key, for one signature.
func (a *attempt) unlock(key *Key) (ssh.Signer, error) {
	f := a.flow
	signer := f.unlocked[key.ID]
	if signer == nil {
		a.dog.pause()
		keep := a.hangUpLater()
		var err error
		signer, err = f.unlock(a.ctx, key)
		keep()
		a.dog.resume(handshakeTimeout)
		if err != nil {
			return nil, err
		}
		if a.conn.isClosed() {
			return nil, errReconnect
		}
	}
	ctx, cancel := context.WithTimeout(a.ctx, storeTimeout)
	defer cancel()
	// A person may have taken minutes: the key and the login can be gone.
	if err := f.b.UseKey(ctx, f.open.ClientID, f.target, a.user, *key); err != nil {
		return nil, skipped(err)
	}
	return signer, nil
}

// A connection isn't kept open for longer while a person thinks about a passphrase. Closing it counts as a failed
// sign-in, so that waits a little if there were others, but being thrown out by the server would count twice.
const (
	hangUpAfter    = time.Minute
	hangUpAtLatest = 100 * time.Second
)

// hangUpLater closes the connection after a while, unless the function that it returns is called before.
func (a *attempt) hangUpLater() (keep func()) {
	ctx, cancel := context.WithCancel(a.ctx)
	over := make(chan struct{})
	go func() {
		defer close(over)
		if p := contain.Do(func() { a.hangUp(ctx) }); p != nil {
			a.crash(p)
			_ = a.conn.Close()
		}
	}()
	return func() { cancel(); <-over }
}

func (a *attempt) hangUp(ctx context.Context) {
	opened := time.Now()
	for wait := hangUpAfter; ; wait = time.Second {
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
		if a.conn.isClosed() {
			return
		}
		when := few
		if time.Since(opened) >= hangUpAtLatest {
			when = anytime
		}
		if a.flow.m.turns.reserve(a.flow.place(), when) != nil {
			a.counted = true
			_ = a.conn.Close()
			return
		}
	}
}

// unlock opens the private half of key, with the help of the person if it is locked, until they are signed in.
func (f *flow) unlock(ctx context.Context, key *Key) (ssh.Signer, error) {
	load, cancel := context.WithTimeout(ctx, storeTimeout)
	defer cancel()
	private, err := f.b.LoadKey(load, key.ID)
	if err != nil {
		return nil, skipped(err)
	}
	signer, err := f.askPassphrase(key, private)
	f.waitUntil = time.Time{} // the person was slow, not the others
	if err == nil {
		f.unlocked[key.ID] = signer
	}
	return signer, err
}

func skipped(err error) error {
	var known *KeyError
	if errors.As(err, &known) {
		return &keySkipped{why: "Your key wasn't used: " + known.Message}
	}
	return err
}

// askPassphrase opens a private key, with the help of the person if it is locked.
func (f *flow) askPassphrase(key *Key, private []byte) (ssh.Signer, error) {
	unusable := &keySkipped{why: "Your key wasn't used: it can't be read. Delete it and add it again."}
	if !key.HasPassphrase {
		signer, err := ssh.ParsePrivateKey(private)
		if err != nil || !bytes.Equal(signer.PublicKey().Marshal(), key.Public.Marshal()) {
			f.m.log.Errorf("SSH key %d can't be read", key.ID)
			return nil, unusable
		}
		return signer, nil
	}
	for try := range maxPassphraseTries {
		// The server may hang up meanwhile. That isn't a reason to take the question away.
		reply, err := f.k.ask(promptFrame{
			Type: "prompt", Prompts: []promptQuestion{{Text: "Passphrase for your key “" + key.Name + "”:"}},
			KeyID: key.ID, CanSkip: f.canSkip, Wrong: try > 0,
		}, "answers", nil)
		switch {
		case err != nil:
			return nil, err
		case reply.Skip:
			return nil, &keySkipped{why: "Your key was skipped.", byPerson: true}
		case len(reply.Answers) != 1:
			return nil, errNotUnderstood()
		}
		signer, err := ssh.ParsePrivateKeyWithPassphrase(private, []byte(reply.Answers[0]))
		switch {
		case err == nil && bytes.Equal(signer.PublicKey().Marshal(), key.Public.Marshal()):
			return signer, nil
		case err == nil:
			return nil, unusable
		}
	}
	return nil, &keySkipped{why: "Your key wasn't used: the passphrase was wrong."}
}

// refuseFor is how long a personal key isn't offered again after it made a connection fail, and how long it is
// remembered that a server knows one.
const refuseFor = 5 * time.Minute

// keyAt is a personal key for a username at a server.
type keyAt struct {
	place
	username string
	key      string // its public half
}

// keyMemory remembers them for a while.
type keyMemory struct {
	mu    sync.Mutex
	until map[keyAt]time.Time
}

func (r *keyMemory) add(k keyAt) {
	r.mu.Lock()
	defer r.mu.Unlock()
	now := time.Now()
	maps.DeleteFunc(r.until, func(_ keyAt, t time.Time) bool { return now.After(t) })
	if r.until == nil {
		r.until = map[keyAt]time.Time{}
	}
	r.until[k] = now.Add(refuseFor)
}

func (r *keyMemory) has(k keyAt) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return time.Now().Before(r.until[k])
}

func (r *keyMemory) forget(k keyAt) {
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.until, k)
}

// tell adds a sentence to what the person is told of keys that didn't work.
func (f *flow) tell(sentence string) {
	if !slices.Contains(f.keyTrouble, sentence) {
		f.keyTrouble = append(f.keyTrouble, sentence)
	}
}

// remember tells the Backend whether a username works for the person at the target.
func (f *flow) remember(username string, works bool) {
	ctx, cancel := context.WithTimeout(f.k.ctx, storeTimeout)
	defer cancel()
	f.b.Remember(ctx, f.open.ClientID, f.target, username, works)
}

// addKeyScript appends a public key to authorized_keys. It is in braces so that a shell runs it as a whole or not at
// all. %[1]s is the key's base64 text, %[2]s the quoted line and %[3]s the type of the key; neither text has a
// character that grep treats as special.
//
// Comments may have any bytes: in the C locale they are text, and only the answer of grep is used, not its output, as it
// prints no lines of a file that it takes for binary. A file with NUL bytes is damaged, and sshd reads other lines in it
// than the tools here, so it is left alone.
const addKeyScript = `{
LC_ALL=C; export LC_ALL
say() { printf 'procy-key:%%s\n' "$1"; exit 0; }
umask 077
case "$(uname -s 2>/dev/null)" in MINGW*|MSYS*|CYGWIN*) say windows ;; esac
[ -n "$HOME" ] && [ -d "$HOME" ] || say home
dir=$HOME/.ssh file=$HOME/.ssh/authorized_keys line=%[2]s
[ -d "$dir" ] || mkdir "$dir" 2>/dev/null || say failed
[ -e "$file" ] || (: >>"$file") 2>/dev/null || say failed
[ -r "$file" ] || say failed
[ "$(tr -d '\000' <"$file" 2>/dev/null | cksum)" = "$(cksum <"$file" 2>/dev/null)" ] || say failed
result=added
if grep '^[[:space:]]*%[3]s[[:space:]][[:space:]]*%[1]s' "$file" >/dev/null; then
	result=exists
elif sed '/^[[:space:]]*#/d' "$file" | grep -F -e '%[1]s' >/dev/null; then
	result=restricted
else
	end=
	if [ -s "$file" ]; then
		last=$(tail -c 1 "$file" 2>/dev/null) || last=unknown
		[ -z "$last" ] || end='
'
	fi
	[ -w "$file" ] || say failed
	printf '%%s%%s\n' "$end" "$line" 2>/dev/null >>"$file" || say failed
	grep -x -F -e "$line" "$file" >/dev/null || say failed
fi
chmod go-w "$dir" "$file" 2>/dev/null
if command -v restorecon >/dev/null 2>&1; then restorecon "$dir" "$file" >/dev/null 2>&1; fi
say $result
}
`

func shellQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }

func (k *Key) addScript() string {
	line := strings.TrimSpace(string(ssh.MarshalAuthorizedKey(k.Public)))
	kind, blob, _ := strings.Cut(line, " ")
	return fmt.Sprintf(addKeyScript, blob, shellQuote(kind+" "+blob+" Procy"), kind)
}

// lastBytes keeps the end of what is written to it: a device may print a lot before the script runs, or never stop. The
// buffer isn't embedded, as io.Copy would then use its ReadFrom, which has no limit.
type lastBytes struct{ kept []byte }

func (w *lastBytes) Write(p []byte) (int, error) {
	n := len(p)
	p = p[max(0, n-maxAddKeyOutput):]
	if over := len(w.kept) + len(p) - maxAddKeyOutput; over > 0 {
		w.kept = w.kept[:copy(w.kept, w.kept[over:])]
	}
	w.kept = append(w.kept, p...)
	return n, nil
}

// addKey puts the public half of a personal key into authorized_keys of the account that the session is signed in to.
// It doesn't block; the answer is a key_added frame.
func (s *session) addKey(k *socket, id int64) {
	s.mu.Lock()
	b := s.backend
	ok := s.att == k && !s.ended
	s.mu.Unlock()
	if !ok {
		return
	}
	if s.client == nil || s.drive != nil { // only terminals change the account
		k.send(keyAddedFrame{Type: "key_added", KeyID: id, Result: "failed", Message: errKeysAreForSSH().Message})
		return
	}
	if s.info.RecordedOnly { // the script runs next to the terminal, unrecorded, and opens a way in
		k.send(keyAddedFrame{Type: "key_added", KeyID: id, Result: "failed",
			Message: errRecordedOnly(KindSSH, "no key can be added through it.").Message})
		return
	}
	if !s.addingKey.CompareAndSwap(false, true) {
		k.send(keyAddedFrame{Type: "key_added", KeyID: id, Message: "Procy is still adding a key. Try again in a moment."})
		return
	}
	s.m.work.Go(func() {
		var result, message string
		ok := s.contained(func() { result, message = s.putKey(b, id) })
		s.addingKey.Store(false) // first: the answer may bring the next request
		if ok && !s.crashed.Load() {
			k.send(keyAddedFrame{Type: "key_added", KeyID: id, OK: result == "added" || result == "exists" || result == "restricted",
				Result: result, Message: message})
		}
	})
}

func (s *session) putKey(b Backend, id int64) (result, message string) {
	ctx, cancel := context.WithTimeout(s.ctx, addKeyTimeout)
	defer cancel()
	key, err := b.Key(ctx, id)
	if err != nil {
		return "failed", s.m.explain(s.info.ClientID, err).Message
	}
	as := s.info.Username
	byHand := " Copy the public key from your profile and add it by hand."
	out, err := s.runScript(ctx, key.addScript())
	if errors.Is(err, errStillRunning) {
		return "failed", "Your key was not added: the device did not answer the last time either." + byHand
	}
	if err != nil {
		return "failed", "Your key was not added: the SSH server doesn't allow a second connection next to this terminal." + byHand
	}
	_, rest, found := strings.Cut(out, "procy-key:")
	result, _, _ = strings.Cut(rest, "\n")
	switch result {
	case "added":
		message = "Your key was added for " + as + "."
	case "exists":
		message = "Your key is already on this device, for " + as + "."
	case "restricted":
		// Whoever set the options wanted them.
		return result, "Your key is already on this device, for " + as + ", but with options that restrict it. It may not open a terminal."
	case "failed":
		return result, "Your key was not added: ~/.ssh/authorized_keys of " + as + " can't be changed." + byHand
	case "home":
		return "failed", "Your key was not added: " + as + " has no home folder on this device."
	default:
		if ctx.Err() != nil {
			return "failed", "Your key was not added: the device did not answer in time."
		}
		if found && result != "windows" {
			s.m.log.Errorf("session %s: adding a key: unexpected answer", s.info.SessionID)
		}
		return "no_shell", "Your key was not added: that needs a POSIX shell, which " + as + " doesn't have on this device." + byHand
	}
	if key.Login != "" && key.Login != as {
		message += " It always signs in as " + key.Login + ": to use it as " + as + ", clear its username in your profile."
	}
	s.m.refusals.forget(keyAt{place{b.Owner().Tenant, s.info.ClientID, s.info.Target}, as, string(key.Public.Marshal())})
	b.KeyAdded(s.info, *key, result == "added")
	b.Remember(ctx, s.info.ClientID, s.info.Target, as, true)
	return result, message
}

var errStillRunning = errors.New("the last script is still running")

// runScript runs a script of sh next to the terminal and returns what it printed, nothing if it can't run. An error
// means that there can be no second channel.
func (s *session) runScript(ctx context.Context, script string) (string, error) {
	type outcome struct {
		printed string
		err     error
	}
	// A device may never answer. Only one goroutine waits for that, until the connection ends.
	if !s.runningScript.CompareAndSwap(false, true) {
		return "", errStillRunning
	}
	over := make(chan outcome, 1)
	go s.contained(func() { // a panic ends ctx with the session
		var o outcome
		defer func() {
			s.runningScript.Store(false) // first: the answer may bring the next request
			over <- o
		}()
		o.printed, o.err = s.execScript(ctx, script)
	})
	select {
	case o := <-over:
		return o.printed, o.err
	case <-ctx.Done():
		return "", nil
	}
}

// execScript doesn't return before the device has answered, or the connection or ctx has ended.
func (s *session) execScript(ctx context.Context, script string) (string, error) {
	ch, err := s.client.NewSession()
	if err != nil {
		return "", err
	}
	defer context.AfterFunc(ctx, func() { s.contained(func() { _ = ch.Close() }) })()
	defer ch.Close()
	var out lastBytes
	ch.Stdout = guardedWriter{s, &out}
	ch.Stdin = strings.NewReader(script)
	_ = ch.Run("sh -s") // what it printed tells more
	return string(out.kept), nil
}
