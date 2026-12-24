// Package accessrequests is the Postgres storage of access requests (tables access_request_policies and
// access_requests, migration 2210), on the application role under row-level security. Every time is set and compared
// with now() of the database, the clock all nodes share.
package accessrequests

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jmoiron/sqlx"

	ar "github.com/pohcee/procy-server/server/accessrequests"
	"github.com/pohcee/procy-server/server/storage/postgres"
)

// Store keeps policies and requests through db, the application connection.
type Store struct {
	db *sqlx.DB
	// shift is added to now() (tests move the clock forward with it)
	shift time.Duration
}

var _ ar.Store = (*Store)(nil)

// New stores through db.
func New(db *sqlx.DB) *Store { return &Store{db: db} }

// now is the SQL of the store's clock, with $1 the shift in milliseconds.
const now = `(now() + $1::bigint * interval '1 millisecond')`

func (s *Store) ms() int64 { return s.shift.Milliseconds() }

func wrap(err error) error {
	if err == nil {
		return nil
	}
	return fmt.Errorf("access requests: %w", err)
}

// Policies implements ar.Store.
func (s *Store) Policies(ctx context.Context) (list []ar.Policy, err error) {
	list = []ar.Policy{}
	err = postgres.InTenant(ctx, s.db, func(tx *sqlx.Tx) error {
		return tx.SelectContext(ctx, &list, `SELECT group_id, approver_group, max_minutes, recorded_terminal_only, recorded_kind,
			updated_at, updated_by FROM access_request_policies ORDER BY group_id`)
	})
	for i := range list {
		list[i].UpdatedAt = list[i].UpdatedAt.UTC()
		list[i].RecordedKind = list[i].Recorded()
	}
	return list, wrap(err)
}

// SetPolicy implements ar.Store.
func (s *Store) SetPolicy(ctx context.Context, p ar.Policy) (ar.Policy, error) {
	if err := p.Validate(); err != nil {
		return ar.Policy{}, err
	}
	p.RecordedKind = p.Recorded()
	if p.KeepRecorded {
		p.RecordedTerminalOnly, p.RecordedKind = false, "" // a new policy
	}
	if p.KeepKind {
		p.RecordedKind = "" // a new policy, or one turned on: recorded terminals
	}
	err := postgres.InTenant(ctx, s.db, func(tx *sqlx.Tx) error {
		// KeepRecorded and KeepKind: a stored policy keeps its values, decided in the one statement (the trigger of
		// migration 2460 clears the kind of a policy that isn't on)
		return tx.QueryRowxContext(ctx, `INSERT INTO access_request_policies (tenant_id, group_id, approver_group,
			max_minutes, recorded_terminal_only, recorded_kind, updated_at, updated_by)
			VALUES (current_setting('rport.tenant_id'), $2, $3, $4, $6, $9, `+now+`, $5)
			ON CONFLICT (tenant_id, group_id) DO UPDATE SET approver_group = excluded.approver_group,
			max_minutes = excluded.max_minutes,
			recorded_terminal_only = CASE WHEN $7 THEN access_request_policies.recorded_terminal_only
			                              ELSE excluded.recorded_terminal_only END,
			recorded_kind = CASE WHEN $7 OR $8 AND excluded.recorded_terminal_only AND access_request_policies.recorded_terminal_only
			                     THEN access_request_policies.recorded_kind ELSE excluded.recorded_kind END,
			updated_at = excluded.updated_at, updated_by = excluded.updated_by
			RETURNING updated_at, recorded_terminal_only, recorded_kind`, s.ms(), p.GroupID, p.ApproverGroup, p.MaxMinutes,
			p.UpdatedBy, p.RecordedTerminalOnly, p.KeepRecorded, p.KeepKind, p.RecordedKind).
			Scan(&p.UpdatedAt, &p.RecordedTerminalOnly, &p.RecordedKind)
	})
	if err != nil {
		return ar.Policy{}, wrap(err)
	}
	p.KeepRecorded, p.KeepKind = false, false
	p.RecordedKind = p.Recorded()
	p.UpdatedAt = p.UpdatedAt.UTC()
	return p, nil
}

// DeletePolicy implements ar.Store.
func (s *Store) DeletePolicy(ctx context.Context, groupID string) (bool, error) {
	var n int64
	err := postgres.InTenant(ctx, s.db, func(tx *sqlx.Tx) error {
		res, err := tx.ExecContext(ctx, `DELETE FROM access_request_policies WHERE group_id = $1`, groupID)
		if err == nil {
			n, err = res.RowsAffected()
		}
		return err
	})
	return n > 0, wrap(err)
}

// Gating implements ar.Store: one statement, each policy with the clients asked for that it holds
// (rport_access_held).
func (s *Store) Gating(ctx context.Context, clientIDs []string) (ar.Gating, error) {
	var g ar.Gating
	err := postgres.InTenant(ctx, s.db, func(tx *sqlx.Tx) error {
		var err error
		g, err = gating(ctx, tx, clientIDs)
		return err
	})
	return g, wrap(err)
}

// gatingSQL is the statement of gating, with its one argument the client IDs. all is written into it, not an
// argument, so that the plan of a few devices (rport_access_held inlined) reads only their rows, also as a generic
// plan.
func gatingSQL(all bool) string {
	p := "false"
	if all {
		p = "true"
	}
	return `SELECT p.group_id, p.approver_group, p.max_minutes, p.recorded_terminal_only, p.recorded_kind, p.updated_at, p.updated_by, h.client_id
		FROM access_request_policies p
		LEFT JOIN public.rport_access_held(current_setting('rport.tenant_id'), ` + p + `, $1) h ON h.group_id = p.group_id
		ORDER BY p.group_id, h.client_id`
}

func gating(ctx context.Context, tx *sqlx.Tx, clientIDs []string) (ar.Gating, error) {
	var rows []struct {
		ar.Policy
		ClientID sql.NullString `db:"client_id"`
	}
	all := clientIDs == nil
	if clientIDs == nil {
		clientIDs = []string{}
	}
	if err := tx.SelectContext(ctx, &rows, gatingSQL(all), clientIDs); err != nil {
		return ar.Gating{}, err
	}
	g := ar.Gating{Policies: []ar.Policy{}}
	var members []ar.Member
	for _, r := range rows {
		if n := len(g.Policies); n == 0 || g.Policies[n-1].GroupID != r.GroupID {
			p := r.Policy
			p.UpdatedAt = p.UpdatedAt.UTC()
			p.RecordedKind = p.Recorded()
			g.Policies = append(g.Policies, p)
		}
		if r.ClientID.Valid {
			members = append(members, ar.Member{GroupID: r.GroupID, ClientID: r.ClientID.String})
		}
	}
	g.Held = ar.HeldFrom(members)
	return g, nil
}

// NoteMembers implements ar.Store (rport_access_note).
func (s *Store) NoteMembers(ctx context.Context, matching map[string][]string) error {
	if len(matching) == 0 {
		return nil
	}
	return wrap(postgres.InTenant(ctx, s.db, func(tx *sqlx.Tx) error {
		for c, gs := range matching {
			if len(gs) == 0 {
				continue
			}
			if _, err := tx.ExecContext(ctx, `SELECT rport_access_note(current_setting('rport.tenant_id'), $2, $3, `+now+`)`,
				s.ms(), c, gs); err != nil {
				return err
			}
		}
		return nil
	}))
}

// DeviceGating implements ar.Store: in one transaction, the note (when the client matches a group) and the read.
func (s *Store) DeviceGating(ctx context.Context, clientID string, matching []string) (ar.Gating, error) {
	var g ar.Gating
	err := postgres.InTenant(ctx, s.db, func(tx *sqlx.Tx) error {
		if len(matching) > 0 {
			if _, err := tx.ExecContext(ctx, `SELECT rport_access_note(current_setting('rport.tenant_id'), $2, $3, `+now+`)`,
				s.ms(), clientID, matching); err != nil {
				return err
			}
		}
		var err error
		g, err = gating(ctx, tx, []string{clientID})
		return err
	})
	return g, wrap(err)
}

// devicesSQL is every device with its credential: stored as reported by a device process (client_state), as a
// clients row, or both, the reported credential winning (as the view client_records, without the documents).
const devicesSQL = `(SELECT cs.tenant_id, cs.client_id AS id, cs.client_auth_id FROM client_state cs
	UNION ALL SELECT k.tenant_id, k.id, k.client_auth_id FROM clients k WHERE NOT EXISTS
		(SELECT 1 FROM client_state ks WHERE ks.tenant_id = k.tenant_id AND ks.client_id = k.id OFFSET 0))`

// HoldByAuth implements ar.Store.
func (s *Store) HoldByAuth(ctx context.Context) ([]ar.Member, error) {
	list := []ar.Member{}
	err := postgres.InTenant(ctx, s.db, func(tx *sqlx.Tx) error {
		return tx.SelectContext(ctx, &list, `INSERT INTO access_request_members (tenant_id, group_id, client_id, since, left_at,
				client_auth_id, via_auth)
			SELECT DISTINCT current_setting('rport.tenant_id'), s.group_id, c.id, `+now+`, `+now+`, c.client_auth_id, true
			FROM `+devicesSQL+` c JOIN access_request_members s ON s.tenant_id = c.tenant_id AND s.client_auth_id = c.client_auth_id
			WHERE c.client_auth_id <> '' AND NOT s.auth_shared AND NOT s.released AND s.client_id <> c.id
			AND NOT EXISTS (SELECT 1 FROM access_request_members x WHERE x.tenant_id = c.tenant_id AND x.group_id = s.group_id
				AND x.client_id = c.id)
			ON CONFLICT DO NOTHING
			RETURNING `+ar.MemberColumns, s.ms())
	})
	return utcMembers(list), wrap(err)
}

func utcMembers(list []ar.Member) []ar.Member {
	for i := range list {
		list[i].Since = list[i].Since.UTC()
		if list[i].LeftAt != nil {
			t := list[i].LeftAt.UTC()
			list[i].LeftAt = &t
		}
	}
	return list
}

// Members implements ar.Store.
func (s *Store) Members(ctx context.Context) ([]ar.Member, error) {
	list := []ar.Member{}
	err := postgres.InTenant(ctx, s.db, func(tx *sqlx.Tx) error {
		return tx.SelectContext(ctx, &list, `SELECT `+ar.MemberColumns+` FROM access_request_members ORDER BY group_id, client_id`)
	})
	return utcMembers(list), wrap(err)
}

// SetLeft implements ar.Store.
func (s *Store) SetLeft(ctx context.Context, clientID, groupID string, left bool) (bool, error) {
	var n int64
	err := postgres.InTenant(ctx, s.db, func(tx *sqlx.Tx) error {
		q := `UPDATE access_request_members SET left_at = ` + now + ` WHERE client_id = $2 AND group_id = $3 AND left_at IS NULL
			AND NOT released`
		if !left {
			q = `UPDATE access_request_members SET left_at = NULL WHERE $1::bigint IS NOT NULL AND client_id = $2 AND group_id = $3
				AND left_at IS NOT NULL AND NOT released`
		}
		res, err := tx.ExecContext(ctx, q, s.ms(), clientID, groupID)
		if err == nil {
			n, err = res.RowsAffected()
		}
		return err
	})
	return n > 0, wrap(err)
}

// SetNotice implements ar.Store.
func (s *Store) SetNotice(ctx context.Context, m ar.Member) error {
	return wrap(postgres.InTenant(ctx, s.db, func(tx *sqlx.Tx) error {
		_, err := tx.ExecContext(ctx, `UPDATE access_request_members SET mailed_on = $1, audit_day = $2, audit_count = $3
			WHERE group_id = $4 AND client_id = $5`, m.MailedOn, m.AuditDay, m.AuditCount, m.GroupID, m.ClientID)
		return err
	}))
}

// ReleaseMember implements ar.Store.
func (s *Store) ReleaseMember(ctx context.Context, clientID, groupID string) (bool, error) {
	var n int64
	err := postgres.InTenant(ctx, s.db, func(tx *sqlx.Tx) error {
		res, err := tx.ExecContext(ctx, `UPDATE access_request_members SET released = true, left_at = NULL
			WHERE client_id = $1 AND group_id = $2 AND NOT released`, clientID, groupID)
		if err == nil {
			n, err = res.RowsAffected()
		}
		return err
	})
	return n > 0, wrap(err)
}

// ClientKnown implements ar.Store.
func (s *Store) ClientKnown(ctx context.Context, clientID string) (bool, error) {
	var known bool
	err := postgres.InTenant(ctx, s.db, func(tx *sqlx.Tx) error {
		return tx.GetContext(ctx, &known, `SELECT EXISTS (SELECT 1 FROM access_request_members WHERE client_id = $1)
			OR EXISTS (SELECT 1 FROM access_requests WHERE client_id = $1)`, clientID)
	})
	return known, wrap(err)
}

// DeviceExists implements ar.Store.
func (s *Store) DeviceExists(ctx context.Context, clientID string) (bool, error) {
	var exists bool
	err := postgres.InTenant(ctx, s.db, func(tx *sqlx.Tx) error {
		// stored as reported by a device process, as a clients row, or both (as the view client_records)
		return tx.GetContext(ctx, &exists, `SELECT EXISTS (SELECT 1 FROM client_state WHERE client_id = $1)
			OR EXISTS (SELECT 1 FROM clients WHERE id = $1)`, clientID)
	})
	return exists, wrap(err)
}

// Create implements ar.Store.
func (s *Store) Create(ctx context.Context, r *ar.Request) error {
	c := ar.ServiceColumns(r)
	err := postgres.InTenant(ctx, s.db, func(tx *sqlx.Tx) error {
		return tx.GetContext(ctx, &r.CreatedAt, `INSERT INTO access_requests (tenant_id, id, client_id, requested_by,
			service_host, service_port, kind, kind_service_host, kind_service_port, reason, minutes, asked_minutes, state,
			created_at)
			VALUES (current_setting('rport.tenant_id'), $2, $3, $4, $5, $6, $9, $10, $11, $7, $8, $8, 'pending', `+now+`)
			RETURNING created_at`,
			s.ms(), r.ID, r.ClientID, r.RequestedBy, c.ServiceHost, c.ServicePort, r.Reason, r.Minutes, c.Kind, c.KindHost,
			c.KindPort)
	})
	if err != nil {
		return wrap(err)
	}
	r.CreatedAt, r.State, r.Kind, r.AskedMinutes = r.CreatedAt.UTC(), ar.StatePending, c.Kind, r.Minutes
	return nil
}

func get(ctx context.Context, q sqlx.QueryerContext, query string, args ...any) (*ar.Request, error) {
	var row ar.RequestRow
	err := sqlx.GetContext(ctx, q, &row, query, args...)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ar.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	r := row.Request()
	return &r, nil
}

// Get implements ar.Store.
func (s *Store) Get(ctx context.Context, id string) (r *ar.Request, err error) {
	err = postgres.InTenant(ctx, s.db, func(tx *sqlx.Tx) error {
		r, err = get(ctx, tx, `SELECT `+ar.RequestColumns+` FROM access_requests WHERE id = $1`, id)
		return err
	})
	if errors.Is(err, ar.ErrNotFound) {
		return nil, err
	}
	return r, wrap(err)
}

// List implements ar.Store.
func (s *Store) List(ctx context.Context, f ar.Filter) ([]ar.Request, error) {
	where, args := []string{"true"}, []any{s.ms()}
	arg := func(v any) string {
		args = append(args, v)
		return fmt.Sprintf("$%d", len(args))
	}
	if f.RequestedBy != "" {
		where = append(where, "requested_by = "+arg(f.RequestedBy))
	}
	if f.ClientID != "" {
		where = append(where, "client_id = "+arg(f.ClientID))
	}
	if len(f.ClientIDs) > 0 {
		where = append(where, "client_id = ANY("+arg(f.ClientIDs)+"::text[])")
	}
	if f.Kind != "" {
		where = append(where, "kind = "+arg(f.Kind))
	}
	if len(f.States) > 0 {
		where = append(where, "state = ANY("+arg(f.States)+"::text[])")
	}
	if f.Running {
		where = append(where, "state = 'approved' AND ended_at IS NULL AND ends_at > "+now)
	} else {
		where = append(where, "$1::bigint IS NOT NULL") // every query passes the shift
	}
	limit := f.Limit
	if limit <= 0 {
		limit = ar.DefaultListLimit
	}
	rows := []ar.RequestRow{}
	err := postgres.InTenant(ctx, s.db, func(tx *sqlx.Tx) error {
		return tx.SelectContext(ctx, &rows, `SELECT `+ar.RequestColumns+` FROM access_requests WHERE `+
			strings.Join(where, " AND ")+` ORDER BY created_at DESC, id LIMIT `+arg(limit), args...)
	})
	if err != nil {
		return nil, wrap(err)
	}
	return ar.Rows(rows), nil
}

// change runs one conditional update of request id that returns the row; none updated is ErrConflict (or
// ErrNotFound when there is no such request).
func (s *Store) change(ctx context.Context, id, set, cond string, args ...any) (r *ar.Request, err error) {
	err = postgres.InTenant(ctx, s.db, func(tx *sqlx.Tx) error {
		r, err = get(ctx, tx, `UPDATE access_requests SET `+set+` WHERE id = $2 AND `+cond+` RETURNING `+ar.RequestColumns,
			append([]any{s.ms(), id}, args...)...)
		if errors.Is(err, ar.ErrNotFound) {
			if _, gerr := get(ctx, tx, `SELECT `+ar.RequestColumns+` FROM access_requests WHERE id = $1`, id); gerr == nil {
				return ar.ErrConflict
			}
		}
		return err
	})
	if errors.Is(err, ar.ErrNotFound) || errors.Is(err, ar.ErrConflict) {
		return nil, err
	}
	return r, wrap(err)
}

// Approve implements ar.Store.
func (s *Store) Approve(ctx context.Context, id, by string, minutes int, comment string, pendingFor time.Duration, kind string) (*ar.Request, error) {
	set := `state = 'approved', decided_by = $3, decided_at = ` + now + `, comment = $4, starts_at = ` + now + `,
		 ends_at = ` + now + ` + make_interval(mins => $5::int), minutes = $5::int`
	cond := `state = 'pending' AND requested_by <> $3 AND created_at + $6::bigint * interval '1 millisecond' > ` + now
	args := []any{by, comment, minutes, pendingFor.Milliseconds()}
	if kind != "" {
		// the kind asked for, or a device request narrowed to kind: never wider (ar.ErrWider)
		cur, err := s.Get(ctx, id)
		if err != nil {
			return nil, err
		}
		switch {
		case cur.Kind == kind:
			cond += ` AND kind = $7`
			args = append(args, kind)
		case cur.Kind == ar.KindDevice && ar.IsRecordedKind(kind):
			set += `, ` + ar.NarrowSQL("$7")
			cond += ` AND kind = 'device'`
			args = append(args, kind)
		case ar.IsRecordedKind(cur.Kind) && ar.Narrower(cur.Kind, kind): // a part of recorded sessions
			set += `, kind = $7`
			cond += ` AND kind = $8`
			args = append(args, kind, cur.Kind)
		default:
			return nil, ar.ErrWider
		}
	}
	return s.change(ctx, id, set, cond, args...)
}

// Deny implements ar.Store.
func (s *Store) Deny(ctx context.Context, id, by, comment string) (*ar.Request, error) {
	return s.change(ctx, id, `state = 'denied', decided_by = $3, decided_at = `+now+`, comment = $4`,
		`state = 'pending' AND requested_by <> $3`, by, comment)
}

// Cancel implements ar.Store.
func (s *Store) Cancel(ctx context.Context, id, by string) (*ar.Request, error) {
	return s.change(ctx, id, `state = 'cancelled', ended_at = `+now+`, ended_by = $3`, `state = 'pending'`, by)
}

// End implements ar.Store.
func (s *Store) End(ctx context.Context, id, by, reason string) (*ar.Request, error) {
	return s.change(ctx, id, `ended_at = `+now+`, ended_by = $3, end_reason = $4`,
		`state = 'approved' AND ended_at IS NULL AND ends_at > `+now, by, reason)
}

type grantRow struct {
	ar.RequestRow
	RemainingMS int64 `db:"remaining_ms"`
}

// Running implements ar.Store.
func (s *Store) Running(ctx context.Context, username, clientID string) ([]ar.Grant, error) {
	rows := []grantRow{}
	err := postgres.InTenant(ctx, s.db, func(tx *sqlx.Tx) error {
		return tx.SelectContext(ctx, &rows, `SELECT `+ar.RequestColumns+`,
			(extract(epoch FROM ends_at - `+now+`) * 1000)::bigint AS remaining_ms
			FROM access_requests WHERE requested_by = $2 AND ($3 = '' OR client_id = $3) AND state = 'approved'
			AND ended_at IS NULL AND ends_at > `+now, s.ms(), username, clientID)
	})
	if err != nil {
		return nil, wrap(err)
	}
	out := make([]ar.Grant, 0, len(rows))
	for _, row := range rows {
		out = append(out, ar.Grant{Request: row.Request(), Remaining: time.Duration(row.RemainingMS) * time.Millisecond})
	}
	return out, nil
}

// NarrowToRecorded implements ar.Store. One update: a node that approves a request meanwhile either comes first
// (and its approval is narrowed) or after (and it approves the narrowed request).
func (s *Store) NarrowToRecorded(ctx context.Context, kind string, clientIDs []string) ([]ar.Request, error) {
	if len(clientIDs) == 0 {
		return []ar.Request{}, nil
	}
	if !ar.IsRecordedKind(kind) {
		return nil, fmt.Errorf("access requests: narrowing to %q", kind)
	}
	rows := []ar.RequestRow{}
	err := postgres.InTenant(ctx, s.db, func(tx *sqlx.Tx) error {
		return tx.SelectContext(ctx, &rows, `UPDATE access_requests SET `+ar.NarrowSQL("$3")+`
			WHERE kind = 'device' AND client_id = ANY($2::text[])
			AND (state = 'pending' OR (state = 'approved' AND ended_at IS NULL AND ends_at > `+now+`))
			RETURNING `+ar.RequestColumns, s.ms(), clientIDs, kind)
	})
	if err != nil {
		return nil, wrap(err)
	}
	return ar.Rows(rows), nil
}

// MarkUsed implements ar.Store.
func (s *Store) MarkUsed(ctx context.Context, id string) (bool, error) {
	var n int64
	err := postgres.InTenant(ctx, s.db, func(tx *sqlx.Tx) error {
		res, err := tx.ExecContext(ctx, `UPDATE access_requests SET first_used_at = `+now+` WHERE id = $2
			AND first_used_at IS NULL`, s.ms(), id)
		if err == nil {
			n, err = res.RowsAffected()
		}
		return err
	})
	return n > 0, wrap(err)
}

// Sweep implements ar.Store. The updates claim rows, so two nodes never return the same one.
func (s *Store) Sweep(ctx context.Context, pendingFor time.Duration) (expired, ended []ar.Request, err error) {
	var exp, end []ar.RequestRow
	err = postgres.InTenant(ctx, s.db, func(tx *sqlx.Tx) error {
		if err := tx.SelectContext(ctx, &exp, `UPDATE access_requests SET state = 'expired', ended_at = `+now+`
			WHERE state = 'pending' AND created_at + $2::bigint * interval '1 millisecond' <= `+now+`
			RETURNING `+ar.RequestColumns, s.ms(), pendingFor.Milliseconds()); err != nil {
			return err
		}
		return tx.SelectContext(ctx, &end, `UPDATE access_requests SET end_logged = true,
			end_reason = CASE WHEN ended_at IS NULL THEN 'expired' ELSE end_reason END,
			ended_at = coalesce(ended_at, ends_at)
			WHERE state = 'approved' AND NOT end_logged AND (ended_at IS NOT NULL OR ends_at <= `+now+`)
			RETURNING `+ar.RequestColumns, s.ms())
	})
	if err != nil {
		return nil, nil, wrap(err)
	}
	return ar.Rows(exp), ar.Rows(end), nil
}
