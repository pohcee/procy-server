package signup

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jmoiron/sqlx"

	"github.com/pohcee/procy-server/server/signup"
	"github.com/pohcee/procy-server/server/storage/postgres"
	"github.com/pohcee/procy-server/share/clientconfig"
	"github.com/pohcee/procy-server/share/tenant"
)

// exportQueries read each section of an export as one JSON array. Secret columns are never selected (passwords,
// TOTP secrets, API tokens, client credentials, vault values, the keys of storage locations); scrub removes secrets
// nested in JSON documents.
var exportQueries = []struct {
	name string
	sql  string
}{
	{"users", `SELECT u.username, coalesce((SELECT a.two_fa_send_to FROM accounts a WHERE a.username = u.username), '') AS two_fa_send_to,
		coalesce((SELECT json_agg(g.group_name ORDER BY g.group_name) FROM user_groups g WHERE g.tenant_id = u.tenant_id AND g.username = u.username), '[]') AS groups
		FROM users u WHERE u.tenant_id = $1 ORDER BY u.username`},
	{"user_groups", `SELECT name, permissions::json AS permissions, tunnels_restricted::json AS tunnels_restricted,
		commands_restricted::json AS commands_restricted FROM groups WHERE tenant_id = $1 ORDER BY name`},
	{"clients", `SELECT id, client_auth_id, disconnected_at, details::json AS details FROM clients WHERE tenant_id = $1 ORDER BY id`},
	{"client_groups", `SELECT id, description, params::json AS params, allowed_user_groups::json AS allowed_user_groups
		FROM client_groups WHERE tenant_id = $1 ORDER BY id`},
	{"device_profiles", `SELECT p.id, p.name, p.description, p.position, p.settings::json AS settings, p.tunnels::json AS tunnels, p.storage::json AS storage, p.created_at, p.created_by,
		p.updated_at, p.updated_by,
		coalesce((SELECT json_agg(g.group_id ORDER BY g.group_id) FROM device_profile_groups g WHERE g.tenant_id = p.tenant_id AND g.profile_id = p.id), '[]') AS client_group_ids,
		coalesce((SELECT json_agg(c.client_id ORDER BY c.client_id) FROM device_profile_clients c WHERE c.tenant_id = p.tenant_id AND c.profile_id = p.id), '[]') AS client_ids
		FROM device_profiles p WHERE p.tenant_id = $1 ORDER BY p.position, p.id`},
	{"device_settings", `SELECT client_id, settings::json AS settings, updated_at, updated_by FROM device_settings WHERE tenant_id = $1 ORDER BY client_id`},
	{"stored_tunnels", `SELECT id, client_id, created_at, name, scheme, remote_ip, remote_port, public_port, acl,
		further_options::json AS further_options FROM stored_tunnels WHERE tenant_id = $1 ORDER BY client_id, id`},
	{"doors", `SELECT d.id, d.name, d.entry_client_id, d.listen, d.sources::json AS sources, d.exit_client_id, d.target, d.path, d.enabled,
		d.created_at, d.created_by, d.updated_at, d.updated_by, d.profile_id,
		coalesce((SELECT json_agg(json_build_object('client_id', m.client_id, 'role', m.role, 'position', m.position) ORDER BY m.role, m.position)
			FROM door_members m WHERE m.tenant_id = d.tenant_id AND m.door_id = d.id), '[]') AS members
		FROM doors d WHERE d.tenant_id = $1 ORDER BY d.name, d.id`},
	// public keys only; the private ones never leave the organization's application
	{"direct_connections", `SELECT setting::json AS setting, updated_at, updated_by FROM direct_connections WHERE tenant_id = $1`},
	{"direct_devices", `SELECT client_id, setting::json AS setting, updated_at, updated_by FROM direct_devices WHERE tenant_id = $1 ORDER BY client_id`},
	// never the secret column (the service-account key); key_email only says who the key acts as
	{"storage_locations", `SELECT id, name, kind, bucket, prefix, CASE WHEN keyless THEN 'procy' ELSE access END AS access, key_email,
		add_only, created_at, created_by, updated_at, updated_by
		FROM storage_locations WHERE tenant_id = $1 AND id <> 'shared' ORDER BY name, id`},
	{"storage_copies", `SELECT id, client_id, location_id, source_kind, source_path, credential_id, prefix, direction, deletions,
		conflicts, interval_s, window_from, window_to, rate_kbps, skip, max_delete_pct, paused, created_at, created_by,
		updated_at, updated_by, profile_id FROM storage_copies WHERE tenant_id = $1 ORDER BY client_id, id`},
	{"storage_drives", `SELECT id, client_id, location_id, prefix, mount, read_only, cache_max_mb, cache_min_free_mb, cache_age_h,
		save_after_s, fresh_s, all_users, created_at, created_by, updated_at, updated_by, profile_id
		FROM storage_drives WHERE tenant_id = $1 ORDER BY client_id, mount, id`},
	{"storage_backups", `SELECT id, client_id, location_id, name, prefix, source_path, pattern, settle_s, rate_kbps, skip::json AS skip,
		keep_weekly, keep_latest, alert_after_h, paused, created_at, created_by, updated_at, updated_by, profile_id
		FROM storage_backups WHERE tenant_id = $1 ORDER BY client_id, name, id`},
	{"schedules", `SELECT id, created_at, created_by, name, schedule, type, details::json AS details FROM schedules WHERE tenant_id = $1 ORDER BY id`},
	{"library", `SELECT e.id, e.name, e.description, e.tags::json AS tags, e.os::json AS os, e.active_version, e.builtin_key,
		e.created_at, e.created_by, e.updated_at, e.updated_by, v.content
		FROM library_entries e JOIN library_entry_versions v ON v.tenant_id = e.tenant_id AND v.entry_id = e.id AND v.version = e.active_version
		WHERE e.tenant_id = $1 AND e.deleted_at IS NULL ORDER BY e.name, e.id`},
}

// Export implements signup.Store.
func (s Store) Export(ctx context.Context, org string) (*signup.Export, error) {
	e := &signup.Export{Format: signup.ExportFormat, ExportedAt: time.Now().UTC()}
	sections := map[string]*[]any{
		"users": &e.Users, "user_groups": &e.UserGroups, "clients": &e.Clients, "client_groups": &e.ClientGroups,
		"device_profiles": &e.DeviceProfiles, "device_settings": &e.DeviceSettings,
		"stored_tunnels": &e.Tunnels, "doors": &e.Doors,
		"direct_connections": &e.DirectConnections, "direct_devices": &e.DirectDevices,
		"storage_locations": &e.StorageLocations, "storage_copies": &e.StorageCopies, "storage_drives": &e.StorageDrives, "storage_backups": &e.StorageBackups, "schedules": &e.Schedules, "library": &e.Library,
	}
	err := postgres.InTenantID(ctx, s.DB, tenant.ID(org), func(tx *sqlx.Tx) error {
		var o struct {
			ID         string    `db:"id"`
			Name       string    `db:"name"`
			Status     string    `db:"status"`
			CreatedAt  time.Time `db:"created_at"`
			MaxClients *int      `db:"max_clients"`
		}
		if err := tx.GetContext(ctx, &o, "SELECT id, name, status, created_at, max_clients FROM tenants WHERE id = $1", org); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return signup.ErrNotFound
			}
			return err
		}
		e.Organization = map[string]any{"id": o.ID, "name": o.Name, "status": o.Status, "created_at": o.CreatedAt, "device_limit": o.MaxClients}
		for _, q := range exportQueries {
			var raw []byte
			if err := tx.GetContext(ctx, &raw, "SELECT coalesce(json_agg(row_to_json(t)), '[]')::text FROM ("+q.sql+") t", org); err != nil {
				return fmt.Errorf("export %s: %w", q.name, err)
			}
			var rows []any
			if err := json.Unmarshal(raw, &rows); err != nil {
				return fmt.Errorf("export %s: %w", q.name, err)
			}
			for i := range rows {
				rows[i] = scrub(rows[i])
				if q.name == "clients" {
					rows[i] = scrubClient(rows[i])
				}
			}
			*sections[q.name] = rows
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return e, nil
}

// secretKey reports whether a JSON key names a secret (a tunnel's auth password, a token).
func secretKey(k string) bool {
	k = strings.ToLower(k)
	for _, s := range []string{"password", "secret", "token", "private_key", "passphrase"} {
		if strings.Contains(k, s) {
			return true
		}
	}
	return false
}

// scrubClient redacts the configuration a device reported in the exported client row (details.client_configuration):
// its credential and the other secrets it holds (clientconfig.Config.Redacted).
func scrubClient(row any) any {
	r, ok := row.(map[string]any)
	if !ok {
		return row
	}
	if d, ok := r["details"].(map[string]any); ok {
		if _, has := d["client_configuration"]; has {
			d["client_configuration"] = clientconfig.RedactDocument(d["client_configuration"])
		}
	}
	return row
}

// scrub removes the members whose key names a secret from v, at every depth.
func scrub(v any) any {
	switch t := v.(type) {
	case map[string]any:
		for k, x := range t {
			if secretKey(k) {
				delete(t, k)
				continue
			}
			t[k] = scrub(x)
		}
	case []any:
		for i := range t {
			t[i] = scrub(t[i])
		}
	}
	return v
}
