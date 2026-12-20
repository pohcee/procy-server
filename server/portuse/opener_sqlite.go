package portuse

import (
	"context"
	"fmt"
	"time"

	"github.com/pohcee/procy-server/share/tenant"
)

var (
	_ OpenerWriter = (*SQLiteStore)(nil)
	_ OpenerReader = (*SQLiteStore)(nil)
)

// WriteOpeners adds items to their rows in one transaction and deletes the openers older than OpenerRetention.
func (s *SQLiteStore) WriteOpeners(ctx context.Context, items []OpenerItem) error {
	tx, err := s.db.BeginTxx(ctx, nil)
	if err != nil {
		return fmt.Errorf("port openers: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	for _, it := range items {
		if _, err := tx.ExecContext(ctx, `INSERT INTO public_port_openers (tenant_id, username, client_id, port, protocol,
				opened_by, acl_class, refused, times, last_opened_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
			ON CONFLICT (tenant_id, username, client_id, port, protocol) DO UPDATE SET
				times = public_port_openers.times + excluded.times,
				opened_by = CASE WHEN excluded.last_opened_at >= public_port_openers.last_opened_at
					THEN excluded.opened_by ELSE public_port_openers.opened_by END,
				acl_class = CASE WHEN excluded.last_opened_at >= public_port_openers.last_opened_at
					THEN excluded.acl_class ELSE public_port_openers.acl_class END,
				refused = CASE WHEN excluded.last_opened_at >= public_port_openers.last_opened_at
					THEN excluded.refused ELSE public_port_openers.refused END,
				last_opened_at = max(public_port_openers.last_opened_at, excluded.last_opened_at)`,
			string(it.Tenant), it.Username, it.ClientID, it.Port, it.Protocol, validOpenedBy(it.OpenedBy), it.ACLClass,
			it.Refused, it.Times, it.LastOpenedAt.UTC().UnixNano()); err != nil {
			return fmt.Errorf("port openers: write: %w", err)
		}
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM public_port_openers WHERE last_opened_at < ?",
		time.Now().Add(-OpenerRetention).UnixNano()); err != nil {
		return fmt.Errorf("port openers: prune: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("port openers: write: %w", err)
	}
	return nil
}

type sqliteOpener struct {
	Username     string `db:"username"`
	ClientID     string `db:"client_id"`
	Port         int    `db:"port"`
	Protocol     string `db:"protocol"`
	OpenedBy     string `db:"opened_by"`
	ACLClass     string `db:"acl_class"`
	Refused      string `db:"refused"`
	Times        int64  `db:"times"`
	LastOpenedAt int64  `db:"last_opened_at"`
}

// Openers implements OpenerReader: newest first.
func (s *SQLiteStore) Openers(ctx context.Context, since time.Time) ([]Opener, error) {
	tid, err := tenant.FromContext(ctx)
	if err != nil {
		return nil, fmt.Errorf("port openers: %w", err)
	}
	var from int64
	if !since.IsZero() {
		from = since.UTC().UnixNano()
	}
	var rows []sqliteOpener
	if err := s.db.SelectContext(ctx, &rows, `SELECT username, client_id, port, protocol, opened_by, acl_class, refused, times,
			last_opened_at FROM public_port_openers WHERE tenant_id = ? AND last_opened_at >= ?
		ORDER BY last_opened_at DESC, username, client_id, port, protocol`, string(tid), from); err != nil {
		return nil, fmt.Errorf("port openers: %w", err)
	}
	out := make([]Opener, 0, len(rows))
	for _, r := range rows {
		out = append(out, Opener{Username: r.Username, ClientID: r.ClientID, Port: r.Port, Protocol: r.Protocol,
			OpenedBy: r.OpenedBy, ACLClass: r.ACLClass, Refused: r.Refused, Times: r.Times,
			LastOpenedAt: time.Unix(0, r.LastOpenedAt).UTC()})
	}
	return out, nil
}
