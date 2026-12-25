package outbox

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/pohcee/procy-server/share/logger"
)

// Status is what the database did with a shipped item.
type Status struct {
	// Key is the item's key.
	Key string
	// Outcome is "applied", "duplicate" or "rejected: <why>".
	Outcome string
}

// ErrUnavailable, wrapped in the error of a Sink's Ship, means that items of the kind can't be shipped for now
// (the database role may not execute the kind's ingest function): they stay in the outbox, the kind is set aside
// for UnavailableRetry without counting as a failure, and the other kinds are shipped as usual.
var ErrUnavailable = errors.New("outbox: kind can't be shipped for now")

// UnavailableRetry is how long a kind whose Ship returned ErrUnavailable is set aside.
const UnavailableRetry = time.Minute

// Sink delivers items to the database.
type Sink interface {
	// Ship delivers items, all of one kind (at most a Shipper's Batch). It returns the outcome per item (keys of
	// items not listed stay in the outbox), or an error when the batch didn't reach the database (all stay).
	Ship(ctx context.Context, kind Kind, items []Item) ([]Status, error)
}

// Shipper ships the outbox's items through a Sink: kind by kind in the order of Kinds, oldest first, in batches,
// whenever items are added and at least every Interval; after a failure it waits, doubling the wait up to
// MaxBackoff. A kind that fails doesn't hold up the others. Shipped items (applied and duplicates) are removed;
// rejected ones are logged and removed too, except job results, which go to the dead letters (never dropped).
type Shipper struct {
	Outbox *Outbox
	Sink   Sink
	// Batch is the most items per Ship (default 500).
	Batch int
	// MaxBatchBytes caps the payload bytes per Ship (default 4 MiB); a batch has at least one item.
	MaxBatchBytes int
	// Interval is the longest wait between rounds (default 5 s).
	Interval time.Duration
	// MinBackoff and MaxBackoff bound the wait after a failure (defaults 500 ms and 30 s).
	MinBackoff, MaxBackoff time.Duration
	Log                    *logger.Logger

	mu sync.Mutex
	// unavailable holds the kinds set aside (ErrUnavailable) and when to try them again
	unavailable map[Kind]time.Time
	// shipping is held by one ShipAll or Flush at a time, so that an item isn't shipped twice at once
	shipping     chan struct{}
	shippingOnce sync.Once
}

// lock takes shipping, or returns ctx's error once it is done first.
func (s *Shipper) lock(ctx context.Context) (func(), error) {
	s.shippingOnce.Do(func() { s.shipping = make(chan struct{}, 1) })
	select {
	case s.shipping <- struct{}{}:
		return func() { <-s.shipping }, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// Flush ships the pending items of kind now, waiting for a round of Run that is shipping. It returns when they are
// shipped, or with an error when they can't be (they stay, Run ships them later) or ctx is done first.
func (s *Shipper) Flush(ctx context.Context, kind Kind) error {
	s.defaults()
	unlock, err := s.lock(ctx)
	if err != nil {
		return err
	}
	defer unlock()
	if s.setAside(kind) {
		return fmt.Errorf("outbox: %s can't be shipped for now: %w", kind, ErrUnavailable)
	}
	_, err = s.shipKind(ctx, kind)
	return err
}

func (s *Shipper) defaults() {
	if s.Batch <= 0 {
		s.Batch = 500
	}
	if s.MaxBatchBytes <= 0 {
		s.MaxBatchBytes = 4 << 20
	}
	if s.Interval <= 0 {
		s.Interval = 5 * time.Second
	}
	if s.MinBackoff <= 0 {
		s.MinBackoff = 500 * time.Millisecond
	}
	if s.MaxBackoff <= 0 {
		s.MaxBackoff = 30 * time.Second
	}
}

// Run ships until ctx is done.
func (s *Shipper) Run(ctx context.Context) {
	s.defaults()
	backoff := time.Duration(0)
	for {
		wait := s.Interval
		if _, err := s.ShipAll(ctx); err != nil {
			if ctx.Err() != nil {
				return
			}
			if backoff == 0 {
				backoff = s.MinBackoff
			} else if backoff *= 2; backoff > s.MaxBackoff {
				backoff = s.MaxBackoff
			}
			wait = backoff
			if s.Log != nil {
				s.Log.Errorf("outbox: shipping failed, retrying in %s: %v", backoff, err)
			}
		} else {
			backoff = 0
		}
		t := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			t.Stop()
			return
		case <-t.C:
		case <-s.Outbox.Wake():
			t.Stop()
			if backoff > 0 { // don't hammer a database that just failed
				select {
				case <-ctx.Done():
					return
				case <-time.After(backoff):
				}
			}
		}
	}
}

// ShipAll ships every pending item once and returns how many it removed. A kind that fails is left for the next
// round; the other kinds are still shipped, and the first error is returned.
func (s *Shipper) ShipAll(ctx context.Context) (int, error) {
	s.defaults()
	unlock, err := s.lock(ctx)
	if err != nil {
		return 0, err
	}
	defer unlock()
	total := 0
	var firstErr error
	for _, kind := range Kinds {
		if s.setAside(kind) {
			continue
		}
		n, err := s.shipKind(ctx, kind)
		total += n
		if errors.Is(err, ErrUnavailable) {
			s.markUnavailable(kind, err)
			continue
		}
		s.markAvailable(kind)
		if err != nil && firstErr == nil {
			firstErr = err
		}
		if ctx.Err() != nil {
			break
		}
	}
	return total, firstErr
}

// setAside reports whether kind is set aside for now (ErrUnavailable).
func (s *Shipper) setAside(kind Kind) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	until, ok := s.unavailable[kind]
	return ok && time.Now().Before(until)
}

// markUnavailable sets kind aside for UnavailableRetry, with a warning the first time.
func (s *Shipper) markUnavailable(kind Kind, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.unavailable == nil {
		s.unavailable = map[Kind]time.Time{}
	}
	if _, was := s.unavailable[kind]; !was && s.Log != nil {
		s.Log.Infof("warning: outbox: %s items can't be shipped and stay in the outbox (trying again every %s): %v", kind, UnavailableRetry, err)
	}
	s.unavailable[kind] = time.Now().Add(UnavailableRetry)
}

// markAvailable ends kind's being set aside, after it was shipped again.
func (s *Shipper) markAvailable(kind Kind) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, was := s.unavailable[kind]; was {
		delete(s.unavailable, kind)
		if s.Log != nil {
			s.Log.Infof("outbox: %s items are shipped again", kind)
		}
	}
}

func (s *Shipper) shipKind(ctx context.Context, kind Kind) (int, error) {
	total := 0
	for {
		items, err := s.Outbox.Pending(ctx, kind, s.Batch)
		if err != nil {
			return total, err
		}
		if len(items) == 0 {
			return total, nil
		}
		full := len(items) == s.Batch
		size := 0
		for i, it := range items {
			size += len(it.Payload)
			if i > 0 && size > s.MaxBatchBytes {
				items, full = items[:i], true
				break
			}
		}
		statuses, err := s.Sink.Ship(ctx, kind, items)
		if err != nil {
			return total, err
		}
		outcomes := outcomesOf(items, statuses)
		var ids []int64
		for i, it := range items {
			outcome, ok := outcomes[i]
			if !ok {
				continue
			}
			if strings.HasPrefix(outcome, "rejected") {
				if s.Log != nil {
					s.Log.Errorf("outbox: %s %q of tenant %s %s", kind, it.Key, it.Tenant, outcome)
				}
				if kind == KindJobResult {
					if err := s.Outbox.DeadLetter(ctx, it, outcome); err != nil {
						return total, err
					}
					total++
					continue
				}
			}
			ids = append(ids, it.ID)
		}
		if err := s.Outbox.Remove(ctx, ids); err != nil {
			return total, err
		}
		total += len(ids)
		if len(outcomes) < len(items) || !full {
			return total, nil // the rest next round (an item the sink didn't answer for stays)
		}
	}
}

// outcomesOf matches statuses to items: by position when the sink answered for every item in order (keys may
// repeat across tenants), by key otherwise.
func outcomesOf(items []Item, statuses []Status) map[int]string {
	out := map[int]string{}
	if len(statuses) == len(items) {
		inOrder := true
		for i := range items {
			if statuses[i].Key != items[i].Key {
				inOrder = false
				break
			}
		}
		if inOrder {
			for i, st := range statuses {
				out[i] = st.Outcome
			}
			return out
		}
	}
	byKey := map[string]string{}
	for _, st := range statuses {
		byKey[st.Key] = st.Outcome
	}
	for i, it := range items {
		if o, ok := byKey[it.Key]; ok {
			out[i] = o
		}
	}
	return out
}
