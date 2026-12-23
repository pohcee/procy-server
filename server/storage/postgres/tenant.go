package postgres

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jmoiron/sqlx"

	"github.com/pohcee/procy-server/share/tenant"
)

// TenantSetting is the transaction-local setting the row-level security policies compare tenant_id with.
const TenantSetting = "rport.tenant_id"

// TenantOf returns the tenant carried by ctx, or an error wrapping tenant.ErrMissing.
func TenantOf(ctx context.Context) (tenant.ID, error) {
	id, err := tenant.FromContext(ctx)
	if err != nil {
		return "", fmt.Errorf("pg: %w", err)
	}
	return id, nil
}

// InTenant runs fn in a transaction scoped to the tenant carried by ctx: the transaction-local rport.tenant_id is
// set, so row-level security shows fn only that tenant's rows. The transaction commits when fn returns nil and rolls
// back otherwise. Without a tenant in ctx it returns an error wrapping tenant.ErrMissing and never touches db.
func InTenant(ctx context.Context, db *sqlx.DB, fn func(tx *sqlx.Tx) error) error {
	id, err := TenantOf(ctx)
	if err != nil {
		return err
	}
	return InTenantID(ctx, db, id, fn)
}

// InTenantID is InTenant for an explicit tenant, for work that has no tenant in its context yet (for example
// creating a tenant's first rows).
func InTenantID(ctx context.Context, db *sqlx.DB, id tenant.ID, fn func(tx *sqlx.Tx) error) (err error) {
	if id == "" {
		return fmt.Errorf("pg: %w", tenant.ErrMissing)
	}
	tx, err := beginTenant(ctx, db, id)
	if err != nil {
		return err
	}
	defer func() {
		if p := recover(); p != nil {
			_ = tx.Rollback() // don't leave the connection in an open transaction
			panic(p)
		}
		if err != nil {
			_ = tx.Rollback()
		}
	}()
	if err = fn(tx); err != nil {
		return err
	}
	if err = tx.Commit(); err != nil {
		return fmt.Errorf("pg: commit: %w", err)
	}
	return nil
}

// AccessBySetting and AccessReasonSetting are the transaction-local settings that tell the triggers that write
// operator access notices (migration 2330) that the operator API makes the change ("operator:<login>") and why.
const (
	AccessBySetting     = "rport.access_by"
	AccessReasonSetting = "rport.access_reason"
)

type operatorAccessKey struct{}

type operatorAccess struct{ by, reason string }

// WithOperatorAccess makes the transactions begun with ctx (InTenant, InTenantID) carry the operator API's change:
// AccessBySetting "operator:"+by and AccessReasonSetting reason. Every membership, group or invitation they make is
// told to the organization's administrators.
func WithOperatorAccess(ctx context.Context, by, reason string) context.Context {
	if by == "" {
		return ctx
	}
	return context.WithValue(ctx, operatorAccessKey{}, operatorAccess{by: "operator:" + by, reason: reason})
}

// beginTries is how often a transaction is begun when the connections it gets turn out to be dead.
const beginTries = 3

// beginTenant begins a transaction scoped to the tenant id. A connection from the pool may have died since it was last
// used (the database or its proxy restarted): nothing of the caller's has run yet, so it is tried on another one.
func beginTenant(ctx context.Context, db *sqlx.DB, id tenant.ID) (*sqlx.Tx, error) {
	for try := 1; ; try++ {
		tx, err := db.BeginTxx(ctx, nil)
		if err != nil {
			err = fmt.Errorf("pg: begin: %w", err)
		} else if err = setTenant(ctx, tx, id); err != nil {
			_ = tx.Rollback()
			err = fmt.Errorf("pg: set tenant: %w", err)
		} else {
			return tx, nil
		}
		// a connection that couldn't be opened was tried for long enough (patientConnector)
		var opening *pgconn.ConnectError
		if try == beginTries || !isBrief(err) || errors.As(err, &opening) {
			return nil, err
		}
	}
}

// setTenant sets the transaction's tenant, and the operator API's change ctx carries, if any.
func setTenant(ctx context.Context, tx *sqlx.Tx, id tenant.ID) error {
	if a, ok := ctx.Value(operatorAccessKey{}).(operatorAccess); ok {
		_, err := tx.ExecContext(ctx, "SELECT set_config($1, $2, true), set_config($3, $4, true), set_config($5, $6, true)",
			TenantSetting, string(id), AccessBySetting, a.by, AccessReasonSetting, a.reason)
		return err
	}
	_, err := tx.ExecContext(ctx, "SELECT set_config($1, $2, true)", TenantSetting, string(id))
	return err
}
