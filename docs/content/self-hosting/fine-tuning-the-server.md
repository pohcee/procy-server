---
title: "Fine-tuning the server"
weight: 110
slug: fine-tuning-the-server
aliases:
- /advanced/fine-tuning-the-server/
- /advanced/fine-tuing-rport-server/
---
{{< toc >}}

Settings of a self-hosted server: how many clients reconnect at once after a restart
(`max_concurrent_ssh_handshakes`), how much [public ports](#public-ports) its organizations may allow,
[tunnels between devices](#tunnels-between-devices) and [cloud storage](#cloud-storage).

## Reconnecting clients

Tune a server with many clients so they all reconnect quickly after a restart. The setting is
`max_concurrent_ssh_handshakes` in the `[server]` section of `rportd.conf`.

### What it does

When the server comes back after a downtime, all clients try to reconnect at once (the "thundering herd"). Each
connection starts with an SSH handshake, which costs CPU time. If too many handshakes run at the same time, they all
slow down, run into timeouts and start over.

`max_concurrent_ssh_handshakes` caps how many handshakes run at the same time; the others wait in a queue. The default
is half the number of CPU cores (at least 1). `rportd` logs a warning if you set it above twice the number of cores.

```text
[server]
  ## Defaults to half the number of CPU cores.
  #max_concurrent_ssh_handshakes = 4
```

### Questions

#### Can I remove the limit?

No. Without a cap, the server is overloaded exactly when it needs its resources most: during mass reconnections.

#### What happens if I raise it?

More handshakes run at once. That only helps if the server has the CPU to finish them before clients time out. On a
machine with 2 slow cores, 100 handshakes compete for CPU time, all time out, and no client gets connected. On a machine
with 256 cores, 100 would be a conservative value.

#### What happens if I set it too low?

Clients queue up and wait longer, and long waits turn into client-side timeouts. Clients retry with an increasing
back-off (up to their `max_retry_interval`), so every timeout delays the next attempt, and it takes longer until all
clients are back.

#### How should I tune it?

* **Start with the default.** CPU is usually the limit, and half the number of cores has given the most stable results.
* **Size the server** for the peak after a downtime: CPU, memory and network.
* **Measure** CPU usage, bandwidth and how long it takes until all clients are back after a restart, then adjust in
  small steps.

### Further recommendations

* **Plan downtimes.** Keep restarts short and avoid busy hours.
* **Monitor** CPU, bandwidth and the share of successful connections, especially right after a restart.
* **Test** reconnection storms in a test environment before changing the value in production.
* **Spread the load.** With [several nodes on Postgres](/docs/self-hosting/postgres/#run-several-nodes) and peer calls,
  any number of nodes accept clients, and the setting applies to each one.

## Public ports

Each organization chooses whether it has public ports: **Off**, **With an IP list** or **Open to everyone** (see
[organizations](/docs/hosted/organizations/#public-ports)). A server with one organization, on SQLite, has the same
setting on its Organization page. In `rportd.conf` you set the most an organization may choose, and what a new one
starts with:

```toml
[public_ports]
  ## The most an organization may choose: "open" (default), "list" or "off".
  #max = "open"
  ## What a new organization starts with: "open" (default), "list" or "off". At most max.
  #new_organizations = "open"
```

* **`max`** caps what an organization may choose. An organization gets the lower of its own choice and `max`. Its own
  choice is kept, so raising `max` again gives it back; until then the Organization page says that the server allows
  less, and the higher choices can't be picked. A choice above `max` is refused with `ERR_CODE_PUBLIC_PORTS_ABOVE_MAX`.
* **`new_organizations`** is what an organization starts with when it is made: by `rportd org add`, signup or the
  operator console, and the `default` organization of a new SQLite database. It is `open` for now. `rportd` doesn't
  start with a value it doesn't know, or with `new_organizations` above `max`.
* **Upgrading changes nothing.** Every organization that existed before this setting came reads Open to everyone, on
  SQLite and on Postgres, until its administrators change it.
* **Lowering `max` closes what it no longer allows.** At start, after its devices are back, each server closes the
  tunnels that their organization's setting and `max` no longer allow, with their open connections. A device's own
  tunnels (`remotes`) and the tunnels it gets back at reconnect are checked as they open.

In a cluster, set the same `max` on every node: each node checks the tunnels of the devices it holds. A change of an
organization's setting reaches every node within seconds. While a node runs an older release, lowering the setting is
refused with `ERR_CODE_PUBLIC_PORTS_NODES_UPDATING` ("Try again when the update is finished."); raising it works.

If a node can't read an organization's setting, for example while Postgres is down, it opens no new public port for
it (`ERR_CODE_PUBLIC_PORTS_UNKNOWN`) and closes none that is open. Devices still connect.

## Tunnels between devices

{{< anchor "local-doors" >}}

[Tunnels between devices](/docs/remote-access/tunnels-between-devices/) (beta, from version 0.33.0) let a machine on one
network reach one service behind another device. From version 0.34.0 they are on; before that, they needed
`enabled = true`. `rportd.conf` calls them doors. To turn them off, set this and restart `rportd`:

```toml
[doors]
  enabled = false
```

The other settings are their limits. These are the defaults:

```toml
[doors]
  ## How many connections one tunnel may have open at once
  #max_connections = 100
  ## How many new connections one tunnel takes per second, and in a burst
  #new_per_second = 20
  #burst = 100
  ## How many tunnels one entry device may have
  #max_per_client = 50
  ## The most time to set up a connection
  #setup_timeout = '30s'
```

* All of them must be greater than 0. With `enabled = true` in the file, `rportd` doesn't start otherwise. Without it,
  tunnels between devices are then off, and the log says why.
* The limits apply to each tunnel, not to the whole server.
* Being on opens nothing by itself. An administrator must create each tunnel, and it must also be in the `rport.conf` of
  both its devices.
* Tunnels between devices use no port on the server.
* Turned off, the server refuses their connections and the `/doors` API answers `404`. The tunnels you created are kept.

In a cluster, use the same settings on every node.

## Cloud storage

[Cloud storage](/docs/remote-access/cloud-storage/) (beta, from version 0.44.0) is on by default. File contents go
directly between the devices and Google; the server keeps the settings, sends each device short-lived tokens and shows
what the devices report. `rportd.conf` calls the section `[cloud_storage]`, because `[storage]` is where the server
keeps its own data. To turn it off, set this and restart `rportd`:

```toml
[cloud_storage]
  enabled = false
```

The other settings, with their defaults:

```toml
[cloud_storage]
  ## When a device is told its token expires, at most, so that it asks for a new one: from 10 minutes to 1 hour
  #token_lifetime = '1h'
  ## How often each device with copies or cloud drives is sent its settings again, with fresh tokens.
  ## Must be shorter than token_lifetime.
  #push_interval = '30m'
  ## How long the last status of a copy or cloud drive that nothing was heard of is kept
  #status_retention = '720h'
```

* **Turned off**, the `/storage` and `/clients/{id}/storage` API answers `404`, devices get nothing, and the website
  hides cloud storage. Locations, copies and drives are kept. Devices of 0.44 stop all their copies and cloud drives
  when they connect to the restarted server, also those that use the device's own Google access. Nothing is deleted:
  the devices keep the copies' indexes and the drives' caches, and start again when it is turned on.
* **Outbound access.** For storage locations with a service account key, the server signs in at
  `oauth2.googleapis.com` and limits each token at `sts.googleapis.com`. **Check access** also reaches
  `storage.googleapis.com`. All on TCP 443; the server uses the `HTTPS_PROXY` environment variable if it is set.
  Locations with the device's own access need none of this.
* **The vault.** Keys are kept in the organization's [vault](/docs/automation/vault/). It must be unlocked to add or
  replace a key, and to make tokens.
* **Postgres.** `rportd migrate` adds the cloud storage tables (migration 2600) and grants the device role the two
  functions through which device processes store what devices report. Until it is granted, device processes keep no
  status, and devices get their settings only from the API processes. Nodes of 0.43 beside 0.44 need nothing, and
  0.43 works on the database of 0.44 (devices that connect to 0.43 stop their copies and cloud drives, as when cloud
  storage is turned off). See [Postgres](/docs/self-hosting/postgres/#upgrades).
* **A cluster.** Use the same `[cloud_storage]` settings on every node. Only API processes, which have the vault, make
  tokens; device processes pass them on sealed, and can't read them.

Devices need version 0.44.0 or later of the client. Older clients get nothing new and see no difference.
