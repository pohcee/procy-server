package cloudstorage

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jmoiron/sqlx"

	"github.com/pohcee/procy-server/server/cloudstorage"
	"github.com/pohcee/procy-server/server/storage/postgres"
)

// ErrNotGranted: the database role of the device process may not execute the cloud storage device functions yet
// (postgres.StorageDeviceFunctions, granted by "rportd migrate --grant-device-to ROLE"), or the database hasn't them.
var ErrNotGranted = errors.New(`cloud storage: this node's database role may not store cloud storage reports or ask ` +
	`for their settings yet; run "rportd migrate --grant-device-to ROLE"`)

// maxReportItems is the most items device_storage_report takes at once.
const maxReportItems = 1000

// DeviceStore keeps the cloud storage reports of a device process (storage role "device"), which reads and writes no
// table, through device_storage_report and device_storage_request_push (migration 2600). The tenant comes from ctx.
// While its role may not execute them, each call returns an error wrapping ErrNotGranted.
type DeviceStore struct {
	db *sqlx.DB
}

var (
	_ cloudstorage.ReportStore  = (*DeviceStore)(nil)
	_ cloudstorage.PushRequests = (*DeviceStore)(nil)
)

// NewDeviceStore returns a store on db, connected as the device role.
func NewDeviceStore(db *sqlx.DB) *DeviceStore {
	return &DeviceStore{db: db}
}

// Granted reports whether the role may execute the device functions.
func (s *DeviceStore) Granted(ctx context.Context) (bool, error) {
	return postgres.DeviceMayStoreStorage(ctx, s.db)
}

// reportItem is an item as device_storage_report takes it.
type reportItem struct {
	Kind string          `json:"kind"`
	ID   string          `json:"id"`
	Info json.RawMessage `json:"info"`
}

// SaveReport implements cloudstorage.ReportStore. Items whose info isn't JSON are skipped, as the function skips
// those that aren't an object or larger than 64 KiB; more than 1000 items go in several calls.
func (s *DeviceStore) SaveReport(ctx context.Context, clientID string, items []cloudstorage.Status) (map[string]cloudstorage.Totals, error) {
	tid, err := postgres.TenantOf(ctx)
	if err != nil {
		return nil, fmt.Errorf("cloud storage: %w", err)
	}
	list := make([]reportItem, 0, len(items))
	for _, it := range items {
		info := it.Info
		if len(info) == 0 {
			info = json.RawMessage("null")
		} else if !json.Valid(info) {
			continue
		}
		list = append(list, reportItem{Kind: it.Kind, ID: it.ID, Info: info})
	}
	prev := map[string]cloudstorage.Totals{}
	for len(list) > 0 {
		part := list[:min(len(list), maxReportItems)]
		list = list[len(part):]
		b, err := json.Marshal(part)
		if err != nil {
			return nil, fmt.Errorf("cloud storage: report: %w", err)
		}
		var rows []struct {
			Kind string `db:"kind"`
			ID   string `db:"id"`
			Up   int64  `db:"up"`
			Down int64  `db:"down"`
		}
		err = s.db.SelectContext(ctx, &rows, "SELECT kind, id, up, down FROM device_storage_report($1, $2, $3::jsonb)",
			string(tid), clientID, string(b))
		if err != nil {
			return nil, deviceError("report", err)
		}
		for _, r := range rows {
			prev[cloudstorage.StatusKey(r.Kind, r.ID)] = cloudstorage.Totals{Up: r.Up, Down: r.Down}
		}
	}
	return prev, nil
}

// RequestPush implements cloudstorage.PushRequests: a process with the vault sends clientID a put_storage.
func (s *DeviceStore) RequestPush(ctx context.Context, clientID, reason string) error {
	tid, err := postgres.TenantOf(ctx)
	if err != nil {
		return fmt.Errorf("cloud storage: %w", err)
	}
	if _, err := s.db.ExecContext(ctx, "SELECT device_storage_request_push($1, $2, $3)", string(tid), clientID, reason); err != nil {
		return deviceError("request a push", err)
	}
	return nil
}

// deviceError wraps ErrNotGranted when err says the role may not execute the function, or it doesn't exist.
func deviceError(what string, err error) error {
	var pe *pgconn.PgError
	if errors.As(err, &pe) && (pe.Code == "42501" || pe.Code == "42883") {
		return fmt.Errorf("%w (%s: %v)", ErrNotGranted, what, err)
	}
	return fmt.Errorf("cloud storage: %s: %w", what, err)
}
