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

// ErrPassphraseNeeded is returned by CheckUnlocked.
var ErrPassphraseNeeded = errors2.APIError{
	Message: "somebody else may know the password of your account and could sign in as you, so an SSH key without " +
		"a passphrase would not be yours alone: give the key a passphrase. If you can change your password, you can also " +
		"do that first and add the key before you sign out",
	HTTPStatus: http.StatusConflict,
}

var errSignedOut = errors2.APIError{Message: "you were signed out", HTTPStatus: http.StatusUnauthorized}

// CheckUnlocked refuses keys without a passphrase for a user as whom somebody else may be able to sign in, because they
// set the current password. session is the user's API session.
func (s *Service) CheckUnlocked(ctx context.Context, u *users.User, session int64) error {
	by, err := s.passwordOf(ctx, u)
	if err != nil {
		return err
	}
	if by.state == passwordOwn || by.state == passwordTaken && by.session != 0 && by.session == session {
		return nil
	}
	return ErrPassphraseNeeded
}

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

// choice is who chose a password.
type choice struct {
	state   passwordState
	session int64 // of passwordTaken; 0 if it isn't known yet
}

// passwordOf returns whose the current password of u is. Every change through the API marks it. One without a mark is
// foreign until its owner changes it: it is from before there were marks, or was set behind the server's back (the
// command line, the user database). Keys that are stored without a passphrase then go.
func (s *Service) passwordOf(ctx context.Context, u *users.User) (choice, error) {
	if u.Password == "" { // signs in without one
		return choice{}, nil
	}
	marks, err := s.store.ForeignPassword(ctx, u.Username)
	if err != nil {
		return choice{}, err
	}
	for _, m := range strings.Fields(marks) {
		if by, ok := readPasswordMark(m, u.Password); ok {
			return by, nil
		}
	}
	by := choice{state: passwordForeign}
	if err := s.store.SetForeignPassword(ctx, u.Username, passwordMark(by, u.Password)); err != nil {
		return choice{}, err
	}
	return by, s.Protect(ctx, u.Username)
}

// Continue tells that the session to belongs to whoever the session from belonged to. from is 0 for the login that just
// changed the password, whose stored hash is in u.
func (s *Service) Continue(ctx context.Context, u *users.User, from, to int64) error {
	if u.Password == "" {
		return nil
	}
	by, err := s.passwordOf(ctx, u)
	if err != nil || by.state != passwordTaken || by.session != from {
		return err
	}
	by.session = to
	return s.store.SetForeignPassword(ctx, u.Username, passwordMark(by, u.Password))
}

// markPassword remembers who chose the password with this hash, and what is known of the current one of u, if any:
// the change may fail yet.
func (s *Service) markPassword(ctx context.Context, u *users.User, hash string, by choice) error {
	marks := passwordMark(by, hash)
	if u.Password != "" && u.Password != hash {
		now, err := s.passwordOf(ctx, u)
		if err != nil {
			return err
		}
		marks = passwordMark(now, u.Password) + " " + marks
	}
	return s.store.SetForeignPassword(ctx, u.Username, marks)
}

// OwnPasswordMark is what the store keeps of a password that its owner chose, given as its stored hash.
func OwnPasswordMark(hash string) string { return passwordMark(choice{}, hash) }

// passwordMark names a stored password hash without repeating it.
func passwordMark(by choice, hash string) string {
	salt := make([]byte, 16)
	_, _ = rand.Read(salt) // never fails
	return fmt.Sprintf("%d:%d:%s:%s", by.state, by.session, hex.EncodeToString(salt), hex.EncodeToString(passwordDigest(salt, hash)))
}

// readPasswordMark returns what mark says, if it is one of the password with this hash.
func readPasswordMark(mark, hash string) (choice, bool) {
	parts := strings.Split(mark, ":")
	if len(parts) != 4 {
		return choice{}, false
	}
	state, err := strconv.Atoi(parts[0])
	if err != nil || state < int(passwordOwn) || state > int(passwordTaken) {
		return choice{}, false
	}
	session, err := strconv.ParseInt(parts[1], 10, 64)
	if err != nil {
		return choice{}, false
	}
	salt, err := hex.DecodeString(parts[2])
	if err != nil {
		return choice{}, false
	}
	digest, err := hex.DecodeString(parts[3])
	return choice{passwordState(state), session}, err == nil && subtle.ConstantTimeCompare(digest, passwordDigest(salt, hash)) == 1
}

// passwordDigest is slow for a password that is stored as it is, which file and database users may have: a fast digest
// would make it easy to guess for who reads only this database.
func passwordDigest(salt []byte, hash string) []byte {
	if !strings.HasPrefix(hash, "$2") {
		if key, err := scrypt.Key([]byte(hash), salt, 1<<14, 8, 1, sha256.Size); err == nil {
			return key
		}
	}
	mac := hmac.New(sha256.New, salt)
	mac.Write([]byte(hash))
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

// Add stores p for a user in the organization of ctx, encrypted with its key. session is as in CheckUnlocked.
func (s *Service) Add(ctx context.Context, u *users.User, p *Prepared, session int64) (*Key, error) {
	if !p.key.HasPassphrase {
		if err := s.CheckUnlocked(ctx, u, session); err != nil {
			return nil, err
		}
	}
	plain, err := json.Marshal(storedSecret{Purpose: secretPurpose, Fingerprint: p.key.Fingerprint, PrivateKey: string(p.private)}) //nolint:gosec // G117: encrypted below
	if err != nil {
		return nil, errors.New("the SSH key can't be encoded")
	}
	r := &Record{Key: p.key}
	if r.Secret, err = s.vault.Encrypt(ctx, plain); err != nil {
		return nil, err
	}
	r.CreatedAt = s.now()
	r.UpdatedAt = r.CreatedAt
	if err := s.store.Insert(ctx, u.Username, r); err != nil {
		return nil, err
	}
	return &r.Key, nil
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

// Update changes the name and login of a key, and makes it the default if c says so.
func (s *Service) Update(ctx context.Context, username string, id int64, c Change) (*Key, error) {
	if err := cleanNames(&c.Name, &c.Login); err != nil {
		return nil, err
	}
	ok, err := s.store.Update(ctx, username, &Key{ID: id, Name: c.Name, Login: c.Login, Default: c.Default, UpdatedAt: s.now()})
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

// CheckPassword deletes the keys without a passphrase of u if somebody else changed the password of u and the service
// wasn't told. Call it before the keys are used.
func (s *Service) CheckPassword(ctx context.Context, u *users.User) error {
	by, err := s.passwordOf(ctx, u)
	if err == nil && by.state == passwordForeign {
		err = s.Protect(ctx, u.Username)
	}
	return err
}

// Use records that a key is about to sign, and fails if the user doesn't have it any more.
func (s *Service) Use(ctx context.Context, u *users.User, id int64) error {
	if err := s.CheckPassword(ctx, u); err != nil {
		return err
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

// Protect deletes the keys without a passphrase of a user, because somebody else changes how the user signs in and
// could now sign in as them. It must succeed before that change is made.
func (s *Service) Protect(ctx context.Context, username string) error {
	return s.deleteAll(ctx, username, true, ReasonSignInChanged)
}

func (s *Service) deleteAll(ctx context.Context, username string, onlyUnlocked bool, reason string) error {
	gone, err := s.store.DeleteAll(ctx, username, onlyUnlocked)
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
	return s.deleteAll(ctx, username, false, ReasonNameReused)
}

// AfterAdd implements users.Guard.
func (s *Service) AfterAdd(ctx context.Context, u *users.User) error {
	if u.Password == "" {
		return nil
	}
	by := choice{state: passwordForeign}
	if _, owner := users.OwnerOf(ctx); owner {
		by = choice{}
	}
	return s.markPassword(ctx, u, u.Password, by)
}

// BeforeUpdate implements users.Guard.
func (s *Service) BeforeUpdate(ctx context.Context, current, change *users.User) error {
	owner, own := users.OwnerOf(ctx)
	if own {
		if err := s.beforeOwnUpdate(ctx, owner, current, change); err != nil {
			return err
		}
	}
	if change.Username != "" && change.Username != current.Username {
		if err := s.BeforeAdd(ctx, change.Username); err != nil {
			return err
		}
	}
	if own {
		return nil
	}
	switch {
	case change.Password != "":
		if err := s.markPassword(ctx, current, change.Password, choice{state: passwordForeign}); err != nil {
			return err
		}
	case change.PasswordExpired != nil && !*change.PasswordExpired && current.PasswordExpired != nil && *current.PasswordExpired && current.Password != "":
		// probably one that an administrator made, and the user never changed
		if err := s.markPassword(ctx, current, current.Password, choice{state: passwordForeign}); err != nil {
			return err
		}
	}
	if decidesSignIn(current, change) {
		return s.Protect(ctx, current.Username)
	}
	return nil
}

// beforeOwnUpdate is BeforeUpdate for a change that the user makes, or somebody who is signed in as them.
func (s *Service) beforeOwnUpdate(ctx context.Context, owner users.Owner, current, change *users.User) error {
	if owner.Password != "" && owner.Password != current.Password {
		return errors2.APIError{Message: "the password was changed meanwhile", HTTPStatus: http.StatusUnauthorized}
	}
	if err := s.checkSession(ctx, owner); err != nil || change.Password == "" {
		return err
	}
	by, err := s.passwordOf(ctx, current)
	if err != nil {
		return err
	}
	if by.state == passwordForeign {
		// one that was stored while somebody set the password
		if err := s.Protect(ctx, current.Username); err != nil {
			return err
		}
	}
	if by.state != passwordOwn && owner.WithPassword {
		by = choice{passwordTaken, owner.SessionID}
	} else {
		by = choice{}
	}
	if err := s.markPassword(ctx, current, change.Password, by); err != nil {
		return err
	}
	// Again: whoever chose a password meanwhile ended this session, and may have stored keys since.
	return s.checkSession(ctx, owner)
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
	return change.Password != "" || change.TotP != "" || change.TwoFASendTo != "" ||
		change.Username != "" && change.Username != current.Username
}

// AfterUpdate implements users.Guard.
func (s *Service) AfterUpdate(ctx context.Context, current, change *users.User) error {
	username := current.Username
	if change.Username != "" && change.Username != username {
		username = change.Username
		if err := s.store.Rename(ctx, current.Username, username); err != nil {
			return err
		}
		if err := s.events.EndAccess(ctx, current.Username, true); err != nil {
			return err
		}
	}
	owner, ok := users.OwnerOf(ctx)
	if !ok {
		if decidesSignIn(current, change) {
			return s.Protect(ctx, username) // again, for a key added while the change was made
		}
		return nil
	}
	if change.Password == "" {
		return nil
	}
	was := *current
	was.Username = username
	if by, err := s.passwordOf(ctx, &was); err != nil || by.state == passwordOwn {
		return err
	}
	// who set the old password may have signed in with it
	return s.events.EndSessions(ctx, username, owner.SessionID)
}

// BeforeDelete implements users.Guard.
func (s *Service) BeforeDelete(ctx context.Context, username string) error {
	if err := s.events.EndAccess(ctx, username, true); err != nil {
		return err
	}
	return s.deleteAll(ctx, username, false, ReasonUserDeleted)
}
