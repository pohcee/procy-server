package auditlog

import (
	"net/http"

	"github.com/pohcee/procy-server/server/api"
	"github.com/pohcee/procy-server/server/api/users"
)

// MaxValues is the most values of one kind that Values has: the latest.
const MaxValues = 1000

// Operation is an application and an action that entries have together.
type Operation struct {
	Application string `json:"application" db:"application"`
	Action      string `json:"action" db:"action"`
}

// Device is a client that entries name.
type Device struct {
	ID       string `json:"id" db:"client_id"`
	Hostname string `json:"hostname" db:"client_hostname"`
}

// Values are what the entries can be filtered by, latest first.
type Values struct {
	Usernames  []string    `json:"usernames"`
	Operations []Operation `json:"operations"`
	Devices    []Device    `json:"devices"`
	// Truncated: there are more than MaxValues of a kind; the oldest are missing.
	Truncated bool `json:"truncated"`
}

// Cut keeps MaxValues of each kind and sets Truncated if there were more. Kinds without a value are empty, not nil.
func (v Values) Cut() Values {
	if v.Usernames == nil {
		v.Usernames = []string{}
	}
	if v.Operations == nil {
		v.Operations = []Operation{}
	}
	if v.Devices == nil {
		v.Devices = []Device{}
	}
	if len(v.Usernames) > MaxValues {
		v.Usernames, v.Truncated = v.Usernames[:MaxValues], true
	}
	if len(v.Operations) > MaxValues {
		v.Operations, v.Truncated = v.Operations[:MaxValues], true
	}
	if len(v.Devices) > MaxValues {
		v.Devices, v.Truncated = v.Devices[:MaxValues], true
	}
	return v
}

// Values returns what the entries that user may see can be filtered by: administrators see all of the tenant, others
// their own, as in List.
func (a *AuditLog) Values(r *http.Request, user *users.User) (*api.SuccessPayload, error) {
	if a == nil || a.provider == nil { // turned off
		return &api.SuccessPayload{Data: Values{}.Cut()}, nil
	}
	username := ""
	if !user.IsAdmin() {
		if username = user.Username; username == "" {
			return nil, &NotAllowedError{"only members of group Administrators can see the entries of others"}
		}
	}
	v, err := a.provider.Values(r.Context(), username)
	if err != nil {
		return nil, err
	}
	return &api.SuccessPayload{Data: v}, nil
}
