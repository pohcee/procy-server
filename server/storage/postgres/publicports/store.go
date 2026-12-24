// Package publicports is the Postgres storage of the organizations' public ports setting (table public_ports,
// migration 2050): the application role's Store, and the read-only one of device processes.
package publicports

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jmoiron/sqlx"

	pp "github.com/pohcee/procy-server/server/publicports"
	"github.com/pohcee/procy-server/server/storage/postgres"
	"github.com/pohcee/procy-server/share/logger"
	"github.com/pohcee/procy-server/share/tenant"
)

// PostgresStore keeps the settings in public_ports (migration 2050) through the application role, in transactions
// of the tenant (row-level security). A change is in the change feed (entity publicports.EntityChanges).
type PostgresStore struct {
	db *sqlx.DB
}

var (
	_ pp.Store        = (*PostgresStore)(nil)
	_ pp.NodesChecker = (*PostgresStore)(nil)
)

// NewPostgresStore stores through db, the application connection.
func NewPostgresStore(db *sqlx.DB) *PostgresStore {
	return &PostgresStore{db: db}
}

type settingRow struct {
	Mode      string    `db:"mode"`
	UpdatedAt time.Time `db:"updated_at"`
	UpdatedBy string    `db:"updated_by"`
}

func getSetting(ctx context.Context, q sqlx.QueryerContext, query string, args ...any) (pp.Setting, bool, error) {
	var r settingRow
	err := sqlx.GetContext(ctx, q, &r, query, args...)
	if errors.Is(err, sql.ErrNoRows) {
		return pp.Setting{}, false, nil
	}
	if err != nil {
		return pp.Setting{}, false, err
	}
	m, err := pp.ParseMode(r.Mode)
	if err != nil {
		return pp.Setting{}, false, fmt.Errorf("stored %w", err)
	}
	return pp.Setting{Mode: m, UpdatedAt: r.UpdatedAt.UTC(), UpdatedBy: r.UpdatedBy}, true, nil
}

// Get implements Store.
func (s *PostgresStore) Get(ctx context.Context) (st pp.Setting, found bool, err error) {
	err = postgres.InTenant(ctx, s.db, func(tx *sqlx.Tx) error {
		st, found, err = getSetting(ctx, tx, "SELECT mode, updated_at, updated_by FROM public_ports")
		return err
	})
	if err != nil {
		return pp.Setting{}, false, fmt.Errorf("public ports: %w", err)
	}
	return st, found, nil
}

// Set implements Store.
func (s *PostgresStore) Set(ctx context.Context, mode pp.Mode, by string) (st pp.Setting, err error) {
	if _, err := pp.ParseMode(string(mode)); err != nil {
		return pp.Setting{}, err
	}
	err = postgres.InTenant(ctx, s.db, func(tx *sqlx.Tx) error {
		st, _, err = getSetting(ctx, tx, `INSERT INTO public_ports (tenant_id, mode, updated_at, updated_by)
			VALUES (current_setting('rport.tenant_id'), $1, now(), $2)
			ON CONFLICT (tenant_id) DO UPDATE SET mode = EXCLUDED.mode, updated_at = EXCLUDED.updated_at, updated_by = EXCLUDED.updated_by
			RETURNING mode, updated_at, updated_by`, string(mode), by)
		return err
	})
	if err != nil {
		return pp.Setting{}, fmt.Errorf("public ports: %w", err)
	}
	return st, nil
}

// Init implements Store.
func (s *PostgresStore) Init(ctx context.Context, tid tenant.ID, mode pp.Mode) error {
	if _, err := pp.ParseMode(string(mode)); err != nil {
		return err
	}
	err := postgres.InTenantID(ctx, s.db, tid, func(tx *sqlx.Tx) error {
		_, err := tx.ExecContext(ctx, "INSERT INTO public_ports (tenant_id, mode) VALUES ($1, $2) ON CONFLICT (tenant_id) DO NOTHING",
			string(tid), string(mode))
		return err
	})
	if err != nil {
		return fmt.Errorf("public ports: %w", err)
	}
	return nil
}

// NodesUpdating implements NodesChecker.
func (s *PostgresStore) NodesUpdating(ctx context.Context, version string) (bool, error) {
	var versions []string
	if err := s.db.SelectContext(ctx, &versions,
		"SELECT coalesce(version, '') FROM nodes WHERE heartbeat_at > now() - rport_node_live_for()"); err != nil {
		return false, fmt.Errorf("public ports: nodes: %w", err)
	}
	for _, v := range versions {
		if olderVersion(v, version) {
			return true, nil
		}
	}
	// the device roles: those that may execute device_tenants() (migrate.GrantDevice)
	var ungranted int
	if err := s.db.GetContext(ctx, &ungranted, `SELECT count(*) FROM (
			SELECT DISTINCT a.grantee FROM pg_proc p, aclexplode(p.proacl) a
			WHERE p.oid = to_regprocedure('device_tenants()') AND a.privilege_type = 'EXECUTE'
			  AND a.grantee <> p.proowner AND a.grantee <> 0) r
		WHERE NOT has_function_privilege(r.grantee, 'device_public_ports(text)', 'EXECUTE')`); err != nil {
		return false, fmt.Errorf("public ports: device roles: %w", err)
	}
	return ungranted > 0, nil
}

// PublishDesktopStore records that node sees the store of desktop recordings whose ID is id (blobstore.ID), and
// forgets what nodes gone for a day published.
func (s *PostgresStore) PublishDesktopStore(ctx context.Context, node, id string) error {
	if _, err := s.db.ExecContext(ctx, `INSERT INTO desktop_stores (node_id, store_id) VALUES ($1, $2)
		ON CONFLICT (node_id) DO UPDATE SET store_id = EXCLUDED.store_id, seen_at = now()`, node, id); err != nil {
		return fmt.Errorf("desktop stores: %w", err)
	}
	if _, err := s.db.ExecContext(ctx, "DELETE FROM desktop_stores WHERE seen_at < now() - interval '1 day'"); err != nil {
		return fmt.Errorf("desktop stores: %w", err)
	}
	return nil
}

// DesktopStores returns, by node, the IDs of the stores of desktop recordings that the live nodes published within
// fresh. A node that published none, or not lately, isn't listed.
func (s *PostgresStore) DesktopStores(ctx context.Context, fresh time.Duration) (map[string]string, error) {
	var rows []struct {
		Node  string `db:"node_id"`
		Store string `db:"store_id"`
	}
	if err := s.db.SelectContext(ctx, &rows, `SELECT d.node_id, d.store_id FROM desktop_stores d
		JOIN nodes n ON n.node_id = d.node_id
		WHERE n.heartbeat_at > now() - rport_node_live_for() AND d.seen_at > now() - $1::bigint * interval '1 millisecond'`,
		fresh.Milliseconds()); err != nil {
		return nil, fmt.Errorf("desktop stores: %w", err)
	}
	out := make(map[string]string, len(rows))
	for _, r := range rows {
		out[r.Node] = r.Store
	}
	return out, nil
}

// DeviceStore reads the settings in a device process (storage role "device") through device_public_ports. While
// its role may not execute it (granted by migrate.GrantDevice), every organization reads as having no row, so open,
// as with the previous release; the API refuses to lower a mode meanwhile (NodesUpdating). Writes are refused.
type DeviceStore struct {
	DB  *sqlx.DB
	Log *logger.Logger

	warned atomic.Bool
}

var _ pp.Store = (*DeviceStore)(nil)

func notGranted(err error) bool {
	var pe *pgconn.PgError
	return errors.As(err, &pe) && (pe.Code == "42501" || pe.Code == "42883")
}

// Get implements Store.
func (s *DeviceStore) Get(ctx context.Context) (pp.Setting, bool, error) {
	tid, err := postgres.TenantOf(ctx)
	if err != nil {
		return pp.Setting{}, false, err
	}
	st, found, err := getSetting(ctx, s.DB, "SELECT mode, updated_at, updated_by FROM device_public_ports($1)", string(tid))
	if notGranted(err) {
		if s.warned.CompareAndSwap(false, true) && s.Log != nil {
			s.Log.Infof("warning: public ports: this device role may not read the organizations' setting yet (run \"rportd migrate --grant-device-to ROLE\"); every organization is treated as open: %v", err)
		}
		return pp.Setting{}, false, nil
	}
	if err != nil {
		return pp.Setting{}, false, fmt.Errorf("public ports: %w", err)
	}
	return st, found, nil
}

// Set implements Store: refused.
func (*DeviceStore) Set(context.Context, pp.Mode, string) (pp.Setting, error) {
	return pp.Setting{}, pp.ErrNotOnDeviceProcess
}

// Init implements Store: refused.
func (*DeviceStore) Init(context.Context, tenant.ID, pp.Mode) error {
	return pp.ErrNotOnDeviceProcess
}

// parseVersion reads the major, minor and patch of a release version ("0.31.0", "v0.31.0-rc1"); false when v isn't
// one.
func parseVersion(v string) ([3]int, bool) {
	var out [3]int
	v = strings.TrimPrefix(strings.TrimSpace(v), "v")
	if i := strings.IndexAny(v, "-+ "); i >= 0 {
		v = v[:i]
	}
	parts := strings.Split(v, ".")
	if len(parts) != 3 {
		return out, false
	}
	for i, p := range parts {
		n, err := strconv.Atoi(p)
		if err != nil || n < 0 {
			return out, false
		}
		out[i] = n
	}
	return out, true
}

// olderVersion reports whether a node reporting v runs a release before mine: no version, a version that isn't one,
// or a lower one. With mine not a release version (a build from source), only a node without a version is older.
func olderVersion(v, mine string) bool {
	if strings.TrimSpace(v) == "" {
		return true
	}
	m, ok := parseVersion(mine)
	if !ok {
		return false
	}
	n, ok := parseVersion(v)
	if !ok {
		return true
	}
	for i := range n {
		if n[i] != m[i] {
			return n[i] < m[i]
		}
	}
	return false
}
