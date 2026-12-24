package chserver

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/mux"

	"github.com/pohcee/procy-server/server/accessrequests"
	"github.com/pohcee/procy-server/server/agentaccess"
	"github.com/pohcee/procy-server/server/api"
	errors2 "github.com/pohcee/procy-server/server/api/errors"
	"github.com/pohcee/procy-server/server/api/users"
	"github.com/pohcee/procy-server/server/routes"
	chshare "github.com/pohcee/procy-server/share"
	"github.com/pohcee/procy-server/share/tenant"
)

// Agent access (pohcee/procy#48): AI agents use the tools an administrator published to them, through the MCP
// endpoint (routes.AgentMCPRoute, the agent's token). The rules are in server/agentaccess; here are the routes, the
// audit log and the sweep.

// agentAccessSweepEvery is how often waiting calls expire and old results are forgotten.
const agentAccessSweepEvery = time.Minute

const (
	paramAgentID      = "agent_id"
	paramAgentTokenID = "token_id"
	paramAgentToolID  = "tool_id"
	paramAgentRequest = "request_id"
)

// initAgentAccess makes the agent access service on repos; without a store there is none.
func (al *APIListener) initAgentAccess(repos *Repositories) {
	if repos == nil || repos.AgentAccess == nil || al.dispatcher == nil {
		return
	}
	o := agentaccess.Options{
		Store:       repos.AgentAccess,
		Devices:     al.clientService,
		Dispatcher:  al.dispatcher,
		Audit:       agentAccessAudit{al: al},
		LibraryVars: al.libraryServeVars,
		Log:         al.Fork("agent-access"),
		Meter:       al.meter,
	}
	// interfaces only when set: a nil pointer in an interface isn't nil
	if al.jobProvider != nil {
		o.Jobs = al.jobProvider
	}
	if al.libraryManager != nil {
		o.Library = al.libraryManager
	}
	if al.vaultManager != nil {
		o.Vault = al.vaultManager
	}
	if al.accessRequests != nil {
		o.Approvals = al.accessRequests
	}
	al.agentAccess = agentaccess.New(o)
	if al.accessRequests != nil {
		// a request agent access filed is an agent's, whatever logins exist
		al.accessRequests.SetAgentFiled(al.agentAccess.Filed)
	}
	if al.libraryManager != nil {
		// pruning keeps the versions agents' tools run
		al.libraryManager.SetPinned(al.agentAccess.PinnedVersions)
	}
}

// sweepAgentAccess expires waiting calls and forgets old results (agentaccess.Service.Sweep).
func (al *APIListener) sweepAgentAccess(ctx context.Context) error {
	return al.agentAccess.Sweep(ctx)
}

// agentAccessAudit records agents' calls in the audit log.
type agentAccessAudit struct{ al *APIListener }

func (a agentAccessAudit) Record(ctx context.Context, e agentaccess.AuditEvent) {
	entry := a.al.auditLog.Entry(e.Application, e.Action).WithContext(ctx).WithID(e.ID).WithRequest(e.Request).WithResponse(e.Response)
	if entry == nil {
		return
	}
	if e.ClientID != "" {
		entry = entry.WithClientID(e.ClientID)
	}
	entry.Username, entry.RemoteIP = e.Username, e.RemoteIP
	if entry.Username == "" {
		entry.Username = "agent-access"
	}
	entry.Save()
}

// addAgentAccessRoutes adds the MCP endpoint to apiRouter (it takes agent tokens, no session), with the guards of the
// routes that run things (systemGuard, a read-only organization, the transfer limit) after its token check, and the
// administrators' routes.
func (al *APIListener) addAgentAccessRoutes(apiRouter, secureAPI, adminOnly *mux.Router, systemGuard mux.MiddlewareFunc) {
	if al.agentAccess == nil {
		return
	}
	mcp := &agentaccess.MCPHandler{
		Service:  al.agentAccess,
		Version:  chshare.BuildVersion,
		RemoteIP: chshare.RemoteIP,
		Log:      al.Fork("mcp"),
	}
	// the guards answer only once the agent's token is checked: a caller without one learns nothing of the organization
	mcp.Guard = func(next http.Handler) http.Handler { return systemGuard(al.billingReadOnly(al.transferGuard(next))) }
	apiRouter.Handle(strings.TrimPrefix(routes.AgentMCPRoute, routes.AllRoutesPrefix), mcp)
	// what an approver is shown of an agent's request: anyone who may see the request
	secureAPI.HandleFunc("/agent-access/requests/{"+paramAgentRequest+"}", al.handleGetAgentRequest).Methods(http.MethodGet)
	// a platform operator's changes of agents, their tokens and the tools published to them are told to the
	// administrators like a service account's token (wrapOperatorActing, the triggers of Postgres migration 2300)
	const agent = "/agent-access/agents/{" + paramAgentID + "}"
	const tool = "/agent-access/tools/{" + paramAgentToolID + "}"
	adminOnly.HandleFunc("/agent-access/settings", al.handleGetAgentSettings).Methods(http.MethodGet)
	adminOnly.HandleFunc("/agent-access/settings", al.wrapOperatorActing(al.handlePutAgentSettings)).Methods(http.MethodPut)
	adminOnly.HandleFunc("/agent-access/endpoint", al.handleGetAgentEndpoint).Methods(http.MethodGet)
	adminOnly.HandleFunc("/agent-access/agents", al.handleListAgents).Methods(http.MethodGet)
	adminOnly.HandleFunc("/agent-access/agents", al.wrapOperatorActing(al.agentNodesReadyFirst(al.handlePostAgent))).Methods(http.MethodPost)
	adminOnly.HandleFunc(agent, al.handleGetAgent).Methods(http.MethodGet)
	adminOnly.HandleFunc(agent, al.wrapOperatorActing(al.handlePutAgent)).Methods(http.MethodPut)
	adminOnly.HandleFunc(agent, al.wrapOperatorActing(al.handleDeleteAgent)).Methods(http.MethodDelete)
	adminOnly.HandleFunc(agent+"/tokens", al.handleListAgentTokens).Methods(http.MethodGet)
	adminOnly.HandleFunc(agent+"/tokens", al.wrapOperatorActing(al.agentNodesReadyFirst(al.handlePostAgentToken))).Methods(http.MethodPost)
	adminOnly.HandleFunc(agent+"/tokens/{"+paramAgentTokenID+"}", al.wrapOperatorActing(al.handleDeleteAgentToken)).Methods(http.MethodDelete)
	adminOnly.HandleFunc("/agent-access/tools", al.handleListAgentTools).Methods(http.MethodGet)
	adminOnly.HandleFunc("/agent-access/tools", al.wrapOperatorActing(al.agentNodesReadyFirst(al.handlePostAgentTool))).Methods(http.MethodPost)
	adminOnly.HandleFunc(tool, al.handleGetAgentTool).Methods(http.MethodGet)
	adminOnly.HandleFunc(tool, al.wrapOperatorActing(al.agentNodesReadyFirst(al.handlePutAgentTool))).Methods(http.MethodPut)
	adminOnly.HandleFunc(tool, al.wrapOperatorActing(al.handleDeleteAgentTool)).Methods(http.MethodDelete)
	adminOnly.HandleFunc(tool+"/definition", al.handleGetAgentToolDefinition).Methods(http.MethodGet)
	adminOnly.HandleFunc("/agent-access/calls", al.handleListAgentCalls).Methods(http.MethodGet)
}

// agentNodesReady answers 409 ERR_CODE_NODES_UPDATING, and returns false, while a node of an earlier release runs:
// it has no agent access (an agent's approvals and calls, the notices of an operator's changes of agents), so agent
// access isn't turned on, nor agents, tokens or tools made or changed, until every node runs this release. Turning it
// off, and deleting, always work.
func (al *APIListener) agentNodesReady(w http.ResponseWriter, req *http.Request) bool {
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
		al.jsonErrorResponseWithErrCode(w, http.StatusConflict, accessrequests.ErrCodeNodesUpdating,
			"Some servers of this installation still run an earlier release, which has no agent access. Try again when all are updated.")
		return false
	}
	return true
}

// agentNodesReadyFirst serves next only when agentNodesReady.
func (al *APIListener) agentNodesReadyFirst(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, req *http.Request) {
		if al.agentNodesReady(w, req) {
			next(w, req)
		}
	}
}

// agentAccessError answers err of the agent access store or service.
func (al *APIListener) agentAccessError(w http.ResponseWriter, err error) {
	status := 0
	switch {
	case agentaccess.IsValidation(err):
		status = http.StatusBadRequest
	case errors.Is(err, agentaccess.ErrNotFound):
		status, err = http.StatusNotFound, errors.New("not found")
	case errors.Is(err, agentaccess.ErrExists):
		status, err = http.StatusConflict, errors.New("the name is taken")
	}
	if status == 0 {
		al.jsonError(w, err)
		return
	}
	al.jsonError(w, errors2.APIError{Message: err.Error(), HTTPStatus: status})
}

// adminAudit records an administrator's change.
func (al *APIListener) adminAudit(req *http.Request, application, action, id string, request any) {
	al.auditLog.Entry(application, action).WithHTTPRequest(req).WithID(id).WithRequest(request).Save()
}

func (al *APIListener) handleGetAgentSettings(w http.ResponseWriter, req *http.Request) {
	s, err := al.agentAccess.Store().Settings(req.Context())
	if err != nil {
		al.agentAccessError(w, err)
		return
	}
	al.writeJSONResponse(w, http.StatusOK, api.NewSuccessPayload(s))
}

func (al *APIListener) handlePutAgentSettings(w http.ResponseWriter, req *http.Request) {
	var in struct {
		Enabled bool `json:"enabled"`
	}
	if err := parseRequestBody(req.Body, &in); err != nil {
		al.jsonError(w, err)
		return
	}
	u, err := al.getUserModelForAuth(req.Context())
	if err != nil {
		al.jsonError(w, err)
		return
	}
	if in.Enabled && !al.agentNodesReady(w, req) {
		return
	}
	s, err := al.agentAccess.Store().SetSettings(req.Context(), in.Enabled, u.Username)
	if err != nil {
		al.agentAccessError(w, err)
		return
	}
	al.adminAudit(req, agentaccess.ApplicationAgentSettings, "update", "", in)
	if !in.Enabled {
		// stopped: no approval waits or runs for an agent. Turning it off again ends what is left.
		if err := al.agentAccess.EndAllApprovals(req.Context()); err != nil {
			al.Errorf("agent access: ending the agents' approvals: %v", err)
			al.jsonErrorResponseWithTitle(w, http.StatusInternalServerError,
				"Agent access is off, but not all of the agents' approvals could be ended. Turn it off again to end them.")
			return
		}
	}
	al.writeJSONResponse(w, http.StatusOK, api.NewSuccessPayload(s))
}

func (al *APIListener) handleGetAgentEndpoint(w http.ResponseWriter, req *http.Request) {
	base := strings.TrimSuffix(al.webUIBase(req.Context()), "/")
	if base == "" {
		scheme := "https"
		if req.TLS == nil && req.Header.Get("X-Forwarded-Proto") != "https" {
			scheme = "http"
		}
		base = scheme + "://" + req.Host
	}
	al.writeJSONResponse(w, http.StatusOK, api.NewSuccessPayload(map[string]string{"url": base + routes.AgentMCPRoute}))
}

type agentInput struct {
	Name          string `json:"name"`
	Description   string `json:"description"`
	Enabled       *bool  `json:"enabled"`
	RatePerMinute int    `json:"rate_per_minute"`
	MaxConcurrent int    `json:"max_concurrent"`
}

func (al *APIListener) handleListAgents(w http.ResponseWriter, req *http.Request) {
	list, err := al.agentAccess.Store().Agents(req.Context())
	if err != nil {
		al.agentAccessError(w, err)
		return
	}
	al.writeJSONResponse(w, http.StatusOK, api.NewSuccessPayload(list))
}

func (al *APIListener) handleGetAgent(w http.ResponseWriter, req *http.Request) {
	a, err := al.agentAccess.Store().Agent(req.Context(), mux.Vars(req)[paramAgentID])
	if err != nil {
		al.agentAccessError(w, err)
		return
	}
	al.writeJSONResponse(w, http.StatusOK, api.NewSuccessPayload(a))
}

func (al *APIListener) handlePostAgent(w http.ResponseWriter, req *http.Request) {
	var in agentInput
	if err := parseRequestBody(req.Body, &in); err != nil {
		al.jsonError(w, err)
		return
	}
	u, err := al.getUserModelForAuth(req.Context())
	if err != nil {
		al.jsonError(w, err)
		return
	}
	a := &agentaccess.Agent{ID: uuid.NewString(), Name: strings.TrimSpace(in.Name), Description: in.Description, Enabled: true,
		RatePerMinute: in.RatePerMinute, MaxConcurrent: in.MaxConcurrent, CreatedBy: u.Username}
	if in.Enabled != nil {
		a.Enabled = *in.Enabled
	}
	if err := a.Validate(); err != nil {
		al.agentAccessError(w, err)
		return
	}
	if err := al.agentAccess.Store().CreateAgent(req.Context(), a); err != nil {
		al.agentAccessError(w, err)
		return
	}
	al.adminAudit(req, agentaccess.ApplicationAgent, "create", a.ID, a)
	al.writeJSONResponse(w, http.StatusCreated, api.NewSuccessPayload(a))
}

func (al *APIListener) handlePutAgent(w http.ResponseWriter, req *http.Request) {
	var in agentInput
	if err := parseRequestBody(req.Body, &in); err != nil {
		al.jsonError(w, err)
		return
	}
	ctx := req.Context()
	u, err := al.getUserModelForAuth(ctx)
	if err != nil {
		al.jsonError(w, err)
		return
	}
	a, err := al.agentAccess.Store().Agent(ctx, mux.Vars(req)[paramAgentID])
	if err != nil {
		al.agentAccessError(w, err)
		return
	}
	if in.Name != "" && in.Name != a.Name {
		al.agentAccessError(w, &agentaccess.ValidationError{Msg: "an agent's name can't change"})
		return
	}
	a.Description, a.RatePerMinute, a.MaxConcurrent, a.UpdatedBy = in.Description, in.RatePerMinute, in.MaxConcurrent, u.Username
	if in.Enabled != nil {
		a.Enabled = *in.Enabled
	}
	if err := a.Validate(); err != nil {
		al.agentAccessError(w, err)
		return
	}
	if err := al.agentAccess.Store().UpdateAgent(ctx, a); err != nil {
		al.agentAccessError(w, err)
		return
	}
	if !a.Enabled {
		al.endAgentApprovals(ctx, a)
	}
	al.adminAudit(req, agentaccess.ApplicationAgent, "update", a.ID, a)
	al.writeJSONResponse(w, http.StatusOK, api.NewSuccessPayload(a))
}

// endAgentApprovals ends the approvals of an agent that was disabled, deleted or lost its last token.
func (al *APIListener) endAgentApprovals(ctx context.Context, a *agentaccess.Agent) {
	if err := al.agentAccess.EndApprovals(ctx, a); err != nil {
		al.Errorf("agent access: ending the approvals of agent %s: %v", a.Name, err)
	}
}

func (al *APIListener) handleDeleteAgent(w http.ResponseWriter, req *http.Request) {
	ctx := req.Context()
	id := mux.Vars(req)[paramAgentID]
	a, err := al.agentAccess.Store().Agent(ctx, id)
	if err != nil {
		al.agentAccessError(w, err)
		return
	}
	// disabled first, so that no call starts or files a request meanwhile, then its approvals end (refused if that
	// fails), then it goes
	if a.Enabled {
		a.Enabled = false
		if err := al.agentAccess.Store().UpdateAgent(ctx, a); err != nil {
			al.agentAccessError(w, err)
			return
		}
	}
	if err := al.agentAccess.EndApprovals(ctx, a); err != nil {
		al.jsonError(w, err)
		return
	}
	if err := al.agentAccess.Store().DeleteAgent(ctx, id); err != nil {
		al.agentAccessError(w, err)
		return
	}
	al.adminAudit(req, agentaccess.ApplicationAgent, "delete", id, nil)
	w.WriteHeader(http.StatusNoContent)
}

func (al *APIListener) handleListAgentTokens(w http.ResponseWriter, req *http.Request) {
	ctx := req.Context()
	id := mux.Vars(req)[paramAgentID]
	if _, err := al.agentAccess.Store().Agent(ctx, id); err != nil {
		al.agentAccessError(w, err)
		return
	}
	list, err := al.agentAccess.Store().Tokens(ctx, id)
	if err != nil {
		al.agentAccessError(w, err)
		return
	}
	al.writeJSONResponse(w, http.StatusOK, api.NewSuccessPayload(list))
}

func (al *APIListener) handlePostAgentToken(w http.ResponseWriter, req *http.Request) {
	var in struct {
		Name      string     `json:"name"`
		ExpiresAt *time.Time `json:"expires_at"`
	}
	if err := parseRequestBody(req.Body, &in); err != nil {
		al.jsonError(w, err)
		return
	}
	ctx := req.Context()
	u, err := al.getUserModelForAuth(ctx)
	if err != nil {
		al.jsonError(w, err)
		return
	}
	in.Name = strings.TrimSpace(in.Name)
	if len([]rune(in.Name)) > 100 {
		al.agentAccessError(w, &agentaccess.ValidationError{Msg: "the name of a token is at most 100 characters"})
		return
	}
	if in.ExpiresAt != nil && !in.ExpiresAt.After(time.Now()) {
		al.agentAccessError(w, &agentaccess.ValidationError{Msg: "the expiry is in the past"})
		return
	}
	tid, err := tenant.FromContext(ctx)
	if err != nil {
		al.jsonError(w, err)
		return
	}
	raw, id, hash, err := agentaccess.NewToken(tid)
	if err != nil {
		al.jsonError(w, err)
		return
	}
	t := &agentaccess.Token{ID: id, AgentID: mux.Vars(req)[paramAgentID], Name: in.Name, Hash: hash, CreatedBy: u.Username, ExpiresAt: in.ExpiresAt}
	if err := al.agentAccess.Store().CreateToken(ctx, t); err != nil {
		al.agentAccessError(w, err)
		return
	}
	al.adminAudit(req, agentaccess.ApplicationAgentToken, "create", t.ID, map[string]any{"agent_id": t.AgentID, "name": t.Name, "expires_at": t.ExpiresAt})
	t.Token = raw // shown once
	al.writeJSONResponse(w, http.StatusCreated, api.NewSuccessPayload(t))
}

func (al *APIListener) handleDeleteAgentToken(w http.ResponseWriter, req *http.Request) {
	ctx := req.Context()
	v := mux.Vars(req)
	if err := al.agentAccess.Store().DeleteToken(ctx, v[paramAgentID], v[paramAgentTokenID]); err != nil {
		al.agentAccessError(w, err)
		return
	}
	if left, err := al.agentAccess.Store().Tokens(ctx, v[paramAgentID]); err == nil && len(left) == 0 {
		if a, err := al.agentAccess.Store().Agent(ctx, v[paramAgentID]); err == nil {
			al.endAgentApprovals(ctx, a)
		}
	}
	al.adminAudit(req, agentaccess.ApplicationAgentToken, "delete", v[paramAgentTokenID], map[string]any{"agent_id": v[paramAgentID]})
	w.WriteHeader(http.StatusNoContent)
}

func (al *APIListener) handleListAgentTools(w http.ResponseWriter, req *http.Request) {
	list, err := al.agentAccess.Store().Tools(req.Context())
	if err != nil {
		al.agentAccessError(w, err)
		return
	}
	al.writeJSONResponse(w, http.StatusOK, api.NewSuccessPayload(list))
}

func (al *APIListener) handleGetAgentTool(w http.ResponseWriter, req *http.Request) {
	t, err := al.agentAccess.Store().Tool(req.Context(), mux.Vars(req)[paramAgentToolID])
	if err != nil {
		al.agentAccessError(w, err)
		return
	}
	al.writeJSONResponse(w, http.StatusOK, api.NewSuccessPayload(t))
}

// toolInput is what an administrator sends of a tool (ids, versions and times are the server's).
type toolInput struct {
	Name        string                  `json:"name"`
	Title       string                  `json:"title"`
	Description string                  `json:"description"`
	Kind        string                  `json:"kind"`
	Approval    string                  `json:"approval"`
	Enabled     *bool                   `json:"enabled"`
	ClientIDs   []string                `json:"client_ids"`
	AgentIDs    []string                `json:"agent_ids"`
	Script      *agentaccess.ScriptSpec `json:"script"`
	HTTP        *agentaccess.HTTPSpec   `json:"http"`
}

func (in toolInput) apply(t *agentaccess.Tool) {
	t.Name, t.Title, t.Description, t.Kind, t.Approval = in.Name, in.Title, in.Description, in.Kind, in.Approval
	t.ClientIDs, t.AgentIDs, t.Script, t.HTTP = in.ClientIDs, in.AgentIDs, in.Script, in.HTTP
	if in.Enabled != nil {
		t.Enabled = *in.Enabled
	}
}

func (al *APIListener) handlePostAgentTool(w http.ResponseWriter, req *http.Request) {
	var in toolInput
	if err := parseRequestBody(req.Body, &in); err != nil {
		al.jsonError(w, err)
		return
	}
	ctx := req.Context()
	u, err := al.getUserModelForAuth(ctx)
	if err != nil {
		al.jsonError(w, err)
		return
	}
	t := &agentaccess.Tool{ID: uuid.NewString(), Enabled: true, CreatedBy: u.Username}
	in.apply(t)
	if err := al.agentAccess.CheckTool(ctx, t, u); err != nil {
		al.agentAccessError(w, err)
		return
	}
	if err := al.agentAccess.Store().CreateTool(ctx, t); err != nil {
		al.agentAccessError(w, err)
		return
	}
	al.adminAudit(req, agentaccess.ApplicationTool, "create", t.ID, t)
	al.writeJSONResponse(w, http.StatusCreated, api.NewSuccessPayload(t))
}

func (al *APIListener) handlePutAgentTool(w http.ResponseWriter, req *http.Request) {
	var in toolInput
	if err := parseRequestBody(req.Body, &in); err != nil {
		al.jsonError(w, err)
		return
	}
	ctx := req.Context()
	u, err := al.getUserModelForAuth(ctx)
	if err != nil {
		al.jsonError(w, err)
		return
	}
	t, err := al.agentAccess.Store().Tool(ctx, mux.Vars(req)[paramAgentToolID])
	if err != nil {
		al.agentAccessError(w, err)
		return
	}
	in.apply(t)
	t.UpdatedBy = u.Username
	if err := al.agentAccess.CheckTool(ctx, t, u); err != nil {
		al.agentAccessError(w, err)
		return
	}
	if err := al.agentAccess.Store().UpdateTool(ctx, t); err != nil {
		al.agentAccessError(w, err)
		return
	}
	al.endToolRequests(ctx, t.ID)
	al.adminAudit(req, agentaccess.ApplicationTool, "update", t.ID, t)
	al.writeJSONResponse(w, http.StatusOK, api.NewSuccessPayload(t))
}

// endToolRequests ends the requests for single calls of an edited or deleted tool.
func (al *APIListener) endToolRequests(ctx context.Context, toolID string) {
	if err := al.agentAccess.EndToolRequests(ctx, toolID); err != nil {
		al.Errorf("agent access: ending the requests of tool %s: %v", toolID, err)
	}
}

func (al *APIListener) handleDeleteAgentTool(w http.ResponseWriter, req *http.Request) {
	id := mux.Vars(req)[paramAgentToolID]
	if err := al.agentAccess.Store().DeleteTool(req.Context(), id); err != nil {
		al.agentAccessError(w, err)
		return
	}
	al.endToolRequests(req.Context(), id)
	al.adminAudit(req, agentaccess.ApplicationTool, "delete", id, nil)
	w.WriteHeader(http.StatusNoContent)
}

func (al *APIListener) handleGetAgentToolDefinition(w http.ResponseWriter, req *http.Request) {
	ctx := req.Context()
	t, err := al.agentAccess.Store().Tool(ctx, mux.Vars(req)[paramAgentToolID])
	if err != nil {
		al.agentAccessError(w, err)
		return
	}
	def, err := al.agentAccess.ToolDefinition(ctx, t)
	if err != nil {
		al.agentAccessError(w, err)
		return
	}
	al.writeJSONResponse(w, http.StatusOK, api.NewSuccessPayload(def))
}

func (al *APIListener) handleListAgentCalls(w http.ResponseWriter, req *http.Request) {
	ctx := req.Context()
	q := req.URL.Query()
	f := agentaccess.CallFilter{AgentID: q.Get("agent_id"), ToolID: q.Get("tool_id"), State: q.Get("state")}
	if v := q.Get("limit"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 {
			al.agentAccessError(w, &agentaccess.ValidationError{Msg: "limit is a positive number"})
			return
		}
		f.Limit = n
	}
	list, err := al.agentAccess.Store().ListCalls(ctx, f)
	if err != nil {
		al.agentAccessError(w, err)
		return
	}
	agents, err := al.agentAccess.Store().Agents(ctx)
	if err != nil {
		al.agentAccessError(w, err)
		return
	}
	tools, err := al.agentAccess.Store().Tools(ctx)
	if err != nil {
		al.agentAccessError(w, err)
		return
	}
	agentNames, toolNames, clientNames := map[string]string{}, map[string]string{}, map[string]string{}
	for _, a := range agents {
		agentNames[a.ID] = a.Name
	}
	for _, t := range tools {
		toolNames[t.ID] = t.Name
	}
	for i := range list {
		c := &list[i]
		c.AgentName, c.ToolName = agentNames[c.AgentID], toolNames[c.ToolID]
		if name, ok := clientNames[c.ClientID]; ok {
			c.ClientName = name
		} else if cl, err := al.clientService.GetByID(ctx, c.ClientID); err == nil && cl != nil {
			c.ClientName = cl.GetName()
			clientNames[c.ClientID] = c.ClientName
		}
	}
	al.writeJSONResponse(w, http.StatusOK, api.NewSuccessPayload(list))
}

// handleGetAgentRequest returns what an approver is shown of an agent's request (agentaccess.RequestDetails), to a
// person who may see the request in access requests.
func (al *APIListener) handleGetAgentRequest(w http.ResponseWriter, req *http.Request) {
	ctx := req.Context()
	id := mux.Vars(req)[paramAgentRequest]
	if al.accessRequests == nil {
		al.agentAccessError(w, agentaccess.ErrNotFound)
		return
	}
	u, err := al.getUserModelForAuth(ctx)
	if err != nil {
		al.jsonError(w, err)
		return
	}
	if _, err := al.accessRequests.Get(ctx, u, id); err != nil {
		al.jsonError(w, err)
		return
	}
	d, err := al.agentAccess.RequestDetails(ctx, id)
	if err != nil {
		al.agentAccessError(w, err)
		return
	}
	al.writeJSONResponse(w, http.StatusOK, api.NewSuccessPayload(d))
}

// checkAgentApproval refuses (409) approving an agent's request unless detailsHash is that of its details as they
// are: the person was shown them (agentaccess.CheckApproval). A person's request isn't checked
// (accessrequests.Manager.FromAgent tells them apart). It fails closed: a request it can't read is refused.
func (al *APIListener) checkAgentApproval(ctx context.Context, u *users.User, id, detailsHash string) error {
	if al.accessRequests == nil {
		return nil
	}
	v, err := al.accessRequests.Get(ctx, u, id)
	if err != nil {
		return err
	}
	if !v.FromAgent {
		return nil
	}
	if al.agentAccess == nil {
		return errors2.APIError{Message: agentaccess.ErrDetailsMissing.Error() + ".", HTTPStatus: http.StatusConflict}
	}
	err = al.agentAccess.CheckApproval(ctx, id, detailsHash)
	switch {
	case errors.Is(err, agentaccess.ErrDetailsNotShown), errors.Is(err, agentaccess.ErrDetailsChanged),
		errors.Is(err, agentaccess.ErrDetailsMissing):
		msg := err.Error()
		return errors2.APIError{Message: strings.ToUpper(msg[:1]) + msg[1:] + ".", HTTPStatus: http.StatusConflict}
	}
	return err
}

// agentRequestDenied forgets the details of an agent's request once it is denied.
func (al *APIListener) agentRequestDenied(ctx context.Context, v *accessrequests.View) {
	if al.agentAccess != nil && v != nil && v.FromAgent {
		al.agentAccess.ClearRequestDetails(ctx, v.ID)
	}
}
