package device

import (
	"context"
	"errors"
	"strings"
	"sync/atomic"

	"github.com/jmoiron/sqlx"

	"github.com/pohcee/procy-server/server/storage/outbox"
	"github.com/pohcee/procy-server/server/tunnelactivity"
	"github.com/pohcee/procy-server/share/logger"
)

// TunnelActivity is the tunnelactivity.Writer of a device process: each write goes into the outbox (kind
// "tunnel_connection", dropped first when a tenant is full), whose Shipper calls ingest_tunnel_connections.
type TunnelActivity struct {
	Outbox *outbox.Outbox
}

var _ tunnelactivity.Writer = TunnelActivity{}

// Write adds cs to the outbox in one transaction; a write whose key is there already is not added again.
func (a TunnelActivity) Write(ctx context.Context, cs []tunnelactivity.Connection) error {
	items := make([]outbox.Item, 0, len(cs))
	for _, c := range cs {
		p, err := c.Payload()
		if err != nil {
			return err
		}
		items = append(items, outbox.Item{Kind: outbox.KindTunnelConnection, Tenant: c.TenantID, Key: c.Item().Key, Payload: p})
	}
	return a.Outbox.AddAll(ctx, items)
}

// tunnelIngestBatch is the most items per ingest_tunnel_connections call (the function takes up to 1000).
const tunnelIngestBatch = 500

// TunnelActivityIngest is the tunnelactivity.Writer of a node connected as the application role (storage role
// "all"): it calls ingest_tunnel_connections directly. Rejected connections are logged and dropped; while the role
// may not execute the function, writes are dropped with one warning.
type TunnelActivityIngest struct {
	DB  *sqlx.DB
	Log *logger.Logger

	warned atomic.Bool
}

var _ tunnelactivity.Writer = (*TunnelActivityIngest)(nil)

// Write ships cs; an error means the database didn't answer, and the Recorder retries them.
func (w *TunnelActivityIngest) Write(ctx context.Context, cs []tunnelactivity.Connection) error {
	items := make([]outbox.Item, 0, len(cs))
	for _, c := range cs {
		p, err := c.Payload()
		if err != nil {
			return err
		}
		items = append(items, outbox.Item{Kind: outbox.KindTunnelConnection, Tenant: c.TenantID, Key: c.Item().Key, Payload: p})
	}
	sink := Sink{DB: w.DB}
	for len(items) > 0 {
		n := min(len(items), tunnelIngestBatch)
		statuses, err := sink.Ship(ctx, outbox.KindTunnelConnection, items[:n])
		if errors.Is(err, outbox.ErrUnavailable) {
			if w.warned.CompareAndSwap(false, true) && w.Log != nil {
				w.Log.Infof("warning: tunnel activity is not stored: %v", err)
			}
			return nil
		}
		if err != nil {
			return err
		}
		w.warned.Store(false)
		for _, st := range statuses {
			if strings.HasPrefix(st.Outcome, "rejected") && w.Log != nil {
				w.Log.Errorf("tunnel activity: connection %q %s", st.Key, st.Outcome)
			}
		}
		items = items[n:]
	}
	return nil
}
