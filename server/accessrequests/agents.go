package accessrequests

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"

	apierrors "github.com/pohcee/procy-server/server/api/errors"
	"github.com/pohcee/procy-server/server/clients"
)

// Requests of AI agents (agent access, server/agentaccess). An agent isn't a member of the organization: it asks
// through agentaccess for one call of a risky tool, or for a time to use read-only tools on a device that needs
// approved access requests. Its requester name is AgentPrefix + its name + "/" + its id, which no new login may
// start with (users.ValidateLogin), so its approvals never apply to a person; stillMember checks a person whose
// older login starts with it as a person. agentaccess records what each request is for (one call or a window).

// AgentPrefix starts the requester name of an agent.
const AgentPrefix = "agent:"

// IsAgentRequester reports whether name is an agent's requester name.
func IsAgentRequester(name string) bool { return strings.HasPrefix(name, AgentPrefix) }

// agentFormRE is the full form of an agent's requester name: AgentPrefix + its name + "/" + its id (a UUID).
var agentFormRE = regexp.MustCompile(`^agent:[a-z0-9][a-z0-9-]{0,39}/[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

// IsAgentForm reports whether name has the full form of an agent's requester name.
func IsAgentForm(name string) bool { return agentFormRE.MatchString(name) }

// SetAgentFiled sets how to tell that agent access filed a request (it keeps a record of each). Set it once, before
// requests are served.
func (s *Manager) SetAgentFiled(filed func(ctx context.Context, id string) (bool, error)) {
	s.agentFiled = filed
}

// FromAgent reports whether r is an AI agent's request, which is decided only with its details shown: agent access
// filed it, or its requester has an agent's full form (IsAgentForm) and no person has that login. A person whose login
// starts with AgentPrefix (made before it was reserved) is a person; a request agent access filed is an agent's
// whatever logins exist. An error when it can't be told.
func (s *Manager) FromAgent(ctx context.Context, r *Request) (bool, error) {
	if !IsAgentRequester(r.RequestedBy) {
		return false, nil
	}
	if s.agentFiled != nil {
		filed, err := s.agentFiled(ctx, r.ID)
		if err != nil || filed {
			return filed, err
		}
	}
	if !IsAgentForm(r.RequestedBy) {
		return false, nil
	}
	if s.o.Users == nil {
		return true, nil
	}
	all, err := s.o.Users.GetAll(ctx)
	if err != nil {
		return false, err
	}
	for _, u := range all {
		if u.Username == r.RequestedBy {
			return false, nil
		}
	}
	return true, nil
}

// AskForAgent files a request of the agent requester (AgentPrefix + name) for a device or a service on it, and emails
// the approvers. Unlike Ask, the device needn't be in a group that needs approval: then only administrators decide.
// A longer time than the device's longest approval is cut to it.
// There is no check for an earlier pending request: agentaccess binds each request to one call.
func (s *Manager) AskForAgent(ctx context.Context, requester, remoteIP string, a Ask) (*Request, error) {
	if !IsAgentRequester(requester) {
		return nil, badRequest("Not an agent.")
	}
	client, groups, policies, err := s.device(ctx, a.ClientID)
	if err != nil {
		return nil, err
	}
	req := requiring(policies, client, groups)
	if kind, restricted := RequiredKind(req); restricted {
		// an agent opens no terminal in the browser nor desktop on the website, and an approval of one gives it nothing
		return nil, badRequest(fmt.Sprintf("This device's approvals are for %s only, which an AI agent can't use.",
			recordedWhat(cmp.Or(kind, KindRecordedSession))))
	}
	limit := DefaultMaxMinutes
	if len(req) > 0 {
		limit = maxOf(req)
	}
	if a.Minutes > limit {
		// agentaccess asks for a fixed time; the device's longest approval holds
		a.Minutes = limit
	}
	if err := a.Validate(limit); err != nil {
		return nil, badRequest(capitalize(err.Error()) + ".")
	}
	if err := s.agentLimits(ctx, requester); err != nil {
		return nil, err
	}
	r := &Request{ID: uuid.NewString(), ClientID: a.ClientID, RequestedBy: requester, Kind: KindDevice, Service: a.Service,
		Reason: a.Reason, Minutes: a.Minutes}
	if err := s.o.Store.Create(ctx, r); err != nil {
		return nil, err
	}
	s.audit(ctx, Event{Action: ActionCreate, Username: requester, RemoteIP: remoteIP, Request: *r})
	s.mailApprovers(ctx, r, client, req)
	return r, nil
}

// An agent's requests are limited like a person's, with more a day: each risky call of an agent is a request of its
// own. Agent access limits its calls too (a rate a minute).
const (
	MaxAgentPending = MaxPending
	MaxAgentPerDay  = 100
)

// agentLimits refuses (429) a request of the agent requester past MaxAgentPending waiting or MaxAgentPerDay a day.
func (s *Manager) agentLimits(ctx context.Context, requester string) error {
	recent, err := s.o.Store.List(ctx, Filter{RequestedBy: requester, Limit: MaxAgentPerDay + 1})
	if err != nil {
		return err
	}
	now := s.o.Now()
	pending, today := 0, 0
	for _, p := range recent {
		if now.Sub(p.CreatedAt) < 24*time.Hour {
			today++
		}
		if p.State == StatePending && now.Before(p.CreatedAt.Add(PendingFor)) {
			pending++
		}
	}
	if pending >= MaxAgentPending {
		return tooMany(fmt.Sprintf("This agent has %d requests waiting for a decision: wait until they are decided.", pending))
	}
	if today >= MaxAgentPerDay {
		return tooMany(fmt.Sprintf("This agent asked %d times in the last 24 hours, the most there can be.", today))
	}
	return nil
}

// AgentRequest returns a request of the agent requester, ErrNotFound for none (or another's).
func (s *Manager) AgentRequest(ctx context.Context, requester, id string) (*Request, error) {
	r, err := s.o.Store.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	if r.RequestedBy != requester || !IsAgentRequester(requester) {
		return nil, ErrNotFound
	}
	return r, nil
}

// EndForAgent ends the agent's request: cancels it while it waits, ends the approval while it runs. A request that
// ended already is no error.
func (s *Manager) EndForAgent(ctx context.Context, requester, id string) error {
	r, err := s.AgentRequest(ctx, requester, id)
	if err != nil {
		return err
	}
	var updated *Request
	action := ActionEnd
	switch {
	case r.State == StatePending:
		action = ActionCancel
		updated, err = s.o.Store.Cancel(ctx, id, requester)
	case r.Running(s.o.Now()):
		updated, err = s.o.Store.End(ctx, id, requester, EndEnded)
	default:
		return nil
	}
	if errors.Is(err, ErrConflict) {
		return nil
	}
	if err != nil {
		return err
	}
	s.audit(ctx, Event{Action: action, Username: requester, Request: *updated})
	return nil
}

// AgentRunning returns the agent requester's approvals that run now on the device and let it in the way it would use
// it: a service on it (service), or the device (nil: commands, scripts and files). Like a person's (Manager.running),
// what an approval allows is its kind on the device as its policies are now (EffectiveKind): one of a recorded
// terminal, also a device approval that became one when a group of the device was set to allow recorded terminals
// only, gives an agent nothing. The scope (Request.Covers) is the caller's to check. agentaccess checks them at every
// call, and every few seconds while a call runs.
func (s *Manager) AgentRunning(ctx context.Context, requester, clientID string, service *Service) ([]Request, error) {
	if !IsAgentRequester(requester) {
		return nil, nil
	}
	all, err := s.o.Store.List(ctx, Filter{RequestedBy: requester, ClientID: clientID, States: []string{StateApproved}, Running: true})
	if err != nil || len(all) == 0 {
		return nil, err
	}
	var policies []Policy
	client, groups, gating, err := s.device(ctx, clientID)
	var ae apierrors.APIError
	switch {
	case err == nil:
		policies = requiring(gating, client, groups)
	case errors.As(err, &ae) && ae.HTTPStatus == http.StatusNotFound: // a device that is gone needs no policy
	default:
		return nil, err
	}
	way := clients.UseDevice
	if service != nil {
		way = clients.UseService
	}
	out := make([]Request, 0, len(all))
	for _, r := range all {
		if Allows(EffectiveKind(r.Kind, policies), way) {
			out = append(out, r)
		}
	}
	return out, nil
}
