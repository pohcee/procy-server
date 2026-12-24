package pgserver

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jmoiron/sqlx"

	chserver "github.com/pohcee/procy-server/server"
	"github.com/pohcee/procy-server/server/api/users"
	"github.com/pohcee/procy-server/server/auditlog"
	"github.com/pohcee/procy-server/server/clients"
	"github.com/pohcee/procy-server/server/clients/clientdata"
	"github.com/pohcee/procy-server/server/clients/clienttunnel"
	"github.com/pohcee/procy-server/server/operator"
	"github.com/pohcee/procy-server/server/operatoraccess"
	"github.com/pohcee/procy-server/server/storage/postgres"
	"github.com/pohcee/procy-server/share/tenant"
)

// ClientMover is the Postgres chserver.ClientMover. One transaction on the application role does the whole move,
// switching rport.tenant_id between the two tenants, so row-level security checks every row it reads and writes:
//
//   - in the source: the client's record (clients), the state a device process reported (client_state), its stored
//     tunnels and its credential (clients_auth) are read and deleted; rport_release_moved_client (migration 1930)
//     replaces its session in the registry with an expired one, so the node holding the connection closes it on its
//     next renewal, and drops its admission;
//   - in the target: the user must be an administrator (unless an operator moves it), the client id must be free,
//     and device_admit_client (migration 1350) must admit it (an active tenant with a place left under its device
//     limit, counted across the cluster and serialized with devices connecting there); then the same rows are
//     written there, the credential with the same hash, so the device logs in to the target without a change. The
//     client's ACL (allowed user groups) is cleared: the groups are the source's. The saved credentials
//     (client_credentials) and known hosts (client_known_hosts) go away with the source's row and aren't written:
//     they are the source's, and its vault key encrypts them.
//
// The client_auth_ids trigger moves the credential's tenant with the row, so a device logging in after the commit
// lands in the target and before it in the source, never in both. The audit logs of both tenants (and with an
// operator, the system tenant's) record the move in the same transaction.
type ClientMover struct {
	db   *sqlx.DB
	keep *time.Duration
	now  func() time.Time
	// mailReady: [smtp] is usable, so an operator's move is emailed to the source's and the target's administrators
	mailReady bool
}

var _ chserver.ClientMover = (*ClientMover)(nil)

// NewClientMover returns the mover on db (application role). keep is how long disconnected clients are kept (nil:
// forever), which device limits count by, as for DeviceTenants.
func NewClientMover(db *sqlx.DB, keep *time.Duration) *ClientMover {
	// the clock the client store's purge rule uses (tests move it)
	return &ClientMover{db: db, keep: keep, now: func() time.Time { return clientdata.Now() }}
}

type movedClientRow struct {
	ClientAuthID   string     `db:"client_auth_id"`
	DisconnectedAt *time.Time `db:"disconnected_at"`
	Details        string     `db:"details"`
}

type movedStateRow struct {
	ClientAuthID   string     `db:"client_auth_id"`
	DisconnectedAt *time.Time `db:"disconnected_at"`
	Details        string     `db:"details"`
	FirstSeenAt    time.Time  `db:"first_seen_at"`
	ReportedAt     time.Time  `db:"reported_at"`
}

type movedTunnelRow struct {
	ID             string     `db:"id"`
	CreatedAt      *time.Time `db:"created_at"`
	Name           *string    `db:"name"`
	Scheme         *string    `db:"scheme"`
	RemoteIP       *string    `db:"remote_ip"`
	RemotePort     *int       `db:"remote_port"`
	ACL            *string    `db:"acl"`
	PublicPort     *int       `db:"public_port"`
	FurtherOptions *string    `db:"further_options"`
}

// MoveClient implements chserver.ClientMover.
func (m *ClientMover) MoveClient(ctx context.Context, mv chserver.ClientMove) (*chserver.MovedClient, error) {
	if mv.ClientID == "" {
		return nil, chserver.ErrMoveNotFound
	}
	if mv.From == mv.To {
		return nil, chserver.ErrMoveSameOrganization
	}
	if reservedTenant(mv.To) {
		return nil, chserver.ErrMoveTargetUnknown
	}
	if reservedTenant(mv.From) {
		return nil, chserver.ErrMoveNotFound
	}
	var out *chserver.MovedClient
	err := postgres.InTenantID(ctx, m.db, mv.From, func(tx *sqlx.Tx) error {
		var err error
		out, err = m.move(ctx, tx, mv)
		return err
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

func reservedTenant(id tenant.ID) bool { return id == "" || strings.HasPrefix(string(id), "_") }

func (m *ClientMover) move(ctx context.Context, tx *sqlx.Tx, mv chserver.ClientMove) (*chserver.MovedClient, error) {
	s, err := m.readSource(ctx, tx, mv)
	if err != nil {
		return nil, err
	}
	if err := m.checkTarget(ctx, tx, mv); err != nil {
		return nil, err
	}
	if err := m.transfer(ctx, tx, mv, s); err != nil {
		return nil, err
	}
	id, authID, tunnels := mv.ClientID, s.authID, s.tunnels
	out := &chserver.MovedClient{ClientID: id, ClientAuthID: authID, From: mv.From, To: mv.To, StoredTunnels: len(tunnels)}
	audited := []tenant.ID{mv.From, mv.To}
	if mv.Operator {
		audited = append(audited, operator.SystemTenant)
	}
	for _, tid := range audited {
		if err := m.audit(ctx, tx, tid, mv, out); err != nil {
			return nil, err
		}
	}
	if mv.Operator {
		// the source's and the target's administrators are told (operatoraccess), in this transaction
		var raw string
		if err := tx.GetContext(ctx, &raw, "SELECT array_to_json(rport_operator_access_moved($1, $2, $3, $4, $5, $6))::text",
			string(mv.From), id, s.name(id), string(mv.To), mv.By.Username, mv.Reason); err != nil {
			return nil, fmt.Errorf("move client: the notices to the organizations' administrators: %w", moveGrantHint(err))
		}
		var recipients []string
		if err := json.Unmarshal([]byte(raw), &recipients); err != nil {
			return nil, fmt.Errorf("move client: the notices to the organizations' administrators: %w", err)
		}
		out.AccessNotice = operatoraccess.AnswerFor(recipients, m.mailReady)
	}
	return out, nil
}

// moveGrantHint adds to a permission error how to give the application role the client-move privileges.
func moveGrantHint(err error) error {
	if isCode(err, "42501") {
		return fmt.Errorf("%w (give the application role the client-move privileges: run \"rportd migrate --grant-to ROLE\" as the schema owner)", err)
	}
	return err
}

// name is the client's name, as its record or state has it ("" when neither does).
func (s *movedSource) name(id string) string {
	if s.rec != nil {
		if c, err := clients.DecodeStoredClient(clients.StoredClient{ID: id, ClientAuthID: s.rec.ClientAuthID, Details: s.rec.Details}, nil); err == nil {
			if n := c.GetName(); n != "" {
				return n
			}
		}
	}
	if s.state != nil {
		var d struct {
			Name string `json:"name"`
		}
		if json.Unmarshal([]byte(s.state.Details), &d) == nil {
			return d.Name
		}
	}
	return ""
}

// movedSource is what a move takes from the source organization, read under lock.
type movedSource struct {
	rec     *movedClientRow
	state   *movedStateRow
	authID  string
	cred    movedCredential
	tunnels []movedTunnelRow
}

type movedCredential struct {
	ID       string         `db:"id"`
	Password sql.NullString `db:"password"`
}

// readSource locks and reads the client of mv in the source: its rows, its credential (refused when other
// clients log in with it) and its stored tunnels.
func (m *ClientMover) readSource(ctx context.Context, tx *sqlx.Tx, mv chserver.ClientMove) (*movedSource, error) {
	src, id := string(mv.From), mv.ClientID
	// a device known only from its state gets its row: a new door of it waits for the lock on that
	if _, err := postgres.LockClient(ctx, tx, mv.From, id); err != nil {
		return nil, fmt.Errorf("move client: lock the client: %w", err)
	}
	// the source: the client's rows, locked until the commit
	var rec *movedClientRow
	var recs []movedClientRow
	if err := tx.SelectContext(ctx, &recs, `SELECT client_auth_id, disconnected_at, details FROM clients
		WHERE tenant_id = $1 AND id = $2 FOR UPDATE`, src, id); err != nil {
		return nil, fmt.Errorf("move client: read the client: %w", err)
	}
	if len(recs) > 0 {
		rec = &recs[0]
	}
	var state *movedStateRow
	var states []movedStateRow
	if err := tx.SelectContext(ctx, &states, `SELECT client_auth_id, disconnected_at, details::text AS details, first_seen_at, reported_at
		FROM client_state WHERE tenant_id = $1 AND client_id = $2 FOR UPDATE`, src, id); err != nil {
		return nil, fmt.Errorf("move client: read the client's state: %w", err)
	}
	if len(states) > 0 {
		state = &states[0]
	}
	if rec == nil && state == nil {
		return nil, chserver.ErrMoveNotFound
	}
	// its doors name a second device, which stays; a new one waits for the lock on the client's row (foreign key)
	var doors []string
	if err := tx.SelectContext(ctx, &doors, `SELECT d.name FROM doors d
		WHERE d.tenant_id = $1 AND (d.entry_client_id = $2 OR d.exit_client_id = $2 OR EXISTS (SELECT 1 FROM door_members m
			WHERE m.tenant_id = d.tenant_id AND m.door_id = d.id AND m.client_id = $2)) ORDER BY d.name, d.id`, src, id); err != nil {
		return nil, fmt.Errorf("move client: read its tunnels between devices: %w", err)
	}
	if len(doors) > 0 {
		return nil, &chserver.MoveHasDoorsError{Doors: doors}
	}
	// the credential as client_records shows it: the reported one when there is a state row
	authID := ""
	if rec != nil {
		authID = rec.ClientAuthID
	}
	if state != nil {
		authID = state.ClientAuthID
	}

	var cred movedCredential
	err := tx.GetContext(ctx, &cred, "SELECT id, password FROM clients_auth WHERE tenant_id = $1 AND id = $2 FOR UPDATE", src, authID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, chserver.ErrMoveNoCredential
	}
	if err != nil {
		return nil, fmt.Errorf("move client: read the credential: %w", err)
	}
	// the other clients logging in with it (both tables: client_records shows one row per client); the credential
	// can move only with its one client
	var others []string
	if err := tx.SelectContext(ctx, &others, `SELECT id FROM client_records
		WHERE tenant_id = $1 AND client_auth_id = $2 AND id <> $3 ORDER BY id LIMIT 3`, src, authID, id); err != nil {
		return nil, fmt.Errorf("move client: other clients of the credential: %w", err)
	}
	if len(others) > 0 {
		return nil, fmt.Errorf("%w (%s)", chserver.ErrMoveSharedCredential, strings.Join(others, ", "))
	}
	var tunnels []movedTunnelRow
	if err := tx.SelectContext(ctx, &tunnels, `SELECT id, created_at, name, scheme, remote_ip, remote_port, acl, public_port, further_options
		FROM stored_tunnels WHERE tenant_id = $1 AND client_id = $2 ORDER BY id`, src, id); err != nil {
		return nil, fmt.Errorf("move client: read the stored tunnels: %w", err)
	}

	return &movedSource{rec: rec, state: state, authID: authID, cred: cred, tunnels: tunnels}, nil
}

// checkTarget checks the target of mv in tx: the mover administers it (unless an operator moves), it is active,
// has no client of the same id, and admits one more device (its admission lock is held until the commit).
func (m *ClientMover) checkTarget(ctx context.Context, tx *sqlx.Tx, mv chserver.ClientMove) error {
	dst, id := string(mv.To), mv.ClientID
	// the target
	var status string
	err := tx.GetContext(ctx, &status, "SELECT status FROM tenants WHERE id = $1", dst)
	missing := errors.Is(err, sql.ErrNoRows)
	if err != nil && !missing {
		return fmt.Errorf("move client: read the target: %w", err)
	}
	if err := setTenant(ctx, tx, mv.To); err != nil {
		return err
	}
	if !mv.Operator {
		// the same answer whether the organization exists or not
		var admin bool
		if err := tx.GetContext(ctx, &admin, `SELECT EXISTS (SELECT 1 FROM user_groups
			WHERE tenant_id = $1 AND username = $2 AND group_name = $3)`, dst, mv.By.Username, users.Administrators); err != nil {
			return fmt.Errorf("move client: check the target's administrators: %w", err)
		}
		if !admin {
			return chserver.ErrMoveNotAdmin
		}
	}
	if missing || status == "reserved" {
		return chserver.ErrMoveTargetUnknown
	}
	if status != chserver.TenantStatusActive {
		return fmt.Errorf("%w (it is %s)", chserver.ErrMoveTargetInactive, status)
	}
	var taken bool
	if err := tx.GetContext(ctx, &taken, "SELECT EXISTS (SELECT 1 FROM client_records WHERE tenant_id = $1 AND id = $2)", dst, id); err != nil {
		return fmt.Errorf("move client: check the target's clients: %w", err)
	}
	if taken {
		return chserver.ErrMoveIDTaken
	}
	// the device limit, as for a device connecting there: under the target's admission lock until the commit, and
	// the client takes its place at once
	a, err := m.admit(ctx, tx, mv.To, id)
	if err != nil {
		return err
	}
	switch a.Refused {
	case "":
	case chserver.RefusedLimit:
		return fmt.Errorf("%w (%d of %d devices)", chserver.ErrMoveTargetLimit, a.Clients, a.MaxClients)
	default:
		return fmt.Errorf("%w (it is %s)", chserver.ErrMoveTargetInactive, a.Status)
	}

	return nil
}

// transfer moves the client of s from the source of mv to its target in tx: the credential, the client, its state
// and its stored tunnels; it arrives disconnected and its session in the source ends.
func (m *ClientMover) transfer(ctx context.Context, tx *sqlx.Tx, mv chserver.ClientMove, s *movedSource) error {
	src, dst, id := string(mv.From), string(mv.To), mv.ClientID
	rec, state, authID, cred, tunnels := s.rec, s.state, s.authID, s.cred, s.tunnels
	// out of the source; the credential first leaves (its id is unique across tenants)
	if err := setTenant(ctx, tx, mv.From); err != nil {
		return err
	}
	for _, q := range []string{
		"DELETE FROM client_state WHERE tenant_id = $1 AND client_id = $2",
		// the stored tunnels go with it (ON DELETE CASCADE)
		"DELETE FROM clients WHERE tenant_id = $1 AND id = $2",
	} {
		if _, err := tx.ExecContext(ctx, q, src, id); err != nil {
			return fmt.Errorf("move client: delete from the source: %w", err)
		}
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM clients_auth WHERE tenant_id = $1 AND id = $2", src, authID); err != nil {
		return fmt.Errorf("move client: delete the credential from the source: %w", err)
	}
	if _, err := tx.ExecContext(ctx, "SELECT rport_release_moved_client($1, $2)", src, id); err != nil {
		return fmt.Errorf("move client: end its session in the source: %w", grantHint(err))
	}

	// into the target, disconnected: the connection it has (to the source) ends, and its login to the target stores
	// it connected again
	now := m.now()
	if rec != nil && rec.DisconnectedAt == nil {
		rec.DisconnectedAt = &now
	}
	if state != nil && state.DisconnectedAt == nil {
		state.DisconnectedAt = &now
	}
	if err := setTenant(ctx, tx, mv.To); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "INSERT INTO clients_auth (tenant_id, id, password) VALUES ($1, $2, $3)", dst, cred.ID, cred.Password); err != nil {
		return fmt.Errorf("move client: add the credential to the target: %w", err)
	}
	if rec != nil {
		details, err := forTheTarget(id, rec.ClientAuthID, rec.DisconnectedAt, rec.Details, true)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO clients (tenant_id, id, client_auth_id, disconnected_at, details)
			VALUES ($1, $2, $3, $4, $5)`, dst, id, rec.ClientAuthID, rec.DisconnectedAt, details); err != nil {
			return fmt.Errorf("move client: add the client to the target: %w", err)
		}
	}
	if state != nil {
		details, err := forTheTarget(id, state.ClientAuthID, state.DisconnectedAt, state.Details, false)
		if err != nil {
			return err
		}
		state.Details = details
		if _, err := tx.ExecContext(ctx, `INSERT INTO client_state (tenant_id, client_id, client_auth_id, disconnected_at, details, first_seen_at, reported_at)
			VALUES ($1, $2, $3, $4, $5::jsonb, $6, $7)`, dst, id, state.ClientAuthID, state.DisconnectedAt, state.Details,
			state.FirstSeenAt, state.ReportedAt); err != nil {
			return fmt.Errorf("move client: add the client's state to the target: %w", err)
		}
	}
	for _, t := range tunnels {
		if _, err := tx.ExecContext(ctx, `INSERT INTO stored_tunnels (tenant_id, id, client_id, created_at, name, scheme, remote_ip,
			remote_port, acl, public_port, further_options) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11)`,
			dst, t.ID, id, t.CreatedAt, t.Name, t.Scheme, t.RemoteIP, t.RemotePort, t.ACL, t.PublicPort, t.FurtherOptions); err != nil {
			return fmt.Errorf("move client: add stored tunnel %q to the target: %w", t.ID, err)
		}
	}

	return nil
}

// admit runs device_admit_client for the target in tx (it sets and restores rport.tenant_id itself).
func (m *ClientMover) admit(ctx context.Context, tx *sqlx.Tx, tid tenant.ID, clientID string) (chserver.Admission, error) {
	var cutoff *time.Time
	if m.keep != nil {
		c := m.now().Add(-*m.keep)
		cutoff = &c
	}
	var row struct {
		Decision   string        `db:"decision"`
		Status     string        `db:"tenant_status"`
		Clients    int           `db:"clients"`
		MaxClients sql.NullInt64 `db:"max_clients"`
	}
	if err := tx.GetContext(ctx, &row, "SELECT decision, tenant_status, clients, max_clients FROM device_admit_client($1, $2, $3)",
		string(tid), clientID, cutoff); err != nil {
		return chserver.Admission{}, fmt.Errorf("move client: admission to %q: %w", tid, err)
	}
	a := chserver.Admission{Status: row.Status, Clients: row.Clients, MaxClients: int(row.MaxClients.Int64)}
	switch row.Decision {
	case "admitted":
	case "refused_limit":
		a.Refused = chserver.RefusedLimit
	case "refused_status":
		a.Refused = chserver.RefusedStatus
	default:
		return chserver.Admission{}, fmt.Errorf("move client: admission to %q: unknown decision %q", tid, row.Decision)
	}
	return a, nil
}

// forTheTarget returns the stored client document details (of the clients row, or with acl false of client_state)
// as the target gets it: without the tunnels that are open (opened by people of the source: they would open again in
// the target as the tunnels of the device's previous session, #96), and without allowed user groups (they name the
// source's groups; the clients row has them).
func forTheTarget(id, authID string, disconnected *time.Time, details string, acl bool) (string, error) {
	c, err := clients.DecodeStoredClient(clients.StoredClient{ID: id, ClientAuthID: authID, DisconnectedAt: disconnected,
		Details: details}, nil)
	if err != nil {
		return "", fmt.Errorf("move client: read the stored client: %w", err)
	}
	c.SetTunnels([]*clienttunnel.Tunnel{})
	if acl {
		c.SetAllowedUserGroups([]string{})
	}
	sc, err := clients.EncodeStoredClient(c)
	if err != nil {
		return "", fmt.Errorf("move client: write the stored client: %w", err)
	}
	return sc.Details, nil
}

// moveAudit is the request of a move's audit log entries. From is left out of the target's entry when a platform
// operator moved the client: the target isn't told whose device it was.
type moveAudit struct {
	From          tenant.ID `json:"from,omitempty"`
	To            tenant.ID `json:"to"`
	ClientAuthID  string    `json:"client_auth_id"`
	StoredTunnels int       `json:"stored_tunnels"`
}

func (m *ClientMover) audit(ctx context.Context, tx *sqlx.Tx, tid tenant.ID, mv chserver.ClientMove, out *chserver.MovedClient) error {
	if err := setTenant(ctx, tx, tid); err != nil {
		return err
	}
	from := out.From
	if mv.Operator && tid == out.To {
		from = ""
	}
	b, err := json.Marshal(moveAudit{From: from, To: out.To, ClientAuthID: out.ClientAuthID, StoredTunnels: out.StoredTunnels})
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO auditlog (tenant_id, timestamp, username, remote_ip, application, action, affected_id, client_id, request)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $7, $8)`,
		string(tid), m.now().UTC(), mv.By.Username, mv.By.RemoteIP, auditlog.ApplicationClient, auditlog.ActionMove, out.ClientID, string(b))
	if err != nil {
		return fmt.Errorf("move client: audit log of %q: %w", tid, err)
	}
	return nil
}

// ReleaseMovedClient implements chserver.ClientMover: when the client's credential is in another tenant than from
// and the client has a live session in from (its login raced the move), that session is ended as the move does.
func (m *ClientMover) ReleaseMovedClient(ctx context.Context, from tenant.ID, clientID, clientAuthID string) error {
	return postgres.InTenantID(ctx, m.db, from, func(tx *sqlx.Tx) error {
		var stray bool
		err := tx.GetContext(ctx, &stray, `SELECT EXISTS (SELECT 1 FROM client_sessions
				WHERE tenant_id = $1 AND client_id = $2 AND lease_until > now())
			AND EXISTS (SELECT 1 FROM client_auth_ids WHERE id = $3 AND tenant_id <> $1)`, string(from), clientID, clientAuthID)
		if err != nil || !stray {
			return err
		}
		if _, err := tx.ExecContext(ctx, "SELECT rport_release_moved_client($1, $2)", string(from), clientID); err != nil {
			return fmt.Errorf("release moved client %q: %w", clientID, grantHint(err))
		}
		return nil
	})
}

func setTenant(ctx context.Context, tx *sqlx.Tx, tid tenant.ID) error {
	if _, err := tx.ExecContext(ctx, "SELECT set_config($1, $2, true)", postgres.TenantSetting, string(tid)); err != nil {
		return fmt.Errorf("move client: set tenant: %w", err)
	}
	return nil
}
