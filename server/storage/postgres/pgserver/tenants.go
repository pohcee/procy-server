package pgserver

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/jmoiron/sqlx"

	"github.com/pohcee/procy-server/server/api/users"
	"github.com/pohcee/procy-server/server/library"
	"github.com/pohcee/procy-server/server/sshkeys"
	pglibrary "github.com/pohcee/procy-server/server/storage/postgres/library"
	"github.com/pohcee/procy-server/server/storage/postgres/remoteaccess"
	pgusers "github.com/pohcee/procy-server/server/storage/postgres/users"
	chshare "github.com/pohcee/procy-server/share"
	"github.com/pohcee/procy-server/share/tenant"
)

// AddTenant creates a tenant and gives it the built-in library entries. db must be allowed to write the tenants
// table (the schema owner or the application role). Reserved ids ("default", ids starting with "_") are refused. Its
// public ports are open (as for an organization that existed before them); see AddTenantWithPublicPorts.
func AddTenant(ctx context.Context, db *sqlx.DB, id tenant.ID, name string) error {
	return AddTenantWithPublicPorts(ctx, db, id, name, "")
}

// AddTenantWithPublicPorts is AddTenant for a new organization whose public ports start in publicPorts ("off",
// "list" or "open"; "" is "open"): [public_ports] new_organizations.
func AddTenantWithPublicPorts(ctx context.Context, db *sqlx.DB, id tenant.ID, name, publicPorts string) error {
	if id == tenant.Default || strings.HasPrefix(string(id), "_") {
		return fmt.Errorf("tenant id %q is reserved", id)
	}
	if name == "" {
		name = string(id)
	}
	tx, err := db.BeginTxx(ctx, nil)
	if err != nil {
		return fmt.Errorf("add tenant %q: %w", id, err)
	}
	defer func() { _ = tx.Rollback() }()
	if err := SetNewPublicPorts(ctx, tx, publicPorts); err != nil {
		return fmt.Errorf("add tenant %q: %w", id, err)
	}
	if _, err := tx.ExecContext(ctx, "INSERT INTO tenants (id, name) VALUES ($1, $2)", string(id), name); err != nil {
		return fmt.Errorf("add tenant %q: %w", id, err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("add tenant %q: %w", id, err)
	}
	return syncBuiltins(ctx, db, id)
}

// SetNewPublicPorts sets the public ports mode the tenants that tx creates start with (migration 2050 gives each its
// row in the same transaction); "" leaves the default, open.
func SetNewPublicPorts(ctx context.Context, tx *sqlx.Tx, mode string) error {
	if mode == "" {
		return nil
	}
	_, err := tx.ExecContext(ctx, "SELECT set_config('rport.public_ports_new', $1, true)", mode)
	return err
}

// syncBuiltins gives the new tenant id the built-in library entries.
func syncBuiltins(ctx context.Context, db *sqlx.DB, id tenant.ID) error {
	builtins, err := library.Builtins()
	if err != nil {
		return fmt.Errorf("tenant %q added, but the built-in library entries could not be loaded: %w", id, err)
	}
	tctx := tenant.WithID(ctx, id)
	if _, _, _, err := library.SyncBuiltins(tctx, pglibrary.New(db), builtins, chshare.BuildVersion, time.Now()); err != nil {
		return fmt.Errorf("tenant %q added, but the built-in library entries could not be synced: %w", id, err)
	}
	return nil
}

// AddUser creates a user in a tenant through the server's own user service (validation, password hashing). groups
// defaults to Administrators.
func AddUser(ctx context.Context, db *sqlx.DB, id tenant.ID, username, password string, groups []string) error {
	if len(groups) == 0 {
		groups = []string{users.Administrators}
	}
	var status string
	if err := db.GetContext(ctx, &status, "SELECT status FROM tenants WHERE id = $1", string(id)); err != nil {
		return fmt.Errorf("tenant %q: %w", id, err)
	}
	if status != "active" {
		return fmt.Errorf("tenant %q is %s; users can be added only to active tenants", id, status)
	}
	svc := users.NewAPIService(pgusers.New(db), false, 14, 0)
	svc.Guard = sshkeys.NewService(remoteaccess.NewSSHKeys(db), nil, sshkeys.Events{}) // who gives the password knows it
	err := svc.Change(tenant.WithID(ctx, id), &users.User{Username: username, Password: password, Groups: groups}, "")
	if err != nil {
		return fmt.Errorf("add user %q: %w", username, err)
	}
	return nil
}

// EnsureTenant adds the tenant id (as AddTenant does) unless it exists already, and reports whether it added it.
func EnsureTenant(ctx context.Context, db *sqlx.DB, id tenant.ID) (added bool, _ error) {
	var n int
	if err := db.GetContext(ctx, &n, "SELECT count(*) FROM tenants WHERE id = $1", string(id)); err != nil {
		return false, fmt.Errorf("look up tenant %q: %w", id, err)
	}
	if n > 0 {
		return false, nil
	}
	if err := AddTenant(ctx, db, id, ""); err != nil {
		return false, err
	}
	return true, nil
}
