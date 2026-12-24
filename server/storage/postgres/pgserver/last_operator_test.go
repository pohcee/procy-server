package pgserver

import (
	"context"
	"errors"
	"net/http"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apierrors "github.com/pohcee/procy-server/server/api/errors"
	"github.com/pohcee/procy-server/server/api/users"
	"github.com/pohcee/procy-server/server/operator"
	pgusers "github.com/pohcee/procy-server/server/storage/postgres/users"
	"github.com/pohcee/procy-server/share/tenant"
)

func operatorsLeft(t *testing.T, s *pgusers.Store) int {
	t.Helper()
	all, err := s.GetAll(tenant.WithID(context.Background(), operator.SystemTenant))
	require.NoError(t, err)
	n := 0
	for _, u := range all {
		if u.IsAdmin() {
			n++
		}
	}
	return n
}

func twoOperators(t *testing.T) (*Operator, *pgusers.Store) {
	t.Helper()
	o, d := newOperator(t)
	for _, u := range []string{"a@example.com", "b@example.com"} {
		_, err := o.AddAdmin(context.Background(), ops, string(operator.SystemTenant), operator.NewAdmin{Username: u})
		require.NoError(t, err)
	}
	s := pgusers.New(d.App)
	require.Equal(t, 2, operatorsLeft(t, s))
	return o, s
}

func assertLastOperator(t *testing.T, err error) {
	t.Helper()
	var apiErr apierrors.APIError
	require.True(t, errors.As(err, &apiErr), "%v", err)
	assert.Equal(t, http.StatusConflict, apiErr.HTTPStatus)
}

// The user API in the system tenant keeps an operator, as the operator API does.
func TestUserAPIKeepsTheLastOperator(t *testing.T) {
	_, s := twoOperators(t)
	ctx := tenant.WithID(context.Background(), operator.SystemTenant)

	assertLastOperator(t, s.DeleteGroup(ctx, users.Administrators))
	assert.Equal(t, 2, operatorsLeft(t, s))

	require.NoError(t, s.Update(ctx, &users.User{Groups: []string{"Viewers"}}, "a@example.com"))
	assertLastOperator(t, s.Update(ctx, &users.User{Groups: []string{"Viewers"}}, "b@example.com"))
	assertLastOperator(t, s.Delete(ctx, "b@example.com"))
	assert.Equal(t, 1, operatorsLeft(t, s))

	require.NoError(t, s.Update(ctx, &users.User{Groups: []string{users.Administrators, "Viewers"}}, "b@example.com"), "a rewrite that keeps the group")
	require.NoError(t, s.Delete(ctx, "a@example.com"), "a member who is no operator")
	assert.Equal(t, 1, operatorsLeft(t, s))
}

// Two removals at once, through the user API and the operator API in any mix: one operator stays.
func TestRemovingOperatorsAtOnceKeepsOne(t *testing.T) {
	ctx := tenant.WithID(context.Background(), operator.SystemTenant)
	for name, change := range map[string]func(*Operator, *pgusers.Store) error{
		"deleted": func(_ *Operator, s *pgusers.Store) error { return s.Delete(ctx, "b@example.com") },
		"demoted": func(_ *Operator, s *pgusers.Store) error {
			return s.Update(ctx, &users.User{Groups: []string{"Viewers"}}, "b@example.com")
		},
		"operator": func(o *Operator, _ *pgusers.Store) error {
			return o.RemoveAdmin(ctx, ops, string(operator.SystemTenant), "b@example.com", false)
		},
	} {
		t.Run(name, func(t *testing.T) {
			for range 5 {
				o, s := twoOperators(t)
				var wg sync.WaitGroup
				var errs [2]error
				wg.Add(2)
				go func() { defer wg.Done(); errs[0] = s.Delete(ctx, "a@example.com") }()
				go func() { defer wg.Done(); errs[1] = change(o, s) }()
				wg.Wait()
				assert.Equal(t, 1, operatorsLeft(t, s))
				assert.True(t, (errs[0] == nil) != (errs[1] == nil), "one succeeds: %v / %v", errs[0], errs[1])
			}
		})
	}
}
