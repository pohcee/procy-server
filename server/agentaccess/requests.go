package agentaccess

import (
	"fmt"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// What an agent's access request is for: a request is filed for one call of a tool that needs approval, or for a
// window, the time an agent may use its tools that need no approval of their own on a device that needs approved
// access requests. Only a window's approval lets other calls run: an approval for one call is good for that call.
const (
	PurposeCall   = "call"
	PurposeWindow = "window"
)

// How long agent access keeps what it records.
const (
	// CallsKeptFor is how long calls and their requests are kept (the audit log keeps its own record).
	CallsKeptFor = 90 * 24 * time.Hour
	// RequestsLookBack bounds the requests a window check reads: a request waits up to WaitingFor, and an agent's
	// approval lasts at most WindowApprovalMinutes after its decision.
	RequestsLookBack = WaitingFor + 2*time.Hour
)

// AgentRequest is an access request an agent filed through agent access: what it is for, and what the approver is
// shown of it (Body until it is decided and its call ended).
type AgentRequest struct {
	RequestID string `json:"request_id" db:"request_id"`
	AgentID   string `json:"agent_id" db:"agent_id"`
	Purpose   string `json:"purpose" db:"purpose"`
	ClientID  string `json:"client_id" db:"client_id"`
	// Scope is "" for the whole device, else the service (host:port).
	Scope       string    `json:"scope" db:"scope"`
	ToolID      string    `json:"tool_id" db:"tool_id"`
	CallID      string    `json:"call_id" db:"call_id"`
	Summary     string    `json:"summary" db:"summary"`
	Body        string    `json:"body" db:"body"`
	BodyBytes   int       `json:"body_bytes" db:"body_bytes"`
	ContentType string    `json:"content_type" db:"content_type"`
	HiddenText  string    `json:"-" db:"hidden"`
	CreatedAt   time.Time `json:"created_at" db:"created_at"`
}

// Hidden returns the names of the sensitive parameters, whose values the approver isn't shown.
func (r *AgentRequest) Hidden() []string {
	if r.HiddenText == "" {
		return nil
	}
	return strings.Split(r.HiddenText, ",")
}

// RequestFilter selects an agent's requests (empty fields: any).
type RequestFilter struct {
	AgentID  string
	ToolID   string
	ClientID string
	Purpose  string
}

// RequestColumns are the columns of AgentRequest.
const RequestColumns = `request_id, agent_id, purpose, client_id, scope, tool_id, call_id, summary, body, body_bytes,
	content_type, hidden, created_at`

// RequestsPerMinute is how many requests (MCP messages, refused ones too) an agent may send a minute, counted on
// every node.
const RequestsPerMinute = 300

// MaxApprovedBody is the longest body of a call that needs approval: the approver sees all of it.
const MaxApprovedBody = 16 << 10

// Visible shows s as plain text with every control or invisible formatting character (bidi controls, zero-width
// characters) written out as <U+XXXX>, so that an approver sees what is sent. Line breaks stay.
func Visible(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch {
		case r == '\n':
			b.WriteRune(r)
		case r == utf8.RuneError || unicode.IsControl(r) || unicode.Is(unicode.Cf, r) || unicode.Is(unicode.Zl, r) ||
			unicode.Is(unicode.Zp, r):
			fmt.Fprintf(&b, "<U+%04X>", r)
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

// RequestDetails is what an approver is shown of an agent's request, beyond its reason.
type RequestDetails struct {
	RequestID   string   `json:"request_id"`
	Agent       string   `json:"agent"`
	Tool        string   `json:"tool,omitempty"`
	Purpose     string   `json:"purpose"`
	Summary     string   `json:"summary"`
	Params      any      `json:"params,omitempty"`
	Hidden      []string `json:"hidden,omitempty"`
	Body        string   `json:"body"`
	BodyBytes   int      `json:"body_bytes"`
	BodyCleared bool     `json:"body_cleared"`
	ContentType string   `json:"content_type,omitempty"`
}
