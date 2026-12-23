// Package agentaccess is narrow, audited access for AI agents to on-prem systems (pohcee/procy#48).
//
// An administrator turns agent access on for the organization, creates Agents (an AI agent's identity, with its own
// tokens and limits, not a member of the organization) and publishes Tools: a named action that chosen agents may use
// on chosen devices, either a library script at a pinned version with typed parameters, or HTTP requests to one
// service behind the devices limited to methods and path prefixes. Agents reach the tools through the MCP endpoint
// (mcp.go). Nothing outside a tool's row widens what an agent may do: devices are chosen by id, the script is pinned.
package agentaccess

import (
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"
)

// Approval: when a call of a tool needs a person's approval.
const (
	ApprovalAlways = "always" // every call (scripts' default)
	ApprovalWrites = "writes" // HTTP methods other than GET and HEAD (HTTP's default)
	ApprovalNever  = "never"  // an administrator's explicit choice
)

// Kinds of tools.
const (
	KindScript = "script"
	KindHTTP   = "http"
)

// Types of script parameters.
const (
	ParamString  = "string"
	ParamInteger = "integer"
	ParamBoolean = "boolean"
	ParamEnum    = "enum"
)

// Limits.
const (
	DefaultRatePerMinute    = 30
	MaxRatePerMinute        = 600
	DefaultMaxConcurrent    = 2
	MaxMaxConcurrent        = 20
	MaxTools                = 200
	MaxDevicesPerTool       = 200
	MaxParams               = 20
	DefaultStringLength     = 256
	MaxStringLength         = 4096
	DefaultMaxResponseBytes = 64 << 10
	MaxMaxResponseBytes     = 1 << 20
	DefaultHTTPTimeoutSec   = 30
	MaxHTTPTimeoutSec       = 120
	MaxRequestBody          = 256 << 10
	MaxDescription          = 2000
	MaxPrefixes             = 20
	MaxSecretHeaders        = 5
	// MaxOutputBytes is the most of each output stream of a script returned to an agent.
	MaxOutputBytes = 64 << 10
)

// ReservedToolPrefix starts the names of the built-in tools (procy_call_status).
const ReservedToolPrefix = "procy_"

// RequesterPrefix starts the requester name of an agent's access requests, and its jobs' created_by.
const RequesterPrefix = "agent:"

var (
	agentNameRE = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,39}$`)
	toolNameRE  = regexp.MustCompile(`^[A-Za-z0-9_.-]{1,64}$`)
	paramNameRE = regexp.MustCompile(`^[a-z][a-z0-9_]{0,39}$`)
	// header names: RFC 9110 tokens
	headerNameRE = regexp.MustCompile("^[!#$%&'*+.^_`|~0-9A-Za-z-]{1,64}$")
)

// Errors of the stores.
var (
	ErrNotFound = errors.New("not found")
	ErrExists   = errors.New("the name is taken")
	// ErrLimit: the agent has as many calls running, or made as many in the last minute, as its limits allow.
	ErrLimit = errors.New("limit reached")
	// ErrConflict: the call isn't in the state the change needs (another node changed it).
	ErrConflict = errors.New("the call was changed meanwhile")
)

// ValidationError is a refusal of what an administrator sent (400).
type ValidationError struct{ Msg string }

func (e *ValidationError) Error() string { return e.Msg }

func invalid(format string, a ...any) error { return &ValidationError{Msg: fmt.Sprintf(format, a...)} }

// IsValidation reports whether err is a ValidationError.
func IsValidation(err error) bool {
	var v *ValidationError
	return errors.As(err, &v)
}

// Settings is the organization's switch. Off (the default, no row) stops every agent.
type Settings struct {
	Enabled   bool       `json:"enabled" db:"enabled"`
	UpdatedAt *time.Time `json:"updated_at" db:"updated_at"`
	UpdatedBy string     `json:"updated_by" db:"updated_by"`
}

// Agent is an AI agent's identity. It is not a member of the organization.
type Agent struct {
	ID            string    `json:"id" db:"id"`
	Name          string    `json:"name" db:"name"`
	Description   string    `json:"description" db:"description"`
	Enabled       bool      `json:"enabled" db:"enabled"`
	RatePerMinute int       `json:"rate_per_minute" db:"rate_per_minute"`
	MaxConcurrent int       `json:"max_concurrent" db:"max_concurrent"`
	CreatedAt     time.Time `json:"created_at" db:"created_at"`
	CreatedBy     string    `json:"created_by" db:"created_by"`
	UpdatedAt     time.Time `json:"updated_at" db:"updated_at"`
	UpdatedBy     string    `json:"updated_by" db:"updated_by"`
}

// Requester is the name of the agent in access requests and job histories: its name, which people know it by, and its
// id, so that an agent made later with the same name inherits nothing.
func (a *Agent) Requester() string { return RequesterPrefix + a.Name + "/" + a.ID }

// Validate checks a and fills in the default limits.
func (a *Agent) Validate() error {
	a.Description = strings.TrimSpace(a.Description)
	if !agentNameRE.MatchString(a.Name) {
		return invalid("the name of an agent is 1 to 40 lowercase letters, digits and hyphens, starting with a letter or digit")
	}
	if len([]rune(a.Description)) > MaxDescription {
		return invalid("the description is longer than %d characters", MaxDescription)
	}
	if a.RatePerMinute == 0 {
		a.RatePerMinute = DefaultRatePerMinute
	}
	if a.MaxConcurrent == 0 {
		a.MaxConcurrent = DefaultMaxConcurrent
	}
	if a.RatePerMinute < 1 || a.RatePerMinute > MaxRatePerMinute {
		return invalid("calls per minute must be between 1 and %d", MaxRatePerMinute)
	}
	if a.MaxConcurrent < 1 || a.MaxConcurrent > MaxMaxConcurrent {
		return invalid("calls at once must be between 1 and %d", MaxMaxConcurrent)
	}
	return nil
}

// Token is one of an agent's tokens; the secret is kept only as a hash.
type Token struct {
	ID         string     `json:"id" db:"id"`
	AgentID    string     `json:"agent_id" db:"agent_id"`
	Name       string     `json:"name" db:"name"`
	Hash       string     `json:"-" db:"hash"`
	CreatedAt  time.Time  `json:"created_at" db:"created_at"`
	CreatedBy  string     `json:"created_by" db:"created_by"`
	ExpiresAt  *time.Time `json:"expires_at" db:"expires_at"`
	LastUsedAt *time.Time `json:"last_used_at" db:"last_used_at"`
	// Token is the whole token, set only in the answer that creates it.
	Token string `json:"token,omitempty" db:"-"`
}

// Param is a declared parameter of a script tool.
type Param struct {
	Name        string   `json:"name"`
	Type        string   `json:"type"`
	Description string   `json:"description"`
	Required    bool     `json:"required"`
	Sensitive   bool     `json:"sensitive"`
	MaxLength   int      `json:"max_length,omitempty"`
	Pattern     string   `json:"pattern,omitempty"`
	Min         *int64   `json:"min,omitempty"`
	Max         *int64   `json:"max,omitempty"`
	Values      []string `json:"values,omitempty"`

	re *regexp.Regexp
}

// Variable is the script variable that holds the parameter's value.
func (p *Param) Variable() string { return "PROCY_PARAM_" + strings.ToUpper(p.Name) }

// ScriptSpec is a script tool: one library entry at a pinned version.
type ScriptSpec struct {
	EntryID string  `json:"entry_id"`
	Version int     `json:"version"`
	Params  []Param `json:"params"`
}

// SecretHeader is a request header whose value comes from the vault.
type SecretHeader struct {
	Name    string `json:"name"`
	VaultID int    `json:"vault_id"`
	Prefix  string `json:"prefix"`
	// RequiredGroup is the vault value's group when it was published (the call reads the value as that group).
	RequiredGroup string `json:"required_group,omitempty"`
}

// HTTPSpec is an HTTP tool: requests to one service behind the devices.
type HTTPSpec struct {
	Host             string         `json:"host"`
	Port             int            `json:"port"`
	TLS              bool           `json:"tls"`
	TLSServerName    string         `json:"tls_server_name"`
	TLSSkipVerify    bool           `json:"tls_skip_verify"`
	Methods          []string       `json:"methods"`
	PathPrefixes     []string       `json:"path_prefixes"`
	MaxResponseBytes int            `json:"max_response_bytes"`
	TimeoutSec       int            `json:"timeout_sec"`
	SecretHeaders    []SecretHeader `json:"secret_headers"`
}

// Tool is a published tool.
type Tool struct {
	ID          string      `json:"id"`
	Name        string      `json:"name"`
	Title       string      `json:"title"`
	Description string      `json:"description"`
	Kind        string      `json:"kind"`
	Approval    string      `json:"approval"`
	Enabled     bool        `json:"enabled"`
	Version     int         `json:"version"`
	ClientIDs   []string    `json:"client_ids"`
	AgentIDs    []string    `json:"agent_ids"`
	Script      *ScriptSpec `json:"script,omitempty"`
	HTTP        *HTTPSpec   `json:"http,omitempty"`
	CreatedAt   time.Time   `json:"created_at"`
	CreatedBy   string      `json:"created_by"`
	UpdatedAt   time.Time   `json:"updated_at"`
	UpdatedBy   string      `json:"updated_by"`
}

// Spec is the part of a tool kept as JSON.
type Spec struct {
	ClientIDs []string    `json:"client_ids"`
	AgentIDs  []string    `json:"agent_ids"`
	Script    *ScriptSpec `json:"script,omitempty"`
	HTTP      *HTTPSpec   `json:"http,omitempty"`
}

// Spec returns the JSON part of t.
func (t *Tool) Spec() Spec {
	return Spec{ClientIDs: t.ClientIDs, AgentIDs: t.AgentIDs, Script: t.Script, HTTP: t.HTTP}
}

// SetSpec sets the JSON part of t.
func (t *Tool) SetSpec(s Spec) {
	t.ClientIDs, t.AgentIDs, t.Script, t.HTTP = s.ClientIDs, s.AgentIDs, s.Script, s.HTTP
}

// PublishedTo reports whether the agent agentID may use t.
func (t *Tool) PublishedTo(agentID string) bool {
	return t.Enabled && slices.Contains(t.AgentIDs, agentID)
}

// NeedsApproval reports whether a call with method (HTTP; "" for scripts) needs a person's approval.
func (t *Tool) NeedsApproval(method string) bool {
	switch t.Approval {
	case ApprovalNever:
		return false
	case ApprovalWrites:
		return !readMethod(method)
	}
	return true
}

func readMethod(m string) bool { return m == http.MethodGet || m == http.MethodHead }

// ReadOnly reports whether no call of t can need approval as a write: an HTTP tool of GET and HEAD only.
func (t *Tool) ReadOnly() bool {
	if t.Kind != KindHTTP || t.HTTP == nil {
		return false
	}
	for _, m := range t.HTTP.Methods {
		if !readMethod(m) {
			return false
		}
	}
	return true
}

var allowedMethods = []string{http.MethodGet, http.MethodHead, http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete}

// Validate checks t (its shape; the library entry, devices, agents and vault values are checked by the service) and
// fills in the defaults: read-only HTTP, scripts that need approval.
func (t *Tool) Validate() error {
	t.Name = strings.TrimSpace(t.Name)
	t.Title = strings.TrimSpace(t.Title)
	t.Description = strings.TrimSpace(t.Description)
	switch {
	case !toolNameRE.MatchString(t.Name):
		return invalid("the name of a tool is 1 to 64 letters, digits, '_', '.' and '-'")
	case strings.HasPrefix(strings.ToLower(t.Name), ReservedToolPrefix):
		return invalid("tool names starting with %q are reserved", ReservedToolPrefix)
	case len([]rune(t.Title)) > 200:
		return invalid("the title is longer than 200 characters")
	case len([]rune(t.Description)) > MaxDescription:
		return invalid("the description is longer than %d characters", MaxDescription)
	case len(t.ClientIDs) > MaxDevicesPerTool:
		return invalid("a tool is published on at most %d devices", MaxDevicesPerTool)
	}
	t.ClientIDs = uniq(t.ClientIDs)
	t.AgentIDs = uniq(t.AgentIDs)
	switch t.Kind {
	case KindScript:
		if t.Script == nil || t.HTTP != nil {
			return invalid("a script tool has script settings and no http settings")
		}
		if t.Approval == "" {
			t.Approval = ApprovalAlways
		}
		if err := t.Script.validate(); err != nil {
			return err
		}
	case KindHTTP:
		if t.HTTP == nil || t.Script != nil {
			return invalid("an HTTP tool has http settings and no script settings")
		}
		if t.Approval == "" {
			t.Approval = ApprovalWrites
		}
		if err := t.HTTP.validate(); err != nil {
			return err
		}
	default:
		return invalid("the kind of a tool is %q or %q", KindScript, KindHTTP)
	}
	switch t.Approval {
	case ApprovalAlways, ApprovalNever:
	case ApprovalWrites:
		if t.Kind != KindHTTP {
			return invalid("approval %q is for HTTP tools; a script tool's approval is %q or %q", ApprovalWrites, ApprovalAlways, ApprovalNever)
		}
	default:
		return invalid("approval is %q, %q or %q", ApprovalAlways, ApprovalWrites, ApprovalNever)
	}
	return nil
}

func uniq(in []string) []string {
	out := []string{}
	for _, s := range in {
		s = strings.TrimSpace(s)
		if s != "" && !slices.Contains(out, s) {
			out = append(out, s)
		}
	}
	return out
}

func (s *ScriptSpec) validate() error {
	if strings.TrimSpace(s.EntryID) == "" || s.Version < 1 {
		return invalid("choose a library entry and its version")
	}
	if len(s.Params) > MaxParams {
		return invalid("a tool has at most %d parameters", MaxParams)
	}
	seen := map[string]bool{}
	for i := range s.Params {
		p := &s.Params[i]
		if err := p.validate(); err != nil {
			return err
		}
		if seen[p.Name] || p.Name == "device" {
			return invalid("the parameter name %q is used twice or reserved", p.Name)
		}
		seen[p.Name] = true
	}
	return nil
}

func (p *Param) validate() error {
	p.Description = strings.TrimSpace(p.Description)
	if !paramNameRE.MatchString(p.Name) {
		return invalid("a parameter name is 1 to 40 lowercase letters, digits and '_', starting with a letter")
	}
	if len([]rune(p.Description)) > 500 {
		return invalid("the description of parameter %q is longer than 500 characters", p.Name)
	}
	switch p.Type {
	case ParamString:
		if p.MaxLength == 0 {
			p.MaxLength = DefaultStringLength
		}
		if p.MaxLength < 1 || p.MaxLength > MaxStringLength {
			return invalid("the longest value of parameter %q must be between 1 and %d", p.Name, MaxStringLength)
		}
		if p.Pattern != "" {
			re, err := regexp.Compile(`^(?:` + p.Pattern + `)$`)
			if err != nil {
				return invalid("the pattern of parameter %q isn't a valid regular expression: %v", p.Name, err)
			}
			p.re = re
		}
		p.Min, p.Max, p.Values = nil, nil, nil
	case ParamInteger:
		if p.Min != nil && p.Max != nil && *p.Min > *p.Max {
			return invalid("the minimum of parameter %q is above its maximum", p.Name)
		}
		p.MaxLength, p.Pattern, p.Values = 0, "", nil
	case ParamBoolean:
		p.MaxLength, p.Pattern, p.Min, p.Max, p.Values = 0, "", nil, nil, nil
	case ParamEnum:
		if len(p.Values) == 0 || len(p.Values) > 100 {
			return invalid("parameter %q needs 1 to 100 values", p.Name)
		}
		for _, v := range p.Values {
			if v == "" || len(v) > 200 || hasControl(v) {
				return invalid("the values of parameter %q are 1 to 200 characters without control characters", p.Name)
			}
		}
		p.MaxLength, p.Pattern, p.Min, p.Max = 0, "", nil, nil
	default:
		return invalid("the type of parameter %q is string, integer, boolean or enum", p.Name)
	}
	return nil
}

func hasControl(s string) bool {
	return strings.ContainsFunc(s, func(r rune) bool {
		return r < 0x20 || r == 0x7f || (r >= 0x80 && r < 0xa0) || r == 0x2028 || r == 0x2029
	})
}

// hop-by-hop and connection headers, and those the server sets: never from the vault
var reservedHeaders = []string{"host", "connection", "content-length", "transfer-encoding", "te", "trailer", "upgrade",
	"keep-alive", "proxy-connection", "proxy-authorization", "content-type", "expect"}

func (h *HTTPSpec) validate() error {
	h.Host = strings.TrimSpace(h.Host)
	if h.Host == "" {
		h.Host = "127.0.0.1"
	}
	if len(h.Host) > 253 || strings.ContainsFunc(h.Host, func(r rune) bool {
		return strings.ContainsRune("/[]@?#\\%", r) || r <= ' ' || r == 0x7f
	}) {
		return invalid("the host of the service isn't valid")
	}
	if h.Port == 0 {
		h.Port = 80
		if h.TLS {
			h.Port = 443
		}
	}
	if h.Port < 1 || h.Port > 65535 {
		return invalid("the port of the service must be between 1 and 65535")
	}
	if h.TLSServerName != "" && (len(h.TLSServerName) > 253 || hasControl(h.TLSServerName) || strings.ContainsAny(h.TLSServerName, " /")) {
		return invalid("the TLS server name isn't valid")
	}
	if len(h.Methods) == 0 {
		h.Methods = []string{http.MethodGet, http.MethodHead}
	}
	for i, m := range h.Methods {
		m = strings.ToUpper(strings.TrimSpace(m))
		if !slices.Contains(allowedMethods, m) {
			return invalid("methods are GET, HEAD, POST, PUT, PATCH and DELETE")
		}
		h.Methods[i] = m
	}
	h.Methods = uniq(h.Methods)
	if len(h.PathPrefixes) == 0 {
		return invalid("give at least one path prefix, such as /api/")
	}
	if len(h.PathPrefixes) > MaxPrefixes {
		return invalid("a tool has at most %d path prefixes", MaxPrefixes)
	}
	for i, p := range h.PathPrefixes {
		clean, err := CheckPrefix(p)
		if err != nil {
			return err
		}
		h.PathPrefixes[i] = clean
	}
	if h.MaxResponseBytes == 0 {
		h.MaxResponseBytes = DefaultMaxResponseBytes
	}
	if h.MaxResponseBytes < 1 || h.MaxResponseBytes > MaxMaxResponseBytes {
		return invalid("the largest response must be between 1 byte and %d bytes", MaxMaxResponseBytes)
	}
	if h.TimeoutSec == 0 {
		h.TimeoutSec = DefaultHTTPTimeoutSec
	}
	if h.TimeoutSec < 1 || h.TimeoutSec > MaxHTTPTimeoutSec {
		return invalid("the timeout must be between 1 and %d seconds", MaxHTTPTimeoutSec)
	}
	if len(h.SecretHeaders) > MaxSecretHeaders {
		return invalid("a tool has at most %d headers from the vault", MaxSecretHeaders)
	}
	seen := map[string]bool{}
	for _, s := range h.SecretHeaders {
		name := strings.ToLower(s.Name)
		if !headerNameRE.MatchString(s.Name) || slices.Contains(reservedHeaders, name) || seen[name] {
			return invalid("%q can't be a header from the vault", s.Name)
		}
		seen[name] = true
		if s.VaultID < 1 {
			return invalid("choose the vault value of header %q", s.Name)
		}
		if hasControl(s.Prefix) || len(s.Prefix) > 50 {
			return invalid("the prefix of header %q isn't valid", s.Name)
		}
	}
	return nil
}

// Call states.
const (
	CallWaiting   = "waiting"   // for a person's approval
	CallRunning   = "running"   // on the device
	CallDone      = "done"      // ran; outcome says how
	CallFailed    = "failed"    // couldn't run, or the device failed it
	CallDenied    = "denied"    // the approval was denied, canceled or ended before the call ran
	CallCancelled = "cancelled" //nolint:misspell // the stored and API value. Stopped: the agent left, was stopped, or agent access was turned off
	CallRefused   = "refused"   // not allowed (limits, approval required by a device's group, invalid parameters)
	CallExpired   = "expired"   // nobody decided in time
)

// Outcome is what came of a call, without its output.
type Outcome struct {
	ExitCode *int `json:"exit_code,omitempty"`
	// Status is a script job's status (successful, failed, unknown).
	Status     string `json:"status,omitempty"`
	HTTPStatus int    `json:"http_status,omitempty"`
	Bytes      int    `json:"bytes,omitempty"`
	Truncated  bool   `json:"truncated,omitempty"`
	Error      string `json:"error,omitempty"`
	DurationMS int64  `json:"duration_ms,omitempty"`
}

// Call is one call of a tool by an agent.
type Call struct {
	ID          string         `json:"id"`
	AgentID     string         `json:"agent_id"`
	ToolID      string         `json:"tool_id"`
	ToolVersion int            `json:"tool_version"`
	ClientID    string         `json:"client_id"`
	Fingerprint string         `json:"-"`
	State       string         `json:"state"`
	RequestID   string         `json:"request_id"`
	Params      map[string]any `json:"params"`
	Outcome     Outcome        `json:"outcome"`
	// Result is the text the agent got (kept for procy_call_status, at most a day).
	Result     string     `json:"-"`
	CreatedAt  time.Time  `json:"created_at"`
	StartedAt  *time.Time `json:"started_at"`
	FinishedAt *time.Time `json:"finished_at"`

	// set by the API, for people
	AgentName  string `json:"agent_name,omitempty"`
	ToolName   string `json:"tool_name,omitempty"`
	ClientName string `json:"client_name,omitempty"`
}

// CallFilter selects calls for ListCalls.
type CallFilter struct {
	AgentID string
	ToolID  string
	State   string
	Limit   int // 0: 100; at most 1000
}
