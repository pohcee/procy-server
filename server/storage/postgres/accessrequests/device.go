package accessrequests

import (
	"context"
	"errors"
	"fmt"
	"sync/atomic"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jmoiron/sqlx"

	ar "github.com/pohcee/procy-server/server/accessrequests"
	"github.com/pohcee/procy-server/server/storage/postgres"
	"github.com/pohcee/procy-server/share/logger"
)

// DevicePolicies reads, in a device process (storage role "device"), which client groups need approved access
// requests, through device_access_policies. Only GroupID is set. While its role may not execute the function
// (migrate.GrantDevice gives it), it finds none, as the previous release; the API refuses to turn the setting on
// meanwhile (Store.DevicesUngranted).
type DevicePolicies struct {
	DB  *sqlx.DB
	Log *logger.Logger

	warned atomic.Bool
}

var _ ar.GatingSource = (*DevicePolicies)(nil)

func notGranted(err error) bool {
	var pe *pgconn.PgError
	return errors.As(err, &pe) && (pe.Code == "42501" || pe.Code == "42883")
}

// Policies implements ar.PolicySource.
func (d *DevicePolicies) Policies(ctx context.Context) ([]ar.Policy, error) {
	tid, err := postgres.TenantOf(ctx)
	if err != nil {
		return nil, err
	}
	var ids []string
	err = d.DB.SelectContext(ctx, &ids, "SELECT group_id FROM device_access_policies($1)", string(tid))
	if notGranted(err) {
		if d.warned.CompareAndSwap(false, true) && d.Log != nil {
			d.Log.Infof("warning: access requests: this device role may not read which client groups need approval yet (run \"rportd migrate --grant-device-to ROLE\"): %v", err)
		}
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("access requests: %w", err)
	}
	out := make([]ar.Policy, 0, len(ids))
	for _, id := range ids {
		out = append(out, ar.Policy{GroupID: id})
	}
	return out, nil
}

// DeviceGating implements ar.GatingSource through device_access_gating: it records that clientID matches the groups
// matching (those with a policy) and returns the policies (GroupID only) with the groups clientID is a member of.
// Without the grant of that function (a database of the previous step), it falls back to Policies: no memberships.
func (d *DevicePolicies) DeviceGating(ctx context.Context, clientID string, matching []string) (ar.Gating, error) {
	tid, err := postgres.TenantOf(ctx)
	if err != nil {
		return ar.Gating{}, err
	}
	if matching == nil {
		matching = []string{}
	}
	var rows []struct {
		GroupID string `db:"group_id"`
		Held    bool   `db:"held"`
	}
	err = d.DB.SelectContext(ctx, &rows, "SELECT group_id, held FROM device_access_gating($1, $2, $3)", string(tid), clientID, matching)
	if notGranted(err) {
		if d.warned.CompareAndSwap(false, true) && d.Log != nil {
			d.Log.Infof("warning: access requests: this device role may not record group members yet (run \"rportd migrate --grant-device-to ROLE\"): %v", err)
		}
		policies, err := d.Policies(ctx)
		return ar.Gating{Policies: policies, Held: map[string][]string{}}, err
	}
	if err != nil {
		return ar.Gating{}, fmt.Errorf("access requests: %w", err)
	}
	g := ar.Gating{Policies: make([]ar.Policy, 0, len(rows)), Held: map[string][]string{}}
	for _, r := range rows {
		g.Policies = append(g.Policies, ar.Policy{GroupID: r.GroupID})
		if r.Held {
			g.Held[clientID] = append(g.Held[clientID], r.GroupID)
		}
	}
	return g, nil
}

// DevicesUngranted reports whether a device role (one that may execute device_tenants(), migrate.GrantDevice) may
// not execute device_access_policies yet: its device processes wouldn't refuse public ports to devices that need
// approval.
func (s *Store) DevicesUngranted(ctx context.Context) (bool, error) {
	var ungranted int
	if err := s.db.GetContext(ctx, &ungranted, `SELECT count(*) FROM (
			SELECT DISTINCT a.grantee FROM pg_proc p, aclexplode(p.proacl) a
			WHERE p.oid = to_regprocedure('device_tenants()') AND a.privilege_type = 'EXECUTE'
			  AND a.grantee <> p.proowner AND a.grantee <> 0) r
		WHERE NOT has_function_privilege(r.grantee, 'device_access_policies(text)', 'EXECUTE')
			OR NOT has_function_privilege(r.grantee, 'device_access_gating(text, text, text[])', 'EXECUTE')`); err != nil {
		return false, fmt.Errorf("access requests: device roles: %w", err)
	}
	return ungranted > 0, nil
}
