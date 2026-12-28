package cloudstorage

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/pohcee/procy-server/server/cluster"
	"github.com/pohcee/procy-server/share/i18n"
	"github.com/pohcee/procy-server/share/storage"
	"github.com/pohcee/procy-server/share/storage/gcs"
	"github.com/pohcee/procy-server/share/tenant"
)

// BackupHooks is what the service tells others of backups.
type BackupHooks interface {
	// RunEnded: a run ended (r's state isn't open any more); a schedule's run updates its job.
	RunEnded(ctx context.Context, b *Backup, r *BackupRun)
	// SetDeleted: the service deleted a set from the bucket (the audit log).
	SetDeleted(ctx context.Context, b *Backup, s *BackupSet)
}

// BackupMailer mails an organization's administrators, each in their language.
type BackupMailer interface {
	MailAdmins(ctx context.Context, tid tenant.ID, mail func(l i18n.Lang) (subject, body string)) error
}

// Timing of the backup work.
const (
	// backupLease names the lease of the periodic backup work, per tenant.
	backupLease = "cloud_storage_backups"
	// backupEvery is how often the periodic backup work runs.
	backupEvery = time.Minute
	// verifyClaim is how long a process may check a set before another may take the run over.
	verifyClaim = 15 * time.Minute
	// deleteClaim is the same for deleting a set.
	deleteClaim = 15 * time.Minute
	// startWithin: a run the device didn't start within this fails (a new one may be asked for).
	startWithin = 24 * time.Hour
	// MaxSetObjects is the most objects of a set the server checks and records.
	MaxSetObjects = 200000
)

// EntityBackupReports is the change feed's entity of backup reports that device processes stored (key: backup id).
const EntityBackupReports = "storage_backup_reports"

// backupReports runs the bookkeeping of the backups a device reported (r's copies with Backup).
func (s *Service) backupReports(ctx context.Context, clientID string, r storage.Report) {
	if s.o.Backups == nil {
		return
	}
	for _, c := range r.Copies {
		if c.Backup != nil {
			// checking a set takes a while: not in the device's request
			go s.ProcessBackup(context.WithoutCancel(ctx), clientID, c.ID, c.Backup)
		}
	}
}

// ProcessBackup acts on what the device said of a run of backup id (rep; nil: read from its stored status): a run
// started, failed, found nothing new, or uploaded a set, which is then checked in the bucket, recorded, and the
// sets the backup doesn't keep any more deleted.
func (s *Service) ProcessBackup(ctx context.Context, clientID, id string, rep *storage.BackupRun) {
	if s.o.Backups == nil {
		return
	}
	tid, _ := tenant.FromContext(ctx)
	if err := s.processBackup(ctx, clientID, id, rep); err != nil {
		s.o.Log.Errorf("backup %s of %s: %v", id, tid, err)
	}
}

func (s *Service) processBackup(ctx context.Context, clientID, id string, rep *storage.BackupRun) error {
	b, err := s.o.Backups.GetBackup(ctx, id)
	if err != nil || b == nil || (clientID != "" && b.ClientID != clientID) {
		return err
	}
	if rep == nil {
		if rep, err = s.storedRun(ctx, b); err != nil || rep == nil {
			return err
		}
	}
	runs, err := s.o.Backups.ListRuns(ctx, b.ID, 1)
	if err != nil || len(runs) == 0 {
		return err
	}
	r := runs[0]
	if !RunOpen(r.State) || !Stamp(rep.Requested).Equal(Stamp(r.RequestedAt)) {
		return nil
	}
	now := Stamp(s.o.Now())
	end := func(state, set, msg string) error {
		r.State, r.Set, r.Message = state, set, msg
		r.FinishedAt = &now
		if rep.Files > 0 || rep.Bytes > 0 {
			r.Files, r.Bytes = rep.Files, rep.Bytes
		}
		ok, err := s.o.Backups.UpdateRun(ctx, &r, []string{RunRequested, RunRunning}, nil)
		if err != nil || !ok {
			return err
		}
		s.runEnded(ctx, b, &r)
		return nil
	}
	switch rep.State {
	case storage.BackupRunning:
		if r.State != RunRequested {
			return nil
		}
		r.State, r.StartedAt, r.Set = RunRunning, &now, rep.Set
		_, err := s.o.Backups.UpdateRun(ctx, &r, []string{RunRequested}, nil)
		return err
	case storage.BackupFailed:
		return end(RunFailed, rep.Set, nonEmpty(rep.Message, "the device couldn't copy the set"))
	case storage.BackupNothingNew:
		return end(RunNothingNew, rep.Set, rep.Message)
	case storage.BackupUploaded:
		return s.verifyRun(ctx, b, r, rep, now)
	}
	return nil
}

func nonEmpty(s, or string) string {
	if strings.TrimSpace(s) == "" {
		return or
	}
	return s
}

// storedRun is the run the device last reported of b (its status row).
func (s *Service) storedRun(ctx context.Context, b *Backup) (*storage.BackupRun, error) {
	st, err := s.o.Store.ListStatus(ctx, b.ClientID)
	if err != nil {
		return nil, err
	}
	for _, it := range st {
		if it.Kind != KindCopy || it.ID != b.ID || len(it.Info) == 0 {
			continue
		}
		var c storage.CopyStatus
		if err := json.Unmarshal(it.Info, &c); err != nil {
			return nil, nil //nolint:nilerr // a status that can't be read is no report
		}
		return c.Backup, nil
	}
	return nil, nil
}

// verifyRun checks the set a device uploaded with the server's own access, records it, and deletes the sets the
// backup doesn't keep any more. Only one process does it (ClaimRun).
func (s *Service) verifyRun(ctx context.Context, b *Backup, r BackupRun, rep *storage.BackupRun, now time.Time) error {
	until := now.Add(verifyClaim)
	ok, err := s.o.Backups.ClaimRun(ctx, r.ID, []string{RunRequested, RunRunning, RunVerifying}, until, now)
	if err != nil || !ok {
		return err
	}
	claim := Stamp(until)
	set, objects, why := s.checkSet(ctx, b, rep)
	if why != "" {
		r.State, r.Set, r.Message, r.Files, r.Bytes = RunFailed, rep.Set, why, rep.Files, rep.Bytes
		r.FinishedAt = &now
		if made := rep.MadeAt; !made.IsZero() {
			r.MadeAt = &made
		}
		done, err := s.o.Backups.UpdateRun(ctx, &r, []string{RunVerifying}, &claim)
		if err != nil || !done {
			return err
		}
		s.runEnded(ctx, b, &r)
		return nil
	}
	set.CompletedAt = now
	ok, dup, err := s.o.Backups.RecordSet(ctx, r.ID, claim, set, objects)
	if err != nil || !ok {
		return err
	}
	if !dup {
		if _, err := s.o.Backups.ApplyRetention(ctx, b.ID, now); err != nil {
			return fmt.Errorf("deciding what to keep: %w", err)
		}
	}
	if done, err := s.o.Backups.GetRun(ctx, r.ID); err == nil && done != nil {
		s.runEnded(ctx, b, done)
	}
	if !dup {
		s.DeleteDue(ctx)
	}
	return nil
}

func (s *Service) runEnded(ctx context.Context, b *Backup, r *BackupRun) {
	if s.o.BackupHooks != nil {
		s.o.BackupHooks.RunEnded(ctx, b, r)
	}
}

// checkSet lists the set rep names in the bucket with the server's own access: it must match the backup's pattern,
// have at least one file, and the files and bytes the device counted (folder objects, names ending with "/", don't
// count, as the device counts files). why says what is wrong ("" none).
func (s *Service) checkSet(ctx context.Context, b *Backup, rep *storage.BackupRun) (set *BackupSet, objects []BackupObject, why string) {
	if !SetMatches(b.Pattern, rep.Set) {
		return nil, nil, fmt.Sprintf("the device named a set (%q) that doesn't match the backup's pattern", truncate(rep.Set, 100))
	}
	if rep.MadeAt.IsZero() {
		return nil, nil, "the device didn't say when the set was made"
	}
	l, err := s.o.Store.GetLocation(ctx, b.LocationID)
	if err != nil {
		return nil, nil, "reading the storage location: " + err.Error()
	}
	if l == nil || !l.AddOnly {
		return nil, nil, "the backup's storage location is gone or isn't add-only"
	}
	src, err := s.serverSource(ctx, l, true)
	if err != nil {
		return nil, nil, "the server can't read the bucket: " + err.Error()
	}
	set = &BackupSet{Name: rep.Set, LocationID: l.ID, Bucket: l.Bucket, Prefix: l.Prefix + b.Prefix, MadeAt: rep.MadeAt}
	base := set.Objects()
	var files, bytes int64
	errTooMany := errors.New("too many objects")
	err = s.o.Buckets.ListObjects(ctx, src, l.Bucket, base, func(o gcs.Object) error {
		if o.Name != base && !strings.HasPrefix(o.Name, base+"/") {
			return nil
		}
		if len(objects) >= MaxSetObjects {
			return errTooMany
		}
		objects = append(objects, BackupObject{Name: o.Name, Generation: o.Generation, Size: o.Size})
		if !strings.HasSuffix(o.Name, "/") {
			files++
			bytes += o.Size
		}
		return nil
	})
	switch {
	case errors.Is(err, errTooMany):
		return nil, nil, fmt.Sprintf("the set has more than %d objects: the server doesn't keep track of so many", MaxSetObjects)
	case err != nil:
		return nil, nil, "listing the set in the bucket: " + err.Error()
	case files == 0:
		return nil, nil, "the set isn't in the bucket"
	case files != rep.Files || bytes != rep.Bytes:
		return nil, nil, fmt.Sprintf("the bucket has %d files and %d bytes of the set, the device copied %d files and %d bytes",
			files, bytes, rep.Files, rep.Bytes)
	}
	set.Files, set.Bytes = files, bytes
	return set, objects, ""
}

// DeleteDue deletes the sets of the tenant of ctx that are due to be deleted, object by object, by generation, with
// the server's own access. A set whose objects can't all be deleted is tried again later.
func (s *Service) DeleteDue(ctx context.Context) {
	if s.o.Backups == nil {
		return
	}
	tid, _ := tenant.FromContext(ctx)
	now := Stamp(s.o.Now())
	due, err := s.o.Backups.SetsToDelete(ctx, now)
	if err != nil {
		s.o.Log.Errorf("backups of %s: sets to delete: %v", tid, err)
		return
	}
	for _, d := range due {
		if ctx.Err() != nil {
			return
		}
		if err := s.deleteSet(ctx, d.ID); err != nil {
			s.o.Log.Errorf("backups of %s: deleting set %s: %v", tid, d.Name, err)
		}
	}
}

// retryDelete is when a set whose deletion failed attempts times is tried again.
func retryDelete(now time.Time, attempts int) time.Time {
	d := 5 * time.Minute << min(max(attempts-1, 0), 8)
	return now.Add(min(d, 24*time.Hour))
}

func (s *Service) deleteSet(ctx context.Context, id string) error {
	now := Stamp(s.o.Now())
	until := now.Add(deleteClaim)
	set, err := s.o.Backups.ClaimSetDeletion(ctx, id, until, now)
	if err != nil || set == nil {
		return err
	}
	claim := Stamp(until)
	fail := func(msg string) error {
		_, err := s.o.Backups.EndSetDeletion(ctx, id, claim, truncate(msg, maxMessage), retryDelete(now, set.Attempts), now)
		return err
	}
	b, err := s.o.Backups.GetBackup(ctx, set.BackupID)
	if err != nil {
		return fail("reading the backup: " + err.Error())
	}
	if b == nil {
		return nil
	}
	l, err := s.o.Store.GetLocation(ctx, set.LocationID)
	if err != nil {
		return fail("reading the storage location: " + err.Error())
	}
	if l == nil || l.Bucket != set.Bucket || set.Prefix != l.Prefix+b.Prefix {
		return fail("the backup's location or folder changed")
	}
	src, err := s.serverSource(ctx, l, true)
	if err != nil {
		return fail("the server can't reach the bucket: " + err.Error())
	}
	objects, err := s.o.Backups.SetObjects(ctx, id)
	if err != nil {
		return fail("reading the set's objects: " + err.Error())
	}
	base := set.Objects()
	var firstErr error
	for _, o := range objects {
		if ctx.Err() != nil {
			firstErr = ctx.Err()
			break
		}
		if o.Name != base && !strings.HasPrefix(o.Name, base+"/") {
			// never anything but the set's own objects below the backup's folder
			firstErr = fmt.Errorf("object %s isn't the set's", o.Name)
			continue
		}
		err := s.o.Buckets.DeleteObject(ctx, src, l.Bucket, o.Name, o.Generation)
		if err != nil && !errors.Is(err, gcs.ErrNotFound) && !errors.Is(err, gcs.ErrPrecondition) {
			if firstErr == nil {
				firstErr = fmt.Errorf("deleting %s: %w", o.Name, err)
			}
			continue
		}
		if err := s.o.Backups.ObjectDeleted(ctx, id, o); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	msg := ""
	if firstErr != nil {
		msg = "not all of the set could be deleted, tried again later: " + firstErr.Error()
	}
	deleted, err := s.o.Backups.EndSetDeletion(ctx, id, claim, truncate(msg, maxMessage), retryDelete(now, set.Attempts), now)
	if err != nil {
		return err
	}
	if deleted {
		set.State, set.DeletedAt = SetDeleted, &now
		if s.o.BackupHooks != nil {
			s.o.BackupHooks.SetDeleted(ctx, b, set)
		}
	}
	return nil
}

// ---- periodic work

// RunBackups does the periodic backup work every minute until ctx ends: runs whose report was missed, runs the
// device never started, deletions due, late backups and their alerts. Per tenant, one process at a time (a lease).
func (s *Service) RunBackups(ctx context.Context) {
	if s.o.Backups == nil {
		return
	}
	tick := time.NewTicker(backupEvery)
	defer tick.Stop()
	for {
		s.BackupWork(ctx)
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

// BackupWork is one round of RunBackups.
func (s *Service) BackupWork(ctx context.Context) {
	tenants, err := s.o.Cluster.Tenants(ctx)
	if err != nil {
		s.o.Log.Errorf("backups: tenants: %v", err)
		return
	}
	for _, tid := range tenants {
		ok, err := s.o.Cluster.Lease(ctx, backupLease, tid, 2*backupEvery)
		if err != nil || !ok {
			continue
		}
		s.backupWork(tenant.WithID(ctx, tid), tid)
	}
}

func (s *Service) backupWork(ctx context.Context, tid tenant.ID) {
	runs, err := s.o.Backups.OpenRuns(ctx)
	if err != nil {
		s.o.Log.Errorf("backups of %s: open runs: %v", tid, err)
	}
	for _, r := range runs {
		s.ProcessBackup(ctx, "", r.BackupID, nil)
		s.expireRun(ctx, r)
	}
	s.DeleteDue(ctx)
	s.markLate(ctx, tid)
	s.SendAlerts(ctx)
}

// expireRun fails a run the device didn't start within startWithin, so that a new one can be asked for.
func (s *Service) expireRun(ctx context.Context, r BackupRun) {
	now := Stamp(s.o.Now())
	if r.State != RunRequested || now.Sub(r.RequestedAt) < startWithin {
		return
	}
	b, err := s.o.Backups.GetBackup(ctx, r.BackupID)
	if err != nil || b == nil {
		return
	}
	r.State, r.FinishedAt, r.Message = RunFailed, &now, "the device didn't start the run within a day (is it connected?)"
	if ok, err := s.o.Backups.UpdateRun(ctx, &r, []string{RunRequested}, nil); err == nil && ok {
		s.runEnded(ctx, b, &r)
	}
}

// LateSince is when backup b is late without a complete set since last (nil: never), or nil when it isn't late at
// now: alert_after_h passed since the last complete set, or since it was made or resumed.
func LateSince(b *Backup, last *time.Time, now time.Time) *time.Time {
	if b.Paused || b.AlertAfterH <= 0 {
		return nil
	}
	from := b.CreatedAt
	if b.ResumedAt != nil && b.ResumedAt.After(from) {
		from = *b.ResumedAt
	}
	if last != nil && last.After(from) {
		from = *last
	}
	due := from.Add(time.Duration(b.AlertAfterH) * time.Hour)
	if now.Before(due) {
		return nil
	}
	return &due
}

// lastComplete is when the newest set of b that isn't deleted was completed; nil when none.
func lastComplete(sets []BackupSet) *time.Time {
	var last *time.Time
	for i := range sets {
		s := sets[i]
		if s.State == SetDeleted {
			continue
		}
		if last == nil || s.CompletedAt.After(*last) {
			at := s.CompletedAt
			last = &at
		}
	}
	return last
}

func (s *Service) markLate(ctx context.Context, tid tenant.ID) {
	backups, err := s.o.Backups.ListBackups(ctx, "")
	if err != nil {
		s.o.Log.Errorf("backups of %s: %v", tid, err)
		return
	}
	now := Stamp(s.o.Now())
	for i := range backups {
		b := &backups[i]
		if b.LateSince != nil || b.Paused || b.AlertAfterH <= 0 {
			continue
		}
		sets, err := s.o.Backups.ListSets(ctx, b.ID)
		if err != nil {
			continue
		}
		if due := LateSince(b, lastComplete(sets), now); due != nil {
			if _, err := s.o.Backups.MarkLate(ctx, b.ID, *due, now); err != nil {
				s.o.Log.Errorf("backup %s of %s: marking it late: %v", b.ID, tid, err)
			}
		}
	}
}

// SendAlerts mails the alerts of the tenant of ctx that wait, each once; one that can't be mailed now waits for the
// next round. Alerts of backups that are gone or paused are dropped.
func (s *Service) SendAlerts(ctx context.Context) {
	tid, _ := tenant.FromContext(ctx)
	alerts, err := s.o.Backups.PendingAlerts(ctx)
	if err != nil {
		s.o.Log.Errorf("backups of %s: alerts: %v", tid, err)
		return
	}
	for _, a := range alerts {
		b, err := s.o.Backups.GetBackup(ctx, a.BackupID)
		if err != nil {
			continue
		}
		now := Stamp(s.o.Now())
		if b == nil || b.Paused || s.o.BackupMailer == nil {
			_ = s.o.Backups.AlertSent(ctx, a.ID, now)
			continue
		}
		device := b.ClientID
		if dev, err := s.o.Devices.Device(ctx, b.ClientID); err == nil && dev.Found && dev.Name != "" {
			device = dev.Name
		}
		link := ""
		if s.o.BackupLink != nil {
			link = s.o.BackupLink(ctx, b.ID)
		}
		mail := BackupAlertMail(a, b, device, link)
		if err := s.o.BackupMailer.MailAdmins(context.WithoutCancel(ctx), tid, mail); err != nil {
			s.o.Log.Errorf("backup %s of %s: mailing the %s alert: %v", b.ID, tid, a.Kind, err)
			continue
		}
		if err := s.o.Backups.AlertSent(ctx, a.ID, now); err != nil {
			s.o.Log.Errorf("backup %s of %s: marking the %s alert sent: %v", b.ID, tid, a.Kind, err)
		}
	}
}

// BackupAlertMail is the email of alert a of backup b (on device, its name), in each administrator's language.
func BackupAlertMail(a BackupAlert, b *Backup, device, link string) func(l i18n.Lang) (string, string) {
	return func(l i18n.Lang) (string, string) {
		var subject, body string
		switch a.Kind {
		case AlertLate:
			subject = i18n.Sprintf(l, "Backup %[1]s on %[2]s is late", b.Name, device)
			body = i18n.Sprintf(l, "Backup %[1]s of device %[2]s has had no complete set for %[3]d hours. Check that the device is connected, that the backups it copies are made, and the backup's last runs.", b.Name, device, b.AlertAfterH)
		case AlertSmaller:
			subject = i18n.Sprintf(l, "Backup %[1]s on %[2]s: a set is smaller than usual", b.Name, device)
			body = i18n.Sprintf(l, "Set %[1]s of backup %[2]s of device %[3]s has less than half the bytes of the set before it. It is kept, and no set is deleted until it is accepted on the backup's page or a usual set follows.", a.Set, b.Name, device)
		default:
			subject = i18n.Sprintf(l, "Backup %[1]s on %[2]s works again", b.Name, device)
			body = i18n.Sprintf(l, "Backup %[1]s of device %[2]s has a complete set again: %[3]s.", b.Name, device, a.Set)
		}
		if link != "" {
			body += "\n\n" + i18n.Sprintf(l, "Backup: %s", link)
		}
		return subject, body + "\n"
	}
}

// RunSummary is the summary of a schedule's job of run r: "<set>: 1532 files, 5.4 GB, 14m37s", "nothing new: <set>
// was copied before", or why it failed.
func RunSummary(r *BackupRun) string {
	switch r.State {
	case RunSucceeded:
		took := ""
		if r.StartedAt != nil && r.FinishedAt != nil {
			took = ", " + r.FinishedAt.Sub(*r.StartedAt).Truncate(time.Second).String()
		}
		s := fmt.Sprintf("%s: %d files, %s%s", r.Set, r.Files, formatBytes(r.Bytes), took)
		if r.Message != "" {
			s += " (" + r.Message + ")"
		}
		return s
	case RunNothingNew:
		if r.Set != "" {
			return "nothing new: " + r.Set + " was copied before"
		}
		return "nothing new: " + nonEmpty(r.Message, "no set to copy")
	case RunFailed:
		return "failed: " + r.Message
	}
	return r.State
}

// formatBytes writes n in decimal units with one decimal: "5.4 GB".
func formatBytes(n int64) string {
	const unit = 1000
	if n < unit {
		return fmt.Sprintf("%d B", n)
	}
	div, exp := int64(unit), 0
	for m := n / unit; m >= unit && exp < 4; m /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %cB", float64(n)/float64(div), "kMGTP"[exp])
}

// onBackupChanges processes the backups device processes stored reports of (change feed).
func (s *Service) onBackupChanges(changes []cluster.Change) {
	if s.o.Backups == nil {
		return
	}
	for _, c := range changes {
		if c.Entity != EntityBackupReports || c.Op == cluster.OpDelete {
			continue
		}
		go s.ProcessBackup(tenant.WithID(s.life, c.Tenant), "", c.Key, nil)
	}
}
