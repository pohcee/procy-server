---
title: "Tunnel activity"
weight: 60
slug: tunnel-activity
---
{{< toc >}}

A tunnel to a device is a public port on the server, guarded only by its ACL (the addresses allowed to use it). Tunnel activity
shows who used your tunnels: every connection attempt, from which address, to which device and tunnel, whether the
ACL let it in, how long it lasted and how much it carried, and which server took it. It also shows the connections
people make through their sign-in with [`procy`](/docs/remote-access/connecting-with-procy/): who made them, and
whether they were encrypted to the device. It applies to hosted Procy and
to self-hosted servers.

## What is recorded

The server that holds a tunnel records each attempt to use it:

* **TCP tunnels**: one entry per connection.
* **UDP tunnels**: one entry per flow, the datagrams from one source address. A flow ends after 2 minutes without
  datagrams.
* **Tunnels through the browser** (RDP, VNC and HTTP through the tunnel proxy): one entry per connection to the
  proxy, with the real address of the browser.
* **Connections through procy** (`procy forward`, `procy connect` and the commands built on them): one entry per
  connection, with protocol `connect`, the person's username, no public port and no tunnel.
* **Connections through [tunnels between devices](/docs/remote-access/tunnels-between-devices/)** (beta): one entry per
  connection, with protocol `door`. The device is the entry device, `tunnel_id` is the tunnel's id, `remote` names the target and
  the exit device, and `source_ip` is the machine on the entry device's network. `encryption` `device` means encrypted
  from the entry device to the exit device.
* **[Direct connections](/docs/devices/direct-connections/)** (beta) between devices and of `procy` are entries like the others, and
  the web interface shows **Direct** in place of the server. The server introduced the two ends but didn't carry the data, and the
  bytes don't count as traffic of your organization. Connections from web pages to a program on a device aren't recorded here.
* **Denied attempts** are grouped: all attempts of one address on one tunnel within a minute make one entry, with
  the number of attempts. A port scan can't flood the log.

Each entry has:

| Field | Meaning |
| --- | --- |
| `id` | the entry's id |
| `client_id`, `client_name` | the device (`client_name` is empty when it isn't known) |
| `tunnel_id`, `scheme`, `protocol` | the tunnel, its service (ssh, rdp, ...) and `tcp`, `udp`, `proxy`, `connect` or `door` |
| `local_port`, `remote` | the tunnel's public port on the server (0 for `connect` and `door`) and its target on the device's side |
| `username` | who opened it through a sign-in (`procy`, a browser terminal, a drive); empty for a public port |
| `encryption` | `device`: encrypted to the device; `server`: readable on the server; empty for a public port |
| `path` | `direct`: the data went [straight between the two ends](/docs/devices/direct-connections/); empty: through the server |
| `node_id` | the server that carried it (in a cluster) |
| `source_ip`, `source_port` | where the connection came from (the port is 0 for grouped denials) |
| `status`, `reason`, `attempts` | the outcome and, for a denial or failure, why |
| `started_at`, `ended_at` | when it started and ended (`null` while it is open) |
| `bytes_to_device`, `bytes_to_user` | what it carried each way; for direct connections, as the two ends say |
| `state` | `active`, `closed` or `lost` |
| `source_familiar` | whether the address signed in to your organization lately |

### Outcomes

* `allowed`: the ACL let the connection in. It may still be open.
* `denied`: the tunnel's ACL turned the address away. For a tunnel between devices, the address isn't an
  allowed source, or a limit was reached.
* `failed`: the connection was allowed, but the server couldn't reach the tunnel's target through the device. For a
  tunnel between devices, see [when a connection fails](/docs/remote-access/tunnels-between-devices/#when-a-connection-fails).

### States

* `active`: the connection is open, and the server holding it has been running since it started.
* `closed`: the connection ended. Denied and failed attempts are always closed: they hold nothing open.
* `lost`: the connection was never reported as ended, and the server that held it restarted or went away since.
  The connection was cut then.

### Why a connection ended

A connection that Procy ended itself, while it was allowed and open, has a `reason`:

* `public_ports`, shown as **Closed: public ports were turned down**: an administrator turned the organization's
  [public ports](/docs/hosted/organizations/#public-ports) down, and the tunnel was no longer allowed. The tunnel closed
  with all its connections.
* `acl_changed`, shown as **Ended: no longer in the tunnel's IP list**: the tunnel's IP list was changed and no longer
  allows the connection's address. Connections from addresses still in the list go on.

### Familiar sources

An address is **familiar** when someone signed in to your organization's API or web interface from it in the last
30 days. A connection from an unfamiliar address isn't wrong by itself (a device admin working from a new network,
for example), but it is worth a look, above all when the tunnel has no ACL. Self-hosted servers without Postgres
can't tell, and report `null`.

### Person and encryption

A connection through `procy` to a device with a recent Procy client is encrypted from the person's computer to the
device, and has `encryption` `device`. The web interface shows it as **Encrypted to the device**. A connection to a
device with an older client, a browser terminal or a drive has `encryption` `server`, shown as
**Readable on the server**. Connections to a public port have neither field set. Servers before this version don't
send the two fields; their entries look as before.

## Retention

Entries are kept 30 days, like the device connection events, then deleted.

## Privacy

Only addresses, ports, usernames, counts and timing are recorded. Nothing that passes through a tunnel is read or kept.

## In the web interface

Users with the **audit log** permission find **Tunnel activity** in the menu under **Tunnels**. It shows
the last 24 hours (connections, denied attempts, failures, connections active now and unfamiliar sources), the
connections per server, and the list of connections with filters by device, tunnel, outcome, state, server, source
and person. A connection through `procy` shows the person in place of the public port, and whether it was encrypted to
the device. Unfamiliar sources and denials stand out.

The **Tunnels** page and each device's tunnel list mark tunnels without an ACL as **Open to any address**. Give such
tunnels an ACL (see [managing tunnels](/docs/remote-access/managing-tunnels/)) unless they really must be reachable
from anywhere.

## API

Both routes need the audit log permission and return only your organization's connections. `GET /api/v1/status`
reports `"tunnel_activity": true` in its `capabilities` where the server offers them.

### List connections

`GET /api/v1/tunnel-activity`, newest first, takes:

* `filter[client_id]`, `filter[tunnel_id]`, `filter[node_id]`, `filter[source_ip]`, `filter[username]`: exact matches;
* `filter[status]`: a comma list of `allowed`, `denied` and `failed`;
* `filter[state]`: `active`, `closed` or `lost`;
* `filter[since]`, `filter[until]`: RFC 3339 times (the connection's start);
* `page[limit]` (default 50, at most 500) and `page[offset]`.

```bash
curl -s -u "$CREDS" "$PROCY/tunnel-activity?filter[status]=denied&page[limit]=20"
```

```json
{
  "data": [
    {
      "id": "8c1f...", "client_id": "a1b2c3", "client_name": "Office router", "tunnel_id": "1", "node_id": "node-1",
      "protocol": "tcp", "scheme": "ssh", "local_port": 20005, "remote": "127.0.0.1:22",
      "source_ip": "203.0.113.7", "source_port": 0, "status": "denied", "reason": "", "attempts": 12,
      "started_at": "2026-11-28T10:00:00Z", "ended_at": "2026-11-28T10:01:00Z", "state": "closed",
      "bytes_to_device": 0, "bytes_to_user": 0, "source_familiar": false, "username": "", "encryption": ""
    }
  ],
  "meta": {"count": 1}
}
```

### Summary

`GET /api/v1/tunnel-activity/summary?hours=24` (1 to 720, default 24) counts the connections that started in the
period, and those active now:

```json
{
  "data": {
    "since": "2026-11-27T10:00:00Z", "allowed": 40, "denied": 3, "denied_attempts": 57, "failed": 1, "active": 2,
    "distinct_sources": 6, "unfamiliar_sources": 1,
    "by_node": [{"node_id": "node-1", "allowed": 40, "denied": 3, "denied_attempts": 57, "failed": 1}]
  }
}
```

`denied` counts entries and `denied_attempts` the attempts in them. `unfamiliar_sources` counts the addresses of
allowed connections that weren't familiar (`null` where the server can't tell).

Invalid parameters (an unknown status or state, a time that isn't RFC 3339, a limit or period out of range) are
answered with `400 Bad Request`.

## Operator checks

Platform operators of a cluster find **Tunnel security** in the operator console. It reads the activity of every
organization: totals, per organization and per server, and two isolation checks.

* **Cross-organization sources**: allowed connections to one organization's tunnels from an address that, in the
  period, signed in to other organizations (or to the operator console) and never to that organization. This can be
  harmless (a consultant who works for several organizations, a shared office network), but it is how one
  organization using another's tunnel would show.
* **Open tunnels**: tunnels without an ACL on devices that are online. Anyone on the internet who finds the port can
  try to use them.

**Public-port use** lists, per organization, the public ports opened for tunnels: how often each was opened and
used, and when last (`GET /api/v1/operator/port-use?org=&since=&limit=&offset=`). Organizations don't see it.

The operator overview lists both isolation checks when they aren't zero. The server detail shows a server's recent tunnel
connections, and an organization's detail its tunnel activity.

The operator API serves the same:

* `GET /api/v1/operator/tunnel-activity` takes `org`, `node`, `client_id`, `status` (a comma list), `state`,
  `source_ip`, `username`, `limit` (default 50, at most 500) and `offset`. Each entry is as above, with `org` and `org_name`.
* `GET /api/v1/operator/tunnel-activity/summary?days=7` (1 to 30): totals, organizations (with activity or open
  tunnels), servers, `cross_org_signals` and `open_tunnels`.
* `GET /api/v1/operator/tunnel-activity/cross-org?days=30` (1 to 30): one entry per organization and address, with
  the connections, their first and last time, the tunnels and devices used, and the other organizations
  (`other_orgs`; the operators show as "Operators").
* `GET /api/v1/operator/tunnel-activity/open-tunnels`: the open tunnels with their organization, device, server,
  public port and target.

An address counts as an organization's when one of its members used the API from it: an API session (kept until
it expires) or a successful password or OIDC sign-in in the organization's audit log. Sign-ins of the last 30 days
count even after their session is gone; API tokens used without a session are not counted.

## Upgrading a cluster

Device processes record their tunnel activity through the database function `ingest_tunnel_connections`. Run
`rportd migrate --grant-to <application role> --grant-device-to <device role>` after installing this release, as
for every release, so the device role may call it. A device process whose role lacks the grant still starts: it
logs a warning once and keeps its tunnel activity in its outbox until the grant is given.

A device process of an earlier release refuses to start while its role may execute `ingest_tunnel_connections`
(it allows no SECURITY DEFINER function it doesn't know). Upgrade the device processes before granting, and to roll
one back, revoke it first: `REVOKE EXECUTE ON FUNCTION ingest_tunnel_connections(jsonb) FROM <device role>`.

To roll a device process back below this release, take the grant back first, because a device process refuses to
start when its role may run a database function it doesn't know:

```sql
REVOKE EXECUTE ON FUNCTION ingest_tunnel_connections(jsonb) FROM <device role>;
```
