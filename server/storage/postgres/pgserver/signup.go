package pgserver

import (
	"context"
	"fmt"

	"github.com/jmoiron/sqlx"

	chserver "github.com/pohcee/procy-server/server"

	"github.com/pohcee/procy-server/server/api/users"
	"github.com/pohcee/procy-server/server/chconfig"
	"github.com/pohcee/procy-server/server/notifications/channels/rmailer"
	"github.com/pohcee/procy-server/server/oidc"
	"github.com/pohcee/procy-server/server/operator"
	"github.com/pohcee/procy-server/server/signup"
	"github.com/pohcee/procy-server/server/sshkeys"
	"github.com/pohcee/procy-server/server/storage/postgres"
	pgoidc "github.com/pohcee/procy-server/server/storage/postgres/oidc"
	"github.com/pohcee/procy-server/server/storage/postgres/remoteaccess"
	pgsignup "github.com/pohcee/procy-server/server/storage/postgres/signup"
	pgusers "github.com/pohcee/procy-server/server/storage/postgres/users"
	"github.com/pohcee/procy-server/server/vault"
	"github.com/pohcee/procy-server/share/logger"
	"github.com/pohcee/procy-server/share/tenant"
)

// signupOverrides replace the mailer, the captcha and the MX lookup of the signup service (tests).
var signupOverrides struct {
	mailer   signup.Mailer
	captcha  signup.Captcha
	lookupMX func(ctx context.Context, domain string) error
	plans    signup.Plans
}

// accounts are the accounts of signup (migrations 1400 and 1550).
type accounts struct{ db *sqlx.DB }

func (a accounts) Account(ctx context.Context, login string) (signup.Account, error) {
	return accountStatus(ctx, a.db, login)
}

// accountStatus reads the account of login, whatever tenant it is a member of.
func accountStatus(ctx context.Context, db *sqlx.DB, login string) (signup.Account, error) {
	var r struct {
		Found           bool `db:"account_exists"`
		Verified        bool `db:"verified"`
		PasswordExpired bool `db:"password_expired"`
	}
	if err := db.GetContext(ctx, &r, "SELECT account_exists, verified, password_expired FROM rport_account_status($1)", login); err != nil {
		return signup.Account{}, grantHint(fmt.Errorf("account of %q: %w", login, err))
	}
	return signup.Account{Exists: r.Found, Verified: r.Verified, PasswordExpired: r.PasswordExpired}, nil
}

func (a accounts) SetPasswordHash(ctx context.Context, org, login, hash string) error {
	a.markOwnPassword(ctx, org, login, hash)
	return pgusers.New(a.db).Update(tenant.WithID(ctx, tenant.ID(org)), &users.User{Password: hash, PasswordExpired: users.PasswordExpired(false)}, login)
}

// markOwnPassword remembers that the owner of login chose the password. Without that they would have to change it
// before they can have an SSH key without a passphrase, which is no reason to fail a signup.
func (a accounts) markOwnPassword(ctx context.Context, org, login, hash string) {
	ctx = tenant.WithID(ctx, tenant.ID(org))
	if u, err := pgusers.New(a.db).GetByUsername(ctx, login); err == nil && u != nil && hash != "" {
		u.Password = hash
		_ = remoteaccess.NewSSHKeys(a.db).SetForeignPassword(ctx, login, sshkeys.OwnPasswordMark(u))
	}
}

func (a accounts) MarkVerified(ctx context.Context, login string) error {
	return grantHint(postgres.InTenantID(ctx, a.db, operator.SystemTenant, func(tx *sqlx.Tx) error {
		_, err := tx.ExecContext(ctx, "SELECT rport_account_verify_email($1)", login)
		return err
	}))
}

func (a accounts) TakeOver(ctx context.Context, login, hash, org string) (ok bool, err error) {
	err = postgres.InTenantID(ctx, a.db, operator.SystemTenant, func(tx *sqlx.Tx) error {
		return tx.GetContext(ctx, &ok, "SELECT rport_account_take_over($1, $2, $3)", login, hash, org)
	})
	if err == nil && ok {
		a.markOwnPassword(ctx, org, login, hash)
	}
	return ok, grantHint(err)
}

// grantHint names the fix for an application role granted before migration 1550.
func grantHint(err error) error {
	if isCode(err, "42501") {
		return fmt.Errorf("%w (give the application role the signup privileges: run \"rportd migrate --grant-to ROLE\" as the schema owner)", err)
	}
	return err
}

// NewSignup returns the signup service of [signup] on db: organizations are created through op, emails go through
// [smtp] (or the log with mail = "log"), and the vault keys of deleted organizations are shredded when keys is the
// managed provider.
func NewSignup(cfg *chconfig.Config, db *sqlx.DB, op operator.Service, keys vault.KeyProvider, bo *chserver.BillingOpts) (*signup.Service, error) {
	sc := cfg.Signup
	log := logger.NewLogger("signup", cfg.Logging.LogOutput, cfg.Logging.LogLevel)
	domains, err := signup.LoadDomains(sc.BlockedDomainsFile, sc.AllowedDomainsFile)
	if err != nil {
		return nil, err
	}
	if sc.CheckMX {
		domains.LookupMX = signup.LookupMX
	}
	// the queue shows whether the domain has a mail server, whether or not check_mx refuses those without
	lookupMX := signup.LookupMX
	captcha, err := signup.NewCaptcha(sc)
	if err != nil {
		return nil, err
	}
	var mailer signup.Mailer
	switch sc.Mail {
	case chconfig.SignupMailLog:
		log.Infof(`[signup] mail = "log": signup emails are not sent; they are logged with their links (development only)`)
		mailer = signup.LogMailer{Log: log}
	default:
		smtp, err := rmailer.ConfigFromSMTPConfig(cfg.SMTP)
		if err != nil {
			return nil, fmt.Errorf("signup: [smtp]: %w", err)
		}
		mailer = signup.SMTPMailer{M: rmailer.NewRMailer(smtp, log.Fork("smtp"))}
	}
	// new organizations get the trial of the plans file; without [billing] no plan
	var plans signup.Plans = signup.NoPlans{}
	trialDays := 0
	if bo != nil && bo.Operator != nil {
		bp := signup.BillingPlans{Operator: bo.Operator, Plans: bo.Plans}
		if bo.Provider != nil {
			bp.Provider = bo.Provider
		}
		plans, trialDays = bp, bp.TrialDays()
	}
	if o := signupOverrides; o.mailer != nil || o.captcha != nil || o.lookupMX != nil || o.plans != nil {
		if o.mailer != nil {
			mailer = o.mailer
		}
		if o.captcha != nil {
			captcha = o.captcha
		}
		if o.lookupMX != nil {
			lookupMX = o.lookupMX
			if sc.CheckMX {
				domains.LookupMX = o.lookupMX
			}
		}
		if o.plans != nil {
			plans = o.plans
		}
	}
	var shredder signup.Shredder
	if s, ok := keys.(signup.Shredder); ok {
		shredder = s
	}
	var providers []signup.Provider
	for _, p := range cfg.OIDC.List() {
		providers = append(providers, signup.Provider{ID: p.ID, Type: p.Type, Name: p.Name()})
	}
	return signup.New(signup.Options{
		Config:    sc,
		Passwords: signup.PasswordRules{MinLength: cfg.API.PasswordMinLength, MinScore: cfg.API.PasswordZxcvbnMinscore},
		Store:     pgsignup.Store{DB: db},
		Orgs:      op,
		Accounts:  accounts{db: db},
		Plans:     plans,
		TrialDays: trialDays,
		Mailer:    mailer,
		Captcha:   captcha,
		Domains:   domains,
		LookupMX:  lookupMX,
		// "Continue with Google" on the signup page; the server package serves its route with [oidc]
		GoogleSignup: cfg.OIDC.Enabled,
		Providers:    providers,
		LinkIdentity: func(ctx context.Context, username string, id signup.ProviderIdentity) error {
			return pgoidc.New(db).Link(ctx, username, oidc.Identity{Issuer: id.Issuer, Subject: id.Subject, Email: username, Group: id.Group,
				TenantID: id.TenantID})
		},
		Shredder:  shredder,
		Languages: Languages(db, log),
		Log:       log,
	}), nil
}
