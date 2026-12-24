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
