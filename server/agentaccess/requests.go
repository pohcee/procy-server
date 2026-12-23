package agentaccess

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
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
// shown of it (Args and Body, until it is decided and its call ended: then Cleared).
type AgentRequest struct {
	RequestID string `json:"request_id" db:"request_id"`
	AgentID   string `json:"agent_id" db:"agent_id"`
	Purpose   string `json:"purpose" db:"purpose"`
	ClientID  string `json:"client_id" db:"client_id"`
	// Scope is "" for the whole device, else the service (host:port).
	Scope   string `json:"scope" db:"scope"`
	ToolID  string `json:"tool_id" db:"tool_id"`
	CallID  string `json:"call_id" db:"call_id"`
	Summary string `json:"summary" db:"summary"`
	// ArgsText is the JSON of the call's arguments ([]RequestArg).
	ArgsText    string    `json:"-" db:"args"`
	Body        string    `json:"body" db:"body"`
	BodyBytes   int       `json:"body_bytes" db:"body_bytes"`
	ContentType string    `json:"content_type" db:"content_type"`
	HiddenText  string    `json:"-" db:"hidden"`
	Cleared     bool      `json:"cleared" db:"cleared"`
	CreatedAt   time.Time `json:"created_at" db:"created_at"`
}

// RequestArg is one argument of a call as the approver is shown it: Value whole, in Visible form; a sensitive one
// only by its length.
type RequestArg struct {
	Name       string `json:"name"`
	Value      string `json:"value"`
	Hidden     bool   `json:"hidden,omitempty"`
	Characters int    `json:"characters"`
}

// Args returns the call's arguments.
func (r *AgentRequest) Args() []RequestArg {
	var out []RequestArg
	if r.ArgsText != "" {
		_ = json.Unmarshal([]byte(r.ArgsText), &out)
	}
	return out
}

// SetArgs sets the call's arguments.
func (r *AgentRequest) SetArgs(args []RequestArg) {
	r.ArgsText = ""
	if len(args) > 0 {
		b, _ := json.Marshal(args)
		r.ArgsText = string(b)
	}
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
	// Holding: only those not cleared yet.
	Holding bool
}

// RequestColumns are the columns of AgentRequest.
const RequestColumns = `request_id, agent_id, purpose, client_id, scope, tool_id, call_id, summary, args, body, body_bytes,
	content_type, hidden, cleared, created_at`

// RequestsPerMinute is how many requests (MCP messages, refused ones too) an agent may send a minute, counted on
// every node.
const RequestsPerMinute = 300

// MaxApprovedCall is the most a call that needs approval may send, its arguments, path and body together as the
// approver is shown them (Visible): the approver sees all of it.
const MaxApprovedCall = 16 << 10

// Visible shows s as plain text with every control or invisible formatting character (bidi controls, zero-width
// characters) written out as <U+XXXX>, so that an approver sees what is sent. Line breaks stay. A < that starts
// "<U+" in s is written <U+003C>, so that what Visible writes can't be mistaken for what s holds.
func Visible(s string) string {
	var b strings.Builder
	for i, r := range s {
		switch {
		case r == '\n':
			b.WriteRune(r)
		case r == '<' && strings.HasPrefix(s[i:], "<U+"):
			b.WriteString("<U+003C>")
		case r == utf8.RuneError || unicode.IsControl(r) || unicode.Is(unicode.Cf, r) || unicode.Is(unicode.Zl, r) ||
			unicode.Is(unicode.Zp, r):
			fmt.Fprintf(&b, "<U+%04X>", r)
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

// RequestDetails is what an approver is shown of an agent's request, beyond its reason. DetailsHash is what
// approving it needs (CheckApproval): the page that showed the details sends it back.
type RequestDetails struct {
	RequestID   string       `json:"request_id"`
	Agent       string       `json:"agent"`
	Tool        string       `json:"tool,omitempty"`
	Purpose     string       `json:"purpose"`
	Summary     string       `json:"summary"`
	Args        []RequestArg `json:"args"`
	Hidden      []string     `json:"hidden,omitempty"`
	Body        string       `json:"body"`
	BodyBytes   int          `json:"body_bytes"`
	ContentType string       `json:"content_type,omitempty"`
	// Cleared: the details were forgotten (the request was decided, or ended); it can't be approved.
	Cleared     bool   `json:"cleared"`
	DetailsHash string `json:"details_hash"`
}

// detailsHash is the hash of what an approver is shown of r.
func detailsHash(r *AgentRequest) string {
	b, _ := json.Marshal([]any{r.RequestID, r.Purpose, r.ToolID, r.ClientID, r.Scope, r.Summary, r.Args(), r.Body,
		r.BodyBytes, r.ContentType, r.Hidden(), r.Cleared})
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// Errors of CheckApproval.
var (
	// ErrDetailsNotShown: approving an agent's request needs the hash of its details (an older page sends none).
	ErrDetailsNotShown = errors.New("approving an AI agent's request needs its details shown first: reload Procy, " +
		"open the request and review it")
	// ErrDetailsChanged: the hash isn't of the details as they are.
	ErrDetailsChanged = errors.New("the request's details aren't those shown: reload the request and review it again")
	// ErrDetailsMissing: there are no details to approve (none recorded, or forgotten once the request ended).
	ErrDetailsMissing = errors.New("this AI agent's request has no details to review, so it can't be approved")
)
