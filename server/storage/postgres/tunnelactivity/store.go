// Package tunnelactivity is the Postgres tunnelactivity.Reader: an organization's tunnel connections
// (tunnel_connections, migration 1900) read on the application role under row-level security, in a transaction of
// the context's tenant.
package tunnelactivity

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/jmoiron/sqlx"

	"github.com/pohcee/procy-server/server/storage/postgres"
	ta "github.com/pohcee/procy-server/server/tunnelactivity"
	"github.com/pohcee/procy-server/share/tenant"
)

// Store reads the tunnel connections of the context's tenant.
type Store struct {
	db *sqlx.DB
}

var _ ta.Reader = (*Store)(nil)

// New returns the reader on db (shared).
func New(db *sqlx.DB) *Store { return &Store{db: db} }

// stateExpr is a connection's state (c, with its node n LEFT JOINed): closed when it ended or was never let through
// (denied or failed attempts hold nothing open); active when not, on a node that heartbeats (rport_node_live_for)
// and whose process started before it; lost otherwise (the node restarted, went away or reports no start).
const stateExpr = `CASE WHEN c.ended_at IS NOT NULL OR c.status <> 'allowed' THEN 'closed'
	WHEN n.started_at <= c.started_at AND n.heartbeat_at > now() - rport_node_live_for() THEN 'active'
	ELSE 'lost' END`

// familiarExpr: the source of connection c had an API session with c's tenant or signed in to it (audit log) in the
// last 30 days.
const familiarExpr = `EXISTS (SELECT 1 FROM rport_signin_addresses(now() - interval '30 days') s
	WHERE s.tenant_id = c.tenant_id AND s.ip = rport_ip(host(c.source_ip)))`

type row struct {
	Key           string     `db:"conn_key"`
	NodeID        string     `db:"node_id"`
	ClientID      string     `db:"client_id"`
	TunnelID      string     `db:"tunnel_id"`
	Protocol      string     `db:"protocol"`
	Scheme        string     `db:"scheme"`
	LocalPort     int        `db:"local_port"`
	Remote        string     `db:"remote"`
	SourceIP      string     `db:"source_ip"`
	SourcePort    int        `db:"source_port"`
	Status        string     `db:"status"`
	Reason        string     `db:"reason"`
	Attempts      int        `db:"attempts"`
	StartedAt     time.Time  `db:"started_at"`
	EndedAt       *time.Time `db:"ended_at"`
	BytesToDevice int64      `db:"bytes_to_device"`
	BytesToUser   int64      `db:"bytes_to_user"`
	State         string     `db:"state"`
	ClientName    string     `db:"client_name"`
	Familiar      bool       `db:"source_familiar"`
	Username      string     `db:"username"`
	Encryption    string     `db:"encryption"`
	Path          string     `db:"path"`
}

func (r row) entry(tid tenant.ID) ta.Entry {
	familiar := &r.Familiar
	if r.Protocol == string(ta.ProtocolDoor) { // an address in the organization's own network: nobody signs in from it
		familiar = nil
	}
	e := ta.Entry{Connection: ta.Connection{Key: r.Key, TenantID: tid, NodeID: r.NodeID, ClientID: r.ClientID,
		TunnelID: r.TunnelID, Protocol: ta.Protocol(r.Protocol), Scheme: r.Scheme, LocalPort: r.LocalPort,
		Remote: r.Remote, SourceIP: r.SourceIP, SourcePort: r.SourcePort, Status: ta.Status(r.Status),
		Reason: r.Reason, Attempts: r.Attempts, StartedAt: r.StartedAt.UTC(), BytesToDevice: r.BytesToDevice,
		BytesToUser: r.BytesToUser, Username: r.Username, Encryption: r.Encryption, Path: r.Path},
		State: ta.State(r.State), ClientName: r.ClientName, SourceFamiliar: familiar}
	if r.EndedAt != nil {
		t := r.EndedAt.UTC()
		e.EndedAt = &t
	}
	return e
}

// where is the WHERE clause of f (the tenant first, also checked by row-level security) and its arguments.
func where(tid tenant.ID, f ta.Filter) (string, []any, error) {
	conds := []string{"c.tenant_id = $1"}
	args := []any{string(tid)}
	add := func(cond string, v any) {
		args = append(args, v)
		conds = append(conds, fmt.Sprintf(cond, len(args)))
	}
	if f.ClientID != "" {
		add("c.client_id = $%d", f.ClientID)
	}
	if f.TunnelID != "" {
		add("c.tunnel_id = $%d", f.TunnelID)
	}
	if f.NodeID != "" {
		add("c.node_id = $%d", f.NodeID)
	}
	if f.Username != "" {
		add("c.username = $%d", f.Username)
	}
	if f.SourceIP != "" {
		ip, err := ta.NormalizeIP(f.SourceIP)
		if err != nil {
			return "", nil, err
		}
		add("c.source_ip = $%d::inet", ip)
	}
	if len(f.Status) > 0 {
		ss := make([]string, 0, len(f.Status))
		for _, s := range f.Status {
			if !ta.ValidStatus(s) {
				return "", nil, fmt.Errorf("%w: status %q", ta.ErrInvalid, s)
			}
			ss = append(ss, string(s))
		}
		add("c.status = ANY (string_to_array($%d, ','))", strings.Join(ss, ","))
	}
	if f.State != "" {
		if !ta.ValidState(f.State) {
			return "", nil, fmt.Errorf("%w: state %q", ta.ErrInvalid, f.State)
		}
		add("("+stateExpr+") = $%d", string(f.State))
	}
	if !f.Since.IsZero() {
		add("c.started_at >= $%d", f.Since)
	}
	if !f.Until.IsZero() {
		add("c.started_at < $%d", f.Until)
	}
	return " WHERE " + strings.Join(conds, " AND "), args, nil
}

// List implements tunnelactivity.Reader: a page of the context's tenant's connections, newest first.
func (s *Store) List(ctx context.Context, f ta.Filter) ([]ta.Entry, int64, error) {
	tid, err := postgres.TenantOf(ctx)
	if err != nil {
		return nil, 0, err
	}
	w, args, err := where(tid, f)
	if err != nil {
		return nil, 0, err
	}
	limit := f.Limit
	if limit <= 0 {
		limit = ta.DefaultLimit
	}
	limit = min(limit, ta.MaxLimit)
	offset := max(f.Offset, 0)
	const from = " FROM tunnel_connections c LEFT JOIN nodes n ON n.node_id = c.node_id"
	out := []ta.Entry{}
	var total int64
	err = postgres.InTenant(ctx, s.db, func(tx *sqlx.Tx) error {
		if err := tx.GetContext(ctx, &total, "SELECT count(*)"+from+w, args...); err != nil {
			return err
		}
		var rows []row
		q := `SELECT c.conn_key, c.node_id, c.client_id, c.tunnel_id, c.protocol, c.scheme, c.local_port, c.remote,
			host(c.source_ip) AS source_ip, c.source_port, c.status, c.reason, c.attempts, c.started_at, c.ended_at,
			c.bytes_to_device, c.bytes_to_user, c.username, c.encryption, c.path, ` + stateExpr + ` AS state,
			coalesce((SELECT rport_doc(r.details) ->> 'name' FROM client_records r
			          WHERE r.tenant_id = c.tenant_id AND r.id = c.client_id LIMIT 1), '') AS client_name,
			` + familiarExpr + ` AS source_familiar` + from + w +
			fmt.Sprintf(" ORDER BY c.started_at DESC, c.id DESC LIMIT %d OFFSET %d", limit, offset)
		if err := tx.SelectContext(ctx, &rows, q, args...); err != nil {
			return err
		}
		for _, r := range rows {
			out = append(out, r.entry(tid))
		}
		return nil
	})
	if err != nil {
		return nil, 0, err
	}
	return out, total, nil
}

// Values implements tunnelactivity.Reader: what the context's tenant's connections can be filtered by.
func (s *Store) Values(ctx context.Context) (ta.Values, error) {
	tid, err := postgres.TenantOf(ctx)
	if err != nil {
		return ta.Values{}, err
	}
	var v ta.Values
	err = postgres.InTenant(ctx, s.db, func(tx *sqlx.Tx) error {
		for _, k := range []struct {
			value, cond string
			into        *[]string
		}{
			{"username", " AND username <> ''", &v.Usernames},
			{"host(source_ip)", "", &v.SourceIPs},
			{"node_id", " AND node_id <> ''", &v.NodeIDs},
		} {
			if err := tx.SelectContext(ctx, k.into, "SELECT "+k.value+" FROM tunnel_connections WHERE tenant_id = $1"+k.cond+
				" GROUP BY 1 ORDER BY max(started_at) DESC LIMIT $2", string(tid), ta.MaxValues+1); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return ta.Values{}, err
	}
	return v.Cut(), nil
}

// TunnelCounts counts the connections of the context's tenant's tunnel tunnelID (a door's ID) that started at or
// after since.
func (s *Store) TunnelCounts(ctx context.Context, tunnelID string, since time.Time) (ta.Counts, error) {
	var c ta.Counts
	tid, err := postgres.TenantOf(ctx)
	if err != nil {
		return c, err
	}
	err = postgres.InTenant(ctx, s.db, func(tx *sqlx.Tx) error {
		return tx.GetContext(ctx, &c, `SELECT
				count(*) FILTER (WHERE status = 'allowed') AS connections,
				coalesce(sum(attempts) FILTER (WHERE status = 'denied'), 0) AS denied,
				count(*) FILTER (WHERE status = 'failed') AS failed,
				coalesce(sum(bytes_to_device + bytes_to_user), 0)::bigint AS bytes
			FROM tunnel_connections WHERE tenant_id = $1 AND tunnel_id = $2 AND started_at >= $3`,
			string(tid), tunnelID, since)
	})
	return c, err
}

// Summary implements tunnelactivity.Reader: the connections that started since since, the connections active now
// (whenever they started) and the activity per node.
func (s *Store) Summary(ctx context.Context, since time.Time) (ta.Summary, error) {
	tid, err := postgres.TenantOf(ctx)
	if err != nil {
		return ta.Summary{}, err
	}
	out := ta.Summary{Since: since.UTC(), ByNode: []ta.NodeCount{}}
	var unfamiliar int64
	err = postgres.InTenant(ctx, s.db, func(tx *sqlx.Tx) error {
		var tot struct {
			Allowed        int64 `db:"allowed"`
			Denied         int64 `db:"denied"`
			DeniedAttempts int64 `db:"denied_attempts"`
			Failed         int64 `db:"failed"`
			Distinct       int64 `db:"distinct_sources"`
			Unfamiliar     int64 `db:"unfamiliar_sources"`
			Active         int64 `db:"active"`
		}
		if err := tx.GetContext(ctx, &tot, `SELECT
				count(*) FILTER (WHERE c.status = 'allowed') AS allowed,
				count(*) FILTER (WHERE c.status = 'denied') AS denied,
				coalesce(sum(c.attempts) FILTER (WHERE c.status = 'denied'), 0) AS denied_attempts,
				count(*) FILTER (WHERE c.status = 'failed') AS failed,
				count(DISTINCT c.source_ip) AS distinct_sources,
				count(DISTINCT c.source_ip) FILTER (WHERE c.status = 'allowed' AND c.protocol <> 'door' AND NOT `+familiarExpr+`) AS unfamiliar_sources,
				(SELECT count(*) FROM tunnel_connections c JOIN nodes n ON n.node_id = c.node_id
				 WHERE c.tenant_id = $1 AND c.ended_at IS NULL AND c.status = 'allowed' AND n.started_at <= c.started_at
				   AND n.heartbeat_at > now() - rport_node_live_for()) AS active
			FROM tunnel_connections c WHERE c.tenant_id = $1 AND c.started_at >= $2`, string(tid), since); err != nil {
			return err
		}
		out.Allowed, out.Denied, out.DeniedAttempts, out.Failed = tot.Allowed, tot.Denied, tot.DeniedAttempts, tot.Failed
		out.DistinctSources, out.Active, unfamiliar = tot.Distinct, tot.Active, tot.Unfamiliar
		var nodes []struct {
			NodeID         string `db:"node_id"`
			Allowed        int64  `db:"allowed"`
			Denied         int64  `db:"denied"`
			DeniedAttempts int64  `db:"denied_attempts"`
			Failed         int64  `db:"failed"`
		}
		if err := tx.SelectContext(ctx, &nodes, `SELECT c.node_id,
				count(*) FILTER (WHERE c.status = 'allowed') AS allowed,
				count(*) FILTER (WHERE c.status = 'denied') AS denied,
				coalesce(sum(c.attempts) FILTER (WHERE c.status = 'denied'), 0) AS denied_attempts,
				count(*) FILTER (WHERE c.status = 'failed') AS failed
			FROM tunnel_connections c WHERE c.tenant_id = $1 AND c.started_at >= $2
			GROUP BY c.node_id ORDER BY c.node_id`, string(tid), since); err != nil {
			return err
		}
		for _, n := range nodes {
			out.ByNode = append(out.ByNode, ta.NodeCount{NodeID: n.NodeID, Allowed: n.Allowed, Denied: n.Denied,
				DeniedAttempts: n.DeniedAttempts, Failed: n.Failed})
		}
		return nil
	})
	if err != nil {
		return ta.Summary{}, err
	}
	out.UnfamiliarSources = &unfamiliar
	return out, nil
}
