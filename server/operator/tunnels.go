package operator

import (
	"context"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"github.com/gorilla/mux"

	"github.com/pohcee/procy-server/server/api"
	"github.com/pohcee/procy-server/server/tunnelactivity"
)

// The console's tunnel security view: the tunnel connections of every organization, by organization and by node,
// and two isolation checks (cross-organization sources and open tunnels). Addresses, ports, counts and timing only.

const (
	// defaultTunnelDays and maxTunnelDays are the default and the longest period of the summary; the
	// cross-organization check looks back defaultCrossOrgDays by default, at most maxTunnelDays (the retention).
	defaultTunnelDays   = 7
	defaultCrossOrgDays = 30
	maxTunnelDays       = 30
)

// TunnelQuery selects the connections of GET /operator/tunnel-activity; zero values don't filter.
type TunnelQuery struct {
	Org      string
	Node     string
	ClientID string
	// Status is a list of statuses (allowed, denied, failed).
	Status []string
	// State is active, closed or lost.
	State string
	// SourceIP is an address as tunnelactivity.NormalizeIP returns it.
	SourceIP string
	// Username: the person of connections through a sign-in.
	Username string
	Limit    int
	Offset   int
}

// TunnelConnection is a connection to a tunnel of an organization.
type TunnelConnection struct {
	Org     string `json:"org"`
	OrgName string `json:"org_name"`
	tunnelactivity.Row
}

// TunnelTotals are the connections of every organization together.
type TunnelTotals struct {
	Allowed        int64 `json:"allowed"`
	Denied         int64 `json:"denied"`
	DeniedAttempts int64 `json:"denied_attempts"`
	Failed         int64 `json:"failed"`
	// Active are the connections open now, whenever they started.
	Active          int64 `json:"active"`
	DistinctSources int64 `json:"distinct_sources"`
}

// TunnelOrganization is an organization's tunnel activity, with its open tunnels.
type TunnelOrganization struct {
	Org             string     `json:"org"`
	OrgName         string     `json:"org_name"`
	Allowed         int64      `json:"allowed"`
	Denied          int64      `json:"denied"`
	DeniedAttempts  int64      `json:"denied_attempts"`
	Failed          int64      `json:"failed"`
	DistinctSources int64      `json:"distinct_sources"`
	OpenTunnels     int64      `json:"open_tunnels"`
	LastAt          *time.Time `json:"last_at"`
}

// TunnelNode is the tunnel activity a node carried.
type TunnelNode struct {
	NodeID         string `json:"node_id"`
	Allowed        int64  `json:"allowed"`
	Denied         int64  `json:"denied"`
	DeniedAttempts int64  `json:"denied_attempts"`
	Failed         int64  `json:"failed"`
}

// TunnelSummary is GET /operator/tunnel-activity/summary.
type TunnelSummary struct {
	Days   int          `json:"days"`
	Totals TunnelTotals `json:"totals"`
	// Organizations are those with activity or open tunnels, by id.
	Organizations []TunnelOrganization `json:"organizations"`
	Nodes         []TunnelNode         `json:"nodes"`
	// CrossOrgSignals are the rows of the cross-organization check over the same period.
	CrossOrgSignals int64 `json:"cross_org_signals"`
	OpenTunnels     int64 `json:"open_tunnels"`
}

// TunnelOrgRef names an organization of the tunnel views ("Operators" for the system tenant).
type TunnelOrgRef struct {
	Org     string `json:"org"`
	OrgName string `json:"org_name"`
}

// CrossOrgSource is an address with allowed connections to Org's tunnels that, in the period, had API sessions in
// other organizations (OtherOrgs) and none in Org.
type CrossOrgSource struct {
	Org         string         `json:"org"`
	OrgName     string         `json:"org_name"`
	SourceIP    string         `json:"source_ip"`
	Connections int64          `json:"connections"`
	FirstAt     time.Time      `json:"first_at"`
	LastAt      time.Time      `json:"last_at"`
	TunnelIDs   []string       `json:"tunnel_ids"`
	ClientIDs   []string       `json:"client_ids"`
	OtherOrgs   []TunnelOrgRef `json:"other_orgs"`
}

// OpenTunnel is a tunnel without an ACL (open to any address) of a device with a live session.
type OpenTunnel struct {
	Org        string `json:"org"`
	OrgName    string `json:"org_name"`
	ClientID   string `json:"client_id"`
	ClientName string `json:"client_name"`
	TunnelID   string `json:"tunnel_id"`
	NodeID     string `json:"node_id"`
	LocalPort  int    `json:"local_port"`
	Remote     string `json:"remote"`
	Scheme     string `json:"scheme"`
	Protocol   string `json:"protocol"`
}

// TunnelActivity is the storage of the tunnel security view (part of Service).
type TunnelActivity interface {
	// TunnelConnections returns a page of the organizations' tunnel connections, newest first, and how many match.
	TunnelConnections(ctx context.Context, q TunnelQuery) ([]TunnelConnection, int64, error)
	// TunnelSummary returns the tunnel activity of the connections that started in [from, to) (Days left 0), with
	// the cross-organization check since from and the open tunnels now.
	TunnelSummary(ctx context.Context, from, to time.Time) (*TunnelSummary, error)
	// TunnelCrossOrg returns the cross-organization sources since from, newest last connection first.
	TunnelCrossOrg(ctx context.Context, from time.Time) ([]CrossOrgSource, error)
	// OpenTunnels returns the tunnels without an ACL of the devices with a live session.
	OpenTunnels(ctx context.Context) ([]OpenTunnel, error)
}

// mountTunnels registers the tunnel security routes.
func (h *Handler) mountTunnels(r *mux.Router) {
	r.HandleFunc("/tunnel-activity", h.tunnelConnections).Methods(http.MethodGet)
	r.HandleFunc("/tunnel-activity/summary", h.tunnelSummary).Methods(http.MethodGet)
	r.HandleFunc("/tunnel-activity/cross-org", h.tunnelCrossOrg).Methods(http.MethodGet)
	r.HandleFunc("/tunnel-activity/open-tunnels", h.openTunnels).Methods(http.MethodGet)
}

// intQuery reads ?key= (def when absent, minimum to maximum).
func intQuery(r *http.Request, key string, def, minimum, maximum int) (int, error) {
	s := r.URL.Query().Get(key)
	if s == "" {
		return def, nil
	}
	n, err := strconv.Atoi(s)
	if err != nil || n < minimum || n > maximum {
		return 0, fmt.Errorf("%w: %s must be %d to %d", ErrInvalid, key, minimum, maximum)
	}
	return n, nil
}

func parseTunnelQuery(r *http.Request) (TunnelQuery, error) {
	v := r.URL.Query()
	q := TunnelQuery{Org: v.Get("org"), Node: v.Get("node"), ClientID: v.Get("client_id"), State: v.Get("state"),
		Username: v.Get("username")}
	ss, err := tunnelactivity.ParseStatuses(v.Get("status"))
	if err != nil {
		return q, fmt.Errorf("%w: %v", ErrInvalid, err)
	}
	for _, s := range ss {
		q.Status = append(q.Status, string(s))
	}
	if q.State != "" && !tunnelactivity.ValidState(tunnelactivity.State(q.State)) {
		return q, fmt.Errorf("%w: state must be active, closed or lost", ErrInvalid)
	}
	if s := v.Get("source_ip"); s != "" {
		if q.SourceIP, err = tunnelactivity.NormalizeIP(s); err != nil {
			return q, fmt.Errorf("%w: %v", ErrInvalid, err)
		}
	}
	if q.Limit, err = intQuery(r, "limit", tunnelactivity.DefaultLimit, 1, tunnelactivity.MaxLimit); err != nil {
		return q, err
	}
	if q.Offset, err = intQuery(r, "offset", 0, 0, 1<<31-1); err != nil {
		return q, err
	}
	return q, nil
}

func (h *Handler) tunnelConnections(w http.ResponseWriter, r *http.Request) {
	q, err := parseTunnelQuery(r)
	if err != nil {
		h.fail(w, err)
		return
	}
	cs, total, err := h.svc.TunnelConnections(r.Context(), q)
	if err != nil {
		h.fail(w, err)
		return
	}
	if cs == nil {
		cs = []TunnelConnection{}
	}
	h.respond.JSON(w, http.StatusOK, &api.SuccessPayload{Data: cs, Meta: api.NewMeta(int(total))})
}

func (h *Handler) tunnelSummary(w http.ResponseWriter, r *http.Request) {
	days, err := intQuery(r, "days", defaultTunnelDays, 1, maxTunnelDays)
	if err != nil {
		h.fail(w, err)
		return
	}
	t := now().UTC()
	s, err := h.svc.TunnelSummary(r.Context(), t.Add(-time.Duration(days)*day), t)
	if err != nil {
		h.fail(w, err)
		return
	}
	s.Days = days
	if s.Organizations == nil {
		s.Organizations = []TunnelOrganization{}
	}
	if s.Nodes == nil {
		s.Nodes = []TunnelNode{}
	}
	h.respond.JSON(w, http.StatusOK, api.NewSuccessPayload(s))
}

func (h *Handler) tunnelCrossOrg(w http.ResponseWriter, r *http.Request) {
	days, err := intQuery(r, "days", defaultCrossOrgDays, 1, maxTunnelDays)
	if err != nil {
		h.fail(w, err)
		return
	}
	cs, err := h.svc.TunnelCrossOrg(r.Context(), now().UTC().Add(-time.Duration(days)*day))
	if err != nil {
		h.fail(w, err)
		return
	}
	if cs == nil {
		cs = []CrossOrgSource{}
	}
	h.respond.JSON(w, http.StatusOK, api.NewSuccessPayload(cs))
}

func (h *Handler) openTunnels(w http.ResponseWriter, r *http.Request) {
	ts, err := h.svc.OpenTunnels(r.Context())
	if err != nil {
		h.fail(w, err)
		return
	}
	if ts == nil {
		ts = []OpenTunnel{}
	}
	h.respond.JSON(w, http.StatusOK, api.NewSuccessPayload(ts))
}

// tunnelAttention are the overview's items of the isolation checks (cross-organization sources over the last
// defaultCrossOrgDays, open tunnels now). A check that fails is left out: the overview doesn't depend on it.
func (h *Handler) tunnelAttention(ctx context.Context, t time.Time) []AttentionItem {
	var out []AttentionItem
	if cs, err := h.svc.TunnelCrossOrg(ctx, t.Add(-defaultCrossOrgDays*day)); err == nil && len(cs) > 0 {
		n := int64(len(cs))
		out = append(out, AttentionItem{Kind: AttentionCrossOrgSources, Severity: SeverityWarning, Value: i64(n),
			Message: plural(n, "address", "addresses") + " used an organization's tunnels after signing in only to other organizations (30 days)"})
	}
	if ts, err := h.svc.OpenTunnels(ctx); err == nil && len(ts) > 0 {
		n := int64(len(ts))
		out = append(out, AttentionItem{Kind: AttentionOpenTunnels, Severity: SeverityWarning, Value: i64(n),
			Message: plural(n, "tunnel is", "tunnels are") + " open to any address (no ACL)"})
	}
	return out
}

func plural(n int64, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return fmt.Sprintf("%d %s", n, many)
}
