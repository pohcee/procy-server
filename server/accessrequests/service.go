package accessrequests

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/mail"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	apierrors "github.com/pohcee/procy-server/server/api/errors"
	"github.com/pohcee/procy-server/server/api/users"
	"github.com/pohcee/procy-server/server/cgroups"
	"github.com/pohcee/procy-server/server/clients"
	"github.com/pohcee/procy-server/server/clients/clientdata"
	"github.com/pohcee/procy-server/share/i18n"
	"github.com/pohcee/procy-server/share/logger"
	"github.com/pohcee/procy-server/share/models"
	"github.com/pohcee/procy-server/share/tenant"
)

// Audit log actions of the application "client.access_request".
const (
	ActionCreate  = "create"
	ActionApprove = "approve"
	ActionDeny    = "deny"
	ActionCancel  = "cancel"
	ActionUse     = "use"
	ActionEnd     = "end"
	ActionExpire  = "expire"
	// ActionNarrow: the server rewrote a request of the device to recorded sessions only (a terminal, a desktop or
	// both), as the groups of the device require (NarrowRequired).
	ActionNarrow = "narrow"
)

// Event is one entry for the audit log.
type Event struct {
	Action   string
	Username string // who did it; "" for the server (an approval that ran out)
	RemoteIP string
	Request  Request
}

// Auditor records events in the audit log.
type Auditor interface {
	Record(ctx context.Context, e Event)
}

// Notifier sends an email.
type Notifier interface {
	Mail(ctx context.Context, to, subject, body string) error
}

// UserLister lists the users of the organization of ctx, with their groups.
type UserLister interface {
	GetAll(ctx context.Context) ([]*users.User, error)
}

// ClientLookup finds a device of the organization of ctx; nil, nil for none.
type ClientLookup interface {
	GetByID(ctx context.Context, id string) (*clientdata.Client, error)
}

// GroupLister lists the client groups of the organization of ctx.
type GroupLister interface {
	GetAll(ctx context.Context) ([]*cgroups.ClientGroup, error)
}

// Options of a Manager. Store, Clients and Groups are required.
type Options struct {
	Store   Store
	Clients ClientLookup
	Groups  GroupLister
	Users   UserLister // nil: nobody is emailed
	Notify  Notifier   // nil: nobody is emailed
	Audit   Auditor    // nil: nothing recorded
	// LinkBase is the address of the web UI for the links in emails ("" leaves the link out).
	LinkBase func(ctx context.Context) string
	// Language is the language of an email to a member of the organization of ctx (nil: English).
	Language func(ctx context.Context, username string) i18n.Lang
	// Desktops says why recorded desktops can't be chosen now in the organization of ctx (a sentence), "" if they can;
	// nil: they never can (no remote desktops).
	Desktops func(ctx context.Context) string
	Now      func() time.Time
	Log      *logger.Logger
}

// Manager decides access requests. It is the clients.AccessGate of the server.
type Manager struct {
	o          Options
	reader     *PolicyReader // the policies, with the last known of each organization
	agentFiled func(ctx context.Context, id string) (bool, error)

	goneMu sync.Mutex
	gone   map[tenant.ID]map[string]time.Time // EndGone: devices seen gone, since when

	policyMu      sync.Mutex
	policyChanged []func(tenant.ID)
}

// OnPolicyChange has f told of each change of an organization's policies made through this manager.
func (s *Manager) OnPolicyChange(f func(tenant.ID)) {
	s.policyMu.Lock()
	defer s.policyMu.Unlock()
	s.policyChanged = append(s.policyChanged, f)
}

func (s *Manager) changedPolicy(ctx context.Context) {
	tid, _ := tenant.FromContext(ctx)
	s.policyMu.Lock()
	fs := slices.Clone(s.policyChanged)
	s.policyMu.Unlock()
	for _, f := range fs {
		f(tid)
	}
}

var _ clients.AccessGate = (*Manager)(nil)

// New returns a Manager.
func New(o Options) *Manager {
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.Log == nil {
		o.Log = logger.NewLogger("access-requests", logger.LogOutput{}, logger.LogLevelError)
	}
	if o.LinkBase == nil {
		o.LinkBase = func(context.Context) string { return "" }
	}
	return &Manager{o: o, reader: NewPolicyReader(o.Log), gone: map[tenant.ID]map[string]time.Time{}}
}

// gating is what decides the use of the devices clientIDs (nil: of every device): fresh, or the last known
// (PolicyReader). One read.
func (s *Manager) gating(ctx context.Context, clientIDs []string) (Gating, error) {
	return s.reader.Read(ctx, clientIDs, func() (Gating, error) { return s.o.Store.Gating(ctx, clientIDs) })
}

func idsOf(list []*clientdata.Client) []string {
	out := make([]string, 0, len(list))
	for _, c := range list {
		out = append(out, c.GetID())
	}
	return out
}

// Policies returns the organization's client groups that need an approved request.
func (s *Manager) Policies(ctx context.Context) ([]Policy, error) { return s.o.Store.Policies(ctx) }

// SetPolicy turns the setting on for a client group, or changes it.
func (s *Manager) SetPolicy(ctx context.Context, p Policy) (Policy, error) {
	if err := p.Validate(); err != nil {
		return Policy{}, badRequest(capitalize(err.Error()) + ".")
	}
	out, err := s.o.Store.SetPolicy(ctx, p)
	s.changedPolicy(ctx)
	return out, err
}

// DeletePolicy turns the setting off for a client group, and reports whether it was on.
func (s *Manager) DeletePolicy(ctx context.Context, groupID string) (bool, error) {
	was, err := s.o.Store.DeletePolicy(ctx, groupID)
	s.changedPolicy(ctx)
	return was, err
}

// Actor is the person who does something, as the API knows them.
type Actor struct {
	User     *users.User
	RemoteIP string
	// SignedIn: the request carries the token of a session signed in on the website (bearer.AppTokenClaims.Web), not
	// an API token, a password or a procy login token.
	SignedIn bool
}

func (a Actor) name() string { return a.User.Username }

// errors the API answers with

func badRequest(msg string) error {
	return apierrors.APIError{HTTPStatus: http.StatusBadRequest, Message: msg}
}

func forbidden(msg string) error {
	return apierrors.APIError{HTTPStatus: http.StatusForbidden, Message: msg}
}

func tooMany(msg string) error {
	return apierrors.APIError{HTTPStatus: http.StatusTooManyRequests, Message: msg}
}

func conflict(msg string) error {
	return apierrors.APIError{HTTPStatus: http.StatusConflict, Message: msg}
}

func notFound() error {
	return apierrors.APIError{HTTPStatus: http.StatusNotFound, Message: ErrNotFound.Error()}
}

// Refusal is the error of a use that needs an approved request.
func Refusal(msg string) error {
	return apierrors.APIError{HTTPStatus: http.StatusForbidden, ErrCode: ErrCodeRequired, Message: msg}
}

// IsRefusal reports whether err is a Refusal.
func IsRefusal(err error) bool {
	var ae apierrors.APIError
	return errors.As(err, &ae) && ae.ErrCode == ErrCodeRequired
}

// requiring returns the policies that apply to client: those of the groups it is in, and of those it is a member of
// (it matched them once: Gating).
func requiring(g Gating, client *clientdata.Client, groups []*cgroups.ClientGroup) []Policy {
	if len(g.Policies) == 0 {
		return nil
	}
	byID := make(map[string]*cgroups.ClientGroup, len(groups))
	for _, grp := range groups {
		byID[grp.ID] = grp
	}
	var out []Policy
	for _, p := range g.Policies {
		if grp := byID[p.GroupID]; (grp != nil && inGroup(client, grp)) || g.heldIn(client.GetID(), p.GroupID) {
			out = append(out, p)
		}
	}
	return out
}

// matching returns the IDs of the groups client is in (inGroup).
func matching(client *clientdata.Client, groups []*cgroups.ClientGroup) []string {
	var out []string
	for _, g := range groups {
		if inGroup(client, g) {
			out = append(out, g.ID)
		}
	}
	return out
}

// maxOf is the shortest maximum of policies.
func maxOf(policies []Policy) int {
	m := MaxMinutes
	for _, p := range policies {
		m = min(m, p.MaxMinutes)
	}
	return m
}

// mayApprove reports whether u may decide requests for a device that policies apply to: administrators always;
// anybody else only as a member of the approver group of every one of them (a policy without an approver group is
// for administrators only, and so is a device that needs no approval any more).
func mayApprove(u *users.User, policies []Policy) bool {
	if u.IsAdmin() {
		return true
	}
	if len(policies) == 0 {
		return false
	}
	for _, p := range policies {
		if p.ApproverGroup == "" || !slices.Contains(u.Groups, p.ApproverGroup) {
			return false
		}
	}
	return true
}

func usernameOf(u clients.User) string {
	if n, ok := u.(interface{ GetUsername() string }); ok {
		return n.GetUsername()
	}
	return ""
}

// Allow is AllowAll for one device.
func (s *Manager) Allow(ctx context.Context, user clients.User, client *clientdata.Client, groups []*cgroups.ClientGroup, use clients.Use) (time.Time, error) {
	return s.AllowAll(ctx, user, []*clientdata.Client{client}, groups, use)
}

// AllowAll implements clients.AccessGate: the check of a use of devices by a person who isn't an administrator and
// has access to them through their groups. It reads the policies once, and the person's running approvals once if
// a device needs one; with no policy in the organization, nothing else. It returns the earliest end of an approval
// relied on. Policies that can't be read: PolicyReader.
func (s *Manager) AllowAll(ctx context.Context, user clients.User, list []*clientdata.Client, groups []*cgroups.ClientGroup, use clients.Use) (time.Time, error) {
	if user.IsAdmin() {
		return time.Time{}, nil
	}
	gating, perr := s.gating(ctx, idsOf(list))
	if perr == nil && len(gating.Policies) == 0 {
		return time.Time{}, nil // as before access requests
	}
	var service *Service
	if use.Kind == clients.UseService || use.Kind == clients.UseRecordedTerminal || use.Kind == clients.UseRecordedDesktop {
		service = &Service{Host: use.Host, Port: use.Port}
	}
	var (
		until  time.Time
		grants []Grant
		loaded bool
	)
	for _, client := range list {
		req, err := needing(gating, perr, client, groups)
		if err != nil {
			return time.Time{}, err
		}
		if len(req) == 0 {
			continue
		}
		switch use.Kind {
		case clients.UseSchedule:
			return time.Time{}, Refusal(fmt.Sprintf("The device %s needs an approved access request, so only administrators can schedule jobs on it.", client.GetName()))
		case clients.UsePublicPort:
			return time.Time{}, Refusal(PublicPortRefusal(client.GetName()))
		}
		if !loaded {
			if username := usernameOf(user); username != "" {
				if grants, err = s.o.Store.Running(ctx, username, ""); err != nil {
					return time.Time{}, err
				}
			}
			loaded = true
		}
		g, ok := best(grants, client.GetID(), service, use.Kind, req)
		if !ok {
			return time.Time{}, Refusal(refusalFor(client.GetName(), grants, client.GetID(), req, use.Kind))
		}
		s.firstUse(ctx, g)
		if end := s.o.Now().Add(g.Remaining); until.IsZero() || end.Before(until) {
			until = end
		}
	}
	return until, nil
}

// Refused returns the IDs of the devices of list that user can't use as a whole now: those that need an approval
// they don't have, and, when the policies can't be read (PolicyReader), those that may. It records no use. For lists,
// such as the vault's values of devices; it reads the policies and the approvals once.
func (s *Manager) Refused(ctx context.Context, user clients.User, list []*clientdata.Client, groups []*cgroups.ClientGroup) (map[string]bool, error) {
	out := map[string]bool{}
	if user.IsAdmin() {
		return out, nil
	}
	gating, perr := s.gating(ctx, idsOf(list))
	if perr == nil && len(gating.Policies) == 0 {
		return out, nil
	}
	var (
		grants []Grant
		loaded bool
	)
	for _, client := range list {
		req, err := needing(gating, perr, client, groups)
		if err != nil {
			out[client.GetID()] = true
			continue
		}
		if len(req) == 0 {
			continue
		}
		if !loaded {
			if username := usernameOf(user); username != "" {
				if grants, err = s.o.Store.Running(ctx, username, ""); err != nil {
					return nil, err
				}
			}
			loaded = true
		}
		if _, ok := best(grants, client.GetID(), nil, clients.UseDevice, req); !ok {
			out[client.GetID()] = true
		}
	}
	return out, nil
}

// firstUse records the first use of g in the audit log.
func (s *Manager) firstUse(ctx context.Context, g Grant) {
	if g.FirstUsedAt != nil {
		return
	}
	if first, err := s.o.Store.MarkUsed(ctx, g.ID); err != nil {
		s.o.Log.Errorf("access request %s: recording its first use: %v", g.ID, err)
	} else if first {
		s.audit(ctx, Event{Action: ActionUse, Username: g.RequestedBy, Request: g.Request})
	}
}

// best is the running approval among grants for clientID that lets way through (Allows, by its kind on a device that
// policies apply to: EffectiveKind), covers service (nil: the whole device) and lasts longest.
func best(grants []Grant, clientID string, service *Service, way clients.UseKind, policies []Policy) (Grant, bool) {
	var out Grant
	found := false
	for _, g := range grants {
		if g.ClientID == clientID && Allows(EffectiveKind(g.Kind, policies), way) && g.Covers(service) && g.Remaining > 0 &&
			(!found || g.Remaining > out.Remaining) {
			out, found = g, true
		}
	}
	return out, found
}

// refusalFor is the message of a refused use (way) of the device name: one that a running approval of recorded
// sessions doesn't allow says what it does allow.
func refusalFor(name string, grants []Grant, clientID string, policies []Policy, way clients.UseKind) string {
	bits := 0
	for _, g := range grants {
		if g.ClientID == clientID && g.Remaining > 0 {
			bits |= recordedBits(EffectiveKind(g.Kind, policies))
		}
	}
	switch {
	case bits == 0:
		return fmt.Sprintf("The device %s needs an approved access request for this. Ask for access on its page in Procy.", name)
	case way == clients.UseRecordedDesktop && bits&recDesktop == 0:
		return fmt.Sprintf("Your approval for the device %s is for a recorded terminal in the browser only: it doesn't allow a remote desktop.", name)
	case way == clients.UseRecordedTerminal && bits&recTerminal == 0:
		return fmt.Sprintf("Your approval for the device %s is for a recorded remote desktop on the website only: it doesn't allow a terminal.", name)
	}
	return fmt.Sprintf("Your approval for the device %s is for %s only: nothing else can be used with it.", name, recordedWhat(recordedKind(bits)))
}

// recordedWhat names what an approval of a recorded kind allows, for people.
func recordedWhat(kind string) string {
	switch kind {
	case KindRecordedDesktop:
		return "a recorded remote desktop on the website"
	case KindRecordedSession:
		return "a recorded terminal in the browser or a recorded remote desktop on the website"
	}
	return "a recorded terminal in the browser"
}

// running returns the running approval of username for clientID that lets way through and covers service (nil: the
// whole device), the one that lasts longest. The device's policies are read when there is an approval: one of them may
// require recorded terminals only (EffectiveKind).
func (s *Manager) running(ctx context.Context, username, clientID string, service *Service, way clients.UseKind) (Grant, bool, error) {
	if username == "" {
		return Grant{}, false, nil
	}
	grants, err := s.o.Store.Running(ctx, username, clientID)
	if err != nil || len(grants) == 0 {
		return Grant{}, false, err
	}
	var policies []Policy
	client, groups, gating, err := s.device(ctx, clientID)
	var ae apierrors.APIError
	switch {
	case err == nil:
		policies = requiring(gating, client, groups)
	case errors.As(err, &ae) && ae.HTTPStatus == http.StatusNotFound: // a device that is gone needs no policy
	default:
		return Grant{}, false, err
	}
	g, ok := best(grants, clientID, service, way, policies)
	return g, ok, nil
}

// Target is what an approval is asked about (Approvals).
type Target struct {
	Username string
	ClientID string
	Service  *Service // nil: the whole device
}

// Approvals is what other features ask about approvals (agent access).
type Approvals interface {
	// Required reports whether the device needs an approved request for a person who isn't an administrator.
	Required(ctx context.Context, clientID string) (bool, error)
	// ApprovedUntil reports whether t has a running approval now, and until when by this node's clock (set from
	// what the store's clock says is left), so that a caller can arm a timer.
	ApprovedUntil(ctx context.Context, t Target) (time.Time, bool, error)
	// Ask files a request as the API does, for the user named, and emails the approvers.
	Ask(ctx context.Context, by Actor, a Ask) (*Request, error)
}

var _ Approvals = (*Manager)(nil)

// Required implements Approvals.
func (s *Manager) Required(ctx context.Context, clientID string) (bool, error) {
	client, groups, gating, err := s.device(ctx, clientID)
	if err != nil {
		return false, err
	}
	return len(requiring(gating, client, groups)) > 0, nil
}

// ApprovedUntil implements Approvals: an approval of the device, or of the service, that lets through what device or
// service access does (clients.UseDevice, clients.UseService). An approval of a recorded terminal never counts.
func (s *Manager) ApprovedUntil(ctx context.Context, t Target) (time.Time, bool, error) {
	way := clients.UseDevice
	if t.Service != nil {
		way = clients.UseService
	}
	g, ok, err := s.running(ctx, t.Username, t.ClientID, t.Service, way)
	if err != nil || !ok {
		return time.Time{}, false, err
	}
	return s.o.Now().Add(g.Remaining), true, nil
}

// RecordedTerminal returns the running approval of username that lets them open a recorded terminal to service on the
// device clientID (clients.UseRecordedTerminal), the one that lasts longest: for the recording, which keeps its ID.
// The access check itself is the gate's (AllowAll); this only names the approval it relied on.
func (s *Manager) RecordedTerminal(ctx context.Context, username, clientID string, service Service) (Grant, bool, error) {
	return s.running(ctx, username, clientID, &service, clients.UseRecordedTerminal)
}

// RecordedDesktop is RecordedTerminal for a recorded desktop (clients.UseRecordedDesktop).
func (s *Manager) RecordedDesktop(ctx context.Context, username, clientID string, service Service) (Grant, bool, error) {
	return s.running(ctx, username, clientID, &service, clients.UseRecordedDesktop)
}

// CheckAttributes refuses a change of a device's tags and labels by someone who isn't an administrator when the
// device would leave a client group that needs approval: with access to it, approved or not, they could otherwise take
// it out of the setting. Joining such a group, and changes within, are fine. The caller holds the device's attributes
// still from this check until it has saved them.
func (s *Manager) CheckAttributes(ctx context.Context, user clients.User, client *clientdata.Client, groups []*cgroups.ClientGroup, attributes models.Attributes) error {
	if user.IsAdmin() {
		return nil
	}
	gating, perr := s.gating(ctx, []string{client.GetID()})
	if perr == nil && len(gating.Policies) == 0 {
		return nil
	}
	// by what the device matches now and would match after, not by its memberships: those stay anyway
	matched := Gating{Policies: gating.Policies}
	now, err := needing(matched, perr, client, groups)
	if err != nil {
		return err
	}
	if len(now) == 0 {
		return nil
	}
	after := client.WithAttributes(attributes)
	kept := make(map[string]bool)
	for _, p := range requiring(matched, after, groups) {
		kept[p.GroupID] = true
	}
	for _, p := range now {
		if !kept[p.GroupID] {
			return forbidden(fmt.Sprintf("With these tags the device would leave the client group %s, which needs an approved access request. Only administrators can do that.", p.GroupID))
		}
	}
	return nil
}

// device returns a device of the organization, its groups and what decides its use.
func (s *Manager) device(ctx context.Context, clientID string) (*clientdata.Client, []*cgroups.ClientGroup, Gating, error) {
	client, err := s.o.Clients.GetByID(ctx, clientID)
	if err != nil {
		return nil, nil, Gating{}, err
	}
	if client == nil {
		return nil, nil, Gating{}, notFoundDevice()
	}
	groups, err := s.o.Groups.GetAll(ctx)
	if err != nil {
		return nil, nil, Gating{}, err
	}
	gating, err := s.gating(ctx, []string{clientID})
	if err != nil {
		return nil, nil, Gating{}, err
	}
	return client, groups, gating, nil
}

func notFoundDevice() error {
	return apierrors.APIError{HTTPStatus: http.StatusNotFound, Message: "There is no such device, or you don't have access to it."}
}

// Ask implements Approvals: a person asks for access. The caller has checked that they have access to the device
// through their groups.
func (s *Manager) Ask(ctx context.Context, by Actor, a Ask) (*Request, error) {
	if by.User.IsAdmin() {
		return nil, badRequest("Administrators have access without a request.")
	}
	client, groups, gating, err := s.device(ctx, a.ClientID)
	if err != nil {
		return nil, err
	}
	req := requiring(gating, client, groups)
	if len(req) == 0 {
		return nil, badRequest("This device doesn't need an access request.")
	}
	required, restricted := RequiredKind(req)
	switch {
	case restricted && required == "":
		return nil, badRequest("The client groups of this device together allow no approval: one allows recorded terminals only, another recorded desktops only. Ask an administrator.")
	case restricted && a.Kind == "":
		a.Kind = required
	case a.Kind == "":
		a.Kind = KindDevice
	}
	if err := a.Validate(maxOf(req)); err != nil {
		return nil, badRequest(capitalize(err.Error()) + ".")
	}
	if restricted && !narrower(required, a.Kind) {
		return nil, badRequest(fmt.Sprintf("This device allows approvals of %s only.", recordedWhat(required)))
	}
	if HasDesktop(a.Kind) {
		if why := s.DesktopsUnavailable(ctx); why != "" {
			return nil, conflict(why)
		}
	}
	// the person's recent requests: at most MaxPerDay a day, MaxPending waiting at once, one per device and service
	recent, err := s.o.Store.List(ctx, Filter{RequestedBy: by.name(), Limit: MaxPerDay + 1})
	if err != nil {
		return nil, err
	}
	now := s.o.Now()
	pending, today := 0, 0
	for _, p := range recent {
		if now.Sub(p.CreatedAt) < 24*time.Hour {
			today++
		}
		if p.State != StatePending || !now.Before(p.CreatedAt.Add(PendingFor)) {
			continue
		}
		pending++
		if p.ClientID == a.ClientID && p.Kind == a.Kind && sameScope(p.Service, a.Service) {
			return nil, conflict("You have asked for this already; the request waits for a decision.")
		}
	}
	if pending >= MaxPending {
		return nil, tooMany(fmt.Sprintf("You have %d requests waiting for a decision. Wait for them, or take some back.", pending))
	}
	if today >= MaxPerDay {
		return nil, tooMany(fmt.Sprintf("You have asked %d times in the last 24 hours, the most there can be.", today))
	}
	r := &Request{ID: uuid.NewString(), ClientID: a.ClientID, RequestedBy: by.name(), Kind: a.Kind, Service: a.Service,
		Reason: a.Reason, Minutes: a.Minutes}
	if err := s.o.Store.Create(ctx, r); err != nil {
		return nil, err
	}
	s.audit(ctx, Event{Action: ActionCreate, Username: by.name(), RemoteIP: by.RemoteIP, Request: *r})
	s.mailApprovers(ctx, r, client, req)
	return r, nil
}

// DesktopsUnavailable says why recorded desktops can't be chosen now, "" if they can (Options.Desktops).
func (s *Manager) DesktopsUnavailable(ctx context.Context) string {
	if s.o.Desktops == nil {
		return "This server opens no remote desktops, so it can't record them."
	}
	if why := s.o.Desktops(ctx); why != "" {
		return "Recorded remote desktops can't be chosen now. " + strings.TrimSpace(why)
	}
	return ""
}

func sameScope(a, b *Service) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return a.Matches(b.Host, b.Port)
}

func capitalize(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

// View is a request as one person sees it.
type View struct {
	Request
	ClientName string `json:"client_name"`
	Running    bool   `json:"active"`
	CanDecide  bool   `json:"can_decide"`
	CanEnd     bool   `json:"can_end"`
	// FromAgent: an AI agent's request (Manager.FromAgent), decided only with its details shown
	FromAgent bool `json:"from_agent"`
}

// viewer answers, for one person, what they may see and do with requests; it reads the devices and groups once.
type viewer struct {
	s       *Manager
	ctx     context.Context
	user    *users.User
	groups  []*cgroups.ClientGroup
	gating  Gating
	clients map[string]*clientdata.Client
}

func (s *Manager) viewer(ctx context.Context, u *users.User) (*viewer, error) {
	groups, err := s.o.Groups.GetAll(ctx)
	if err != nil {
		return nil, err
	}
	gating, err := s.gating(ctx, nil)
	if err != nil {
		return nil, err
	}
	return &viewer{s: s, ctx: ctx, user: u, groups: groups, gating: gating, clients: map[string]*clientdata.Client{}}, nil
}

func (v *viewer) client(id string) (*clientdata.Client, error) {
	if c, ok := v.clients[id]; ok {
		return c, nil
	}
	c, err := v.s.o.Clients.GetByID(v.ctx, id)
	if err != nil {
		return nil, err
	}
	v.clients[id] = c
	return c, nil
}

// approver reports whether the user may decide requests for the device clientID (now: a device that left every group
// with the setting can't be decided by an approver group any more, only by administrators).
func (v *viewer) approver(clientID string) (bool, error) {
	if v.user.IsAdmin() {
		return true, nil
	}
	c, err := v.client(clientID)
	if err != nil || c == nil {
		return false, err
	}
	return mayApprove(v.user, requiring(v.gating, c, v.groups)), nil
}

// view returns r as the user sees it, and false if they may not see it.
func (v *viewer) view(r Request) (View, bool, error) {
	own := r.RequestedBy == v.user.Username
	approver, err := v.approver(r.ClientID)
	if err != nil {
		return View{}, false, err
	}
	if !own && !approver {
		return View{}, false, nil
	}
	out := View{Request: r, Running: r.Running(v.s.o.Now())}
	if c, err := v.client(r.ClientID); err == nil && c != nil {
		out.ClientName = c.GetName()
	}
	out.CanDecide = approver && !own && r.State == StatePending
	out.CanEnd = out.Running || (own && r.State == StatePending)
	if out.FromAgent, err = v.s.FromAgent(v.ctx, &r); err != nil {
		return View{}, false, err
	}
	return out, true, nil
}

// List returns the requests the user may see: their own, and those they may decide. state is "pending", "active",
// or "" for all.
func (s *Manager) List(ctx context.Context, u *users.User, state string) ([]View, error) {
	f := Filter{}
	switch state {
	case "", "all":
	case StatePending:
		f.States = []string{StatePending}
	case "active":
		f.Running = true
	default:
		return nil, badRequest("state is pending, active or all")
	}
	list, err := s.o.Store.List(ctx, f)
	if err != nil {
		return nil, err
	}
	v, err := s.viewer(ctx, u)
	if err != nil {
		return nil, err
	}
	out := []View{}
	for _, r := range list {
		if state == StatePending && !s.o.Now().Before(r.CreatedAt.Add(PendingFor)) {
			continue // expired, until the sweep says so
		}
		view, ok, err := v.view(r)
		if err != nil {
			return nil, err
		}
		if ok {
			out = append(out, view)
		}
	}
	return out, nil
}

// Get returns one request, if the user may see it.
func (s *Manager) Get(ctx context.Context, u *users.User, id string) (*View, error) {
	r, err := s.o.Store.Get(ctx, id)
	if errors.Is(err, ErrNotFound) {
		return nil, notFound()
	}
	if err != nil {
		return nil, err
	}
	v, err := s.viewer(ctx, u)
	if err != nil {
		return nil, err
	}
	view, ok, err := v.view(*r)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, notFound()
	}
	return &view, nil
}

// Decision is an approver's answer.
type Decision struct {
	Approve bool
	Minutes int    // 0: as asked
	Comment string `json:"comment"`
	// Kind "" approves what was asked; a recorded kind narrows a device request to it, KindRecordedTerminal or
	// KindRecordedDesktop one of recorded sessions. Never wider.
	Kind string `json:"kind"`
}

// Decide approves or denies a pending request. Only a signed-in approver who isn't the requester may.
func (s *Manager) Decide(ctx context.Context, by Actor, id string, d Decision) (*View, error) {
	if !by.SignedIn {
		return nil, forbidden("Deciding an access request needs you signed in to Procy in the browser: an API token, a password or a procy login session can't. If you are signed in, sign out and in again.")
	}
	d.Comment = strings.TrimSpace(d.Comment)
	if len([]rune(d.Comment)) > MaxComment {
		return nil, badRequest(fmt.Sprintf("The comment is longer than %d characters.", MaxComment))
	}
	r, err := s.o.Store.Get(ctx, id)
	if errors.Is(err, ErrNotFound) {
		return nil, notFound()
	}
	if err != nil {
		return nil, err
	}
	v, err := s.viewer(ctx, by.User)
	if err != nil {
		return nil, err
	}
	approver, err := v.approver(r.ClientID)
	if err != nil {
		return nil, err
	}
	switch {
	case r.RequestedBy == by.name():
		if approver {
			return nil, forbidden("Nobody can decide their own access request.")
		}
		return nil, notFound()
	case !approver:
		return nil, notFound()
	}
	var updated *Request
	action := ActionDeny
	if d.Approve {
		action = ActionApprove
		minutes := d.Minutes
		if minutes == 0 {
			minutes = r.Minutes
		}
		c, cerr := v.client(r.ClientID)
		if cerr != nil {
			return nil, cerr
		}
		limit := r.Minutes
		if c != nil {
			limit = min(limit, maxOf(requiring(v.gating, c, v.groups)))
		}
		if minutes < MinMinutes || minutes > limit {
			return nil, badRequest(fmt.Sprintf("Approve for %d minutes to %s.", MinMinutes, FormatMinutes(limit)))
		}
		var kind string
		if kind, err = approvedKind(r, d.Kind, c, v); err != nil {
			return nil, err
		}
		if HasDesktop(cmp.Or(kind, r.Kind)) {
			if why := s.DesktopsUnavailable(ctx); why != "" {
				return nil, conflict(why)
			}
		}
		if ok, err := s.stillMember(ctx, r.RequestedBy, c, v.groups); err != nil {
			return nil, err
		} else if !ok {
			return nil, conflict("The requester isn't a member any more, or has no access to the device through their groups.")
		}
		updated, err = s.o.Store.Approve(ctx, id, by.name(), minutes, d.Comment, PendingFor, kind)
		if errors.Is(err, ErrWider) {
			return nil, badRequest("An approval can't be for more than was asked.")
		}
	} else {
		updated, err = s.o.Store.Deny(ctx, id, by.name(), d.Comment)
	}
	if errors.Is(err, ErrConflict) {
		return nil, conflict("The request isn't waiting for a decision any more.")
	}
	if err != nil {
		return nil, err
	}
	s.audit(ctx, Event{Action: action, Username: by.name(), RemoteIP: by.RemoteIP, Request: *updated})
	s.mailRequester(ctx, updated, v)
	view, _, err := v.view(*updated)
	return &view, err
}

// approvedKind is the kind an approval of r is stored with ("": as asked): asked narrows a request (a device request to
// a recorded kind, recorded sessions to a terminal or a desktop), never wider, and on a device whose policies require
// recorded sessions only it is never more than they allow together (EffectiveKind).
func approvedKind(r *Request, asked string, c *clientdata.Client, v *viewer) (string, error) {
	if asked != "" && !KnownKind(asked) {
		return "", badRequest(fmt.Sprintf("Approve as %q, %q, %q or %q.", KindDevice, KindRecordedTerminal, KindRecordedDesktop, KindRecordedSession))
	}
	if asked != "" && !narrower(r.Kind, asked) {
		return "", badRequest("An approval can't be for more than was asked.")
	}
	kind := cmp.Or(asked, r.Kind)
	if c != nil && KnownKind(kind) {
		if policies := requiring(v.gating, c, v.groups); RecordedOnly(policies) {
			if kind = EffectiveKind(kind, policies); kind == "" {
				return "", conflict("The client groups of this device don't allow what was asked any more.")
			}
		}
	}
	if kind == r.Kind {
		return "", nil
	}
	return kind, nil
}

// stillMember reports whether username is still a user of the organization with access to client through their
// groups (true when the users can't be listed: the gate checks the groups at every use anyway).
func (s *Manager) stillMember(ctx context.Context, username string, client *clientdata.Client, groups []*cgroups.ClientGroup) (bool, error) {
	if s.o.Users == nil || client == nil {
		return true, nil
	}
	all, err := s.o.Users.GetAll(ctx)
	if err != nil {
		return false, err
	}
	for _, u := range all {
		if u.Username == username {
			// a person, also one whose login starts with AgentPrefix (made before it was reserved)
			return client.HasAccessViaUserGroups(u.Groups) || client.UserGroupHasAccessViaClientGroup(u.Groups, groups), nil
		}
	}
	// an agent isn't a member: agentaccess checks the agent at each use
	return IsAgentRequester(username), nil
}

// End ends a request early: the requester cancels it while it waits, or ends their approval; an approver denies it
// while it waits, or revokes the approval.
func (s *Manager) End(ctx context.Context, by Actor, id string) (*View, error) {
	r, err := s.o.Store.Get(ctx, id)
	if errors.Is(err, ErrNotFound) {
		return nil, notFound()
	}
	if err != nil {
		return nil, err
	}
	v, err := s.viewer(ctx, by.User)
	if err != nil {
		return nil, err
	}
	own := r.RequestedBy == by.name()
	approver, err := v.approver(r.ClientID)
	if err != nil {
		return nil, err
	}
	if !own && !approver {
		return nil, notFound()
	}
	var updated *Request
	var action string
	switch {
	case r.State == StatePending && own:
		action = ActionCancel
		updated, err = s.o.Store.Cancel(ctx, id, by.name())
	case r.State == StatePending:
		return s.Decide(ctx, by, id, Decision{})
	case own:
		action = ActionEnd
		updated, err = s.o.Store.End(ctx, id, by.name(), EndEnded)
	default:
		action = ActionEnd
		updated, err = s.o.Store.End(ctx, id, by.name(), EndRevoked)
	}
	if errors.Is(err, ErrConflict) {
		return nil, conflict("The request has ended already.")
	}
	if err != nil {
		return nil, err
	}
	s.audit(ctx, Event{Action: action, Username: by.name(), RemoteIP: by.RemoteIP, Request: *updated})
	view, _, err := v.view(*updated)
	return &view, err
}

// EndFor ends the running approvals and cancels the pending requests that f selects (RequestedBy or ClientID) in
// the organization of ctx, as the server: when the person leaves the organization, or the device is deleted or moves
// to another. Approvals are tied to the username and the device ID, which a new user or device could have again. It
// returns how many it ended or called off.
func (s *Manager) EndFor(ctx context.Context, f Filter) (int, error) {
	if f.RequestedBy == "" && f.ClientID == "" {
		return 0, errors.New("access requests: ending for nobody")
	}
	n := 0
	for _, state := range []string{StatePending, StateApproved} {
		list, err := s.o.Store.List(ctx, Filter{RequestedBy: f.RequestedBy, ClientID: f.ClientID, States: []string{state},
			Running: state == StateApproved, Limit: DefaultListLimit})
		if err != nil {
			return n, err
		}
		for _, r := range list {
			var (
				updated *Request
				action  string
			)
			if state == StatePending {
				action = ActionCancel
				updated, err = s.o.Store.Cancel(ctx, r.ID, SystemName)
			} else {
				action = ActionEnd
				updated, err = s.o.Store.End(ctx, r.ID, SystemName, EndRemoved)
			}
			if errors.Is(err, ErrConflict) {
				continue // decided or ended meanwhile
			}
			if err != nil {
				return n, err
			}
			s.audit(ctx, Event{Action: action, Request: *updated})
			n++
		}
	}
	return n, nil
}

// EndGone ends the running approvals and cancels the pending requests of devices of the organization of ctx that no
// longer exist (EndFor, by device), for those a deletion didn't end: deleted while the process couldn't. It returns
// how many. A device is gone only when the store says it doesn't exist (Store.DeviceExists, not the cache of
// devices, which may not have loaded them) on two sweeps of this process at least GoneAfter apart; a failure decides
// nothing.
func (s *Manager) EndGone(ctx context.Context) (int, error) {
	tid, _ := tenant.FromContext(ctx)
	now := s.o.Now()
	seen := map[string]bool{}
	gone := map[string]time.Time{}
	n := 0
	s.goneMu.Lock()
	before := s.gone[tid]
	s.goneMu.Unlock()
	for _, state := range []string{StatePending, StateApproved} {
		list, err := s.o.Store.List(ctx, Filter{States: []string{state}, Running: state == StateApproved, Limit: DefaultListLimit})
		if err != nil {
			return n, err
		}
		for _, r := range list {
			if seen[r.ClientID] {
				continue
			}
			seen[r.ClientID] = true
			exists, err := s.o.Store.DeviceExists(ctx, r.ClientID)
			if err != nil {
				return n, err // nothing is decided on a failure: the devices seen gone are kept for the next sweep
			}
			if exists {
				continue
			}
			first, ok := before[r.ClientID]
			if !ok {
				first = now
			}
			if now.Sub(first) < GoneAfter {
				gone[r.ClientID] = first
				continue
			}
			ended, err := s.EndFor(ctx, Filter{ClientID: r.ClientID})
			n += ended
			if err != nil {
				return n, err
			}
		}
	}
	s.goneMu.Lock()
	s.gone[tid] = gone
	s.goneMu.Unlock()
	return n, nil
}

// GoneAfter is how long the sweep must have seen a device gone from the store, on two sweeps, before it ends its
// approvals and requests (EndGone): a device being moved or re-saved isn't taken for gone.
const GoneAfter = time.Minute

// Sweep records in the audit log the approvals that ran out, and expires the requests that waited too long, for
// the organization of ctx. Approvals ended early were recorded when they were ended, so only the end by time is.
func (s *Manager) Sweep(ctx context.Context) error {
	expired, ended, err := s.o.Store.Sweep(ctx, PendingFor)
	if err != nil {
		return err
	}
	for _, r := range expired {
		s.audit(ctx, Event{Action: ActionExpire, Request: r})
	}
	for _, r := range ended {
		if r.EndReason == EndExpired {
			s.audit(ctx, Event{Action: ActionEnd, Request: r})
		}
	}
	return nil
}

// NarrowRequired rewrites, in the store, the requests of the device that wait or run for devices held in a group
// that requires recorded sessions, to approvals of the recorded kind their groups require together, and records each
// in the audit log (where the groups allow nothing together, to recorded sessions: still nothing there, and never
// more than the device after). Call it after the memberships are noted (NoteMatching): when such a policy is set, and
// in the sweep, for devices that joined such a group since. Reading a request still narrows it as the policies say
// (EffectiveKind); this keeps it so in the data, for nodes of release 2 (which read the new kinds as nothing) and after
// the policy is turned off. Requests of a recorded kind are left as they are: EffectiveKind narrows them, and release
// 2 reads those of the new kinds as nothing; but recorded terminals on devices whose groups allow none end, or are
// called off (endTerminals), and the requests returned are those too.
func (s *Manager) NarrowRequired(ctx context.Context) ([]Request, error) {
	g, err := s.o.Store.Gating(ctx, nil)
	if err != nil {
		return nil, err
	}
	byGroup := map[string]Policy{}
	for _, p := range g.Policies {
		if p.Recorded() != "" {
			byGroup[p.GroupID] = p
		}
	}
	if len(byGroup) == 0 {
		return nil, nil
	}
	byKind := map[string][]string{}
	var noTerminal []string
	for clientID, groups := range g.Held {
		var policies []Policy
		for _, id := range groups {
			if p, ok := byGroup[id]; ok {
				policies = append(policies, p)
			}
		}
		kind, restricted := RequiredKind(policies)
		if !restricted {
			continue
		}
		if recordedBits(kind)&recTerminal == 0 {
			noTerminal = append(noTerminal, clientID)
		}
		kind = cmp.Or(kind, KindRecordedSession)
		byKind[kind] = append(byKind[kind], clientID)
	}
	kinds := make([]string, 0, len(byKind))
	for kind := range byKind {
		kinds = append(kinds, kind)
	}
	slices.Sort(kinds)
	var out []Request
	for _, kind := range kinds {
		ids := byKind[kind]
		slices.Sort(ids)
		narrowed, err := s.o.Store.NarrowToRecorded(ctx, kind, ids)
		for _, r := range narrowed {
			s.audit(ctx, Event{Action: ActionNarrow, Request: r})
		}
		out = append(out, narrowed...)
		if err != nil {
			return out, err
		}
	}
	ended, err := s.endTerminals(ctx, noTerminal)
	return append(out, ended...), err
}

// endTerminals ends the recorded terminals that run, and calls off those that wait, on the devices of clientIDs,
// whose groups allow no recorded terminal (recorded desktops only, or nothing together). This release reads them as
// nothing already, but a node of an earlier release reads a group of recorded desktops only as one of recorded
// terminals only, and lets them through: it may still run beside this one, or again after going back.
func (s *Manager) endTerminals(ctx context.Context, clientIDs []string) ([]Request, error) {
	var out []Request
	for ids := range slices.Chunk(clientIDs, DefaultListLimit) {
		ended, err := s.endTerminalsOn(ctx, ids)
		out = append(out, ended...)
		if err != nil {
			return out, err
		}
	}
	return out, nil
}

// endTerminalsOn is endTerminals for a few devices. All it lists ends, so what is beyond the limit is reached later.
func (s *Manager) endTerminalsOn(ctx context.Context, clientIDs []string) ([]Request, error) {
	var out []Request
	for _, state := range []string{StatePending, StateApproved} {
		list, err := s.o.Store.List(ctx, Filter{ClientIDs: clientIDs, Kind: KindRecordedTerminal, States: []string{state},
			Running: state == StateApproved, Limit: DefaultListLimit})
		if err != nil {
			return out, err
		}
		for _, r := range list {
			var (
				updated *Request
				action  = ActionCancel
			)
			if state == StatePending {
				updated, err = s.o.Store.Cancel(ctx, r.ID, SystemName)
			} else {
				action = ActionEnd
				updated, err = s.o.Store.End(ctx, r.ID, SystemName, EndRevoked)
			}
			if errors.Is(err, ErrConflict) {
				continue // decided or ended meanwhile
			}
			if err != nil {
				return out, err
			}
			s.audit(ctx, Event{Action: action, Request: *updated})
			out = append(out, *updated)
		}
	}
	return out, nil
}

func (s *Manager) audit(ctx context.Context, e Event) {
	if s.o.Audit != nil {
		s.o.Audit.Record(ctx, e)
	}
}

// DeviceStatus is a device the user sees that needs an approved request, with their running approval.
type DeviceStatus struct {
	ClientID   string `json:"client_id"`
	ClientName string `json:"client_name"`
	MaxMinutes int    `json:"max_minutes"`
	// RecordedTerminalOnly: approvals for the device are of recorded sessions only (the name is release 2's, when
	// they were of terminals only); RecordedKind says which: KindRecordedTerminal, KindRecordedDesktop,
	// KindRecordedSession, or KindNone when its groups allow nothing together.
	RecordedTerminalOnly bool       `json:"recorded_terminal_only"`
	RecordedKind         string     `json:"recorded_kind"`
	ApprovedUntil        *time.Time `json:"approved_until"`
	// Scope is "device", "service", a recorded kind (Service may name its SSH or RDP server), or "" without an
	// approval this release knows.
	Scope            string   `json:"scope"`
	Service          *Service `json:"service"`
	RequestID        string   `json:"request_id"`
	PendingRequestID string   `json:"pending_request_id"`
}

// Devices returns, of the devices the user sees (visible), those that need an approved request, with their
// running approval and pending request.
func (s *Manager) Devices(ctx context.Context, u *users.User, visible []*clientdata.Client) ([]DeviceStatus, error) {
	out := []DeviceStatus{}
	gating, err := s.o.Store.Gating(ctx, idsOf(visible))
	if err != nil || len(gating.Policies) == 0 {
		return out, err
	}
	groups, err := s.o.Groups.GetAll(ctx)
	if err != nil {
		return nil, err
	}
	mine, err := s.o.Store.List(ctx, Filter{RequestedBy: u.Username, States: []string{StatePending, StateApproved}})
	if err != nil {
		return nil, err
	}
	now := s.o.Now()
	var running []Grant // of every device, read once
	if !u.IsAdmin() {
		if running, err = s.o.Store.Running(ctx, u.Username, ""); err != nil {
			return nil, err
		}
	}
	for _, c := range visible {
		req := requiring(gating, c, groups)
		if len(req) == 0 {
			continue
		}
		d := DeviceStatus{ClientID: c.GetID(), ClientName: c.GetName(), MaxMinutes: maxOf(req)}
		if kind, restricted := RequiredKind(req); restricted {
			d.RecordedTerminalOnly, d.RecordedKind = true, cmp.Or(kind, KindNone)
		}
		if !u.IsAdmin() {
			rank := 0
			for _, g := range running {
				if g.ClientID != c.GetID() {
					continue
				}
				until := now.Add(g.Remaining)
				// the whole device, then a service, then recorded sessions, a desktop, a terminal; then the longest
				r := scopeRank(EffectiveKind(g.Kind, req), g.Service)
				if r > 0 && (r > rank || r == rank && until.After(*d.ApprovedUntil)) {
					rank = r
					d.ApprovedUntil, d.RequestID, d.Service = &until, g.ID, g.Service
					d.Scope = scopeName(EffectiveKind(g.Kind, req), g.Service)
				}
			}
			for _, r := range mine {
				if r.ClientID == c.GetID() && r.State == StatePending && now.Before(r.CreatedAt.Add(PendingFor)) {
					d.PendingRequestID = r.ID
					break
				}
			}
		}
		out = append(out, d)
	}
	return out, nil
}

// scopeRank orders what approvals let through, widest first (higher); 0 for a kind this release doesn't know, or
// that allows nothing on the device.
func scopeRank(kind string, service *Service) int {
	switch {
	case kind == KindDevice && service == nil:
		return 5
	case kind == KindDevice:
		return 4
	case kind == KindRecordedSession:
		return 3
	case kind == KindRecordedDesktop:
		return 2
	case kind == KindRecordedTerminal:
		return 1
	}
	return 0
}

// scopeName is DeviceStatus.Scope of an approval.
func scopeName(kind string, service *Service) string {
	switch {
	case IsRecordedKind(kind):
		return kind
	case service != nil:
		return "service"
	}
	return "device"
}

// emailOf returns the address to email u at, or "".
func emailOf(u *users.User) string {
	for _, a := range []string{u.Username, u.TwoFASendTo} {
		if strings.Contains(a, "@") {
			if parsed, err := mail.ParseAddress(a); err == nil && parsed.Address == a {
				return a
			}
		}
	}
	return ""
}

// describe says in l what r asks for: a noun phrase, the object of "access to" (and shown after a colon).
func describe(l i18n.Lang, r *Request, client *clientdata.Client) string {
	name := r.ClientID
	if client != nil {
		name = client.GetName()
	}
	switch {
	case IsRecordedKind(r.Kind) && r.Service != nil:
		switch r.Kind {
		case KindRecordedDesktop:
			return i18n.Sprintf(l, "a recorded remote desktop on the website (only) to %s on %s", r.Service, name)
		case KindRecordedSession:
			return i18n.Sprintf(l, "a recorded terminal in the browser or a recorded remote desktop on the website (only) to %s on %s", r.Service, name)
		}
		return i18n.Sprintf(l, "a recorded terminal in the browser (only) to %s on %s", r.Service, name)
	case IsRecordedKind(r.Kind):
		switch r.Kind {
		case KindRecordedDesktop:
			return i18n.Sprintf(l, "a recorded remote desktop on the website (only) on %s", name)
		case KindRecordedSession:
			return i18n.Sprintf(l, "a recorded terminal in the browser or a recorded remote desktop on the website (only) on %s", name)
		}
		return i18n.Sprintf(l, "a recorded terminal in the browser (only) on %s", name)
	case r.Service != nil:
		return i18n.Sprintf(l, "the service %s on %s", r.Service, name)
	}
	return i18n.Sprintf(l, "the device %s", name)
}

// linkBase is the web UI's address for the links in emails, "" when there is none.
func (s *Manager) linkBase(ctx context.Context) string {
	return strings.TrimRight(s.o.LinkBase(ctx), "/")
}

func requestLink(base string, r *Request) string { return base + "/access-requests/" + r.ID }

// lang is the language of an email to username, a member of the organization of ctx.
func (s *Manager) lang(ctx context.Context, username string) i18n.Lang {
	if s.o.Language == nil {
		return i18n.English
	}
	return s.o.Language(ctx, username).OrEnglish()
}

// mailApprovers emails everyone who may decide r, except the requester. The email has no secret: the link only
// opens the request, which needs a sign-in to decide.
// oneLine is s without control characters (line breaks among them): a device's name in a subject can't add a
// header.
func oneLine(s string) string {
	return strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f {
			return ' '
		}
		return r
	}, s)
}

func (s *Manager) mailApprovers(ctx context.Context, r *Request, client *clientdata.Client, policies []Policy) {
	if s.o.Notify == nil || s.o.Users == nil {
		return
	}
	all, err := s.o.Users.GetAll(ctx)
	if err != nil {
		s.o.Log.Errorf("access request %s: listing the approvers: %v", r.ID, err)
		return
	}
	base := s.linkBase(ctx)
	type email struct{ subject, body string }
	byLang := map[i18n.Lang]email{}
	for _, u := range all {
		if u.Username == r.RequestedBy || !mayApprove(u, policies) {
			continue
		}
		to := emailOf(u)
		if to == "" {
			continue
		}
		l := s.lang(ctx, u.Username)
		m, ok := byLang[l]
		if !ok {
			what := describe(l, r, client)
			m.subject = oneLine(i18n.Sprintf(l, "Access request: %s asks for %s", r.RequestedBy, what))
			// the reason stays out of the email (it may say more than an inbox should keep); the request shows it
			if base != "" {
				m.body = i18n.Sprintf(l, "%s asks for access to %s for %s.\n\n"+
					"To see why, and to approve or deny it, open %s and sign in to Procy in the browser. Nobody can decide it by replying to this email or by opening the link alone.\n"+
					"The request waits for 24 hours.\n", r.RequestedBy, what, duration(l, r.Minutes), requestLink(base, r))
			} else {
				m.body = i18n.Sprintf(l, "%s asks for access to %s for %s.\n\n"+
					"To see why, and to approve or deny it, open the Access requests page of Procy's web interface and sign in to Procy in the browser. Nobody can decide it by replying to this email or by opening the link alone.\n"+
					"The request waits for 24 hours.\n", r.RequestedBy, what, duration(l, r.Minutes))
			}
			byLang[l] = m
		}
		if err := s.o.Notify.Mail(context.WithoutCancel(ctx), to, m.subject, m.body); err != nil {
			s.o.Log.Errorf("access request %s: emailing an approver: %v", r.ID, err)
		}
	}
}

// mailRequester tells the requester of a decision.
func (s *Manager) mailRequester(ctx context.Context, r *Request, v *viewer) {
	if s.o.Notify == nil || s.o.Users == nil {
		return
	}
	all, err := s.o.Users.GetAll(ctx)
	if err != nil {
		s.o.Log.Errorf("access request %s: finding the requester: %v", r.ID, err)
		return
	}
	to := ""
	for _, u := range all {
		if u.Username == r.RequestedBy {
			to = emailOf(u)
		}
	}
	if to == "" {
		return
	}
	client, _ := v.client(r.ClientID)
	l := s.lang(ctx, r.RequestedBy)
	what := describe(l, r, client)
	var subject, body string
	if r.State == StateApproved {
		subject = i18n.Sprintf(l, "Access request approved: %s", what)
		body = i18n.Sprintf(l, "%s approved your access to %s until %s (%s). Open sessions end then.\n",
			r.DecidedBy, what, r.EndsAt.UTC().Format("2006-01-02 15:04 UTC"), duration(l, r.Minutes))
	} else {
		subject = i18n.Sprintf(l, "Access request denied: %s", what)
		body = i18n.Sprintf(l, "%s denied your access to %s.\n", r.DecidedBy, what)
	}
	if r.Comment != "" {
		body += "\n" + i18n.Sprintf(l, "Comment: %s", r.Comment) + "\n"
	}
	if base := s.linkBase(ctx); base != "" {
		body += "\n" + i18n.Sprintf(l, "Details: %s", requestLink(base, r)) + "\n"
	} else {
		body += "\n" + i18n.T(l, "Details: the Access requests page of Procy's web interface") + "\n"
	}
	if err := s.o.Notify.Mail(context.WithoutCancel(ctx), to, oneLine(subject), body); err != nil {
		s.o.Log.Errorf("access request %s: emailing the requester: %v", r.ID, err)
	}
}
