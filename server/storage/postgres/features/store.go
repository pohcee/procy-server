// Package features is the Postgres storage of the operator-enabled features (tables organization_features and
// feature_requests, migration 2610).
package features

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jmoiron/sqlx"

	"github.com/pohcee/procy-server/server/api/users"
	sf "github.com/pohcee/procy-server/server/features"
	"github.com/pohcee/procy-server/server/storage/postgres"
)

// Store keeps the switches and requests through the application role, in transactions of the tenant (row-level
// security). The operators read every organization's requests through rport_operator_feature_requests, in the
// system tenant.
type Store struct {
	DB *sqlx.DB
}

var _ sf.Store = Store{}

const requestColumns = "tenant_id, id, key, status, message, answer, created_at, created_by, decided_at, decided_by"

func utc(rs []sf.Request) []sf.Request {
	for i := range rs {
		rs[i].CreatedAt = rs[i].CreatedAt.UTC()
		if rs[i].DecidedAt != nil {
			t := rs[i].DecidedAt.UTC()
			rs[i].DecidedAt = &t
		}
	}
	return rs
}

// Switches implements features.Store.
func (s Store) Switches(ctx context.Context) ([]sf.Switch, error) {
	var out []sf.Switch
	err := postgres.InTenant(ctx, s.DB, func(tx *sqlx.Tx) error {
		return tx.SelectContext(ctx, &out, `SELECT key, enabled, limit_bytes, changed_at, changed_by
			FROM organization_features WHERE tenant_id = current_setting('rport.tenant_id') ORDER BY key`)
	})
	if err != nil {
		return nil, err
	}
	for i := range out {
		out[i].ChangedAt = out[i].ChangedAt.UTC()
	}
	return out, nil
}

// PutSwitch implements features.Store.
func (s Store) PutSwitch(ctx context.Context, sw sf.Switch) error {
	return postgres.InTenant(ctx, s.DB, func(tx *sqlx.Tx) error {
		_, err := tx.ExecContext(ctx, `INSERT INTO organization_features (tenant_id, key, enabled, limit_bytes, changed_at, changed_by)
			VALUES (current_setting('rport.tenant_id'), $1, $2, $3, $4, $5)
			ON CONFLICT (tenant_id, key) DO UPDATE SET enabled = EXCLUDED.enabled, limit_bytes = EXCLUDED.limit_bytes,
				changed_at = EXCLUDED.changed_at, changed_by = EXCLUDED.changed_by`,
			string(sw.Key), sw.Enabled, sw.LimitBytes, sw.ChangedAt, sw.ChangedBy)
		return err
	})
}

// Requests implements features.Store.
func (s Store) Requests(ctx context.Context) ([]sf.Request, error) {
	var out []sf.Request
	err := postgres.InTenant(ctx, s.DB, func(tx *sqlx.Tx) error {
		return tx.SelectContext(ctx, &out, "SELECT "+requestColumns+
			" FROM feature_requests WHERE tenant_id = current_setting('rport.tenant_id') ORDER BY created_at DESC, id DESC")
	})
	return utc(out), err
}

// AddRequest implements features.Store.
func (s Store) AddRequest(ctx context.Context, r sf.Request) error {
	err := postgres.InTenant(ctx, s.DB, func(tx *sqlx.Tx) error {
		_, err := tx.ExecContext(ctx, `INSERT INTO feature_requests (tenant_id, id, key, status, message, created_at, created_by)
			VALUES (current_setting('rport.tenant_id'), $1, $2, $3, $4, $5, $6)`,
			r.ID, string(r.Key), sf.StatusOpen, r.Message, r.CreatedAt, r.CreatedBy)
		return err
	})
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" && pgErr.ConstraintName == "feature_requests_open" {
		return sf.ErrRequestOpen
	}
	return err
}

// CloseRequest implements features.Store.
func (s Store) CloseRequest(ctx context.Context, key sf.Key, id, status, answer, by string, at time.Time) (*sf.Request, error) {
	var out *sf.Request
	err := postgres.InTenant(ctx, s.DB, func(tx *sqlx.Tx) error {
		var r sf.Request
		err := tx.GetContext(ctx, &r, `UPDATE feature_requests SET status = $1, answer = $2, decided_at = $3, decided_by = $4
			WHERE tenant_id = current_setting('rport.tenant_id') AND key = $5 AND status = 'open' AND ($6 = '' OR id = $6)
			RETURNING `+requestColumns, status, answer, at, by, string(key), id)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		out = &utc([]sf.Request{r})[0]
		return nil
	})
	return out, err
}

// AllRequests implements features.Store.
func (s Store) AllRequests(ctx context.Context, status string) ([]sf.Request, error) {
	var out []sf.Request
	err := postgres.InTenant(ctx, s.DB, func(tx *sqlx.Tx) error {
		return tx.SelectContext(ctx, &out, `SELECT org AS tenant_id, id, key, status, message, answer, created_at, created_by,
			decided_at, decided_by FROM rport_operator_feature_requests($1)`, status)
	})
	if err != nil {
		return nil, fmt.Errorf("feature requests: %w", err)
	}
	return utc(out), nil
}

// HasOperators implements features.Store: the system tenant has administrators (the operators, who can turn
// features on).
func (s Store) HasOperators(ctx context.Context) (bool, error) {
	var has bool
	err := postgres.InTenantID(ctx, s.DB, sf.SystemTenant, func(tx *sqlx.Tx) error {
		return tx.GetContext(ctx, &has, "SELECT EXISTS (SELECT 1 FROM user_groups WHERE tenant_id = $1 AND group_name = $2)",
			string(sf.SystemTenant), users.Administrators)
	})
	return has, err
}
