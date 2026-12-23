// Package operatoraccess is the Postgres operatoraccess.Store: the notices the triggers of migration 2330 write, read
// and updated through its SECURITY DEFINER functions in transactions of the system tenant.
package operatoraccess

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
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
	Reason           string     `db:"reason"`
	Recipients       string     `db:"recipients"`
	CreatedAt        time.Time  `db:"created_at"`
	State            string     `db:"state"`
	Audited          bool       `db:"audited"`
	NotificationID   string     `db:"notification_id"`
	Tries            int        `db:"tries"`
	DispatchedAt     *time.Time `db:"dispatched_at"`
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
	var dispatched *time.Time
	if r.DispatchedAt != nil {
		t := r.DispatchedAt.UTC()
		dispatched = &t
	}
	return operatoraccess.Notice{ID: r.ID, Organization: r.Organization, OrganizationName: r.OrganizationName, Operator: r.Username,
		Kind: r.Kind, Groups: groups, InvitedBy: r.InvitedBy, Reason: r.Reason, Recipients: recipients, CreatedAt: r.CreatedAt.UTC(),
		State: r.State, Audited: r.Audited, NotificationID: r.NotificationID, Tries: r.Tries, DispatchedAt: dispatched}, nil
}

// Claim implements operatoraccess.Store.
func (s Store) Claim(ctx context.Context, limit int, lease time.Duration) ([]operatoraccess.Notice, error) {
	var out []operatoraccess.Notice
	err := s.inSystem(ctx, func(tx *sqlx.Tx) error {
		var rows []noticeRow
		if err := tx.SelectContext(ctx, &rows, `SELECT id, tenant_id, organization_name, username, kind,
				array_to_json(groups)::text AS groups, invited_by, reason, array_to_json(recipients)::text AS recipients,
				created_at, state, audited, notification_id, tries, dispatched_at
			FROM rport_operator_access_claim($1, make_interval(secs => $2))`, limit, lease.Seconds()); err != nil {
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
	if err != nil {
		return nil, fmt.Errorf("operator access notices: claim: %w", err)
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
	err := s.inSystem(ctx, func(tx *sqlx.Tx) error {
		_, err := tx.ExecContext(ctx, "SELECT rport_operator_access_set($1, $2, $3, $4, $5, $6, $7)",
			id, u.State, u.NotificationID, u.Tries, u.NextTry.UTC(), u.DispatchedAt, u.Detail)
		return err
	})
	if err != nil {
		return fmt.Errorf("operator access notice %d: set %s: %w", id, u.State, err)
	}
	return nil
}

// Latest is the newest notice about username in the organization org made since since (nil: none), for the answer
// of the operator API.
func (s Store) Latest(ctx context.Context, org, username string, since time.Time) (*operatoraccess.Notice, error) {
	var rows []noticeRow
	err := s.inSystem(ctx, func(tx *sqlx.Tx) error {
		return tx.SelectContext(ctx, &rows, `SELECT id, $1::text AS tenant_id, '' AS organization_name, $2::text AS username, kind,
				array_to_json(groups)::text AS groups, '' AS invited_by, '' AS reason, array_to_json(recipients)::text AS recipients,
				now() AS created_at, state, false AS audited, '' AS notification_id, 0 AS tries, NULL::timestamptz AS dispatched_at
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

// Operators returns which of usernames, members of the tenant of ctx, are platform operators (members of the system
// tenant). Only these members are looked up, so no list of operators leaves the database.
func (s Store) Operators(ctx context.Context, usernames []string) (map[string]bool, error) {
	out := map[string]bool{}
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
	var names []string
	err = postgres.InTenant(ctx, s.DB, func(tx *sqlx.Tx) error {
		return tx.SelectContext(ctx, &names, `SELECT u.username FROM users u
			JOIN user_logins l ON l.username = u.username AND l.tenant_id = $2
			WHERE u.tenant_id = $1 AND u.username IN (SELECT jsonb_array_elements_text($3::jsonb))`, string(tid), string(SystemTenant), string(list))
	})
	if err != nil {
		return nil, fmt.Errorf("operators among the members: %w", err)
	}
	for _, n := range names {
		out[n] = true
	}
	return out, nil
}
