package auditlog

import (
	"context"
	"net/http"

	"github.com/jmoiron/sqlx"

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

// SelectValues reads the Values of a tenant from the table auditlog, of the entries of username only unless it is "".
// It reads both SQLite and Postgres.
func SelectValues(ctx context.Context, db sqlx.ExtContext, tenantID, username string) (Values, error) {
	v := Values{Usernames: []string{}, Operations: []Operation{}, Devices: []Device{}}
	where, args := " WHERE tenant_id = ?", []any{tenantID}
	if username != "" {
		where, args = where+" AND username = ?", append(args, username)
	}
	args = append(args, MaxValues+1)
	const latest = " ORDER BY max(timestamp) DESC LIMIT ?"
	for _, q := range []struct {
		into any
		sql  string
	}{
		{&v.Usernames, "SELECT username FROM auditlog" + where + " AND username <> '' GROUP BY username" + latest},
		{&v.Operations, "SELECT application, action FROM auditlog" + where + " GROUP BY application, action" + latest},
		{&v.Devices, "SELECT client_id, coalesce(max(client_hostname), '') AS client_hostname FROM auditlog" + where +
			" AND client_id <> '' GROUP BY client_id" + latest},
	} {
		if err := sqlx.SelectContext(ctx, db, q.into, db.Rebind(q.sql), args...); err != nil {
			return Values{}, err
		}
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
	return v, nil
}

// Values returns what the entries that user may see can be filtered by: administrators see all of the tenant, others
// their own, as in List.
func (a *AuditLog) Values(r *http.Request, user *users.User) (*api.SuccessPayload, error) {
	if a == nil || a.provider == nil { // turned off
		return &api.SuccessPayload{Data: Values{Usernames: []string{}, Operations: []Operation{}, Devices: []Device{}}}, nil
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
