package pgserver

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/jmoiron/sqlx"

	"github.com/pohcee/procy-server/server/operator"
	"github.com/pohcee/procy-server/server/tunnelactivity"
)

// The console's tunnel security view: the reads across organizations of migration 1910, in the system tenant.

type tunnelConnRow struct {
	Org            string     `db:"org"`
	OrgName        string     `db:"org_name"`
	Key            string     `db:"conn_key"`
	NodeID         string     `db:"node_id"`
	ClientID       string     `db:"client_id"`
	ClientName     string     `db:"client_name"`
	TunnelID       string     `db:"tunnel_id"`
	Protocol       string     `db:"protocol"`
	Scheme         string     `db:"scheme"`
	LocalPort      int        `db:"local_port"`
	Remote         string     `db:"remote"`
	SourceIP       string     `db:"source_ip"`
	SourcePort     int        `db:"source_port"`
	Status         string     `db:"status"`
	Reason         string     `db:"reason"`
	Attempts       int        `db:"attempts"`
	StartedAt      time.Time  `db:"started_at"`
	EndedAt        *time.Time `db:"ended_at"`
	BytesToDevice  int64      `db:"bytes_to_device"`
	BytesToUser    int64      `db:"bytes_to_user"`
	State          string     `db:"state"`
	SourceFamiliar bool       `db:"source_familiar"`
	Total          int64      `db:"total"`
	Username       string     `db:"username"`
	Encryption     string     `db:"encryption"`
}

func (r tunnelConnRow) connection() operator.TunnelConnection {
	familiar := &r.SourceFamiliar
	if r.Protocol == string(tunnelactivity.ProtocolDoor) { // an address in the organization's own network
		familiar = nil
	}
	return operator.TunnelConnection{Org: r.Org, OrgName: r.OrgName, Row: tunnelactivity.Row{ID: r.Key,
		ClientID: r.ClientID, ClientName: r.ClientName, TunnelID: r.TunnelID, NodeID: r.NodeID,
		Protocol: tunnelactivity.Protocol(r.Protocol), Scheme: r.Scheme, LocalPort: r.LocalPort, Remote: r.Remote,
		SourceIP: r.SourceIP, SourcePort: r.SourcePort, Status: tunnelactivity.Status(r.Status), Reason: r.Reason,
		Attempts: r.Attempts, StartedAt: r.StartedAt.UTC(), EndedAt: utc(r.EndedAt),
		State: tunnelactivity.State(r.State), BytesToDevice: r.BytesToDevice, BytesToUser: r.BytesToUser,
		SourceFamiliar: familiar, Username: r.Username, Encryption: r.Encryption}}
}

// nullable is s as a function argument: NULL when empty (doesn't filter).
func nullable(s string) any {
	if s == "" {
		return nil
	}
	return s
}

const tunnelConnSQL = "SELECT * FROM rport_operator_tunnel_connections($1, $2, $3, $4::text[], $5, $6::inet, $7, $8, $9)"

// TunnelConnections implements operator.Service.
func (o *Operator) TunnelConnections(ctx context.Context, q operator.TunnelQuery) ([]operator.TunnelConnection, int64, error) {
	var status any
	if len(q.Status) > 0 {
		status = "{" + strings.Join(q.Status, ",") + "}"
	}
	args := []any{nullable(q.Org), nullable(q.Node), nullable(q.ClientID), status, nullable(q.State), nullable(q.SourceIP), nullable(q.Username)}
	if q.Limit <= 0 {
		q.Limit = tunnelactivity.DefaultLimit
	}
	out := []operator.TunnelConnection{}
	var total int64
	err := o.inSystem(ctx, func(tx *sqlx.Tx) error {
		var rows []tunnelConnRow
		if err := tx.SelectContext(ctx, &rows, tunnelConnSQL, append(args, q.Limit, q.Offset)...); err != nil {
			return err
		}
		for _, r := range rows {
			out = append(out, r.connection())
			total = r.Total
		}
		if len(rows) == 0 && q.Offset > 0 {
			// a page past the end has no row to carry the count
			if err := tx.SelectContext(ctx, &rows, tunnelConnSQL, append(args, 1, 0)...); err != nil {
				return err
			}
			if len(rows) > 0 {
				total = rows[0].Total
			}
		}
		return nil
	})
	if err != nil {
		return nil, 0, err
	}
	return out, total, nil
}

type tunnelSummaryRow struct {
	Kind            string     `db:"kind"`
	Key             string     `db:"key"`
	Name            string     `db:"name"`
	Allowed         int64      `db:"allowed"`
	Denied          int64      `db:"denied"`
	DeniedAttempts  int64      `db:"denied_attempts"`
	Failed          int64      `db:"failed"`
	Active          int64      `db:"active"`
	DistinctSources int64      `db:"distinct_sources"`
	OpenTunnels     int64      `db:"open_tunnels"`
	LastAt          *time.Time `db:"last_at"`
}

// TunnelSummary implements operator.Service: three statements.
func (o *Operator) TunnelSummary(ctx context.Context, from, to time.Time) (*operator.TunnelSummary, error) {
	out := &operator.TunnelSummary{Organizations: []operator.TunnelOrganization{}, Nodes: []operator.TunnelNode{}}
	err := o.inSystem(ctx, func(tx *sqlx.Tx) error {
		var rows []tunnelSummaryRow
		if err := tx.SelectContext(ctx, &rows, "SELECT * FROM rport_operator_tunnel_summary($1, $2)", from, to); err != nil {
			return err
		}
		for _, r := range rows {
			switch r.Kind {
			case "total":
				out.Totals = operator.TunnelTotals{Allowed: r.Allowed, Denied: r.Denied, DeniedAttempts: r.DeniedAttempts,
					Failed: r.Failed, Active: r.Active, DistinctSources: r.DistinctSources}
				out.OpenTunnels = r.OpenTunnels
			case "org":
				out.Organizations = append(out.Organizations, operator.TunnelOrganization{Org: r.Key, OrgName: r.Name,
					Allowed: r.Allowed, Denied: r.Denied, DeniedAttempts: r.DeniedAttempts, Failed: r.Failed,
					DistinctSources: r.DistinctSources, OpenTunnels: r.OpenTunnels, LastAt: utc(r.LastAt)})
			case "node":
				out.Nodes = append(out.Nodes, operator.TunnelNode{NodeID: r.Key, Allowed: r.Allowed, Denied: r.Denied,
					DeniedAttempts: r.DeniedAttempts, Failed: r.Failed})
			}
		}
		return tx.GetContext(ctx, &out.CrossOrgSignals, "SELECT count(*) FROM rport_operator_tunnel_cross_org($1)", from)
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

type crossOrgRow struct {
	Org         string    `db:"org"`
	OrgName     string    `db:"org_name"`
	SourceIP    string    `db:"source_ip"`
	Connections int64     `db:"connections"`
	FirstAt     time.Time `db:"first_at"`
	LastAt      time.Time `db:"last_at"`
	TunnelIDs   string    `db:"tunnel_ids"`
	ClientIDs   string    `db:"client_ids"`
	OtherOrgs   string    `db:"other_orgs"`
}

// TunnelCrossOrg implements operator.Service.
func (o *Operator) TunnelCrossOrg(ctx context.Context, from time.Time) ([]operator.CrossOrgSource, error) {
	out := []operator.CrossOrgSource{}
	err := o.inSystem(ctx, func(tx *sqlx.Tx) error {
		var rows []crossOrgRow
		if err := tx.SelectContext(ctx, &rows, `SELECT org, org_name, source_ip, connections, first_at, last_at,
				array_to_json(tunnel_ids)::text AS tunnel_ids, array_to_json(client_ids)::text AS client_ids,
				other_orgs::text AS other_orgs
			FROM rport_operator_tunnel_cross_org($1)`, from); err != nil {
			return err
		}
		for _, r := range rows {
			c := operator.CrossOrgSource{Org: r.Org, OrgName: r.OrgName, SourceIP: r.SourceIP, Connections: r.Connections,
				FirstAt: r.FirstAt.UTC(), LastAt: r.LastAt.UTC()}
			for _, p := range []struct {
				src string
				dst any
			}{{r.TunnelIDs, &c.TunnelIDs}, {r.ClientIDs, &c.ClientIDs}, {r.OtherOrgs, &c.OtherOrgs}} {
				if err := json.Unmarshal([]byte(p.src), p.dst); err != nil {
					return fmt.Errorf("pg: cross-organization source: %w", err)
				}
			}
			if c.TunnelIDs == nil {
				c.TunnelIDs = []string{}
			}
			if c.ClientIDs == nil {
				c.ClientIDs = []string{}
			}
			out = append(out, c)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// OpenTunnels implements operator.Service.
func (o *Operator) OpenTunnels(ctx context.Context) ([]operator.OpenTunnel, error) {
	var rows []struct {
		Org        string `db:"org"`
		OrgName    string `db:"org_name"`
		ClientID   string `db:"client_id"`
		ClientName string `db:"client_name"`
		TunnelID   string `db:"tunnel_id"`
		NodeID     string `db:"node_id"`
		LocalPort  int    `db:"local_port"`
		Remote     string `db:"remote"`
		Scheme     string `db:"scheme"`
		Protocol   string `db:"protocol"`
	}
	err := o.inSystem(ctx, func(tx *sqlx.Tx) error {
		return tx.SelectContext(ctx, &rows, "SELECT * FROM rport_operator_open_tunnels()")
	})
	if err != nil {
		return nil, err
	}
	out := make([]operator.OpenTunnel, 0, len(rows))
	for _, r := range rows {
		out = append(out, operator.OpenTunnel(r))
	}
	return out, nil
}
