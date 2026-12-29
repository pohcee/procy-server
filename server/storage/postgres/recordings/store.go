// Package recordings is the recordings.Store on Postgres (migration 2230), for api processes.
package recordings

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"math"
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
		var row struct {
			rec.Setting
			RetentionChangedAt  sql.NullTime `db:"retention_changed_at"`
			EndUnrecordedBefore sql.NullTime `db:"end_unrecorded_before"`
			EndDesktopsBefore   sql.NullTime `db:"end_unrecorded_desktops_before"`
		}
		err := tx.GetContext(ctx, &row, `SELECT mode, retention_days, updated_at, updated_by, previous_retention_days,
			retention_changed_at, end_unrecorded_before, end_unrecorded_desktops_before, desktop_mode
			FROM recording_settings WHERE tenant_id = $1`, string(tid))
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		found, st = true, row.Setting
		st.UpdatedAt = st.UpdatedAt.UTC()
		if row.RetentionChangedAt.Valid {
			st.RetentionChangedAt = row.RetentionChangedAt.Time.UTC()
		}
		if row.EndUnrecordedBefore.Valid {
			st.EndUnrecordedBefore = row.EndUnrecordedBefore.Time.UTC()
		}
		if row.EndDesktopsBefore.Valid {
			st.EndUnrecordedDesktopsBefore = row.EndDesktopsBefore.Time.UTC()
		}
		return nil
	})
	return st, found, err
}

func (s *Store) PutSetting(ctx context.Context, st rec.Setting) error {
	if _, err := rec.ParseMode(string(st.Mode)); err != nil {
		return err
	}
	return s.inTenant(ctx, func(tx *sqlx.Tx, tid tenant.ID) error {
		orNull := func(t time.Time) sql.NullTime { return sql.NullTime{Time: t, Valid: !t.IsZero()} }
		_, err := tx.ExecContext(ctx, `INSERT INTO recording_settings (tenant_id, mode, retention_days, updated_at, updated_by,
			previous_retention_days, retention_changed_at, end_unrecorded_before, desktop_mode, end_unrecorded_desktops_before)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)
			ON CONFLICT (tenant_id) DO UPDATE
			SET mode = excluded.mode, retention_days = excluded.retention_days, updated_at = excluded.updated_at,
			updated_by = excluded.updated_by, previous_retention_days = excluded.previous_retention_days,
			retention_changed_at = excluded.retention_changed_at, end_unrecorded_before = excluded.end_unrecorded_before,
			desktop_mode = excluded.desktop_mode, end_unrecorded_desktops_before = excluded.end_unrecorded_desktops_before`,
			string(tid), string(st.Mode), st.RetentionDays, st.UpdatedAt, st.UpdatedBy, st.PreviousRetentionDays,
			orNull(st.RetentionChangedAt), orNull(st.EndUnrecordedBefore), string(st.Desktop()),
			orNull(st.EndUnrecordedDesktopsBefore))
		return err
	})
}

const columns = `id, session_id, client_id, client_name, username, login, kind, host, port, cols, rows, started_at,
	ended_at, seen_at, state, end_reason, required, output_bytes, stored_bytes, chunks, duration_ms, data_key, seal,
	access_request_id`

// selected is columns with those of desktops.
const selected = columns + `, blobs, desktop_bytes, picture_every_ms, deleting_at, missing_blobs, desktop_seal`

func (s *Store) Create(ctx context.Context, r rec.Recording) error {
	return s.inTenant(ctx, func(tx *sqlx.Tx, tid tenant.ID) error {
		_, err := tx.ExecContext(ctx, `INSERT INTO session_recordings (tenant_id, `+columns+`, picture_every_ms)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, NULL, now(), $14, $15, $16, 0, 0, 0, 0, $17, NULL, $18, $19)`,
			string(tid), r.ID, r.SessionID, r.ClientID, r.ClientName, r.Username, r.Login, r.Kind, r.Host, r.Port, r.Cols,
			r.Rows, r.StartedAt, rec.StateRecording, r.EndReason, r.Required, r.DataKey, r.AccessRequestID, r.PictureEveryMs)
		return err
	})
}

func (s *Store) Append(ctx context.Context, id string, c rec.Chunk, limits rec.Limits) error {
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
		size := int64(len(c.Data)) + rec.ChunkOverhead
		organization := int64(math.MaxInt64)
		if limits.Organization > 0 {
			organization = limits.Organization
		}
		if size > organization {
			return rec.ErrOrganizationFull
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO session_recording_chunks (tenant_id, recording_id, seq, at_ms, output_bytes, data)
			VALUES ($1, $2, $3, $4, $5, $6)`, string(tid), id, c.Seq, c.AtMs, c.OutputBytes, c.Data); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE session_recordings SET chunks = chunks + 1, stored_bytes = stored_bytes + $1,
			output_bytes = output_bytes + $2, seen_at = now(), state = 'recording', ended_at = NULL WHERE tenant_id = $3 AND id = $4`,
			size, c.OutputBytes, string(tid), id); err != nil {
			return err
		}
		// Last, as it holds the organization's row until the commit: one counter instead of a sum over its recordings.
		var used int64
		err = tx.GetContext(ctx, &used, `INSERT INTO recording_usage (tenant_id, stored_bytes) VALUES ($1, $2)
			ON CONFLICT (tenant_id) DO UPDATE SET stored_bytes = recording_usage.stored_bytes + excluded.stored_bytes
			WHERE recording_usage.stored_bytes + excluded.stored_bytes <= $3 RETURNING stored_bytes`, string(tid), size, organization)
		if errors.Is(err, sql.ErrNoRows) {
			return rec.ErrOrganizationFull // and nothing is stored
		}
		if err == nil && limits.Session > 0 && r.Stored+size > limits.Session {
			return rec.ErrSessionFull // as above
		}
		return err
	})
}

func (s *Store) Touch(ctx context.Context, id string) error {
	return s.inTenant(ctx, func(tx *sqlx.Tx, tid tenant.ID) error {
		_, err := tx.ExecContext(ctx, `UPDATE session_recordings SET seen_at = now(), state = 'recording', ended_at = NULL
			WHERE tenant_id = $1 AND id = $2 AND state IN ('recording', 'interrupted')`, string(tid), id)
		return err
	})
}

func (s *Store) Finish(ctx context.Context, id, state, reason string, endedAt time.Time, durationMs int64, seal []byte) error {
	return s.inTenant(ctx, func(tx *sqlx.Tx, tid tenant.ID) error {
		_, err := tx.ExecContext(ctx, `UPDATE session_recordings SET state = $1, end_reason = $2, ended_at = $3, seen_at = now(),
			duration_ms = $4, seal = $5 WHERE tenant_id = $6 AND id = $7 AND state IN ('recording', 'interrupted')`,
			state, reason, endedAt, durationMs, seal, string(tid), id)
		return err
	})
}

func (s *Store) Get(ctx context.Context, id string) (r rec.Recording, err error) {
	err = s.inTenant(ctx, func(tx *sqlx.Tx, tid tenant.ID) error {
		err := tx.GetContext(ctx, &r, "SELECT "+selected+` FROM session_recordings WHERE tenant_id = $1 AND id = $2
			AND deleting_at IS NULL`, string(tid), id)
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
	if r.DeletingAt != nil {
		t := r.DeletingAt.UTC()
		r.DeletingAt = &t
	}
	return r
}

func (s *Store) List(ctx context.Context, f rec.Filter) (list []rec.Recording, count int, err error) {
	err = s.inTenant(ctx, func(tx *sqlx.Tx, tid tenant.ID) error {
		where := []string{"tenant_id = $1", "deleting_at IS NULL"}
		args := []any{string(tid)}
		add := func(cond string, v any) {
			args = append(args, v)
			where = append(where, fmt.Sprintf(cond, len(args)))
		}
		if f.Kinds != nil {
			add("kind = ANY($%d)", f.Kinds)
		}
		if f.ClientIDs != nil {
			add("client_id = ANY($%d)", f.ClientIDs)
		}
		if f.ClientID != "" {
			add("client_id = $%d", f.ClientID)
		}
		if f.Username != "" {
			add("username = $%d", f.Username)
		}
		if f.AccessRequestID != "" {
			add("access_request_id = $%d", f.AccessRequestID)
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
		if err := tx.SelectContext(ctx, &list, "SELECT "+selected+" FROM session_recordings WHERE "+cond+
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

func (s *Store) Values(ctx context.Context, clientIDs []string) (v rec.Values, err error) {
	err = s.inTenant(ctx, func(tx *sqlx.Tx, tid tenant.ID) error {
		from, args := " FROM session_recordings WHERE tenant_id = $1 AND deleting_at IS NULL", []any{string(tid), rec.MaxValues + 1}
		if clientIDs != nil {
			from, args = from+" AND client_id = ANY($3)", append(args, clientIDs)
		}
		if err := tx.SelectContext(ctx, &v.Usernames, "SELECT username"+from+
			" AND username <> '' GROUP BY username ORDER BY max(started_at) DESC LIMIT $2", args...); err != nil {
			return err
		}
		return tx.SelectContext(ctx, &v.Devices, "SELECT client_id, max(client_name) AS client_name"+from+
			" GROUP BY client_id ORDER BY max(started_at) DESC LIMIT $2", args...)
	})
	return v.Cut(), err
}

func (s *Store) Chunks(ctx context.Context, id string, from, limit int) (res []rec.Chunk, err error) {
	err = s.inTenant(ctx, func(tx *sqlx.Tx, tid tenant.ID) error {
		return tx.SelectContext(ctx, &res, `SELECT seq, at_ms, output_bytes, data FROM session_recording_chunks
			WHERE tenant_id = $1 AND recording_id = $2 AND seq >= $3 ORDER BY seq LIMIT $4`, string(tid), id, from, limit)
	})
	return res, err
}

func (s *Store) Tags(ctx context.Context, id string) (res []rec.ChunkTag, err error) {
	err = s.inTenant(ctx, func(tx *sqlx.Tx, tid tenant.ID) error {
		// data is stored EXTERNAL (uncompressed): the substring reads its end only
		return tx.SelectContext(ctx, &res, `SELECT seq, substring(data FROM greatest(octet_length(data) - $3 + 1, 1)) AS tag
			FROM session_recording_chunks WHERE tenant_id = $1 AND recording_id = $2 ORDER BY seq`, string(tid), id, rec.TagBytes)
	})
	return res, err
}

func (s *Store) Times(ctx context.Context, id string) (res []rec.ChunkTime, err error) {
	res = []rec.ChunkTime{}
	err = s.inTenant(ctx, func(tx *sqlx.Tx, tid tenant.ID) error {
		return tx.SelectContext(ctx, &res, `SELECT seq, at_ms FROM session_recording_chunks
			WHERE tenant_id = $1 AND recording_id = $2 ORDER BY seq`, string(tid), id)
	})
	return res, err
}

// uncount takes deleted recordings' bytes off their organization's usage.
func uncount(ctx context.Context, tx *sqlx.Tx, tid tenant.ID, stored []int64) error {
	var sum int64
	for _, n := range stored {
		sum += n
	}
	if sum == 0 {
		return nil
	}
	_, err := tx.ExecContext(ctx, `UPDATE recording_usage SET stored_bytes = greatest(stored_bytes - $2, 0)
		WHERE tenant_id = $1`, string(tid), sum)
	return err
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
		var stored []int64
		if err := tx.SelectContext(ctx, &stored, "DELETE FROM session_recordings WHERE tenant_id = $1 AND id = $2 RETURNING stored_bytes",
			string(tid), id); err != nil {
			return err
		}
		return uncount(ctx, tx, tid, stored)
	})
}

func (s *Store) Used(ctx context.Context) (used int64, err error) {
	err = s.inTenant(ctx, func(tx *sqlx.Tx, tid tenant.ID) error {
		return tx.GetContext(ctx, &used, "SELECT coalesce(sum(stored_bytes), 0) FROM recording_usage WHERE tenant_id = $1", string(tid))
	})
	return used, err
}

func (s *Store) Expire(ctx context.Context, before time.Time) (n int, err error) {
	err = s.inTenant(ctx, func(tx *sqlx.Tx, tid tenant.ID) error {
		// desktops: marked, their blobs go first (recordings.DesktopBlobs)
		res, err := tx.ExecContext(ctx, `UPDATE session_recordings SET deleting_at = now() WHERE tenant_id = $1
			AND kind = $3 AND state <> 'recording' AND ended_at IS NOT NULL AND ended_at < $2 AND deleting_at IS NULL`,
			string(tid), before, rec.KindDesktop)
		if err != nil {
			return err
		}
		marked, err := res.RowsAffected()
		if err != nil {
			return err
		}
		var stored []int64
		if err := tx.SelectContext(ctx, &stored, `DELETE FROM session_recordings WHERE tenant_id = $1 AND state <> 'recording'
			AND kind <> $3 AND ended_at IS NOT NULL AND ended_at < $2 RETURNING stored_bytes`, string(tid), before,
			rec.KindDesktop); err != nil {
			return err
		}
		n = len(stored) + int(marked)
		return uncount(ctx, tx, tid, stored)
	})
	return n, err
}

func (s *Store) Interrupt(ctx context.Context, staleAfter time.Duration) (n int, err error) {
	err = s.inTenant(ctx, func(tx *sqlx.Tx, tid tenant.ID) error {
		res, err := tx.ExecContext(ctx, `UPDATE session_recordings SET state = 'interrupted', ended_at = seen_at,
			duration_ms = floor(extract(epoch FROM seen_at - started_at) * 1000)::bigint
			WHERE tenant_id = $1 AND state = 'recording' AND seen_at < now() - make_interval(secs => $2)`,
			string(tid), staleAfter.Seconds())
		if err != nil {
			return err
		}
		affected, err := res.RowsAffected()
		n = int(affected)
		return err
	})
	return n, err
}

// Reconcile locks the organization's usage row first: an Append that is under way waits for it and adds its chunk
// after, one that committed is in the sum.
func (s *Store) Reconcile(ctx context.Context) (before, after int64, err error) {
	err = s.inTenant(ctx, func(tx *sqlx.Tx, tid tenant.ID) error {
		if _, err := tx.ExecContext(ctx, `INSERT INTO recording_usage (tenant_id, stored_bytes) VALUES ($1, 0)
			ON CONFLICT (tenant_id) DO NOTHING`, string(tid)); err != nil {
			return err
		}
		if err := tx.GetContext(ctx, &before, "SELECT stored_bytes FROM recording_usage WHERE tenant_id = $1 FOR UPDATE", string(tid)); err != nil {
			return err
		}
		var desktops int64
		if err := tx.GetContext(ctx, &after, "SELECT coalesce(sum(stored_bytes), 0) FROM session_recordings WHERE tenant_id = $1", string(tid)); err != nil {
			return err
		}
		if err := tx.GetContext(ctx, &desktops, "SELECT coalesce(sum(desktop_bytes), 0) FROM session_recordings WHERE tenant_id = $1", string(tid)); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `UPDATE recording_usage SET stored_bytes = $2, desktop_bytes = $3
			WHERE tenant_id = $1 AND (stored_bytes <> $2 OR desktop_bytes <> $3)`, string(tid), after, desktops)
		return err
	})
	return before, after, err
}

// Tenants returns every organization: whether one has recordings can only be seen inside it.
func (s *Store) Tenants(ctx context.Context) ([]tenant.ID, error) {
	var ids []tenant.ID
	err := s.db.SelectContext(ctx, &ids, "SELECT id FROM tenants WHERE status <> 'reserved' ORDER BY id")
	return ids, err
}
