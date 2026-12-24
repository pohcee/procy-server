package sshkeys

import (
	"context"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/hmac"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"golang.org/x/crypto/scrypt"
	"golang.org/x/crypto/ssh"

	errors2 "github.com/pohcee/procy-server/server/api/errors"
	"github.com/pohcee/procy-server/server/api/users"
	"github.com/pohcee/procy-server/server/credentials"
)

// Limits of the fields.
const (
	maxName       = 100 // bytes
	maxLogin      = 255
	minPassphrase = 8    // characters of one that is chosen here; an imported key keeps the one it has
	minRSABits    = 2048 // many devices refuse shorter ones
	maxPassphrase = 1024
)

// finishTimeout is for what follows a change, see finish.
const finishTimeout = 30 * time.Second

// Vault is what the service needs of the vault (*vault.Manager). Both fail when it is locked or not set up.
type Vault interface {
	Encrypt(ctx context.Context, plain []byte) (string, error)
	Decrypt(ctx context.Context, encoded string) ([]byte, error)
	IsLocked(ctx context.Context) bool
}

// Service manages the personal keys. Who asks is the caller's to check: only a user's own signed-in session may use or
// change their keys.
type Service struct {
	store  Store
	vault  Vault
	now    func() time.Time
	events Events
}

// Events is what the service needs of the API. A nil func does nothing.
type Events struct {
	// Removed is told of keys that the service deleted to protect them, and why.
	Removed func(ctx context.Context, username string, keys []Key, reason string)
	// User returns a user as stored now, nil if there is none.
	User func(ctx context.Context, username string) (*users.User, error)
	// Unrecorded is told that it couldn't be stored that nobody knows who chose the password of a user. Nothing is lost:
	// that stays unknown.
	Unrecorded func(ctx context.Context, username string, err error)
	// EndSessions ends the API sessions of a user but one, in every organization, and the sign-ins that were approved
	// but not used yet.
	EndSessions func(ctx context.Context, username string, but int64) error
	// SessionEnded reports whether an API session in the organization of ctx is over.
	SessionEnded func(ctx context.Context, id int64) (bool, error)
	// EndAccess ends everything that signs in as username in the organization of ctx, because the name gets another
	// owner: what is left must not become the access of that one. gone: its owner just lost it. Otherwise it is about
	// to be taken, and may still be somebody's in another organization.
	EndAccess func(ctx context.Context, username string, gone bool) error
}

// NewService returns a service that keeps keys in store, encrypted with v's key.
func NewService(store Store, v Vault, e Events) *Service {
	if e.Removed == nil {
		e.Removed = func(context.Context, string, []Key, string) {}
	}
	if e.Unrecorded == nil {
		e.Unrecorded = func(context.Context, string, error) {}
	}
	if e.EndSessions == nil {
		e.EndSessions = func(context.Context, string, int64) error { return nil }
	}
	if e.SessionEnded == nil {
		e.SessionEnded = func(context.Context, int64) (bool, error) { return false, nil }
	}
	if e.EndAccess == nil {
		e.EndAccess = func(context.Context, string, bool) error { return nil }
	}
	return &Service{store: store, vault: v, events: e, now: func() time.Time { return time.Now().UTC().Truncate(time.Second) }}
}

func badRequest(format string, args ...any) error {
	return errors2.APIError{Message: fmt.Sprintf(format, args...), HTTPStatus: http.StatusBadRequest}
}

// ErrPassphraseNeeded is returned for a key without a passphrase of a user as whom somebody else may be able to sign in.
var ErrPassphraseNeeded = errors2.APIError{
	Message: "somebody else may know the password of your account and could sign in as you, so an SSH key without " +
		"a passphrase would not be yours alone: give the key a passphrase. You can also remove your password if you sign in " +
		"with single sign-on, or change it, and add the key before you sign out; that deletes the keys without a passphrase " +
		"that you have",
	HTTPStatus: http.StatusConflict,
}

// ErrOldSession is returned for a key without a passphrase if the session is from before the way that the user signs in
// was changed: it may be somebody else's.
var ErrOldSession = errors2.APIError{
	Message:    "how you sign in was changed after you signed in here: sign out and in again to use SSH keys without a passphrase",
	HTTPStatus: http.StatusForbidden,
}

// ErrChanged is returned if how the user signs in was changed while something was done for who they were before.
var ErrChanged = errors2.APIError{
	Message:    "how this user signs in was changed meanwhile: try again",
	HTTPStatus: http.StatusConflict,
}

var errSignedOut = errors2.APIError{Message: "you were signed out", HTTPStatus: http.StatusUnauthorized}

// A key without a passphrase is as safe as the sign-in of its owner. Whether it may be used isn't left to the many
// events that change that sign-in: each key is stored with the id of the choice (below) that was valid then, and is
// good only as long as that is still the choice. A choice is in turn bound to the name, the password and the second
// factor of the account by digests, so any change that this service isn't told of ends it.

type passwordState int

const (
	passwordOwn passwordState = iota
	// passwordForeign was set by somebody else.
	passwordForeign
	// passwordTaken was chosen by somebody who signed in with a foreign one: the user, or who set that and may pass
	// the new one on. Only the session that chose it is known to belong to somebody who shares it with nobody. It never
	// becomes the user's own by being changed with a password.
	passwordTaken
)

// choice is who chose how an account signs in, and when.
type choice struct {
	state passwordState
	id    string // random; "" for that of a user without a password which wasn't needed yet
	// session made the choice; 0 if it isn't known (yet).
	session int64
	// since: sessions that were signed in to before that may be somebody else's. Unix milliseconds. Later ones are
	// the user's: whatever makes a choice, or the first key of it, ends the others.
	since int64
	// stored is everything that the store had when this was read.
	stored string
}

// Session is an API session that wants to use keys.
type Session struct {
	ID int64
	// SignedInAt is when its user signed in, in Unix milliseconds; 0 if that isn't known.
	SignedInAt int64
}

func newChoice(state passwordState) choice {
	id := make([]byte, 16)
	_, _ = rand.Read(id) // never fails
	return choice{state: state, id: hex.EncodeToString(id), since: time.Now().UnixMilli()}
}

// by returns c as made by a session. Those that are made of it, for another organization, have its sign-in time.
func (c choice) by(se Session) choice {
	c.session = se.ID
	if se.ID != 0 && se.SignedInAt != 0 {
		c.since = se.SignedInAt
	}
	return c
}

func (c choice) madeBy(session int64) bool { return session != 0 && c.session == session }

// knows reports whether a session is from after the choice, or made it.
func (c choice) knows(se Session) bool {
	return c.madeBy(se.ID) || se.SignedInAt != 0 && se.SignedInAt >= c.since
}

// mayAdd returns why a session can't add a key without a passphrase.
func (c choice) mayAdd(se Session) error {
	switch {
	case c.state == passwordForeign, c.state == passwordTaken && !c.madeBy(se.ID):
		return ErrPassphraseNeeded
	case !c.knows(se):
		return ErrOldSession
	}
	return nil
}

// known is how well a mark fits a user.
type known int

const (
	knownNot known = iota
	// knownPassword: but the second factor was changed behind the server's back.
	knownPassword
	knownAll
)

// find returns the choice that the store knows for u.
func (s *Service) find(ctx context.Context, u *users.User) (c choice, k known, err error) {
	marks, err := s.store.ForeignPassword(ctx, u.Username)
	if err != nil {
		return choice{}, knownNot, err
	}
	for _, m := range strings.Fields(marks) {
		was, password, second := readMark(m, u)
		if password && second {
			c, k = was, knownAll
			break
		}
		if password && k == knownNot {
			c, k = was, knownPassword
		}
	}
	c.stored = marks
	return c, k, nil
}

// unrecordedError is why it isn't stored that a password is foreign. It is nevertheless: so is any that isn't known.
type unrecordedError struct{ error }

func (e unrecordedError) Unwrap() error { return e.error }

// choiceOf returns the choice that is valid for u. Every change through the API marks it. A password without a mark is
// foreign until its owner changes it: it is from before there were marks, or was set behind the server's back (the
// command line, the user database).
func (s *Service) choiceOf(ctx context.Context, u *users.User) (choice, error) {
	for range 5 { // others may do the same
		c, k, err := s.find(ctx, u)
		if err != nil || k == knownAll || k == knownNot && u.Password == "" { // one without a password signs in as nobody else could
			return c, err
		}
		next := newChoice(passwordForeign)
		if k == knownPassword {
			next = newChoice(c.state)
		}
		// u may be from before a change that was marked already. One from here on changes what is stored.
		if err := s.unchanged(ctx, u); err != nil {
			return choice{}, err
		}
		next, ok, err := s.swap(ctx, u, c, next)
		if err != nil && k == knownNot {
			err = unrecordedError{err}
		}
		if err != nil || ok {
			return next, err
		}
	}
	return choice{}, ErrChanged
}

// unchanged fails if u isn't what is stored any more.
func (s *Service) unchanged(ctx context.Context, u *users.User) error {
	if s.events.User == nil {
		return nil
	}
	now, err := s.events.User(ctx, u.Username)
	if err == nil && (now == nil || now.Username != u.Username || now.Password != u.Password ||
		strings.TrimSpace(now.TotP) != strings.TrimSpace(u.TotP) || now.TwoFASendTo != u.TwoFASendTo) {
		err = ErrChanged
	}
	return err
}

// SignsIn must be called before u gets a session for a password. One that was set behind the server's back is known from
// then on, also if the one before is put back: the session stays. If this fails, the session must be one whose sign-in
// time isn't known (Session): it can't use keys without a passphrase.
func (s *Service) SignsIn(ctx context.Context, u *users.User) error {
	_, err := s.choiceOf(ctx, u)
	return err
}

// EndWithPassword returns which keys of u, in any organization, are still good but end if owner changes the password.
func (s *Service) EndWithPassword(ctx context.Context, u *users.User, owner users.Owner) (func(Key) bool, error) {
	now, err := s.choiceOf(ctx, u)
	if err != nil {
		return nil, err
	}
	change := &users.User{Password: "another"}
	ends := nextChoice(now, afterChange(u, change), change, owner, true, false).id != now.id
	return func(k Key) bool { return ends && !k.HasPassphrase && k.Choice == now.id }, nil
}

// Continue tells that the session to belongs to whoever the session from belonged to. from is 0 for the login that just
// changed the password of u.
func (s *Service) Continue(ctx context.Context, u *users.User, from, to int64) error {
	c, k, err := s.find(ctx, u)
	if err != nil || k != knownAll || c.session != from || from == 0 && c.state != passwordTaken {
		return err
	}
	next := c
	next.session = to
	_, err = s.replace(ctx, u, c, next)
	return err
}

// mark stores that c is the choice for u.
func (s *Service) mark(ctx context.Context, username string, c choice, u *users.User) error {
	return s.store.SetForeignPassword(ctx, username, newMark(c, u))
}

// swap stores that next is the choice for u, if the store still has what it had when now was read.
func (s *Service) swap(ctx context.Context, u *users.User, now, next choice) (_ choice, ok bool, err error) {
	next.stored = newMark(next, u)
	ok, err = s.store.SwapForeignPassword(ctx, u.Username, now.stored, next.stored)
	return next, ok, err
}

// replace is swap that fails if the store has something else.
func (s *Service) replace(ctx context.Context, u *users.User, now, next choice) (choice, error) {
	next, ok, err := s.swap(ctx, u, now, next)
	if err == nil && !ok {
		err = ErrChanged
	}
	return next, err
}

// markChange stores that next is the choice for changed, and what is known of current: the change may fail yet.
func (s *Service) markChange(ctx context.Context, current *users.User, now choice, changed *users.User, next choice) error {
	marks := newMark(next, changed)
	if now.id != "" {
		marks += " " + newMark(now, current)
	}
	return s.store.SetForeignPassword(ctx, current.Username, marks)
}

// OwnPasswordMark is what the store keeps for a user who chooses their password themselves now, outside of a session.
func OwnPasswordMark(u *users.User) string {
	return newMark(newChoice(passwordOwn), u)
}

// newMark binds c to the name, the password and the second factor of u without repeating them.
func newMark(c choice, u *users.User) string {
	return fmt.Sprintf("%d:%d:%d:%s:%s:%s", c.state, c.session, c.since, c.id,
		hex.EncodeToString(passwordDigest(c.id, u)), hex.EncodeToString(secondDigest(c.id, u)))
}

// readMark returns the choice in mark, and whether it is one for the name and password, and for the second factor of u.
func readMark(mark string, u *users.User) (c choice, password, second bool) {
	parts := strings.Split(mark, ":")
	if len(parts) != 6 || parts[3] == "" {
		return choice{}, false, false
	}
	state, err := strconv.Atoi(parts[0])
	if err != nil || state < int(passwordOwn) || state > int(passwordTaken) {
		return choice{}, false, false
	}
	c = choice{state: passwordState(state), id: parts[3]}
	var err2 error
	c.session, err = strconv.ParseInt(parts[1], 10, 64)
	c.since, err2 = strconv.ParseInt(parts[2], 10, 64)
	if err != nil || err2 != nil {
		return choice{}, false, false
	}
	is := func(digest string, want []byte) bool {
		got, err := hex.DecodeString(digest)
		return err == nil && subtle.ConstantTimeCompare(got, want) == 1
	}
	return c, is(parts[4], passwordDigest(c.id, u)), is(parts[5], secondDigest(c.id, u))
}

func secondDigest(salt string, u *users.User) []byte {
	mac := hmac.New(sha256.New, []byte(salt))
	fmt.Fprintf(mac, "%q %q", strings.TrimSpace(u.TotP), u.TwoFASendTo)
	return mac.Sum(nil)
}

// passwordDigest is slow for a password that is stored as it is, which file and database users may have: a fast digest
// would make it easy to guess for who reads only this database.
func passwordDigest(salt string, u *users.User) []byte {
	text := fmt.Appendf(nil, "%q %q", u.Username, u.Password)
	if u.Password != "" && !strings.HasPrefix(u.Password, "$2") {
		if key, err := scrypt.Key(text, []byte(salt), 1<<14, 8, 1, sha256.Size); err == nil {
			return key
		}
	}
	mac := hmac.New(sha256.New, []byte(salt))
	mac.Write(text)
	return mac.Sum(nil)
}

func checkLine(field, v string, limit int) error {
	if len(v) > limit {
		return badRequest("%s is too long: at most %d bytes", field, limit)
	}
	if !utf8.ValidString(v) || strings.ContainsFunc(v, unicode.IsControl) {
		return badRequest("%s must not contain control characters", field)
	}
	return nil
}

func cleanNames(name, login *string) error {
	*name, *login = strings.TrimSpace(*name), strings.TrimSpace(*login)
	if *name == "" {
		return badRequest("name is required")
	}
	if err := checkLine("name", *name, maxName); err != nil {
		return err
	}
	return checkLine("username", *login, maxLogin)
}

// Prepared is a checked key that can be added to several organizations.
type Prepared struct {
	key     Key
	private []byte // PEM, locked with the passphrase if there is one
}

// HasPassphrase reports whether the key is locked with a passphrase.
func (p *Prepared) HasPassphrase() bool { return p.key.HasPassphrase }

// String hides the private key.
func (p *Prepared) String() string { return "prepared ssh key " + p.key.Fingerprint }

// GoString is String.
func (p *Prepared) GoString() string { return p.String() }

// importing limits how many keys are read at a time: each may take a second of a CPU to unlock, as its author chooses.
var importing = make(chan struct{}, 2)

// Prepare checks in and generates the key if that is wanted. Its errors are 400s and never hold anything of the key,
// or that of ctx if it ends before it is the turn of an imported key.
func Prepare(ctx context.Context, username string, in Input) (*Prepared, error) {
	if err := cleanNames(&in.Name, &in.Login); err != nil {
		return nil, err
	}
	if len(in.Passphrase) > maxPassphrase {
		return nil, badRequest("the passphrase is too long: at most %d bytes", maxPassphrase)
	}
	var private any
	var locked []byte
	minimum := minPassphrase
	switch {
	case in.Generate && in.PrivateKey != "":
		return nil, badRequest("give either generate or private_key, not both")
	case in.Generate:
		_, key, err := ed25519.GenerateKey(rand.Reader)
		if err != nil {
			return nil, err
		}
		private = key
	default:
		select {
		case importing <- struct{}{}:
			defer func() { <-importing }()
		case <-ctx.Done():
			return nil, ctx.Err()
		}
		key, err := credentials.ParsePrivateKey(in.PrivateKey, in.Passphrase)
		if err != nil {
			return nil, err
		}
		if k, ok := key.Key.(*rsa.PrivateKey); ok && k.N.BitLen() < minRSABits {
			return nil, badRequest("this RSA key has only %d bits: use one with at least %d, or an Ed25519 key", k.N.BitLen(), minRSABits)
		}
		private, locked = key.Key, key.Locked
		if key.Passphrase != "" {
			minimum = 0 // it opens the key, whatever its length
		}
	}
	if in.Passphrase != "" && utf8.RuneCountInString(in.Passphrase) < minimum {
		return nil, badRequest("the passphrase is too short: at least %d characters", minPassphrase)
	}
	p, err := marshal(private, in.Passphrase, locked)
	if err != nil {
		return nil, err
	}
	comment := strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, username)
	p.key.PublicKey += " " + comment + " (Procy)"
	p.key.Name, p.key.Login, p.key.Default = in.Name, in.Login, in.Default
	p.key.CLI = in.Generate // an imported key may be in use elsewhere: opt in
	if in.CLI != nil {
		p.key.CLI = *in.CLI
	}
	return p, nil
}

// marshal writes a private key in the OpenSSH format, whatever it was read from, locked with passphrase if there is
// one: the older formats lock much weaker. locked is the key as it is already locked so, if it is: it may be locked
// better than it would be here.
func marshal(private any, passphrase string, locked []byte) (*Prepared, error) {
	switch k := private.(type) {
	case *ed25519.PrivateKey:
		private = *k
	case ed25519.PrivateKey, *rsa.PrivateKey, *ecdsa.PrivateKey:
	default:
		return nil, badRequest("this kind of key is not supported: use an RSA, ECDSA or Ed25519 key")
	}
	signer, err := ssh.NewSignerFromKey(private)
	if err != nil {
		return nil, badRequest("this kind of key is not supported: use an RSA, ECDSA or Ed25519 key")
	}
	if locked == nil {
		var block *pem.Block
		if passphrase == "" {
			block, err = ssh.MarshalPrivateKey(private, "")
		} else {
			block, err = ssh.MarshalPrivateKeyWithPassphrase(private, "", []byte(passphrase))
		}
		if err != nil {
			return nil, badRequest("this kind of key is not supported: use an RSA, ECDSA or Ed25519 key")
		}
		locked = pem.EncodeToMemory(block)
	}
	public := signer.PublicKey()
	return &Prepared{private: locked, key: Key{
		PublicKey:     strings.TrimSpace(string(ssh.MarshalAuthorizedKey(public))),
		Fingerprint:   ssh.FingerprintSHA256(public),
		HasPassphrase: passphrase != "",
	}}, nil
}

// storedSecret is the document that is encrypted. It says what it is, so that nothing else that is encrypted with the
// same key can be put in its place: a credential of a device or another SSH key.
type storedSecret struct {
	Purpose     string `json:"purpose"`     // secretPurpose
	Fingerprint string `json:"fingerprint"` // as in the record
	PrivateKey  string `json:"private_key"`
}

const secretPurpose = "personal-ssh-key" //nolint:gosec // G101: not a secret

// Add stores p for a user in the organization of ctx, encrypted with its key. session is the user's API session. Time
// may have passed since u was read: again returns the user as stored now, and fails if the session is over.
func (s *Service) Add(ctx context.Context, u *users.User, p *Prepared, session Session, again func(context.Context) (*users.User, error)) (*Key, error) {
	r := &Record{Key: p.key}
	if !p.key.HasPassphrase {
		c, err := s.claim(ctx, u, session)
		if err != nil {
			return nil, err
		}
		r.Choice = c.id
	}
	plain, err := json.Marshal(storedSecret{Purpose: secretPurpose, Fingerprint: p.key.Fingerprint, PrivateKey: string(p.private)}) //nolint:gosec // G117: encrypted below
	if err != nil {
		return nil, errors.New("the SSH key can't be encoded")
	}
	if r.Secret, err = s.vault.Encrypt(ctx, plain); err != nil {
		return nil, err
	}
	r.CreatedAt = s.now()
	r.UpdatedAt = r.CreatedAt
	if err := s.store.Insert(ctx, u.Username, r); err != nil {
		return nil, err
	}
	// Whoever ended the session, or changed how the user signs in, after the checks looks for keys after that. One of
	// the two finds the other.
	ctx, cancel := finish(ctx)
	defer cancel()
	now, err := again(ctx)
	if err == nil && (now == nil || now.Username != u.Username || now.Password != u.Password) {
		err = errSignedOut
	}
	if err == nil && !r.HasPassphrase {
		var c choice
		if c, err = s.choiceOf(ctx, now); err == nil && c.id != r.Choice {
			err = ErrPassphraseNeeded
		} else if err == nil {
			err = c.mayAdd(session)
		}
	}
	if err != nil {
		if _, gone := s.store.Delete(ctx, u.Username, r.ID); gone != nil {
			return nil, errors.Join(err, gone)
		}
		return nil, err
	}
	return &r.Key, nil
}

// Why a key without a passphrase can't be added (PassphraseReason).
const (
	// PassphraseForPassword: somebody else may know the password of the user.
	PassphraseForPassword = "password"
	// PassphraseForOldSession: the session is from before how the user signs in was changed.
	PassphraseForOldSession = "old_session"
)

// PassphraseReason returns why a session of u can't add a key without a passphrase now, "" if it can. It only reads:
// a password that nothing is known of is foreign (choiceOf).
func (s *Service) PassphraseReason(ctx context.Context, u *users.User, session Session) (string, error) {
	c, k, err := s.find(ctx, u)
	if err != nil {
		return "", err
	}
	if k == knownNot {
		if u.Password != "" {
			return PassphraseForPassword, nil
		}
		c = choice{} // one without a password signs in as nobody else could
	}
	switch err := c.mayAdd(session); {
	case errors.Is(err, ErrPassphraseNeeded):
		return PassphraseForPassword, nil
	case errors.Is(err, ErrOldSession):
		return PassphraseForOldSession, nil
	}
	return "", nil
}

// claim returns the choice for a key without a passphrase that session adds. Before the first one, the other sessions
// of the user end: one may be left of somebody who could sign in as them once.
func (s *Service) claim(ctx context.Context, u *users.User, session Session) (choice, error) {
	c, err := s.choiceOf(ctx, u)
	if err != nil {
		return c, err
	}
	// what can't be used any more isn't in the way of the same key
	if err := s.sweep(ctx, u.Username, c); err != nil {
		return c, err
	}
	if err := c.mayAdd(session); err != nil {
		return c, err
	}
	keys, err := s.store.List(ctx, u.Username)
	if err != nil || c.id != "" && slices.ContainsFunc(keys, func(k Key) bool { return !k.HasPassphrase && k.Choice == c.id }) {
		return c, err
	}
	next := c.by(session)
	if c.id == "" {
		next = newChoice(c.state).by(session)
	}
	if next, err = s.replace(ctx, u, c, next); err != nil {
		return c, err
	}
	return next, s.events.EndSessions(ctx, u.Username, session.ID)
}

// finish returns a context for steps that must be made although the request may be over.
func finish(ctx context.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.WithoutCancel(ctx), finishTimeout)
}

// List returns the keys of a user, the default first.
func (s *Service) List(ctx context.Context, username string) ([]Key, error) {
	return s.store.List(ctx, username)
}

// Get returns a key of a user.
func (s *Service) Get(ctx context.Context, username string, id int64) (*Key, error) {
	r, err := s.store.Get(ctx, username, id)
	if err != nil {
		return nil, err
	}
	if r == nil {
		return nil, ErrNotFound
	}
	return &r.Key, nil
}

// Update changes the name, login and CLI of a key, and makes it the default if c says so.
func (s *Service) Update(ctx context.Context, username string, id int64, c Change) (*Key, error) {
	if err := cleanNames(&c.Name, &c.Login); err != nil {
		return nil, err
	}
	var cli bool
	if c.CLI != nil {
		cli = *c.CLI
	} else {
		k, err := s.Get(ctx, username, id)
		if err != nil {
			return nil, err
		}
		cli = k.CLI
	}
	ok, err := s.store.Update(ctx, username, &Key{ID: id, Name: c.Name, Login: c.Login, Default: c.Default, CLI: cli, UpdatedAt: s.now()})
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, ErrNotFound
	}
	return s.Get(ctx, username, id)
}

// Delete deletes a key and returns what it was.
func (s *Service) Delete(ctx context.Context, username string, id int64) (*Key, error) {
	k, err := s.Get(ctx, username, id)
	if err != nil {
		return nil, err
	}
	ok, err := s.store.Delete(ctx, username, id)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, ErrNotFound
	}
	return k, nil
}

// Locked reports whether the keys can't be used because the vault is locked.
func (s *Service) Locked(ctx context.Context) bool { return s.vault.IsLocked(ctx) }

// PrivateKey returns the private half of a key as PEM, still locked with the passphrase if it has one, to sign in to a
// device with. It must never leave the process.
func (s *Service) PrivateKey(ctx context.Context, username string, id int64) ([]byte, error) {
	r, err := s.store.Get(ctx, username, id)
	if err != nil {
		return nil, err
	}
	if r == nil {
		return nil, ErrNotFound
	}
	plain, err := s.vault.Decrypt(ctx, r.Secret)
	if err != nil {
		return nil, err
	}
	var doc storedSecret
	if json.Unmarshal(plain, &doc) != nil || doc.Purpose != secretPurpose || doc.Fingerprint != r.Fingerprint {
		// the error of Unmarshal may quote the document
		return nil, errors.New("the stored SSH key can't be read")
	}
	return []byte(doc.PrivateKey), nil
}

// Check deletes the keys of u without a passphrase that are from before the last change of how u signs in, by somebody
// else or by another session (see choice). Call it before the keys are shown.
func (s *Service) Check(ctx context.Context, u *users.User) error {
	keys, err := s.store.List(ctx, u.Username)
	if err != nil || !slices.ContainsFunc(keys, func(k Key) bool { return !k.HasPassphrase }) {
		return err
	}
	c, err := s.choiceOf(ctx, u)
	if err != nil {
		return err
	}
	return s.sweep(ctx, u.Username, c)
}

// sweep deletes the keys without a passphrase that aren't from the time of c.
func (s *Service) sweep(ctx context.Context, username string, c choice) error {
	gone, err := s.store.DeleteUnlocked(ctx, username, c.id)
	return s.removed(ctx, username, gone, ReasonSignInChanged, err)
}

// Use records that a key is about to sign, and fails if the user doesn't have it any more, or if it has no passphrase
// and may not be used by session. This is the check that counts.
func (s *Service) Use(ctx context.Context, u *users.User, id int64, session Session) error {
	r, err := s.store.Get(ctx, u.Username, id)
	if err != nil {
		return err
	}
	if r == nil {
		return ErrNotFound
	}
	if !r.HasPassphrase {
		c, err := s.choiceOf(ctx, u)
		switch {
		case err != nil:
			return err
		case c.state == passwordForeign || c.id == "" || r.Choice != c.id:
			return errors.Join(ErrNotFound, s.sweep(ctx, u.Username, c))
		case !c.knows(session):
			return ErrOldSession
		}
	}
	ok, err := s.store.Touch(ctx, u.Username, id, s.now())
	if err == nil && !ok {
		err = ErrNotFound
	}
	return err
}

// LastLogin returns the username that the user last chose to sign in with at t.
func (s *Service) LastLogin(ctx context.Context, username string, t Target) (string, error) {
	return s.store.LastLogin(ctx, username, t)
}

// SetLastLogin remembers it.
func (s *Service) SetLastLogin(ctx context.Context, username string, t Target, login string) error {
	if checkLine("username", login, maxLogin) != nil {
		return nil
	}
	return s.store.SetLastLogin(ctx, username, t, login)
}

// Reasons for which keys are deleted to protect them.
const (
	ReasonSignInChanged = "sign_in_changed"
	ReasonUserDeleted   = "user_deleted"
	ReasonNameReused    = "name_reused"
)

// Protect ends the keys without a passphrase of a user in every organization, because somebody else changes how the
// user signs in and could now sign in as them. It must succeed before that change is made.
func (s *Service) Protect(ctx context.Context, u *users.User) error {
	c, err := s.choiceOf(ctx, u)
	if err != nil {
		return err
	}
	next, err := s.replace(ctx, u, c, newChoice(c.state))
	if err != nil {
		return err
	}
	return s.sweep(ctx, u.Username, next)
}

func (s *Service) deleteAll(ctx context.Context, username, reason string) error {
	gone, err := s.store.DeleteAll(ctx, username)
	return s.removed(ctx, username, gone, reason, err)
}

func (s *Service) removed(ctx context.Context, username string, gone []Key, reason string, err error) error {
	if err != nil {
		return fmt.Errorf("delete the SSH keys of %q: %w", username, err)
	}
	if len(gone) > 0 {
		s.events.Removed(ctx, username, gone, reason)
	}
	return nil
}

var _ users.Guard = (*Service)(nil)

// BeforeAdd implements users.Guard: a new user never gets what an earlier one of the same name left, and the earlier
// one isn't signed in as the new one.
func (s *Service) BeforeAdd(ctx context.Context, username string) error {
	if err := s.events.EndAccess(ctx, username, false); err != nil {
		return err
	}
	return s.deleteAll(ctx, username, ReasonNameReused)
}

// AfterAdd implements users.Guard.
func (s *Service) AfterAdd(ctx context.Context, u *users.User) error {
	if u.Password == "" {
		return nil
	}
	state := passwordForeign
	if _, owner := users.OwnerOf(ctx); owner {
		state = passwordOwn
	}
	return s.mark(ctx, u.Username, newChoice(state), u)
}

// BeforeUpdate implements users.Guard. It marks what the user will be like; the keys from before are useless as soon as
// that is stored.
func (s *Service) BeforeUpdate(ctx context.Context, current, change *users.User) error {
	owner, own := users.OwnerOf(ctx)
	if own {
		if owner.Password != "" && owner.Password != current.Password {
			return errors2.APIError{Message: "the password was changed meanwhile", HTTPStatus: http.StatusUnauthorized}
		}
		if err := s.checkSession(ctx, owner); err != nil {
			return err
		}
	}
	renamed := change.Username != "" && change.Username != current.Username
	if renamed {
		if err := s.BeforeAdd(ctx, change.Username); err != nil {
			return err
		}
	}
	// probably a password that an administrator made, and the user never changed
	kept := !own && change.PasswordExpired != nil && !*change.PasswordExpired && current.PasswordExpired != nil &&
		*current.PasswordExpired && current.Password != ""
	if !decidesSignIn(current, change) && !kept {
		return nil
	}
	now, err := s.choiceOf(ctx, current)
	if unrecorded := (unrecordedError{}); errors.As(err, &unrecorded) {
		// Nor would the change be, after which it isn't known either. No key depends on it, and somebody who has to
		// change their password could never sign in.
		s.events.Unrecorded(ctx, current.Username, err)
		if own {
			return s.checkSession(ctx, owner)
		}
		return nil
	}
	if err != nil {
		return err
	}
	after := afterChange(current, change)
	if err := s.markChange(ctx, current, now, after, nextChoice(now, after, change, owner, own, renamed || kept)); err != nil || !own {
		return err
	}
	// Again: whoever chose a password meanwhile ended this session.
	return s.checkSession(ctx, owner)
}

// nextChoice is the choice after change, which makes the user after. handed: the account with its password may be
// somebody else's now, also if its owner made the change.
func nextChoice(now choice, after, change *users.User, owner users.Owner, own, handed bool) choice {
	session := Session{ID: owner.SessionID, SignedInAt: owner.SignedInAt}
	switch {
	case after.Password == "": // nobody knows a password, but the name or the second factor changed
		if own && !handed && now.id != "" {
			return now
		}
		return newChoice(passwordOwn)
	case handed, !own && change.Password != "":
		return newChoice(passwordForeign)
	case !own: // only the second factor
		return newChoice(now.state)
	case now.id == "": // the first password
		return newChoice(passwordOwn).by(session)
	case change.Password == "", now.state == passwordOwn, now.state == passwordTaken && now.madeBy(owner.SessionID) && owner.WithPassword:
		return now
	case owner.WithPassword:
		return newChoice(passwordTaken).by(session)
	}
	return newChoice(passwordOwn).by(session)
}

// afterChange returns what u is like after change, as far as it decides who can sign in.
func afterChange(u, change *users.User) *users.User {
	after := *u
	for _, f := range []struct {
		to   *string
		from string
	}{{&after.Username, change.Username}, {&after.Password, change.Password}, {&after.TotP, change.TotP}, {&after.TwoFASendTo, change.TwoFASendTo}} {
		if f.from != "" {
			*f.to = f.from
		}
	}
	return &after
}

// checkSession fails if the session of owner is over: it may have been somebody else's.
func (s *Service) checkSession(ctx context.Context, owner users.Owner) error {
	if owner.SessionID == 0 {
		return nil
	}
	ended, err := s.events.SessionEnded(ctx, owner.SessionID)
	if err == nil && ended {
		err = errSignedOut
	}
	return err
}

// decidesSignIn reports whether a change decides who can sign in as the user. OIDC finds a login by its name, so a new
// name does too.
func decidesSignIn(current, change *users.User) bool {
	after := afterChange(current, change) // clients send back what they have read
	return change.Password != "" || change.TotP != "" || after.TwoFASendTo != current.TwoFASendTo ||
		after.Username != current.Username
}

// AfterUpdate implements users.Guard.
func (s *Service) AfterUpdate(ctx context.Context, current, change *users.User) error {
	ctx, cancel := finish(ctx) // the change is stored: what it needs must not depend on who waits for the answer
	defer cancel()
	after := afterChange(current, change)
	renamed := after.Username != current.Username
	if renamed {
		if err := s.store.Rename(ctx, current.Username, after.Username); err != nil {
			return err
		}
		if err := s.events.EndAccess(ctx, current.Username, true); err != nil {
			return err
		}
	}
	if owner, own := users.OwnerOf(ctx); own && change.Password != "" && !renamed {
		if was, k, err := s.find(ctx, current); err != nil || k == knownNot && current.Password != "" || k != knownNot && was.state != passwordOwn {
			// who set the old password may have signed in with it
			if err := errors.Join(err, s.events.EndSessions(ctx, current.Username, owner.SessionID)); err != nil {
				return err
			}
		}
	}
	return s.Check(ctx, after)
}

var _ users.PasswordRemovalGuard = (*Service)(nil)

// errRemoveWithOIDC refuses the removal of a password by a session that signed in with it: whoever chose it may have.
var errRemoveWithOIDC = errors2.APIError{
	Message:    "sign in with single sign-on to remove your password",
	HTTPStatus: http.StatusForbidden,
}

// withoutPassword returns what u is like without its password.
func withoutPassword(u *users.User) *users.User {
	after := *u
	after.Password = ""
	after.PasswordExpired = nil
	return &after
}

// BeforeRemovePassword implements users.PasswordRemovalGuard. Its owner, signed in through OIDC, is the only one who
// can sign in as the user from now on: keys without a passphrase that the session adds are theirs alone. Those of a
// password that was the user's own stay.
func (s *Service) BeforeRemovePassword(ctx context.Context, current *users.User) error {
	owner, own := users.OwnerOf(ctx)
	if !own || owner.WithPassword || owner.SessionID == 0 {
		return errRemoveWithOIDC
	}
	if err := s.checkSession(ctx, owner); err != nil {
		return err
	}
	now, err := s.choiceOf(ctx, current)
	if err != nil {
		return err
	}
	next := now
	if now.state != passwordOwn || now.id == "" {
		next = newChoice(passwordOwn).by(Session{ID: owner.SessionID, SignedInAt: owner.SignedInAt})
	}
	if err := s.markChange(ctx, current, now, withoutPassword(current), next); err != nil {
		return err
	}
	// Again: whoever chose a password meanwhile ended this session.
	return s.checkSession(ctx, owner)
}

// AfterRemovePassword implements users.PasswordRemovalGuard. Who set a password that wasn't the user's own may have
// signed in with it: the other sessions end.
func (s *Service) AfterRemovePassword(ctx context.Context, current *users.User) error {
	ctx, cancel := finish(ctx) // the change is stored: what it needs must not depend on who waits for the answer
	defer cancel()
	owner, _ := users.OwnerOf(ctx)
	if was, k, err := s.find(ctx, current); err != nil || k == knownNot || was.state != passwordOwn {
		if err := errors.Join(err, s.events.EndSessions(ctx, current.Username, owner.SessionID)); err != nil {
			return err
		}
	}
	return s.Check(ctx, withoutPassword(current))
}

// BeforeDelete implements users.Guard.
func (s *Service) BeforeDelete(ctx context.Context, username string) error {
	if err := s.events.EndAccess(ctx, username, true); err != nil {
		return err
	}
	return s.deleteAll(ctx, username, ReasonUserDeleted)
}
