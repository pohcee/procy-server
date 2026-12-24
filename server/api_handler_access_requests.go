package chserver

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/mux"

	"github.com/pohcee/procy-server/server/accessrequests"
	"github.com/pohcee/procy-server/server/api"
	apierrors "github.com/pohcee/procy-server/server/api/errors"
	"github.com/pohcee/procy-server/server/api/jobs/schedule"
	"github.com/pohcee/procy-server/server/api/users"
	"github.com/pohcee/procy-server/server/auditlog"
	"github.com/pohcee/procy-server/server/bearer"
	"github.com/pohcee/procy-server/server/cgroups"
	"github.com/pohcee/procy-server/server/clients"
	"github.com/pohcee/procy-server/server/clients/clientdata"
	"github.com/pohcee/procy-server/server/dispatch"
	"github.com/pohcee/procy-server/server/notifications"
	"github.com/pohcee/procy-server/server/publicports"
	"github.com/pohcee/procy-server/server/routes"
	"github.com/pohcee/procy-server/server/vault"
	chshare "github.com/pohcee/procy-server/share"
	"github.com/pohcee/procy-server/share/refs"
	"github.com/pohcee/procy-server/share/tenant"
)

// Access requests (pohcee/procy#46): time-limited access that an organization's approvers grant, for the devices of
// client groups that need it. The decisions are in accessrequests.Manager; it is also the gate of every access check
// of the client service (clients.AccessGate). Here: the routes, the audit log, the emails and the schedules' guard.

// ApplicationClientAccessRequest is the audit log application of access requests.
const ApplicationClientAccessRequest = "client.access_request"

// accessRequestsSweepEvery is how often the ends of approvals are recorded, and old pending requests expired.
const accessRequestsSweepEvery = time.Minute

const paramAccessRequestID = "access_request_id"

// initAccessRequests makes the access requests manager on repos and makes it the client service's gate; without a
// store there are no access requests.
func (al *APIListener) initAccessRequests(repos *Repositories) {
	if repos == nil || repos.AccessRequests == nil {
		return
	}
	al.accessRequestsVersionCheck, _ = repos.PublicPorts.(publicports.NodesChecker)
	al.accessRequestsGrantCheck, _ = repos.AccessRequests.(devicesUngranted)
	var mailer accessrequests.Notifier
	if al.notificationsStorage != nil {
		mailer = accessRequestMailer{d: notifications.NewDispatcher(al.notificationsStorage)}
	}
	al.accessRequests = accessrequests.New(accessrequests.Options{
		Store:    repos.AccessRequests,
		Clients:  al.clientService,
		Groups:   al.clientGroupProvider,
		Users:    al.userService,
		Notify:   mailer,
		Audit:    accessRequestAudit{al: al},
		LinkBase: al.webUIBase,
		Language: al.languages.User,
		Now:      al.accessRequestsNow,
		Log:      al.Fork("access-requests"),
		Desktops: al.recordedDesktopsUnavailable,
	})
	g, ok := al.clientService.(interface{ SetAccessGate(clients.AccessGate) })
	if !ok {
		// never silently unchecked: without the gate, no access requests at all
		al.Errorf("access requests: off: the client service %T takes no access gate", al.clientService)
		al.accessRequests = nil
		return
	}
	g.SetAccessGate(al.accessRequests)
	if al.scheduleManager != nil {
		al.scheduleManager.SetRunGuard(al.scheduleRunGuard)
	}
}

// devicesUngranted is the Postgres store, which knows whether every device role may read the policies.
type devicesUngranted interface {
	DevicesUngranted(ctx context.Context) (bool, error)
}

// sweepAccessRequests ends requests by time (accessrequests.Manager.Sweep) and closes the public port tunnels of
// devices that need approved access requests: those open when the setting was turned on or the device joined the
// group, and any a device process started before it could read the setting.
//
// It also records which groups that need approval each device matches, and which no longer match by what they report
// (accessrequests.Manager.Reconcile: in the audit log and emailed to the administrators, once), and ends the
// approvals and requests of devices that no longer exist.
func (al *APIListener) sweepAccessRequests(ctx context.Context) error {
	err := al.accessRequests.Sweep(ctx)
	merr := al.reconcileAccessMembers(ctx)
	_, nerr := al.accessRequests.NarrowRequired(ctx) // after the memberships: devices that joined such a group
	_, gerr := al.accessRequests.EndGone(ctx)
	_, cerr := al.closeRefusedPublicTunnels(ctx, nil)
	msg, uerr := al.accessRequestsUnsafe(ctx)
	if msg != "" {
		al.warnAccessRequestsUnsafe(ctx, msg)
	}
	return errors.Join(err, merr, nerr, gerr, cerr, uerr)
}

// Audit log actions of the memberships that make gating stick (accessrequests/members.go).
const (
	// ActionAccessHeld: a device no longer matches a group that needs approval by what it reports, and still needs it.
	ActionAccessHeld = "hold"
	// ActionAccessRelease: an administrator released a held device.
	ActionAccessRelease = "release"
)

// heldAuditID is the ID of the audit log entries of a membership.
func heldAuditID(groupID, clientID string) string { return "member:" + groupID + "/" + clientID }

// reconcileAccessMembers is the sweep's part of the memberships: see sweepAccessRequests.
func (al *APIListener) reconcileAccessMembers(ctx context.Context) error {
	groups, err := al.clientGroupProvider.GetAll(ctx)
	if err != nil {
		return err
	}
	list := al.clientService.GetAll(ctx)
	left, err := al.accessRequests.Reconcile(ctx, list, groups)
	if len(left) == 0 {
		return err
	}
	names := make(map[string]string, len(list))
	byID := make(map[string]*clientdata.Client, len(list))
	for _, c := range list {
		names[c.GetID()], byID[c.GetID()] = c.GetName(), c
	}
	for _, m := range left {
		if !m.Audit {
			continue
		}
		detail := map[string]any{"group_id": m.GroupID, "since": m.Since, "left_at": m.LeftAt}
		if m.ViaAuth {
			detail["reason"] = "client_auth_id"
			detail["client_auth_id"] = m.ClientAuthID
		}
		if m.AuditCount == accessrequests.HeldAuditsPerDay {
			detail["note"] = "the last entry of today for this device and group"
		}
		entry := al.auditLog.Entry(ApplicationClientAccessRequest, ActionAccessHeld).WithContext(ctx).
			WithID(heldAuditID(m.GroupID, m.ClientID)).WithRequest(detail)
		if c := byID[m.ClientID]; c != nil {
			entry = entry.WithClient(c)
		}
		if entry != nil {
			entry.Username = accessrequests.SystemName
			entry.Save()
		}
	}
	al.accessRequests.MailHeld(ctx, left, names)
	return err
}

// accessRequestsUnsafeEvery is how often the same warning of accessRequestsUnsafe is logged for an organization.
const accessRequestsUnsafeEvery = time.Hour

// accessRequestsWarned is when each organization was last warned of (tenant.ID → time.Time).
var accessRequestsWarned sync.Map

func (al *APIListener) warnAccessRequestsUnsafe(ctx context.Context, msg string) {
	tid, _ := tenant.FromContext(ctx)
	now := time.Now()
	if last, ok := accessRequestsWarned.Load(tid); ok && now.Sub(last.(time.Time)) < accessRequestsUnsafeEvery {
		return
	}
	accessRequestsWarned.Store(tid, now)
	al.Errorf("ACCESS REQUESTS MAY NOT BE ENFORCED EVERYWHERE in organization %q: %s", tid, msg)
}

// accessRequestsUnsafe tells, when the organization of ctx has the setting on, whether something that was checked
// when it was turned on isn't so any more: a node of an earlier release runs (it doesn't check approvals), or the
// device role may not read the setting (its device processes don't refuse public ports). "" when all is well.
func (al *APIListener) accessRequestsUnsafe(ctx context.Context) (string, error) {
	nc, gc := al.accessRequestsVersionCheck, al.accessRequestsGrantCheck
	if nc == nil && gc == nil {
		return "", nil
	}
	policies, err := al.accessRequests.Policies(ctx)
	if err != nil || len(policies) == 0 {
		return "", err
	}
	if nc != nil {
		updating, err := nc.NodesUpdating(ctx, chshare.BuildVersion)
		if err != nil {
			return "", err
		}
		if updating {
			return "a server of an earlier release runs, which may not check them as this release does: update it", nil
		}
	}
	if gc != nil {
		ungranted, err := gc.DevicesUngranted(ctx)
		if err != nil {
			return "", err
		}
		if ungranted {
			return "the device processes may not read the setting, so they don't refuse public ports: grant it with rportd migrate --grant-device-to ROLE", nil
		}
	}
	return "", nil
}

// closeRefusedPublicTunnels closes, through the dispatcher (on whichever node holds each device), the public port
// tunnels of the devices of the organization of ctx that need approved access requests, and returns them. Each it
// closes is in the audit log (client.tunnel delete, reason access_requests).
//
// before, when set, is what openPublicTunnels listed before the change of the setting that this closes for. This
// process's list of the tunnels of devices other nodes hold may be behind, or lose one for a moment, as those nodes
// report; so the tunnels of before are closed too, by ID (the dispatcher finds the node that holds the device), for
// the devices that need approval now, and those not found any more (closed since) are returned with the ones closed
// here.
func (al *APIListener) closeRefusedPublicTunnels(ctx context.Context, before map[string]closedPublicTunnel) ([]closedPublicTunnel, error) {
	closed := []closedPublicTunnel{}
	gating, err := al.accessRequests.GatingAll(ctx)
	if err != nil || len(gating.Policies) == 0 || al.dispatcher == nil {
		return closed, err
	}
	groups, err := al.clientGroupProvider.GetAll(ctx)
	if err != nil {
		return closed, err
	}
	tried := map[string]bool{}
	closeOne := func(c *clientdata.Client, t closedPublicTunnel) {
		key := t.ClientID + "/" + t.TunnelID
		if tried[key] {
			return
		}
		tried[key] = true
		err := al.dispatcher.CloseTunnel(ctx, t.ClientID, t.TunnelID, true)
		switch {
		case err == nil:
			al.auditLog.Entry(auditlog.ApplicationClientTunnel, auditlog.ActionDelete).WithContext(ctx).WithClient(c).
				WithID(t.TunnelID).WithRequest(map[string]string{"reason": "access_requests"}).Save()
			closed = append(closed, t)
		case errors.Is(err, dispatch.ErrTunnelNotFound):
			if _, ok := before[key]; ok { // open before the change, closed since
				closed = append(closed, t)
			}
		case errors.Is(err, context.Canceled):
		default:
			al.Debugf("access requests: closing tunnel %s of %s: %v", t.TunnelID, t.ClientID, err)
		}
	}
	had := map[string]bool{} // the devices of before
	for _, t := range before {
		had[t.ClientID] = true
	}
	refused := map[string]*clientdata.Client{}
	for _, c := range al.clientService.GetAll(ctx) {
		// a device connected before may look disconnected here for a moment: its node closes what is open
		if !(c.IsConnected() || had[c.GetID()]) || !accessrequests.Requires(gating, c, groups) {
			continue
		}
		refused[c.GetID()] = c
		for _, t := range c.GetTunnels() {
			port, _ := strconv.Atoi(t.Remote.LocalPort)
			closeOne(c, closedPublicTunnel{ClientID: c.GetID(), ClientName: c.GetName(), TunnelID: t.ID, Port: port})
		}
	}
	keys := make([]string, 0, len(before))
	for key := range before {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		if t := before[key]; refused[t.ClientID] != nil {
			closeOne(refused[t.ClientID], t)
		}
	}
	return closed, nil
}

// openPublicTunnels lists the public port tunnels of the connected devices of the organization of ctx (by client
// ID/tunnel ID), for closeRefusedPublicTunnels after a change of the setting.
func (al *APIListener) openPublicTunnels(ctx context.Context) map[string]closedPublicTunnel {
	out := map[string]closedPublicTunnel{}
	for _, c := range al.clientService.GetAll(ctx) {
		if !c.IsConnected() {
			continue
		}
		for _, t := range c.GetTunnels() {
			port, _ := strconv.Atoi(t.Remote.LocalPort)
			out[c.GetID()+"/"+t.ID] = closedPublicTunnel{ClientID: c.GetID(), ClientName: c.GetName(), TunnelID: t.ID, Port: port}
		}
	}
	return out
}

// webUIBase is the address of the web UI for links in emails: [signup] public_url, else [api] base_url.
func (al *APIListener) webUIBase(context.Context) string {
	if u := al.config.Signup.PublicURL; u != "" {
		return u
	}
	return al.config.API.BaseURL
}

// accessRequestMailer sends the emails of access requests through the server's notifications ([smtp]).
type accessRequestMailer struct {
	d notifications.Dispatcher
}

func (m accessRequestMailer) Mail(ctx context.Context, to, subject, body string) error {
	_, err := m.d.Dispatch(ctx, refs.GenerateIdentifiable("access_request"), notifications.NotificationData{
		Target:      string(notifications.TargetMail),
		Recipients:  []string{to},
		Subject:     subject,
		Content:     body,
		ContentType: notifications.ContentTypeTextPlain,
	})
	return err
}

// accessRequestAudit records the events of access requests in the audit log.
type accessRequestAudit struct{ al *APIListener }

// accessRequestEntry is what the audit log keeps of a request.
type accessRequestEntry struct {
	RequestedBy string                  `json:"requested_by"`
	Kind        string                  `json:"kind"`
	Service     *accessrequests.Service `json:"service"`
	Reason      string                  `json:"reason"`
	Minutes     int                     `json:"minutes"`
	State       string                  `json:"state"`
	DecidedBy   string                  `json:"decided_by,omitempty"`
	Comment     string                  `json:"comment,omitempty"`
	EndsAt      *time.Time              `json:"ends_at,omitempty"`
	EndedAt     *time.Time              `json:"ended_at,omitempty"`
	EndReason   string                  `json:"end_reason,omitempty"`
}

func (a accessRequestAudit) Record(ctx context.Context, e accessrequests.Event) {
	r := e.Request
	entry := a.al.auditLog.Entry(ApplicationClientAccessRequest, e.Action).WithContext(ctx).WithID(r.ID).WithClientID(r.ClientID).
		WithRequest(accessRequestEntry{RequestedBy: r.RequestedBy, Kind: r.Kind, Service: r.Service, Reason: r.Reason, Minutes: r.Minutes,
			State: r.State, DecidedBy: r.DecidedBy, Comment: r.Comment, EndsAt: r.EndsAt, EndedAt: r.EndedAt, EndReason: r.EndReason})
	if entry == nil {
		return
	}
	entry.Username, entry.RemoteIP = e.Username, e.RemoteIP
	if entry.Username == "" { // the server: an approval that ran out, a request nobody decided
		entry.Username = accessrequests.SystemName
	}
	entry.Save()
}

// scheduleRunGuard refuses a scheduled run of a user who isn't an administrator on a device that needs an approved
// access request: a schedule outlives every approval. A device may have joined such a group after the schedule was
// made, so this is checked at each run.
func (al *APIListener) scheduleRunGuard(ctx context.Context, s *schedule.Schedule) error {
	policies, err := al.accessRequests.Policies(ctx)
	if err != nil || len(policies) == 0 {
		return err
	}
	var creator *users.User
	if u, err := al.userService.GetByUsername(ctx, s.CreatedBy); err == nil && u != nil {
		creator = u
	}
	if creator != nil && creator.IsAdmin() {
		return nil
	}
	targets, err := al.scheduleTargets(ctx, s)
	if err != nil {
		return err
	}
	groups, err := al.clientGroupProvider.GetAll(ctx)
	if err != nil {
		return err
	}
	if creator == nil { // a user who is gone: none of their schedules may use such devices
		creator = &users.User{Username: s.CreatedBy}
	}
	for _, c := range targets {
		if _, err := al.accessRequests.Allow(ctx, creator, c, groups, clients.Use{Kind: clients.UseSchedule}); err != nil {
			return err
		}
	}
	return nil
}

func (al *APIListener) scheduleTargets(ctx context.Context, s *schedule.Schedule) ([]*clientdata.Client, error) {
	if s.Details.ClientTags != nil && len(s.Details.ClientTags.Tags) > 0 {
		return al.targets().ByTag(ctx, s.Details.ClientTags)
	}
	list, _, err := al.targets().Ordered(ctx, s.Details.ClientIDs, s.Details.GroupIDs)
	return list, err
}

// guardPublicPorts refuses a public port tunnel to a device that needs approved access requests, for everyone
// (administrators too): a public port is guarded only by its ACL and can't check an approval. The device process
// refuses it again (clients.PortGuard); this answers early, with the reason.
func (al *APIListener) guardPublicPorts(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if al.accessRequests == nil || al.insecureForTests {
			next.ServeHTTP(w, r)
			return
		}
		if err := al.accessRequests.RefusePublicPort(r.Context(), mux.Vars(r)[routes.ParamClientID]); err != nil {
			al.jsonError(w, err)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (al *APIListener) addAccessRequestRoutes(secureAPI, adminOnly *mux.Router) {
	if al.accessRequests == nil {
		return
	}
	const one = "/access-requests/{" + paramAccessRequestID + "}"
	secureAPI.HandleFunc("/access-requests/policies", al.handleGetAccessPolicies).Methods(http.MethodGet)
	adminOnly.HandleFunc("/access-requests/policies/{"+routes.ParamGroupID+"}", al.handlePutAccessPolicy).Methods(http.MethodPut)
	adminOnly.HandleFunc("/access-requests/policies/{"+routes.ParamGroupID+"}", al.handleDeleteAccessPolicy).Methods(http.MethodDelete)
	secureAPI.HandleFunc("/access-requests/devices", al.handleGetAccessDevices).Methods(http.MethodGet)
	secureAPI.HandleFunc("/access-requests/kinds", al.handleGetAccessKinds).Methods(http.MethodGet)
	secureAPI.Handle("/access-requests/doors", al.wrapAdminAccessMiddleware(http.HandlerFunc(al.handleGetAccessDoors))).Methods(http.MethodGet)
	secureAPI.Handle("/access-requests/held", al.wrapAdminAccessMiddleware(http.HandlerFunc(al.handleGetAccessHeld))).Methods(http.MethodGet)
	secureAPI.Handle("/access-requests/held/{"+routes.ParamGroupID+"}/{"+routes.ParamClientID+"}/release",
		al.wrapAdminAccessMiddleware(http.HandlerFunc(al.handleReleaseAccessHeld))).Methods(http.MethodPost)
	secureAPI.HandleFunc("/access-requests", al.handleListAccessRequests).Methods(http.MethodGet)
	secureAPI.HandleFunc("/access-requests", al.handlePostAccessRequest).Methods(http.MethodPost)
	secureAPI.HandleFunc(one, al.handleGetAccessRequest).Methods(http.MethodGet)
	secureAPI.HandleFunc(one+"/approve", al.handleDecideAccessRequest(true)).Methods(http.MethodPost)
	secureAPI.HandleFunc(one+"/deny", al.handleDecideAccessRequest(false)).Methods(http.MethodPost)
	secureAPI.HandleFunc(one+"/end", al.handleEndAccessRequest).Methods(http.MethodPost)
}

// actor is the person of req: signed in only with the token of a sign-in session (not an API token, not a password
// sent with the request).
func (al *APIListener) actor(req *http.Request) (accessrequests.Actor, error) {
	u, err := al.getUserModelForAuth(req.Context())
	if err != nil {
		return accessrequests.Actor{}, err
	}
	a := accessrequests.Actor{User: u, RemoteIP: chshare.RemoteIP(req)}
	if _, _, basic := req.BasicAuth(); !basic {
		if tok, ok := bearer.GetBearerToken(req); ok {
			parsed, err := bearer.ParseToken(tok, al.config.API.JWTSecret)
			// a procy login token isn't a sign-in on the website: it lives for weeks on a computer
			a.SignedIn = err == nil && parsed.AppClaims.Username == u.Username && parsed.AppClaims.Web
		}
	}
	return a, nil
}

// publicPolicy is a policy as members who aren't administrators see it: which groups, and for how long at most;
// not who decides or who set it.
type publicPolicy struct {
	GroupID              string `json:"group_id"`
	MaxMinutes           int    `json:"max_minutes"`
	RecordedTerminalOnly bool   `json:"recorded_terminal_only"`
	RecordedKind         string `json:"recorded_kind"`
}

func (al *APIListener) handleGetAccessPolicies(w http.ResponseWriter, req *http.Request) {
	user, err := al.getUserModelForAuth(req.Context())
	if err != nil {
		al.jsonError(w, err)
		return
	}
	list, err := al.accessRequests.Policies(req.Context())
	if err != nil {
		al.jsonError(w, err)
		return
	}
	if user.IsAdmin() {
		al.writeJSONResponse(w, http.StatusOK, api.NewSuccessPayload(list))
		return
	}
	out := make([]publicPolicy, 0, len(list))
	for _, p := range list {
		out = append(out, publicPolicy{GroupID: p.GroupID, MaxMinutes: p.MaxMinutes, RecordedTerminalOnly: p.RecordedTerminalOnly,
			RecordedKind: p.Recorded()})
	}
	al.writeJSONResponse(w, http.StatusOK, api.NewSuccessPayload(out))
}

// closedPublicTunnel is a public port tunnel closed because its device needs approved access requests.
type closedPublicTunnel struct {
	ClientID   string `json:"client_id"`
	ClientName string `json:"client_name"`
	TunnelID   string `json:"tunnel_id"`
	Port       int    `json:"port"`
}

type accessPolicyInput struct {
	ApproverGroup string `json:"approver_group"`
	MaxMinutes    int    `json:"max_minutes"`
	// RecordedTerminalOnly left out (a client of 0.35) keeps the stored value, off for a new policy
	RecordedTerminalOnly *bool `json:"recorded_terminal_only"`
	// RecordedKind ("" none, or a recorded kind) sets both; left out (a client of an earlier release), a policy that stays on keeps
	// its kind, and one turned on is of recorded terminals
	RecordedKind *string `json:"recorded_kind"`
}

// policyOf is the policy that in sets, with what it leaves as stored (accessrequests.Policy.KeepRecorded, KeepKind).
func policyOf(in accessPolicyInput) (accessrequests.Policy, error) {
	p := accessrequests.Policy{ApproverGroup: in.ApproverGroup, MaxMinutes: in.MaxMinutes}
	switch {
	case in.RecordedKind != nil:
		kind := *in.RecordedKind
		if kind != "" && !accessrequests.IsRecordedKind(kind) {
			return p, apierrors.APIError{HTTPStatus: http.StatusBadRequest, Message: fmt.Sprintf(
				"recorded_kind is \"\", %q, %q or %q.", accessrequests.KindRecordedTerminal, accessrequests.KindRecordedDesktop,
				accessrequests.KindRecordedSession)}
		}
		if in.RecordedTerminalOnly != nil && *in.RecordedTerminalOnly != (kind != "") {
			return p, apierrors.APIError{HTTPStatus: http.StatusBadRequest,
				Message: "recorded_terminal_only and recorded_kind say different things: give recorded_kind alone."}
		}
		p.RecordedTerminalOnly, p.RecordedKind = kind != "", kind
	case in.RecordedTerminalOnly != nil:
		p.RecordedTerminalOnly, p.KeepKind = *in.RecordedTerminalOnly, true
	default:
		p.KeepRecorded = true
	}
	return p, nil
}

func (al *APIListener) handlePutAccessPolicy(w http.ResponseWriter, req *http.Request) {
	ctx := req.Context()
	groupID := mux.Vars(req)[routes.ParamGroupID]
	var in accessPolicyInput
	if err := parseRequestBody(req.Body, &in); err != nil {
		al.jsonError(w, err)
		return
	}
	user, err := al.getUserModelForAuth(ctx)
	if err != nil {
		al.jsonError(w, err)
		return
	}
	groups, err := al.clientGroupProvider.GetAll(ctx)
	if err != nil {
		al.jsonError(w, err)
		return
	}
	var group *cgroups.ClientGroup
	for _, g := range groups {
		if g.ID == groupID {
			group = g
		}
	}
	if group == nil {
		al.jsonErrorResponseWithTitle(w, http.StatusNotFound, "There is no such client group.")
		return
	}
	if g := strings.TrimSpace(in.ApproverGroup); g != "" {
		if err := al.userService.ExistGroups(ctx, []string{g}); err != nil {
			al.jsonErrorResponseWithTitle(w, http.StatusBadRequest, fmt.Sprintf("There is no user group %q.", g))
			return
		}
	}
	if nc := al.accessRequestsVersionCheck; nc != nil {
		// a node of an earlier release wouldn't check approvals
		updating, err := nc.NodesUpdating(ctx, chshare.BuildVersion)
		if err != nil {
			al.jsonError(w, err)
			return
		}
		if updating {
			al.jsonErrorResponseWithErrCode(w, http.StatusConflict, accessrequests.ErrCodeNodesUpdating,
				"Some servers of this installation still run an earlier release, which may not check access requests as this one does. Try again when all are updated.")
			return
		}
	}
	if gc := al.accessRequestsGrantCheck; gc != nil {
		// a device role that can't read the setting wouldn't refuse public ports
		ungranted, err := gc.DevicesUngranted(ctx)
		if err != nil {
			al.jsonError(w, err)
			return
		}
		if ungranted {
			al.jsonErrorResponseWithErrCode(w, http.StatusConflict, accessrequests.ErrCodeNodesUpdating,
				"The device processes of this installation may not read this setting yet. Grant it with rportd migrate --grant-device-to ROLE, then try again.")
			return
		}
	}
	asked, err := policyOf(in)
	if err != nil {
		al.jsonError(w, err)
		return
	}
	if accessrequests.HasDesktop(asked.RecordedKind) {
		// nobody chooses recorded desktops while they can't be recorded; a group of them before keeps them
		stored, err := al.accessRequests.Policies(ctx)
		if err != nil {
			al.jsonError(w, err)
			return
		}
		was := ""
		for _, sp := range stored {
			if sp.GroupID == groupID {
				was = sp.Recorded()
			}
		}
		if was != asked.RecordedKind {
			if why := al.accessRequests.DesktopsUnavailable(ctx); why != "" {
				al.jsonErrorResponseWithErrCode(w, http.StatusConflict, errCodeDesktopRecordingUnavailable, why)
				return
			}
		}
	}
	asked.GroupID, asked.UpdatedBy = groupID, user.Username
	// the tunnels open before: the devices' nodes may close those of the group's devices before this process does
	before := al.openPublicTunnels(ctx)
	p, err := al.accessRequests.SetPolicy(ctx, asked)
	if err != nil {
		al.jsonError(w, err)
		return
	}
	al.auditLog.Entry(ApplicationClientAccessRequest, auditlog.ActionUpdate).WithHTTPRequest(req).WithID("policy:" + groupID).
		WithRequest(p).Save()
	// the devices that match now are held from now on (the sweep would within a minute)
	if err := al.accessRequests.NoteMatching(ctx, al.clientService.GetAll(ctx), groups); err != nil {
		al.Errorf("access requests: recording the devices of the group: %v", err)
	}
	// the requests of the device that wait or run on the group's devices become of recorded sessions, in the data
	// (the sweep would within a minute)
	if _, err := al.accessRequests.NarrowRequired(ctx); err != nil {
		al.Errorf("access requests: narrowing to recorded sessions: %v", err)
	}

	// public ports to the group's devices are closed now (the sweep would within a minute)
	closed, err := al.closeRefusedPublicTunnels(ctx, before)
	if err != nil {
		al.Errorf("access requests: closing public ports: %v", err)
	}
	into, err := al.doorsIntoGatedDevices(ctx)
	if err != nil {
		al.Errorf("access requests: listing doors into devices: %v", err)
	}
	al.writeJSONResponse(w, http.StatusOK, api.NewSuccessPayload(map[string]any{"policy": p, "closed_public_tunnels": closed,
		"doors_into_devices": into}))
}

// kindsReady answers 409 ERR_CODE_NODES_UPDATING, and returns false, while a node of an earlier release runs: it
// would read an approval of a kind it doesn't know as nothing (the storage keeps it so), but it also ignores or
// misreads a policy of recorded sessions. So nothing but device approvals is asked for, approved or required until
// every node runs this release.
func (al *APIListener) kindsReady(w http.ResponseWriter, req *http.Request) bool {
	nc := al.accessRequestsVersionCheck
	if nc == nil {
		return true
	}
	updating, err := nc.NodesUpdating(req.Context(), chshare.BuildVersion)
	if err != nil {
		al.jsonError(w, err)
		return false
	}
	if updating {
		al.jsonErrorResponseWithErrCode(w, http.StatusConflict, publicports.ErrCodeNodesUpdating,
			msgKindsUpdating)
		return false
	}
	return true
}

// heldDevice is a device held in a group that needs approval after it stopped matching it.
type heldDevice struct {
	GroupID    string     `json:"group_id"`
	ClientID   string     `json:"client_id"`
	ClientName string     `json:"client_name"` // "": the device no longer exists
	Since      time.Time  `json:"since"`
	LeftAt     *time.Time `json:"left_at"`
	ViaAuth    bool       `json:"via_auth"` // held by the credential of a device held in the group
	// ClientAuthID is the credential it was held with (administrators release those of one credential together)
	ClientAuthID string `json:"client_auth_id"`
}

func (al *APIListener) handleGetAccessHeld(w http.ResponseWriter, req *http.Request) {
	ctx := req.Context()
	held, err := al.accessRequests.Held(ctx)
	if err != nil {
		al.jsonError(w, err)
		return
	}
	out := make([]heldDevice, 0, len(held))
	for _, m := range held {
		c, err := al.clientService.GetByID(ctx, m.ClientID)
		if err != nil {
			al.jsonError(w, err)
			return
		}
		h := heldDevice{GroupID: m.GroupID, ClientID: m.ClientID, Since: m.Since, LeftAt: m.LeftAt, ViaAuth: m.ViaAuth,
			ClientAuthID: m.ClientAuthID}
		if c != nil {
			h.ClientName = c.GetName()
		}
		out = append(out, h)
	}
	al.writeJSONResponse(w, http.StatusOK, api.NewSuccessPayload(out))
}

func (al *APIListener) handleReleaseAccessHeld(w http.ResponseWriter, req *http.Request) {
	ctx := req.Context()
	vars := mux.Vars(req)
	groupID, clientID := vars[routes.ParamGroupID], vars[routes.ParamClientID]
	c, err := al.clientService.GetByID(ctx, clientID)
	if err != nil {
		al.jsonError(w, err)
		return
	}
	groups, err := al.clientGroupProvider.GetAll(ctx)
	if err != nil {
		al.jsonError(w, err)
		return
	}
	if err := al.accessRequests.Release(ctx, groupID, clientID, c, groups); err != nil {
		al.jsonError(w, err)
		return
	}
	entry := al.auditLog.Entry(ApplicationClientAccessRequest, ActionAccessRelease).WithHTTPRequest(req).
		WithID(heldAuditID(groupID, clientID)).WithRequest(map[string]string{"group_id": groupID})
	if c != nil {
		entry = entry.WithClient(c)
	} else {
		entry = entry.WithClientID(clientID)
	}
	entry.Save()
	w.WriteHeader(http.StatusNoContent)
}

// doorInto is a door (a tunnel between devices) with an exit that is a device that needs an approved access request:
// the door keeps working, as administrators made it, but whoever reaches its entry reaches a service through the
// device without a request. With failover a door has several exits; any of them counts, the first or a further one.
type doorInto struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// ExitClientID is the first of ExitClientIDs, for clients that know one exit only.
	ExitClientID string `json:"exit_client_id"`
	// ExitClientIDs are the exits of the door that need approval, in the door's order.
	ExitClientIDs []string `json:"exit_client_ids"`
}

// doorsIntoGatedDevices lists the doors with an exit device, first or further, that needs an approved access request.
func (al *APIListener) doorsIntoGatedDevices(ctx context.Context) ([]doorInto, error) {
	out := []doorInto{}
	if al.doors == nil || al.accessRequests == nil {
		return out, nil
	}
	list, err := al.doors.store.List(ctx)
	if err != nil {
		return out, err
	}
	required := map[string]bool{}
	for _, d := range list {
		var gated []string
		for _, exit := range d.Exits() {
			need, seen := required[exit]
			if !seen {
				need, err = al.accessRequests.Required(ctx, exit)
				if err != nil && !isNotFound(err) {
					return out, err
				}
				required[exit] = need
			}
			if need {
				gated = append(gated, exit)
			}
		}
		if len(gated) > 0 {
			out = append(out, doorInto{ID: d.ID, Name: d.Name, ExitClientID: gated[0], ExitClientIDs: gated})
		}
	}
	return out, nil
}

func isNotFound(err error) bool {
	var ae apierrors.APIError
	return errors.As(err, &ae) && ae.HTTPStatus == http.StatusNotFound
}

func (al *APIListener) handleGetAccessDoors(w http.ResponseWriter, req *http.Request) {
	into, err := al.doorsIntoGatedDevices(req.Context())
	if err != nil {
		al.jsonError(w, err)
		return
	}
	al.writeJSONResponse(w, http.StatusOK, api.NewSuccessPayload(into))
}

func (al *APIListener) handleDeleteAccessPolicy(w http.ResponseWriter, req *http.Request) {
	groupID := mux.Vars(req)[routes.ParamGroupID]
	found, err := al.accessRequests.DeletePolicy(req.Context(), groupID)
	if err != nil {
		al.jsonError(w, err)
		return
	}
	if !found {
		al.jsonErrorResponseWithTitle(w, http.StatusNotFound, "The client group doesn't need access requests.")
		return
	}
	al.auditLog.Entry(ApplicationClientAccessRequest, auditlog.ActionDelete).WithHTTPRequest(req).WithID("policy:" + groupID).Save()
	w.WriteHeader(http.StatusNoContent)
}

func (al *APIListener) handleGetAccessDevices(w http.ResponseWriter, req *http.Request) {
	ctx := req.Context()
	user, err := al.getUserModelForAuth(ctx)
	if err != nil {
		al.jsonError(w, err)
		return
	}
	groups, err := al.clientGroupProvider.GetAll(ctx)
	if err != nil {
		al.jsonError(w, err)
		return
	}
	list, err := al.accessRequests.Devices(ctx, user, al.clientService.GetUserClients(ctx, groups, user))
	if err != nil {
		al.jsonError(w, err)
		return
	}
	al.writeJSONResponse(w, http.StatusOK, api.NewSuccessPayload(list))
}

func (al *APIListener) handleListAccessRequests(w http.ResponseWriter, req *http.Request) {
	user, err := al.getUserModelForAuth(req.Context())
	if err != nil {
		al.jsonError(w, err)
		return
	}
	list, err := al.accessRequests.List(req.Context(), user, req.URL.Query().Get("state"))
	if err != nil {
		al.jsonError(w, err)
		return
	}
	al.writeJSONResponse(w, http.StatusOK, api.NewSuccessPayload(list))
}

func (al *APIListener) handleGetAccessRequest(w http.ResponseWriter, req *http.Request) {
	user, err := al.getUserModelForAuth(req.Context())
	if err != nil {
		al.jsonError(w, err)
		return
	}
	v, err := al.accessRequests.Get(req.Context(), user, mux.Vars(req)[paramAccessRequestID])
	if err != nil {
		al.jsonError(w, err)
		return
	}
	al.writeJSONResponse(w, http.StatusOK, api.NewSuccessPayload(v))
}

func (al *APIListener) handlePostAccessRequest(w http.ResponseWriter, req *http.Request) {
	ctx := req.Context()
	var in accessrequests.Ask
	if err := parseRequestBody(req.Body, &in); err != nil {
		al.jsonError(w, err)
		return
	}
	a, err := al.actor(req)
	if err != nil {
		al.jsonError(w, err)
		return
	}
	groups, err := al.clientGroupProvider.GetAll(ctx)
	if err != nil {
		al.jsonError(w, err)
		return
	}
	// only a person with access through their groups may ask
	if err := al.clientService.CheckClientVisible(ctx, in.ClientID, a.User, groups); err != nil {
		al.jsonErrorResponseWithTitle(w, http.StatusNotFound, "There is no such device, or you don't have access to it.")
		return
	}
	if in.Kind != "" && in.Kind != accessrequests.KindDevice && !al.kindsReady(w, req) {
		return
	}
	r, err := al.accessRequests.Ask(ctx, a, in)
	if err != nil {
		al.jsonError(w, err)
		return
	}
	v, err := al.accessRequests.Get(ctx, a.User, r.ID)
	if err != nil {
		al.jsonError(w, err)
		return
	}
	al.writeJSONResponse(w, http.StatusCreated, api.NewSuccessPayload(v))
}

type accessDecisionInput struct {
	Minutes int    `json:"minutes"`
	Comment string `json:"comment"`
	// Kind narrows the approval of a device request to a recorded kind, or of recorded sessions to a part ("": as
	// asked).
	Kind string `json:"kind"`
	// DetailsHash: the details of an agent's request the page showed (agentaccess.RequestDetails)
	DetailsHash string `json:"details_hash"`
}

func (al *APIListener) handleDecideAccessRequest(approve bool) http.HandlerFunc {
	return func(w http.ResponseWriter, req *http.Request) {
		var in accessDecisionInput
		if req.ContentLength != 0 {
			if err := parseRequestBody(req.Body, &in); err != nil {
				al.jsonError(w, err)
				return
			}
		}
		a, err := al.actor(req)
		if err != nil {
			al.jsonError(w, err)
			return
		}
		if approve && in.Kind != "" && in.Kind != accessrequests.KindDevice && !al.kindsReady(w, req) {
			return
		}
		id := mux.Vars(req)[paramAccessRequestID]
		if approve {
			if err := al.checkAgentApproval(req.Context(), a.User, id, in.DetailsHash); err != nil {
				al.jsonError(w, err)
				return
			}
		}
		v, err := al.accessRequests.Decide(req.Context(), a, id,
			accessrequests.Decision{Approve: approve, Minutes: in.Minutes, Comment: in.Comment, Kind: in.Kind})
		if err != nil {
			al.jsonError(w, err)
			return
		}
		if !approve {
			al.agentRequestDenied(req.Context(), v)
		}
		al.writeJSONResponse(w, http.StatusOK, api.NewSuccessPayload(v))
	}
}

func (al *APIListener) handleEndAccessRequest(w http.ResponseWriter, req *http.Request) {
	a, err := al.actor(req)
	if err != nil {
		al.jsonError(w, err)
		return
	}
	v, err := al.accessRequests.End(req.Context(), a, mux.Vars(req)[paramAccessRequestID])
	if err != nil {
		al.jsonError(w, err)
		return
	}
	al.writeJSONResponse(w, http.StatusOK, api.NewSuccessPayload(v))
}

// vaultRefused returns which of the devices clientIDs user may not have the vault values of: a device that needs an
// approved access request without their approval of the whole device, and, while the organization has the setting
// on for any group, a device that no longer exists (who could approve it?): those are for administrators. names are
// the devices' names, by ID.
func (al *APIListener) vaultRefused(ctx context.Context, user *users.User, clientIDs []string) (refused map[string]bool, names map[string]string, err error) {
	refused, names = map[string]bool{}, map[string]string{}
	if al.accessRequests == nil || user.IsAdmin() || len(clientIDs) == 0 {
		return refused, names, nil
	}
	var list []*clientdata.Client
	var gone []string
	for _, id := range clientIDs {
		c, err := al.clientService.GetByID(ctx, id)
		if err != nil {
			return nil, nil, err
		}
		if c == nil {
			gone = append(gone, id)
			names[id] = id
			continue
		}
		names[id] = c.GetName()
		list = append(list, c)
	}
	if len(gone) > 0 {
		policies, err := al.accessRequests.Policies(ctx)
		if err != nil {
			return nil, nil, err
		}
		for _, id := range gone {
			if len(policies) == 0 {
				break
			}
			// only a device access requests knew of (a membership or a request): the vault values of other
			// devices that are gone are as before
			known, err := al.accessRequests.ClientKnown(ctx, id)
			if err != nil {
				return nil, nil, err
			}
			refused[id] = known
		}
	}
	if len(list) == 0 {
		return refused, names, nil
	}
	groups, err := al.clientGroupProvider.GetAll(ctx)
	if err != nil {
		return nil, nil, err
	}
	r, err := al.accessRequests.Refused(ctx, user, list, groups)
	if err != nil {
		return nil, nil, err
	}
	for id, v := range r {
		refused[id] = refused[id] || v
	}
	return refused, names, nil
}

// vaultDeviceAllowed refuses a value kept in the vault for a device that needs an approved access request to someone
// who isn't an administrator without an approval of the whole device: the values are the device's (its passwords).
// See vaultRefused.
func (al *APIListener) vaultDeviceAllowed(ctx context.Context, user *users.User, clientID string) error {
	if clientID == "" {
		return nil
	}
	refused, names, err := al.vaultRefused(ctx, user, []string{clientID})
	if err != nil {
		return err
	}
	if refused[clientID] {
		return accessrequests.Refusal(fmt.Sprintf("The device %s needs an approved access request of the whole device for its values in the vault.", names[clientID]))
	}
	return nil
}

// vaultValuesAllowed leaves out of items the values of devices vaultRefused refuses.
func (al *APIListener) vaultValuesAllowed(ctx context.Context, items []vault.ValueKey) ([]vault.ValueKey, error) {
	if al.accessRequests == nil {
		return items, nil
	}
	user, err := al.getUserModelForAuth(ctx)
	if err != nil {
		return nil, err
	}
	var ids []string
	seen := map[string]bool{}
	for _, it := range items {
		if it.ClientID != "" && !seen[it.ClientID] {
			seen[it.ClientID] = true
			ids = append(ids, it.ClientID)
		}
	}
	refused, _, err := al.vaultRefused(ctx, user, ids)
	if err != nil {
		return nil, err
	}
	if len(refused) == 0 {
		return items, nil
	}
	out := items[:0]
	for _, it := range items {
		if !refused[it.ClientID] {
			out = append(out, it)
		}
	}
	return out, nil
}

// endAccessRequestsFor ends the approvals and cancels the requests f selects (accessrequests.Manager.EndFor): a user
// who was deleted, or a device that was deleted or moved. A failure is logged; what it was for is done.
func (al *APIListener) endAccessRequestsFor(ctx context.Context, f accessrequests.Filter) {
	if al.accessRequests == nil {
		return
	}
	if _, err := al.accessRequests.EndFor(ctx, f); err != nil {
		al.Errorf("access requests: ending those of %+v: %v", f, err)
	}
}

// mayKeepForDevice tells whether user may keep something for the device in the vault from a remote session (a
// password, a host key): not on an approval of one service only, which lets them sign in to it and no more.
func (al *APIListener) mayKeepForDevice(ctx context.Context, user *users.User, clientID string) (bool, error) {
	refused, _, err := al.vaultRefused(ctx, user, []string{clientID})
	if err != nil {
		return false, err
	}
	return !refused[clientID], nil
}
