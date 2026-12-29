package recordings

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jmoiron/sqlx"

	"github.com/pohcee/procy-server/share/tenant"
)

// SQLiteStore is the Store in recordings.db, for standalone servers. Its clock is the server's, which is the
// database's.
type SQLiteStore struct {
	db  *sqlx.DB
	now func() time.Time
}

var _ Store = (*SQLiteStore)(nil)

// NewSQLiteStore returns a store on an opened, migrated recordings database with one connection: the size limits are
// checked and kept in transactions that must not interleave. The first time, it makes the database give the space of
// deleted recordings back to the file system (auto_vacuum).
func NewSQLiteStore(db *sqlx.DB) *SQLiteStore {
	s := &SQLiteStore{db: db, now: time.Now}
	var mode int
	if err := db.Get(&mode, "PRAGMA auto_vacuum"); err == nil && mode != 2 {
		// takes effect with the VACUUM; best effort: without it, deleted space is reused, not given back
		_, _ = db.Exec("PRAGMA auto_vacuum = INCREMENTAL")
		_, _ = db.Exec("VACUUM")
	}
	return s
}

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
	Mode                  Mode   `db:"mode"`
	RetentionDays         int    `db:"retention_days"`
	UpdatedAt             int64  `db:"updated_at"`
	UpdatedBy             string `db:"updated_by"`
	PreviousRetentionDays int    `db:"previous_retention_days"`
	RetentionChangedAt    int64  `db:"retention_changed_at"`
	EndUnrecordedBefore   int64  `db:"end_unrecorded_before"`
	DesktopMode           Mode   `db:"desktop_mode"`
}

func (s *SQLiteStore) Setting(ctx context.Context) (Setting, bool, error) {
	tid, err := tenantOf(ctx)
	if err != nil {
		return Setting{}, false, err
	}
	var row sqliteSetting
	err = s.db.GetContext(ctx, &row, `SELECT mode, retention_days, updated_at, updated_by, previous_retention_days,
		retention_changed_at, end_unrecorded_before, desktop_mode FROM recording_settings WHERE tenant_id = ?`, tid)
	if errors.Is(err, sql.ErrNoRows) {
		return Setting{}, false, nil
	}
	if err != nil {
		return Setting{}, false, err
	}
	st := Setting{Mode: row.Mode, RetentionDays: row.RetentionDays, UpdatedAt: fromMillis(row.UpdatedAt), UpdatedBy: row.UpdatedBy,
		PreviousRetentionDays: row.PreviousRetentionDays, DesktopMode: row.DesktopMode}
	if row.RetentionChangedAt != 0 {
		st.RetentionChangedAt = fromMillis(row.RetentionChangedAt)
	}
	if row.EndUnrecordedBefore != 0 {
		st.EndUnrecordedBefore = fromMillis(row.EndUnrecordedBefore)
	}
	return st, true, nil
}

func (s *SQLiteStore) PutSetting(ctx context.Context, st Setting) error {
	tid, err := tenantOf(ctx)
	if err != nil {
		return err
	}
	if _, err := ParseMode(string(st.Mode)); err != nil {
		return err
	}
	orZero := func(t time.Time) int64 {
		if t.IsZero() {
			return 0
		}
		return millis(t)
	}
	_, err = s.db.ExecContext(ctx, `INSERT INTO recording_settings (tenant_id, mode, retention_days, updated_at, updated_by,
		previous_retention_days, retention_changed_at, end_unrecorded_before, desktop_mode) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (tenant_id) DO UPDATE SET
		mode = excluded.mode, retention_days = excluded.retention_days, updated_at = excluded.updated_at,
		updated_by = excluded.updated_by, previous_retention_days = excluded.previous_retention_days,
		retention_changed_at = excluded.retention_changed_at, end_unrecorded_before = excluded.end_unrecorded_before,
		desktop_mode = excluded.desktop_mode`,
		tid, st.Mode, st.RetentionDays, millis(st.UpdatedAt), st.UpdatedBy, st.PreviousRetentionDays,
		orZero(st.RetentionChangedAt), orZero(st.EndUnrecordedBefore), st.Desktop())
	return err
}

const sqliteColumns = `id, session_id, client_id, client_name, username, login, kind, host, port, cols, rows, started_at,
	ended_at, seen_at, state, end_reason, required, output_bytes, stored_bytes, chunks, duration_ms, data_key, seal,
	access_request_id`

// sqliteSelect is sqliteColumns with those of desktops.
const sqliteSelect = sqliteColumns + `, blobs, desktop_bytes, picture_every_ms, deleting_at, missing_blobs, desktop_seal`

type sqliteRecording struct {
	Recording
	StartedAt  int64         `db:"started_at"`
	EndedAt    sql.NullInt64 `db:"ended_at"`
	SeenAt     int64         `db:"seen_at"`
	DeletingAt sql.NullInt64 `db:"deleting_at"`
}

func (r sqliteRecording) recording() Recording {
	rec := r.Recording
	rec.StartedAt, rec.SeenAt = fromMillis(r.StartedAt), fromMillis(r.SeenAt)
	rec.EndedAt, rec.DeletingAt = nil, nil
	if r.EndedAt.Valid {
		t := fromMillis(r.EndedAt.Int64)
		rec.EndedAt = &t
	}
	if r.DeletingAt.Valid {
		t := fromMillis(r.DeletingAt.Int64)
		rec.DeletingAt = &t
	}
	return rec
}

func (s *SQLiteStore) Create(ctx context.Context, r Recording) error {
	tid, err := tenantOf(ctx)
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, `INSERT INTO session_recordings (tenant_id, `+sqliteColumns+`, picture_every_ms)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, NULL, ?, ?, ?, ?, 0, 0, 0, 0, ?, NULL, ?, ?)`,
		tid, r.ID, r.SessionID, r.ClientID, r.ClientName, r.Username, r.Login, r.Kind, r.Host, r.Port, r.Cols, r.Rows,
		millis(r.StartedAt), millis(s.now()), StateRecording, r.EndReason, r.Required, r.DataKey, r.AccessRequestID,
		r.PictureEveryMs)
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

func (s *SQLiteStore) Append(ctx context.Context, id string, c Chunk, limits Limits) error {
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
		size := int64(len(c.Data)) + ChunkOverhead
		if limits.Organization > 0 {
			var used int64
			err := tx.GetContext(ctx, &used, "SELECT stored_bytes FROM recording_usage WHERE tenant_id = ?", tid)
			if err != nil && !errors.Is(err, sql.ErrNoRows) {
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
		if _, err := tx.ExecContext(ctx, `UPDATE session_recordings SET chunks = chunks + 1, stored_bytes = stored_bytes + ?,
			output_bytes = output_bytes + ?, seen_at = ?, state = ?, ended_at = NULL WHERE tenant_id = ? AND id = ?`,
			size, c.OutputBytes, millis(s.now()), StateRecording, tid, id); err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO recording_usage (tenant_id, stored_bytes) VALUES (?, ?)
			ON CONFLICT (tenant_id) DO UPDATE SET stored_bytes = stored_bytes + excluded.stored_bytes`, tid, size)
		return err
	})
}

func (s *SQLiteStore) Touch(ctx context.Context, id string) error {
	tid, err := tenantOf(ctx)
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, `UPDATE session_recordings SET seen_at = ?, state = ?, ended_at = NULL
		WHERE tenant_id = ? AND id = ? AND state IN (?, ?)`, millis(s.now()), StateRecording, tid, id, StateRecording, StateInterrupted)
	return err
}

func (s *SQLiteStore) Finish(ctx context.Context, id, state, reason string, endedAt time.Time, durationMs int64, seal []byte) error {
	tid, err := tenantOf(ctx)
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, `UPDATE session_recordings SET state = ?, end_reason = ?, ended_at = ?, seen_at = ?,
		duration_ms = ?, seal = ? WHERE tenant_id = ? AND id = ? AND state IN (?, ?)`, state, reason, millis(endedAt),
		millis(s.now()), durationMs, seal, tid, id, StateRecording, StateInterrupted)
	return err
}

func (s *SQLiteStore) Get(ctx context.Context, id string) (Recording, error) {
	tid, err := tenantOf(ctx)
	if err != nil {
		return Recording{}, err
	}
	var row sqliteRecording
	err = s.db.GetContext(ctx, &row, "SELECT "+sqliteSelect+` FROM session_recordings WHERE tenant_id = ? AND id = ?
		AND deleting_at IS NULL`, tid, id)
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
	where := []string{"tenant_id = ?", "deleting_at IS NULL"}
	args := []any{tid}
	if f.Kinds != nil {
		kinds, err := json.Marshal(f.Kinds)
		if err != nil {
			return nil, 0, err
		}
		where, args = append(where, "kind IN (SELECT value FROM json_each(?))"), append(args, string(kinds))
	}
	if f.ClientIDs != nil {
		ids, err := json.Marshal(f.ClientIDs)
		if err != nil {
			return nil, 0, err
		}
		where, args = append(where, "client_id IN (SELECT value FROM json_each(?))"), append(args, string(ids))
	}
	if f.ClientID != "" {
		where, args = append(where, "client_id = ?"), append(args, f.ClientID)
	}
	if f.Username != "" {
		where, args = append(where, "username = ?"), append(args, f.Username)
	}
	if f.AccessRequestID != "" {
		where, args = append(where, "access_request_id = ?"), append(args, f.AccessRequestID)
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
	err = s.db.SelectContext(ctx, &rows, "SELECT "+sqliteSelect+" FROM session_recordings WHERE "+cond+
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

func (s *SQLiteStore) Values(ctx context.Context, clientIDs []string) (Values, error) {
	tid, err := tenantOf(ctx)
	if err != nil {
		return Values{}, err
	}
	from, args := " FROM session_recordings WHERE tenant_id = ? AND deleting_at IS NULL", []any{tid}
	if clientIDs != nil {
		ids, err := json.Marshal(clientIDs)
		if err != nil {
			return Values{}, err
		}
		from, args = from+" AND client_id IN (SELECT value FROM json_each(?))", append(args, string(ids))
	}
	args = append(args, MaxValues+1)
	var v Values
	if err := s.db.SelectContext(ctx, &v.Usernames, "SELECT username"+from+
		" AND username <> '' GROUP BY username ORDER BY max(started_at) DESC LIMIT ?", args...); err != nil {
		return Values{}, err
	}
	if err := s.db.SelectContext(ctx, &v.Devices, "SELECT client_id, max(client_name) AS client_name"+from+
		" GROUP BY client_id ORDER BY max(started_at) DESC LIMIT ?", args...); err != nil {
		return Values{}, err
	}
	return v.Cut(), nil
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

func (s *SQLiteStore) Tags(ctx context.Context, id string) ([]ChunkTag, error) {
	tid, err := tenantOf(ctx)
	if err != nil {
		return nil, err
	}
	var res []ChunkTag
	err = s.db.SelectContext(ctx, &res, `SELECT seq, substr(data, -?) AS tag FROM session_recording_chunks
		WHERE tenant_id = ? AND recording_id = ? ORDER BY seq`, TagBytes, tid, id)
	return res, err
}

func (s *SQLiteStore) Times(ctx context.Context, id string) ([]ChunkTime, error) {
	tid, err := tenantOf(ctx)
	if err != nil {
		return nil, err
	}
	res := []ChunkTime{}
	err = s.db.SelectContext(ctx, &res, `SELECT seq, at_ms FROM session_recording_chunks
		WHERE tenant_id = ? AND recording_id = ? ORDER BY seq`, tid, id)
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
		return deleteRecording(ctx, tx, tid, id)
	})
	if err == nil {
		s.reclaim(ctx)
	}
	return err
}

// reclaim moves what was written ahead (WAL) into the database file and empties the log, so that what was deleted is
// gone from both, and gives the free pages back.
func (s *SQLiteStore) reclaim(ctx context.Context) {
	_, _ = s.db.ExecContext(ctx, "PRAGMA wal_checkpoint(TRUNCATE)")
	_, _ = s.db.ExecContext(ctx, "PRAGMA incremental_vacuum")
}

// deleteRecording deletes a recording and its chunks, and takes them off the organization's usage. What they took in
// the file is overwritten (secure_delete); the caller reclaims after the commit.
func deleteRecording(ctx context.Context, tx *sqlx.Tx, tid tenant.ID, id string) error {
	if _, err := tx.ExecContext(ctx, "PRAGMA secure_delete = ON"); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE recording_usage SET stored_bytes = max(stored_bytes - coalesce((SELECT
		stored_bytes FROM session_recordings WHERE tenant_id = ? AND id = ?), 0), 0) WHERE tenant_id = ?`, tid, id, tid); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM session_recording_chunks WHERE tenant_id = ? AND recording_id = ?`, tid, id); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, "DELETE FROM session_recordings WHERE tenant_id = ? AND id = ?", tid, id)
	return err
}

func (s *SQLiteStore) Used(ctx context.Context) (int64, error) {
	tid, err := tenantOf(ctx)
	if err != nil {
		return 0, err
	}
	var used int64
	err = s.db.GetContext(ctx, &used, "SELECT coalesce(sum(stored_bytes), 0) FROM recording_usage WHERE tenant_id = ?", tid)
	return used, err
}

// Expire deletes one recording at a time, and reclaims its space before the next: the file doesn't grow with what is
// deleted, and the server's other writes wait for one recording at most.
func (s *SQLiteStore) Expire(ctx context.Context, before time.Time) (int, error) {
	tid, err := tenantOf(ctx)
	if err != nil {
		return 0, err
	}
	marked, err := s.db.ExecContext(ctx, `UPDATE session_recordings SET deleting_at = ? WHERE tenant_id = ? AND kind = ?
		AND state <> ? AND ended_at IS NOT NULL AND ended_at < ? AND deleting_at IS NULL`,
		millis(s.now()), tid, KindDesktop, StateRecording, millis(before))
	if err != nil {
		return 0, err
	}
	m, err := marked.RowsAffected()
	if err != nil {
		return 0, err
	}
	var ids []string
	if err := s.db.SelectContext(ctx, &ids, `SELECT id FROM session_recordings WHERE tenant_id = ? AND state <> ?
		AND kind <> ? AND ended_at IS NOT NULL AND ended_at < ? ORDER BY ended_at`, tid, StateRecording, KindDesktop,
		millis(before)); err != nil {
		return 0, err
	}
	n := int(m)
	for _, id := range ids {
		err := s.inTx(ctx, func(tx *sqlx.Tx) error { return deleteRecording(ctx, tx, tid, id) })
		if err != nil {
			return n, err
		}
		n++
		s.reclaim(ctx)
	}
	return n, nil
}

func (s *SQLiteStore) Interrupt(ctx context.Context, staleAfter time.Duration) (int, error) {
	tid, err := tenantOf(ctx)
	if err != nil {
		return 0, err
	}
	res, err := s.db.ExecContext(ctx, `UPDATE session_recordings SET state = ?, ended_at = seen_at,
		duration_ms = seen_at - started_at WHERE tenant_id = ? AND state = ? AND seen_at < ?`,
		StateInterrupted, tid, StateRecording, millis(s.now().Add(-staleAfter)))
	if err != nil {
		return 0, err
	}
	n, err := res.RowsAffected()
	return int(n), err
}

func (s *SQLiteStore) Reconcile(ctx context.Context) (before, after int64, err error) {
	tid, err := tenantOf(ctx)
	if err != nil {
		return 0, 0, err
	}
	err = s.inTx(ctx, func(tx *sqlx.Tx) error {
		if err := tx.GetContext(ctx, &before, "SELECT coalesce(sum(stored_bytes), 0) FROM recording_usage WHERE tenant_id = ?", tid); err != nil {
			return err
		}
		if err := tx.GetContext(ctx, &after, "SELECT coalesce(sum(stored_bytes), 0) FROM session_recordings WHERE tenant_id = ?", tid); err != nil {
			return err
		}
		var desktops int64
		if err := tx.GetContext(ctx, &desktops, "SELECT coalesce(sum(desktop_bytes), 0) FROM session_recordings WHERE tenant_id = ?", tid); err != nil {
			return err
		}
		// parts whose recording is gone, which nothing reads: their files are swept as orphans
		if _, err := tx.ExecContext(ctx, `DELETE FROM desktop_recording_parts WHERE tenant_id = ? AND NOT EXISTS
			(SELECT 1 FROM session_recordings r WHERE r.tenant_id = desktop_recording_parts.tenant_id
			AND r.id = desktop_recording_parts.recording_id)`, tid); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `INSERT INTO recording_usage (tenant_id, stored_bytes, desktop_bytes) VALUES (?, ?, ?)
			ON CONFLICT (tenant_id) DO UPDATE SET stored_bytes = excluded.stored_bytes, desktop_bytes = excluded.desktop_bytes
			WHERE stored_bytes <> excluded.stored_bytes OR desktop_bytes <> excluded.desktop_bytes`, tid, after, desktops)
		return err
	})
	return before, after, err
}

func (s *SQLiteStore) Tenants(ctx context.Context) ([]tenant.ID, error) {
	var ids []tenant.ID
	err := s.db.SelectContext(ctx, &ids, `SELECT tenant_id FROM recording_settings UNION SELECT tenant_id FROM session_recordings
		UNION SELECT tenant_id FROM recording_usage ORDER BY 1`)
	return ids, err
}
