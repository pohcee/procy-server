package operatoraccess

import (
	"context"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/jmoiron/sqlx"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/server/api/users"
	"github.com/pohcee/procy-server/server/operatoraccess"
	"github.com/pohcee/procy-server/server/storage/postgres"
	"github.com/pohcee/procy-server/server/storage/postgres/migrate"
	"github.com/pohcee/procy-server/server/storage/postgres/pgtest"
	pgusers "github.com/pohcee/procy-server/server/storage/postgres/users"
	"github.com/pohcee/procy-server/share/tenant"
)

func TestMain(m *testing.M) { pgtest.Main(m) }

// env is a migrated database whose schema owner is not a superuser (row-level security is forced on it, as in
// production), with the application role app, and super (a superuser, for reading everything back).
type env struct {
	app, owner, super *sqlx.DB
	users             *pgusers.Store
}

func mustExec(t *testing.T, db *sqlx.DB, q string, args ...any) {
	t.Helper()
	_, err := db.Exec(q, args...)
	require.NoError(t, err, q)
}

func openRole(t *testing.T, rawURL, role string) *sqlx.DB {
	t.Helper()
	u, err := url.Parse(rawURL)
	require.NoError(t, err)
	u.User = url.UserPassword(role, "pw")
	db, err := postgres.Open(context.Background(), u.String())
	require.NoError(t, err)
	t.Cleanup(func() { db.Close() })
	return db
}

// newEnv makes tenants acme (administrators alice and carol, member dave in Support) and beta (administrator bob),
// and the operator op (Administrators of the system tenant).
func newEnv(t *testing.T) *env {
	t.Helper()
	ctx := context.Background()
	d := pgtest.NewEmpty(t)
	suffix := strings.TrimPrefix(d.Name, "t_")
	owner, app := "own_"+suffix, "app_"+suffix
	for _, stmt := range []string{
		"CREATE ROLE " + owner + " LOGIN PASSWORD 'pw' NOSUPERUSER NOBYPASSRLS",
		"CREATE ROLE " + app + " LOGIN PASSWORD 'pw' NOSUPERUSER NOBYPASSRLS",
		"ALTER DATABASE " + d.Name + " OWNER TO " + owner,
		"ALTER SCHEMA public OWNER TO " + owner,
	} {
		mustExec(t, d.Owner, stmt)
	}
	t.Cleanup(func() {
		bg := context.Background()
		_, _ = d.Owner.ExecContext(bg, "ALTER DATABASE "+d.Name+" OWNER TO CURRENT_USER")
		_, _ = d.Owner.ExecContext(bg, "REASSIGN OWNED BY "+owner+" TO CURRENT_USER")
		_, _ = d.Owner.ExecContext(bg, "DROP OWNED BY "+owner+", "+app+" CASCADE")
		for _, r := range []string{app, owner} {
			_, _ = d.Owner.ExecContext(bg, "DROP ROLE IF EXISTS "+r)
		}
	})
	ownerDB := openRole(t, d.OwnerURL, owner)
	_, err := migrate.Up(ctx, ownerDB)
	require.NoError(t, err)
	require.NoError(t, migrate.GrantApp(ctx, ownerDB, app))
	e := &env{app: openRole(t, d.OwnerURL, app), owner: ownerDB, super: d.Owner}
	e.users = pgusers.New(e.app)
	mustExec(t, ownerDB, "INSERT INTO tenants (id, name) VALUES ('acme', 'Acme Corp'), ('beta', 'Beta')")
	e.add(t, "acme", "alice@example.com", users.Administrators)
	e.add(t, "acme", "carol@example.com", users.Administrators)
	e.add(t, "acme", "dave@example.com", "Support")
	e.add(t, "beta", "bob@example.com", users.Administrators)
	e.add(t, "_system", "op@example.com", users.Administrators)
	return e
}

func in(id string) context.Context { return tenant.WithID(context.Background(), tenant.ID(id)) }

func (e *env) add(t *testing.T, org, login string, groups ...string) {
	t.Helper()
	require.NoError(t, e.users.Add(in(org), &users.User{Username: login, Groups: groups}))
}

// join invites login to org with groups and accepts, as the operator API does for an operator adding itself.
func (e *env) join(ctx context.Context, t *testing.T, org, login, by string, groups ...string) {
	t.Helper()
	ctx = tenant.WithID(ctx, tenant.ID(org))
	require.NoError(t, e.users.Invite(ctx, login, groups, by))
	require.NoError(t, e.users.AcceptInvitation(ctx, login))
}

type row struct {
	Tenant     string `db:"tenant_id"`
	Username   string `db:"username"`
	Kind       string `db:"kind"`
	Groups     string `db:"groups"`
	InvitedBy  string `db:"invited_by"`
	Actor      string `db:"actor"`
	Reason     string `db:"reason"`
	Recipients string `db:"recipients"`
	State      string `db:"state"`
}

// notices are the organizations' notices (operatorNotices: the system tenant's).
func (e *env) notices(t *testing.T) []row {
	t.Helper()
	return e.noticesWhere(t, "tenant_id <> '_system'")
}

func (e *env) noticesWhere(t *testing.T, where string) []row {
	t.Helper()
	var rows []row
	require.NoError(t, e.super.Select(&rows, `SELECT tenant_id, username, kind, array_to_string(groups, ',') AS groups, invited_by,
		actor, reason, array_to_string(recipients, ',') AS recipients, state FROM operator_access_notices WHERE `+where+` ORDER BY id`))
	return rows
}

// byOperator is the context of a change of the operator API by op@example.com.
func byOperator(reason string) context.Context {
	return postgres.WithOperatorAccess(context.Background(), "op@example.com", reason)
}

func TestAnOperatorJoiningIsNoticedForTheOtherAdministrators(t *testing.T) {
	e := newEnv(t)
	e.join(byOperator("ticket 4711"), t, "acme", "op@example.com", "operator:op@example.com", users.Administrators)
	// and leaves again at once: the notice stays
	require.NoError(t, e.users.Delete(in("acme"), "op@example.com"))

	assert.Equal(t, []row{{Tenant: "acme", Username: "op@example.com", Kind: "joined", Groups: "Administrators",
		InvitedBy: "operator:op@example.com", Actor: "op@example.com", Reason: "ticket 4711",
		Recipients: "alice@example.com,carol@example.com", State: "pending"}},
		e.notices(t), "joining at once: no notice of the invitation")
}

func TestOnlyOperatorsAndTheOperatorAPIAreNoticed(t *testing.T) {
	e := newEnv(t)
	e.join(context.Background(), t, "acme", "bob@example.com", "alice@example.com", users.Administrators)
	e.add(t, "beta", "erin@example.com", "Support")
	require.NoError(t, e.users.Update(in("acme"), &users.User{Groups: []string{users.Administrators}}, "dave@example.com"))
	assert.Empty(t, e.notices(t))
}

func TestAnInvitationKeepsTheReasonUntilAccepted(t *testing.T) {
	e := newEnv(t)
	e.add(t, "_system", "op2@example.com", users.Administrators)
	require.NoError(t, e.users.Invite(tenant.WithID(byOperator("covering for op"), "acme"),
		"op2@example.com", []string{"Support"}, "operator:op@example.com"))
	require.NoError(t, e.users.AcceptInvitation(in("acme"), "op2@example.com"))
	assert.Equal(t, []row{{Tenant: "acme", Username: "op2@example.com", Kind: "invited", Groups: "Support",
		InvitedBy: "operator:op@example.com", Actor: "op@example.com", Reason: "covering for op",
		Recipients: "alice@example.com,carol@example.com", State: "pending"}, {Tenant: "acme", Username: "op2@example.com", Kind: "joined",
		Groups: "Support", InvitedBy: "operator:op@example.com", Actor: "op2@example.com", Reason: "covering for op",
		Recipients: "alice@example.com,carol@example.com", State: "pending"}},
		e.notices(t), "told when invited, and when accepted (by the operator who accepted)")
}

func TestGroupsAnOperatorGains(t *testing.T) {
	e := newEnv(t)
	e.join(context.Background(), t, "beta", "op@example.com", "bob@example.com", "Viewers")
	require.Len(t, e.notices(t), 1)

	// the user store rewrites every group: only the one added counts
	require.NoError(t, e.users.Update(in("beta"), &users.User{Groups: []string{"Viewers", users.Administrators}}, "op@example.com"))
	// the same groups again, and a removal: nothing gained
	require.NoError(t, e.users.Update(in("beta"), &users.User{Groups: []string{"Viewers", users.Administrators}}, "op@example.com"))
	require.NoError(t, e.users.Update(in("beta"), &users.User{Groups: []string{users.Administrators}}, "op@example.com"))

	ns := e.notices(t)
	require.Len(t, ns, 4)
	assert.Equal(t, row{Tenant: "beta", Username: "op@example.com", Kind: "groups", Groups: "Administrators",
		Recipients: "bob@example.com", State: "pending"}, ns[1], "changed by an administrator: whoever it was, the organization's audit log has it")
	for _, n := range ns[2:] {
		assert.Equal(t, "groups", n.Kind)
		assert.Empty(t, n.Groups, "gains nothing")
	}
}

func TestAMemberWhoBecomesAnOperator(t *testing.T) {
	e := newEnv(t)
	e.add(t, "beta", "dave-b@example.com", users.Administrators) // another member of beta, not an operator
	// dave, a member of acme, joins the system tenant
	require.NoError(t, e.users.Invite(tenant.WithID(byOperator(""), "_system"), "dave@example.com", []string{users.Administrators}, "operator:op@example.com"))
	require.NoError(t, e.users.AcceptInvitation(in("_system"), "dave@example.com"))
	assert.Equal(t, []row{{Tenant: "acme", Username: "dave@example.com", Kind: "operator", Groups: "Support",
		InvitedBy: "operator:op@example.com", Actor: "dave@example.com", Recipients: "alice@example.com,carol@example.com", State: "pending"}},
		e.notices(t))
}

func TestANoticeIsPartOfTheChangesTransaction(t *testing.T) {
	e := newEnv(t)
	err := postgres.InTenantID(context.Background(), e.app, "acme", func(tx *sqlx.Tx) error {
		if _, err := tx.Exec("SELECT set_config('rport.join_account', 'op@example.com', true)"); err != nil {
			return err
		}
		if _, err := tx.Exec("INSERT INTO users (tenant_id, username) VALUES ('acme', 'op@example.com')"); err != nil {
			return err
		}
		return assert.AnError
	})
	require.ErrorIs(t, err, assert.AnError)
	assert.Empty(t, e.notices(t), "rolled back with the change")
}

func TestTheNoticesAreTheDatabasesOnly(t *testing.T) {
	e := newEnv(t)
	e.join(context.Background(), t, "acme", "op@example.com", "operator:op@example.com", users.Administrators)
	e.join(context.Background(), t, "beta", "op@example.com", "operator:op@example.com", users.Administrators)
	ctx := context.Background()

	// an organization sees its own notices only, and can't change them
	var tenants []string
	require.NoError(t, postgres.InTenantID(ctx, e.app, "acme", func(tx *sqlx.Tx) error {
		return tx.Select(&tenants, "SELECT tenant_id FROM operator_access_notices")
	}))
	assert.Equal(t, []string{"acme"}, tenants)
	for _, q := range []string{
		"DELETE FROM operator_access_notices",
		"UPDATE operator_access_notices SET state = 'sent'",
		"INSERT INTO operator_access_notices (tenant_id, username, kind) VALUES ('acme', 'x', 'joined')",
		"SELECT * FROM rport_operator_access_claim(10, '1 minute')",
		"SELECT rport_operator_access_audit(1, '{}')",
	} {
		err := postgres.InTenantID(ctx, e.app, "acme", func(tx *sqlx.Tx) error {
			_, err := tx.Exec(q)
			return err
		})
		assert.Error(t, err, q)
	}
	assert.Len(t, e.notices(t), 2)
}

func TestStoreClaimAuditSetLatest(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	start := time.Now().Add(-time.Minute)
	e.join(postgres.WithOperatorAccess(ctx, "op@example.com", "ticket 1"), t, "acme", "op@example.com", "operator:op@example.com", users.Administrators)
	s := Store{DB: e.app}

	latest, err := s.Latest(ctx, "acme", "op@example.com", start)
	require.NoError(t, err)
	require.NotNil(t, latest)
	assert.Equal(t, []string{"alice@example.com", "carol@example.com"}, latest.Recipients)
	assert.Equal(t, operatoraccess.KindJoined, latest.Kind)
	none, err := s.Latest(ctx, "beta", "op@example.com", start)
	require.NoError(t, err)
	assert.Nil(t, none)

	ns, err := s.Claim(ctx, 10, time.Minute)
	require.NoError(t, err)
	require.Len(t, ns, 1)
	n := ns[0]
	assert.Equal(t, "acme", n.Organization)
	assert.Equal(t, "Acme Corp", n.OrganizationName)
	assert.Equal(t, "op@example.com", n.Operator)
	assert.Equal(t, []string{users.Administrators}, n.Groups)
	assert.Equal(t, "ticket 1", n.Reason)
	assert.Equal(t, operatoraccess.StatePending, n.State)
	assert.WithinDuration(t, time.Now(), n.CreatedAt, time.Minute)

	again, err := s.Claim(ctx, 10, time.Minute)
	require.NoError(t, err)
	assert.Empty(t, again, "held by the first claim")

	written, err := s.Audit(ctx, n.ID, `{"kind":"joined"}`)
	require.NoError(t, err)
	assert.True(t, written)
	written, err = s.Audit(ctx, n.ID, `{"kind":"joined"}`)
	require.NoError(t, err)
	assert.False(t, written, "once")
	var audit []struct {
		Username    string `db:"username"`
		Application string `db:"application"`
		Action      string `db:"action"`
		Affected    string `db:"affected_id"`
		Request     string `db:"request"`
	}
	require.NoError(t, postgres.InTenantID(ctx, e.app, "acme", func(tx *sqlx.Tx) error {
		return tx.Select(&audit, "SELECT username, application, action, affected_id, request FROM auditlog WHERE application = $1", operatoraccess.AuditApplication)
	}))
	require.Len(t, audit, 1, "in the organization's own audit log")
	assert.Equal(t, "op@example.com", audit[0].Username)
	assert.Equal(t, "join", audit[0].Action)
	assert.Equal(t, `{"kind":"joined"}`, audit[0].Request)

	now := time.Now()
	require.NoError(t, s.Set(ctx, n.ID, operatoraccess.Update{Claim: n.Claim, State: operatoraccess.StateDispatched, NotificationID: "nid", Tries: 1,
		NextTry: now.Add(-time.Second), DispatchedAt: &now}))
	ns, err = s.Claim(ctx, 10, time.Minute)
	require.NoError(t, err)
	require.Len(t, ns, 1, "due for its check")
	assert.Equal(t, operatoraccess.StateDispatched, ns[0].State)
	assert.Equal(t, "nid", ns[0].NotificationID)
	assert.True(t, ns[0].Audited)
	require.NotNil(t, ns[0].DispatchedAt)
	require.NoError(t, s.Set(ctx, n.ID, operatoraccess.Update{Claim: ns[0].Claim, State: operatoraccess.StateSent, NotificationID: "nid", Tries: 1, NextTry: now}))
	ns, err = s.Claim(ctx, 10, 0)
	require.NoError(t, err)
	assert.Empty(t, ns, "done")
}

func TestStoreMarksAmongTheMembers(t *testing.T) {
	e := newEnv(t)
	e.join(byOperator(""), t, "acme", "op@example.com", "operator:op@example.com", users.Administrators)
	require.NoError(t, e.users.Add(tenant.WithID(byOperator(""), "acme"), &users.User{Username: "helper@example.net", Groups: []string{"Support"}}))
	s := Store{DB: e.app}
	got, err := s.Marks(in("acme"), []string{"alice@example.com", "op@example.com", "helper@example.net", "nobody@example.com"})
	require.NoError(t, err)
	assert.Equal(t, map[string]operatoraccess.Mark{
		"op@example.com":     {Operator: true, AddedByOperator: true, Told: true},
		"helper@example.net": {AddedByOperator: true, Told: true},
	}, got)
	// a new organization's first administrator, and an operator who was a member before the upgrade: nobody was told
	mustExec(t, e.owner, "INSERT INTO tenants (id, name) VALUES ('gamma', 'Gamma')")
	require.NoError(t, e.users.Add(tenant.WithID(byOperator(""), "gamma"), &users.User{Username: "first@example.org", Groups: []string{users.Administrators}}))
	e.join(context.Background(), t, "gamma", "op@example.com", "first@example.org", users.Administrators)
	mustExec(t, e.super, "DELETE FROM operator_access_notices WHERE tenant_id = 'gamma' AND username = 'op@example.com'")
	got, err = s.Marks(in("gamma"), []string{"first@example.org", "op@example.com"})
	require.NoError(t, err)
	assert.Equal(t, map[string]operatoraccess.Mark{
		"first@example.org": {AddedByOperator: true},
		"op@example.com":    {Operator: true},
	}, got)
	got, err = s.Marks(in("beta"), []string{"op@example.com", "helper@example.net"})
	require.NoError(t, err)
	assert.Empty(t, got, "not members of beta: not marked there")
}

// H1: whatever the login, a membership or invitation of the operator API is told, when it is made and when such an
// invitation is accepted.
func TestTheOperatorAPIAddingAnyLoginIsNoticed(t *testing.T) {
	e := newEnv(t)
	// a new account of a login that is no operator (an address the operator controls, say)
	require.NoError(t, e.users.Add(tenant.WithID(byOperator("migration"), "acme"),
		&users.User{Username: "helper@example.net", Groups: []string{users.Administrators}}))
	// an existing ordinary account (bob, of beta), invited: told now, and again when accepted
	require.NoError(t, e.users.Invite(tenant.WithID(byOperator("audit"), "acme"), "bob@example.com", []string{users.Administrators}, "operator:op@example.com"))
	require.NoError(t, e.users.AcceptInvitation(in("acme"), "bob@example.com"))

	assert.Equal(t, []row{
		{Tenant: "acme", Username: "helper@example.net", Kind: "added", Groups: "Administrators", InvitedBy: "operator:op@example.com",
			Actor: "op@example.com", Reason: "migration", Recipients: "alice@example.com,carol@example.com", State: "pending"},
		{Tenant: "acme", Username: "bob@example.com", Kind: "invited", Groups: "Administrators", InvitedBy: "operator:op@example.com",
			Actor: "op@example.com", Reason: "audit", Recipients: "alice@example.com,carol@example.com,helper@example.net", State: "pending"},
		{Tenant: "acme", Username: "bob@example.com", Kind: "added", Groups: "Administrators", InvitedBy: "operator:op@example.com",
			Actor: "bob@example.com", Reason: "audit", Recipients: "alice@example.com,carol@example.com,helper@example.net", State: "pending"},
	}, e.notices(t))

	var added []string
	require.NoError(t, e.super.Select(&added, "SELECT username FROM users WHERE tenant_id = 'acme' AND operator_added_by <> '' ORDER BY username"))
	assert.Equal(t, []string{"bob@example.com", "helper@example.net"}, added)
}

func TestAResendOrAnAdministratorsInvitationTellsNothing(t *testing.T) {
	e := newEnv(t)
	require.NoError(t, e.users.Invite(tenant.WithID(byOperator(""), "acme"), "bob@example.com", []string{"Support"}, "operator:op@example.com"))
	require.Len(t, e.notices(t), 1)
	// the operator console's resend: the same invitation, no rport.access_by
	require.NoError(t, postgres.InTenantID(context.Background(), e.app, "acme", func(tx *sqlx.Tx) error {
		_, err := tx.Exec("UPDATE membership_invitations SET created_at = now(), invited_by = 'operator:op@example.com' WHERE username = 'bob@example.com'")
		return err
	}))
	assert.Len(t, e.notices(t), 1)
	// an administrator invites a login of their own: nothing of the operator API's
	require.NoError(t, e.users.Invite(in("beta"), "dave@example.com", []string{"Support"}, "bob@example.com"))
	require.NoError(t, e.users.AcceptInvitation(in("beta"), "dave@example.com"))
	assert.Len(t, e.notices(t), 1)
}

func TestANewOrganizationsFirstAdministrator(t *testing.T) {
	e := newEnv(t)
	mustExec(t, e.owner, "INSERT INTO tenants (id, name) VALUES ('gamma', 'Gamma')")
	require.NoError(t, e.users.Add(tenant.WithID(byOperator(""), "gamma"), &users.User{Username: "first@example.org", Groups: []string{users.Administrators}}))
	require.NoError(t, e.users.Add(tenant.WithID(byOperator(""), "gamma"), &users.User{Username: "later@example.net", Groups: []string{users.Administrators}}))
	ns := e.notices(t)
	require.Len(t, ns, 2)
	assert.Empty(t, ns[0].Recipients, "the customer's first administrator: nobody to tell (not themselves)")
	assert.Equal(t, "first@example.org", ns[1].Recipients, "a later addition is told to the administrators there were")
}

// H2: an operator's move of a device tells the source organization in the move's transaction.
func TestAnOperatorsMoveIsNoticed(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	mustExec(t, e.owner, "INSERT INTO tenants (id, name) VALUES ('gamma', 'Gamma')")
	var recipients string
	move := func(client string) error {
		return postgres.InTenantID(ctx, e.app, "gamma", func(tx *sqlx.Tx) error {
			if _, err := tx.Exec(`INSERT INTO clients_auth (tenant_id, id, password) VALUES ('gamma', $1, 'x')`, "auth-"+client); err != nil {
				return err
			}
			if _, err := tx.Exec(`INSERT INTO clients (tenant_id, id, client_auth_id, details) VALUES ('gamma', $1, $2, '{}')`, client, "auth-"+client); err != nil {
				return err
			}
			return tx.Get(&recipients, "SELECT array_to_string(rport_operator_access_moved('acme', $1, 'Front desk', 'gamma', 'op@example.com', 'asked'), ',')", client)
		})
	}
	require.NoError(t, move("dev-1"))
	assert.Equal(t, "alice@example.com,carol@example.com", recipients)
	var got []struct {
		Kind       string `db:"kind"`
		Device     string `db:"device_id"`
		Name       string `db:"device_name"`
		Target     string `db:"target"`
		TargetName string `db:"target_name"`
		Audited    bool   `db:"audited"`
	}
	require.NoError(t, e.super.Select(&got, "SELECT kind, device_id, device_name, target, target_name, audited FROM operator_access_notices WHERE tenant_id = 'acme'"))
	require.Len(t, got, 1)
	assert.Equal(t, "moved", got[0].Kind)
	assert.Equal(t, "dev-1", got[0].Device)
	assert.Equal(t, "Front desk", got[0].Name)
	assert.Equal(t, "gamma", got[0].Target)
	assert.Equal(t, "Gamma", got[0].TargetName)
	assert.True(t, got[0].Audited, "the move has its own audit entries")

	// only for a device that is in the target
	err := postgres.InTenantID(ctx, e.app, "gamma", func(tx *sqlx.Tx) error {
		_, err := tx.Exec("SELECT rport_operator_access_moved('acme', 'nope', '', 'gamma', 'op@example.com', '')")
		return err
	})
	assert.Error(t, err)
}

func TestStoreSetIsFencedAndAllowsOnlyValidChanges(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	e.join(context.Background(), t, "acme", "op@example.com", "operator:op@example.com", users.Administrators)
	s := Store{DB: e.app}
	first, err := s.Claim(ctx, 10, 0)
	require.NoError(t, err)
	require.Len(t, first, 1)
	second, err := s.Claim(ctx, 10, time.Minute)
	require.NoError(t, err)
	require.Len(t, second, 1, "the first claim's lease ran out")

	// the stalled first node can't overwrite what the second does
	err = s.Set(ctx, first[0].ID, operatoraccess.Update{Claim: first[0].Claim, State: operatoraccess.StateFailed, NextTry: time.Now()})
	assert.ErrorIs(t, err, operatoraccess.ErrSuperseded)

	n := second[0]
	err = s.Set(ctx, n.ID, operatoraccess.Update{Claim: n.Claim, State: operatoraccess.StateSent, NextTry: time.Now()})
	assert.ErrorContains(t, err, "invalid state change from pending to sent")
	err = s.Set(ctx, n.ID, operatoraccess.Update{Claim: n.Claim, State: operatoraccess.StateSummarized, NextTry: time.Now()})
	assert.Error(t, err)
	err = s.Set(ctx, n.ID, operatoraccess.Update{Claim: n.Claim, State: operatoraccess.StateNoChange, NextTry: time.Now()})
	assert.ErrorContains(t, err, "invalid state change from pending to no_change", "a join gains something")
	require.NoError(t, s.Set(ctx, n.ID, operatoraccess.Update{Claim: n.Claim, State: operatoraccess.StateNoMail, NextTry: time.Now()}))
	err = s.Set(ctx, n.ID, operatoraccess.Update{Claim: n.Claim, State: operatoraccess.StatePending, NextTry: time.Now()})
	assert.ErrorContains(t, err, "invalid state change from no_mail to pending", "final")
}

func TestStoreSummarizesOldNotices(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	e.add(t, "_system", "op2@example.com", users.Administrators)
	mustExec(t, e.super, "DELETE FROM operator_access_notices WHERE tenant_id = '_system'") // op was told
	e.add(t, "acme", "gone@example.com", users.Administrators)
	require.NoError(t, e.users.Delete(tenant.WithID(byOperator(""), "acme"), "gone@example.com"))
	e.join(context.Background(), t, "acme", "op@example.com", "operator:op@example.com", users.Administrators)
	e.join(context.Background(), t, "acme", "op2@example.com", "operator:op2@example.com", "Support")
	e.join(context.Background(), t, "beta", "op@example.com", "operator:op@example.com", users.Administrators)
	mustExec(t, e.super, "UPDATE operator_access_notices SET created_at = now() - interval '8 days'")
	// carol is no administrator any more (not through the operator API)
	mustExec(t, e.super, "DELETE FROM users WHERE tenant_id = 'acme' AND username = 'carol@example.com'")
	s := Store{DB: e.app}
	ns, err := s.Claim(ctx, 10, time.Minute)
	require.NoError(t, err)
	require.Len(t, ns, 4)
	lead := ns[0]
	require.Equal(t, "acme", lead.Organization)
	require.Equal(t, operatoraccess.KindRemoved, lead.Kind)

	sum, err := s.Summarize(ctx, lead, time.Now().Add(-operatoraccess.StaleAfter))
	require.NoError(t, err)
	require.Len(t, sum, 3, "the organization's old notices, not beta's")
	assert.Equal(t, lead.ID, sum[0].ID)
	assert.True(t, sum[0].Summary)
	assert.Equal(t, operatoraccess.StateSummarized, sum[2].State)
	assert.Equal(t, "op2@example.com", sum[2].Operator)
	assert.Equal(t, []string{"alice@example.com", "gone@example.com"}, sum[0].SummaryTo,
		"the administrators now (not the operators it is about), and the one an operator removed")

	// the other copy this node holds is out of date now
	err = s.Set(ctx, ns[1].ID, operatoraccess.Update{Claim: ns[1].Claim, State: operatoraccess.StateNoMail, NextTry: time.Now()})
	assert.ErrorIs(t, err, operatoraccess.ErrSuperseded)
	// an out of date lead gets nothing
	stale, err := s.Summarize(ctx, operatoraccess.Notice{ID: lead.ID, Claim: lead.Claim - 1}, time.Now())
	require.NoError(t, err)
	assert.Empty(t, stale)
}

// N1: a device an operator moves into an organization is told there too, without naming where it came from.
func TestAMoveIntoAnOrganizationIsNoticedThere(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	require.NoError(t, postgres.InTenantID(ctx, e.app, "beta", func(tx *sqlx.Tx) error {
		if _, err := tx.Exec(`INSERT INTO clients_auth (tenant_id, id, password) VALUES ('beta', 'auth-dev-1', 'x')`); err != nil {
			return err
		}
		if _, err := tx.Exec(`INSERT INTO clients (tenant_id, id, client_auth_id, details) VALUES ('beta', 'dev-1', 'auth-dev-1', '{}')`); err != nil {
			return err
		}
		_, err := tx.Exec("SELECT rport_operator_access_moved('acme', 'dev-1', 'Front desk', 'beta', 'op@example.com', 'asked')")
		return err
	}))
	var got []struct {
		Tenant     string `db:"tenant_id"`
		Kind       string `db:"kind"`
		Device     string `db:"device_id"`
		Name       string `db:"device_name"`
		Target     string `db:"target"`
		TargetName string `db:"target_name"`
		Recipients string `db:"recipients"`
		Audited    bool   `db:"audited"`
	}
	require.NoError(t, e.super.Select(&got, `SELECT tenant_id, kind, device_id, device_name, target, target_name,
		array_to_string(recipients, ',') AS recipients, audited FROM operator_access_notices ORDER BY id`))
	require.Len(t, got, 2)
	assert.Equal(t, "acme", got[0].Tenant)
	assert.Equal(t, "moved", got[0].Kind)
	in := got[1]
	assert.Equal(t, "beta", in.Tenant)
	assert.Equal(t, "moved_in", in.Kind)
	assert.Equal(t, "dev-1", in.Device)
	assert.Equal(t, "Front desk", in.Name)
	assert.Empty(t, in.Target, "the source isn't named to the target")
	assert.Empty(t, in.TargetName)
	assert.Equal(t, "bob@example.com", in.Recipients)
	assert.True(t, in.Audited, "the move has its own audit entries in the target")
}

// N2: an administrator the operator API (or rportd org) removes is told, with the remaining ones; while an
// organization has nobody else to tell, the administrators an operator removed in the last 30 days are told.
func TestAnOperatorRemovingAnAdministratorIsNoticed(t *testing.T) {
	e := newEnv(t)
	require.NoError(t, e.users.Delete(tenant.WithID(byOperator(""), "acme"), "alice@example.com"))
	// an administrator's own removal of a member tells nobody
	require.NoError(t, e.users.Delete(in("acme"), "dave@example.com"))
	assert.Equal(t, []row{{Tenant: "acme", Username: "alice@example.com", Kind: "removed", Groups: "Administrators",
		Actor: "op@example.com", Recipients: "carol@example.com,alice@example.com", State: "pending"}}, e.notices(t))

	// remove beta's only administrator, then add another: bob is told
	require.NoError(t, e.users.Delete(tenant.WithID(byOperator(""), "beta"), "bob@example.com"))
	require.NoError(t, e.users.Add(tenant.WithID(byOperator(""), "beta"), &users.User{Username: "new@example.net", Groups: []string{users.Administrators}}))
	ns := e.notices(t)
	require.Len(t, ns, 3)
	assert.Equal(t, "bob@example.com", ns[1].Recipients, "the removed administrator, nobody else")
	assert.Equal(t, "added", ns[2].Kind)
	assert.Equal(t, "bob@example.com", ns[2].Recipients, "nobody else to tell: the administrator an operator removed")

	// older than 30 days: not any more
	mustExec(t, e.super, "UPDATE operator_access_notices SET created_at = now() - interval '31 days' WHERE kind = 'removed'")
	require.NoError(t, e.users.Delete(tenant.WithID(byOperator(""), "beta"), "new@example.net"))
	require.NoError(t, e.users.Add(tenant.WithID(byOperator(""), "beta"), &users.User{Username: "newer@example.net", Groups: []string{users.Administrators}}))
	ns = e.notices(t)
	assert.Equal(t, "new@example.net", ns[len(ns)-1].Recipients)
}

// N3: an invitation is the operator API's only when its transaction says so (rport.access_by), whatever invited_by
// reads: an administrator whose login starts with "operator:" makes ordinary invitations.
func TestAnInvitationIsTheOperatorsOnlyByItsTransaction(t *testing.T) {
	e := newEnv(t)
	e.add(t, "beta", "operator:op@example.com", users.Administrators)
	require.NoError(t, e.users.Invite(in("beta"), "dave@example.com", []string{users.Administrators}, "operator:op@example.com"))
	require.NoError(t, e.users.AcceptInvitation(in("beta"), "dave@example.com"))
	assert.Empty(t, e.notices(t))
	var added string
	require.NoError(t, e.super.Get(&added, "SELECT operator_added_by FROM users WHERE tenant_id = 'beta' AND username = 'dave@example.com'"))
	assert.Empty(t, added)

	// an operator accepting such an invitation is told as an operator's join, invited by a member
	e.add(t, "_system", "op2@example.com", users.Administrators)
	require.NoError(t, e.users.Invite(in("beta"), "op2@example.com", []string{"Support"}, "operator:op@example.com"))
	require.NoError(t, e.users.AcceptInvitation(in("beta"), "op2@example.com"))
	ns := e.notices(t)
	require.Len(t, ns, 1)
	assert.Equal(t, "joined", ns[0].Kind)
	assert.Equal(t, "member:operator:op@example.com", ns[0].InvitedBy, "not mistaken for the operator API")
}

// P4: Administrators an operator takes away count like a removal (the member is told, and is told later while
// nobody else is left); an operator leaving tells nobody.
func TestAnOperatorTakingAdministratorsAwayIsNoticed(t *testing.T) {
	e := newEnv(t)
	e.join(byOperator(""), t, "beta", "op@example.com", "operator:op@example.com", users.Administrators)
	require.NoError(t, e.users.Update(tenant.WithID(byOperator(""), "beta"), &users.User{Groups: []string{"Viewers"}}, "bob@example.com"))
	ns := e.notices(t)
	require.Len(t, ns, 2)
	assert.Equal(t, row{Tenant: "beta", Username: "bob@example.com", Kind: "groups", Groups: "Viewers", Actor: "op@example.com",
		Recipients: "bob@example.com", State: "pending"}, ns[1], "the operator who did it isn't told; bob is")
	var removed string
	require.NoError(t, e.super.Get(&removed, "SELECT array_to_string(removed, ',') FROM operator_access_notices WHERE username = 'bob@example.com'"))
	assert.Equal(t, "Administrators", removed)

	// the operator leaves: nothing to tell
	require.NoError(t, e.users.Delete(tenant.WithID(byOperator(""), "beta"), "op@example.com"))
	assert.Len(t, e.notices(t), 2)

	// nobody left with an address: bob, demoted by the operator, is told
	require.NoError(t, e.users.Add(tenant.WithID(byOperator(""), "beta"), &users.User{Username: "new@example.net", Groups: []string{users.Administrators}}))
	ns = e.notices(t)
	require.Len(t, ns, 3)
	assert.Equal(t, "bob@example.com", ns[2].Recipients)

	// the demotion can't be closed as gaining nothing
	s := Store{DB: e.app}
	claimed, err := s.Claim(context.Background(), 10, time.Minute)
	require.NoError(t, err)
	for _, n := range claimed {
		if n.Operator == "bob@example.com" {
			assert.Equal(t, []string{"Administrators"}, n.Removed)
			err := s.Set(context.Background(), n.ID, operatoraccess.Update{Claim: n.Claim, State: operatoraccess.StateNoChange, NextTry: time.Now()})
			assert.ErrorContains(t, err, "invalid state change from pending to no_change")
		}
	}
}

type accountRow struct {
	Username   string `db:"username"`
	Changes    string `db:"changes"`
	OldLogin   string `db:"old_login"`
	Recipients string `db:"recipients"`
}

func (e *env) accountNotices(t *testing.T) []accountRow {
	t.Helper()
	var rows []accountRow
	require.NoError(t, e.super.Select(&rows, `SELECT username, array_to_string(changes, ',') AS changes, old_login,
		array_to_string(recipients, ',') AS recipients FROM operator_access_notices WHERE kind = 'account' ORDER BY id`))
	return rows
}

// M2: an operator's change of how another member signs in is told to the member and the administrators, with what
// changed and nothing secret; an ordinary administrator's, and the operator's own, tell nobody.
func TestAnOperatorChangingASignInIsNoticed(t *testing.T) {
	e := newEnv(t)
	e.join(byOperator(""), t, "acme", "op@example.com", "operator:op@example.com", users.Administrators)
	before := len(e.notices(t))
	acme := tenant.WithID(context.Background(), "acme")
	opInAcme := tenant.WithID(byOperator(""), "acme")

	// an administrator's changes
	require.NoError(t, e.users.Update(acme, &users.User{Password: "$2a$hash-by-alice", TotP: "SECRETA"}, "dave@example.com"))
	require.NoError(t, e.users.Update(acme, &users.User{Username: "dave2@example.com"}, "dave@example.com"))
	require.NoError(t, e.users.Update(acme, &users.User{Username: "dave@example.com"}, "dave2@example.com"))
	// the operator's own
	require.NoError(t, e.users.Update(opInAcme, &users.User{TwoFASendTo: "+100"}, "op@example.com"))
	assert.Len(t, e.notices(t), before, "nothing to tell")

	// the operator's: a second factor and where its codes go, in one transaction
	require.NoError(t, e.users.Update(opInAcme, &users.User{TotP: "SECRETB", TwoFASendTo: "+200"}, "dave@example.com"))
	ns := e.accountNotices(t)
	require.Len(t, ns, 1)
	assert.Equal(t, accountRow{Username: "dave@example.com", Changes: "second_factor,second_factor_address",
		Recipients: "alice@example.com,carol@example.com,dave@example.com"}, ns[0])
	var raw string
	require.NoError(t, e.super.Get(&raw, "SELECT row_to_json(n)::text FROM operator_access_notices n WHERE kind = 'account'"))
	assert.NotContains(t, raw, "SECRETB")
	assert.NotContains(t, raw, "+200")

	// the sign-in method
	require.NoError(t, postgres.InTenant(opInAcme, e.app, func(tx *sqlx.Tx) error {
		_, err := tx.Exec("UPDATE users SET sign_in = 'password' WHERE tenant_id = 'acme' AND username = 'dave@example.com'")
		return err
	}))
	ns = e.accountNotices(t)
	require.Len(t, ns, 2)
	assert.Equal(t, "sign_in_method", ns[1].Changes)

	// renamed twice and given a password in one transaction: one notice, from the first login
	require.NoError(t, postgres.InTenant(opInAcme, e.app, func(tx *sqlx.Tx) error {
		for _, q := range []string{
			"UPDATE users SET username = 'd2@example.com' WHERE tenant_id = 'acme' AND username = 'dave@example.com'",
			"UPDATE users SET username = 'd3@example.com' WHERE tenant_id = 'acme' AND username = 'd2@example.com'",
			"SELECT rport_set_account('d3@example.com', 'x', NULL, NULL, NULL)",
		} {
			if _, err := tx.Exec(q); err != nil {
				return err
			}
		}
		return nil
	}))
	ns = e.accountNotices(t)
	require.Len(t, ns, 3)
	assert.Equal(t, accountRow{Username: "d3@example.com", Changes: "login,password", OldLogin: "dave@example.com",
		Recipients: "alice@example.com,carol@example.com,dave@example.com,d3@example.com"}, ns[2], "not the login in between")
}

// L1: the notices of one transaction are claimed together and gathered into one email to all their recipients.
func TestStoreGathersATransactionsNotices(t *testing.T) {
	e := newEnv(t)
	e.add(t, "acme", "t1@example.net", "Team")
	e.add(t, "acme", "t2@example.net", "Team")
	e.add(t, "acme", "t3@example.net", "Team")
	require.NoError(t, e.users.DeleteGroup(tenant.WithID(byOperator(""), "acme"), "Team"))
	s := Store{DB: e.app}
	claimed, err := s.Claim(context.Background(), 1, time.Minute)
	require.NoError(t, err)
	require.Len(t, claimed, 3, "the transaction's other notices with the first")
	assert.Equal(t, claimed[0].TxID, claimed[2].TxID)
	got, err := s.Gather(context.Background(), claimed[0], claimed[1:])
	require.NoError(t, err)
	require.Len(t, got, 3)
	assert.True(t, got[0].Summary)
	assert.Equal(t, []string{"alice@example.com", "carol@example.com"}, got[0].SummaryTo)
	for _, n := range got[1:] {
		assert.Equal(t, operatoraccess.StateSummarized, n.State)
	}
	// claimed again by an out-of-date claim: nothing
	again, err := s.Gather(context.Background(), claimed[0], claimed[1:])
	require.NoError(t, err)
	assert.Empty(t, again)
	// a retry of the email sends the same
	sum, err := s.Summarize(context.Background(), got[0], time.Now())
	require.NoError(t, err)
	assert.Len(t, sum, 3)
}

// lastRecipients are the recipients of the newest notice.
func (e *env) lastRecipients(t *testing.T) []string {
	t.Helper()
	var r string
	require.NoError(t, e.super.Get(&r, "SELECT array_to_string(recipients, ',') FROM operator_access_notices ORDER BY id DESC LIMIT 1"))
	return strings.Split(r, ",")
}

// pushOuts is an operator in acme (alice and carol its administrators, added by nobody's operator) with the ways to
// push an administrator out.
type pushOuts struct {
	e  *env
	op context.Context
}

func newPushOuts(t *testing.T) pushOuts {
	e := newEnv(t)
	e.join(byOperator(""), t, "acme", "op@example.com", "operator:op@example.com", users.Administrators)
	return pushOuts{e: e, op: tenant.WithID(byOperator(""), "acme")}
}

func (p pushOuts) demote(t *testing.T, login string) {
	t.Helper()
	require.NoError(t, p.e.users.Update(p.op, &users.User{Groups: []string{"Viewers"}}, login))
}

func (p pushOuts) remove(t *testing.T, login string) {
	t.Helper()
	require.NoError(t, p.e.users.Delete(p.op, login))
}

func (p pushOuts) rename(t *testing.T, from, to string) {
	t.Helper()
	require.NoError(t, p.e.users.Update(p.op, &users.User{Username: to}, from))
}

func (p pushOuts) addAdmin(t *testing.T, login string) []string {
	t.Helper()
	require.NoError(t, p.e.users.Add(p.op, &users.User{Username: login, Groups: []string{users.Administrators}}))
	return p.e.lastRecipients(t)
}

// The reviewer's sequence: demoted administrators keep hearing of what follows while the only administrators left
// are ones an operator added, also after one of them is renamed.
func TestPushedOutAdministratorsDemoted(t *testing.T) {
	p := newPushOuts(t)
	p.demote(t, "alice@example.com")
	assert.ElementsMatch(t, []string{"carol@example.com", "alice@example.com"}, p.e.lastRecipients(t))
	p.demote(t, "carol@example.com")
	assert.Contains(t, p.e.lastRecipients(t), "carol@example.com")
	assert.ElementsMatch(t, []string{"alice@example.com", "carol@example.com"}, p.addAdmin(t, "alias@evil.example"))
	assert.ElementsMatch(t, []string{"alias@evil.example", "alice@example.com", "carol@example.com"}, p.addAdmin(t, "alias2@evil.example"))
	// the demoted alice renamed: her own notice goes to her old address, and so do the later ones
	p.rename(t, "alice@example.com", "alice@evil.example")
	assert.Contains(t, p.e.lastRecipients(t), "alice@example.com")
	got := p.addAdmin(t, "alias3@evil.example")
	assert.Subset(t, got, []string{"alice@example.com", "carol@example.com"})
	assert.NotContains(t, got, "alice@evil.example")
}

func TestPushedOutAdministratorsRemoved(t *testing.T) {
	p := newPushOuts(t)
	p.remove(t, "alice@example.com")
	assert.ElementsMatch(t, []string{"carol@example.com", "alice@example.com"}, p.e.lastRecipients(t))
	p.remove(t, "carol@example.com")
	assert.Equal(t, []string{"carol@example.com"}, p.e.lastRecipients(t)[len(p.e.lastRecipients(t))-1:])
	assert.Subset(t, p.addAdmin(t, "alias@evil.example"), []string{"alice@example.com", "carol@example.com"})
	assert.Subset(t, p.addAdmin(t, "alias2@evil.example"), []string{"alias@evil.example", "alice@example.com", "carol@example.com"})
}

// Renamed administrators: the original addresses, not the ones in between.
func TestPushedOutAdministratorsRenamed(t *testing.T) {
	p := newPushOuts(t)
	p.rename(t, "alice@example.com", "a1@evil.example")
	assert.ElementsMatch(t, []string{"carol@example.com", "alice@example.com", "a1@evil.example"}, p.e.lastRecipients(t))
	p.rename(t, "carol@example.com", "c1@evil.example")
	p.rename(t, "a1@evil.example", "a2@evil.example")
	got := p.e.lastRecipients(t)
	assert.Subset(t, got, []string{"alice@example.com", "a2@evil.example", "carol@example.com"})
	assert.NotContains(t, got, "a1@evil.example", "the one in between")
	got = p.addAdmin(t, "alias@evil.example")
	assert.ElementsMatch(t, []string{"a2@evil.example", "c1@evil.example", "alice@example.com", "carol@example.com"}, got)
}

func TestPushedOutAdministratorsMixed(t *testing.T) {
	p := newPushOuts(t)
	p.rename(t, "carol@example.com", "c1@evil.example")
	p.demote(t, "alice@example.com")
	p.remove(t, "c1@evil.example")
	assert.Contains(t, p.e.lastRecipients(t), "carol@example.com", "the removal of a renamed one goes to the original too")
	assert.Subset(t, p.addAdmin(t, "alias@evil.example"), []string{"alice@example.com", "carol@example.com"})
	// a demoted, then renamed one counts as pushed out by the rename too
	p.rename(t, "alice@example.com", "a1@evil.example")
	assert.Subset(t, p.addAdmin(t, "alias2@evil.example"), []string{"alice@example.com", "carol@example.com"})
}

// With an independent administrator left, the removed one hears of their own removal and nothing after it.
func TestPushedOutAdministratorWithAnIndependentOneLeft(t *testing.T) {
	p := newPushOuts(t)
	p.remove(t, "carol@example.com")
	assert.ElementsMatch(t, []string{"alice@example.com", "carol@example.com"}, p.e.lastRecipients(t))
	assert.Equal(t, []string{"alice@example.com"}, p.addAdmin(t, "alias@evil.example"))
	assert.ElementsMatch(t, []string{"alice@example.com", "alias@evil.example"}, p.addAdmin(t, "alias2@evil.example"))
	// an administrator the operator renamed isn't independent
	p.rename(t, "alice@example.com", "a1@evil.example")
	got := p.addAdmin(t, "alias3@evil.example")
	assert.Subset(t, got, []string{"alice@example.com", "carol@example.com"})
}

// An account an operator renamed never counts as independent, however long ago: its address may be the operator's.
func TestPushedOutAdministratorsLongAfterARename(t *testing.T) {
	p := newPushOuts(t)
	p.rename(t, "alice@example.com", "a1@evil.example")
	mustExec(t, p.e.super, "UPDATE operator_access_notices SET created_at = now() - interval '31 days'")
	p.remove(t, "carol@example.com")
	assert.Contains(t, p.addAdmin(t, "alias@evil.example"), "carol@example.com")
}
