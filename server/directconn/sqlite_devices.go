package directconn

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/pohcee/procy-server/share/direct/introduce"
	"github.com/pohcee/procy-server/share/tenant"
)

const sqliteDevice = "SELECT client_id, setting, updated_at, updated_by FROM direct_devices WHERE tenant_id = ?"

func (s *SQLiteStore) devices(ctx context.Context, query string, args ...any) ([]Device, error) {
	tid, err := tenant.FromContext(ctx)
	if err != nil {
		return nil, fmt.Errorf("direct connections: %w", err)
	}
	var rows []DeviceRow
	if err := s.db.SelectContext(ctx, &rows, query, append([]any{string(tid)}, args...)...); err != nil {
		return nil, fmt.Errorf("direct connections: %w", err)
	}
	return DecodeDevices(rows)
}

// DecodeDevices decodes rows.
func DecodeDevices(rows []DeviceRow) ([]Device, error) {
	out := make([]Device, 0, len(rows))
	for _, r := range rows {
		d, err := r.Decode()
		if err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, nil
}

// Device implements DeviceStore.
func (s *SQLiteStore) Device(ctx context.Context, clientID string) (Device, error) {
	list, err := s.devices(ctx, sqliteDevice+" AND client_id = ?", clientID)
	if err != nil || len(list) == 0 {
		return Device{ClientID: clientID}, err
	}
	return list[0], nil
}

// Devices implements DeviceStore.
func (s *SQLiteStore) Devices(ctx context.Context) ([]Device, error) {
	return s.devices(ctx, sqliteDevice+" ORDER BY client_id")
}

// SetDevice implements DeviceStore.
func (s *SQLiteStore) SetDevice(ctx context.Context, d Device, by string) (Device, error) {
	tid, err := tenant.FromContext(ctx)
	if err != nil {
		return Device{}, fmt.Errorf("direct connections: %w", err)
	}
	d.UpdatedAt, d.UpdatedBy = time.Now().UTC().Truncate(time.Millisecond), by
	if d.Empty() {
		if _, err := s.db.ExecContext(ctx, "DELETE FROM direct_devices WHERE tenant_id = ? AND client_id = ?", string(tid), d.ClientID); err != nil {
			return Device{}, fmt.Errorf("direct connections: %w", err)
		}
		return Device{ClientID: d.ClientID}, nil
	}
	b, err := json.Marshal(d)
	if err != nil {
		return Device{}, err
	}
	res, err := s.db.ExecContext(ctx, `INSERT INTO direct_devices (tenant_id, client_id, setting, updated_at, updated_by)
		SELECT tenant_id, id, ?3, ?4, ?5 FROM clients WHERE tenant_id = ?1 AND id = ?2
		ON CONFLICT (tenant_id, client_id) DO UPDATE SET setting = excluded.setting, updated_at = excluded.updated_at,
			updated_by = excluded.updated_by`, string(tid), d.ClientID, string(b), d.UpdatedAt, by)
	if err != nil {
		return Device{}, fmt.Errorf("direct connections: %w", err)
	}
	if n, err := res.RowsAffected(); err != nil || n == 0 {
		return Device{}, ErrNoDevice
	}
	return d, nil
}

// Reports implements DeviceStore.
func (s *SQLiteStore) Reports(ctx context.Context, clientIDs ...string) (map[string]Report, error) {
	tid, err := tenant.FromContext(ctx)
	if err != nil {
		return nil, fmt.Errorf("direct connections: %w", err)
	}
	only := "null"
	if len(clientIDs) > 0 {
		b, err := json.Marshal(clientIDs)
		if err != nil {
			return nil, err
		}
		only = string(b)
	}
	var rows []ReportRow
	if err := s.db.SelectContext(ctx, &rows, `SELECT client_id, state, state_at, checked, checked_at FROM direct_reports
		WHERE tenant_id = ?1 AND (?2 = 'null' OR client_id IN (SELECT value FROM json_each(?2)))`, string(tid), only); err != nil {
		return nil, fmt.Errorf("direct connections: %w", err)
	}
	return DecodeReports(rows), nil
}

// DecodeReports returns the reports of rows by device.
func DecodeReports(rows []ReportRow) map[string]Report {
	out := make(map[string]Report, len(rows))
	for _, r := range rows {
		out[r.ClientID] = r.Decode()
	}
	return out
}

// report stores v in the column and when.
func (s *SQLiteStore) report(ctx context.Context, clientID, column string, v any, at time.Time) error {
	tid, err := tenant.FromContext(ctx)
	if err != nil {
		return fmt.Errorf("direct connections: %w", err)
	}
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	if _, err := s.db.ExecContext(ctx, `INSERT INTO direct_reports (tenant_id, client_id, `+column+`, `+column+`_at)
		SELECT tenant_id, id, ?3, ?4 FROM clients WHERE tenant_id = ?1 AND id = ?2
		ON CONFLICT (tenant_id, client_id) DO UPDATE SET `+column+` = excluded.`+column+`, `+column+`_at = excluded.`+column+`_at`,
		string(tid), clientID, string(b), at.UTC()); err != nil {
		return fmt.Errorf("direct connections: %w", err)
	}
	return nil
}

// SaveState implements DeviceStore.
func (s *SQLiteStore) SaveState(ctx context.Context, clientID string, st introduce.State) error {
	return s.report(ctx, clientID, "state", st, time.Now())
}

// SaveCheck implements DeviceStore.
func (s *SQLiteStore) SaveCheck(ctx context.Context, clientID string, c Check) error {
	return s.report(ctx, clientID, "checked", c, c.At)
}
