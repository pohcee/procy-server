package procystorage

import (
	"context"
	"fmt"
	"time"

	"github.com/pohcee/procy-server/share/i18n"
	"github.com/pohcee/procy-server/share/tenant"
)

// FormatBytes writes n in decimal units with one decimal, as limits are given: "8.0 GB".
func FormatBytes(n int64) string {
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

func (s *Service) link(ctx context.Context) string {
	if s.o.Link == nil {
		return ""
	}
	return s.o.Link(ctx)
}

func (s *Service) mail(ctx context.Context, tid tenant.ID, what string, mail func(l i18n.Lang) (string, string)) {
	if s.o.Mailer == nil {
		return
	}
	if err := s.o.Mailer.MailAdmins(context.WithoutCancel(ctx), tid, mail); err != nil {
		s.o.Log.Errorf("procy storage: %s: mailing the administrators (%s): %v", tid, what, err)
	}
}

// mailLevel tells tid's administrators that its Procy storage is 80% full, or full.
func (s *Service) mailLevel(ctx context.Context, tid tenant.ID, lv int, bytes, limit int64) {
	used, lim := FormatBytes(bytes), FormatBytes(limit)
	link := s.link(tenant.WithID(ctx, tid))
	s.mail(ctx, tid, fmt.Sprintf("%d%%", lv), func(l i18n.Lang) (string, string) {
		var subject, body string
		if lv == Warned100 {
			subject = i18n.T(l, "Procy storage is full")
			body = i18n.Sprintf(l, "Organization %[1]s keeps %[2]s in Procy storage, its limit of %[3]s. People and devices can still read the files of its shared storage, but nothing new can be written until files are deleted or Procy's operators raise the limit. Copies into shared storage wait and go on by themselves when there is room again.", tid, used, lim)
		} else {
			subject = i18n.T(l, "Procy storage is almost full")
			body = i18n.Sprintf(l, "Organization %[1]s keeps %[2]s in Procy storage, of its limit of %[3]s. When the limit is reached, nothing new can be written to its shared storage until files are deleted or Procy's operators raise the limit.", tid, used, lim)
		}
		if link != "" {
			body += "\n\n" + i18n.Sprintf(l, "Shared storage settings: %s", link)
		}
		return subject, body + "\n"
	})
}

// mailTurnedOff tells tid's administrators that the operator turned Procy storage off and when its files are deleted.
func (s *Service) mailTurnedOff(ctx context.Context, tid tenant.ID, after time.Time) {
	day := after.UTC().Format("2006-01-02")
	s.mail(ctx, tid, "turned off", func(l i18n.Lang) (string, string) {
		return i18n.T(l, "Procy storage was turned off"),
			i18n.Sprintf(l, "Procy's operators turned off Procy storage for organization %[1]s. People and devices can't reach its files any more. The files will be deleted on %[2]s (UTC) unless Procy storage is turned on again before then.", tid, day) + "\n"
	})
}
