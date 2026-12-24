package operatoraccess

import (
	"context"
	"testing"
	"time"

	"github.com/jmoiron/sqlx"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/server/api/users"
	"github.com/pohcee/procy-server/server/operatoraccess"
	"github.com/pohcee/procy-server/server/storage/postgres"
	"github.com/pohcee/procy-server/share/tenant"
)

// operatorNotices are the system tenant's notices: operators added, invited or removed (migration 2440).
func (e *env) operatorNotices(t *testing.T) []row {
	t.Helper()
	return e.noticesWhere(t, "tenant_id = '_system'")
}

// withOperators adds the operators op2 and op3 next to op, before any change the test looks at.
func withOperators(t *testing.T) *env {
	t.Helper()
	e := newEnv(t)
	e.add(t, "_system", "op2@example.com", users.Administrators)
	e.add(t, "_system", "op3@example.com", users.Administrators)
	mustExec(t, e.super, "DELETE FROM operator_access_notices")
	return e
}

func inSystem(ctx context.Context) context.Context { return tenant.WithID(ctx, "_system") }

func TestTheFirstOperatorTellsNobody(t *testing.T) {
	e := newEnv(t)
	assert.Empty(t, e.operatorNotices(t), "op is the only operator: nobody to tell, no notice")
	e.add(t, "_system", "op2@example.com", users.Administrators)
	assert.Equal(t, []row{{Tenant: "_system", Username: "op2@example.com", Kind: "added", Groups: "Administrators",
		Recipients: "op@example.com", State: "pending"}}, e.operatorNotices(t),
		"an older node's user API doesn't name who did it: every other operator is told")
}

func TestAnOperatorAddedThroughTheOperatorAPI(t *testing.T) {
	e := withOperators(t)
	e.add(t, "acme", "new@example.com", "Support")
	mustExec(t, e.super, "DELETE FROM operator_access_notices")
	require.NoError(t, e.users.Add(inSystem(byOperator("on call")), &users.User{Username: "fresh@example.com", Groups: []string{users.Administrators}}))

	assert.Equal(t, []row{{Tenant: "_system", Username: "fresh@example.com", Kind: "added", Groups: "Administrators",
		Actor: "op@example.com", Reason: "on call", Recipients: "op2@example.com,op3@example.com", State: "pending"}},
		e.operatorNotices(t), "the operator who did it isn't told")
}

func TestTheCommandLineTellsEveryOperator(t *testing.T) {
	e := withOperators(t)
	cli := postgres.WithOperatorAccess(context.Background(), "cli:root", "")
	require.NoError(t, e.users.Add(inSystem(cli), &users.User{Username: "fresh@example.com", Groups: []string{users.Administrators}}))
	require.NoError(t, e.users.Delete(inSystem(cli), "op3@example.com"))

	assert.Equal(t, []row{
		{Tenant: "_system", Username: "fresh@example.com", Kind: "added", Groups: "Administrators", Actor: "cli:root",
			Recipients: "op2@example.com,op3@example.com,op@example.com", State: "pending"},
		{Tenant: "_system", Username: "op3@example.com", Kind: "removed", Groups: "Administrators", Actor: "cli:root",
			Recipients: "fresh@example.com,op2@example.com,op@example.com,op3@example.com", State: "pending"},
	}, e.operatorNotices(t), "the removed operator is told as well")
}

func TestAnOperatorInvitedAndAccepting(t *testing.T) {
	e := withOperators(t)
	e.add(t, "acme", "erin@example.com", "Support")
	mustExec(t, e.super, "DELETE FROM operator_access_notices")
	ctx := inSystem(byOperator("new hire"))
	require.NoError(t, e.users.Invite(ctx, "erin@example.com", []string{users.Administrators}, "operator:op@example.com"))
	// a resend tells nothing new
	require.NoError(t, e.users.Invite(ctx, "erin@example.com", []string{users.Administrators}, "operator:op@example.com"))
	require.NoError(t, e.users.AcceptInvitation(in("_system"), "erin@example.com"))

	assert.Equal(t, []row{
		{Tenant: "_system", Username: "erin@example.com", Kind: "invited", Groups: "Administrators",
			InvitedBy: "operator:op@example.com", Actor: "op@example.com", Reason: "new hire",
			Recipients: "op2@example.com,op3@example.com", State: "pending"},
		{Tenant: "_system", Username: "erin@example.com", Kind: "added", Groups: "Administrators",
			InvitedBy: "operator:op@example.com", Actor: "erin@example.com", Reason: "new hire",
			Recipients: "op2@example.com,op3@example.com,op@example.com", State: "pending"},
	}, e.operatorNotices(t), "told once when invited and once when accepted, by the invitee: the inviter is told then")
}

func TestARevokedOperatorInvitationTellsNothing(t *testing.T) {
	e := withOperators(t)
	e.add(t, "acme", "erin@example.com", "Support")
	require.NoError(t, e.users.Invite(inSystem(byOperator("")), "erin@example.com", []string{users.Administrators}, "operator:op@example.com"))
	mustExec(t, e.super, "DELETE FROM operator_access_notices")
	require.NoError(t, e.users.DeleteInvitation(inSystem(byOperator("")), "erin@example.com"))
	assert.Empty(t, e.operatorNotices(t))
}

func TestAMemberInvitingAnOperatorIsTheActor(t *testing.T) {
	e := withOperators(t)
	e.add(t, "acme", "erin@example.com", "Support")
	mustExec(t, e.super, "DELETE FROM operator_access_notices")
	// a 0.36 node's user API: no rport.access_by, the inviter's login
	require.NoError(t, e.users.Invite(in("_system"), "erin@example.com", []string{users.Administrators}, "op2@example.com"))
	assert.Equal(t, []row{{Tenant: "_system", Username: "erin@example.com", Kind: "invited", Groups: "Administrators",
		InvitedBy: "op2@example.com", Actor: "op2@example.com", Recipients: "op3@example.com,op@example.com", State: "pending"}},
		e.operatorNotices(t))
}

func TestAnOperatorRemovedOrDemoted(t *testing.T) {
	e := withOperators(t)
	ctx := inSystem(byOperator(""))
	// demoted: still a member of the system tenant, no longer an administrator
	require.NoError(t, e.users.Update(ctx, &users.User{Groups: []string{}}, "op3@example.com"))
	// removed
	require.NoError(t, e.users.Delete(ctx, "op2@example.com"))

	var changes []string
	require.NoError(t, e.super.Select(&changes, "SELECT array_to_string(changes, ',') FROM operator_access_notices ORDER BY id"))
	assert.Equal(t, []string{"administrators", ""}, changes, "a demotion is told apart from a removal")
	assert.Equal(t, []row{
		{Tenant: "_system", Username: "op3@example.com", Kind: "removed", Groups: "Administrators", Actor: "op@example.com",
			Recipients: "op2@example.com,op3@example.com", State: "pending"},
		{Tenant: "_system", Username: "op2@example.com", Kind: "removed", Groups: "Administrators", Actor: "op@example.com",
			Recipients: "op2@example.com", State: "pending"},
	}, e.operatorNotices(t))

	// given Administrators again: a member given the group
	mustExec(t, e.super, "DELETE FROM operator_access_notices")
	cli := inSystem(postgres.WithOperatorAccess(context.Background(), "cli:root", ""))
	require.NoError(t, e.users.Update(cli, &users.User{Groups: []string{users.Administrators}}, "op3@example.com"))
	require.NoError(t, e.super.Select(&changes, "SELECT array_to_string(changes, ',') FROM operator_access_notices ORDER BY id"))
	assert.Equal(t, []string{"administrators"}, changes)
	assert.Equal(t, "added", e.operatorNotices(t)[0].Kind)
}

func TestRewritingAnOperatorsGroupsTellsNothing(t *testing.T) {
	e := withOperators(t)
	ctx := inSystem(byOperator(""))
	// the user store deletes every group and adds them again
	require.NoError(t, e.users.Update(ctx, &users.User{Groups: []string{users.Administrators}}, "op2@example.com"))
	require.NoError(t, e.users.Update(ctx, &users.User{Groups: []string{users.Administrators, "Support"}}, "op2@example.com"))
	assert.Empty(t, e.operatorNotices(t))
	// added and removed in one transaction: nothing
	err := postgres.InTenantID(byOperator(""), e.app, "_system", func(tx *sqlx.Tx) error {
		for _, q := range []string{
			"INSERT INTO user_groups (tenant_id, username, group_name) VALUES ('_system', 'op@example.com', 'Support')",
			"DELETE FROM user_groups WHERE tenant_id = '_system' AND username = 'op2@example.com' AND group_name = 'Administrators'",
			"INSERT INTO user_groups (tenant_id, username, group_name) VALUES ('_system', 'op2@example.com', 'Administrators')",
		} {
			if _, err := tx.Exec(q); err != nil {
				return err
			}
		}
		return nil
	})
	require.NoError(t, err)
	assert.Empty(t, e.operatorNotices(t))
	// other groups of the system tenant: nothing
	require.NoError(t, e.users.Update(ctx, &users.User{Groups: []string{users.Administrators}}, "op2@example.com"))
	assert.Empty(t, e.operatorNotices(t))
}

func TestAnOlderNodeDoesntClaimTheOperatorsNotices(t *testing.T) {
	e := withOperators(t)
	require.NoError(t, e.users.Add(inSystem(byOperator("")), &users.User{Username: "fresh@example.com", Groups: []string{users.Administrators}}))
	e.join(byOperator(""), t, "acme", "op@example.com", "operator:op@example.com", users.Administrators)
	ctx := context.Background()

	// as a 0.36 node claims: without rport.operator_access_operators
	var old []string
	require.NoError(t, postgres.InTenantID(ctx, e.app, "_system", func(tx *sqlx.Tx) error {
		return tx.Select(&old, "SELECT tenant_id FROM rport_operator_access_claim(10, '1 minute')")
	}))
	assert.Equal(t, []string{"acme"}, old, "the operators' notice is left to the nodes that can write its email")

	ns, err := Store{DB: e.app}.Claim(ctx, 10, time.Minute)
	require.NoError(t, err)
	require.Len(t, ns, 1)
	n := ns[0]
	assert.Equal(t, "_system", n.Organization)
	assert.Equal(t, "Platform operators", n.OrganizationName)
	assert.Equal(t, operatoraccess.KindAdded, n.Kind)
	assert.Equal(t, "fresh@example.com", n.Operator)
	assert.Equal(t, "op@example.com", n.Actor)
	assert.Equal(t, []string{"op2@example.com", "op3@example.com"}, n.Recipients)
}

func TestAnOperatorNoticeIsPartOfTheChangesTransaction(t *testing.T) {
	e := withOperators(t)
	err := postgres.InTenantID(byOperator(""), e.app, "_system", func(tx *sqlx.Tx) error {
		if _, err := tx.Exec("DELETE FROM users WHERE tenant_id = '_system' AND username = 'op2@example.com'"); err != nil {
			return err
		}
		return assert.AnError
	})
	require.ErrorIs(t, err, assert.AnError)
	assert.Empty(t, e.operatorNotices(t))
}

func TestActingOperatorInTheSystemTenant(t *testing.T) {
	e := withOperators(t)
	ctx, err := Store{DB: e.app}.ActingOperator(inSystem(context.Background()), "op2@example.com")
	require.NoError(t, err)
	require.NoError(t, e.users.Delete(ctx, "op3@example.com"))
	assert.Equal(t, []row{{Tenant: "_system", Username: "op3@example.com", Kind: "removed", Groups: "Administrators",
		Actor: "op2@example.com", Recipients: "op@example.com,op3@example.com", State: "pending"}}, e.operatorNotices(t),
		"the user API in the system tenant names the operator")
}

func TestStoreSummarizesTheOperatorsNotices(t *testing.T) {
	e := withOperators(t)
	ctx := inSystem(byOperator(""))
	require.NoError(t, e.users.Add(ctx, &users.User{Username: "fresh@example.com", Groups: []string{users.Administrators}}))
	require.NoError(t, e.users.Delete(ctx, "op3@example.com"))
	mustExec(t, e.super, "UPDATE operator_access_notices SET created_at = now() - interval '8 days'")
	s := Store{DB: e.app}
	ns, err := s.Claim(context.Background(), 10, time.Minute)
	require.NoError(t, err)
	require.Len(t, ns, 2, "one transaction each")
	sum, err := s.Summarize(context.Background(), ns[0], time.Now().Add(-operatoraccess.StaleAfter))
	require.NoError(t, err)
	require.Len(t, sum, 2)
	assert.Equal(t, []string{"op2@example.com", "op3@example.com", "op@example.com"}, sum[0].SummaryTo,
		"the operators now, not the one added; and the one removed")
}

// operatorRenames are the system tenant's rename notices: the new login, the one before, and whom they go to.
func (e *env) operatorRenames(t *testing.T) []accountRow {
	t.Helper()
	var rows []accountRow
	require.NoError(t, e.super.Select(&rows, `SELECT username, array_to_string(changes, ',') AS changes, old_login,
		array_to_string(recipients, ',') AS recipients FROM operator_access_notices
		WHERE tenant_id = '_system' AND kind = 'account' ORDER BY id`))
	return rows
}

func (e *env) operators(t *testing.T) []string {
	t.Helper()
	var ops []string
	require.NoError(t, e.super.Select(&ops, "SELECT username FROM user_groups WHERE tenant_id = '_system' AND group_name = 'Administrators' ORDER BY 1"))
	return ops
}

func TestAnOperatorRenamed(t *testing.T) {
	e := withOperators(t)
	require.NoError(t, e.users.Update(inSystem(byOperator("new address")), &users.User{Username: "new@example.com"}, "op3@example.com"))

	assert.Equal(t, []string{"new@example.com", "op2@example.com", "op@example.com"}, e.operators(t), "the new login is the operator")
	assert.Equal(t, []row{{Tenant: "_system", Username: "new@example.com", Kind: "account", Groups: "Administrators",
		Actor: "op@example.com", Reason: "new address", Recipients: "op2@example.com,op3@example.com,new@example.com",
		State: "pending"}}, e.operatorNotices(t), "the other operators, the old and the new address; not who did it")
	assert.Equal(t, []accountRow{{Username: "new@example.com", Changes: "login", OldLogin: "op3@example.com",
		Recipients: "op2@example.com,op3@example.com,new@example.com"}}, e.operatorRenames(t))
}

func TestAnOperatorRenamedWithTheGroupsAgain(t *testing.T) {
	e := withOperators(t)
	// the user API sends the groups with the new name: the store deletes and adds them again
	require.NoError(t, e.users.Update(inSystem(byOperator("")),
		&users.User{Username: "new@example.com", Groups: []string{users.Administrators, "Support"}}, "op3@example.com"))
	assert.Equal(t, []accountRow{{Username: "new@example.com", Changes: "login", OldLogin: "op3@example.com",
		Recipients: "op2@example.com,op3@example.com,new@example.com"}}, e.operatorRenames(t))
	assert.Len(t, e.operatorNotices(t), 1, "one notice, the rename")

	// renamed, and Administrators taken in the same call: the rename and the demotion
	mustExec(t, e.super, "DELETE FROM operator_access_notices")
	require.NoError(t, e.users.Update(inSystem(byOperator("")), &users.User{Username: "newer@example.com", Groups: []string{}}, "new@example.com"))
	ns := e.operatorNotices(t)
	require.Len(t, ns, 2)
	assert.Equal(t, "account", ns[0].Kind)
	assert.Equal(t, row{Tenant: "_system", Username: "newer@example.com", Kind: "removed", Groups: "Administrators",
		Actor: "op@example.com", Recipients: "op2@example.com,newer@example.com", State: "pending"}, ns[1])
}

func TestAnOperatorRenamedAndBackInOneTransactionTellsNothing(t *testing.T) {
	e := withOperators(t)
	rename := func(from, to string) func(tx *sqlx.Tx) error {
		return func(tx *sqlx.Tx) error {
			_, err := tx.Exec("UPDATE users SET username = $1 WHERE tenant_id = '_system' AND username = $2", to, from)
			return err
		}
	}
	require.NoError(t, postgres.InTenantID(byOperator(""), e.app, "_system", func(tx *sqlx.Tx) error {
		for _, f := range []func(*sqlx.Tx) error{rename("op3@example.com", "x@example.com"), rename("x@example.com", "op3@example.com")} {
			if err := f(tx); err != nil {
				return err
			}
		}
		return nil
	}))
	assert.Empty(t, e.operatorNotices(t))

	// a chain: one notice, from the first login to the last
	require.NoError(t, postgres.InTenantID(byOperator(""), e.app, "_system", func(tx *sqlx.Tx) error {
		for _, f := range []func(*sqlx.Tx) error{rename("op3@example.com", "x@example.com"), rename("x@example.com", "y@example.com")} {
			if err := f(tx); err != nil {
				return err
			}
		}
		return nil
	}))
	assert.Equal(t, []accountRow{{Username: "y@example.com", Changes: "login", OldLogin: "op3@example.com",
		Recipients: "op2@example.com,op3@example.com,y@example.com"}}, e.operatorRenames(t))
}

func TestRenamesOfOperatorsByTheCommandLineAndThemselves(t *testing.T) {
	e := withOperators(t)
	cli := inSystem(postgres.WithOperatorAccess(context.Background(), "cli:root", ""))
	require.NoError(t, e.users.Update(cli, &users.User{Username: "new@example.com"}, "op3@example.com"))
	// an operator renaming their own login: their new address is told, their old one made the change
	require.NoError(t, e.users.Update(inSystem(byOperator("")), &users.User{Username: "me@example.com"}, "op@example.com"))
	assert.Equal(t, []accountRow{
		{Username: "new@example.com", Changes: "login", OldLogin: "op3@example.com",
			Recipients: "op2@example.com,op@example.com,op3@example.com,new@example.com"},
		{Username: "me@example.com", Changes: "login", OldLogin: "op@example.com",
			Recipients: "new@example.com,op2@example.com,me@example.com"},
	}, e.operatorRenames(t))
	assert.Equal(t, "cli:root", e.operatorNotices(t)[0].Actor)

	// a member of the system tenant who is no operator: nothing
	mustExec(t, e.super, "DELETE FROM operator_access_notices")
	e.add(t, "_system", "helper@example.com", "Support")
	mustExec(t, e.super, "DELETE FROM operator_access_notices")
	require.NoError(t, e.users.Update(inSystem(byOperator("")), &users.User{Username: "helper2@example.com"}, "helper@example.com"))
	assert.Empty(t, e.operatorNotices(t))
}

// takeOver runs the signup's take-over of login's unproven account, for the organization org.
func (e *env) takeOver(t *testing.T, login, org string) bool {
	t.Helper()
	var ok bool
	require.NoError(t, postgres.InTenantID(context.Background(), e.app, "_system", func(tx *sqlx.Tx) error {
		return tx.Get(&ok, "SELECT rport_account_take_over($1, 'hash', $2)", login, org)
	}))
	return ok
}

func TestASignupTakingOverAnOperatorsAccount(t *testing.T) {
	e := withOperators(t)
	mustExec(t, e.owner, "INSERT INTO tenants (id, name) VALUES ('fresh', 'Fresh')")
	require.True(t, e.takeOver(t, "op3@example.com", "fresh"))

	assert.Equal(t, []string{"op2@example.com", "op@example.com"}, e.operators(t), "the membership became an invitation")
	var groups string
	require.NoError(t, e.super.Get(&groups, "SELECT groups FROM membership_invitations WHERE tenant_id = '_system' AND username = 'op3@example.com'"))
	assert.Equal(t, `["Administrators"]`, groups)
	assert.Equal(t, []row{{Tenant: "_system", Username: "op3@example.com", Kind: "removed", Groups: "Administrators",
		Actor: "signup:take-over", Recipients: "op2@example.com,op@example.com,op3@example.com", State: "pending"}},
		e.operatorNotices(t), "one notice: the removal, which says that it is an invitation now")

	// accepting it: an operator again, told as an invitation accepted
	mustExec(t, e.super, "DELETE FROM operator_access_notices")
	require.NoError(t, e.users.AcceptInvitation(in("_system"), "op3@example.com"))
	assert.Equal(t, []row{{Tenant: "_system", Username: "op3@example.com", Kind: "added", Groups: "Administrators",
		InvitedBy: "signup:take-over", Actor: "op3@example.com", Recipients: "op2@example.com,op@example.com", State: "pending"}},
		e.operatorNotices(t))
}

func TestASignupDoesntTakeOverTheLastOperator(t *testing.T) {
	e := newEnv(t)
	mustExec(t, e.owner, "INSERT INTO tenants (id, name) VALUES ('fresh', 'Fresh')")
	assert.False(t, e.takeOver(t, "op@example.com", "fresh"), "the last operator's account isn't taken over")
	assert.Equal(t, []string{"op@example.com"}, e.operators(t))
	var n int
	require.NoError(t, e.super.Get(&n, "SELECT count(*) FROM users WHERE tenant_id = 'fresh'"))
	assert.Zero(t, n)
	assert.Empty(t, e.operatorNotices(t))
}

// A rename unpins the operator's Google or Microsoft identity (migration 1700): the old owner's provider account no
// longer signs in, and whoever has the new address links theirs at the first sign-in.
func TestARenamedOperatorsSignIn(t *testing.T) {
	e := withOperators(t)
	const google, microsoft = "https://accounts.google.com", "https://login.microsoftonline.com/tid/v2.0"
	resolve := func(issuer, subject, email string) (login, outcome string) {
		var r struct {
			Login   *string `db:"login"`
			Outcome string  `db:"outcome"`
		}
		require.NoError(t, postgres.InTenantID(context.Background(), e.app, "_system", func(tx *sqlx.Tx) error {
			return tx.Get(&r, "SELECT login, outcome FROM rport_oidc_resolve($1, $2, $3, true, '', true, NULL, false, false)", issuer, subject, email)
		}))
		if r.Login != nil {
			login = *r.Login
		}
		return login, r.Outcome
	}
	login, outcome := resolve(google, "old-google", "op3@example.com")
	require.Equal(t, "op3@example.com", login, outcome)
	_, outcome = resolve(microsoft, "old-microsoft", "op3@example.com")
	require.Equal(t, "other_provider", outcome, "a second provider needs the first one's sign-in (the server asks for it)")

	require.NoError(t, e.users.Update(inSystem(byOperator("")), &users.User{Username: "new@example.com"}, "op3@example.com"))
	var pins int
	require.NoError(t, e.super.Get(&pins, "SELECT count(*) FROM account_identities"))
	assert.Zero(t, pins, "the pin was for the old login's owner")
	login, outcome = resolve(google, "old-google", "op3@example.com")
	assert.Equal(t, "unknown", outcome, "the old owner's Google account no longer signs in: %q", login)
	login, outcome = resolve(microsoft, "new-microsoft", "new@example.com")
	assert.Equal(t, "linked", outcome)
	assert.Equal(t, "new@example.com", login, "the new address's owner signs in as the operator")
}
