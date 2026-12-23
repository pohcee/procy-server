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
	Reason     string `db:"reason"`
	Recipients string `db:"recipients"`
	State      string `db:"state"`
}

func (e *env) notices(t *testing.T) []row {
	t.Helper()
	var rows []row
	require.NoError(t, e.super.Select(&rows, `SELECT tenant_id, username, kind, array_to_string(groups, ',') AS groups, invited_by,
		reason, array_to_string(recipients, ',') AS recipients, state FROM operator_access_notices ORDER BY id`))
	return rows
}

func TestAnOperatorJoiningIsNoticedForTheOtherAdministrators(t *testing.T) {
	e := newEnv(t)
	e.join(postgres.WithAccessReason(context.Background(), "ticket 4711"), t, "acme", "op@example.com", "operator:op@example.com", users.Administrators)
	// and leaves again at once: the notice stays
	require.NoError(t, e.users.Delete(in("acme"), "op@example.com"))

	assert.Equal(t, []row{{Tenant: "acme", Username: "op@example.com", Kind: "joined", Groups: "Administrators",
		InvitedBy: "operator:op@example.com", Reason: "ticket 4711", Recipients: "alice@example.com,carol@example.com", State: "pending"}},
		e.notices(t))
}

func TestOnlyOperatorsAreNoticed(t *testing.T) {
	e := newEnv(t)
	e.join(context.Background(), t, "acme", "bob@example.com", "alice@example.com", users.Administrators)
	e.add(t, "beta", "erin@example.com", "Support")
	require.NoError(t, e.users.Update(in("acme"), &users.User{Groups: []string{users.Administrators}}, "dave@example.com"))
	assert.Empty(t, e.notices(t))
}

func TestAnInvitationKeepsTheReasonUntilAccepted(t *testing.T) {
	e := newEnv(t)
	e.add(t, "_system", "op2@example.com", users.Administrators)
	require.NoError(t, e.users.Invite(tenant.WithID(postgres.WithAccessReason(context.Background(), "covering for op"), "acme"),
		"op2@example.com", []string{"Support"}, "operator:op@example.com"))
	assert.Empty(t, e.notices(t), "nothing gained before the invitation is accepted")
	require.NoError(t, e.users.AcceptInvitation(in("acme"), "op2@example.com"))
	assert.Equal(t, []row{{Tenant: "acme", Username: "op2@example.com", Kind: "joined", Groups: "Support",
		InvitedBy: "operator:op@example.com", Reason: "covering for op", Recipients: "alice@example.com,carol@example.com", State: "pending"}},
		e.notices(t))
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
		Recipients: "bob@example.com", State: "pending"}, ns[1])
	for _, n := range ns[2:] {
		assert.Equal(t, "groups", n.Kind)
		assert.Empty(t, n.Groups, "gains nothing")
	}
}

func TestAMemberWhoBecomesAnOperator(t *testing.T) {
	e := newEnv(t)
	e.add(t, "beta", "dave-b@example.com", users.Administrators) // another member of beta, not an operator
	// dave, a member of acme, joins the system tenant
	e.join(context.Background(), t, "_system", "dave@example.com", "operator:op@example.com", users.Administrators)
	assert.Equal(t, []row{{Tenant: "acme", Username: "dave@example.com", Kind: "operator", Groups: "Support",
		InvitedBy: "operator:op@example.com", Recipients: "alice@example.com,carol@example.com", State: "pending"}}, e.notices(t))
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
	e.join(postgres.WithAccessReason(ctx, "ticket 1"), t, "acme", "op@example.com", "operator:op@example.com", users.Administrators)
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

	written, err := s.Audit(ctx, n.ID, `{"email":"queued"}`)
	require.NoError(t, err)
	assert.True(t, written)
	written, err = s.Audit(ctx, n.ID, `{"email":"queued"}`)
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
	assert.Equal(t, `{"email":"queued"}`, audit[0].Request)

	now := time.Now()
	require.NoError(t, s.Set(ctx, n.ID, operatoraccess.Update{State: operatoraccess.StateDispatched, NotificationID: "nid", Tries: 1,
		NextTry: now.Add(-time.Second), DispatchedAt: &now}))
	ns, err = s.Claim(ctx, 10, time.Minute)
	require.NoError(t, err)
	require.Len(t, ns, 1, "due for its check")
	assert.Equal(t, operatoraccess.StateDispatched, ns[0].State)
	assert.Equal(t, "nid", ns[0].NotificationID)
	assert.True(t, ns[0].Audited)
	require.NotNil(t, ns[0].DispatchedAt)
	require.NoError(t, s.Set(ctx, n.ID, operatoraccess.Update{State: operatoraccess.StateSent, NotificationID: "nid", Tries: 1, NextTry: now}))
	ns, err = s.Claim(ctx, 10, 0)
	require.NoError(t, err)
	assert.Empty(t, ns, "done")
}

func TestStoreOperatorsAmongTheMembers(t *testing.T) {
	e := newEnv(t)
	e.join(context.Background(), t, "acme", "op@example.com", "operator:op@example.com", users.Administrators)
	s := Store{DB: e.app}
	got, err := s.Operators(in("acme"), []string{"alice@example.com", "op@example.com", "nobody@example.com"})
	require.NoError(t, err)
	assert.Equal(t, map[string]bool{"op@example.com": true}, got)
	got, err = s.Operators(in("beta"), []string{"op@example.com"})
	require.NoError(t, err)
	assert.Empty(t, got, "not a member of beta: not marked there")
}
