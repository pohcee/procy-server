// Package outbox is the local outbox of a device process: what devices report (job results, measurements,
// connection events, audit entries, client state, tunnel connections) is written to a SQLite file first and
// shipped to the database in batches by a Shipper, so a device process loses nothing while the database is
// unreachable and pays the database round trip once per batch. Items survive restarts. Each tenant's items are
// capped: when a tenant is full the oldest tunnel connection is dropped first, then the oldest measurement,
// connection event, audit entry or client state; job results and usage are never dropped.
package outbox

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"time"

	"github.com/jmoiron/sqlx"
	_ "github.com/mattn/go-sqlite3" // registers the sqlite3 driver

	"github.com/pohcee/procy-server/share/tenant"
)

// Kind is what an item is; each kind is shipped through its own ingest function.
type Kind string

// The kinds of items, in the order a Shipper ships them.
const (
	KindJobResult       Kind = "job_result"
	KindClientState     Kind = "client_state"
	KindConnectionEvent Kind = "connection_event"
	KindAudit           Kind = "audit"
	KindMeasurement     Kind = "measurement"
	// KindUsage is a flush of usage metering (one item per tenant per flush): small and bounded, never dropped.
	KindUsage Kind = "usage"
	// KindTunnelConnection is a write of a tunnel connection (tunnel activity): its open or its end.
	KindTunnelConnection Kind = "tunnel_connection"
	// KindPortUse is what a node counted of the use of public ports between two writes (portuse.Item).
	KindPortUse Kind = "port_use"
	// KindPortOpener is who opened public ports between two writes (portuse.OpenerItem).
	KindPortOpener Kind = "port_opener"
)

// Kinds are all kinds in shipping order.
var Kinds = []Kind{KindJobResult, KindUsage, KindClientState, KindConnectionEvent, KindTunnelConnection, KindPortUse, KindPortOpener, KindAudit, KindMeasurement}

// dropOrder is the order in which a full tenant's oldest items are dropped. Job results and usage are never dropped.
// Tunnel connections, port use and port openers go first: they pile up while a device role lacks the grant of their
// ingest function (ingest_tunnel_connections, ingest_port_use, ingest_port_openers), and must not push out what is
// still shipped.
var dropOrder = []Kind{KindTunnelConnection, KindPortUse, KindPortOpener, KindMeasurement, KindConnectionEvent, KindAudit, KindClientState}

// DefaultMaxPerTenant is the cap of a tenant's items when Options.MaxPerTenant is 0.
const DefaultMaxPerTenant = 100_000

// Item is one entry of the outbox.
type Item struct {
	ID     int64     `db:"id"`
	Kind   Kind      `db:"kind"`
	Tenant tenant.ID `db:"tenant_id"`
	// Key is the item's idempotency key, unique per kind and tenant.
	Key string `db:"key"`
	// Payload is the item as its ingest function takes it (a JSON object).
	Payload []byte    `db:"payload"`
	Added   time.Time `db:"added_at"`
}

// Options configure an Outbox.
type Options struct {
	// MaxPerTenant caps the items each tenant may hold (DefaultMaxPerTenant when 0).
	MaxPerTenant int
}

// Outbox is the outbox file. It is safe for concurrent use.
type Outbox struct {
	db      *sqlx.DB
	max     int
	mu      sync.Mutex // serializes Add, so the cap holds
	wake    chan struct{}
	dropped atomic.Int64
}

const schema = `CREATE TABLE IF NOT EXISTS outbox (
	id        INTEGER PRIMARY KEY AUTOINCREMENT,
	kind      TEXT    NOT NULL,
	tenant_id TEXT    NOT NULL,
	key       TEXT    NOT NULL,
	payload   BLOB    NOT NULL,
	added_at  DATETIME NOT NULL,
	UNIQUE (kind, tenant_id, key)
);
CREATE INDEX IF NOT EXISTS outbox_kind ON outbox (kind, id);
CREATE INDEX IF NOT EXISTS outbox_tenant_kind ON outbox (tenant_id, kind, id);
CREATE INDEX IF NOT EXISTS outbox_client_state ON outbox (tenant_id, ` + clientIDOf + `, id) WHERE kind = 'client_state';
CREATE TABLE IF NOT EXISTS dead_letters (
	id        INTEGER PRIMARY KEY,
	kind      TEXT    NOT NULL,
	tenant_id TEXT    NOT NULL,
	key       TEXT    NOT NULL,
	payload   BLOB    NOT NULL,
	added_at  DATETIME NOT NULL,
	reason    TEXT    NOT NULL,
	failed_at DATETIME NOT NULL
);`

// Open opens (creating it when missing) the outbox file at path.
func Open(path string, opts Options) (*Outbox, error) {
	// synchronous FULL: an item Add returned for survives a power loss
	db, err := sqlx.Open("sqlite3", "file:"+path+"?_journal_mode=WAL&_sync=FULL&_busy_timeout=5000&_txlock=immediate")
	if err != nil {
		return nil, fmt.Errorf("outbox: open %s: %w", path, err)
	}
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(schema); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("outbox: open %s: %w", path, err)
	}
	if opts.MaxPerTenant <= 0 {
		opts.MaxPerTenant = DefaultMaxPerTenant
	}
	return &Outbox{db: db, max: opts.MaxPerTenant, wake: make(chan struct{}, 1)}, nil
}

// Close closes the file.
func (o *Outbox) Close() error { return o.db.Close() }

// Wake is signaled after an item was added.
func (o *Outbox) Wake() <-chan struct{} { return o.wake }

// Dropped is the number of items dropped because their tenant was full, since Open.
func (o *Outbox) Dropped() int64 { return o.dropped.Load() }

// Add stores an item. An item with the kind, tenant and key of a stored one is ignored. When the tenant holds
// MaxPerTenant items the oldest droppable item is dropped to make room; when only job results and usage are left, a
// new job result or usage item is stored anyway and any other new item is dropped.
func (o *Outbox) Add(ctx context.Context, kind Kind, tid tenant.ID, key string, payload []byte) error {
	return o.AddAll(ctx, []Item{{Kind: kind, Tenant: tid, Key: key, Payload: payload}})
}

// AddAll stores items (their Kind, Tenant, Key and Payload) in one transaction, each as Add stores one.
func (o *Outbox) AddAll(ctx context.Context, items []Item) error {
	for _, it := range items {
		if it.Tenant == "" {
			return fmt.Errorf("outbox: %w", tenant.ErrMissing)
		}
		if it.Key == "" {
			return errors.New("outbox: empty key")
		}
	}
	if len(items) == 0 {
		return nil
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	tx, err := o.db.BeginTxx(ctx, nil)
	if err != nil {
		return fmt.Errorf("outbox: add: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	for _, it := range items {
		if err := o.addTx(ctx, tx, it.Kind, it.Tenant, it.Key, it.Payload); err != nil {
			return fmt.Errorf("outbox: add: %w", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("outbox: add: %w", err)
	}
	select {
	case o.wake <- struct{}{}:
	default:
	}
	return nil
}

func (o *Outbox) addTx(ctx context.Context, tx *sqlx.Tx, kind Kind, tid tenant.ID, key string, payload []byte) error {
	var dup int
	if err := tx.GetContext(ctx, &dup, "SELECT count(*) FROM outbox WHERE kind = ? AND tenant_id = ? AND key = ?", kind, tid, key); err != nil {
		return err
	}
	if dup > 0 {
		return nil // stored already
	}
	var n int
	if err := tx.GetContext(ctx, &n, "SELECT count(*) FROM outbox WHERE tenant_id = ?", tid); err != nil {
		return err
	}
	if n >= o.max {
		made, err := dropOldest(ctx, tx, tid)
		if err != nil {
			return err
		}
		if !made && !neverDropped(kind) {
			o.dropped.Add(1)
			return nil
		}
		if made {
			o.dropped.Add(1)
		}
	}
	_, err := tx.ExecContext(ctx, "INSERT OR IGNORE INTO outbox (kind, tenant_id, key, payload, added_at) VALUES (?, ?, ?, ?, ?)",
		kind, tid, key, payload, time.Now().UTC())
	return err
}

func dropOldest(ctx context.Context, tx *sqlx.Tx, tid tenant.ID) (bool, error) {
	for _, k := range dropOrder {
		res, err := tx.ExecContext(ctx, `DELETE FROM outbox WHERE id = (
			SELECT id FROM outbox WHERE tenant_id = ? AND kind = ? ORDER BY id LIMIT 1)`, tid, k)
		if err != nil {
			return false, err
		}
		if n, _ := res.RowsAffected(); n > 0 {
			return true, nil
		}
	}
	return false, nil
}

// neverDropped: kinds stored even when their tenant is full.
func neverDropped(k Kind) bool { return k == KindJobResult || k == KindUsage }

// Pending returns up to limit of the oldest items of kind.
func (o *Outbox) Pending(ctx context.Context, kind Kind, limit int) ([]Item, error) {
	var items []Item
	if err := o.db.SelectContext(ctx, &items, "SELECT id, kind, tenant_id, key, payload, added_at FROM outbox WHERE kind = ? ORDER BY id LIMIT ?", kind, limit); err != nil {
		return nil, fmt.Errorf("outbox: pending: %w", err)
	}
	return items, nil
}

// clientIDOf is the client_id of an item's payload (NULL when it isn't JSON), as indexed for client states: an index
// on an expression, so that a file of this version stays usable by one that doesn't know it (SQLite keeps the index
// up to date on every insert), and an existing file gets it on its next open.
const clientIDOf = `CASE WHEN json_valid(CAST(payload AS TEXT)) THEN json_extract(CAST(payload AS TEXT), '$.client_id') END`

// LatestClientState returns the newest pending client state (KindClientState) of the client clientID of tid; nil
// without one. It reads the index of client states (outbox_client_state).
func (o *Outbox) LatestClientState(ctx context.Context, tid tenant.ID, clientID string) (*Item, error) {
	var items []Item
	if err := o.db.SelectContext(ctx, &items, `SELECT id, kind, tenant_id, key, payload, added_at FROM outbox
		WHERE tenant_id = ? AND kind = 'client_state' AND `+clientIDOf+` = ? ORDER BY id DESC LIMIT 1`,
		tid, clientID); err != nil {
		return nil, fmt.Errorf("outbox: latest client state: %w", err)
	}
	if len(items) == 0 {
		return nil, nil
	}
	return &items[0], nil
}

// Remove deletes the items with ids (shipped ones).
func (o *Outbox) Remove(ctx context.Context, ids []int64) error {
	if len(ids) == 0 {
		return nil
	}
	q, args, err := sqlx.In("DELETE FROM outbox WHERE id IN (?)", ids)
	if err != nil {
		return err
	}
	if _, err := o.db.ExecContext(ctx, q, args...); err != nil {
		return fmt.Errorf("outbox: remove: %w", err)
	}
	return nil
}

// DeadLetter moves items the database rejected into the file's dead_letters table with reason, where they are
// kept (for job results, which are never dropped) for an operator to look at.
func (o *Outbox) DeadLetter(ctx context.Context, it Item, reason string) error {
	tx, err := o.db.BeginTxx(ctx, nil)
	if err != nil {
		return fmt.Errorf("outbox: dead letter: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, `INSERT OR REPLACE INTO dead_letters (id, kind, tenant_id, key, payload, added_at, reason, failed_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)`, it.ID, it.Kind, it.Tenant, it.Key, it.Payload, it.Added, reason, time.Now().UTC()); err != nil {
		return fmt.Errorf("outbox: dead letter: %w", err)
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM outbox WHERE id = ?", it.ID); err != nil {
		return fmt.Errorf("outbox: dead letter: %w", err)
	}
	return tx.Commit()
}

// DeadLetters returns how many items were moved to the dead letters.
func (o *Outbox) DeadLetters(ctx context.Context) (int, error) {
	var n int
	err := o.db.GetContext(ctx, &n, "SELECT count(*) FROM dead_letters")
	return n, err
}

// Count returns how many items the outbox holds for tid, or for every tenant when tid is empty.
func (o *Outbox) Count(ctx context.Context, tid tenant.ID) (int, error) {
	var n int
	var err error
	if tid == "" {
		err = o.db.GetContext(ctx, &n, "SELECT count(*) FROM outbox")
	} else {
		err = o.db.GetContext(ctx, &n, "SELECT count(*) FROM outbox WHERE tenant_id = ?", tid)
	}
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	return n, err
}
