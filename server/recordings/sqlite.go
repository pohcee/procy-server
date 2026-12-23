package recordings

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jmoiron/sqlx"

	"github.com/pohcee/procy-server/share/tenant"
)

// SQLiteStore is the Store in recordings.db, for standalone servers.
type SQLiteStore struct{ db *sqlx.DB }

var _ Store = (*SQLiteStore)(nil)

// NewSQLiteStore returns a store on an opened, migrated recordings database with one connection: the size limits are
// checked and kept in transactions that must not interleave.
func NewSQLiteStore(db *sqlx.DB) *SQLiteStore { return &SQLiteStore{db: db} }

func tenantOf(ctx context.Context) (tenant.ID, error) {
	id, err := tenant.FromContext(ctx)
	if err != nil {
		return "", fmt.Errorf("recordings: %w", err)
	}
	return id, nil
}

func millis(t time.Time) int64 { return t.UnixMilli() }

func fromMillis(ms int64) time.Time { return time.UnixMilli(ms).UTC() }

type sqliteSetting struct {
	Mode          Mode   `db:"mode"`
	RetentionDays int    `db:"retention_days"`
	UpdatedAt     int64  `db:"updated_at"`
	UpdatedBy     string `db:"updated_by"`
}

func (s *SQLiteStore) Setting(ctx context.Context) (Setting, bool, error) {
	tid, err := tenantOf(ctx)
	if err != nil {
		return Setting{}, false, err
	}
	var row sqliteSetting
	err = s.db.GetContext(ctx, &row, "SELECT mode, retention_days, updated_at, updated_by FROM recording_settings WHERE tenant_id = ?", tid)
	if errors.Is(err, sql.ErrNoRows) {
		return Setting{}, false, nil
	}
	if err != nil {
		return Setting{}, false, err
	}
	return Setting{Mode: row.Mode, RetentionDays: row.RetentionDays, UpdatedAt: fromMillis(row.UpdatedAt), UpdatedBy: row.UpdatedBy}, true, nil
}

func (s *SQLiteStore) PutSetting(ctx context.Context, st Setting) error {
	tid, err := tenantOf(ctx)
	if err != nil {
		return err
	}
	if _, err := ParseMode(string(st.Mode)); err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, `INSERT INTO recording_settings (tenant_id, mode, retention_days, updated_at, updated_by)
		VALUES (?, ?, ?, ?, ?) ON CONFLICT (tenant_id) DO UPDATE SET mode = excluded.mode,
		retention_days = excluded.retention_days, updated_at = excluded.updated_at, updated_by = excluded.updated_by`,
		tid, st.Mode, st.RetentionDays, millis(st.UpdatedAt), st.UpdatedBy)
	return err
}

const sqliteColumns = `id, session_id, client_id, client_name, username, login, kind, host, port, cols, rows, started_at,
	ended_at, seen_at, state, end_reason, required, output_bytes, stored_bytes, chunks, duration_ms, data_key`

type sqliteRecording struct {
	Recording
	StartedAt int64         `db:"started_at"`
	EndedAt   sql.NullInt64 `db:"ended_at"`
	SeenAt    int64         `db:"seen_at"`
}

func (r sqliteRecording) recording() Recording {
	rec := r.Recording
	rec.StartedAt, rec.SeenAt = fromMillis(r.StartedAt), fromMillis(r.SeenAt)
	rec.EndedAt = nil
	if r.EndedAt.Valid {
		t := fromMillis(r.EndedAt.Int64)
		rec.EndedAt = &t
	}
	return rec
}

func (s *SQLiteStore) Create(ctx context.Context, r Recording) error {
	tid, err := tenantOf(ctx)
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, `INSERT INTO session_recordings (tenant_id, `+sqliteColumns+`)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, NULL, ?, ?, ?, ?, 0, 0, 0, 0, ?)`,
		tid, r.ID, r.SessionID, r.ClientID, r.ClientName, r.Username, r.Login, r.Kind, r.Host, r.Port, r.Cols, r.Rows,
		millis(r.StartedAt), millis(r.SeenAt), StateRecording, r.EndReason, r.Required, r.DataKey)
	return err
}

// inTx runs fn in a transaction. The database has one connection (see NewSQLiteStore), so transactions don't
// interleave: the checks of one hold until it commits.
func (s *SQLiteStore) inTx(ctx context.Context, fn func(tx *sqlx.Tx) error) error {
	tx, err := s.db.BeginTxx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if err := fn(tx); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *SQLiteStore) Append(ctx context.Context, id string, c Chunk, limits Limits, now time.Time) error {
	tid, err := tenantOf(ctx)
	if err != nil {
		return err
	}
	return s.inTx(ctx, func(tx *sqlx.Tx) error {
		var r struct {
			State  string `db:"state"`
			Stored int64  `db:"stored_bytes"`
			Chunks int    `db:"chunks"`
		}
		err := tx.GetContext(ctx, &r, "SELECT state, stored_bytes, chunks FROM session_recordings WHERE tenant_id = ? AND id = ?", tid, id)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrEnded
		}
		if err != nil {
			return err
		}
		if r.State != StateRecording && r.State != StateInterrupted {
			return ErrEnded
		}
		if c.Seq != r.Chunks {
			return fmt.Errorf("recordings: chunk %d of %s, %d expected", c.Seq, id, r.Chunks)
		}
		size := int64(len(c.Data))
		if limits.Organization > 0 {
			var used int64
			if err := tx.GetContext(ctx, &used, "SELECT coalesce(sum(stored_bytes), 0) FROM session_recordings WHERE tenant_id = ?", tid); err != nil {
				return err
			}
			if used+size > limits.Organization {
				return ErrOrganizationFull
			}
		}
		if limits.Session > 0 && r.Stored+size > limits.Session {
			return ErrSessionFull
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO session_recording_chunks (tenant_id, recording_id, seq, at_ms, output_bytes, data)
			VALUES (?, ?, ?, ?, ?, ?)`, tid, id, c.Seq, c.AtMs, c.OutputBytes, c.Data); err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `UPDATE session_recordings SET chunks = chunks + 1, stored_bytes = stored_bytes + ?,
			output_bytes = output_bytes + ?, seen_at = ?, state = ?, ended_at = NULL WHERE tenant_id = ? AND id = ?`,
			size, c.OutputBytes, millis(now), StateRecording, tid, id)
		return err
	})
}

func (s *SQLiteStore) Touch(ctx context.Context, id string, now time.Time) error {
	tid, err := tenantOf(ctx)
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, `UPDATE session_recordings SET seen_at = ?, state = ?, ended_at = NULL
		WHERE tenant_id = ? AND id = ? AND state IN (?, ?)`, millis(now), StateRecording, tid, id, StateRecording, StateInterrupted)
	return err
}

func (s *SQLiteStore) Finish(ctx context.Context, id, state, reason string, endedAt time.Time, durationMs int64) error {
	tid, err := tenantOf(ctx)
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, `UPDATE session_recordings SET state = ?, end_reason = ?, ended_at = ?, seen_at = ?,
		duration_ms = ? WHERE tenant_id = ? AND id = ? AND state IN (?, ?)`, state, reason, millis(endedAt), millis(endedAt),
		durationMs, tid, id, StateRecording, StateInterrupted)
	return err
}

func (s *SQLiteStore) Get(ctx context.Context, id string) (Recording, error) {
	tid, err := tenantOf(ctx)
	if err != nil {
		return Recording{}, err
	}
	var row sqliteRecording
	err = s.db.GetContext(ctx, &row, "SELECT "+sqliteColumns+" FROM session_recordings WHERE tenant_id = ? AND id = ?", tid, id)
	if errors.Is(err, sql.ErrNoRows) {
		return Recording{}, ErrNotFound
	}
	if err != nil {
		return Recording{}, err
	}
	return row.recording(), nil
}

func (s *SQLiteStore) List(ctx context.Context, f Filter) ([]Recording, int, error) {
	tid, err := tenantOf(ctx)
	if err != nil {
		return nil, 0, err
	}
	where := []string{"tenant_id = ?"}
	args := []any{tid}
	if f.ClientID != "" {
		where, args = append(where, "client_id = ?"), append(args, f.ClientID)
	}
	if f.Username != "" {
		where, args = append(where, "username = ?"), append(args, f.Username)
	}
	if !f.Since.IsZero() {
		where, args = append(where, "started_at >= ?"), append(args, millis(f.Since))
	}
	if !f.Until.IsZero() {
		where, args = append(where, "started_at < ?"), append(args, millis(f.Until))
	}
	cond := strings.Join(where, " AND ")
	var count int
	if err := s.db.GetContext(ctx, &count, "SELECT count(*) FROM session_recordings WHERE "+cond, args...); err != nil {
		return nil, 0, err
	}
	var rows []sqliteRecording
	err = s.db.SelectContext(ctx, &rows, "SELECT "+sqliteColumns+" FROM session_recordings WHERE "+cond+
		" ORDER BY started_at DESC, id LIMIT ? OFFSET ?", append(args, f.Limit, f.Offset)...)
	if err != nil {
		return nil, 0, err
	}
	res := make([]Recording, 0, len(rows))
	for _, r := range rows {
		res = append(res, r.recording())
	}
	return res, count, nil
}

func (s *SQLiteStore) Chunks(ctx context.Context, id string, from, limit int) ([]Chunk, error) {
	tid, err := tenantOf(ctx)
	if err != nil {
		return nil, err
	}
	var res []Chunk
	err = s.db.SelectContext(ctx, &res, `SELECT seq, at_ms, output_bytes, data FROM session_recording_chunks
		WHERE tenant_id = ? AND recording_id = ? AND seq >= ? ORDER BY seq LIMIT ?`, tid, id, from, limit)
	return res, err
}

func (s *SQLiteStore) Delete(ctx context.Context, id string) error {
	tid, err := tenantOf(ctx)
	if err != nil {
		return err
	}
	err = s.inTx(ctx, func(tx *sqlx.Tx) error {
		var state string
		err := tx.GetContext(ctx, &state, "SELECT state FROM session_recordings WHERE tenant_id = ? AND id = ?", tid, id)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		if state == StateRecording {
			return ErrInProgress
		}
		return deleteRecordings(ctx, tx, tid, "id = ?", id)
	})
	if err == nil {
		s.checkpoint(ctx)
	}
	return err
}

// checkpoint moves what was written ahead (WAL) into the database file and empties the log, so that what was deleted
// is gone from both.
func (s *SQLiteStore) checkpoint(ctx context.Context) {
	_, _ = s.db.ExecContext(ctx, "PRAGMA wal_checkpoint(TRUNCATE)")
}

// deleteRecordings deletes the recordings of tid that fit cond, and their chunks. What they took in the file is
// overwritten (secure_delete); the caller checkpoints after the commit.
func deleteRecordings(ctx context.Context, tx *sqlx.Tx, tid tenant.ID, cond string, args ...any) error {
	if _, err := tx.ExecContext(ctx, "PRAGMA secure_delete = ON"); err != nil {
		return err
	}
	all := append([]any{tid}, args...)
	if _, err := tx.ExecContext(ctx, `DELETE FROM session_recording_chunks WHERE tenant_id = ? AND recording_id IN
		(SELECT id FROM session_recordings WHERE tenant_id = ? AND `+cond+`)`, append([]any{tid}, all...)...); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, "DELETE FROM session_recordings WHERE tenant_id = ? AND "+cond, all...)
	return err
}

func (s *SQLiteStore) Used(ctx context.Context) (int64, error) {
	tid, err := tenantOf(ctx)
	if err != nil {
		return 0, err
	}
	var used int64
	err = s.db.GetContext(ctx, &used, "SELECT coalesce(sum(stored_bytes), 0) FROM session_recordings WHERE tenant_id = ?", tid)
	return used, err
}

func (s *SQLiteStore) Expire(ctx context.Context, before time.Time) (int, error) {
	tid, err := tenantOf(ctx)
	if err != nil {
		return 0, err
	}
	n := 0
	err = s.inTx(ctx, func(tx *sqlx.Tx) error {
		cond := "state <> 'recording' AND ended_at IS NOT NULL AND ended_at < ?"
		if err := tx.GetContext(ctx, &n, "SELECT count(*) FROM session_recordings WHERE tenant_id = ? AND "+cond, tid, millis(before)); err != nil {
			return err
		}
		if n == 0 {
			return nil
		}
		return deleteRecordings(ctx, tx, tid, cond, millis(before))
	})
	if err == nil && n > 0 {
		s.checkpoint(ctx)
	}
	return n, err
}

func (s *SQLiteStore) Interrupt(ctx context.Context, before time.Time) (int, error) {
	tid, err := tenantOf(ctx)
	if err != nil {
		return 0, err
	}
	res, err := s.db.ExecContext(ctx, `UPDATE session_recordings SET state = ?, ended_at = seen_at,
		duration_ms = seen_at - started_at WHERE tenant_id = ? AND state = ? AND seen_at < ?`,
		StateInterrupted, tid, StateRecording, millis(before))
	if err != nil {
		return 0, err
	}
	n, err := res.RowsAffected()
	return int(n), err
}

func (s *SQLiteStore) Tenants(ctx context.Context) ([]tenant.ID, error) {
	var ids []tenant.ID
	err := s.db.SelectContext(ctx, &ids, `SELECT tenant_id FROM recording_settings UNION SELECT tenant_id FROM session_recordings
		ORDER BY 1`)
	return ids, err
}
