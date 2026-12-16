package credentials

import (
	"context"
	"errors"
	"strings"

	"github.com/pohcee/procy-server/server/vault"
)

// The vault entries of a device that were its sign-in details before credentials.
const (
	legacyUser     = "ssh-user"
	legacyPassword = "ssh-pass" //nolint:gosec // G101: the name of the entry
)

// Sources of SSHUsername.
const (
	SourceCredential = "credential"
	SourceLegacy     = legacyUser
)

// Legacy reads the ssh-user entry of a device and, only with withPassword, its ssh-pass ("" when there is none or u
// isn't in its group). found is false without ssh-user, when u isn't in its group, and in a vault that was never set
// up. A locked vault gives vault.ErrLocked.
func (s *Service) Legacy(ctx context.Context, clientID string, u User, withPassword bool) (username, password string, found bool, err error) {
	val, found, err := s.vault.GetByKey(ctx, legacyUser, clientID, u)
	if errors.Is(err, vault.ErrGroupAccess) {
		return "", "", false, nil
	}
	if username = strings.TrimSpace(val.Value); err != nil || !found || username == "" {
		return "", "", false, err
	}
	if !withPassword {
		return username, "", true, nil
	}
	pass, _, err := s.vault.GetByKey(ctx, legacyPassword, clientID, u)
	if err != nil && !errors.Is(err, vault.ErrGroupAccess) {
		return "", "", false, err
	}
	return username, pass.Value, true, nil
}

// SSHUsername returns who to sign in as on the device itself with ssh, and where that comes from: the first SSH
// credential for the device itself that u may use (SourceCredential), the ssh-user entry (SourceLegacy), the first RDP
// credential (SourceCredential), or "" for both when there is none. An RDP account is an account of the machine, so a
// Windows device needs no SSH credential beside it. One of a domain is left out: ssh would need the domain in the name.
func (s *Service) SSHUsername(ctx context.Context, clientID string, u User) (username, source string, err error) {
	creds, err := s.List(ctx, clientID, u)
	if err != nil {
		return "", "", err
	}
	for _, c := range creds {
		if host, _ := c.Address(); c.Type == TypeSSH && host == DeviceHost {
			return c.Username, SourceCredential, nil
		}
	}
	username, _, found, err := s.Legacy(ctx, clientID, u, false)
	if found && err == nil {
		return username, SourceLegacy, nil
	}
	for _, c := range creds {
		if host, _ := c.Address(); c.Type == TypeRDP && host == DeviceHost && c.Username != "" && c.Domain == "" {
			return c.Username, SourceCredential, nil
		}
	}
	return "", "", err
}

// SkipReason is why ConvertLegacy left a device alone.
type SkipReason string

const (
	SkipHasCredential  SkipReason = "has_credential"   //nolint:gosec // it has an SSH credential already
	SkipNoUsername     SkipReason = "no_username"      // no usable ssh-user
	SkipGroupsDiffer   SkipReason = "groups_differ"    // ssh-user and ssh-pass are for different groups
	SkipNotReadable    SkipReason = "not_readable"     // the user isn't in the group of an entry, or may not access the device
	SkipDeviceNotFound SkipReason = "device_not_found" // the device is gone, its entries are left
)

// Device is a device for ConvertLegacy.
type Device struct {
	ID, Name string
	// Skip, when set, is why the caller doesn't want it converted (SkipDeviceNotFound, SkipNotReadable).
	Skip SkipReason
}

// ConvertResult is what ConvertLegacy did, or with DryRun would do.
type ConvertResult struct {
	DryRun    bool        `json:"dry_run"`
	Converted []Converted `json:"converted"`
	Skipped   []Skipped   `json:"skipped"`
}

// Converted is a device whose entries became a credential.
type Converted struct {
	ClientID      string `json:"client_id"`
	ClientName    string `json:"client_name"`
	Username      string `json:"username"`
	HasPassword   bool   `json:"has_password"`
	RequiredGroup string `json:"required_group"`
	// CredentialID is the new credential, 0 in a dry run. For the audit log.
	CredentialID int64 `json:"-"`
}

// Skipped is a device that was left alone.
type Skipped struct {
	ClientID   string     `json:"client_id"`
	ClientName string     `json:"client_name"`
	Reason     SkipReason `json:"reason"`
}

// LegacyClientIDs returns the ids of every device of the organization with an ssh-user or ssh-pass entry, also of
// devices that are gone.
func (s *Service) LegacyClientIDs(ctx context.Context) ([]string, error) {
	return s.vault.ClientIDsWithKey(ctx, legacyUser, legacyPassword)
}

// ConvertLegacy makes a default SSH credential of the ssh-user and ssh-pass entries of each device, for the same
// group. The entries stay. A device with an SSH credential is skipped, so it can be run again. With dryRun it only
// says what it would do. With an error the result holds what was done before it.
func (s *Service) ConvertLegacy(ctx context.Context, devices []Device, dryRun bool, u User) (*ConvertResult, error) {
	res := &ConvertResult{DryRun: dryRun, Converted: []Converted{}, Skipped: []Skipped{}}
	for _, d := range devices {
		done, skip, err := s.convert(ctx, d, dryRun, u)
		if err != nil {
			return res, err
		}
		if skip != "" {
			res.Skipped = append(res.Skipped, Skipped{ClientID: d.ID, ClientName: d.Name, Reason: skip})
			continue
		}
		res.Converted = append(res.Converted, *done)
	}
	return res, nil
}

func (s *Service) convert(ctx context.Context, d Device, dryRun bool, u User) (*Converted, SkipReason, error) {
	if d.Skip != "" {
		return nil, d.Skip, nil
	}
	existing, err := s.store.List(ctx, d.ID)
	if err != nil {
		return nil, "", err
	}
	for _, r := range existing {
		if r.Type == TypeSSH { // also one u can't see
			return nil, SkipHasCredential, nil
		}
	}

	user, found, err := s.vault.GetByKey(ctx, legacyUser, d.ID, u)
	if errors.Is(err, vault.ErrGroupAccess) {
		return nil, SkipNotReadable, nil
	}
	username := strings.TrimSpace(user.Value)
	if err != nil {
		return nil, "", err
	}
	if !found || checkUsername(username) != nil {
		return nil, SkipNoUsername, nil
	}
	pass, found, err := s.vault.GetByKey(ctx, legacyPassword, d.ID, u)
	if errors.Is(err, vault.ErrGroupAccess) {
		return nil, SkipNotReadable, nil
	}
	if err != nil {
		return nil, "", err
	}
	if found && pass.RequiredGroup != user.RequiredGroup {
		return nil, SkipGroupsDiffer, nil
	}

	done := &Converted{ClientID: d.ID, ClientName: d.Name, Username: username, HasPassword: pass.Value != "", RequiredGroup: user.RequiredGroup}
	if dryRun {
		return done, "", nil
	}
	now := s.now()
	r := &Record{Credential: Credential{
		ClientID: d.ID, Type: TypeSSH, Username: username, SecretKind: SecretNone, RequiredGroup: user.RequiredGroup,
		CreatedAt: now, CreatedBy: u.GetUsername(), UpdatedAt: now, UpdatedBy: u.GetUsername(),
	}}
	if done.HasPassword {
		r.SecretKind = SecretPassword
		if err := s.encrypt(ctx, r, storedSecret{Password: pass.Value}); err != nil {
			return nil, "", err
		}
	}
	ok, err := s.store.InsertFirst(ctx, r)
	if errors.Is(err, ErrClientNotFound) {
		return nil, SkipDeviceNotFound, nil
	}
	if err != nil {
		return nil, "", err
	}
	if !ok { // added meanwhile
		return nil, SkipHasCredential, nil
	}
	done.CredentialID = r.ID
	return done, "", nil
}
