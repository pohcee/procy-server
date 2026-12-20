package device

import (
	"context"
	"errors"
	"strings"
	"sync/atomic"

	"github.com/jmoiron/sqlx"

	"github.com/pohcee/procy-server/server/portuse"
	"github.com/pohcee/procy-server/server/storage/outbox"
	"github.com/pohcee/procy-server/share/logger"
)

// PortUse is the portuse.Writer of a device process: each item goes into the outbox (kind "port_use", dropped
// right after tunnel connections when a tenant is full), whose Shipper calls ingest_port_use.
type PortUse struct {
	Outbox *outbox.Outbox
}

var _ portuse.Writer = PortUse{}

func portUseItems(items []portuse.Item) ([]outbox.Item, error) {
	out := make([]outbox.Item, 0, len(items))
	for _, it := range items {
		p, err := it.Payload()
		if err != nil {
			return nil, err
		}
		out = append(out, outbox.Item{Kind: outbox.KindPortUse, Tenant: it.Tenant, Key: it.Key, Payload: p})
	}
	return out, nil
}

// Write adds items to the outbox in one transaction.
func (w PortUse) Write(ctx context.Context, items []portuse.Item) error {
	obItems, err := portUseItems(items)
	if err != nil {
		return err
	}
	return w.Outbox.AddAll(ctx, obItems)
}

// PortUseIngest is the portuse.Writer of a node connected as the application role (storage role "all"): it calls
// ingest_port_use directly. Rejected items are logged and dropped; while the role may not execute the function,
// writes are dropped with one warning.
type PortUseIngest struct {
	DB  *sqlx.DB
	Log *logger.Logger

	warned atomic.Bool
}

var _ portuse.Writer = (*PortUseIngest)(nil)

// Write ships items; an error means the database didn't answer, and the Counter writes them again.
func (w *PortUseIngest) Write(ctx context.Context, items []portuse.Item) error {
	obItems, err := portUseItems(items)
	if err != nil {
		return err
	}
	sink := Sink{DB: w.DB}
	for len(obItems) > 0 {
		n := min(len(obItems), tunnelIngestBatch)
		statuses, err := sink.Ship(ctx, outbox.KindPortUse, obItems[:n])
		if errors.Is(err, outbox.ErrUnavailable) {
			if w.warned.CompareAndSwap(false, true) && w.Log != nil {
				w.Log.Infof("warning: port use is not stored: %v", err)
			}
			return nil
		}
		if err != nil {
			return err
		}
		w.warned.Store(false)
		for _, st := range statuses {
			if strings.HasPrefix(st.Outcome, "rejected") && w.Log != nil {
				w.Log.Errorf("port use: item %q %s", st.Key, st.Outcome)
			}
		}
		obItems = obItems[n:]
	}
	return nil
}
