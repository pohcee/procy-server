package cloudstorage

import (
	"context"
	"math"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/pohcee/procy-server/server/metering"
	"github.com/pohcee/procy-server/share/logger"
	"github.com/pohcee/procy-server/share/storage"
	"github.com/pohcee/procy-server/share/tenant"
)

// Bounds of what a device's report may make the server keep.
const (
	maxReportItems = 1000
	maxErrors      = 20
	maxMessage     = 500
	maxPath        = 1024
	maxVersion     = 64
)

// truncate cuts s to at most n bytes, on a rune boundary.
func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n]
}

func trimErrors(errs []storage.PathError) []storage.PathError {
	if len(errs) > maxErrors {
		errs = errs[:maxErrors]
	}
	out := make([]storage.PathError, 0, len(errs))
	for _, e := range errs {
		out = append(out, storage.PathError{Path: truncate(e.Path, maxPath), Message: truncate(e.Message, maxMessage)})
	}
	return out
}

// Statuses returns the statuses of a device's report, bounded: at most maxReportItems items, 20 errors each, messages
// and paths cut; and the device's own row (KindDevice) with its features and procy version.
func Statuses(clientID string, r storage.Report) []Status {
	out := make([]Status, 0, len(r.Copies)+len(r.Drives)+1)
	for _, c := range r.Copies {
		if len(out) >= maxReportItems || c.ID == "" {
			continue
		}
		c.State = truncate(c.State, 32)
		c.HeldReason = truncate(c.HeldReason, 32)
		c.Message = truncate(c.Message, maxMessage)
		c.Errors = trimErrors(c.Errors)
		out = append(out, Status{Kind: KindCopy, ID: c.ID, Info: mustJSON(c)})
	}
	for _, d := range r.Drives {
		if len(out) >= maxReportItems || d.ID == "" {
			continue
		}
		d.State = truncate(d.State, 32)
		d.Message = truncate(d.Message, maxMessage)
		d.Errors = trimErrors(d.Errors)
		out = append(out, Status{Kind: KindDrive, ID: d.ID, Info: mustJSON(d)})
	}
	info := DeviceInfo{Features: []string{}, Procy: truncate(r.Procy, maxVersion)}
	for _, f := range r.Features {
		if (f == FeatureCopy || f == FeatureDrive) && !contains(info.Features, f) {
			info.Features = append(info.Features, f)
		}
	}
	return append(out, Status{Kind: KindDevice, ID: clientID, Info: mustJSON(info)})
}

// Features a device may report.
const (
	FeatureCopy  = "copy"
	FeatureDrive = "drive"
)

func contains(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

// SaveReport stores a device's report in rs and counts the bytes it moved since the last report in meter
// (storage_up_bytes, storage_down_bytes): the increase of each item's totals, or the whole total when it went down
// (the device's client started again). It returns those increases per item (StatusKey) of the organization.
func SaveReport(ctx context.Context, rs ReportStore, meter *metering.Meter, log *logger.Logger, clientID string, r storage.Report) map[string]Totals {
	items := Statuses(clientID, r)
	prev, err := rs.SaveReport(ctx, clientID, items)
	if err != nil {
		log.Errorf("device %s: storing its cloud storage status: %v", clientID, err)
		return nil
	}
	var up, down int64
	inc := map[string]Totals{}
	for _, it := range items {
		if it.Kind == KindDevice {
			continue
		}
		k := StatusKey(it.Kind, it.ID)
		before, known := prev[k]
		if !known {
			continue // not an item of the organization: skipped by the store
		}
		now := TotalsOf(it.Kind, it.Info)
		i := Totals{Up: min(increase(before.Up, now.Up), MaxReportIncrease), Down: min(increase(before.Down, now.Down), MaxReportIncrease)}
		inc[k] = i
		up = saturatingAdd(up, i.Up)
		down = saturatingAdd(down, i.Down)
	}
	up, down = min(up, MaxReportIncrease), min(down, MaxReportIncrease)
	meter.AddCtx(ctx, clientID, metering.StorageUpBytes, up)
	meter.AddCtx(ctx, clientID, metering.StorageDownBytes, down)
	return inc
}

// MaxReportIncrease is the most one report of a device counts each way: what no device moves between two reports
// (30 to 60 s apart), and below the usage ingest's ceiling of a delta (10 TiB), which refuses an organization's whole
// batch beyond it. A larger increase is a device's error, not usage.
const MaxReportIncrease int64 = 1 << 40 // 1 TiB

func saturatingAdd(a, b int64) int64 {
	if b > 0 && a > math.MaxInt64-b {
		return math.MaxInt64
	}
	return a + b
}

func increase(before, now int64) int64 {
	switch {
	case now < 0:
		return 0
	case now >= before:
		return now - before
	default:
		return now // the client started again: its totals start from 0
	}
}

// Relay is the DeviceEvents of a device process (Postgres, no vault): it stores reports through the device functions
// and asks an api process for each push (storage_pushes), which takes it from the change feed.
type Relay struct {
	Reports  ReportStore
	Requests PushRequests
	Meter    *metering.Meter
	Log      *logger.Logger
	// Life is the server's context: requests are written in the background.
	Life context.Context //nolint:containedctx // the server's

	mu     sync.Mutex
	asked  map[clientKey]time.Time // when each device was last asked for, while it is within secretsEvery
	pruned time.Time               // when asked was last swept of entries past secretsEvery
}

var _ DeviceEvents = (*Relay)(nil)

func (r *Relay) Connected(ctx context.Context, clientID string) {
	r.request(ctx, clientID, "connect", false)
}

// Report stores the report. What devices upload into shared storage in Procy storage counts toward its limit at the
// next measurement only: a device process can't reach Procy storage's state.
func (r *Relay) Report(ctx context.Context, clientID string, rep storage.Report) {
	SaveReport(ctx, r.Reports, r.Meter, r.Log, clientID, rep)
}

func (r *Relay) NeedSecrets(ctx context.Context, clientID string, n storage.NeedSecrets) {
	reason := truncate(n.Reason, 32)
	if reason == "" {
		reason = "secrets"
	}
	r.request(ctx, clientID, reason, true)
}

// request writes a push request in the background; limited asks at most once every secretsEvery per device.
func (r *Relay) request(ctx context.Context, clientID, reason string, limited bool) {
	tid, err := tenant.FromContext(ctx)
	if err != nil {
		return
	}
	if limited {
		k := clientKey{tid, clientID}
		now := time.Now()
		r.mu.Lock()
		if r.asked == nil {
			r.asked = map[clientKey]time.Time{}
		}
		if now.Sub(r.pruned) >= secretsEvery { // an entry past secretsEvery is the same as none: forget it
			for key, at := range r.asked {
				if now.Sub(at) >= secretsEvery {
					delete(r.asked, key)
				}
			}
			r.pruned = now
		}
		last := r.asked[k]
		if now.Sub(last) < secretsEvery {
			r.mu.Unlock()
			return
		}
		r.asked[k] = now
		r.mu.Unlock()
	}
	life := r.Life
	if life == nil {
		life = context.Background()
	}
	go func() {
		wctx, cancel := context.WithTimeout(tenant.WithID(life, tid), 30*time.Second)
		defer cancel()
		if err := r.Requests.RequestPush(wctx, clientID, reason); err != nil {
			r.Log.Errorf("device %s of %s: asking for its cloud storage settings: %v", clientID, tid, err)
		}
	}()
}
