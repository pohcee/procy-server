package pgserver

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/jmoiron/sqlx"

	chserver "github.com/pohcee/procy-server/server"
	"github.com/pohcee/procy-server/server/billing"
	"github.com/pohcee/procy-server/server/chconfig"
	"github.com/pohcee/procy-server/server/cluster"
	"github.com/pohcee/procy-server/server/storage/outbox"
	"github.com/pohcee/procy-server/server/storage/postgres"
	pgaccessrequests "github.com/pohcee/procy-server/server/storage/postgres/accessrequests"
	pgbilling "github.com/pohcee/procy-server/server/storage/postgres/billing"
	pgcloudstorage "github.com/pohcee/procy-server/server/storage/postgres/cloudstorage"
	"github.com/pohcee/procy-server/server/storage/postgres/device"
	pgdoors "github.com/pohcee/procy-server/server/storage/postgres/doors"
	pgpublicports "github.com/pohcee/procy-server/server/storage/postgres/publicports"
	"github.com/pohcee/procy-server/share/logger"
	"github.com/pohcee/procy-server/share/tenant"
)

// OutboxFile is the outbox of a device process, in its data directory.
const OutboxFile = "outbox.db"

// DeviceCoordinator is the cluster.Coordinator of a device process. Its database role has no access to the change
// feed, leases or schedule claims, so it never runs background work or scheduled runs (the api processes do), sees
// no changes, and its Run ships the outbox.
type DeviceCoordinator struct {
	db      *sqlx.DB
	nodeID  string
	shipper *outbox.Shipper
}

var _ cluster.Coordinator = (*DeviceCoordinator)(nil)

func (c *DeviceCoordinator) NodeID() string { return c.nodeID }

// Tenants returns the active tenants (device_tenants).
func (c *DeviceCoordinator) Tenants(ctx context.Context) ([]tenant.ID, error) {
	var rows []struct {
		ID     string `db:"id"`
		Status string `db:"status"`
	}
	if err := c.db.SelectContext(ctx, &rows, "SELECT id, status FROM device_tenants()"); err != nil {
		return nil, fmt.Errorf("cluster: tenants: %w", err)
	}
	var out []tenant.ID
	for _, r := range rows {
		if r.Status == "active" {
			out = append(out, tenant.ID(r.ID))
		}
	}
	return out, nil
}

// Lease is never held: background work runs on the api processes.
func (c *DeviceCoordinator) Lease(context.Context, string, tenant.ID, time.Duration) (bool, error) {
	return false, nil
}

// ClaimRun never claims: scheduled runs start on the api processes.
func (c *DeviceCoordinator) ClaimRun(context.Context, string, time.Time) (bool, error) {
	return false, nil
}

// Watch does nothing: a device process caches nothing that the feed would invalidate.
func (c *DeviceCoordinator) Watch(cluster.Watcher) {}

// SeesNoChanges is true: what other nodes change, the device process reads itself (the public ports setting: for
// each port it opens, and every 30 s).
func (c *DeviceCoordinator) SeesNoChanges() bool { return true }

// Run ships the outbox until ctx is done.
func (c *DeviceCoordinator) Run(ctx context.Context) error {
	c.shipper.Run(ctx)
	return nil
}

// Clustered is true.
func (c *DeviceCoordinator) Clustered() bool { return true }

// FlushClientStates ships the client states in the outbox now (clients.StateFlusher): a tunnel closed here stays
// closed when this process ends right after, as the database knows.
func (c *DeviceCoordinator) FlushClientStates(ctx context.Context) error {
	return c.shipper.Flush(ctx, outbox.KindClientState)
}

// stopFlush is how long the outbox is shipped at an orderly stop.
const stopFlush = 10 * time.Second

// flushAtStop ships what the outbox holds once the server stopped, for at most stopFlush: what can't be shipped
// stays in the file for the next start.
func (c *DeviceCoordinator) flushAtStop(log *logger.Logger) {
	ctx, cancel := context.WithTimeout(context.Background(), stopFlush)
	defer cancel()
	if _, err := c.shipper.ShipAll(ctx); err != nil {
		log.Infof("outbox: at the stop, not all was shipped; the rest is shipped at the next start: %v", err)
	}
}

// deviceTenants is the chserver.DeviceTenants of a device process: the tenant of a device from device_client_auth,
// whether its tenant takes it from device_admit_client.
type deviceTenants struct {
	db   *sqlx.DB
	auth device.ClientAuth
	keep *time.Duration
}

var _ chserver.DeviceTenants = deviceTenants{}

func (d deviceTenants) TenantOfClientAuth(ctx context.Context, clientAuthID string) (tenant.ID, bool, error) {
	tid, _, found, err := d.auth.Lookup(ctx, clientAuthID)
	return tid, found, err
}

type deviceTenantRow struct {
	ID         string        `db:"id"`
	Status     string        `db:"status"`
	MaxClients sql.NullInt64 `db:"max_clients"`
}

func (d deviceTenants) rows(ctx context.Context) ([]deviceTenantRow, error) {
	var rows []deviceTenantRow
	if err := d.db.SelectContext(ctx, &rows, "SELECT id, status, max_clients FROM device_tenants()"); err != nil {
		return nil, fmt.Errorf("device tenants: %w", err)
	}
	return rows, nil
}

// AdmitClient asks the database whether tenant tid takes the device clientID (device_admit_client, which the device
// role may execute): the count covers the clients of every process, not only this one's.
func (d deviceTenants) AdmitClient(ctx context.Context, tid tenant.ID, clientID string) (chserver.Admission, error) {
	return admitClient(ctx, d.db, tid, clientID, d.keep)
}

// Tenants are the tenants that can have devices (not reserved, no id starting with "_").
func (d deviceTenants) Tenants(ctx context.Context) ([]tenant.ID, error) {
	rows, err := d.rows(ctx)
	if err != nil {
		return nil, err
	}
	var out []tenant.ID
	for _, r := range rows {
		if r.Status != "reserved" && !strings.HasPrefix(r.ID, "_") {
			out = append(out, tenant.ID(r.ID))
		}
	}
	return out, nil
}

// storedClient reads a client's name and key from its stored record: a device process knows only the clients that connected
// to it, and a door's other device may be on another node.
func storedClient(store *device.Clients, log *logger.Logger) func(ctx context.Context, id string) (string, string) {
	return func(ctx context.Context, id string) (string, string) {
		c, err := store.Get(ctx, id, log)
		if err != nil || c == nil {
			return "", ""
		}
		_, key := c.GetConnectCapability()
		return c.GetName(), key
	}
}

// deviceNodeOpts fills opts for a node with [storage] role = "device": the device path on the device role's
// functions, what devices report through the outbox in the data directory, no API listener (the config refuses an
// [api] address), no vault. The repositories a device process has no use for (library, schedules, notifications,
// API tokens, vault) are left to the server's local SQLite files in the data directory, which stay empty: nothing on
// a device process writes them. API sessions (and OIDC sign-ins, in the same file) get no file at all
// (device.NoAPISessions): api_sessions.db stays as an earlier release left it, so going back to it works.
func deviceNodeOpts(ctx context.Context, cfg *chconfig.Config, db *sqlx.DB, opts *chserver.ServerOpts) (release func(), _ error) {
	// the device role can't read schema_migrations: the functions it needs must exist and be granted, and nothing
	// more may be
	if err := postgres.CheckDeviceRole(ctx, db); err != nil {
		return nil, err
	}
	if cfg.Metering.Enabled {
		if err := postgres.CheckDeviceMetering(ctx, db); err != nil {
			return nil, err
		}
	}
	var plans *billing.Plans
	if cfg.Billing.Enabled {
		if err := postgres.CheckDeviceBilling(ctx, db); err != nil {
			return nil, err
		}
		var err error
		if plans, err = billing.LoadPlans(cfg.Billing.PlansFile); err != nil {
			return nil, err
		}
	}
	if err := os.MkdirAll(cfg.Server.DataDir, 0o700); err != nil {
		return nil, fmt.Errorf("device: data dir: %w", err)
	}
	ob, err := outbox.Open(filepath.Join(cfg.Server.DataDir, OutboxFile), outbox.Options{})
	if err != nil {
		return nil, err
	}
	log := logger.NewLogger("outbox", cfg.Logging.LogOutput, cfg.Logging.LogLevel)
	clientStore := &device.Clients{DB: db, Outbox: ob, NodeID: cfg.Cluster.NodeID}
	opts.Repositories = &chserver.Repositories{
		Clients:       clientStore,
		StoredTunnels: device.StoredTunnels{DB: db},
		ClientGroups:  device.ClientGroups{DB: db},
		Jobs:          device.Jobs{Outbox: ob},
		Monitoring:    device.Monitoring{Outbox: ob},
		AuditLog:      device.AuditLog{Outbox: ob},
		Users:         device.NoUsers{},
		ClientAuth:    device.ClientAuth{DB: db},
		APISessions:   device.NoAPISessions{},
	}
	// tunnel activity is shipped with the rest of the outbox; without the grant (a database migrated, but the role
	// granted, by an earlier release) it waits there until the grant is given
	opts.Repositories.TunnelActivityWriter = device.TunnelActivity{Outbox: ob}
	// public-port use too (ingest_port_use, granted apart in the same way)
	opts.Repositories.PortUseWriter = device.PortUse{Outbox: ob}
	// the organizations' public ports setting, through device_public_ports (open while it isn't granted)
	opts.Repositories.PublicPorts = &pgpublicports.DeviceStore{DB: db, Log: log}
	// the client groups that need approved access requests, through device_access_policies (none while it isn't
	// granted): public ports to their devices are refused
	opts.Repositories.AccessPolicies = &pgaccessrequests.DevicePolicies{DB: db, Log: log}
	if cfg.Doors.Enabled {
		// the doors, through device_entry_doors and device_door; until they are granted the store finds none and says so
		store := pgdoors.NewDeviceStore(db, log)
		store.CheckGrant(ctx)
		opts.Doors = &chserver.DoorsOpts{Devices: store, StoredClient: storedClient(clientStore, log)}
	}
	if cfg.CloudStorage.Enabled {
		// what devices report of cloud storage, and their requests for settings, through device_storage_report and
		// device_storage_request_push; the api processes (which have the vault) send the settings
		store := pgcloudstorage.NewDeviceStore(db)
		if ok, err := store.Granted(ctx); err != nil || !ok {
			log.Infof("warning: cloud storage reports are dropped: the database role may not execute %s; grant it with rportd migrate --grant-device-to <role> (%v)",
				strings.Join(postgres.StorageDeviceFunctions, ", "), err)
		}
		opts.CloudStorage = &chserver.CloudStorageOpts{Device: store}
	}
	if cfg.Server.TunnelActivity {
		if ok, err := postgres.DeviceMayStoreTunnelActivity(ctx, db); err != nil || !ok {
			log.Infof("warning: tunnel activity waits in the outbox: the database role may not execute %s; grant it with rportd migrate --grant-device-to <role> (%v)",
				strings.Join(postgres.TunnelActivityDeviceFunctions, ", "), err)
		}
	}
	if cfg.Metering.Enabled {
		// what this process counts is shipped with the rest of the outbox; the api processes serve the usage API
		opts.Metering = &chserver.MeteringOpts{Writer: device.Usage{Outbox: ob}}
	}
	if cfg.Billing.Enabled {
		// tunnels are throttled and refused here too (a second check); the api processes run the upkeep
		opts.Billing = &chserver.BillingOpts{Plans: plans, Policies: pgbilling.PolicySource{DB: db}}
	}
	opts.SkipMigrations = false
	coord := &DeviceCoordinator{db: db, nodeID: cfg.Cluster.NodeID,
		shipper: &outbox.Shipper{Outbox: ob, Sink: device.Sink{DB: db}, Log: log}}
	opts.Cluster = coord
	// devices of every tenant connect; their client auth id names the tenant
	opts.DeviceTenants = deviceTenants{db: db, auth: device.ClientAuth{DB: db}, keep: keepDisconnectedClients(cfg)}
	// the session registry, and with peer calls the peer listener api processes dispatch to
	cp, err := newClusterProcess(cfg, db, coord, opts)
	if err != nil {
		_ = ob.Close()
		return nil, err
	}
	opts.Peer = cp
	return func() {
		coord.flushAtStop(log)
		_ = ob.Close()
	}, nil
}
