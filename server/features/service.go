package features

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/pohcee/procy-server/share/i18n"
	"github.com/pohcee/procy-server/share/logger"
	"github.com/pohcee/procy-server/share/tenant"
)

// SystemTenant is the platform operators' tenant.
const SystemTenant tenant.ID = "_system"

// ResetLimit, as the limit of Set, removes the organization's own limit: the server's default applies again.
const ResetLimit int64 = -1

// operatorsCacheFor is how long whether the server has operators is kept.
const operatorsCacheFor = time.Minute

// Audit log actions.
const (
	ActionRequest  = "request"
	ActionWithdraw = "withdraw"
	ActionDecline  = "decline"
	ActionApprove  = "approve"
	ActionUpdate   = "update"
)

// Event is what the audit log records of a change.
type Event struct {
	Organization tenant.ID
	Action       string
	Key          Key
	By, RemoteIP string
	// Enabled and LimitBytes: the switch after an operator's change (ActionUpdate, ActionApprove).
	Enabled    *bool
	LimitBytes *int64
	// Request: the request asked for, withdrawn, declined or approved.
	Request *Request
}

// Auditor records an event in the audit log of the organization of ctx. The service records each event twice: in
// the organization's log and in the system tenant's.
type Auditor interface {
	Record(ctx context.Context, e Event)
}

// Notifier sends an email.
type Notifier interface {
	Mail(ctx context.Context, to, subject, body string) error
}

// Member is a member of an organization: their login, the address to email them at ("" for none) and whether they
// are an administrator.
type Member struct {
	Username string
	Email    string
	Admin    bool
}

// Options of a Service. Store is required; the others may be nil.
type Options struct {
	Store Store
	// MultiTenant: the server has the operator API (Postgres). Only then, and while it has operators
	// (Store.HasOperators), are features turned on by operators.
	MultiTenant bool
	// Members lists the members of the organization of ctx (nil: nobody is emailed).
	Members func(ctx context.Context) ([]Member, error)
	Notify  Notifier
	// Language is the language of an email to a member of the organization of ctx (nil: English).
	Language func(ctx context.Context, username string) i18n.Lang
	// LinkBase is the address of the web UI ("" leaves links out).
	LinkBase func(ctx context.Context) string
	// OrgName returns the name of the organization (for the operators' emails); "" for none.
	OrgName func(ctx context.Context, tid tenant.ID) string
	Audit   Auditor
	Now     func() time.Time
	Log     *logger.Logger
}

// Service decides which features an organization may use, and keeps the operators' switches and the requests.
type Service struct {
	o Options

	mu         sync.Mutex
	operators  bool
	checkedAt  time.Time
	subscriber []func(ctx context.Context, c Change) error
}

// Change is an operator's change of a feature of an organization, as OnChange subscribers get it.
type Change struct {
	Org     tenant.ID
	Key     Key
	Enabled bool
	// Switched: the feature was turned on or off; LimitChanged: its limit changed (alone, or with the switch).
	Switched, LimitChanged bool
}

// ErrNotApplied: the operator's change is saved, but a subscriber failed to apply it (wrapped with why).
var ErrNotApplied = errors.New("the change is saved, but applying it failed (the hourly jobs try again)")

// New returns the service.
func New(o Options) *Service {
	if o.Now == nil {
		o.Now = time.Now
	}
	return &Service{o: o}
}

// OnChange calls fn after an operator turned a feature of an organization on or off, or changed its limit: in the
// operator's request, on the node that made the change, once. An error of fn is the operator's (ErrNotApplied).
func (s *Service) OnChange(fn func(ctx context.Context, c Change) error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.subscriber = append(s.subscriber, fn)
}

// Controlled reports whether operators turn features on, on this server: it has the operator API and operators.
func (s *Service) Controlled(ctx context.Context) (bool, error) {
	if s == nil || !s.o.MultiTenant {
		return false, nil
	}
	now := s.o.Now()
	s.mu.Lock()
	if !s.checkedAt.IsZero() && now.Sub(s.checkedAt) < operatorsCacheFor {
		has := s.operators
		s.mu.Unlock()
		return has, nil
	}
	s.mu.Unlock()
	has, err := s.o.Store.HasOperators(ctx)
	if err != nil {
		return false, fmt.Errorf("features: %w", err)
	}
	s.mu.Lock()
	s.operators, s.checkedAt = has, now
	s.mu.Unlock()
	return has, nil
}

// Enabled reports whether the organization tid may use the feature k: always on a server without operators.
func (s *Service) Enabled(ctx context.Context, tid tenant.ID, k Key) (bool, error) {
	if !k.Valid() {
		return false, ErrUnknown
	}
	controlled, err := s.Controlled(ctx)
	if err != nil {
		return false, err
	}
	if !controlled {
		return true, nil
	}
	sw, err := s.switchOf(ctx, tid, k)
	if err != nil {
		return false, err
	}
	return sw != nil && sw.Enabled, nil
}

func (s *Service) switchOf(ctx context.Context, tid tenant.ID, k Key) (*Switch, error) {
	all, err := s.o.Store.Switches(tenant.WithID(ctx, tid))
	if err != nil {
		return nil, fmt.Errorf("features: %w", err)
	}
	for i := range all {
		if all[i].Key == k {
			return &all[i], nil
		}
	}
	return nil, nil
}

// List returns every feature of the organization tid.
func (s *Service) List(ctx context.Context, tid tenant.ID) ([]State, error) {
	controlled, err := s.Controlled(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]State, 0, len(Keys))
	if !controlled {
		for _, k := range Keys {
			out = append(out, State{Key: k, Enabled: true})
		}
		return out, nil
	}
	octx := tenant.WithID(ctx, tid)
	switches, err := s.o.Store.Switches(octx)
	if err != nil {
		return nil, fmt.Errorf("features: %w", err)
	}
	requests, err := s.o.Store.Requests(octx)
	if err != nil {
		return nil, fmt.Errorf("features: %w", err)
	}
	for _, k := range Keys {
		st := State{Key: k, OperatorControlled: true}
		for _, sw := range switches {
			if sw.Key == k {
				st.Enabled, st.LimitBytes, st.ChangedAt, st.ChangedBy = sw.Enabled, sw.LimitBytes, sw.ChangedAt, sw.ChangedBy
			}
		}
		// requests are newest first: the latest decides
		for i := range requests {
			if requests[i].Key != k {
				continue
			}
			if r := requests[i]; r.Status == StatusOpen || r.Status == StatusDeclined {
				st.Request = &r
			}
			break
		}
		out = append(out, st)
	}
	return out, nil
}

// State returns the feature k of the organization tid.
func (s *Service) State(ctx context.Context, tid tenant.ID, k Key) (State, error) {
	if !k.Valid() {
		return State{}, ErrUnknown
	}
	all, err := s.List(ctx, tid)
	if err != nil {
		return State{}, err
	}
	for _, st := range all {
		if st.Key == k {
			return st, nil
		}
	}
	return State{}, ErrUnknown
}

// Set is an operator's change of the feature k of the organization tid: on or off, and its limit (nil keeps it,
// ResetLimit removes it; a limit is at least 1 byte). Turning it on approves an open request. The organization's
// administrators are emailed when it is turned on or off, both audit logs record it, and the OnChange subscribers
// are called when it was turned on or off or its limit changed; their failure is ErrNotApplied, the change saved.
func (s *Service) Set(ctx context.Context, tid tenant.ID, k Key, enabled bool, limit *int64, by string) error {
	if !k.Valid() {
		return ErrUnknown
	}
	if limit != nil && *limit == ResetLimit && !k.HasLimit() {
		limit = nil // nothing to reset
	}
	if limit != nil && !k.HasLimit() {
		return fmt.Errorf("%w: %s has no limit", ErrInvalid, k)
	}
	if limit != nil && *limit <= 0 && *limit != ResetLimit {
		return fmt.Errorf("%w: the limit must be at least 1 byte (none: the server's default)", ErrInvalid)
	}
	if strings.HasPrefix(string(tid), "_") || tid == "" {
		return fmt.Errorf("%w: no such organization", ErrInvalid)
	}
	controlled, err := s.Controlled(ctx)
	if err != nil {
		return err
	}
	if !controlled {
		return ErrNotControlled
	}
	octx := tenant.WithID(ctx, tid)
	before, err := s.switchOf(ctx, tid, k)
	if err != nil {
		return err
	}
	now := s.o.Now().UTC().Truncate(time.Millisecond)
	sw := Switch{Key: k, Enabled: enabled, ChangedAt: now, ChangedBy: by}
	if before != nil {
		sw.LimitBytes = before.LimitBytes
	}
	switch {
	case limit != nil && *limit == ResetLimit:
		sw.LimitBytes = nil
	case limit != nil:
		v := *limit
		sw.LimitBytes = &v
	}
	if err := s.o.Store.PutSwitch(octx, sw); err != nil {
		return fmt.Errorf("features: %w", err)
	}
	wasOn := before != nil && before.Enabled
	var approved *Request
	if enabled {
		if approved, err = s.o.Store.CloseRequest(octx, k, "", StatusApproved, "", by, now); err != nil {
			return fmt.Errorf("features: %w", err)
		}
	}
	action := ActionUpdate
	if approved != nil {
		action = ActionApprove
	}
	s.record(ctx, Event{Organization: tid, Action: action, Key: k, By: by, RemoteIP: remoteIP(ctx), Enabled: &sw.Enabled,
		LimitBytes: sw.LimitBytes, Request: approved})
	c := Change{Org: tid, Key: k, Enabled: enabled, Switched: enabled != wasOn}
	if before != nil {
		c.LimitChanged = !sameLimit(before.LimitBytes, sw.LimitBytes)
	} else {
		c.LimitChanged = sw.LimitBytes != nil
	}
	if c.Switched {
		s.mailSwitched(octx, k, enabled)
	}
	if !c.Switched && !c.LimitChanged {
		return nil
	}
	s.mu.Lock()
	subs := append([]func(context.Context, Change) error{}, s.subscriber...)
	s.mu.Unlock()
	var errs []error
	for _, fn := range subs {
		if err := fn(ctx, c); err != nil {
			errs = append(errs, err)
		}
	}
	if err := errors.Join(errs...); err != nil {
		return fmt.Errorf("%w: %w", ErrNotApplied, err)
	}
	return nil
}

func sameLimit(a, b *int64) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

// Ask files the request of an administrator (by) of the organization tid for the feature k, and emails the
// operators.
func (s *Service) Ask(ctx context.Context, tid tenant.ID, k Key, message, by string) (*Request, error) {
	if !k.Valid() {
		return nil, ErrUnknown
	}
	if strings.HasPrefix(string(tid), "_") || tid == "" {
		return nil, fmt.Errorf("%w: no such organization", ErrInvalid)
	}
	message = strings.TrimSpace(message)
	if len(message) > MaxText || !utf8.ValidString(message) {
		return nil, fmt.Errorf("%w: the message is longer than %d bytes", ErrInvalid, MaxText)
	}
	st, err := s.State(ctx, tid, k)
	if err != nil {
		return nil, err
	}
	switch {
	case !st.OperatorControlled:
		return nil, ErrNotControlled
	case st.Enabled:
		return nil, ErrAlreadyOn
	}
	id, err := newID()
	if err != nil {
		return nil, err
	}
	r := Request{ID: id, Organization: tid, Key: k, Status: StatusOpen, Message: message,
		CreatedAt: s.o.Now().UTC().Truncate(time.Millisecond), CreatedBy: by}
	if err := s.o.Store.AddRequest(tenant.WithID(ctx, tid), r); err != nil {
		if errors.Is(err, ErrRequestOpen) {
			return nil, err
		}
		return nil, fmt.Errorf("features: %w", err)
	}
	s.record(ctx, Event{Organization: tid, Action: ActionRequest, Key: k, By: by, RemoteIP: remoteIP(ctx), Request: &r})
	s.mailOperators(ctx, r)
	return &r, nil
}

// Withdraw withdraws the open request of the organization tid for k.
func (s *Service) Withdraw(ctx context.Context, tid tenant.ID, k Key, by string) error {
	if !k.Valid() {
		return ErrUnknown
	}
	r, err := s.o.Store.CloseRequest(tenant.WithID(ctx, tid), k, "", StatusWithdrawn, "", by, s.o.Now().UTC().Truncate(time.Millisecond))
	if err != nil {
		return fmt.Errorf("features: %w", err)
	}
	if r == nil {
		return ErrNoRequest
	}
	s.record(ctx, Event{Organization: tid, Action: ActionWithdraw, Key: k, By: by, RemoteIP: remoteIP(ctx), Request: r})
	return nil
}

// Requests returns every organization's requests with status ("" for all), oldest first, for the operators.
func (s *Service) Requests(ctx context.Context, status string) ([]Request, error) {
	switch status {
	case "", StatusOpen, StatusDeclined, StatusApproved, StatusWithdrawn:
	default:
		return nil, fmt.Errorf("%w: unknown status %q", ErrInvalid, status)
	}
	out, err := s.o.Store.AllRequests(tenant.WithID(ctx, SystemTenant), status)
	if err != nil {
		return nil, fmt.Errorf("features: %w", err)
	}
	return out, nil
}

// Decline is an operator's (by) answer to the open request id: declined, with answer. The organization's
// administrators are emailed, and both audit logs record it.
func (s *Service) Decline(ctx context.Context, id, answer, by string) (*Request, error) {
	answer = strings.TrimSpace(answer)
	if len(answer) > MaxText || !utf8.ValidString(answer) {
		return nil, fmt.Errorf("%w: the answer is longer than %d bytes", ErrInvalid, MaxText)
	}
	open, err := s.Requests(ctx, StatusOpen)
	if err != nil {
		return nil, err
	}
	var found *Request
	for i := range open {
		if open[i].ID == id {
			found = &open[i]
			break
		}
	}
	if found == nil {
		return nil, ErrNoRequest
	}
	octx := tenant.WithID(ctx, found.Organization)
	// this request only: another one filed after it was withdrawn meanwhile stays open
	r, err := s.o.Store.CloseRequest(octx, found.Key, id, StatusDeclined, answer, by, s.o.Now().UTC().Truncate(time.Millisecond))
	if err != nil {
		return nil, fmt.Errorf("features: %w", err)
	}
	if r == nil {
		return nil, ErrNoRequest
	}
	s.record(ctx, Event{Organization: r.Organization, Action: ActionDecline, Key: r.Key, By: by, RemoteIP: remoteIP(ctx), Request: r})
	s.mailDeclined(octx, *r)
	return r, nil
}

// record writes e into the organization's audit log and the system tenant's.
func (s *Service) record(ctx context.Context, e Event) {
	if s.o.Audit == nil {
		return
	}
	s.o.Audit.Record(tenant.WithID(ctx, e.Organization), e)
	s.o.Audit.Record(tenant.WithID(ctx, SystemTenant), e)
}

func newID() (string, error) {
	b := make([]byte, 12)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("features: %w", err)
	}
	return hex.EncodeToString(b), nil
}

type remoteIPKey struct{}

// WithRemoteIP returns ctx with the address of the request, for the audit log.
func WithRemoteIP(ctx context.Context, ip string) context.Context {
	return context.WithValue(ctx, remoteIPKey{}, ip)
}

func remoteIP(ctx context.Context) string {
	ip, _ := ctx.Value(remoteIPKey{}).(string)
	return ip
}
