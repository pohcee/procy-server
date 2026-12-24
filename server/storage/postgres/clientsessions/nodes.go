package clientsessions

import (
	"context"
	"fmt"

	"github.com/jmoiron/sqlx"

	"github.com/pohcee/procy-server/server/peer"
	"github.com/pohcee/procy-server/server/storage/postgres"
)

var _ peer.DoorsRegistry = (*Store)(nil)

type locationRow struct {
	ClientID    string `db:"client_id"`
	NodeID      string `db:"node_id"`
	PeerAddress string `db:"peer_address"`
}

// DeviceNodes returns the device processes that answer peer calls (only device processes write nodes): those up in the
// last 10 minutes, longer than rport_node_live_for: one that can't write its heartbeat may still hold its clients.
func (s *Store) DeviceNodes(ctx context.Context) ([]peer.Location, error) {
	var rows []struct {
		locationRow
		Incarnation string `db:"incarnation"`
	}
	if err := s.db.SelectContext(ctx, &rows, `SELECT node_id, peer_address,
			coalesce(version, '') || '@' || coalesce(started_at::text, '') AS incarnation FROM nodes
		WHERE peer_address <> '' AND heartbeat_at > now() - interval '10 minutes' ORDER BY node_id`); err != nil {
		return nil, fmt.Errorf("registry: nodes: %w", err)
	}
	out := make([]peer.Location, 0, len(rows))
	for _, r := range rows {
		out = append(out, peer.Location{NodeID: r.NodeID, PeerAddress: r.PeerAddress, Incarnation: r.Incarnation})
	}
	return out, nil
}

// LocateAll returns the nodes holding the live sessions of clientIDs in the tenant of ctx, as Locate, by client id. A
// client without one is missing.
func (s *Store) LocateAll(ctx context.Context, clientIDs []string) (map[string]peer.Location, error) {
	var rows []locationRow
	err := postgres.InTenant(ctx, s.db, func(tx *sqlx.Tx) error {
		return tx.SelectContext(ctx, &rows, `SELECT s.client_id, s.node_id, n.peer_address
			FROM client_sessions s JOIN nodes n ON n.node_id = s.node_id
			WHERE s.tenant_id = current_setting('rport.tenant_id', true) AND s.client_id = ANY($1::text[]) AND s.lease_until > now()`,
			clientIDs)
	})
	if err != nil {
		return nil, fmt.Errorf("registry: locate %d clients: %w", len(clientIDs), err)
	}
	out := make(map[string]peer.Location, len(rows))
	for _, r := range rows {
		out[r.ClientID] = peer.Location{NodeID: r.NodeID, PeerAddress: r.PeerAddress}
	}
	return out, nil
}
