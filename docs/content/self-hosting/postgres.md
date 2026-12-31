---
title: "Postgres and clusters (preview)"
weight: 60
slug: postgres
aliases:
- /advanced/postgres/
---
{{< toc >}}

Keep a self-hosted server's data in Postgres instead of SQLite, and run several servers (*nodes*) on one shared
database. This is what [procy.sh](https://procy.sh) runs on. You need it for
[organizations](/docs/self-hosting/multi-tenancy/), self-service signup, [single sign-on
policies](/docs/self-hosting/oidc/), [usage and billing](/docs/self-hosting/payment-provider/) and clustering. A
single server for one team doesn't need any of it: without a `[storage]` section the server keeps using its SQLite
files.

{{< hint type=caution title="Preview" >}}
Postgres storage and clustering are new. Test upgrades on a copy of your database first.
{{< /hint >}}

## What changes

With `[storage] backend = "postgres"` all data lives in Postgres: users, API tokens, sessions, client credentials,
clients, jobs, schedules, the library, the vault, the audit log, monitoring data and notifications. The data directory
still holds runtime files such as uploads (and, on a device process, its outbox).

* **Tenants.** Every row belongs to a tenant (an organization). A server for one organization keeps everything in the
  tenant `default`. Row-level security in Postgres keeps tenants apart, in addition to the server's own checks.
* **Users and client credentials** are stored in Postgres. The `auth`, `auth_file` and `auth_table` settings of
  `[server]`, the `auth`, `auth_file`, `auth_user_table`, `auth_group_table` and `auth_group_details_table` settings
  of `[api]`, and the `[database]` section are refused. Login by proxy header (`auth_header`) and `[plus-oauth]` are
  not supported. Manage users with `rportd user`, `rportd org`, the UI or the API.
* **Client credentials are hashed** (argon2id): the password is shown once when created.
* **Least privilege.** The server connects as an *application role* that doesn't own the tables and isn't a
  superuser; it refuses to start otherwise, because row-level security wouldn't apply. A separate *schema owner* runs
  the migrations.
* **No automatic migrations.** Run `rportd migrate` after each upgrade.
* **Shared secrets.** With the API on, `[api] jwt_secret` is required (it isn't generated into `data_dir`, because
  every node must sign and check tokens with the same secret). Set `[server] key_seed` too: without it the
  fingerprint changes on each start.
* **Vault.** The passphrase vault is refused; use `kms` or `local` keys (see [The vault](#the-vault)).

## Set up the database

The server is tested with Postgres 17. Create a schema owner, an application role and a database:

```sql
CREATE ROLE rport_owner LOGIN PASSWORD '…';
CREATE ROLE rport_app LOGIN PASSWORD '…' NOSUPERUSER NOBYPASSRLS;
CREATE DATABASE rport OWNER rport_owner;
```

If you will run [device processes](#node-roles), also create a device login. It must be a member of no role:

```sql
CREATE ROLE rport_device LOGIN PASSWORD '…' NOSUPERUSER NOBYPASSRLS;
```

Then configure the server:

```toml
[storage]
  backend = "postgres"
  ## The application role. Or dsn_file = "/etc/rport/postgres-dsn", a file holding the URL.
  dsn = "postgres://rport_app:…@db.example.com:5432/rport?sslmode=require"
  ## "all" (default): API and client listener; "api": API only; "device": client listener only.
  role = "all"
  ## Connections this process opens at most (default 20). The sum over all processes has to stay below the
  ## database's max_connections, with a few to spare for migrations.
  max_open_conns = 20

[server]
  key_seed = "…"

[api]
  ## Required on Postgres; the same on every node (openssl rand -hex 32).
  jwt_secret = "…"

[vault]
  key_provider = "local"
  local_key_file = "/etc/rport/vault.key"

[cluster]
  ## This node's name among the nodes sharing the database. Default: the hostname.
  #node_id = "node-1"
```

`node_id` has up to 63 letters, digits, `.`, `_` or `-`, starting with a letter or digit. If the hostname isn't a valid
node id (or can't be read), set it, or the server refuses to start.

Create the schema as the owner and grant the roles what they need:

```shell
rportd migrate -c /etc/rport/rportd.conf \
  --dsn 'postgres://rport_owner:…@db.example.com:5432/rport?sslmode=require' \
  --grant-to rport_app --grant-device-to rport_device
```

Leave out `--grant-device-to` if you have no device login. Running `rportd migrate` again says `nothing to migrate`.

Add the first user and start the server:

```shell
rportd user add -c /etc/rport/rportd.conf -u admin -g Administrators
rportd -c /etc/rport/rportd.conf
```

To run several organizations, create them and their administrators with `rportd org` instead; see
[organizations](/docs/self-hosting/multi-tenancy/).

## Upgrades

After installing a new release, run the same `rportd migrate` command, with `--grant-to` and `--grant-device-to`,
before you start the new version. New releases add tables and functions the roles need rights on; a node whose role
lacks them refuses to start (or a feature fails) with a message naming the fix. Running it twice does no harm.

In a cluster, upgrade the device processes before the API processes: an API process may need something of a device
process that older ones don't offer, such as the connections of the
[browser terminal](/docs/remote-access/terminal/) and the [remote desktop](/docs/remote-access/remote-desktop/).

From 0.34, [tunnels between devices](/docs/remote-access/tunnels-between-devices/) are on without a setting. The device
role needs rights on the functions that came with them in 0.33, which the same `rportd migrate` command grants. Without
them a device process starts, serves no tunnels between devices and says so once in its log. While some nodes still run an
older release, or have them turned off, these tunnels don't work for the devices connected to those nodes. Everything else
does.

[Access requests](/docs/remote-access/access-requests/) need every node on the new release, and the device role's rights on
`device_access_policies(text)` and `device_access_gating(text, text, text[])`, which the same `rportd migrate` command
grants: device processes read through them which devices need approval, to refuse public ports to them, and record which
client groups that need approval each device matches when it connects. Until then, the server refuses to turn access
requests on.

### Upgrading to 0.52

0.52 adds [direct connections](/docs/devices/direct-connections/). `rportd migrate` adds the tables `direct_connections`,
`direct_devices` and `direct_reports`, the column `path` to `doors` and to `tunnel_connections`, and a new version of
`ingest_tunnel_connections`. The device role needs rights on two new functions, `device_entry_doors_path(text, text)` and
`device_door_path(text, text)`: run the command with `--grant-device-to`, as always.

Upgrade the device processes first. Until every node runs 0.52, a node on an older release sends the connections of tunnels
between devices through the server. For a tunnel that goes only directly, it takes no connections. Direct connections need `stun_servers` in the
[`[direct]` section](/docs/devices/direct-connections/#on-your-own-server) of every node.

### Going back from 0.52 to 0.51

A device process of 0.51 refuses to start while its database role may run functions it doesn't know, with a message that
names them. Before the first node goes back, take those rights away, as the owner of the functions or a superuser. Put
the name of your device role in place of `procy_device`:

```sql
REVOKE EXECUTE ON FUNCTION device_entry_doors_path(text, text), device_door_path(text, text) FROM procy_device;
```

Then set the old version on one node after the other. To go forward again, run `rportd migrate` with `--grant-device-to`.

Tunnels that go directly when possible then go through the server. Tunnels that go only directly, and those from web pages, stop. The
settings stay, and work again when you're back on 0.52.

### Upgrading to 0.50

0.50 adds [backups](/docs/devices/backups/), add-only storage locations and locations without a key. `rportd migrate`
adds the columns `add_only` and `keyless` to `storage_locations`, the tables `storage_backups`, `storage_backup_runs`,
`storage_backup_sets`, `storage_backup_objects`, `storage_backup_alerts` and `storage_backup_reports`, and a new version
of `device_storage_report`. Nothing new for the device role.

A 0.49 node beside 0.50 reads none of the new tables. It doesn't know add-only locations, so tokens that it makes for
them let devices change and delete files, and it makes no tokens for locations without a key. Upgrade every node before
you turn on **Devices can only add files** or add backups.

### Going back from 0.50 to 0.49

0.49 starts on the database of 0.50 with no SQL: set the old version on one node after the other. Backups stop, and
add-only locations behave as ordinary ones, as above. The backups copied so far stay in the bucket.

### Upgrading to 0.49

0.49 adds [copies and cloud drives in device profiles](/docs/devices/device-profiles/#cloud-storage). `rportd migrate` adds
the column `storage` to `device_profiles`, and `profile_id`, `profile_item_id` and `profile_folder` to `storage_copies` and
`storage_drives`. Nothing new for the device role.

Until every node runs 0.49, a 0.48 node still lets people change or delete a profile's copies and cloud drives on the
device; a 0.49 node then sets them up again as the profile says.

### Going back from 0.49 to 0.48

0.48 starts on the database of 0.49 with no SQL: set the old version on one node after the other. The copies and cloud
drives that profiles made stay and work, but no longer follow their profile until you're back on 0.49.

### Upgrading to 0.48

0.48 adds [tunnels in device profiles](/docs/devices/device-profiles/#tunnels). `rportd migrate` adds the column `tunnels` to
`device_profiles`, and `profile_id`, `profile_tunnel_id` and `profile_client_id` to `doors`. Nothing new for the device
role.

Nodes of 0.47 beside 0.48 are harmless: they relay the tunnels like any other, and leave a profile's tunnels alone when
they change it.

### Going back from 0.48 to 0.47

0.47 starts on the database of 0.48 with no SQL: set the old version on one node after the other. The tunnels that profiles
made stay and work, but no longer follow their profile until you're back on 0.48.

### Upgrading to 0.47

0.47 adds [device profiles](/docs/devices/device-profiles/). `rportd migrate` adds their tables (`device_profiles`, `device_profile_groups`,
`device_profile_clients`, `device_settings`, `device_settings_status`).
Nothing new for the device role: only API processes use these tables. Devices connected to a 0.46 device process get no
settings from the server until they reconnect to a 0.47 one.

### Going back from 0.47 to 0.46

0.46 starts on the database of 0.47 with no SQL: set the old version on one node after the other. Devices that connect
to 0.46 run what their configuration file says. The tables stay for when you're back on 0.47.

### Upgrading to 0.45

0.45 adds [shared storage](/docs/remote-access/shared-storage/), [Procy
storage](/docs/self-hosting/fine-tuning-the-server/#procy-storage) and [operator-enabled
features](/docs/self-hosting/multi-tenancy/#operator-enabled-features). `rportd migrate` adds their tables
(`organization_features`, `feature_requests`, `shared_storage`, `shared_storage_rules`, `shared_storage_sessions`,
`procy_storage_orgs`, `procy_storage_logs`) and the function `rport_operator_feature_requests(text)` for the operator
console, which it grants to the roles that already run the operator reads. Nothing new for the device role: only API
processes use these tables.

The same migration turns desktop recordings on for every organization that records remote desktops now, so they go on
as before; other organizations need an operator to turn them on.

Nodes of 0.44 beside 0.45 read none of the new tables: they don't serve shared storage, and they let administrators
turn desktop recording on without the operators. Update every node before you offer shared storage.

### Going back from 0.45 to 0.44

0.44 starts on the database of 0.45 with no SQL: set the old version on one node after the other. Shared storage stops:
people's drives get no more access, and copies and cloud drives into it stop. If devices copied into shared storage, 0.44 lists a storage
location **Shared storage** (id `shared`) without a bucket: leave it as it is. Nothing is deleted,
also not in Procy storage, whose deletions wait for 0.45. The tables stay for when you're back on 0.45.

### Upgrading to 0.44

0.44 adds [cloud storage](/docs/remote-access/cloud-storage/). `rportd migrate` adds its tables (`storage_locations`,
`storage_copies`, `storage_drives`, `storage_status`, `storage_pushes`) and two functions for the device role,
`device_storage_report(text, text, jsonb)` and `device_storage_request_push(text, text, text)`, which the same command
grants with `--grant-device-to`. Until they are granted, device processes start, keep no status that devices report,
and ask API processes for no settings: devices then get theirs only when an API process sends them (on a change, and
every 30 minutes). Service account keys are made into tokens only in API processes, which have the vault.

Nodes of 0.43 beside 0.44 are harmless: they read none of the new tables. Devices connected to a 0.43 device process
stop their copies and cloud drives (nothing is deleted) until they reconnect to a 0.44 one.

### Upgrading to 0.38

0.38 can [record remote desktops](/docs/remote-access/session-recording/#remote-desktops).
`rportd migrate` adds the tables `desktop_recording_parts` and `desktop_stores` (the store each node sees) and columns
to the recording tables; no new function and no new right for the device role. The recordings' pictures are kept
outside the database, in the [store](/docs/remote-access/session-recording/#where-desktop-recordings-are-kept) set by
`[recordings] desktop_store`, which every node must share. Update every node before an administrator turns desktop
recording on: the server refuses to turn it on while a node of an earlier release is running, or while a node sees
another store.

Nodes of 0.37 beside 0.38 are harmless to desktop recordings: they list them as recordings without output, replay
nothing of them, count nothing of them in the terminals' limits, and their retention deletes their rows (0.38 deletes
the files that are left a day later). But they open desktops unrecorded, also where desktops must be recorded: that is
why the setting waits for every node.

0.38 also adds approvals of a [recorded remote desktop](/docs/remote-access/access-requests/#recorded-remote-desktop-only)
or of both (recorded sessions): the column `recorded_kind` of client groups' policies, with a trigger that clears it when
`recorded_terminal_only` is turned off. They can be chosen only once every node runs 0.38. A node of 0.37 lets nothing
through for them, and reads a group of recorded desktops, or both, as one of recorded terminals only; when it changes
such a group, the kind stays, unless it turns the setting off. Where a device's groups allow no recorded terminal
(recorded desktops only, or nothing together), 0.38 ends the approvals of a recorded terminal and cancels their
requests, also those a node of 0.37 makes, within a minute.

### Going back from 0.44 to 0.43

0.43 starts on the database of 0.44 once the device role no longer may run the cloud storage functions of 0.44 (a
device process of 0.43 refuses to start with a function it doesn't know):

```sql
-- Going back from 0.44 to 0.43: run as the owner of the schema
REVOKE EXECUTE ON FUNCTION device_storage_report(text, text, jsonb),
  device_storage_request_push(text, text, text) FROM procy_device;
```

Then set the old version on one node after the other, as for an upgrade. Devices of 0.44 that connect to a node of 0.43
stop all their copies to cloud storage and cloud drives, also those that use the device's own Google access. Nothing
is deleted: files already copied stay where they are, and the devices keep the copies' indexes and the drives' caches,
with files that weren't uploaded yet. The storage tables stay for when you're back on 0.44
(`rportd migrate --grant-device-to procy_device` grants the functions again); devices then start again where they
stopped.

### Going back from 0.42 to 0.41

0.41 starts and works on the database of 0.42 with no SQL: set the old version on one node after the other, as for an
upgrade. Remove `resume` from the `[connect]` section first if you set it: 0.41 doesn't know the setting and doesn't
start with it. Connections end at a break again, and tunnels opened on the website or through the API are lost when a
device process restarts.

### Going back from 0.41 to 0.40

0.40 starts and works on the database of 0.41 with no SQL: set the old version on one node after the other, as for an
upgrade. While you run 0.40 again, all emails are in English and the organization's language can't be seen or changed;
it is kept for when you're back on 0.41.

### Going back from 0.40 to 0.39

0.40 keeps devices' tags and labels on the server, and its migration makes the database keep them too. 0.39 starts and
works on that database with no SQL: set the old version on one node after the other, as for an upgrade. What differs
while you run 0.39 again:

* Tags and labels stay as Procy has them. Devices can't change them, and editing them on the website or through the API
  answers "ok" but changes nothing. Plan tag changes for after you're back on 0.40.
* 0.39 knows no `label` rule: a client group with one matches no device, and saving such a group on 0.39 removes the
  rule. Note those groups before going back, and set their rules again on 0.40.
* The new endpoints (`/clients/{id}/access`, `/client-groups/preview`, adding one device to a group, user groups'
  members and client groups) answer 404, and the website hides what needs them.

Going forward again needs nothing either. Mixed nodes behave the same way for the minute of an upgrade: a tag change
answered by a 0.39 node is lost.

### Going back from 0.38 to 0.37

1. Before the first node goes back, turn desktop recording **Off** in every organization that has it on, or tell their
   administrators: 0.37 doesn't record desktops, and opens them unrecorded whatever the setting says.
2. Stop every 0.38 node, then run this as the owner of the schema (the role that runs `rportd migrate`), for all
   organizations at once, before any 0.37 node starts. With the nodes stopped, nobody asks for or approves anything
   between the SQL and 0.37. 0.37 knows no approvals of a recorded desktop or of recorded sessions: the SQL ends the
   running ones and cancels the waiting ones. A client group that allowed recorded desktops, or both, becomes one that
   allows recorded terminals only, the narrowest setting 0.37 knows. So that no approval allows a terminal where only a
   desktop was allowed, it also ends the running approvals of the device and of a recorded terminal, and cancels their
   waiting requests, in organizations with a group of recorded desktops only. People ask again. The tables enforce
   row-level security on their owner too, so the transaction lifts that for its own statements, and puts it back:

   ```sql
   -- Going back from 0.38 to 0.37: run as the owner of the schema
   BEGIN;
   ALTER TABLE access_requests NO FORCE ROW LEVEL SECURITY;
   ALTER TABLE access_request_policies NO FORCE ROW LEVEL SECURITY;
   UPDATE access_requests SET ended_at = now(), ended_by = 'going back to 0.37', end_reason = 'revoked'
    WHERE kind IN ('recorded_desktop', 'recorded_session') AND state = 'approved' AND ended_at IS NULL
      AND ends_at > now();
   UPDATE access_requests SET state = 'cancelled', ended_at = now(), ended_by = 'going back to 0.37'
    WHERE kind IN ('recorded_desktop', 'recorded_session') AND state = 'pending';
   UPDATE access_requests SET ended_at = now(), ended_by = 'going back to 0.37', end_reason = 'revoked'
    WHERE kind IN ('device', 'recorded_terminal') AND state = 'approved' AND ended_at IS NULL AND ends_at > now()
      AND tenant_id IN (SELECT tenant_id FROM access_request_policies
                         WHERE recorded_terminal_only AND recorded_kind = 'recorded_desktop');
   UPDATE access_requests SET state = 'cancelled', ended_at = now(), ended_by = 'going back to 0.37'
    WHERE kind IN ('device', 'recorded_terminal') AND state = 'pending'
      AND tenant_id IN (SELECT tenant_id FROM access_request_policies
                         WHERE recorded_terminal_only AND recorded_kind = 'recorded_desktop');
   UPDATE access_request_policies SET recorded_kind = '' WHERE recorded_kind <> '';
   ALTER TABLE access_requests FORCE ROW LEVEL SECURITY;
   ALTER TABLE access_request_policies FORCE ROW LEVEL SECURITY;
   COMMIT;
   ```

   Don't choose recorded desktops for a client group again before you go forward again.

3. Install 0.37 on each node, and start them. Never start a 0.37 node on a 0.38 database before the SQL above has
   run: 0.37 reads a group of recorded desktops only as one of recorded terminals only, and would let terminals
   through there. Nothing else in Postgres needs to change: 0.37 ignores the new columns and tables, keeps
   the desktop setting as it is when an administrator changes the terminals' one, and shows desktop recordings as
   recordings without output. Its retention deletes their rows when they are due.
4. The pictures stay in the store. 0.37 doesn't read or delete them. To delete them, delete `desktop/` in the store
   (the directory or the bucket); to keep them for when you go forward again, leave them. Back on 0.38, files without
   a row are deleted a day later, the others replay as before.

### Upgrading to 0.36

0.36 adds [failover for tunnels between devices](/docs/remote-access/tunnels-between-devices/#failover-several-entry-or-exit-devices),
[approvals of a recorded terminal only](/docs/remote-access/access-requests/#recorded-terminal-only) and
[agent access](/docs/automation/agent-access/). `rportd migrate` adds their tables, the column `kind` of access requests
and the setting `recorded_terminal_only` of client groups. A device process gets two new functions,
`device_door_members` and `device_member_entry_doors`, granted with `--grant-device-to`. They are optional: without them
a device process serves each tunnel through its first entry and exit device only, and says so once in its log. The order:

1. Run `rportd migrate --grant-device-to ROLE` with the new release.
2. Update every node, the bootstrap node first. Don't restart a node of the older release in between: once the
   functions are granted, its device process refuses to start until it is updated.
3. Only then give a tunnel a second entry or exit device, require recorded terminals for a client group, or turn agent
   access on. A node of 0.35 serves only a tunnel's first entry and exit device, doesn't know the setting of a client
   group (it lets an approval of the device through there) and has no agent access.

When a platform operator changes an organization's agents, their tokens or the tools published to them, its
administrators are told by email, as for a service account's API token.

### Going back from 0.36 to 0.35

Do these steps in this order:

1. Before the first node goes back, run this as the owner of the schema (the role that runs `rportd migrate`), for all
   organizations at once. 0.35 lets an approval of the device through on every device and has no AI agents, so it ends
   the running approvals of the device in organizations where a client group requires recorded terminals only (those
   approvals counted as a recorded terminal), turns that setting off, ends the agents' approvals, cancels their requests
   and turns agent access off. Approvals of a recorded terminal are kept and let nothing through in 0.35. The agents,
   their tokens and tools stay for going forward again. The tables enforce row-level security on their owner too, so
   the transaction lifts that for its own statements, and puts it back:

   ```sql
   -- Going back from 0.36 to 0.35: run as the owner of the schema
   BEGIN;
   ALTER TABLE access_requests NO FORCE ROW LEVEL SECURITY;
   ALTER TABLE access_request_policies NO FORCE ROW LEVEL SECURITY;
   ALTER TABLE agent_requests NO FORCE ROW LEVEL SECURITY;
   ALTER TABLE agent_settings NO FORCE ROW LEVEL SECURITY;
   UPDATE access_requests SET ended_at = now(), ended_by = 'going back to 0.35', end_reason = 'revoked'
    WHERE kind = 'device' AND state = 'approved' AND ended_at IS NULL AND ends_at > now()
      AND tenant_id IN (SELECT tenant_id FROM access_request_policies WHERE recorded_terminal_only);
   UPDATE access_request_policies SET recorded_terminal_only = false WHERE recorded_terminal_only;
   UPDATE access_requests r SET ended_at = now(), ended_by = 'going back to 0.35', end_reason = 'revoked'
    WHERE r.state = 'approved' AND r.ended_at IS NULL AND r.ends_at > now()
      AND (r.requested_by LIKE 'agent:%/%'
           OR EXISTS (SELECT 1 FROM agent_requests a WHERE a.tenant_id = r.tenant_id AND a.request_id = r.id));
   UPDATE access_requests r SET state = 'cancelled'
    WHERE r.state = 'pending'
      AND (r.requested_by LIKE 'agent:%/%'
           OR EXISTS (SELECT 1 FROM agent_requests a WHERE a.tenant_id = r.tenant_id AND a.request_id = r.id));
   UPDATE agent_settings SET enabled = false, updated_at = now(), updated_by = 'going back to 0.35' WHERE enabled;
   ALTER TABLE access_requests FORCE ROW LEVEL SECURITY;
   ALTER TABLE access_request_policies FORCE ROW LEVEL SECURITY;
   ALTER TABLE agent_requests FORCE ROW LEVEL SECURITY;
   ALTER TABLE agent_settings FORCE ROW LEVEL SECURITY;
   COMMIT;
   ```

   Don't turn agent access or the setting on again before the nodes run 0.35.

2. Take away the device role's rights on the functions that came with failover, as the owner of the functions or a
   superuser, before the first node goes back. A device process of 0.35 refuses to start while its role may run them. Put
   the name of your device role in place of `procy_device`:

   ```sql
   REVOKE EXECUTE ON FUNCTION device_door_members(text, text[]), device_member_entry_doors(text, text) FROM procy_device;
   ```

   From then on, the device processes of 0.36 that still run serve only the first entry device of each tunnel between
   devices, so go on with the next step at once.

3. Install 0.35 on each node, one right after another.

The tunnels keep their first entry and exit device; the others are kept in `door_members` and ignored. On each node, with
0.36 still installed, also take the SQLite files in its data directory back (it changes nothing in Postgres):

```shell
rportd migrate -c /etc/rport/rportd.conf --back-to 0.35
```

Where a node runs separate API and device processes, use the configuration file of the device process: its data
directory has the files.

To go forward, run `rportd migrate` with `--grant-device-to` again before you start 0.36, and set again what you turned
off.

On SQLite, see [going back from 0.36 to 0.35](/docs/self-hosting/quick-start/#going-back-from-036-to-035).

### Going back from 0.35 to 0.34

Do these steps in this order:

1. Turn access requests off for every client group: delete every access request policy, in the web UI or with
   `DELETE /api/v1/access-requests/policies/{group_id}`. 0.34 doesn't check approvals, and the policies are not kept
   for going forward again.
2. If `[oidc]` lists several providers, put the single-provider configuration back first, as described in
   [rolling back a cluster](/docs/self-hosting/oidc/#upgrading-and-rolling-back-a-cluster).
3. Take away the device role's rights on the functions that came with access requests, as the owner of the functions
   or a superuser, before the first node goes back. Put the name of your device role in place of `procy_device`:

   ```sql
   REVOKE EXECUTE ON FUNCTION device_access_policies(text) FROM procy_device;
   REVOKE EXECUTE ON FUNCTION device_access_gating(text, text, text[]) FROM procy_device;
   ```

4. Install 0.34 on each node, one right after another.

A device process of 0.35.0 leaves the SQLite files in its data directory as 0.34 can open them. One of 0.35.0-rc.1
migrated `api_sessions.db`, and 0.34 then stops at startup with `failed to open …/api_sessions.db: failed to migrate DB
to the latest version: file does not exist`. On such nodes, before 0.34 starts, run with 0.35 still installed:

```shell
rportd migrate -c /etc/rport/rportd.conf --back-to 0.34
```

It changes only the SQLite files in the data directory, not Postgres. A device process keeps no sessions in that
file, so deleting `api_sessions.db` and its `-wal` and `-shm` files works too.

To go forward again, run `rportd migrate` with `--grant-device-to` before you start 0.35, and update the nodes right
after one another: from the moment it has run, a device process of 0.34 that restarts refuses to start until its node
runs 0.35. Set the access request policies again.

On SQLite, see [going back from 0.35 to 0.34](/docs/self-hosting/quick-start/#going-back-from-035-to-034).

### Going back from 0.34 to 0.33

0.33 has tunnels between devices off unless `rportd.conf` says otherwise. If you use them, set `enabled = true` in `[doors]`
on every node first. The same goes for `rport.conf` on a device whose client goes back to 0.33. The tunnels you created are
kept either way.

### Going back from 0.33 or later to 0.32

If `rportd.conf` has `enabled = true` in `[doors]`, remove it on every node first: on Postgres, 0.32 doesn't start with it. If
you never set it, there is nothing to change: in 0.32, tunnels between devices are off.

A device process of 0.32 refuses to start while its database role may run functions it doesn't know, with a message that
names them. Before the first node goes back, take those rights away, as the owner of the functions or a superuser. Put
the name of your device role in place of `procy_device`:

```sql
REVOKE EXECUTE ON FUNCTION device_entry_doors(text, text), device_door(text, text), device_client_node(text, text)
  FROM procy_device;
```

Coming from 0.36 or later, take the rights of [going back to 0.35](#going-back-from-036-to-035) away too.

To go forward, run `rportd migrate` with `--grant-device-to` again before you start 0.33.

### Going back from 0.32 to 0.31

A device process of 0.31 refuses to start while its database role may run functions it doesn't know, with a message that
names them. Before the first node goes back, take those rights away, as the owner of the functions or a superuser. Put
the name of your device role in place of `procy_device`:

```sql
REVOKE EXECUTE ON FUNCTION device_public_ports(text), ingest_port_openers(jsonb) FROM procy_device;
```

0.31 doesn't know the [public ports](/docs/self-hosting/fine-tuning-the-server/#public-ports) setting: ports of an
organization set to Off or With an IP list can open to everyone again. To go forward, run `rportd migrate` with
`--grant-device-to` again before you start 0.32.

On SQLite, 0.31 doesn't start on a database that 0.32 has changed. Restore the data directory from a backup made before
the upgrade.

## The vault

```toml
[vault]
  ## "kms" or "local" (required on Postgres)
  key_provider = "local"
  local_key_file = "/etc/rport/vault.key"
  ## for "kms":
  #kms_key = "projects/<project>/locations/<location>/keyRings/<ring>/cryptoKeys/<key>"
```

Each tenant gets its own random vault key, stored in Postgres and wrapped by a 32-byte key from a local file
(`local`: hex or base64; create one with `openssl rand -hex 32`) or by a Google Cloud KMS key (`kms`, using the Google
application default credentials, which need encrypt and decrypt rights on the key). The vault needs no passphrase and
can't be locked.

{{< hint type=important >}}
**Back up the wrapping key.** Losing the key file or the KMS key loses every tenant's vault.
{{< /hint >}}

## Move a standalone server to Postgres

`rportd import` copies the data of a **stopped** standalone server into a tenant. It only reads the source, and refuses
a data directory a running server still holds. Import before starting the Postgres servers (or while they're stopped):
logins and vault writes during an import can collide with imported ids.

```shell
rportd import -c /etc/rport/rportd.conf \
  --from /var/lib/rport --from-config /etc/rport/rportd.conf.sqlite \
  --dsn 'postgres://rport_owner:…@db.example.com:5432/rport' \
  --with-history --dry-run
```

* `-c` is the configuration of the Postgres server; `--from` the old data directory; `--from-config` the old
  configuration file. Users and client credentials are read from the old auth settings (auth files, `auth`, or
  `[database]` tables on SQLite).
* `--tenant` (default `default`) is the tenant to import into. With `--dsn` (the schema owner) it is created if
  missing.
* `--with-history` also copies jobs, the audit log, monitoring data and notifications.
* `--dry-run` reads and checks everything and prints the counts, but writes nothing.
* Vault values are decrypted with the old passphrase and encrypted with the tenant's new key. Pass the passphrase in
  `RPORT_VAULT_PASSPHRASE`, or with `--vault-passphrase-stdin` on the first line of stdin.

The import runs in one transaction and prints, for each kind of data, how many rows it read, added, found present and
skipped, with reasons. Running it again adds nothing new. Client ids, credentials, passwords, API tokens and job ids
are kept, so clients and users carry on without changes. Users keep their own SSH keys too, unless the tenant already has
another user of that name.

Built-in library entries (such as `client-update` and `os-updates`) exist once per tenant. The import doesn't copy a
built-in the tenant already has; it points the schedules and jobs that use it at the tenant's entry and lists the ids
it mapped. Your own library entries keep their ids.

## Run several nodes

Several nodes can share one database and serve the same users, organizations, devices and data, behind a load
balancer. Nodes don't replicate data to each other: the database is the only shared state, and every node is the same
binary.

### What the nodes share

Give every node:

* the same `[api] jwt_secret`, so a token issued by one node is accepted by the others;
* the same `[server] key_seed`, so devices see the same fingerprint whichever node they reach;
* the same vault wrapping key (the same `kms_key`, or the same key file);
* the same `[server] url`, the public device addresses that pairing hands out;
* the same `purge_disconnected_clients` and `keep_disconnected_clients` (device limits are counted with them);
* the same time zone (`TZ`): schedules fire at the cron time of the node's zone;
* the same store of desktop recordings (server 0.38.0 and later): the same `[recordings]
  desktop_bucket`, or a `desktop_directory` that is one shared directory for all nodes (see
  [where desktop recordings are kept](/docs/remote-access/session-recording/#where-desktop-recordings-are-kept));
* its **own** `[cluster] node_id`. Two nodes with the same id would both claim the same clients.

### Node roles

`[storage] role` sets what a process serves:

| Role | Serves | Database login |
| --- | --- | --- |
| `all` (default) | the API, the UI and the client listener | the application role |
| `api` | the API and the UI; no client listener | the application role |
| `device` | the client listener only (`[api] address` must be empty) | the device role |

A **device process** connects with the narrow device role: it can only call the functions devices need (credential
checks, client records, tunnel rules, the ingest functions), never read users, tokens, sessions or the vault. What
devices report goes into a local outbox (`outbox.db` in its data directory) and is shipped to the database in batches,
so nothing is lost while the database is briefly unreachable. A device process needs no `jwt_secret` and no `[vault]`.
A break-in through the client listener lands in a process that can't read accounts.

Small clusters can run one `all` process per node. For the strongest isolation, run two processes of the same binary
on each node, under different system users with different database logins: an `api` process and a `device` process,
both with the same `node_id`.

### Peer calls

Without peer calls, only **one** node may accept client connections. Run it with `role = "all"` and every other node
with `role = "api"`. The `all` node holds a lease in the database; a second `all` node refuses to start ("node …
accepts the client connections of this database") until the first has been stopped for a minute. API nodes answer
"client is not connected" for work on clients (commands, scripts, tunnels), so send that work to the `all` node.

With peer calls, any number of nodes accept clients, and every API process can work on every client: it looks up the
node holding the client's connection in the database and passes the work on (commands and scripts with live output,
uploads, tunnels, port checks, update status, tags and labels). Nodes call each other over HTTPS with mutual TLS:

```toml
[cluster]
  node_id = "node-1"
  region = "us-central1"            # informational
  ## Where other nodes reach this process (processes with a client listener only).
  peer_address = "10.20.0.5:7443"
  #peer_listen = "0.0.0.0:7443"     # the address to bind, if not peer_address
  trust_domain = "rport"            # default
  ca_file = "/etc/rport/peer/ca.crt"
  cert_file = "/etc/rport/peer/node.crt"
  key_file = "/etc/rport/peer/node.key"
```

Peer calls are on when the certificate files are set. All certificates come from one CA and carry the node id and the
process's roles as URIs `spiffe://<trust_domain>/role/<role>/node/<node_id>`: role `api` for a process that makes
calls, `device` for one that answers them, both for an `all` process. A process answers only callers with the `api`
role, so a device process can't make other nodes run commands, and a caller checks that the answering certificate is
the `device` of the node the database names. Certificate files are re-read when they change, so short-lived
certificates can be rotated without a restart.

Issuing certificates is up to your deployment. For development and tests, `rportd cluster ca` and
`rportd cluster cert` create a CA and node certificates. Also for development only, `peer_secret_file` (a shared
secret of at least 16 characters) with `insecure_dev = true` replaces the certificates: plain HTTP, and anyone with
the secret can pose as any role. Keep the peer port reachable from the cluster's own nodes only.

### An api process and a device process

The two halves of one node, sharing `node_id`, `key_seed` and the CA. The api process:

```toml
[server]
  url = ["https://connect.example.com"]
  key_seed = "…"
  data_dir = "/var/lib/rport-api"

[api]
  address = "0.0.0.0:3000"
  base_url = "https://procy.example.com"
  jwt_secret = "…"
  doc_root = "/opt/procy/docroot"
  trusted_proxies = ["10.0.0.0/8"]

[storage]
  backend = "postgres"
  dsn_file = "/etc/rport/api-dsn"
  role = "api"

[vault]
  key_provider = "kms"
  kms_key = "projects/…/cryptoKeys/…"

[cluster]
  node_id = "node-1"
  ca_file = "/etc/rport/peer/ca.crt"
  cert_file = "/etc/rport/peer/api.crt"
  key_file = "/etc/rport/peer/api.key"
```

The device process:

```toml
[server]
  address = "0.0.0.0:8080"
  url = ["https://connect.example.com"]
  key_seed = "…"
  data_dir = "/var/lib/rport-device"
  ## this node's own public name: tunnels opened here are reached through it
  tunnel_host = "node-1.connect.example.com"
  used_ports = ['20000-30000']

[api]
  address = ""

[storage]
  backend = "postgres"
  dsn_file = "/etc/rport/device-dsn"
  role = "device"

[cluster]
  node_id = "node-1"
  peer_address = "10.20.0.5:7443"
  peer_listen = "0.0.0.0:7443"
  ca_file = "/etc/rport/peer/ca.crt"
  cert_file = "/etc/rport/peer/device.crt"
  key_file = "/etc/rport/peer/device.key"
```

If you turn on [metering or billing](/docs/self-hosting/payment-provider/), set `[metering]` and `[billing]` in both
processes: device processes count tunnel bytes and enforce transfer limits too.

### Load balancer

Use two hostnames, for example `procy.example.com` for the UI and API and `connect.example.com` for devices.

* **UI and API** go to the api (or `all`) processes. Keep them close to the database: an API request makes many
  queries in a row, so an API process one region away is much slower.
* **Devices** go to the device (or `all`) processes of every region. Device connections are long-lived websockets:
  set the backend timeout well above the client keepalive, and drain connections slowly when a node goes away.
  Devices reconnect to another node by themselves.
* **TLS** ends at the load balancer; list its addresses in `trusted_proxies` of the api processes. Behind a load
  balancer all devices seem to come from its addresses, so set `max_failed_login = 0` in `[server]` of the device
  processes, or one device's wrong password bans everyone (see
  [securing the server](/docs/self-hosting/securing-the-server/)).
* **Tunnels** bypass the load balancer: a port tunnel is reached at the `tunnel_host` of the node holding it, plus its
  port, so give each device node its own public name and open its `used_ports` in the firewall. Ports are allocated
  per node. [Tunnels on subdomains](/docs/remote-access/tunnels-on-subdomains/) are not set up per node yet.

Some state stays in the API process that created it. If several API processes serve the UI, the load balancer must
send a user's requests to the same one (session affinity) for:

* two-factor login: the code sent at login is known only to the process that sent it;
* login attempts and bans: each process counts failed logins on its own;
* device pairing codes;
* live job output in the UI (websockets) and uploads in progress.

### How the nodes stay in sync

* **Caches.** Each node caches clients and API sessions. A change on one node reaches the others within about a second
  through a change feed in the database (`NOTIFY` plus polling). A session revoked on one node (logout, password
  change, deleted user) is refused by the others. A node that can't read a changed client or schedule tries again every
  few seconds until it can.
* **Background work.** Clean-ups, library pruning, metering roll-ups and billing jobs run on one node at a time: a node
  takes a lease in the database and renews it; when it stops, another takes over within about one and a half
  intervals.
* **Schedules.** Every node knows every schedule. Each run is recorded in the database before it starts, so it starts
  once however many nodes are due to start it. Without peer calls only the `all` node starts runs.
* **Connected devices.** Device processes record each connection in the database and renew it every 20 seconds. A
  device connecting to a second node replaces its older session. When a node dies without saying so, its devices are
  shown disconnected within about a minute.
* **Restarting a node.** Its devices connect again after about 5 to 16 seconds, perhaps to another node. Work for a
  device that lost its connection less than about 30 seconds ago (commands, scripts, tunnels, uploads, terminals) waits
  up to about 20 seconds for it, and fails as "client is not connected" if the device takes longer. A command that may
  have reached the device is never sent twice: if the connection between the nodes breaks before the answer, the error
  says that it is unknown whether the command was carried out.
* **Tunnels after a restart.** The tunnels of a device come back when it reconnects, to the restarted node or to
  another one: the node reads them from the database, and a device process also from its outbox, so that a tunnel
  closed just before the restart stays closed. Each is checked again as if it were opened now (see
  [when the device reconnects](/docs/remote-access/managing-tunnels/#when-the-device-reconnects)). Nodes of 0.41 and
  earlier don't do this; a cluster with both brings tunnels back only on the newer nodes. It needs no migration and no
  new right for the device role. A device process ships its outbox before it stops, and answers a close of a tunnel
  once the database has it. Its outbox file gets an index of client states on the first start; 0.41 can still use the
  file. While the cluster has nodes of both versions, don't move devices between organizations: a tunnel written by
  0.41 doesn't record its organization, so a newer node may start it again in the device's new one.

### Operating a cluster

* **Long transactions hold back every node.** A transaction left open on the database (an idle `psql` session that
  changed something, a long import) delays the change feed until it ends; nodes log a warning. Set
  `idle_in_transaction_session_timeout` on the database, and prefer a database server that doesn't also run long
  transactions for other applications.
* **The change feed keeps three days.** A node stopped for longer (or cut off from the database) reloads what it
  caches.
* **After restoring a dump into another Postgres server**, run `rportd migrate` before starting the nodes: it resets
  the change feed, whose transaction ids come from the old server. Nodes refuse to start until then.
* **When the database is down**, connected devices keep their sessions and tunnels and device processes queue results
  in their outbox. New device connections are refused and retried, and the UI and API return errors.
* **Which node serves what.** The operator console's **Servers** page lists the nodes with a client listener, their
  status, version, devices online and traffic ([Organizations](/docs/self-hosting/multi-tenancy/)).

## Organizations, signup and billing

These need Postgres and have their own pages:

* [Organizations](/docs/self-hosting/multi-tenancy/): platform operators, organizations, members of several
  organizations, device limits and self-service signup.
* [Usage, plans and payments](/docs/self-hosting/payment-provider/): metering, billing plans, transfer limits and
  Stripe.
* [Sign in with Google or Microsoft](/docs/self-hosting/oidc/): required for platform operators.

## Developing

`go run ./server/storage/postgres/pgtest/devdb` starts a throwaway Postgres without Docker and prints a `[storage]`
section for it. Run the Postgres tests with `make test-postgres`, or with `RPORT_TEST_POSTGRES_URL` set to a superuser
URL; without it they are skipped.
