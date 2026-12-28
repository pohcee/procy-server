package chserver

import (
	"context"
	"errors"
	"fmt"
	"net/mail"
	"strings"
	"time"

	"github.com/pohcee/procy-server/server/api/users"
	"github.com/pohcee/procy-server/server/cloudstorage"
	"github.com/pohcee/procy-server/server/features"
	"github.com/pohcee/procy-server/server/notifications"
	"github.com/pohcee/procy-server/server/procystorage"
	"github.com/pohcee/procy-server/server/sharedstorage"
	"github.com/pohcee/procy-server/share/i18n"
	"github.com/pohcee/procy-server/share/refs"
	"github.com/pohcee/procy-server/share/tenant"
)

// systemTenantID is the operators' organization, whose audit log keeps what happens after an organization is gone.
const systemTenantID tenant.ID = "_system"

// setupProcyStorage makes Procy storage on a process that does the API's work, with [cloud_storage] procy_bucket
// and a store. On a server with operators, the operators turn it on per organization and may set its limit
// (operator-enabled feature procy_storage); without, every organization may use it, with the default limit.
func (s *Server) setupProcyStorage(o *ServerOpts) {
	al := s.apiListener
	cfg, ok := procystorage.ConfigFrom(s.config.CloudStorage)
	if !ok || al == nil || s.repos == nil || s.repos.ProcyStorage == nil || !s.runsAPIWork() {
		return
	}
	// the server's own requests carry a key every node derives alike, so that the usage logs leave them out
	cfg.AgentKey = procystorage.AgentKey(s.config.API.JWTSecret)
	src, err := procystorage.NewSource(cfg)
	if err != nil {
		s.Errorf("procy storage is off: %v", err)
		return
	}
	bucket, logs, err := procystorage.NewGCS(cfg, src)
	if err != nil {
		s.Errorf("procy storage is off: %v", err)
		return
	}
	po := procystorage.Options{
		Config: cfg,
		Store:  s.repos.ProcyStorage,
		Source: src,
		Bucket: bucket,
		Logs:   logs,
		Audit:  procyStorageAudit{al: al},
		Lease: func(ctx context.Context, name string, ttl time.Duration) (bool, error) {
			return s.cluster.Lease(ctx, name, "", ttl)
		},
		Link: func(ctx context.Context) string {
			if base := al.webUIBase(ctx); base != "" {
				return strings.TrimSuffix(base, "/") + "/cloud-storage"
			}
			return ""
		},
		Log: s.Logger.Fork("procy-storage"),
	}
	if al.notificationsStorage != nil {
		m := procyStorageMailer{users: al.userService.GetAll, d: notifications.NewDispatcher(al.notificationsStorage)}
		if al.languages != nil {
			m.lang = al.languages.User
		}
		po.Mailer = m
	}
	if al.features != nil {
		po.Features = procyFeatures{al.features}
	}
	if o != nil && o.Metering != nil {
		po.Usage = o.Metering.Writer
	}
	if al.shared != nil {
		po.SharedOn = sharedOnInProcy(al.shared.service)
	}
	svc, err := procystorage.NewService(po)
	if err != nil {
		s.Errorf("procy storage is off: %v", err)
		return
	}
	if al.features != nil {
		al.features.OnChange(func(ctx context.Context, c features.Change) error {
			if c.Key != features.ProcyStorage {
				return nil
			}
			// off: its folder is deleted in 30 days (the features service mails the administrators); on again: kept
			// when the organization uses it. In the operator's request, so that a failure is theirs to see; the
			// limit may have changed too.
			var err error
			if c.Switched {
				err = svc.FeatureChanged(context.WithoutCancel(ctx), c.Org, c.Enabled)
			} else {
				err = svc.LimitChanged(context.WithoutCancel(ctx), c.Org)
			}
			if c.Switched && s.cloudStorage != nil {
				// shared storage in Procy storage can't be used (or can again): its devices get their settings
				s.cloudStorage.LocationChanged(tenant.WithID(context.Background(), c.Org), sharedLocationID)
			}
			return err
		})
	}
	if s.cloudStorage != nil {
		// over or back under the limit: the devices with copies or cloud drives in shared storage get their settings
		// again (Location.Full), so they hold or resume their uploads at once
		svc.OnFull(func(ctx context.Context, tid tenant.ID, _ bool) {
			s.cloudStorage.LocationChanged(tenant.WithID(context.WithoutCancel(ctx), tid), sharedLocationID)
		})
	}
	if al.shared != nil {
		if s.config.CloudStorage.ProcyTokenAccount == "" {
			s.Infof("procy storage: no procy_token_account: people's tokens of shared storage work up to an hour")
		}
		al.shared.service.SetProcy(sharedProcy{svc: svc, log: s.Logger}, svc.Enabled, s.config.CloudStorage.ProcyTokenAccount)
	}
	al.procyStorage = svc
}

// sharedOnInProcy reports whether an organization's shared storage is on with its place in Procy storage
// (procystorage.Options.SharedOn).
func sharedOnInProcy(svc *sharedstorage.Service) func(ctx context.Context, tid tenant.ID) (bool, error) {
	return func(ctx context.Context, tid tenant.ID) (bool, error) {
		st, err := svc.Settings(tenant.WithID(ctx, tid))
		if err != nil {
			return false, err
		}
		return st.Enabled && st.Place == sharedstorage.PlaceProcy, nil
	}
}

// sharedLocationID is the location id of shared storage in copies and cloud drives (server/sharedstorage).
const sharedLocationID = cloudstorage.SharedID

// procyFeatures is the operator's switch and limit of Procy storage (features.ProcyStorage).
type procyFeatures struct{ f *features.Service }

func (p procyFeatures) ProcyStorage(ctx context.Context, tid tenant.ID) (bool, *int64, error) {
	st, err := p.f.State(ctx, tid, features.ProcyStorage)
	if err != nil {
		return false, nil, err
	}
	return st.Enabled, st.LimitBytes, nil
}

// runProcyStorage runs the jobs of Procy storage (measuring, usage logs, deletions) on one node at a time.
func (s *Server) runProcyStorage(ctx context.Context) {
	if s.apiListener == nil || s.apiListener.procyStorage == nil {
		return
	}
	go s.apiListener.procyStorage.Run(ctx)
	c := s.apiListener.procyStorage.Config()
	s.Infof("procy storage is on: bucket %s, folders under %s, default limit %s", c.Bucket, c.Prefix,
		procystorage.FormatBytes(c.DefaultLimit))
}

// beforeDeleteOrganization runs before a deleted organization's rows go: its desktop recordings' blobs are deleted,
// and the deletion of its Procy storage folder is scheduled (30 days later).
func (al *APIListener) beforeDeleteOrganization(ctx context.Context, tid tenant.ID) error {
	if err := al.deleteOrganizationDesktops(ctx, tid); err != nil {
		return err
	}
	if al.procyStorage == nil {
		return nil
	}
	if err := al.procyStorage.OrganizationDeleted(ctx, tid); err != nil {
		return fmt.Errorf("scheduling the deletion of the Procy storage of %s: %w", tid, err)
	}
	return nil
}

// procyStorageMailer mails an organization's administrators through the server's notifications ([smtp]).
type procyStorageMailer struct {
	users func(ctx context.Context) ([]*users.User, error)
	lang  func(ctx context.Context, username string) i18n.Lang // nil: English
	d     notifications.Dispatcher
}

func (m procyStorageMailer) MailAdmins(ctx context.Context, tid tenant.ID, f func(l i18n.Lang) (string, string)) error {
	_, err := m.mailAdmins(ctx, tid, f)
	return err
}

// mailAdmins is MailAdmins that says how many emails were sent.
func (m procyStorageMailer) mailAdmins(ctx context.Context, tid tenant.ID, f func(l i18n.Lang) (string, string)) (int, error) {
	ctx = tenant.WithID(ctx, tid)
	all, err := m.users(ctx)
	if err != nil {
		return 0, err
	}
	sent := 0
	type email struct{ subject, body string }
	byLang := map[i18n.Lang]email{}
	var errs []error
	for _, u := range all {
		if !u.IsAdmin() {
			continue
		}
		to := ""
		for _, a := range []string{u.Username, u.TwoFASendTo} {
			if p, err := mail.ParseAddress(a); err == nil && p.Address == a {
				to = a
				break
			}
		}
		if to == "" {
			continue
		}
		l := i18n.English
		if m.lang != nil {
			l = m.lang(ctx, u.Username).OrEnglish()
		}
		e, ok := byLang[l]
		if !ok {
			e.subject, e.body = f(l)
			byLang[l] = e
		}
		if _, err := m.d.Dispatch(ctx, refs.GenerateIdentifiable("procy_storage"), notifications.NotificationData{
			Target:      string(notifications.TargetMail),
			Recipients:  []string{to},
			Subject:     e.subject,
			Content:     e.body,
			ContentType: notifications.ContentTypeTextPlain,
		}); err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", to, err))
			continue
		}
		sent++
	}
	return sent, errors.Join(errs...)
}

// procyStorageAudit records what happens to an organization's Procy storage in its audit log, or in the operators'
// once the organization is gone.
type procyStorageAudit struct{ al *APIListener }

func (a procyStorageAudit) Audit(ctx context.Context, tid tenant.ID, gone bool, action string, details map[string]any) {
	if a.al.auditLog == nil {
		return
	}
	in := tid
	if details == nil {
		details = map[string]any{}
	}
	if gone {
		in = systemTenantID
		details["organization"] = string(tid)
	}
	e := a.al.auditLog.Entry(procystorage.AuditApplication, action).WithContext(tenant.WithID(context.WithoutCancel(ctx), in)).
		WithID(string(tid)).WithRequest(details)
	e.Username = "procy-storage"
	e.Save()
}

// sharedProcy is Procy storage as shared storage uses it (sharedstorage.Procy).
type sharedProcy struct {
	svc *procystorage.Service
	log interface{ Errorf(string, ...any) }
}

var _ sharedstorage.Procy = sharedProcy{}

func (p sharedProcy) Token(ctx context.Context) (string, error) { return p.svc.Source().Token(ctx) }
func (p sharedProcy) Bucket() string                            { return p.svc.Source().Bucket() }
func (p sharedProcy) Prefix(tid tenant.ID) string               { return p.svc.Source().Prefix(tid) }

func (p sharedProcy) Usage(ctx context.Context, tid tenant.ID) (*sharedstorage.ProcyUsage, error) {
	st, err := p.svc.Status(ctx, tid)
	if err != nil {
		return nil, err
	}
	return &sharedstorage.ProcyUsage{Bytes: st.Bytes, LimitBytes: st.LimitBytes, MeasuredAt: st.MeasuredAt,
		Full: st.Full, DeleteAfter: st.DeleteAfter}, nil
}

func (p sharedProcy) ScheduleDeletion(ctx context.Context, tid tenant.ID) error {
	return p.svc.ScheduleDeletion(ctx, tid, procystorage.ReasonTurnedOff)
}

func (p sharedProcy) CancelDeletion(ctx context.Context, tid tenant.ID) error {
	return p.svc.CancelDeletion(ctx, tid)
}

func (p sharedProcy) Wrote(ctx context.Context, tid tenant.ID, bytes int64) {
	if err := p.svc.AddWritten(ctx, tid, bytes); err != nil {
		p.log.Errorf("procy storage: %s: counting %d bytes written: %v", tid, bytes, err)
	}
}
