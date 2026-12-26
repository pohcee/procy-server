package procystorage

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/pohcee/procy-server/server/metering"
	"github.com/pohcee/procy-server/share/i18n"
	"github.com/pohcee/procy-server/share/logger"
	"github.com/pohcee/procy-server/share/tenant"
)

// DeleteAfter is how long after an organization was deleted or stopped using Procy storage its folder is deleted.
const DeleteAfter = 30 * 24 * time.Hour

// Features says whether the operator turned Procy storage on for an organization (the operator-enabled feature
// procy_storage), and the size limit the operator set for it (nil: the default).
type Features interface {
	ProcyStorage(ctx context.Context, tid tenant.ID) (enabled bool, limit *int64, err error)
}

// Mailer mails an organization's administrators, each in their language.
type Mailer interface {
	MailAdmins(ctx context.Context, tid tenant.ID, mail func(l i18n.Lang) (subject, body string)) error
}

// Auditor records what happened to an organization's Procy storage in its audit log; gone: the organization was
// deleted, so the entry goes to the operators' log.
type Auditor interface {
	Audit(ctx context.Context, tid tenant.ID, gone bool, action string, details map[string]any)
}

// Audit actions (application AuditApplication).
const (
	AuditApplication     = "storage.procy"
	ActionDeleteSchedule = "delete.schedule"
	ActionDeleteCancel   = "delete.cancel"
	ActionDelete         = "delete"
	ActionFull           = "full"
	ActionNotFull        = "not_full"
)

// LeaseFunc takes or renews a cluster-wide lease for ttl (one node runs the jobs at a time).
type LeaseFunc func(ctx context.Context, name string, ttl time.Duration) (bool, error)

// Options make a Service.
type Options struct {
	Config Config
	Store  Store
	// Source is the server's access to the bucket; Bucket what the jobs do in it; Logs its usage logs (nil: no
	// downloads and requests are counted).
	Source Source
	Bucket Bucket
	Logs   Logs
	// Features: nil means Procy storage is on for every organization with the default limit (a server without
	// operator-enabled features, e.g. standalone).
	Features Features
	Mailer   Mailer
	Audit    Auditor
	// Usage stores the metering records; nil: metering off.
	Usage metering.Writer
	// Lease: nil means this node runs the jobs.
	Lease LeaseFunc
	// SharedOn reports whether the organization's shared storage is on with its place in Procy storage (copies and
	// cloud drives into shared storage are served only then). With the operator's switch, it tells whether the
	// organization uses Procy storage: a deletion of its folder is then canceled (when the operator turns the feature
	// on again, by the hourly measuring, and just before the folder would be deleted), and one is scheduled by the
	// measuring when the organization doesn't. nil: unknown; deletions follow the switches only.
	SharedOn func(ctx context.Context, tid tenant.ID) (bool, error)
	// Link is the address of the organization's shared storage settings for emails; "" for none.
	Link func(ctx context.Context) string
	Log  *logger.Logger
	Now  func() time.Time
}

// Service is Procy storage of this server.
type Service struct {
	o Options

	mu     sync.Mutex
	onFull []func(ctx context.Context, tid tenant.ID, full bool)
}

// NewService returns the Service of o.
func NewService(o Options) (*Service, error) {
	if o.Store == nil || o.Source == nil || o.Bucket == nil {
		return nil, errors.New("procy storage: a store, a source and a bucket are needed")
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.Log == nil {
		o.Log = logger.NewLogger("procy-storage", logger.LogOutput{}, logger.LogLevelError)
	}
	return &Service{o: o}, nil
}

// Source is the server's access to the bucket, for the tokens of shared storage.
func (s *Service) Source() Source { return s.o.Source }

// Config is the configuration.
func (s *Service) Config() Config { return s.o.Config }

// OnFull adds f to what is called when an organization becomes full or not full any more: tokens handed out from
// then on drop (or get back) write access, and devices with copies into shared storage are sent their settings again.
func (s *Service) OnFull(f func(ctx context.Context, tid tenant.ID, full bool)) {
	s.mu.Lock()
	s.onFull = append(s.onFull, f)
	s.mu.Unlock()
}

func (s *Service) fireFull(ctx context.Context, tid tenant.ID, full bool) {
	s.mu.Lock()
	fs := append([]func(context.Context, tenant.ID, bool){}, s.onFull...)
	s.mu.Unlock()
	for _, f := range fs {
		f(ctx, tid, full)
	}
}

// Enabled reports whether tid may use Procy storage (the operator turned it on, or there are no operator-enabled
// features).
func (s *Service) Enabled(ctx context.Context, tid tenant.ID) (bool, error) {
	if s.o.Features == nil {
		return true, nil
	}
	on, _, err := s.o.Features.ProcyStorage(ctx, tid)
	return on, err
}

// Limit is tid's size limit in bytes: what the operator set, else the default.
func (s *Service) Limit(ctx context.Context, tid tenant.ID) (int64, error) {
	if s.o.Features != nil {
		_, limit, err := s.o.Features.ProcyStorage(ctx, tid)
		if err != nil {
			return 0, err
		}
		if limit != nil && *limit > 0 {
			return *limit, nil
		}
	}
	return s.o.Config.DefaultLimit, nil
}

// Status is what GET /shared-storage shows of an organization's Procy storage.
type Status struct {
	// Bytes is the estimate: last measured plus reported since.
	Bytes      int64      `json:"bytes"`
	LimitBytes int64      `json:"limit_bytes"`
	MeasuredAt *time.Time `json:"measured_at"`
	Full       bool       `json:"full"`
	// DeleteAfter is when the organization's folder is deleted (it stopped using Procy storage); nil: it is not.
	DeleteAfter *time.Time `json:"delete_after"`
}

// Status returns tid's Procy storage status.
func (s *Service) Status(ctx context.Context, tid tenant.ID) (Status, error) {
	st, err := s.o.Store.Get(ctx, tid)
	if err != nil {
		return Status{}, err
	}
	limit, err := s.Limit(ctx, tid)
	if err != nil {
		return Status{}, err
	}
	return Status{Bytes: st.Bytes(), LimitBytes: limit, MeasuredAt: st.MeasuredAt, Full: st.Full, DeleteAfter: st.DeleteAfter}, nil
}

// Full reports whether tid is over its limit: tokens get no write access.
func (s *Service) Full(ctx context.Context, tid tenant.ID) (bool, error) {
	st, err := s.o.Store.Get(ctx, tid)
	return st.Full, err
}

// AddWritten counts n bytes a Procy client or a device reported writing into tid's folder since they last reported
// (an increase: callers that get totals, as session heartbeats send, pass the increase over the previous report),
// so that the organization is found full within minutes rather than at the next measurement.
func (s *Service) AddWritten(ctx context.Context, tid tenant.ID, n int64) error {
	if n <= 0 || s.o.Config.OrgPrefix(tid) == "" {
		return nil
	}
	st, err := s.o.Store.AddReported(ctx, tid, n)
	if err != nil {
		return err
	}
	return s.evaluate(ctx, st)
}

// level is the warning level of bytes under limit.
func level(bytes, limit int64) int {
	switch {
	case limit <= 0:
		return WarnedNone
	case bytes >= limit:
		return Warned100
	case bytes >= limit-limit/5:
		return Warned80
	}
	return WarnedNone
}

// belowRearm reports whether bytes are far enough under the level warned to leave it: under 90% of the limit to
// stop being full, under 70% to be mailed at 80% again. Reported bytes only add up (overwrites and deletions are
// not subtracted), so an organization near its limit would otherwise be found full by its reports and not full by
// the next measurement, every hour.
func belowRearm(bytes, limit int64, warned int) bool {
	switch warned {
	case Warned100:
		return bytes < limit-limit/10
	case Warned80:
		return bytes < limit-3*(limit/10)
	}
	return true
}

// evaluate sets st's full flag and warning level from its bytes and limit, mails the administrators when a level is
// crossed upward (once per crossing; not while the folder is to be deleted), and tells the OnFull subscribers.
func (s *Service) evaluate(ctx context.Context, st State) error {
	limit, err := s.Limit(ctx, st.Org)
	if err != nil {
		return err
	}
	lv := level(st.Bytes(), limit)
	if lv < st.Warned && !belowRearm(st.Bytes(), limit, st.Warned) {
		lv = st.Warned // not far enough under the level yet: no flapping between reports and measurements
	}
	full := lv == Warned100
	if lv == st.Warned && full == st.Full {
		return nil
	}
	changed, err := s.o.Store.SetFull(ctx, st.Org, full, lv, st.Warned)
	if err != nil || !changed {
		return err // another node did it
	}
	if lv > st.Warned && st.DeleteAfter == nil {
		s.mailLevel(ctx, st.Org, lv, st.Bytes(), limit)
	}
	if full != st.Full {
		action := ActionNotFull
		if full {
			action = ActionFull
		}
		s.audit(ctx, st, action, map[string]any{"bytes": st.Bytes(), "limit_bytes": limit})
		s.fireFull(ctx, st.Org, full)
	}
	return nil
}

func (s *Service) audit(ctx context.Context, st State, action string, details map[string]any) {
	if s.o.Audit != nil {
		s.o.Audit.Audit(ctx, st.Org, st.DeleteReason == ReasonOrganizationDeleted, action, details)
	}
}

// ScheduleDeletion has tid's folder deleted DeleteAfter from now, for reason (Reason*), even when it is empty (a
// token handed out before may still write into it; the deletion of an empty folder is recorded all the same). An
// earlier date already set stays; an organization's deletion is never replaced by another reason.
func (s *Service) ScheduleDeletion(ctx context.Context, tid tenant.ID, reason string) error {
	if s.o.Config.OrgPrefix(tid) == "" {
		return fmt.Errorf("procy storage: %q is no organization", tid)
	}
	st, err := s.o.Store.Get(ctx, tid)
	if err != nil {
		return err
	}
	after := s.o.Now().UTC().Add(DeleteAfter)
	if st.DeleteAfter != nil && st.DeleteAfter.Before(after) {
		after = *st.DeleteAfter
	}
	if st.DeleteReason != "" && reason != ReasonOrganizationDeleted {
		reason = st.DeleteReason
	}
	if st.DeleteAfter != nil && after.Equal(*st.DeleteAfter) && reason == st.DeleteReason {
		return nil
	}
	st, err = s.o.Store.ScheduleDeletion(ctx, tid, after, reason)
	if err != nil {
		return err
	}
	s.audit(ctx, st, ActionDeleteSchedule, map[string]any{"delete_after": *st.DeleteAfter, "reason": st.DeleteReason})
	return nil
}

// inUse reports whether tid uses Procy storage now: the operator's switch is on, and its shared storage is on in
// Procy storage. known is false without Options.SharedOn.
func (s *Service) inUse(ctx context.Context, tid tenant.ID) (inUse, known bool, err error) {
	if s.o.SharedOn == nil {
		return false, false, nil
	}
	on, err := s.Enabled(ctx, tid)
	if err != nil || !on {
		return false, err == nil, err
	}
	shared, err := s.o.SharedOn(ctx, tid)
	if err != nil {
		return false, false, err
	}
	return shared, true, nil
}

// keepInUse cancels st's deletion (unless the organization was deleted) when the organization uses Procy storage,
// and reports whether it does. An error leaves the deletion as it is.
func (s *Service) keepInUse(ctx context.Context, st State) (bool, error) {
	if st.DeleteAfter == nil || st.DeleteReason == ReasonOrganizationDeleted {
		return false, nil
	}
	uses, known, err := s.inUse(ctx, st.Org)
	if err != nil {
		return false, fmt.Errorf("telling whether %s uses Procy storage: %w", st.Org, err)
	}
	if !known || !uses {
		return false, nil
	}
	s.o.Log.Infof("procy storage: %s uses Procy storage: the deletion of its folder (%s) is canceled", st.Org, st.DeleteReason)
	return true, s.cancel(ctx, st.Org, ReasonTurnedOff, ReasonFeatureOff)
}

// CancelDeletion keeps tid's folder: the organization uses Procy storage again. A deleted organization's folder is
// deleted all the same.
func (s *Service) CancelDeletion(ctx context.Context, tid tenant.ID) error {
	return s.cancel(ctx, tid, ReasonTurnedOff, ReasonFeatureOff)
}

func (s *Service) cancel(ctx context.Context, tid tenant.ID, reasons ...string) error {
	st, err := s.o.Store.Get(ctx, tid)
	if err != nil || st.DeleteAfter == nil {
		return err
	}
	ok, err := s.o.Store.CancelDeletion(ctx, tid, reasons)
	if err != nil || !ok {
		return err
	}
	s.audit(ctx, st, ActionDeleteCancel, map[string]any{"reason": st.DeleteReason})
	return nil
}

// organizationDeletedTimeout bounds what OrganizationDeleted waits for Google: the deletion of an organization
// waits for it.
const organizationDeletedTimeout = 30 * time.Second

// OrganizationDeleted schedules the deletion of the folder of an organization that is being deleted. A folder it
// misses (written to afterwards, or deleted by a node without this hook) is scheduled by Measure.
func (s *Service) OrganizationDeleted(ctx context.Context, tid tenant.ID) error {
	ctx, cancel := context.WithTimeout(ctx, organizationDeletedTimeout)
	defer cancel()
	return s.ScheduleDeletion(ctx, tid, ReasonOrganizationDeleted)
}

// FeatureChanged follows the operator's change of Procy storage for tid (features OnChange), in the operator's
// request: off schedules the deletion of its folder (the features service mails the administrators that it is off
// and when the files go); on again cancels a deletion when no cause of it remains: the organization uses Procy
// storage (shared storage on in it). Without Options.SharedOn, on cancels a deletion that switching it off
// scheduled. Either way the limit may have changed too: tid's full flag is set again.
func (s *Service) FeatureChanged(ctx context.Context, tid tenant.ID, enabled bool) error {
	if s.o.Config.OrgPrefix(tid) == "" {
		return nil
	}
	var errs []error
	if enabled {
		st, err := s.o.Store.Get(ctx, tid)
		if err == nil && st.DeleteAfter != nil {
			var known bool
			if _, known, err = s.inUse(ctx, tid); err == nil {
				if known {
					_, err = s.keepInUse(ctx, st)
				} else {
					err = s.cancel(ctx, tid, ReasonFeatureOff)
				}
			}
		}
		if err != nil {
			errs = append(errs, fmt.Errorf("keeping the folder of %s: %w", tid, err))
		}
	} else if err := s.ScheduleDeletion(ctx, tid, ReasonFeatureOff); err != nil {
		errs = append(errs, fmt.Errorf("scheduling the deletion of the folder of %s: %w", tid, err))
	}
	st, err := s.o.Store.Get(ctx, tid)
	if err == nil && st.MeasuredAt != nil {
		err = s.evaluate(ctx, st)
	}
	if err != nil {
		errs = append(errs, fmt.Errorf("the limit of %s: %w", tid, err))
	}
	return errors.Join(errs...)
}

// LimitChanged follows an operator's change of tid's limit alone (features OnChange): its full flag is set again,
// and its devices told when it flips. Nothing is scheduled or canceled.
func (s *Service) LimitChanged(ctx context.Context, tid tenant.ID) error {
	if s.o.Config.OrgPrefix(tid) == "" {
		return nil
	}
	st, err := s.o.Store.Get(ctx, tid)
	if err != nil || st.MeasuredAt == nil {
		return err
	}
	if err := s.evaluate(ctx, st); err != nil {
		return fmt.Errorf("the limit of %s: %w", tid, err)
	}
	return nil
}
