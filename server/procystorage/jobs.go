package procystorage

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/pohcee/procy-server/server/metering"
	"github.com/pohcee/procy-server/share/tenant"
)

// JobInterval is how often the jobs run: measuring, counting the usage logs and deleting what is due.
var JobInterval = time.Hour

// JobLease names the cluster lease of the jobs.
const JobLease = "procy-storage"

// Run runs the jobs every JobInterval, on the node that holds the lease, until ctx is done.
func (s *Service) Run(ctx context.Context) {
	tick := time.NewTicker(JobInterval)
	defer tick.Stop()
	for {
		if err := s.RunOnce(ctx); err != nil && ctx.Err() == nil {
			s.o.Log.Errorf("procy storage: %v", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

// RunOnce runs the jobs once if this node holds the lease (or there is none).
func (s *Service) RunOnce(ctx context.Context) error {
	if s.o.Lease != nil {
		held, err := s.o.Lease(ctx, JobLease, JobInterval+JobInterval/2)
		if err != nil {
			return fmt.Errorf("lease: %w", err)
		}
		if !held {
			return nil
		}
	}
	return errors.Join(s.Measure(ctx), s.IngestLogs(ctx), s.DeleteDue(ctx))
}

// orgs returns the organizations to measure: those with a folder in the bucket and those the store knows of that
// still have something (a measurement, or bytes reported).
func (s *Service) orgs(ctx context.Context) ([]tenant.ID, []State, error) {
	known, err := s.o.Store.List(ctx)
	if err != nil {
		return nil, nil, err
	}
	seen := map[tenant.ID]bool{}
	var out []tenant.ID
	for _, st := range known {
		if st.MeasuredBytes > 0 || st.ReportedBytes > 0 || st.Full {
			seen[st.Org] = true
			out = append(out, st.Org)
		}
	}
	folders, err := s.o.Bucket.Folders(ctx, s.o.Config.Prefix)
	if err != nil {
		return nil, nil, err
	}
	for _, f := range folders {
		id := tenant.ID(strings.TrimSuffix(strings.TrimPrefix(f, s.o.Config.Prefix), "/"))
		if s.o.Config.OrgPrefix(id) == f && !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out, known, nil
}

// Measure sums each organization's folder, records it (the estimate starts again from it), sets the full flags,
// mails the administrators of organizations that crossed 80% or 100%, and meters what is stored.
func (s *Service) Measure(ctx context.Context) error {
	ids, _, err := s.orgs(ctx)
	if err != nil {
		return fmt.Errorf("listing the organizations: %w", err)
	}
	var errs []error
	var recs []metering.Record
	for _, tid := range ids {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		bytes, _, err := s.o.Bucket.Size(ctx, s.o.Config.OrgPrefix(tid))
		if err != nil {
			errs = append(errs, fmt.Errorf("measuring %s: %w", tid, err))
			continue
		}
		at := s.o.Now().UTC()
		st, err := s.o.Store.Measured(ctx, tid, bytes, at)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		if st.DeleteReason == ReasonOrganizationDeleted {
			continue // its folder waits for deletion: no limit, no emails, no metering
		}
		if gone, ok := s.o.Store.(Gone); ok && bytes > 0 {
			deleted, err := gone.Gone(ctx, tid)
			if err != nil {
				errs = append(errs, err)
				continue
			}
			if deleted { // the hook missed it: files written afterwards, or deleted by a node without it
				if err := s.ScheduleDeletion(ctx, tid, ReasonOrganizationDeleted); err != nil {
					errs = append(errs, fmt.Errorf("%s: %w", tid, err))
				}
				continue
			}
		}
		if err := s.evaluate(ctx, st); err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", tid, err))
		}
		if err := s.reconcile(ctx, st, bytes); err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", tid, err))
		}
		{
			day := time.Date(at.Year(), at.Month(), at.Day(), 0, 0, 0, 0, time.UTC)
			recs = append(recs, metering.Record{Tenant: tid, Key: fmt.Sprintf("procy-storage-bytes:%s:%d", tid, at.UnixNano()),
				Deltas: []metering.Delta{{Hour: day, Metric: metering.SharedStorageBytes, Value: bytes}}})
		}
	}
	if err := s.writeUsage(ctx, recs); err != nil {
		errs = append(errs, err)
	}
	return errors.Join(errs...)
}

func (s *Service) writeUsage(ctx context.Context, recs []metering.Record) error {
	if s.o.Usage == nil || len(recs) == 0 {
		return nil
	}
	if err := s.o.Usage.WriteUsage(ctx, recs); err != nil {
		return fmt.Errorf("metering: %w", err)
	}
	return nil
}

// reconcile makes st's deletion follow whether the organization uses Procy storage, as a backstop of the requests
// that change it (a schedule or a cancel that failed, or was lost with a node): one of a folder in use is canceled,
// and a folder with files that nobody uses is scheduled.
func (s *Service) reconcile(ctx context.Context, st State, bytes int64) error {
	if st.DeleteAfter != nil {
		_, err := s.keepInUse(ctx, st)
		return err
	}
	if bytes <= 0 {
		return nil
	}
	uses, known, err := s.inUse(ctx, st.Org)
	if err != nil || !known || uses {
		return err
	}
	reason := ReasonTurnedOff
	if on, err := s.Enabled(ctx, st.Org); err != nil {
		return err
	} else if !on {
		reason = ReasonFeatureOff
	}
	s.o.Log.Infof("procy storage: %s doesn't use Procy storage and its folder isn't to be deleted: scheduled (%s)", st.Org, reason)
	return s.ScheduleDeletion(ctx, st.Org, reason)
}

// due reads org's state again and reports whether its folder is still to be deleted now: scheduled for now or
// before, and, unless the organization was deleted, not in use (then the deletion is canceled).
func (s *Service) due(ctx context.Context, org tenant.ID) (State, bool, error) {
	st, err := s.o.Store.Get(ctx, org)
	if err != nil {
		return st, false, err
	}
	if st.DeleteAfter == nil || st.DeleteAfter.After(s.o.Now()) {
		return st, false, nil
	}
	kept, err := s.keepInUse(ctx, st)
	if err != nil || kept {
		return st, false, err
	}
	return st, true, nil
}

// DeleteDue deletes the folders whose time has come, and records it in the audit log. Just before, and every so
// many files while deleting, it checks that the deletion is still due: a canceled one, or one of an organization
// that uses Procy storage again (whose cancel failed or was lost), stops.
func (s *Service) DeleteDue(ctx context.Context) error {
	due, err := s.o.Store.Due(ctx, s.o.Now())
	if err != nil {
		return err
	}
	var errs []error
	for _, st := range due {
		prefix := s.o.Config.OrgPrefix(st.Org)
		if prefix == "" {
			continue
		}
		org := st.Org
		st, still, err := s.due(ctx, org)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		if !still {
			continue
		}
		n, err := s.o.Bucket.DeleteAll(ctx, prefix, func(ctx context.Context) (bool, error) {
			_, still, err := s.due(ctx, org)
			return still, err
		})
		if errors.Is(err, ErrDeleteStopped) {
			s.o.Log.Infof("procy storage: stopped deleting the folder of %s after %d files: no longer due", org, n)
			continue
		}
		if err != nil {
			errs = append(errs, fmt.Errorf("deleting the folder of %s (%d files deleted so far): %w", org, n, err))
			continue
		}
		recorded, err := s.o.Store.Deleted(ctx, org, s.o.Now())
		if err != nil {
			errs = append(errs, err)
			continue
		}
		details := map[string]any{"files": n, "reason": st.DeleteReason}
		if !recorded {
			// canceled or put off after the last check: its last files went all the same
			details["canceled_meanwhile"] = true
			s.o.Log.Errorf("procy storage: the deletion of the folder of %s was canceled or put off while its last "+
				"%d files were being deleted", org, n)
		} else {
			s.o.Log.Infof("procy storage: deleted the folder of %s (%d files; %s)", org, n, st.DeleteReason)
		}
		s.audit(ctx, st, ActionDelete, details)
		if !recorded {
			continue
		}
		if st.Full {
			s.fireFull(ctx, org, false)
		}
	}
	return errors.Join(errs...)
}
