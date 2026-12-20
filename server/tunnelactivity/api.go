package tunnelactivity

import (
	"errors"
	"fmt"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// ErrInvalid: a filter or query parameter is not valid; wrapped with the reason.
var ErrInvalid = errors.New("invalid tunnel activity query")

// Page limits of List.
const (
	DefaultLimit = 50
	MaxLimit     = 500
)

// Summary periods of the organization API, in hours.
const (
	DefaultSummaryHours = 24
	MaxSummaryHours     = 30 * 24
)

// ValidStatus reports whether s is a status.
func ValidStatus(s Status) bool {
	return s == StatusAllowed || s == StatusDenied || s == StatusFailed
}

// ValidState reports whether s is a state.
func ValidState(s State) bool {
	return s == StateActive || s == StateClosed || s == StateLost
}

// NormalizeIP returns the address s as stored (an IPv4 address mapped into IPv6 as the IPv4 address), or ErrInvalid.
func NormalizeIP(s string) (string, error) {
	a, err := netip.ParseAddr(strings.TrimSpace(s))
	if err != nil || a.Zone() != "" {
		return "", fmt.Errorf("%w: %q is not an IP address", ErrInvalid, s)
	}
	return a.Unmap().String(), nil
}

// ParseStatuses parses a comma list of statuses ("" is none).
func ParseStatuses(s string) ([]Status, error) {
	var out []Status
	for _, p := range strings.Split(s, ",") {
		if p = strings.TrimSpace(p); p == "" {
			continue
		}
		if !ValidStatus(Status(p)) {
			return nil, fmt.Errorf("%w: status must be a comma list of allowed, denied and failed", ErrInvalid)
		}
		out = append(out, Status(p))
	}
	return out, nil
}

// ParseFilter reads the organization API's query: filter[client_id], filter[tunnel_id], filter[node_id],
// filter[source_ip], filter[username], filter[status] (a comma list), filter[state], filter[since] and filter[until] (RFC 3339),
// page[limit] (default DefaultLimit, at most MaxLimit) and page[offset]. Errors wrap ErrInvalid.
func ParseFilter(q url.Values) (Filter, error) {
	f := Filter{
		ClientID: q.Get("filter[client_id]"),
		TunnelID: q.Get("filter[tunnel_id]"),
		NodeID:   q.Get("filter[node_id]"),
		Username: q.Get("filter[username]"),
		State:    State(q.Get("filter[state]")),
		Limit:    DefaultLimit,
	}
	var err error
	if s := q.Get("filter[source_ip]"); s != "" {
		if f.SourceIP, err = NormalizeIP(s); err != nil {
			return Filter{}, err
		}
	}
	if f.Status, err = ParseStatuses(q.Get("filter[status]")); err != nil {
		return Filter{}, err
	}
	if f.State != "" && !ValidState(f.State) {
		return Filter{}, fmt.Errorf("%w: state must be active, closed or lost", ErrInvalid)
	}
	for _, p := range []struct {
		key string
		to  *time.Time
	}{{"filter[since]", &f.Since}, {"filter[until]", &f.Until}} {
		if s := q.Get(p.key); s != "" {
			t, err := time.Parse(time.RFC3339, s)
			if err != nil {
				return Filter{}, fmt.Errorf("%w: %s must be an RFC 3339 time", ErrInvalid, p.key)
			}
			*p.to = t
		}
	}
	if f.Limit, err = intParam(q, "page[limit]", DefaultLimit, 1, MaxLimit); err != nil {
		return Filter{}, err
	}
	if f.Offset, err = intParam(q, "page[offset]", 0, 0, 1<<31-1); err != nil {
		return Filter{}, err
	}
	return f, nil
}

// ParseHours reads ?hours= of the summary (default DefaultSummaryHours, 1 to MaxSummaryHours).
func ParseHours(q url.Values) (int, error) {
	return intParam(q, "hours", DefaultSummaryHours, 1, MaxSummaryHours)
}

func intParam(q url.Values, key string, def, minimum, maximum int) (int, error) {
	s := q.Get(key)
	if s == "" {
		return def, nil
	}
	n, err := strconv.Atoi(s)
	if err != nil || n < minimum || n > maximum {
		return 0, fmt.Errorf("%w: %s must be a whole number from %d to %d", ErrInvalid, key, minimum, maximum)
	}
	return n, nil
}

// Row is a connection as the API returns it: id is the connection's key, and the tenant is left out (it is the
// caller's, or named by the operator API's own fields).
type Row struct {
	ID             string     `json:"id"`
	ClientID       string     `json:"client_id"`
	ClientName     string     `json:"client_name"`
	TunnelID       string     `json:"tunnel_id"`
	NodeID         string     `json:"node_id"`
	Protocol       Protocol   `json:"protocol"`
	Scheme         string     `json:"scheme"`
	LocalPort      int        `json:"local_port"`
	Remote         string     `json:"remote"`
	SourceIP       string     `json:"source_ip"`
	SourcePort     int        `json:"source_port"`
	Status         Status     `json:"status"`
	Reason         string     `json:"reason"`
	Attempts       int        `json:"attempts"`
	StartedAt      time.Time  `json:"started_at"`
	EndedAt        *time.Time `json:"ended_at"`
	State          State      `json:"state"`
	BytesToDevice  int64      `json:"bytes_to_device"`
	BytesToUser    int64      `json:"bytes_to_user"`
	SourceFamiliar *bool      `json:"source_familiar"`
	Username       string     `json:"username"`   // who opened it through a sign-in; "" for a public port
	Encryption     string     `json:"encryption"` // EncryptionDevice, EncryptionServer, or "" for a public port
}

// RowOf is e as the API returns it.
func RowOf(e Entry) Row {
	return Row{ID: e.Key, ClientID: e.ClientID, ClientName: e.ClientName, TunnelID: e.TunnelID, NodeID: e.NodeID,
		Protocol: e.Protocol, Scheme: e.Scheme, LocalPort: e.LocalPort, Remote: e.Remote, SourceIP: e.SourceIP,
		SourcePort: e.SourcePort, Status: e.Status, Reason: e.Reason, Attempts: e.Attempts, StartedAt: e.StartedAt,
		EndedAt: e.EndedAt, State: e.State, BytesToDevice: e.BytesToDevice, BytesToUser: e.BytesToUser,
		SourceFamiliar: e.SourceFamiliar, Username: e.Username, Encryption: e.Encryption}
}
