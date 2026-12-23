// Package recordings is the recordings.Store on Postgres (migration 2230), for api processes.
package recordings

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jmoiron/sqlx"

	rec "github.com/pohcee/procy-server/server/recordings"
	"github.com/pohcee/procy-server/server/storage/postgres"
	"github.com/pohcee/procy-server/share/tenant"
)

// Store keeps recordings in the session_recordings tables, under row-level security.
type Store struct{ db *sqlx.DB }

var _ rec.Store = (*Store)(nil)

// New returns a store on db (migrated), the application connection.
func New(db *sqlx.DB) *Store { return &Store{db: db} }

func (s *Store) inTenant(ctx context.Context, fn func(tx *sqlx.Tx, tid tenant.ID) error) error {
	tid, err := postgres.TenantOf(ctx)
	if err != nil {
		return err
	}
	return postgres.InTenantID(ctx, s.db, tid, func(tx *sqlx.Tx) error { return fn(tx, tid) })
}

func (s *Store) Setting(ctx context.Context) (st rec.Setting, found bool, err error) {
	err = s.inTenant(ctx, func(tx *sqlx.Tx, tid tenant.ID) error {
		err := tx.GetContext(ctx, &st, "SELECT mode, retention_days, updated_at, updated_by FROM recording_settings WHERE tenant_id = $1", string(tid))
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		found = err == nil
		return err
	})
	return st, found, err
}

func (s *Store) PutSetting(ctx context.Context, st rec.Setting) error {
	if _, err := rec.ParseMode(string(st.Mode)); err != nil {
		return err
	}
	return s.inTenant(ctx, func(tx *sqlx.Tx, tid tenant.ID) error {
		_, err := tx.ExecContext(ctx, `INSERT INTO recording_settings (tenant_id, mode, retention_days, updated_at, updated_by)
			VALUES ($1, $2, $3, $4, $5) ON CONFLICT (tenant_id) DO UPDATE SET mode = excluded.mode,
			retention_days = excluded.retention_days, updated_at = excluded.updated_at, updated_by = excluded.updated_by`,
			string(tid), string(st.Mode), st.RetentionDays, st.UpdatedAt, st.UpdatedBy)
		return err
	})
}

const columns = `id, session_id, client_id, client_name, username, login, kind, host, port, cols, rows, started_at,
	ended_at, seen_at, state, end_reason, required, output_bytes, stored_bytes, chunks, duration_ms, data_key`

func (s *Store) Create(ctx context.Context, r rec.Recording) error {
	return s.inTenant(ctx, func(tx *sqlx.Tx, tid tenant.ID) error {
		_, err := tx.ExecContext(ctx, `INSERT INTO session_recordings (tenant_id, `+columns+`)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, NULL, $14, $15, $16, $17, 0, 0, 0, 0, $18)`,
			string(tid), r.ID, r.SessionID, r.ClientID, r.ClientName, r.Username, r.Login, r.Kind, r.Host, r.Port, r.Cols,
			r.Rows, r.StartedAt, r.SeenAt, rec.StateRecording, r.EndReason, r.Required, r.DataKey)
		return err
	})
}

func (s *Store) Append(ctx context.Context, id string, c rec.Chunk, limits rec.Limits, now time.Time) error {
	return s.inTenant(ctx, func(tx *sqlx.Tx, tid tenant.ID) error {
		var r struct {
			State  string `db:"state"`
			Stored int64  `db:"stored_bytes"`
			Chunks int    `db:"chunks"`
		}
		err := tx.GetContext(ctx, &r, "SELECT state, stored_bytes, chunks FROM session_recordings WHERE tenant_id = $1 AND id = $2 FOR UPDATE",
			string(tid), id)
		if errors.Is(err, sql.ErrNoRows) {
			return rec.ErrEnded
		}
		if err != nil {
			return err
		}
		if r.State != rec.StateRecording && r.State != rec.StateInterrupted {
			return rec.ErrEnded
		}
		if c.Seq != r.Chunks {
			return fmt.Errorf("recordings: chunk %d of %s, %d expected", c.Seq, id, r.Chunks)
		}
		size := int64(len(c.Data))
		if limits.Organization > 0 {
			// one organization's chunks are stored one at a time, also from several nodes, so the sum holds
			if _, err := tx.ExecContext(ctx, "SELECT pg_advisory_xact_lock(hashtext('session_recordings ' || $1))", string(tid)); err != nil {
				return err
			}
			var used int64
			if err := tx.GetContext(ctx, &used, "SELECT coalesce(sum(stored_bytes), 0) FROM session_recordings WHERE tenant_id = $1", string(tid)); err != nil {
				return err
			}
			if used+size > limits.Organization {
				return rec.ErrOrganizationFull
			}
		}
		if limits.Session > 0 && r.Stored+size > limits.Session {
			return rec.ErrSessionFull
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO session_recording_chunks (tenant_id, recording_id, seq, at_ms, output_bytes, data)
			VALUES ($1, $2, $3, $4, $5, $6)`, string(tid), id, c.Seq, c.AtMs, c.OutputBytes, c.Data); err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `UPDATE session_recordings SET chunks = chunks + 1, stored_bytes = stored_bytes + $1,
			output_bytes = output_bytes + $2, seen_at = $3, state = 'recording', ended_at = NULL WHERE tenant_id = $4 AND id = $5`,
			size, c.OutputBytes, now, string(tid), id)
		return err
	})
}

func (s *Store) Touch(ctx context.Context, id string, now time.Time) error {
	return s.inTenant(ctx, func(tx *sqlx.Tx, tid tenant.ID) error {
		_, err := tx.ExecContext(ctx, `UPDATE session_recordings SET seen_at = $1, state = 'recording', ended_at = NULL
			WHERE tenant_id = $2 AND id = $3 AND state IN ('recording', 'interrupted')`, now, string(tid), id)
		return err
	})
}

func (s *Store) Finish(ctx context.Context, id, state, reason string, endedAt time.Time, durationMs int64) error {
	return s.inTenant(ctx, func(tx *sqlx.Tx, tid tenant.ID) error {
		_, err := tx.ExecContext(ctx, `UPDATE session_recordings SET state = $1, end_reason = $2, ended_at = $3, seen_at = $3,
			duration_ms = $4 WHERE tenant_id = $5 AND id = $6 AND state IN ('recording', 'interrupted')`,
			state, reason, endedAt, durationMs, string(tid), id)
		return err
	})
}

func (s *Store) Get(ctx context.Context, id string) (r rec.Recording, err error) {
	err = s.inTenant(ctx, func(tx *sqlx.Tx, tid tenant.ID) error {
		err := tx.GetContext(ctx, &r, "SELECT "+columns+" FROM session_recordings WHERE tenant_id = $1 AND id = $2", string(tid), id)
		if errors.Is(err, sql.ErrNoRows) {
			return rec.ErrNotFound
		}
		return err
	})
	return normalize(r), err
}

func normalize(r rec.Recording) rec.Recording {
	r.StartedAt, r.SeenAt = r.StartedAt.UTC(), r.SeenAt.UTC()
	if r.EndedAt != nil {
		t := r.EndedAt.UTC()
		r.EndedAt = &t
	}
	return r
}

func (s *Store) List(ctx context.Context, f rec.Filter) (list []rec.Recording, count int, err error) {
	err = s.inTenant(ctx, func(tx *sqlx.Tx, tid tenant.ID) error {
		where := []string{"tenant_id = $1"}
		args := []any{string(tid)}
		add := func(cond string, v any) {
			args = append(args, v)
			where = append(where, fmt.Sprintf(cond, len(args)))
		}
		if f.ClientID != "" {
			add("client_id = $%d", f.ClientID)
		}
		if f.Username != "" {
			add("username = $%d", f.Username)
		}
		if !f.Since.IsZero() {
			add("started_at >= $%d", f.Since)
		}
		if !f.Until.IsZero() {
			add("started_at < $%d", f.Until)
		}
		cond := strings.Join(where, " AND ")
		if err := tx.GetContext(ctx, &count, "SELECT count(*) FROM session_recordings WHERE "+cond, args...); err != nil {
			return err
		}
		n := len(args)
		list = []rec.Recording{}
		if err := tx.SelectContext(ctx, &list, "SELECT "+columns+" FROM session_recordings WHERE "+cond+
			fmt.Sprintf(" ORDER BY started_at DESC, id LIMIT $%d OFFSET $%d", n+1, n+2), append(args, f.Limit, f.Offset)...); err != nil {
			return err
		}
		for i := range list {
			list[i] = normalize(list[i])
		}
		return nil
	})
	return list, count, err
}

func (s *Store) Chunks(ctx context.Context, id string, from, limit int) (res []rec.Chunk, err error) {
	err = s.inTenant(ctx, func(tx *sqlx.Tx, tid tenant.ID) error {
		return tx.SelectContext(ctx, &res, `SELECT seq, at_ms, output_bytes, data FROM session_recording_chunks
			WHERE tenant_id = $1 AND recording_id = $2 AND seq >= $3 ORDER BY seq LIMIT $4`, string(tid), id, from, limit)
	})
	return res, err
}

func (s *Store) Delete(ctx context.Context, id string) error {
	return s.inTenant(ctx, func(tx *sqlx.Tx, tid tenant.ID) error {
		var state string
		err := tx.GetContext(ctx, &state, "SELECT state FROM session_recordings WHERE tenant_id = $1 AND id = $2 FOR UPDATE", string(tid), id)
		if errors.Is(err, sql.ErrNoRows) {
			return rec.ErrNotFound
		}
		if err != nil {
			return err
		}
		if state == rec.StateRecording {
			return rec.ErrInProgress
		}
		// the chunks go with it (ON DELETE CASCADE)
		_, err = tx.ExecContext(ctx, "DELETE FROM session_recordings WHERE tenant_id = $1 AND id = $2", string(tid), id)
		return err
	})
}

func (s *Store) Used(ctx context.Context) (used int64, err error) {
	err = s.inTenant(ctx, func(tx *sqlx.Tx, tid tenant.ID) error {
		return tx.GetContext(ctx, &used, "SELECT coalesce(sum(stored_bytes), 0) FROM session_recordings WHERE tenant_id = $1", string(tid))
	})
	return used, err
}

func (s *Store) Expire(ctx context.Context, before time.Time) (n int, err error) {
	err = s.inTenant(ctx, func(tx *sqlx.Tx, tid tenant.ID) error {
		res, err := tx.ExecContext(ctx, `DELETE FROM session_recordings WHERE tenant_id = $1 AND state <> 'recording'
			AND ended_at IS NOT NULL AND ended_at < $2`, string(tid), before)
		if err != nil {
			return err
		}
		affected, err := res.RowsAffected()
		n = int(affected)
		return err
	})
	return n, err
}

func (s *Store) Interrupt(ctx context.Context, before time.Time) (n int, err error) {
	err = s.inTenant(ctx, func(tx *sqlx.Tx, tid tenant.ID) error {
		res, err := tx.ExecContext(ctx, `UPDATE session_recordings SET state = 'interrupted', ended_at = seen_at,
			duration_ms = (extract(epoch FROM seen_at - started_at) * 1000)::bigint
			WHERE tenant_id = $1 AND state = 'recording' AND seen_at < $2`, string(tid), before)
		if err != nil {
			return err
		}
		affected, err := res.RowsAffected()
		n = int(affected)
		return err
	})
	return n, err
}

// Tenants returns every organization: whether one has recordings can only be seen inside it.
func (s *Store) Tenants(ctx context.Context) ([]tenant.ID, error) {
	var ids []tenant.ID
	err := s.db.SelectContext(ctx, &ids, "SELECT id FROM tenants WHERE status <> 'reserved' ORDER BY id")
	return ids, err
}
