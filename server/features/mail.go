package features

import (
	"context"
	"strings"

	"github.com/pohcee/procy-server/share/i18n"
	"github.com/pohcee/procy-server/share/tenant"
)

// Emails: the operators (in English, as every email to them) when an organization asks for a feature; the
// organization's administrators (in their language) when an operator turns a feature on or off, or declines their
// request.

// name is the feature's name in l.
func name(l i18n.Lang, k Key) string {
	switch k {
	case ProcyStorage:
		return i18n.T(l, "Procy storage")
	case DesktopRecordings:
		return i18n.T(l, "desktop recordings")
	}
	return string(k)
}

// oneLine is s without control characters: a name in a subject can't add a header.
func oneLine(s string) string {
	return strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f {
			return ' '
		}
		return r
	}, s)
}

func (s *Service) linkBase(ctx context.Context) string {
	if s.o.LinkBase == nil {
		return ""
	}
	return strings.TrimRight(s.o.LinkBase(ctx), "/")
}

func (s *Service) lang(ctx context.Context, username string) i18n.Lang {
	if s.o.Language == nil {
		return i18n.English
	}
	return s.o.Language(ctx, username).OrEnglish()
}

func (s *Service) logf(format string, args ...any) {
	if s.o.Log != nil {
		s.o.Log.Errorf(format, args...)
	}
}

// admins returns the administrators of the organization of ctx that have an address.
func (s *Service) admins(ctx context.Context) []Member {
	if s.o.Notify == nil || s.o.Members == nil {
		return nil
	}
	all, err := s.o.Members(ctx)
	if err != nil {
		tid, _ := tenant.FromContext(ctx)
		s.logf("features: listing the administrators of %s: %v", tid, err)
		return nil
	}
	var out []Member
	for _, m := range all {
		if m.Admin && m.Email != "" {
			out = append(out, m)
		}
	}
	return out
}

func (s *Service) send(ctx context.Context, to, subject, body string) {
	if err := s.o.Notify.Mail(context.WithoutCancel(ctx), to, oneLine(subject), body); err != nil {
		s.logf("features: emailing %s: %v", to, err)
	}
}

// mailOperators tells the operators of the request r.
func (s *Service) mailOperators(ctx context.Context, r Request) {
	sys := tenant.WithID(ctx, SystemTenant)
	ops := s.admins(sys)
	if len(ops) == 0 {
		return
	}
	org := string(r.Organization)
	if s.o.OrgName != nil {
		if n := s.o.OrgName(ctx, r.Organization); n != "" && n != org {
			org = n + " (" + org + ")"
		}
	}
	feature := name(i18n.English, r.Key)
	subject := "Feature request: " + org + " asks for " + feature
	body := r.CreatedBy + ", an administrator of the organization " + org + ", asks for " + feature + " to be turned on.\n\n"
	if r.Message != "" {
		body += "Their message:\n" + r.Message + "\n\n"
	}
	where := "the operator console"
	if base := s.linkBase(sys); base != "" {
		where += " (" + base + "/operator)"
	}
	body += "To turn it on, or to decline the request with an answer, open " + where +
		` or use "procy operator requests".` + "\n"
	for _, m := range ops {
		s.send(sys, m.Email, subject, body)
	}
}

// mailSwitched tells the administrators of the organization of ctx that an operator turned k on or off.
func (s *Service) mailSwitched(ctx context.Context, k Key, on bool) {
	for _, m := range s.admins(ctx) {
		l := s.lang(ctx, m.Username)
		f := name(l, k)
		var subject, body string
		if on {
			subject = i18n.Sprintf(l, "Procy's operators turned on %s", f)
			body = i18n.Sprintf(l, "Procy's operators turned on %s for your organization. You can use it now.\n", f)
		} else {
			subject = i18n.Sprintf(l, "Procy's operators turned off %s", f)
			body = i18n.Sprintf(l, "Procy's operators turned off %s for your organization.\n", f)
			switch k {
			case ProcyStorage:
				body += "\n" + i18n.T(l, "The files in your organization's Procy storage are deleted 30 days from now, unless Procy storage is turned on again before then.") + "\n"
			case DesktopRecordings:
				body += "\n" + i18n.T(l, "Remote desktops that are recorded now stay recorded until an administrator turns their recording off, but their recording can't be turned on or made stricter, and recorded desktops can't be chosen for new approvals.") + "\n"
			}
		}
		s.send(ctx, m.Email, subject, body)
	}
}

// mailDeclined tells the administrators of the organization of ctx that an operator declined the request r.
func (s *Service) mailDeclined(ctx context.Context, r Request) {
	for _, m := range s.admins(ctx) {
		l := s.lang(ctx, m.Username)
		f := name(l, r.Key)
		subject := i18n.Sprintf(l, "Your request for %s was declined", f)
		body := i18n.Sprintf(l, "Procy's operators declined the request of %s for %s.\n", r.CreatedBy, f)
		if r.Answer != "" {
			body += "\n" + i18n.Sprintf(l, "Their answer:\n%s", r.Answer) + "\n"
		}
		body += "\n" + i18n.T(l, "An administrator can ask again on the website, where the feature is offered.") + "\n"
		s.send(ctx, m.Email, subject, body)
	}
}
