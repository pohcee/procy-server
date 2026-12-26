package sharedstorage

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"

	errors2 "github.com/pohcee/procy-server/server/api/errors"
	"github.com/pohcee/procy-server/server/cloudstorage"
	"github.com/pohcee/procy-server/share/logger"
	"github.com/pohcee/procy-server/share/storage"
	"github.com/pohcee/procy-server/share/tenant"
)

// Vault decrypts with the organization's vault key (*vault.Manager); it fails while the vault is locked.
type Vault interface {
	Decrypt(ctx context.Context, encoded string) ([]byte, error)
}

// Procy is Procy storage (server/procystorage): a folder of the operator's bucket per organization, with a size
// limit. Without it (nil), Procy storage isn't offered.
type Procy interface {
	// Token is an access token of the server's own Google account (scope cloud-platform) for the bucket.
	Token(ctx context.Context) (string, error)
	Bucket() string
	// Prefix is the organization's folder in the bucket ("orgs/<tenant id>/").
	Prefix(tid tenant.ID) string
	// Usage is what the organization stores there and its limit; nil when nothing is known yet.
	Usage(ctx context.Context, tid tenant.ID) (*ProcyUsage, error)
	// ScheduleDeletion deletes the organization's folder after 30 days (it turned Procy storage off or moved shared
	// storage away from it); CancelDeletion takes that back (it chose Procy storage again).
	ScheduleDeletion(ctx context.Context, tid tenant.ID) error
	CancelDeletion(ctx context.Context, tid tenant.ID) error
	// Wrote adds bytes the organization's people wrote since they last said (an estimate until the next count).
	Wrote(ctx context.Context, tid tenant.ID, bytes int64)
}

// ProcyUsage is an organization's use of Procy storage (GET /shared-storage "procy").
type ProcyUsage struct {
	Bytes      int64      `json:"bytes"`
	LimitBytes int64      `json:"limit_bytes"`
	MeasuredAt *time.Time `json:"measured_at"`
	// Full: over the limit; nothing may be written until under it again.
	Full        bool       `json:"full"`
	DeleteAfter *time.Time `json:"delete_after"`
}

// Locations is what shared storage reads of cloud storage (cloudstorage.Store).
type Locations interface {
	ListLocations(ctx context.Context) ([]cloudstorage.Location, error)
	GetLocation(ctx context.Context, id string) (*cloudstorage.Location, error)
	LocationUses(ctx context.Context, id string) ([]cloudstorage.Use, error)
	ListCopies(ctx context.Context, clientID string) ([]cloudstorage.Copy, error)
	ListDrives(ctx context.Context, clientID string) ([]cloudstorage.Drive, error)
}

// Options make a Service.
type Options struct {
	Store     Store
	Locations Locations
	Vault     Vault
	// Google mints the tokens; nil: GCS.
	Google Google
	// Procy is Procy storage; nil: not offered.
	Procy Procy
	// ProcyAccount is the service account people's short-lived tokens of Procy storage are made of
	// ([cloud_storage] procy_token_account); "": made of Procy.Token, and live up to an hour.
	ProcyAccount string
	// ProcyEnabled says whether the operator turned Procy storage on for the organization (features.ProcyStorage);
	// nil: on (a server without operator-enabled features).
	ProcyEnabled func(ctx context.Context, tid tenant.ID) (bool, error)
	// Changed is called when where shared storage is, or whether it is on, changed (cloudstorage.Service
	// SharedChanged: devices get their settings again); nil: nothing.
	Changed func(ctx context.Context)
	Log     *logger.Logger
	// Now replaces time.Now (tests).
	Now func() time.Time
}

// Service is the shared storage of the organizations. Its methods take the tenant from ctx.
type Service struct {
	o Options

	mu      sync.Mutex
	sources map[sourceKey]source // tokens of the locations' keys
	// tokenProblems are why people's tokens of an organization couldn't be made lately (settled problems)
	tokenProblems map[tenant.ID]tokenProblem
}

type tokenProblem struct {
	err          error
	at, loggedAt time.Time
}

// tokenProblemKept is how long a problem of people's tokens is shown to administrators without a new failure, and
// how often the same problem is logged.
const tokenProblemKept = 30 * time.Minute

// tokenOutcome remembers (and logs, now and then) why a person's token couldn't be made, or forgets it on success.
func (s *Service) tokenOutcome(ctx context.Context, err error) {
	tid, terr := tenant.FromContext(ctx)
	if terr != nil {
		return
	}
	var u UnusableError
	var passing *PassingError
	isUnusable := errors.As(err, &u)
	now := s.o.Now()
	s.mu.Lock()
	defer s.mu.Unlock()
	switch {
	case err == nil:
		delete(s.tokenProblems, tid)
	case isUnusable:
		p := s.tokenProblems[tid]
		p.err, p.at = u, now
		if now.Sub(p.loggedAt) >= tokenProblemKept {
			p.loggedAt = now
			if u.Operators {
				s.o.Log.Errorf("shared storage of %s: people's tokens: %v (%v)", tid, u, u.cause)
			} else {
				s.o.Log.Infof("shared storage of %s: people's tokens: %v", tid, u)
			}
		}
		s.tokenProblems[tid] = p
	case errors.As(err, &passing):
		s.o.Log.Errorf("shared storage of %s: people's tokens: %v (%v)", tid, passing, passing.cause)
	}
}

// TokenProblem is why people's tokens of the organization couldn't be made lately (nil: none known): shown to
// administrators, since the place itself resolves.
func (s *Service) TokenProblem(ctx context.Context) error {
	tid, err := tenant.FromContext(ctx)
	if err != nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	p, ok := s.tokenProblems[tid]
	if !ok || s.o.Now().Sub(p.at) > tokenProblemKept {
		return nil
	}
	return p.err
}

type sourceKey struct {
	tid tenant.ID
	key [32]byte // of the encrypted key
}

type source struct {
	token, account string
	expires        time.Time
}

// Lifetimes.
const (
	// PersonTokenLifetime is how long a person's token is said to live: procy asks for a new one by then, so that a
	// removed rule, user or session takes effect within it.
	PersonTokenLifetime = 15 * time.Minute
	// SessionFresh: a session not heard of for this long is stale (procy refreshes its token sooner).
	SessionFresh = 30 * time.Minute
	// SessionRetention is how long sessions are remembered after they were last heard of.
	SessionRetention = 7 * 24 * time.Hour
	// sourceReuse: a key's token is used again only while it lives this much longer (downscoped tokens live no
	// longer than it).
	sourceReuse = 45 * time.Minute
)

// NewService returns a Service.
func NewService(o Options) (*Service, error) {
	if o.Store == nil || o.Locations == nil {
		return nil, errors.New("shared storage: Store and Locations are required")
	}
	if o.Google == nil {
		o.Google = GCS{}
	}
	if o.Log == nil {
		o.Log = logger.NewLogger("shared-storage", logger.LogOutput{}, logger.LogLevelError)
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.Changed == nil {
		o.Changed = func(context.Context) {}
	}
	return &Service{o: o, sources: map[sourceKey]source{}, tokenProblems: map[tenant.ID]tokenProblem{}}, nil
}

// SetProcy offers Procy storage p, which the operator turns on per organization with enabled (nil: always on).
// Procy storage is made after the API (Server.setupProcyStorage): call it before the server serves requests.
func (s *Service) SetProcy(p Procy, enabled func(ctx context.Context, tid tenant.ID) (bool, error), account string) {
	s.o.Procy, s.o.ProcyEnabled, s.o.ProcyAccount = p, enabled, account
}

// ProcyOffered reports whether this server offers Procy storage.
func (s *Service) ProcyOffered() bool { return s.o.Procy != nil }

// Settings returns the organization's settings: off, named DefaultName and without a place when it never set them.
func (s *Service) Settings(ctx context.Context) (Settings, error) {
	st, err := s.o.Store.GetSettings(ctx)
	if err != nil || st == nil {
		return Settings{Name: DefaultName}, err
	}
	return *st, nil
}

// procyEnabled says whether the operator turned Procy storage on for tid.
func (s *Service) procyEnabled(ctx context.Context, tid tenant.ID) (bool, error) {
	if s.o.ProcyEnabled == nil {
		return true, nil
	}
	return s.o.ProcyEnabled(ctx, tid)
}

// ProcyUsage returns the organization's use of Procy storage; nil without Procy storage or a count.
func (s *Service) ProcyUsage(ctx context.Context) (*ProcyUsage, error) {
	if s.o.Procy == nil {
		return nil, nil
	}
	tid, err := tenant.FromContext(ctx)
	if err != nil {
		return nil, err
	}
	return s.o.Procy.Usage(ctx, tid)
}

// Resolved is where shared storage is, ready to mint tokens.
type Resolved struct {
	Settings Settings
	Bucket   string
	// Root is the folder of shared storage in Bucket ("" or ending with "/").
	Root string
	// Full: Procy storage over its limit.
	Full bool
	// Procy: in Procy storage.
	Procy bool
	// source returns a token of the account that reaches Bucket.
	source func(ctx context.Context) (string, error)
	// account returns that account's email, of which people's short-lived tokens are made; "": unknown (people's
	// tokens are made of source, and live up to an hour).
	account func(ctx context.Context) (string, error)
}

// Errors of resolving and of tokens.
var (
	// ErrOff: shared storage is off or has no place (409 shared_storage_off).
	ErrOff = errors2.APIError{Message: "shared storage is off", HTTPStatus: http.StatusConflict, ErrCode: "shared_storage_off"}
	// ErrNoAccess: no rule gives the user anything (403 no_access).
	ErrNoAccess = errors2.APIError{Message: "no rule of shared storage gives you access; ask an administrator",
		HTTPStatus: http.StatusForbidden, ErrCode: "no_access"}
	// ErrSessionEnded: an administrator disconnected the session, or it ended (410 session_ended).
	ErrSessionEnded = errors2.APIError{Message: "this shared storage session ended (an administrator may have disconnected it)",
		HTTPStatus: http.StatusGone, ErrCode: "session_ended"}
	// ErrSessionNotFound: no such session of the user (404).
	ErrSessionNotFound = errors2.APIError{Message: "shared storage session not found", HTTPStatus: http.StatusNotFound}
	// ErrProcyOff: the operator hasn't turned Procy storage on for the organization (403 feature_off).
	ErrProcyOff = FeatureOffError{Feature: FeatureProcyStorage}
)

// UnusableError: shared storage is on, but its place can't be used as set up (a settled problem an administrator
// fixes, not a passing failure).
type UnusableError struct {
	Why string
	// Operators: Procy's operators fix it, not the organization's administrators.
	Operators bool
	cause     error // logged only
}

func (e UnusableError) Error() string { return e.Why }

func unusable(why string) error { return UnusableError{Why: why} }

// Unusable reports whether err says shared storage is off or can't be used as set up (rather than a passing failure).
func Unusable(err error) bool {
	var off errors2.APIError
	var u UnusableError
	var f FeatureOffError
	return (errors.As(err, &off) && off.ErrCode == ErrOff.ErrCode) || errors.As(err, &u) || errors.As(err, &f)
}

// FeatureOffError: an operator-enabled feature is off for the organization (403 feature_off).
type FeatureOffError struct {
	Feature string
}

func (e FeatureOffError) Error() string {
	name := e.Feature
	if name == FeatureProcyStorage {
		name = "Procy storage"
	}
	return "Procy's operators haven't turned " + name + " on for this organization; an administrator can ask for it"
}

// FeatureProcyStorage is the operator-enabled feature of Procy storage (features.ProcyStorage).
const FeatureProcyStorage = "procy_storage"

// Resolve returns where the organization's shared storage is now: ErrOff when it is off, or why its place can't be
// used.
func (s *Service) Resolve(ctx context.Context) (*Resolved, error) {
	tid, err := tenant.FromContext(ctx)
	if err != nil {
		return nil, err
	}
	st, err := s.Settings(ctx)
	if err != nil {
		return nil, err
	}
	if !st.Enabled || st.Place == PlaceNone {
		return nil, ErrOff
	}
	return s.resolve(ctx, tid, st)
}

func (s *Service) resolve(ctx context.Context, tid tenant.ID, st Settings) (*Resolved, error) {
	r := &Resolved{Settings: st}
	switch st.Place {
	case PlaceProcy:
		if s.o.Procy == nil {
			return nil, unusable("this server doesn't offer Procy storage")
		}
		on, err := s.procyEnabled(ctx, tid)
		if err != nil {
			return nil, err
		}
		if !on {
			return nil, ErrProcyOff
		}
		u, err := s.o.Procy.Usage(ctx, tid)
		if err != nil {
			return nil, err
		}
		r.Procy, r.Full = true, u != nil && u.Full
		r.Bucket, r.Root = s.o.Procy.Bucket(), s.o.Procy.Prefix(tid)+st.Folder
		r.source = s.o.Procy.Token
		account := s.o.ProcyAccount
		r.account = func(context.Context) (string, error) { return account, nil }
	case PlaceLocation:
		l, err := s.o.Locations.GetLocation(ctx, st.LocationID)
		if err != nil {
			return nil, err
		}
		if l == nil {
			return nil, unusable("the storage location of shared storage no longer exists")
		}
		if l.Access != storage.AccessKey || l.Secret == "" {
			return nil, unusable("the storage location of shared storage has no key")
		}
		r.Bucket, r.Root = l.Bucket, l.Prefix+st.Folder
		secret := l.Secret
		r.source = func(ctx context.Context) (string, error) {
			src, err := s.keySource(ctx, tid, secret)
			return src.token, err
		}
		r.account = func(ctx context.Context) (string, error) {
			src, err := s.keySource(ctx, tid, secret)
			return src.account, err
		}
	default:
		return nil, ErrOff
	}
	return r, nil
}

// keySource returns a token of the location key secret (encrypted), and the key's account: one made a moment ago,
// else a new one.
func (s *Service) keySource(ctx context.Context, tid tenant.ID, secret string) (source, error) {
	k := sourceKey{tid: tid, key: sha256.Sum256([]byte(secret))}
	now := s.o.Now()
	s.mu.Lock()
	src, ok := s.sources[k]
	for kk, v := range s.sources { // forget the old ones
		if !v.expires.After(now) {
			delete(s.sources, kk)
		}
	}
	s.mu.Unlock()
	if ok && src.expires.Sub(now) > sourceReuse {
		return src, nil
	}
	if s.o.Vault == nil {
		return source{}, errors.New("this server process has no vault to read the location's key")
	}
	key, err := s.o.Vault.Decrypt(ctx, secret)
	if err != nil {
		return source{}, fmt.Errorf("the vault can't decrypt the location's key (is it unlocked?): %w", err)
	}
	defer clear(key)
	tok, account, exp, err := s.o.Google.KeyToken(ctx, key)
	if err != nil {
		return source{}, fmt.Errorf("signing in with the location's key: %w", err)
	}
	src = source{token: tok, account: account, expires: exp}
	s.mu.Lock()
	s.sources[k] = src
	s.mu.Unlock()
	return src, nil
}

// Mint returns a token of r limited to grants (relative to its root), and when it expires (devices: up to an hour,
// like the tokens of their other copies).
func (s *Service) Mint(ctx context.Context, r *Resolved, grants []Grant) (string, time.Time, error) {
	if len(grants) == 0 || len(grants) > MaxGrants {
		return "", time.Time{}, fmt.Errorf("a token takes 1 to %d folders, not %d", MaxGrants, len(grants))
	}
	src, err := r.source(ctx)
	if err != nil {
		return "", time.Time{}, err
	}
	return s.downscope(ctx, r, src, grants)
}

// mintPerson is Mint for a person's procy: the token is made of a short-lived token of r's account
// (PersonTokenLifetime), so that a copied token stops working when expires_at says, not up to an hour later.
func (s *Service) mintPerson(ctx context.Context, r *Resolved, grants []Grant) (string, time.Time, error) {
	if len(grants) == 0 || len(grants) > MaxGrants {
		return "", time.Time{}, fmt.Errorf("a token takes 1 to %d folders, not %d", MaxGrants, len(grants))
	}
	src, err := r.source(ctx)
	if err != nil {
		return "", time.Time{}, err
	}
	account := ""
	if r.account != nil {
		if account, err = r.account(ctx); err != nil {
			return "", time.Time{}, err
		}
	}
	var shortExp time.Time
	if account != "" {
		var short string
		short, shortExp, err = s.o.Google.ShortToken(ctx, src, account, PersonTokenLifetime)
		if err != nil {
			return "", time.Time{}, shortTokenError(r, account, err)
		}
		src = short
	}
	tok, exp, err := s.downscope(ctx, r, src, grants)
	if err == nil && !shortExp.IsZero() && (exp.IsZero() || shortExp.Before(exp)) {
		exp = shortExp // the token dies with the short-lived one it was made of
	}
	return tok, exp, err
}

// shortTokenError is what people are told when no short-lived token of account could be made: in Procy storage
// never the operators' account nor Google's words (logged instead).
func shortTokenError(r *Resolved, account string, err error) error {
	settled := errors.Is(err, ErrTokenCreator) || errors.Is(err, ErrIAMAPIOff) || errors.Is(err, ErrNoAccount)
	if r.Procy {
		if settled {
			return UnusableError{Why: "Procy storage can't make people's tokens now; Procy's operators need to fix it",
				Operators: true, cause: fmt.Errorf("%s: %w", account, err)}
		}
		return &PassingError{msg: "Procy storage can't make people's tokens at the moment; try again shortly",
			cause: fmt.Errorf("%s: %w", account, err)}
	}
	switch {
	case errors.Is(err, ErrTokenCreator):
		return UnusableError{Why: "the storage location's service account " + account + " needs the role Service " +
			"Account Token Creator (roles/iam.serviceAccountTokenCreator) on itself, so that people's tokens last 15 " +
			"minutes", cause: err}
	case errors.Is(err, ErrIAMAPIOff):
		return UnusableError{Why: "the IAM Service Account Credentials API (iamcredentials.googleapis.com) is off in " +
			"the project of the storage location's service account " + account + ": turn it on there, so that " +
			"people's tokens last 15 minutes", cause: err}
	case errors.Is(err, ErrNoAccount):
		return UnusableError{Why: "Google doesn't know the storage location's service account " + account +
			" (deleted?): give the location a key of an existing service account", cause: err}
	}
	return fmt.Errorf("a short-lived token of %s: %w", account, err)
}

// hideProcy is err as the organization sees it when shared storage is in Procy storage: a failure of Google or of
// the server's own account (which may name the operators' account, or carry Google's words) becomes a generic
// passing failure, its cause logged only. Errors that already say what to show pass as they are, and so does every
// error of the organization's own location.
func (s *Service) hideProcy(ctx context.Context, r *Resolved, what string, err error) error {
	if err == nil || !r.Procy {
		return err
	}
	var passing *PassingError
	var u UnusableError
	var api errors2.APIError
	var off FeatureOffError
	if errors.As(err, &passing) || errors.As(err, &u) || errors.As(err, &api) || errors.As(err, &off) ||
		errors.Is(err, context.Canceled) {
		return err
	}
	tid, _ := tenant.FromContext(ctx)
	s.o.Log.Errorf("shared storage of %s in Procy storage: %s: %v", tid, what, err)
	return &PassingError{msg: "Procy storage can't " + what + " at the moment; try again shortly", cause: err}
}

// PassingError is a passing failure whose message is shown and whose cause is logged only (503).
type PassingError struct {
	msg   string
	cause error
}

func (e *PassingError) Error() string { return e.msg }

func (s *Service) downscope(ctx context.Context, r *Resolved, src string, grants []Grant) (string, time.Time, error) {
	abs := make([]Grant, 0, len(grants))
	for _, g := range grants {
		abs = append(abs, Grant{Prefix: r.Root + g.Prefix, Write: g.Write})
	}
	tok, exp, err := s.o.Google.Downscope(ctx, src, r.Bucket, abs)
	if err != nil {
		return "", time.Time{}, fmt.Errorf("limiting the token to the folders: %w", err)
	}
	return tok, exp, nil
}

// ---- devices

var _ cloudstorage.SharedStorage = (*Service)(nil)

// DevicePlace implements cloudstorage.SharedStorage: nil while shared storage is off or its place can't be used.
func (s *Service) DevicePlace(ctx context.Context) (*cloudstorage.SharedPlace, error) {
	r, err := s.Resolve(ctx)
	if err != nil {
		if !Unusable(err) {
			return nil, err // a passing failure: the push fails and is tried again, devices keep what they have
		}
		if tid, terr := tenant.FromContext(ctx); terr == nil {
			s.o.Log.Debugf("shared storage of %s can't be used by devices: %v", tid, err)
		}
		return nil, nil
	}
	return &cloudstorage.SharedPlace{Name: r.Settings.Name, Bucket: r.Bucket, Prefix: r.Root, Full: r.Full,
		Token: func(ctx context.Context, folders []string, write bool) (storage.Token, error) {
			tok, exp, err := s.Mint(ctx, r, DeviceGrants(folders, write))
			return storage.Token{AccessToken: tok, Expires: exp}, s.hideProcy(ctx, r, "make the device's token", err)
		}}, nil
}

// InProcy implements cloudstorage.SharedStorage: shared storage is on in Procy storage (a failure to read the
// settings counts as in it, so that nothing of the operators' is shown).
func (s *Service) InProcy(ctx context.Context) bool {
	if s.o.Procy == nil {
		return false
	}
	st, err := s.Settings(ctx)
	if err != nil {
		return true
	}
	return st.Place == PlaceProcy
}

// DeviceWrote implements cloudstorage.SharedStorage: in Procy storage, what devices uploaded counts toward the
// organization's limit at once (up to MaxReportedBytes a report; the hourly measuring corrects the estimate).
func (s *Service) DeviceWrote(ctx context.Context, bytes int64) {
	if bytes <= 0 || s.o.Procy == nil {
		return
	}
	tid, err := tenant.FromContext(ctx)
	if err != nil {
		return
	}
	st, err := s.Settings(ctx)
	if err != nil || !st.Enabled || st.Place != PlaceProcy {
		return
	}
	s.o.Procy.Wrote(ctx, tid, min(bytes, MaxReportedBytes))
}

// DeviceGrants are the grants of a device's token for the folders its items of one use reach: merged, and the whole
// of shared storage when they are more than a token takes.
func DeviceGrants(folders []string, write bool) []Grant {
	access := Read
	if write {
		access = Write
	}
	rules := make([]Rule, 0, len(folders))
	for _, f := range folders {
		rules = append(rules, Rule{Group: "-", Folder: f, Access: access})
	}
	g := Effective(rules, []string{"-"}, false)
	if len(g) == 0 {
		return []Grant{{Prefix: "", Write: write}}
	}
	if len(g) > MaxGrants {
		return []Grant{{Prefix: commonFolder(folders), Write: write}}
	}
	return g
}

// commonFolder is the deepest folder ("" or ending with "/") that holds all of folders.
func commonFolder(folders []string) string {
	common := folders[0]
	for _, f := range folders[1:] {
		for !strings.HasPrefix(f, common) {
			i := strings.LastIndex(strings.TrimSuffix(common, "/"), "/")
			common = common[:i+1]
		}
	}
	return common
}

// ---- people

// Person is who asks: their name, groups, and whether they administer the organization.
type Person struct {
	Username string
	Groups   []string
	Admin    bool
}

// Grants returns what the rules give p.
func (s *Service) Grants(ctx context.Context, p Person) ([]Grant, error) {
	if p.Admin {
		return Effective(nil, nil, true), nil
	}
	rules, err := s.o.Store.ListRules(ctx)
	if err != nil {
		return nil, err
	}
	return Effective(rules, p.Groups, false), nil
}

// TokenAnswer is the answer of POST /shared-storage/token.
type TokenAnswer struct {
	Bucket    string    `json:"bucket"`
	Root      string    `json:"root"`
	Token     string    `json:"token"` //nolint:gosec // G117: the point of the answer, sent to its owner only
	ExpiresAt time.Time `json:"expires_at"`
	Rules     []Grant   `json:"rules"`
	Full      bool      `json:"full"`
	// StorageFull: Procy storage is full. A client of capability CapStorageFull refuses new writes itself then (its
	// token keeps its write rules, so people can delete to free space); older clients get read-only rules instead.
	StorageFull bool `json:"storage_full"`
}

// Token returns a token for p's session sessionID: limited to the folders p's rules give, read only when the
// session or the request asks, or while Procy storage is full for a client without CapStorageFull. It is also the
// session's heartbeat, and brings the session's ReadOnly up to date with p's rules.
func (s *Service) Token(ctx context.Context, p Person, sessionID string, readOnly bool) (*TokenAnswer, error) {
	sess, err := s.ownSession(ctx, p, sessionID)
	if err != nil {
		return nil, err
	}
	if sess.EndedAt != nil {
		return nil, ErrSessionEnded
	}
	r, err := s.Resolve(ctx)
	if err != nil {
		return nil, err
	}
	grants, err := s.Grants(ctx, p)
	if err != nil {
		return nil, err
	}
	if len(grants) == 0 {
		return nil, ErrNoAccess
	}
	if len(grants) > MaxGrants { // their groups changed since the rules were saved
		return nil, &TooManyRulesError{User: p.Username, Count: len(grants)}
	}
	if ro := sess.AskedReadOnly || !anyWrite(grants); ro != sess.ReadOnly {
		if _, err := s.o.Store.SetSessionReadOnly(ctx, sess.ID, ro); err != nil {
			return nil, err
		}
	}
	if readOnly || sess.AskedReadOnly || (r.Full && !sess.Capabilities.Has(CapStorageFull)) {
		grants = ReadOnly(grants)
	}
	tok, exp, err := s.mintPerson(ctx, r, grants)
	s.tokenOutcome(ctx, err)
	if err != nil {
		return nil, s.hideProcy(ctx, r, "make your token", err)
	}
	now := s.o.Now()
	if limit := now.Add(PersonTokenLifetime); exp.IsZero() || exp.After(limit) {
		exp = limit
	}
	if _, err := s.o.Store.TouchSession(ctx, sess.ID, sess.BytesWritten, sess.BytesRead, now); err != nil {
		return nil, err
	}
	return &TokenAnswer{Bucket: r.Bucket, Root: r.Root, Token: tok, ExpiresAt: exp.UTC(), Rules: grants, Full: r.Full,
		StorageFull: r.Full}, nil
}

// ownSession returns p's session id (ErrSessionNotFound for another's).
func (s *Service) ownSession(ctx context.Context, p Person, id string) (*Session, error) {
	sess, err := s.o.Store.GetSession(ctx, id)
	if err != nil {
		return nil, err
	}
	if sess == nil || sess.Username != p.Username {
		return nil, ErrSessionNotFound
	}
	return sess, nil
}

// Limits of what procy says of a session.
const (
	// MaxReportedBytes is the most one report may add to what an organization wrote (the hourly count corrects it).
	MaxReportedBytes  = 100 << 30
	MaxComputerLength = 200
	MaxMountLength    = 1024
)

// OpenSession opens a session of p (who must have access) and returns it: read only when asked or when p's rules
// give read access only; capabilities are what its client understands (CapStorageFull; others are dropped).
func (s *Service) OpenSession(ctx context.Context, p Person, computer, mount string, readOnly bool, capabilities []string) (*Session, error) {
	if _, err := s.Resolve(ctx); err != nil {
		return nil, err
	}
	grants, err := s.Grants(ctx, p)
	if err != nil {
		return nil, err
	}
	if len(grants) == 0 {
		return nil, ErrNoAccess
	}
	if len(grants) > MaxGrants {
		return nil, &TooManyRulesError{User: p.Username, Count: len(grants)}
	}
	computer, mount = clip(strings.TrimSpace(computer), MaxComputerLength), clip(strings.TrimSpace(mount), MaxMountLength)
	now := s.o.Now().UTC()
	if n, err := s.o.Store.PruneSessions(ctx, now.Add(-SessionRetention)); err != nil {
		s.o.Log.Errorf("pruning shared storage sessions: %v", err)
	} else if n > 0 {
		s.o.Log.Debugf("%d old shared storage sessions pruned", n)
	}
	sess := &Session{Username: p.Username, Computer: computer, Mount: mount, ReadOnly: readOnly || !anyWrite(grants),
		AskedReadOnly: readOnly, Capabilities: knownOnly(capabilities), OpenedAt: now, SeenAt: now}
	if err := s.o.Store.InsertSession(ctx, sess); err != nil {
		return nil, err
	}
	return sess, nil
}

func clip(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return strings.ToValidUTF8(s[:n], "")
}

// TouchSession takes the totals p's session reports (bytes written and read since it opened): the bytes written
// since the last report count towards Procy storage's limit at once.
func (s *Service) TouchSession(ctx context.Context, p Person, id string, written, read int64) error {
	sess, err := s.ownSession(ctx, p, id)
	if err != nil {
		return err
	}
	if sess.EndedAt != nil {
		return ErrSessionEnded
	}
	written, read = max(written, 0), max(read, 0)
	ok, err := s.o.Store.TouchSession(ctx, id, written, read, s.o.Now())
	if err != nil {
		return err
	}
	if !ok {
		return ErrSessionEnded
	}
	if more := min(written-sess.BytesWritten, MaxReportedBytes); more > 0 && !sess.ReadOnly && s.o.Procy != nil {
		if st, err := s.Settings(ctx); err == nil && st.Place == PlaceProcy && s.mayWrite(ctx, p) {
			if tid, err := tenant.FromContext(ctx); err == nil {
				s.o.Procy.Wrote(ctx, tid, more)
			}
		}
	}
	return nil
}

// mayWrite reports whether p's rules give them write access anywhere: what someone with read access only reports
// writing failed, and isn't counted.
func (s *Service) mayWrite(ctx context.Context, p Person) bool {
	grants, err := s.Grants(ctx, p)
	return err == nil && anyWrite(grants)
}

// anyWrite reports whether grants write anywhere.
func anyWrite(grants []Grant) bool {
	for _, g := range grants {
		if g.Write {
			return true
		}
	}
	return false
}

// EndSession ends session id: p's own, or anyone's when p administers the organization (a disconnect). It returns
// the session as it was.
func (s *Service) EndSession(ctx context.Context, p Person, id string) (*Session, error) {
	sess, err := s.o.Store.GetSession(ctx, id)
	if err != nil {
		return nil, err
	}
	if sess == nil || (sess.Username != p.Username && !p.Admin) {
		return nil, ErrSessionNotFound
	}
	if sess.EndedAt != nil {
		return sess, nil
	}
	if _, err := s.o.Store.EndSession(ctx, id, p.Username, s.o.Now()); err != nil {
		return nil, err
	}
	return sess, nil
}

// OpenSessions lists the sessions not ended: everyone's for "" (administrators), else username's. Those not heard
// of for SessionFresh are Stale: listed all the same while they are remembered (SessionRetention), since their
// computer may come back with them (and an administrator may disconnect them before it does).
func (s *Service) OpenSessions(ctx context.Context, username string) ([]Session, error) {
	now := s.o.Now()
	list, err := s.o.Store.ListSessions(ctx, username, now.Add(-SessionRetention))
	if err != nil {
		return nil, err
	}
	out := make([]Session, 0, len(list))
	for _, sess := range list {
		if sess.EndedAt == nil {
			sess.Stale = now.Sub(sess.SeenAt) > SessionFresh
			out = append(out, sess)
		}
	}
	return out, nil
}

// ---- recently deleted

// ListDeleted lists the soft-deleted files of shared storage under folder (relative to its root), their names
// relative to the root.
func (s *Service) ListDeleted(ctx context.Context, folder string) ([]Deleted, error) {
	folder, err := NormalizeFolder(folder)
	if err != nil {
		return nil, invalid("folder %v", err)
	}
	r, err := s.Resolve(ctx)
	if err != nil {
		return nil, err
	}
	src, err := r.source(ctx)
	if err != nil {
		return nil, s.hideProcy(ctx, r, "list deleted files", err)
	}
	list, err := s.o.Google.ListDeleted(ctx, src, r.Bucket, r.Root+folder)
	if err != nil {
		return nil, s.hideProcy(ctx, r, "list deleted files", err)
	}
	out := make([]Deleted, 0, len(list))
	for _, d := range list {
		if name, ok := strings.CutPrefix(d.Name, r.Root); ok {
			d.Name = name
			out = append(out, d)
		}
	}
	return out, nil
}

// Restore brings back generation of the soft-deleted file name (relative to the root of shared storage).
func (s *Service) Restore(ctx context.Context, name string, generation int64) error {
	if name == "" || strings.HasSuffix(name, "/") || generation <= 0 {
		return invalid("name and generation of a deleted file are required")
	}
	if _, err := NormalizeFolder(name); err != nil {
		return invalid("name %v", err)
	}
	r, err := s.Resolve(ctx)
	if err != nil {
		return err
	}
	src, err := r.source(ctx)
	if err != nil {
		return s.hideProcy(ctx, r, "restore files", err)
	}
	return s.hideProcy(ctx, r, "restore files", s.o.Google.Restore(ctx, src, r.Bucket, r.Root+name, generation))
}
