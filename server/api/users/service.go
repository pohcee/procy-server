package users

import (
	"context"
	"fmt"
	"net/http"
	"net/mail"
	"strings"

	zxcvbn "github.com/trustelem/zxcvbn"
	"golang.org/x/crypto/bcrypt"

	extperm "github.com/pohcee/procy-server/plus/capabilities/extendedpermission"
	errors2 "github.com/pohcee/procy-server/server/api/errors"
	"github.com/pohcee/procy-server/server/api/message"
	"github.com/pohcee/procy-server/server/chconfig"
	chshare "github.com/pohcee/procy-server/share"
	"github.com/pohcee/procy-server/share/enums"
)

type Provider interface {
	Type() enums.ProviderSource
	SupportsGroupPermissions() bool
	GetAll(ctx context.Context) ([]*User, error)
	ListGroups(ctx context.Context) ([]Group, error)
	GetGroup(ctx context.Context, name string) (Group, error)
	UpdateGroup(ctx context.Context, name string, g Group) error
	DeleteGroup(ctx context.Context, name string) error
	GetByUsername(ctx context.Context, username string) (*User, error)
	Add(ctx context.Context, usr *User) error
	Update(ctx context.Context, usr *User, usernameToUpdate string) error
	Delete(ctx context.Context, usernameToDelete string) error
}

// Guard is told of changes of users before and after they are stored: of those that may let somebody else sign in as
// a user, or that give a name to somebody new. An error of a Before method stops the change.
type Guard interface {
	// BeforeAdd runs before a user is added, or gets this name.
	BeforeAdd(ctx context.Context, username string) error
	// AfterAdd runs after a user was added. The password is hashed.
	AfterAdd(ctx context.Context, u *User) error
	// BeforeUpdate and AfterUpdate run around a change of the user current. The password is hashed.
	BeforeUpdate(ctx context.Context, current, change *User) error
	AfterUpdate(ctx context.Context, current, change *User) error
	BeforeDelete(ctx context.Context, username string) error
}

// PasswordRemover is a provider that can take the password of an account away, so that it signs in through OIDC
// only.
type PasswordRemover interface {
	RemovePassword(ctx context.Context, username string) error
}

// PasswordRemovalGuard is a Guard that is told of a password being removed. The removal is refused with a Guard
// that isn't one.
type PasswordRemovalGuard interface {
	// BeforeRemovePassword and AfterRemovePassword run around the removal of the password of current, by its owner
	// (AsOwner).
	BeforeRemovePassword(ctx context.Context, current *User) error
	AfterRemovePassword(ctx context.Context, current *User) error
}

// Owner is how users who change their own account signed in.
type Owner struct {
	// WithPassword: with the account's password, which somebody else may have chosen and still know.
	WithPassword bool
	// SessionID is the API session of the change, 0 for none.
	SessionID int64
	// SignedInAt is when its user signed in, in Unix milliseconds, 0 if that isn't known.
	SignedInAt int64
	// Password is the stored hash that the password was checked against, if the change depends on that: it fails if
	// the account has another one by now.
	Password string
}

type ownerKey struct{}

// AsOwner returns ctx for a change that users make of their own account. A change without it counts as made by
// somebody else.
func AsOwner(ctx context.Context, o Owner) context.Context {
	return context.WithValue(ctx, ownerKey{}, o)
}

// OwnerOf returns the owner of AsOwner.
func OwnerOf(ctx context.Context) (Owner, bool) {
	o, ok := ctx.Value(ownerKey{}).(Owner)
	return o, ok
}

type APIService struct {
	DeliverySrv message.Service
	// Guard may be nil.
	Guard                  Guard
	Provider               Provider
	TwoFAOn                bool
	TotPOn                 bool
	PasswordMinLength      int
	PasswordZxcvbnMinscore int
}

func NewAPIService(provider Provider, twoFAOn bool, passwordMinLength int, PasswordZxcvbnMinscore int) *APIService {
	return &APIService{
		Provider:               provider,
		TwoFAOn:                twoFAOn,
		PasswordMinLength:      passwordMinLength,
		PasswordZxcvbnMinscore: PasswordZxcvbnMinscore,
	}
}

// NewAPIServiceFromConfig builds the user service on top of p, the provider built by NewProviderFromConfig.
func NewAPIServiceFromConfig(_ context.Context, p Provider, config *chconfig.Config) *APIService {
	return NewAPIService(p, config.API.IsTwoFAOn(), config.API.PasswordMinLength, config.API.PasswordZxcvbnMinscore)
}

func (as APIService) SupportsGroupPermissions() bool {
	return as.Provider.SupportsGroupPermissions()
}

func (as APIService) GetProviderType() enums.ProviderSource {
	return as.Provider.Type()
}

func (as *APIService) GetAll(ctx context.Context) ([]*User, error) {
	return as.Provider.GetAll(ctx)
}

func (as *APIService) GetByUsername(ctx context.Context, username string) (*User, error) {
	return as.Provider.GetByUsername(ctx, username)
}

func (as *APIService) ListGroups(ctx context.Context) ([]Group, error) {
	return as.Provider.ListGroups(ctx)
}

func (as *APIService) GetGroup(ctx context.Context, name string) (Group, error) {
	return as.Provider.GetGroup(ctx, name)
}

func (as *APIService) UpdateGroup(ctx context.Context, name string, g Group) (Group, error) {
	err := as.Provider.UpdateGroup(ctx, name, g)
	if err != nil {
		return Group{}, err
	}
	return as.Provider.GetGroup(ctx, name)
}

func (as *APIService) DeleteGroup(ctx context.Context, name string) error {
	return as.Provider.DeleteGroup(ctx, name)
}

func (as *APIService) ExtendedPermissionsParsingValidation(g Group) error {
	return errors2.APIError{
		Message:    fmt.Sprintf("BAD %v", g.Name),
		HTTPStatus: http.StatusBadRequest,
	}
}
func (as *APIService) CheckPermission(ctx context.Context, user *User, permission string) error {
	for _, groupName := range user.Groups {
		group, err := as.Provider.GetGroup(ctx, groupName)
		if err != nil {
			return err
		}
		if group.Permissions.Has(permission) {
			return nil
		}
	}
	return errors2.APIError{
		Message:    fmt.Sprintf("user does not have %q permission", permission),
		HTTPStatus: http.StatusForbidden,
	}
}

func (as *APIService) GetEffectiveUserExtendedPermissions(ctx context.Context, user *User) ([]extperm.PermissionParams, []extperm.PermissionParams) {
	var tunnelsRestricted []extperm.PermissionParams
	var commandsRestricted []extperm.PermissionParams

	for _, groupName := range user.Groups {
		group, err := as.Provider.GetGroup(ctx, groupName)
		if err == nil {
			if group.TunnelsRestricted != nil {
				tunnelsRestricted = append(tunnelsRestricted, *group.TunnelsRestricted)
			}
			if group.CommandsRestricted != nil {
				commandsRestricted = append(commandsRestricted, *group.CommandsRestricted)
			}
		}
	}
	return tunnelsRestricted, commandsRestricted
}

func (as *APIService) GetEffectiveUserPermissions(ctx context.Context, user *User) (map[string]bool, error) {
	if !as.SupportsGroupPermissions() {
		return NewPermissions(AllPermissions...).All(), nil
	}
	permissions := NewPermissions().All()

	for _, groupName := range user.Groups {
		group, err := as.Provider.GetGroup(ctx, groupName)
		if err != nil {
			return permissions, err
		}
		for _, permission := range AllPermissions {
			if group.Permissions.Has(permission) && !permissions[permission] {
				permissions[permission] = true
			}
		}
	}
	return permissions, nil
}

func (as *APIService) ExistGroups(ctx context.Context, groups []string) error {
	existingGroups, err := as.ListGroups(ctx)
	if err != nil {
		return err
	}

	var groupsNotFound []string
	for _, group := range groups {
		found := false
		for _, existing := range existingGroups {
			if existing.Name == group {
				found = true
				break
			}
		}
		if !found {
			groupsNotFound = append(groupsNotFound, group)
		}
	}

	if len(groupsNotFound) > 0 {
		return errors2.APIError{
			Message:    fmt.Sprintf("user groups not found: %v", strings.Join(groupsNotFound, ", ")),
			HTTPStatus: http.StatusNotFound,
		}
	}

	return nil
}

func (as *APIService) Change(ctx context.Context, usr *User, username string) error {
	err := as.validate(ctx, usr, username, true)
	if err != nil {
		return err
	}
	if usr.Password != "" {
		passHash, err := GenerateTokenHash(usr.Password)
		if err != nil {
			return err
		}
		usr.Password = passHash
	}

	if username != "" {
		return as.updateUser(ctx, usr, username)
	}
	return as.addUser(ctx, usr)
}

// RemovePassword removes the password of username, which then signs in through OIDC only. ctx must be that of its
// owner (AsOwner); the caller checks that the account can still sign in without it. An account without a password
// is left as it is.
func (as *APIService) RemovePassword(ctx context.Context, username string) error {
	p, ok := as.Provider.(PasswordRemover)
	if !ok {
		return errors2.APIError{Message: "this server can't remove passwords", HTTPStatus: http.StatusNotImplemented}
	}
	if _, own := OwnerOf(ctx); !own {
		return errors2.APIError{Message: "only the owner of an account removes its password", HTTPStatus: http.StatusForbidden}
	}
	var guard PasswordRemovalGuard
	if as.Guard != nil {
		if guard, ok = as.Guard.(PasswordRemovalGuard); !ok {
			return errors2.APIError{Message: "this server can't remove passwords", HTTPStatus: http.StatusNotImplemented}
		}
	}
	current, err := as.Provider.GetByUsername(ctx, username)
	if err != nil {
		return err
	}
	if current == nil {
		return errors2.APIError{Message: fmt.Sprintf("cannot find user by username '%s'", username), HTTPStatus: http.StatusNotFound}
	}
	if current.Password == "" {
		return nil
	}
	before := *current // the provider may change the one it returned
	if guard != nil {
		if err := guard.BeforeRemovePassword(ctx, &before); err != nil {
			return err
		}
	}
	if err := p.RemovePassword(ctx, username); err != nil {
		return err
	}
	if guard != nil {
		return guard.AfterRemovePassword(ctx, &before)
	}
	return nil
}

// AddWithoutPassword adds usr without a password: an account that signs in through OIDC only. An empty password
// hash never verifies.
func (as *APIService) AddWithoutPassword(ctx context.Context, usr *User) error {
	if usr.Password != "" {
		return errors2.APIError{Message: "a user without a password must not have one", HTTPStatus: http.StatusBadRequest}
	}
	if err := as.validate(ctx, usr, "", false); err != nil {
		return err
	}
	return as.addUser(ctx, usr)
}

// IsEmailLogin reports whether login is a bare email address (no display name or angle brackets): the only kind
// of login OIDC sign-in can find, so the only kind a login without a password may have (service accounts aside).
func IsEmailLogin(login string) bool {
	a, err := mail.ParseAddress(login)
	return err == nil && a.Address == login && a.Name == ""
}

// ReservedAgentPrefix starts the names AI agents use in access requests and job histories (agentaccess): no login
// may start with it, so that an agent's approvals never apply to a person.
const ReservedAgentPrefix = "agent:"

func (as *APIService) validate(ctx context.Context, dataToChange *User, usernameToFind string, requirePassword bool) error {
	errs := errors2.APIErrors{}
	var zxcvbnUserInputs []string

	if usernameToFind == "" {
		if dataToChange.Username == "" {
			errs = append(errs, errors2.APIError{
				Message:    "username is required",
				HTTPStatus: http.StatusBadRequest,
			})
		}
		if requirePassword && dataToChange.Password == "" {
			errs = append(errs, errors2.APIError{
				Message:    "password is required",
				HTTPStatus: http.StatusBadRequest,
			})
		}
		if requirePassword && as.TwoFAOn && dataToChange.TwoFASendTo == "" {
			errs = append(errs, errors2.APIError{
				Message:    "two_fa_send_to is required",
				HTTPStatus: http.StatusBadRequest,
			})
		}
	} else {
		zxcvbnUserInputs = append(zxcvbnUserInputs, usernameToFind)

		if (dataToChange.Username == "" || dataToChange.Username == usernameToFind) &&
			dataToChange.Password == "" &&
			dataToChange.PasswordExpired == nil &&
			dataToChange.Groups == nil &&
			(!as.TwoFAOn || dataToChange.TwoFASendTo == "") &&
			dataToChange.TotP == "" {
			errs = append(errs, errors2.APIError{
				Message:    "nothing to change",
				HTTPStatus: http.StatusBadRequest,
			})
		}
	}

	if dataToChange.Username != "" {
		zxcvbnUserInputs = append(zxcvbnUserInputs, dataToChange.Username)
		if strings.TrimSpace(dataToChange.Username) != dataToChange.Username {
			errs = append(errs, errors2.APIError{
				Message:    "username must not start or end with whitespace",
				HTTPStatus: http.StatusBadRequest,
			})
		}
		if dataToChange.Username != usernameToFind && strings.HasPrefix(strings.ToLower(dataToChange.Username), ReservedAgentPrefix) {
			errs = append(errs, errors2.APIError{
				Message:    "usernames starting with \"" + ReservedAgentPrefix + "\" are reserved for AI agents",
				HTTPStatus: http.StatusBadRequest,
			})
		}
	}

	if dataToChange.Password != "" {
		if len(dataToChange.Password) < as.PasswordMinLength {
			errs = append(errs, errors2.APIError{
				Message:    "Your password is too short",                                                // title
				Err:        fmt.Errorf("password must be at least %v characters", as.PasswordMinLength), // detail
				HTTPStatus: http.StatusBadRequest,
			})
		}
		if as.PasswordZxcvbnMinscore >= 0 { // -1 means no zxcvbn
			score := zxcvbn.PasswordStrength(dataToChange.Password, zxcvbnUserInputs)
			if score.Score < as.PasswordZxcvbnMinscore {
				errs = append(errs, errors2.APIError{
					Message:    "Your password is too guessable",                                                              // title
					Err:        fmt.Errorf("zxcvbn score is %v, must be at least %v", score.Score, as.PasswordZxcvbnMinscore), // detail
					HTTPStatus: http.StatusBadRequest,
				})
			}
		}
	}

	if dataToChange.TwoFASendTo != "" && as.DeliverySrv != nil {
		err := as.DeliverySrv.ValidateReceiver(ctx, dataToChange.TwoFASendTo)
		if err != nil {
			errs = append(errs, errors2.APIError{
				Err:        fmt.Errorf("invalid two_fa_send_to: %v", err),
				HTTPStatus: http.StatusBadRequest,
			})
		}
	}

	if len(errs) == 0 {
		return nil
	}

	return errs
}

func (as *APIService) addUser(ctx context.Context, dataToChange *User) error {
	existingUser, err := as.Provider.GetByUsername(ctx, dataToChange.Username)
	if err != nil {
		return err
	}
	if existingUser != nil {
		return errors2.APIError{
			Message:    "Another user with this username already exists",
			HTTPStatus: http.StatusBadRequest,
		}
	}

	if as.Guard != nil {
		if err := as.Guard.BeforeAdd(ctx, dataToChange.Username); err != nil {
			return err
		}
	}
	err = as.Provider.Add(ctx, dataToChange)
	if err != nil {
		return err
	}
	if as.Guard != nil {
		return as.Guard.AfterAdd(ctx, dataToChange)
	}
	return nil
}

// todo make concurrent save
func (as *APIService) updateUser(ctx context.Context, dataToChange *User, usernameToFind string) error {
	existingUser, err := as.Provider.GetByUsername(ctx, usernameToFind)
	if err != nil {
		return err
	}

	if existingUser == nil {
		return errors2.APIError{
			Message:    fmt.Sprintf("cannot find user by username '%s'", usernameToFind),
			HTTPStatus: http.StatusNotFound,
		}
	}

	if dataToChange.Username != "" && dataToChange.Username != usernameToFind {
		taken, err := as.Provider.GetByUsername(ctx, dataToChange.Username)
		if err != nil {
			return err
		}
		if taken != nil {
			return errors2.APIError{
				Message:    "Another user with this username already exists",
				HTTPStatus: http.StatusBadRequest,
			}
		}
	}

	before := *existingUser // the provider may change the one it returned
	if as.Guard != nil {
		if err := as.Guard.BeforeUpdate(ctx, &before, dataToChange); err != nil {
			return err
		}
	}
	err = as.Provider.Update(ctx, dataToChange, usernameToFind)
	if err != nil {
		return err
	}
	// TODO: if a username changes needs to update username in api tokens table also
	if as.Guard != nil {
		return as.Guard.AfterUpdate(ctx, &before, dataToChange)
	}
	return nil
}

func (as *APIService) Delete(ctx context.Context, usernameToDelete string) error {
	user, err := as.Provider.GetByUsername(ctx, usernameToDelete)
	if err != nil {
		return err
	}
	// TODO: deleting a user needs to delete all his api tokens

	if user == nil {
		return errors2.APIError{
			Message:    fmt.Sprintf("cannot find user by username '%s'", usernameToDelete),
			HTTPStatus: http.StatusNotFound,
		}
	}

	if as.Guard != nil {
		if err := as.Guard.BeforeDelete(ctx, user.Username); err != nil {
			return err
		}
	}
	return as.Provider.Delete(ctx, usernameToDelete)
}

func GenerateTokenHash(newTokenClear string) (string, error) {
	tokenHash, err := bcrypt.GenerateFromPassword([]byte(newTokenClear), bcrypt.DefaultCost)
	if err != nil {
		return "", err
	}
	tokenHashStr := strings.Replace(string(tokenHash), HtpasswdBcryptAltPrefix, HtpasswdBcryptPrefix, 1)
	return tokenHashStr, nil
}

// parseHTTPAuthStr parses <user>:<password> string, returns (user, nil) or (nil, error)
func parseHTTPAuthStr(basicAuth string) (*User, error) {
	if basicAuth == "" {
		return nil, nil
	}

	user, pass := chshare.ParseAuth(basicAuth)
	if user == "" || pass == "" {
		return nil, fmt.Errorf("invalid auth format: expected <user>:<password>, actual %s", basicAuth)
	}

	return &User{Username: user, Password: pass}, nil
}
