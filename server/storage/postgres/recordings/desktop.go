package recordings

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"math"
	"time"

	"github.com/jmoiron/sqlx"

	rec "github.com/pohcee/procy-server/server/recordings"
	"github.com/pohcee/procy-server/share/tenant"
)

// The rows of desktop recordings (migration 2420); their blobs are outside the database (recordings.DesktopBlobs).

func (s *Store) DesktopRows(ctx context.Context) (out []rec.DesktopRow, err error) {
	err = s.inTenant(ctx, func(tx *sqlx.Tx, tid tenant.ID) error {
		var rows []struct {
			ID       string `db:"id"`
			Blobs    int    `db:"blobs"`
			State    string `db:"state"`
			Deleting bool   `db:"deleting"`
			Missing  int    `db:"missing_blobs"`
		}
		if err := tx.SelectContext(ctx, &rows, `SELECT id, blobs, state, deleting_at IS NOT NULL AS deleting, missing_blobs
			FROM session_recordings WHERE tenant_id = $1 AND kind = $2`, string(tid), rec.KindDesktop); err != nil {
			return err
		}
		out = make([]rec.DesktopRow, 0, len(rows))
		for _, r := range rows {
			out = append(out, rec.DesktopRow{ID: r.ID, Blobs: r.Blobs, Ended: r.State != rec.StateRecording,
				Deleting: r.Deleting, MissingBlobs: r.Missing})
		}
		return nil
	})
	return out, err
}

func (s *Store) CountBlob(ctx context.Context, id string, p rec.Part, limits rec.Limits) error {
	return s.inTenant(ctx, func(tx *sqlx.Tx, tid tenant.ID) error {
		var r struct {
			State    string `db:"state"`
			Blobs    int    `db:"blobs"`
			Stored   int64  `db:"desktop_bytes"`
			Deleting bool   `db:"deleting"`
		}
		err := tx.GetContext(ctx, &r, `SELECT state, blobs, desktop_bytes, deleting_at IS NOT NULL AS deleting
			FROM session_recordings WHERE tenant_id = $1 AND id = $2 AND kind = $3 FOR UPDATE`, string(tid), id, rec.KindDesktop)
		if errors.Is(err, sql.ErrNoRows) {
			return rec.ErrEnded
		}
		if err != nil {
			return err
		}
		if r.State != rec.StateRecording && r.State != rec.StateInterrupted || r.Deleting {
			return rec.ErrEnded
		}
		if p.Seq != r.Blobs {
			return fmt.Errorf("recordings: part %d of %s, %d expected", p.Seq, id, r.Blobs)
		}
		if limits.Session > 0 && r.Stored+p.StoredBytes > limits.Session {
			return rec.ErrSessionFull
		}
		organization := int64(math.MaxInt64)
		if limits.Organization > 0 {
			organization = limits.Organization
		}
		if p.StoredBytes > organization {
			return rec.ErrOrganizationFull
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO desktop_recording_parts (tenant_id, recording_id, seq, at_ms, end_ms,
			screen, width, height, plain_bytes, stored_bytes, tag) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11)`,
			string(tid), id, p.Seq, p.AtMs, p.EndMs, p.Screen, p.Width, p.Height, p.PlainBytes, p.StoredBytes, p.Tag); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE session_recordings SET blobs = blobs + 1, desktop_bytes = desktop_bytes + $1,
			output_bytes = output_bytes + $2, seen_at = now(), state = 'recording', ended_at = NULL WHERE tenant_id = $3 AND id = $4`,
			p.StoredBytes, p.PlainBytes, string(tid), id); err != nil {
			return err
		}
		// last, as it holds the organization's row until the commit
		var used int64
		err = tx.GetContext(ctx, &used, `INSERT INTO recording_usage (tenant_id, desktop_bytes) VALUES ($1, $2)
			ON CONFLICT (tenant_id) DO UPDATE SET desktop_bytes = recording_usage.desktop_bytes + excluded.desktop_bytes
			WHERE recording_usage.desktop_bytes + excluded.desktop_bytes <= $3 RETURNING desktop_bytes`,
			string(tid), p.StoredBytes, organization)
		if errors.Is(err, sql.ErrNoRows) {
			return rec.ErrOrganizationFull // and nothing is counted: the transaction is rolled back
		}
		return err
	})
}

func (s *Store) UncountBlob(ctx context.Context, id string, seq int, size int64) error {
	return s.inTenant(ctx, func(tx *sqlx.Tx, tid tenant.ID) error {
		var plain int64
		err := tx.GetContext(ctx, &plain, `SELECT p.plain_bytes FROM desktop_recording_parts p JOIN session_recordings r
			ON r.tenant_id = p.tenant_id AND r.id = p.recording_id
			WHERE p.tenant_id = $1 AND p.recording_id = $2 AND p.seq = $3 AND r.blobs = $3 + 1 FOR UPDATE OF r`,
			string(tid), id, seq)
		if errors.Is(err, sql.ErrNoRows) {
			return nil // not the last one counted, or gone
		}
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM desktop_recording_parts WHERE tenant_id = $1 AND recording_id = $2 AND seq = $3`,
			string(tid), id, seq); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE session_recordings SET blobs = blobs - 1,
			desktop_bytes = greatest(desktop_bytes - $3, 0), output_bytes = greatest(output_bytes - $4, 0)
			WHERE tenant_id = $1 AND id = $2`, string(tid), id, size, plain); err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `UPDATE recording_usage SET desktop_bytes = greatest(desktop_bytes - $2, 0) WHERE tenant_id = $1`,
			string(tid), size)
		return err
	})
}

func (s *Store) StartDelete(ctx context.Context, id string) error {
	return s.inTenant(ctx, func(tx *sqlx.Tx, tid tenant.ID) error {
		var state string
		err := tx.GetContext(ctx, &state, `SELECT state FROM session_recordings WHERE tenant_id = $1 AND id = $2 AND kind = $3
			FOR UPDATE`, string(tid), id, rec.KindDesktop)
		if errors.Is(err, sql.ErrNoRows) {
			return rec.ErrNotFound
		}
		if err != nil {
			return err
		}
		if state == rec.StateRecording {
			return rec.ErrInProgress
		}
		_, err = tx.ExecContext(ctx, `UPDATE session_recordings SET deleting_at = now() WHERE tenant_id = $1 AND id = $2
			AND deleting_at IS NULL`, string(tid), id)
		return err
	})
}

func (s *Store) DeleteRow(ctx context.Context, id string) error {
	return s.inTenant(ctx, func(tx *sqlx.Tx, tid tenant.ID) error {
		// the parts go with it (ON DELETE CASCADE)
		var stored []int64
		if err := tx.SelectContext(ctx, &stored, `DELETE FROM session_recordings WHERE tenant_id = $1 AND id = $2 AND kind = $3
			AND deleting_at IS NOT NULL RETURNING desktop_bytes`, string(tid), id, rec.KindDesktop); err != nil {
			return err
		}
		if len(stored) == 0 || stored[0] == 0 {
			return nil
		}
		_, err := tx.ExecContext(ctx, `UPDATE recording_usage SET desktop_bytes = greatest(desktop_bytes - $2, 0) WHERE tenant_id = $1`,
			string(tid), stored[0])
		return err
	})
}

func (s *Store) MarkMissing(ctx context.Context, id string, missing int) error {
	return s.inTenant(ctx, func(tx *sqlx.Tx, tid tenant.ID) error {
		_, err := tx.ExecContext(ctx, "UPDATE session_recordings SET missing_blobs = $3 WHERE tenant_id = $1 AND id = $2",
			string(tid), id, missing)
		return err
	})
}

func (s *Store) Parts(ctx context.Context, id string) (parts []rec.Part, err error) {
	err = s.inTenant(ctx, func(tx *sqlx.Tx, tid tenant.ID) error {
		return tx.SelectContext(ctx, &parts, `SELECT seq, at_ms, end_ms, screen, width, height, plain_bytes, stored_bytes, tag
			FROM desktop_recording_parts WHERE tenant_id = $1 AND recording_id = $2 ORDER BY seq`, string(tid), id)
	})
	return parts, err
}

func (s *Store) FinishDesktop(ctx context.Context, id, state, reason string, endedAt time.Time, durationMs int64, seal []byte) error {
	return s.inTenant(ctx, func(tx *sqlx.Tx, tid tenant.ID) error {
		_, err := tx.ExecContext(ctx, `UPDATE session_recordings SET state = $1, end_reason = $2, ended_at = $3, seen_at = now(),
			duration_ms = $4, desktop_seal = $5 WHERE tenant_id = $6 AND id = $7 AND kind = $8 AND state IN ('recording', 'interrupted')`,
			state, reason, endedAt, durationMs, seal, string(tid), id, rec.KindDesktop)
		return err
	})
}

func (s *Store) DesktopUsed(ctx context.Context) (used int64, err error) {
	err = s.inTenant(ctx, func(tx *sqlx.Tx, tid tenant.ID) error {
		return tx.GetContext(ctx, &used, "SELECT coalesce(sum(desktop_bytes), 0) FROM recording_usage WHERE tenant_id = $1", string(tid))
	})
	return used, err
}
