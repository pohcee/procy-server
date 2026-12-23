package agentaccess

import (
	"context"
	"time"
)

// How long things last.
const (
	// WaitingFor is how long a call waits for a person's approval (as an access request does).
	WaitingFor = 24 * time.Hour
	// ResultsFor is how long the text an agent got is kept, for procy_call_status.
	ResultsFor = 24 * time.Hour
	// RunningStale: a running call whose node hasn't said it is alive for this long doesn't count against the
	// limits; after StaleFailAfter the sweep marks it failed.
	RunningStale   = 30 * time.Second
	StaleFailAfter = 5 * time.Minute
)

// Store keeps the agent access of the organization of ctx (tenant). Times it compares are by its own clock: the
// database's in a cluster.
type Store interface {
	Settings(ctx context.Context) (Settings, error)
	SetSettings(ctx context.Context, enabled bool, by string) (Settings, error)

	Agents(ctx context.Context) ([]Agent, error)
	// Agent returns ErrNotFound for none.
	Agent(ctx context.Context, id string) (*Agent, error)
	// CreateAgent sets the times; ErrExists for a taken name.
	CreateAgent(ctx context.Context, a *Agent) error
	// UpdateAgent changes the description, enabled and limits (never the name).
	UpdateAgent(ctx context.Context, a *Agent) error
	// DeleteAgent deletes the agent and its tokens.
	DeleteAgent(ctx context.Context, id string) error

	Tokens(ctx context.Context, agentID string) ([]Token, error)
	// Token returns a token by its id, ErrNotFound for none.
	Token(ctx context.Context, id string) (*Token, error)
	CreateToken(ctx context.Context, t *Token) error
	DeleteToken(ctx context.Context, agentID, id string) error
	// TouchToken records a use (at most about once a minute).
	TouchToken(ctx context.Context, id string) error

	Tools(ctx context.Context) ([]Tool, error)
	Tool(ctx context.Context, id string) (*Tool, error)
	// CreateTool sets version 1 and the times; ErrExists for a taken name.
	CreateTool(ctx context.Context, t *Tool) error
	// UpdateTool saves t and bumps its version.
	UpdateTool(ctx context.Context, t *Tool) error
	DeleteTool(ctx context.Context, id string) error

	// BeginCall stores c (state running or waiting) if the agent's limits allow it now: running calls (alive within
	// RunningStale) under a.MaxConcurrent for a running call, calls created in the last minute under
	// a.RatePerMinute. ErrLimit otherwise. It sets CreatedAt, and StartedAt for a running call.
	BeginCall(ctx context.Context, c *Call, a Agent) error
	// WaitingCall returns the newest call of the agent with the fingerprint that waits for approval (not longer
	// than WaitingFor), or ErrNotFound.
	WaitingCall(ctx context.Context, agentID, fingerprint string) (*Call, error)
	// SetCallRequest records the access request a waiting call waits for.
	SetCallRequest(ctx context.Context, id, requestID string) error
	// StartWaiting moves a waiting call to running if a.MaxConcurrent allows it; ErrConflict when it doesn't wait any
	// more (another node started it), ErrLimit when too many run.
	StartWaiting(ctx context.Context, id string, a Agent) (*Call, error)
	// FinishCall ends a call with its state, outcome and the text the agent got.
	FinishCall(ctx context.Context, id, state string, o Outcome, result string) error
	// Heartbeat records that the running calls ids are alive.
	Heartbeat(ctx context.Context, ids []string) error
	// Call returns ErrNotFound for none.
	Call(ctx context.Context, id string) (*Call, error)
	ListCalls(ctx context.Context, f CallFilter) ([]Call, error)
	// SweepCalls expires calls that waited longer than WaitingFor, fails running ones whose node is gone for
	// StaleFailAfter, forgets results older than ResultsFor, clears the bodies of requests whose call doesn't wait
	// any more or that are older than WaitingFor, deletes calls and requests older than CallsKeptFor, and old
	// request counts. It returns the calls it expired or failed.
	SweepCalls(ctx context.Context) ([]Call, error)

	// AddRequest records an access request an agent filed; it sets CreatedAt.
	AddRequest(ctx context.Context, r *AgentRequest) error
	// Request returns ErrNotFound for none.
	Request(ctx context.Context, requestID string) (*AgentRequest, error)
	// Requests returns the requests of f created within RequestsLookBack, newest first (at most 100).
	Requests(ctx context.Context, f RequestFilter) ([]AgentRequest, error)
	// ClearRequestDetails forgets the arguments and body shown to the approver, and marks the request cleared.
	ClearRequestDetails(ctx context.Context, requestID string) error
	// CountRequest counts one request of the agent in this minute and returns the count, on every node.
	CountRequest(ctx context.Context, agentID string) (int, error)
}
