package procystorage

import (
	"context"
	"crypto/sha256"
	"encoding/csv"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/pohcee/procy-server/server/metering"
	"github.com/pohcee/procy-server/share/tenant"
)

// LogRetention is how long the names of counted usage logs are kept (the logs bucket keeps them 30 days).
const LogRetention = 40 * 24 * time.Hour

// maxLogBytes bounds one usage log read (Google writes one an hour); a larger one is not counted, and is tried
// again (and logged) at each run.
const maxLogBytes = 512 << 20

// ingestWindow is how old an hour metering still takes (ingest_usage: 7 days), with a margin.
const ingestWindow = 7*24*time.Hour - time.Hour

// IngestLogs counts the usage logs not counted yet: per organization and hour, the bytes Google sent out of its
// folder and the requests to it. Each log is counted once: its records have keys of the log's name (metering
// ingests a key once), and it is remembered after its records are stored.
func (s *Service) IngestLogs(ctx context.Context) error {
	if s.o.Logs == nil {
		return nil
	}
	names, err := s.o.Logs.List(ctx)
	if err != nil {
		return fmt.Errorf("listing the usage logs: %w", err)
	}
	sort.Strings(names)
	var errs []error
	for _, name := range names {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		done, err := s.o.Store.LogDone(ctx, name)
		if err != nil {
			return err
		}
		if done {
			continue
		}
		if err := s.ingest(ctx, name); err != nil {
			errs = append(errs, fmt.Errorf("usage log %s: %w", name, err))
			continue
		}
		if err := s.o.Store.MarkLog(ctx, name, s.o.Now()); err != nil {
			errs = append(errs, err)
		}
	}
	if err := s.o.Store.PruneLogs(ctx, s.o.Now().Add(-LogRetention)); err != nil {
		errs = append(errs, err)
	}
	return errors.Join(errs...)
}

func (s *Service) ingest(ctx context.Context, name string) error {
	r, err := s.o.Logs.Open(ctx, name)
	if err != nil {
		return err
	}
	defer r.Close()
	lr := &io.LimitedReader{R: r, N: maxLogBytes + 1}
	use, err := ParseUsageLog(lr, s.o.Config)
	if err != nil {
		return err
	}
	if lr.N <= 0 {
		return fmt.Errorf("larger than %d bytes: not counted", maxLogBytes)
	}
	// ingest_usage takes hours of the last 7 days only, and refuses a record with an older one whole
	oldest := s.o.Now().Add(-ingestWindow)
	dropped := 0
	sum := sha256.Sum256([]byte(name))
	key := "procy-storage-log:" + hex.EncodeToString(sum[:12]) + ":"
	var recs []metering.Record
	for _, tid := range sortedTenants(use) {
		rec := metering.Record{Tenant: tid, Key: key + string(tid)}
		for _, u := range use[tid] {
			if u.Hour.Before(oldest) {
				dropped++
				continue
			}
			if u.Bytes > 0 {
				rec.Deltas = append(rec.Deltas, metering.Delta{Hour: u.Hour, Metric: metering.SharedStorageDownloadBytes, Value: u.Bytes})
			}
			rec.Deltas = append(rec.Deltas, metering.Delta{Hour: u.Hour, Metric: metering.SharedStorageRequests, Value: u.Requests})
		}
		if len(rec.Deltas) > 0 {
			recs = append(recs, rec)
		}
	}
	if dropped > 0 {
		s.o.Log.Errorf("procy storage: usage log %s: %d hours of organizations older than metering takes, not counted", name, dropped)
	}
	return s.writeUsage(ctx, recs)
}

func sortedTenants(m map[tenant.ID][]HourUsage) []tenant.ID {
	out := make([]tenant.ID, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}

// HourUsage is an organization's use of Procy storage in an hour (UTC): bytes sent out and requests.
type HourUsage struct {
	Hour     time.Time
	Bytes    int64
	Requests int64
}

// ParseUsageLog reads a usage log of the bucket (Google's CSV with a header: time_micros, cs_bucket, cs_object,
// cs_uri, sc_status, sc_bytes, cs_user_agent, ...) and returns, per organization, its downloads (sc_bytes of every
// answer) and requests per hour, in hour order. Requests of the server itself (Config.UserAgent, with its key) and
// refused ones (an answer other than 2xx or 3xx) are left out. A request is the organization's when its object, or
// the prefix it lists, is in the organization's folder; requests of other buckets and outside the folders are left
// out.
func ParseUsageLog(r io.Reader, cfg Config) (map[tenant.ID][]HourUsage, error) {
	cr := csv.NewReader(r)
	cr.FieldsPerRecord = -1
	cr.ReuseRecord = true
	head, err := cr.Read()
	if err == io.EOF {
		return map[tenant.ID][]HourUsage{}, nil
	}
	if err != nil {
		return nil, err
	}
	col := map[string]int{}
	for i, h := range head {
		col[strings.TrimSpace(h)] = i
	}
	for _, need := range []string{"time_micros", "cs_bucket", "cs_object", "cs_uri", "sc_status", "sc_bytes", "cs_user_agent"} {
		if _, ok := col[need]; !ok {
			return nil, fmt.Errorf("not a usage log: no column %s", need)
		}
	}
	field := func(rec []string, name string) string {
		if i := col[name]; i < len(rec) {
			return rec[i]
		}
		return ""
	}
	type key struct {
		tid  tenant.ID
		hour int64
	}
	acc := map[key]*HourUsage{}
	for {
		rec, err := cr.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		if field(rec, "cs_bucket") != cfg.Bucket || cfg.own(field(rec, "cs_user_agent")) {
			continue // another bucket, or the server's own measuring and deleting
		}
		// a refused request (403, 404, ...) counts for nobody: anyone may ask for objects of another's folder
		if status, err := strconv.Atoi(field(rec, "sc_status")); err != nil || status < 200 || status >= 400 {
			continue
		}
		tid := orgOf(cfg, field(rec, "cs_object"), field(rec, "cs_uri"))
		if tid == "" {
			continue
		}
		micros, err := strconv.ParseInt(field(rec, "time_micros"), 10, 64)
		if err != nil {
			continue
		}
		hour := time.UnixMicro(micros).UTC().Truncate(time.Hour)
		k := key{tid, hour.Unix()}
		u := acc[k]
		if u == nil {
			u = &HourUsage{Hour: hour}
			acc[k] = u
		}
		u.Requests++
		if n, err := strconv.ParseInt(field(rec, "sc_bytes"), 10, 64); err == nil && n > 0 {
			u.Bytes += n
		}
	}
	out := map[tenant.ID][]HourUsage{}
	for k, u := range acc {
		out[k.tid] = append(out[k.tid], *u)
	}
	for _, list := range out {
		sort.Slice(list, func(i, j int) bool { return list[i].Hour.Before(list[j].Hour) })
	}
	return out, nil
}

// orgOf returns the organization whose folder object is in, or, for a request without an object (a listing), the
// folder its prefix parameter is in; "" for none.
func orgOf(cfg Config, object, uri string) tenant.ID {
	name := object
	if strings.Contains(name, "%") { // in case the log has it escaped as in the URI
		if u, err := url.PathUnescape(name); err == nil {
			name = u
		}
	}
	if name == "" {
		u, err := url.Parse(uri)
		if err != nil {
			return ""
		}
		name = u.Query().Get("prefix")
	}
	rest, ok := strings.CutPrefix(name, cfg.Prefix)
	if !ok {
		return ""
	}
	id, _, found := strings.Cut(rest, "/")
	if !found || id == "" {
		return ""
	}
	tid := tenant.ID(id)
	if cfg.OrgPrefix(tid) == "" {
		return ""
	}
	return tid
}
