package credentials

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"time"

	errors2 "github.com/pohcee/procy-server/server/api/errors"
	"github.com/pohcee/procy-server/server/vault"
)

// User is who uses or manages credentials. Access to the device and the permissions (tunnels, vault) are the caller's
// to check; the service checks the group of a credential.
type User interface {
	GetUsername() string
	GetGroups() []string
}

// Vault is what the service needs of the vault (*vault.Manager).
type Vault interface {
	// Encrypt and Decrypt use the key of the tenant and fail when the vault is locked or not set up.
	Encrypt(ctx context.Context, plain []byte) (string, error)
	Decrypt(ctx context.Context, encoded string) ([]byte, error)
	// GetByKey and ClientIDsWithKey find nothing in a vault that was never set up.
	GetByKey(ctx context.Context, key, clientID string, user vault.UserDataProvider) (vault.StoredValue, bool, error)
	ClientIDsWithKey(ctx context.Context, keys ...string) ([]string, error)
}

var _ Vault = (*vault.Manager)(nil)

// ErrNotFound is returned for a credential that doesn't exist or whose group the user isn't in.
var ErrNotFound = errors2.APIError{
	Message:    "credential not found",
	HTTPStatus: http.StatusNotFound,
}

// Service manages the credentials of devices. A credential with a required group exists only for the members of the
// group: everyone else gets ErrNotFound. Only what needs a secret needs an unlocked vault.
type Service struct {
	store Store
	vault Vault
	now   func() time.Time
}

// NewService returns a service that keeps credentials in store, their secrets encrypted with v's key.
func NewService(store Store, v Vault) *Service {
	return &Service{store: store, vault: v, now: func() time.Time { return time.Now().UTC().Truncate(time.Second) }}
}

func visible(c Credential, u User) bool {
	return c.RequiredGroup == "" || slices.Contains(u.GetGroups(), c.RequiredGroup)
}

// List returns the credentials of a device that u may use, defaults first.
func (s *Service) List(ctx context.Context, clientID string, u User) ([]Credential, error) {
	recs, err := s.store.List(ctx, clientID)
	if err != nil {
		return nil, err
	}
	res := make([]Credential, 0, len(recs))
	for _, r := range recs {
		if visible(r.Credential, u) {
			res = append(res, r.Credential)
		}
	}
	return res, nil
}

func (s *Service) get(ctx context.Context, clientID string, id int64, u User) (*Record, error) {
	r, err := s.store.Get(ctx, clientID, id)
	if err != nil {
		return nil, err
	}
	if r == nil || !visible(r.Credential, u) {
		return nil, ErrNotFound
	}
	return r, nil
}

// Create adds a credential to a device.
func (s *Service) Create(ctx context.Context, clientID string, in Input, u User) (*Credential, error) {
	in, err := in.clean()
	if err != nil {
		return nil, err
	}
	if in.SecretKind == "" && !in.hasSecret() {
		in.SecretKind = SecretNone
	}
	now := s.now()
	r := &Record{Credential: Credential{ClientID: clientID, Type: in.Type, CreatedAt: now, CreatedBy: u.GetUsername()}}
	s.apply(r, in, u, now)
	if err := s.setSecret(ctx, r, in); err != nil {
		return nil, err
	}
	if err := s.store.Insert(ctx, r); err != nil {
		return nil, err
	}
	return &r.Credential, nil
}

// Update replaces everything of a credential but its type, and its secret only when in.SecretKind is given. A default
// credential stays the default until another one becomes it.
func (s *Service) Update(ctx context.Context, clientID string, id int64, in Input, u User) (*Credential, error) {
	r, err := s.get(ctx, clientID, id, u)
	if err != nil {
		return nil, err
	}
	if in.Type == "" {
		in.Type = r.Type
	}
	if in.Type != r.Type {
		return nil, badRequest("the type of a credential can't be changed: add a new one")
	}
	if in, err = in.clean(); err != nil {
		return nil, err
	}
	s.apply(r, in, u, s.now())
	withSecret := in.SecretKind != "" || in.hasSecret()
	if withSecret {
		if err := s.setSecret(ctx, r, in); err != nil {
			return nil, err
		}
	}
	ok, err := s.store.Update(ctx, r, withSecret)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, ErrNotFound
	}
	// as stored: whether it is the default, and the secret it has, may have changed meanwhile
	if r, err = s.store.Get(ctx, clientID, id); err != nil {
		return nil, err
	}
	if r == nil {
		return nil, ErrNotFound
	}
	return &r.Credential, nil
}

// apply sets what both Create and Update take from in, which was cleaned.
func (s *Service) apply(r *Record, in Input, u User, now time.Time) {
	r.Username, r.Domain, r.Label = in.Username, in.Domain, in.Label
	r.Default, r.RequiredGroup, r.Settings = in.Default, in.RequiredGroup, in.Settings
	r.UpdatedAt, r.UpdatedBy = now, u.GetUsername()
}

// Delete deletes a credential and returns what it was.
func (s *Service) Delete(ctx context.Context, clientID string, id int64, u User) (*Credential, error) {
	r, err := s.get(ctx, clientID, id, u)
	if err != nil {
		return nil, err
	}
	ok, err := s.store.Delete(ctx, clientID, id)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, ErrNotFound
	}
	return &r.Credential, nil
}

// Reveal returns the password of a credential. A private key is never shown.
func (s *Service) Reveal(ctx context.Context, clientID string, id int64, u User) (string, error) {
	r, err := s.get(ctx, clientID, id, u)
	if err != nil {
		return "", err
	}
	switch r.SecretKind {
	case SecretPassword:
	case SecretPrivateKey:
		return "", badRequest("a private key can be replaced but not shown")
	default:
		return "", badRequest("this credential has no password")
	}
	secret, err := s.secret(ctx, r)
	if err != nil {
		return "", err
	}
	return secret.Password, nil
}

// Use returns a credential with its secret (an empty one without), to sign in to its Address and nowhere else.
func (s *Service) Use(ctx context.Context, clientID string, id int64, u User) (*Credential, *Secret, error) {
	r, err := s.get(ctx, clientID, id, u)
	if err != nil {
		return nil, nil, err
	}
	secret, err := s.secret(ctx, r)
	if err != nil {
		return nil, nil, err
	}
	return &r.Credential, secret, nil
}

// UseForDevice returns a credential with its secret for the device itself to sign in with — a cloud storage copy of a
// shared drive, which the device reads with this credential — whatever group the credential requires: an
// administrator who could use it chose it for the copy (Get first, with that administrator). ErrNotFound when the
// device has no such credential.
func (s *Service) UseForDevice(ctx context.Context, clientID string, id int64) (*Credential, *Secret, error) {
	r, err := s.store.Get(ctx, clientID, id)
	if err != nil {
		return nil, nil, err
	}
	if r == nil {
		return nil, nil, ErrNotFound
	}
	secret, err := s.secret(ctx, r)
	if err != nil {
		return nil, nil, err
	}
	return &r.Credential, secret, nil
}

// Get returns a credential of a device that u may use, without its secret.
func (s *Service) Get(ctx context.Context, clientID string, id int64, u User) (*Credential, error) {
	r, err := s.get(ctx, clientID, id, u)
	if err != nil {
		return nil, err
	}
	return &r.Credential, nil
}

// storedSecret is the document that is encrypted. Secret itself can't be marshaled, on purpose.
type storedSecret struct {
	Password   string `json:"password,omitempty"`
	PrivateKey string `json:"private_key,omitempty"`
	Passphrase string `json:"passphrase,omitempty"`
}

func (in Input) hasSecret() bool {
	return in.Password != "" || in.PrivateKey != "" || in.Passphrase != ""
}

// setSecret checks and encrypts the secret of in into r. A secret that is wrong is refused before the vault is
// needed.
func (s *Service) setSecret(ctx context.Context, r *Record, in Input) error {
	r.SecretKind, r.Secret, r.HasPassphrase, r.Fingerprint = in.SecretKind, "", false, ""
	var doc storedSecret
	switch in.SecretKind {
	case SecretNone:
		if in.hasSecret() {
			return badRequest(`secret_kind "none" takes no password, private_key or passphrase`)
		}
		return nil
	case SecretPassword:
		if in.PrivateKey != "" || in.Passphrase != "" {
			return badRequest(`secret_kind "password" takes no private_key or passphrase`)
		}
		if in.Password == "" {
			return badRequest("password is required")
		}
		if len(in.Password) > maxPassword {
			return badRequest("password is too long: at most %d bytes", maxPassword)
		}
		doc.Password = in.Password
	case SecretPrivateKey:
		if r.Type != TypeSSH {
			return badRequest("a private key is only for type ssh")
		}
		if in.Password != "" {
			return badRequest(`secret_kind "private_key" takes no password, but a passphrase`)
		}
		key, err := parsePrivateKey(in.PrivateKey, in.Passphrase)
		if err != nil {
			return err
		}
		doc.PrivateKey, doc.Passphrase = string(key.pem), key.passphrase
		r.HasPassphrase, r.Fingerprint = key.passphrase != "", key.fingerprint
	default:
		return badRequest(`secret_kind must be "none", "password" or "private_key"`)
	}
	return s.encrypt(ctx, r, doc)
}

func (s *Service) encrypt(ctx context.Context, r *Record, doc storedSecret) error {
	plain, err := json.Marshal(doc) //nolint:gosec // G117: encrypted below
	if err != nil {
		return errors.New("credential secret can't be encoded")
	}
	r.Secret, err = s.vault.Encrypt(ctx, plain)
	return err
}

func (s *Service) secret(ctx context.Context, r *Record) (*Secret, error) {
	if r.SecretKind == SecretNone {
		return &Secret{}, nil
	}
	plain, err := s.vault.Decrypt(ctx, r.Secret)
	if err != nil {
		return nil, err
	}
	var doc storedSecret
	if json.Unmarshal(plain, &doc) != nil { // its error may quote the document
		return nil, errors.New("the stored secret of the credential can't be read")
	}
	res := &Secret{Password: doc.Password, Passphrase: doc.Passphrase}
	if doc.PrivateKey != "" {
		res.PrivateKey = []byte(doc.PrivateKey)
	}
	return res, nil
}
