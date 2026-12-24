package recordings

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/jmoiron/sqlx"
)

func (s *SQLiteStore) DesktopRows(ctx context.Context) ([]DesktopRow, error) {
	tid, err := tenantOf(ctx)
	if err != nil {
		return nil, err
	}
	var rows []struct {
		ID         string        `db:"id"`
		Blobs      int           `db:"blobs"`
		State      string        `db:"state"`
		DeletingAt sql.NullInt64 `db:"deleting_at"`
		Missing    int           `db:"missing_blobs"`
	}
	if err := s.db.SelectContext(ctx, &rows, `SELECT id, blobs, state, deleting_at, missing_blobs FROM session_recordings
		WHERE tenant_id = ? AND kind = ?`, tid, KindDesktop); err != nil {
		return nil, err
	}
	out := make([]DesktopRow, 0, len(rows))
	for _, r := range rows {
		out = append(out, DesktopRow{ID: r.ID, Blobs: r.Blobs, Ended: r.State != StateRecording,
			Deleting: r.DeletingAt.Valid, MissingBlobs: r.Missing})
	}
	return out, nil
}

func (s *SQLiteStore) CountBlob(ctx context.Context, id string, p Part, limits Limits) error {
	tid, err := tenantOf(ctx)
	if err != nil {
		return err
	}
	return s.inTx(ctx, func(tx *sqlx.Tx) error {
		var r struct {
			State    string        `db:"state"`
			Blobs    int           `db:"blobs"`
			Stored   int64         `db:"desktop_bytes"`
			Deleting sql.NullInt64 `db:"deleting_at"`
		}
		err := tx.GetContext(ctx, &r, `SELECT state, blobs, desktop_bytes, deleting_at FROM session_recordings
			WHERE tenant_id = ? AND id = ? AND kind = ?`, tid, id, KindDesktop)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrEnded
		}
		if err != nil {
			return err
		}
		if r.State != StateRecording && r.State != StateInterrupted || r.Deleting.Valid {
			return ErrEnded
		}
		if p.Seq != r.Blobs {
			return fmt.Errorf("recordings: part %d of %s, %d expected", p.Seq, id, r.Blobs)
		}
		if limits.Organization > 0 {
			var used int64
			err := tx.GetContext(ctx, &used, "SELECT desktop_bytes FROM recording_usage WHERE tenant_id = ?", tid)
			if err != nil && !errors.Is(err, sql.ErrNoRows) {
				return err
			}
			if used+p.StoredBytes > limits.Organization {
				return ErrOrganizationFull
			}
		}
		if limits.Session > 0 && r.Stored+p.StoredBytes > limits.Session {
			return ErrSessionFull
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO desktop_recording_parts (tenant_id, recording_id, seq, at_ms, end_ms,
			screen, width, height, plain_bytes, stored_bytes, tag) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			tid, id, p.Seq, p.AtMs, p.EndMs, p.Screen, p.Width, p.Height, p.PlainBytes, p.StoredBytes, p.Tag); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE session_recordings SET blobs = blobs + 1, desktop_bytes = desktop_bytes + ?,
			output_bytes = output_bytes + ?, seen_at = ?, state = ?, ended_at = NULL WHERE tenant_id = ? AND id = ?`,
			p.StoredBytes, p.PlainBytes, millis(s.now()), StateRecording, tid, id); err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO recording_usage (tenant_id, desktop_bytes) VALUES (?, ?)
			ON CONFLICT (tenant_id) DO UPDATE SET desktop_bytes = desktop_bytes + excluded.desktop_bytes`, tid, p.StoredBytes)
		return err
	})
}

func (s *SQLiteStore) UncountBlob(ctx context.Context, id string, seq int, size int64) error {
	tid, err := tenantOf(ctx)
	if err != nil {
		return err
	}
	return s.inTx(ctx, func(tx *sqlx.Tx) error {
		var plain int64
		err := tx.GetContext(ctx, &plain, `SELECT p.plain_bytes FROM desktop_recording_parts p JOIN session_recordings r
			ON r.tenant_id = p.tenant_id AND r.id = p.recording_id
			WHERE p.tenant_id = ? AND p.recording_id = ? AND p.seq = ? AND r.blobs = ? + 1`, tid, id, seq, seq)
		if errors.Is(err, sql.ErrNoRows) {
			return nil // not the last one counted, or gone
		}
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM desktop_recording_parts WHERE tenant_id = ? AND recording_id = ? AND seq = ?`,
			tid, id, seq); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE session_recordings SET blobs = blobs - 1, desktop_bytes = max(desktop_bytes - ?, 0),
			output_bytes = max(output_bytes - ?, 0) WHERE tenant_id = ? AND id = ?`, size, plain, tid, id); err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `UPDATE recording_usage SET desktop_bytes = max(desktop_bytes - ?, 0) WHERE tenant_id = ?`,
			size, tid)
		return err
	})
}

func (s *SQLiteStore) StartDelete(ctx context.Context, id string) error {
	tid, err := tenantOf(ctx)
	if err != nil {
		return err
	}
	return s.inTx(ctx, func(tx *sqlx.Tx) error {
		var state string
		err := tx.GetContext(ctx, &state, "SELECT state FROM session_recordings WHERE tenant_id = ? AND id = ? AND kind = ?",
			tid, id, KindDesktop)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		if state == StateRecording {
			return ErrInProgress
		}
		_, err = tx.ExecContext(ctx, `UPDATE session_recordings SET deleting_at = ? WHERE tenant_id = ? AND id = ?
			AND deleting_at IS NULL`, millis(s.now()), tid, id)
		return err
	})
}

func (s *SQLiteStore) DeleteRow(ctx context.Context, id string) error {
	tid, err := tenantOf(ctx)
	if err != nil {
		return err
	}
	err = s.inTx(ctx, func(tx *sqlx.Tx) error {
		if _, err := tx.ExecContext(ctx, "PRAGMA secure_delete = ON"); err != nil {
			return err
		}
		var stored int64
		err := tx.GetContext(ctx, &stored, `SELECT desktop_bytes FROM session_recordings WHERE tenant_id = ? AND id = ?
			AND kind = ? AND deleting_at IS NOT NULL`, tid, id, KindDesktop)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE recording_usage SET desktop_bytes = max(desktop_bytes - ?, 0) WHERE tenant_id = ?`,
			stored, tid); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM desktop_recording_parts WHERE tenant_id = ? AND recording_id = ?", tid, id); err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, "DELETE FROM session_recordings WHERE tenant_id = ? AND id = ?", tid, id)
		return err
	})
	if err == nil {
		s.reclaim(ctx)
	}
	return err
}

func (s *SQLiteStore) MarkMissing(ctx context.Context, id string, missing int) error {
	tid, err := tenantOf(ctx)
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, "UPDATE session_recordings SET missing_blobs = ? WHERE tenant_id = ? AND id = ?", missing, tid, id)
	return err
}

func (s *SQLiteStore) Parts(ctx context.Context, id string) ([]Part, error) {
	tid, err := tenantOf(ctx)
	if err != nil {
		return nil, err
	}
	var parts []Part
	err = s.db.SelectContext(ctx, &parts, `SELECT seq, at_ms, end_ms, screen, width, height, plain_bytes, stored_bytes, tag
		FROM desktop_recording_parts WHERE tenant_id = ? AND recording_id = ? ORDER BY seq`, tid, id)
	return parts, err
}

func (s *SQLiteStore) FinishDesktop(ctx context.Context, id, state, reason string, endedAt time.Time, durationMs int64, seal []byte) error {
	tid, err := tenantOf(ctx)
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, `UPDATE session_recordings SET state = ?, end_reason = ?, ended_at = ?, seen_at = ?,
		duration_ms = ?, desktop_seal = ? WHERE tenant_id = ? AND id = ? AND kind = ? AND state IN (?, ?)`, state, reason,
		millis(endedAt), millis(s.now()), durationMs, seal, tid, id, KindDesktop, StateRecording, StateInterrupted)
	return err
}

func (s *SQLiteStore) DesktopUsed(ctx context.Context) (int64, error) {
	tid, err := tenantOf(ctx)
	if err != nil {
		return 0, err
	}
	var used int64
	err = s.db.GetContext(ctx, &used, "SELECT coalesce(sum(desktop_bytes), 0) FROM recording_usage WHERE tenant_id = ?", tid)
	return used, err
}
