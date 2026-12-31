package directconn

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/jmoiron/sqlx"

	dc "github.com/pohcee/procy-server/server/directconn"
	"github.com/pohcee/procy-server/server/storage/postgres"
	"github.com/pohcee/procy-server/share/direct/introduce"
)

const selectDevice = "SELECT client_id, setting, updated_at, updated_by FROM direct_devices WHERE tenant_id = current_setting('rport.tenant_id')"

func (s *PostgresStore) devices(ctx context.Context, query string, args ...any) (out []dc.Device, err error) {
	err = postgres.InTenant(ctx, s.db, func(tx *sqlx.Tx) error {
		var rows []dc.DeviceRow
		if err := tx.SelectContext(ctx, &rows, query, args...); err != nil {
			return err
		}
		out, err = dc.DecodeDevices(rows)
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("direct connections: %w", err)
	}
	return out, nil
}

// Device implements DeviceStore.
func (s *PostgresStore) Device(ctx context.Context, clientID string) (dc.Device, error) {
	list, err := s.devices(ctx, selectDevice+" AND client_id = $1", clientID)
	if err != nil || len(list) == 0 {
		return dc.Device{ClientID: clientID}, err
	}
	return list[0], nil
}

// Devices implements DeviceStore.
func (s *PostgresStore) Devices(ctx context.Context) ([]dc.Device, error) {
	return s.devices(ctx, selectDevice+` ORDER BY client_id COLLATE "C"`)
}

// SetDevice implements DeviceStore.
func (s *PostgresStore) SetDevice(ctx context.Context, d dc.Device, by string) (dc.Device, error) {
	tid, err := postgres.TenantOf(ctx)
	if err != nil {
		return dc.Device{}, err
	}
	b, err := json.Marshal(d)
	if err != nil {
		return dc.Device{}, err
	}
	out := dc.Device{ClientID: d.ClientID}
	err = postgres.InTenantID(ctx, s.db, tid, func(tx *sqlx.Tx) error {
		if d.Empty() {
			_, err := tx.ExecContext(ctx, "DELETE FROM direct_devices WHERE tenant_id = $1 AND client_id = $2", string(tid), d.ClientID)
			return err
		}
		ok, err := postgres.LockClient(ctx, tx, tid, d.ClientID)
		if err != nil {
			return err
		}
		if !ok {
			return dc.ErrNoDevice
		}
		var r dc.DeviceRow
		if err := tx.GetContext(ctx, &r, `INSERT INTO direct_devices (tenant_id, client_id, setting, updated_at, updated_by)
			VALUES ($1, $2, $3, now(), $4)
			ON CONFLICT (tenant_id, client_id) DO UPDATE SET setting = EXCLUDED.setting, updated_at = EXCLUDED.updated_at,
				updated_by = EXCLUDED.updated_by
			RETURNING client_id, setting, updated_at, updated_by`, string(tid), d.ClientID, string(b), by); err != nil {
			return err
		}
		out, err = r.Decode()
		return err
	})
	if err != nil {
		return dc.Device{}, fmt.Errorf("direct connections: %w", err)
	}
	return out, nil
}

// Reports implements DeviceStore.
func (s *PostgresStore) Reports(ctx context.Context, clientIDs ...string) (map[string]dc.Report, error) {
	var rows []dc.ReportRow
	err := postgres.InTenant(ctx, s.db, func(tx *sqlx.Tx) error {
		return tx.SelectContext(ctx, &rows, `SELECT client_id, state, state_at, checked, checked_at FROM direct_reports
			WHERE tenant_id = current_setting('rport.tenant_id') AND ($1 OR client_id = ANY ($2))`, len(clientIDs) == 0, clientIDs)
	})
	if err != nil {
		return nil, fmt.Errorf("direct connections: %w", err)
	}
	return dc.DecodeReports(rows), nil
}

// report stores v in the column and when; nothing without the device.
func (s *PostgresStore) report(ctx context.Context, clientID, column string, v any, at time.Time) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	if err := postgres.InTenant(ctx, s.db, func(tx *sqlx.Tx) error {
		_, err := tx.ExecContext(ctx, `INSERT INTO direct_reports (tenant_id, client_id, `+column+`, `+column+`_at)
			SELECT tenant_id, id, $2, $3 FROM clients WHERE tenant_id = current_setting('rport.tenant_id') AND id = $1
			ON CONFLICT (tenant_id, client_id) DO UPDATE SET `+column+` = EXCLUDED.`+column+`, `+column+`_at = EXCLUDED.`+column+`_at`,
			clientID, string(b), at)
		return err
	}); err != nil {
		return fmt.Errorf("direct connections: %w", err)
	}
	return nil
}

// SaveState implements DeviceStore.
func (s *PostgresStore) SaveState(ctx context.Context, clientID string, st introduce.State) error {
	return s.report(ctx, clientID, "state", st, time.Now())
}

// SaveCheck implements DeviceStore.
func (s *PostgresStore) SaveCheck(ctx context.Context, clientID string, c dc.Check) error {
	return s.report(ctx, clientID, "checked", c, c.At)
}
