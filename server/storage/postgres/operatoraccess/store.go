// Package operatoraccess is the Postgres operatoraccess.Store: the notices the triggers of migration 2330 write, read
// and updated through its SECURITY DEFINER functions in transactions of the system tenant.
package operatoraccess

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jmoiron/sqlx"

	"github.com/pohcee/procy-server/server/operatoraccess"
	"github.com/pohcee/procy-server/server/storage/postgres"
	"github.com/pohcee/procy-server/share/tenant"
)

// SystemTenant is the platform operators' tenant (operator.SystemTenant).
const SystemTenant tenant.ID = "_system"

// Store is the notices on db (the application role).
type Store struct {
	DB *sqlx.DB
}

var _ operatoraccess.Store = Store{}

func (s Store) inSystem(ctx context.Context, fn func(tx *sqlx.Tx) error) error {
	err := postgres.InTenantID(ctx, s.DB, SystemTenant, fn)
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "42501" {
		// an application role granted before migration 2330
		return fmt.Errorf("%w (give the application role the operator privileges: run \"rportd migrate --grant-to ROLE\" as the schema owner)", err)
	}
	return err
}

type noticeRow struct {
	ID               int64      `db:"id"`
	Organization     string     `db:"tenant_id"`
	OrganizationName string     `db:"organization_name"`
	Username         string     `db:"username"`
	Kind             string     `db:"kind"`
	Groups           string     `db:"groups"`
	InvitedBy        string     `db:"invited_by"`
	Actor            string     `db:"actor"`
	Reason           string     `db:"reason"`
	DeviceID         string     `db:"device_id"`
	DeviceName       string     `db:"device_name"`
	Target           string     `db:"target"`
	TargetName       string     `db:"target_name"`
	Recipients       string     `db:"recipients"`
	CreatedAt        time.Time  `db:"created_at"`
	State            string     `db:"state"`
	Audited          bool       `db:"audited"`
	NotificationID   string     `db:"notification_id"`
	Tries            int        `db:"tries"`
	DispatchedAt     *time.Time `db:"dispatched_at"`
	Claim            int64      `db:"claim"`
	Summary          bool       `db:"summary"`
	SummaryTo        string     `db:"summary_to"`
	Removed          string     `db:"removed"`
	TxID             int64      `db:"txid"`
	Changes          string     `db:"changes"`
	OldLogin         string     `db:"old_login"`
}

func textList(raw string) ([]string, error) {
	var out []string
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		return nil, err
	}
	return out, nil
}

func (r noticeRow) notice() (operatoraccess.Notice, error) {
	groups, err := textList(r.Groups)
	if err != nil {
		return operatoraccess.Notice{}, err
	}
	recipients, err := textList(r.Recipients)
	if err != nil {
		return operatoraccess.Notice{}, err
	}
	var summaryTo []string
	if r.SummaryTo != "" {
		if summaryTo, err = textList(r.SummaryTo); err != nil {
			return operatoraccess.Notice{}, err
		}
	}
	var removed []string
	if r.Removed != "" {
		if removed, err = textList(r.Removed); err != nil {
			return operatoraccess.Notice{}, err
		}
	}
	var changes []string
	if r.Changes != "" {
		if changes, err = textList(r.Changes); err != nil {
			return operatoraccess.Notice{}, err
		}
	}
	var dispatched *time.Time
	if r.DispatchedAt != nil {
		t := r.DispatchedAt.UTC()
		dispatched = &t
	}
	return operatoraccess.Notice{ID: r.ID, Organization: r.Organization, OrganizationName: r.OrganizationName, Operator: r.Username,
		Kind: r.Kind, Groups: groups, InvitedBy: r.InvitedBy, Actor: r.Actor, Reason: r.Reason, DeviceID: r.DeviceID, DeviceName: r.DeviceName,
		Target: r.Target, TargetName: r.TargetName, Recipients: recipients, CreatedAt: r.CreatedAt.UTC(), State: r.State, Audited: r.Audited,
		NotificationID: r.NotificationID, Tries: r.Tries, DispatchedAt: dispatched, Claim: r.Claim, Summary: r.Summary,
		SummaryTo: summaryTo, Removed: removed, TxID: r.TxID, Changes: changes, OldLogin: r.OldLogin}, nil
}

// noticeColumns are the columns of rport_operator_access_claim, rport_operator_access_summarize and
// rport_operator_access_gather, as noticeRow reads them.
const noticeColumns = `id, tenant_id, organization_name, username, kind, array_to_json(groups)::text AS groups, invited_by, actor,
	reason, device_id, device_name, target, target_name, array_to_json(recipients)::text AS recipients, created_at, state,
	audited, notification_id, tries, dispatched_at, claim, summary, array_to_json(summary_to)::text AS summary_to,
	array_to_json(removed)::text AS removed, txid, array_to_json(changes)::text AS changes, old_login`

func (s Store) notices(ctx context.Context, q string, args ...any) ([]operatoraccess.Notice, error) {
	return s.noticesAfter(ctx, "", q, args...)
}

// noticesAfter runs first (if any) and then q in one transaction of the system tenant.
func (s Store) noticesAfter(ctx context.Context, first, q string, args ...any) ([]operatoraccess.Notice, error) {
	var out []operatoraccess.Notice
	err := s.inSystem(ctx, func(tx *sqlx.Tx) error {
		if first != "" {
			if _, err := tx.ExecContext(ctx, first); err != nil {
				return err
			}
		}
		var rows []noticeRow
		if err := tx.SelectContext(ctx, &rows, q, args...); err != nil {
			return err
		}
		out = make([]operatoraccess.Notice, 0, len(rows))
		for _, r := range rows {
			n, err := r.notice()
			if err != nil {
				return err
			}
			out = append(out, n)
		}
		return nil
	})
	return out, err
}

// OperatorsSetting, on in a claim's transaction, hands out the notices to the platform operators as well (migration
// 2440): a node of an older release (0.37, 0.36) doesn't set it, so it leaves them to the nodes that can write their
// emails.
const OperatorsSetting = "rport.operator_access_operators"

// Claim implements operatoraccess.Store.
func (s Store) Claim(ctx context.Context, limit int, lease time.Duration) ([]operatoraccess.Notice, error) {
	out, err := s.noticesAfter(ctx, "SELECT set_config('"+OperatorsSetting+"', 'on', true)",
		"SELECT "+noticeColumns+" FROM rport_operator_access_claim($1, make_interval(secs => $2))", limit, lease.Seconds())
	if err != nil {
		return nil, fmt.Errorf("operator access notices: claim: %w", err)
	}
	return out, nil
}

// Summarize implements operatoraccess.Store.
func (s Store) Summarize(ctx context.Context, n operatoraccess.Notice, before time.Time) ([]operatoraccess.Notice, error) {
	out, err := s.notices(ctx, "SELECT "+noticeColumns+" FROM rport_operator_access_summarize($1, $2, $3)", n.ID, n.Claim, before.UTC())
	if err != nil {
		return nil, fmt.Errorf("operator access notice %d: summarize: %w", n.ID, err)
	}
	return out, nil
}

// Gather implements operatoraccess.Store.
func (s Store) Gather(ctx context.Context, n operatoraccess.Notice, others []operatoraccess.Notice) ([]operatoraccess.Notice, error) {
	ids := make([]int64, 0, len(others))
	claims := make([]int64, 0, len(others))
	for _, o := range others {
		ids, claims = append(ids, o.ID), append(claims, o.Claim)
	}
	idList, err := json.Marshal(ids)
	if err != nil {
		return nil, err
	}
	claimList, err := json.Marshal(claims)
	if err != nil {
		return nil, err
	}
	out, err := s.notices(ctx, `SELECT `+noticeColumns+` FROM rport_operator_access_gather($1, $2,
		ARRAY(SELECT x::bigint FROM jsonb_array_elements_text($3::jsonb) WITH ORDINALITY AS e(x, o) ORDER BY o),
		ARRAY(SELECT x::bigint FROM jsonb_array_elements_text($4::jsonb) WITH ORDINALITY AS e(x, o) ORDER BY o))`,
		n.ID, n.Claim, string(idList), string(claimList))
	if err != nil {
		return nil, fmt.Errorf("operator access notice %d: gather: %w", n.ID, err)
	}
	return out, nil
}

// Audit implements operatoraccess.Store.
func (s Store) Audit(ctx context.Context, id int64, request string) (bool, error) {
	var written bool
	err := s.inSystem(ctx, func(tx *sqlx.Tx) error {
		return tx.GetContext(ctx, &written, "SELECT rport_operator_access_audit($1, $2)", id, request)
	})
	if err != nil {
		return false, fmt.Errorf("operator access notice %d: audit: %w", id, err)
	}
	return written, nil
}

// Set implements operatoraccess.Store.
func (s Store) Set(ctx context.Context, id int64, u operatoraccess.Update) error {
	var done bool
	err := s.inSystem(ctx, func(tx *sqlx.Tx) error {
		return tx.GetContext(ctx, &done, "SELECT rport_operator_access_set($1, $2, $3, $4, $5, $6, $7, $8)",
			id, u.Claim, u.State, u.NotificationID, u.Tries, u.NextTry.UTC(), u.DispatchedAt, u.Detail)
	})
	if err != nil {
		return fmt.Errorf("operator access notice %d: set %s: %w", id, u.State, err)
	}
	if !done {
		return fmt.Errorf("notice %d: %w", id, operatoraccess.ErrSuperseded)
	}
	return nil
}

// Latest is the newest notice about username in the organization org made since since (nil: none), for the answer
// of the operator API.
func (s Store) Latest(ctx context.Context, org, username string, since time.Time) (*operatoraccess.Notice, error) {
	var rows []noticeRow
	err := s.inSystem(ctx, func(tx *sqlx.Tx) error {
		return tx.SelectContext(ctx, &rows, `SELECT id, $1::text AS tenant_id, $2::text AS username, kind,
				array_to_json(groups)::text AS groups, array_to_json(recipients)::text AS recipients, now() AS created_at, state
			FROM rport_operator_access_latest($1, $2, $3)`, org, username, since.UTC())
	})
	if err != nil {
		return nil, fmt.Errorf("operator access notices of %q in %q: %w", username, org, err)
	}
	if len(rows) == 0 {
		return nil, nil
	}
	n, err := rows[0].notice()
	if err != nil {
		return nil, err
	}
	return &n, nil
}

// Marks implements operatoraccess.Backend: the members among usernames of the tenant of ctx who are platform operators
// (members of the system tenant) or whom the operator API added, and whether a notice about them went to other
// administrators. Only these members are looked up, so no list of
// operators leaves the database.
func (s Store) Marks(ctx context.Context, usernames []string) (map[string]operatoraccess.Mark, error) {
	out := map[string]operatoraccess.Mark{}
	if len(usernames) == 0 {
		return out, nil
	}
	tid, err := postgres.TenantOf(ctx)
	if err != nil {
		return nil, err
	}
	if tid == SystemTenant {
		return out, nil
	}
	list, err := json.Marshal(usernames)
	if err != nil {
		return nil, err
	}
	var rows []struct {
		Username string `db:"username"`
		Operator bool   `db:"operator"`
		Added    bool   `db:"added"`
		Told     bool   `db:"told"`
	}
	err = postgres.InTenant(ctx, s.DB, func(tx *sqlx.Tx) error {
		return tx.SelectContext(ctx, &rows, `SELECT u.username,
				EXISTS (SELECT 1 FROM user_logins l WHERE l.username = u.username AND l.tenant_id = $2) AS operator,
				u.operator_added_by <> '' AS added,
				EXISTS (SELECT 1 FROM operator_access_notices n
				         WHERE n.tenant_id = u.tenant_id AND n.username = u.username
				           AND n.kind IN ('joined', 'added', 'invited', 'groups', 'operator')
				           AND EXISTS (SELECT 1 FROM unnest(n.recipients) AS r WHERE r LIKE '%_@_%')) AS told
			FROM users u
			WHERE u.tenant_id = $1 AND u.username IN (SELECT jsonb_array_elements_text($3::jsonb))`, string(tid), string(SystemTenant), string(list))
	})
	if err != nil {
		return nil, fmt.Errorf("operator marks of the members: %w", err)
	}
	for _, r := range rows {
		if r.Operator || r.Added {
			out[r.Username] = operatoraccess.Mark{Operator: r.Operator, AddedByOperator: r.Added, Told: r.Told}
		}
	}
	return out, nil
}

// Exported implements operatoraccess.Backend.
func (s Store) Exported(ctx context.Context, org, by, reason string) ([]string, error) {
	var raw string
	err := postgres.InTenantID(ctx, s.DB, tenant.ID(org), func(tx *sqlx.Tx) error {
		return tx.GetContext(ctx, &raw, "SELECT array_to_json(rport_operator_access_exported($1, $2, $3))::text", org, by, reason)
	})
	if err != nil {
		return nil, fmt.Errorf("operator access notice of the export of %q: %w", org, err)
	}
	return textList(raw)
}

// ActingOperator implements operatoraccess.Backend: in an organization's tenant, a member of the system tenant's
// changes carry the operator API's setting (postgres.WithOperatorAccess), whichever way they signed in. In the system
// tenant every change does (its members are the operators), so the email to the other operators names who made it.
func (s Store) ActingOperator(ctx context.Context, username string) (context.Context, error) {
	tid, err := postgres.TenantOf(ctx)
	if err != nil || username == "" {
		return ctx, nil
	}
	if tid == SystemTenant {
		return postgres.WithOperatorAccess(ctx, username, ""), nil
	}
	if strings.HasPrefix(string(tid), "_") {
		return ctx, nil
	}
	var operator bool
	err = postgres.InTenant(ctx, s.DB, func(tx *sqlx.Tx) error {
		return tx.GetContext(ctx, &operator, "SELECT EXISTS (SELECT 1 FROM user_logins WHERE username = $1 AND tenant_id = $2)",
			username, string(SystemTenant))
	})
	if err != nil {
		return nil, fmt.Errorf("whether %q is a platform operator: %w", username, err)
	}
	if !operator {
		return ctx, nil
	}
	return postgres.WithOperatorAccess(ctx, username, ""), nil
}
