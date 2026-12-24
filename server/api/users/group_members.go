package users

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"sort"
	"strings"
	"sync"

	errors2 "github.com/pohcee/procy-server/server/api/errors"
	"github.com/pohcee/procy-server/share/tenant"
)

// GroupMembersSetter sets exactly who is in a user group, in one transaction of the provider, so that concurrent
// changes don't lose each other's members and Administrators is never left empty: users that don't exist fail it
// with 404 (ErrUsersNotFound), and an empty Administrators with 409 (ErrLastAdministrator). It changes only the
// group's memberships, row by row, never a user's other groups. It returns who was added and who removed, sorted.
type GroupMembersSetter interface {
	SetGroupMembers(ctx context.Context, group string, usernames []string) (added, removed []string, err error)
}

// ErrGroupMembersUnsupported: the provider can't set a group's members in one transaction.
var ErrGroupMembersUnsupported = errors.New("users: the provider can't set a group's members at once")

// ErrLastAdministrator refuses a change that leaves an organization without administrators.
var ErrLastAdministrator = errors2.APIError{Message: "An organization keeps at least one administrator.", HTTPStatus: http.StatusConflict}

// ErrUsersNotFound is the 404 of usernames that aren't users of the organization.
func ErrUsersNotFound(usernames []string) error {
	sorted := slices.Clone(usernames)
	sort.Strings(sorted)
	return errors2.APIError{Message: fmt.Sprintf("Users not found: %s.", strings.Join(sorted, ", ")), HTTPStatus: http.StatusNotFound}
}

// SetGroupMembers implements GroupMembersSetter through the provider; ErrGroupMembersUnsupported when it can't.
func (as *APIService) SetGroupMembers(ctx context.Context, group string, usernames []string) ([]string, []string, error) {
	if s, ok := as.Provider.(GroupMembersSetter); ok {
		return s.SetGroupMembers(ctx, group, usernames)
	}
	return nil, nil, ErrGroupMembersUnsupported
}

// MembersDiff returns, of the wanted members, those not in current (added), and of current those not wanted
// (removed), sorted; and the wanted that aren't among existing users (unknown).
func MembersDiff(current, wanted, existing []string) (added, removed, unknown []string) {
	for _, u := range wanted {
		switch {
		case !slices.Contains(existing, u):
			unknown = append(unknown, u)
		case !slices.Contains(current, u) && !slices.Contains(added, u):
			added = append(added, u)
		}
	}
	for _, u := range current {
		if !slices.Contains(wanted, u) {
			removed = append(removed, u)
		}
	}
	sort.Strings(added)
	sort.Strings(removed)
	return added, removed, unknown
}

var dbMembersMu sync.Mutex // SetGroupMembers of UserDatabase: one server process

// SetGroupMembers implements GroupMembersSetter.
func (d *UserDatabase) SetGroupMembers(ctx context.Context, group string, usernames []string) (added, removed []string, err error) {
	if err := tenant.RequireDefault(ctx); err != nil {
		return nil, nil, err
	}
	dbMembersMu.Lock()
	defer dbMembersMu.Unlock()
	tx, err := d.db.Beginx()
	if err != nil {
		return nil, nil, err
	}
	defer func() {
		if err != nil {
			d.handleRollback(tx)
		}
	}()
	var existing, current []string
	if err = tx.Select(&existing, fmt.Sprintf("SELECT `username` FROM `%s`", d.usersTableName)); err != nil {
		return nil, nil, err
	}
	if err = tx.Select(&current, fmt.Sprintf("SELECT `username` FROM `%s` WHERE `group` = ?", d.groupsTableName), group); err != nil {
		return nil, nil, err
	}
	added, removed, unknown := MembersDiff(current, usernames, existing)
	if len(unknown) > 0 {
		err = ErrUsersNotFound(unknown)
		return nil, nil, err
	}
	if group == Administrators && len(current)+len(added)-len(removed) <= 0 {
		err = ErrLastAdministrator
		return nil, nil, err
	}
	for _, u := range added {
		if _, err = tx.Exec(fmt.Sprintf("INSERT INTO `%s` (`username`, `group`) VALUES (?, ?)", d.groupsTableName), u, group); err != nil {
			return nil, nil, err
		}
	}
	for _, u := range removed {
		if _, err = tx.Exec(fmt.Sprintf("DELETE FROM `%s` WHERE `username` = ? AND `group` = ?", d.groupsTableName), u, group); err != nil {
			return nil, nil, err
		}
	}
	if err = tx.Commit(); err != nil {
		return nil, nil, err
	}
	return added, removed, nil
}
