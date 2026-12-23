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
		return tx.SelectContext(ctx, &list, `SELECT group_id, approver_group, max_minutes, updated_at, updated_by
			FROM access_request_policies ORDER BY group_id`)
	})
	for i := range list {
		list[i].UpdatedAt = list[i].UpdatedAt.UTC()
	}
	return list, wrap(err)
}

// SetPolicy implements ar.Store.
func (s *Store) SetPolicy(ctx context.Context, p ar.Policy) (ar.Policy, error) {
	if err := p.Validate(); err != nil {
		return ar.Policy{}, err
	}
	err := postgres.InTenant(ctx, s.db, func(tx *sqlx.Tx) error {
		return tx.GetContext(ctx, &p.UpdatedAt, `INSERT INTO access_request_policies (tenant_id, group_id, approver_group,
			max_minutes, updated_at, updated_by) VALUES (current_setting('rport.tenant_id'), $2, $3, $4, `+now+`, $5)
			ON CONFLICT (tenant_id, group_id) DO UPDATE SET approver_group = excluded.approver_group,
			max_minutes = excluded.max_minutes, updated_at = excluded.updated_at, updated_by = excluded.updated_by
			RETURNING updated_at`, s.ms(), p.GroupID, p.ApproverGroup, p.MaxMinutes, p.UpdatedBy)
	})
	if err != nil {
		return ar.Policy{}, wrap(err)
	}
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

// Create implements ar.Store.
func (s *Store) Create(ctx context.Context, r *ar.Request) error {
	host, port := ar.ServiceColumns(r)
	err := postgres.InTenant(ctx, s.db, func(tx *sqlx.Tx) error {
		return tx.GetContext(ctx, &r.CreatedAt, `INSERT INTO access_requests (tenant_id, id, client_id, requested_by,
			service_host, service_port, reason, minutes, state, created_at)
			VALUES (current_setting('rport.tenant_id'), $2, $3, $4, $5, $6, $7, $8, 'pending', `+now+`) RETURNING created_at`,
			s.ms(), r.ID, r.ClientID, r.RequestedBy, host, port, r.Reason, r.Minutes)
	})
	if err != nil {
		return wrap(err)
	}
	r.CreatedAt, r.State = r.CreatedAt.UTC(), ar.StatePending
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
func (s *Store) Approve(ctx context.Context, id, by string, minutes int, comment string, pendingFor time.Duration) (*ar.Request, error) {
	return s.change(ctx, id,
		`state = 'approved', decided_by = $3, decided_at = `+now+`, comment = $4, starts_at = `+now+`,
		 ends_at = `+now+` + make_interval(mins => $5::int), minutes = $5::int`,
		`state = 'pending' AND requested_by <> $3 AND created_at + $6::bigint * interval '1 millisecond' > `+now,
		by, comment, minutes, pendingFor.Milliseconds())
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
