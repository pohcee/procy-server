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
* Being on opens nothing by itself. An administrator must create each tunnel.
* Tunnels between devices use no port on the server.
* Turned off, the server refuses their connections and the `/doors` API answers `404`. The tunnels you created are kept.

In a cluster, use the same settings on every node.

## Direct connections

For [direct connections](/docs/devices/direct-connections/) (from version 0.52.0), name STUN servers under `[direct]`; this server can
be one itself. See [on your own server](/docs/devices/direct-connections/#on-your-own-server).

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
  ## The longest a device may use a token before it must ask for a new one: from 10 minutes to 1 hour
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
  `storage.googleapis.com`. For people's tokens of [shared storage](/docs/remote-access/shared-storage/), it also
  reaches `iamcredentials.googleapis.com`. All on TCP 443; the server uses the `HTTPS_PROXY` environment variable if
  it is set. Locations with the device's own access need none of this.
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

### Procy storage

[Shared storage](/docs/remote-access/shared-storage/) lives in an organization's own bucket, which needs nothing more,
or in **Procy storage**: a bucket that you, the operator of the server, run for organizations without a Google Cloud
account of their own. Each organization gets a folder in it, with a size limit. Files go directly between devices or
people's computers and Google, with short-lived tokens that the server limits to the organization's folder (and, for
people, to the folders their rules give). Server 0.45.0 and later; without `procy_bucket`, Procy storage isn't offered.

```toml
[cloud_storage]
  ## The bucket of Procy storage. Default: '' (not offered)
  #procy_bucket = 'example-procy-storage'
  ## The folder of the organizations' folders: each gets <procy_prefix><organization id>/. Default: 'orgs/'
  #procy_prefix = 'orgs/'
  ## An organization's size limit unless an operator sets another (GB = 10^9 bytes, GiB = 2^30). Default: '10GB'
  #procy_default_limit = '10GB'
  ## The bucket Google writes procy_bucket's usage logs to, for each organization's downloads and requests.
  ## Default: '' (only the bytes stored are counted)
  #procy_usage_logs_bucket = 'example-procy-storage-logs'
  ## A Google credentials file of an account that can manage procy_bucket. Default: '' (the application default
  ## credentials: on Google Cloud, the machine's service account)
  #procy_credentials = ''
  ## The service account people's tokens are made of, so that a token copied off a computer stops working after
  ## 15 minutes. Default: '' (people's tokens are made of the server's own token and work up to an hour)
  #procy_token_account = 'procy-storage-tokens@example-project.iam.gserviceaccount.com'
```

Set up the buckets once, with the [`gcloud`](https://cloud.google.com/sdk/docs/install) command. The examples use the
project `example-project` and the buckets above:

```shell
# The bucket: private, with deleted and overwritten files kept 7 days (administrators restore them from the website)
gcloud storage buckets create gs://example-procy-storage --project=example-project \
  --location=us-central1 --uniform-bucket-level-access --public-access-prevention --soft-delete-duration=7d

# The usage logs: Google writes them hourly; delete them after 30 days (the server remembers what it read for 40)
gcloud storage buckets create gs://example-procy-storage-logs --project=example-project \
  --location=us-central1 --uniform-bucket-level-access --public-access-prevention
gcloud storage buckets update gs://example-procy-storage-logs --clear-soft-delete \
  --lifecycle-file=logs-lifecycle.json   # {"rule": [{"action": {"type": "Delete"}, "condition": {"age": 30}}]}
gcloud storage buckets add-iam-policy-binding gs://example-procy-storage-logs \
  --member=group:cloud-storage-analytics@google.com --role=roles/storage.objectCreator
gcloud storage buckets update gs://example-procy-storage \
  --log-bucket=gs://example-procy-storage-logs --log-object-prefix=example-procy-storage

# The server's account (here the nodes' service account) manages the files, and reads the logs
gcloud storage buckets add-iam-policy-binding gs://example-procy-storage \
  --member=serviceAccount:procy-node@example-project.iam.gserviceaccount.com --role=roles/storage.objectAdmin
gcloud storage buckets add-iam-policy-binding gs://example-procy-storage-logs \
  --member=serviceAccount:procy-node@example-project.iam.gserviceaccount.com --role=roles/storage.objectViewer
```

Turn object versioning off: soft delete already keeps what was overwritten. Add no lifecycle rule that deletes files
in the bucket: the server deletes an organization's folder itself, when it is due. A rule that aborts incomplete
multipart uploads after some days is fine.

People's tokens are made from a 15-minute token of `procy_token_account`, then limited to their folders. So a token
copied off a computer stops working after 15 minutes. The account needs `roles/storage.objectAdmin` on the bucket, and
the server's account (of `procy_credentials`) needs the role Service Account Token Creator on it. It may be the
server's own account; then it needs the role on itself. The IAM Service Account Credentials API must be on in the
account's project:

```shell
# The account people's tokens are made of (procy_token_account)
gcloud iam service-accounts create procy-storage-tokens --project=example-project
gcloud storage buckets add-iam-policy-binding gs://example-procy-storage \
  --member=serviceAccount:procy-storage-tokens@example-project.iam.gserviceaccount.com --role=roles/storage.objectAdmin
gcloud iam service-accounts add-iam-policy-binding procy-storage-tokens@example-project.iam.gserviceaccount.com \
  --project=example-project --role=roles/iam.serviceAccountTokenCreator \
  --member=serviceAccount:procy-node@example-project.iam.gserviceaccount.com
gcloud services enable iamcredentials.googleapis.com --project=example-project
```

Without `procy_token_account`, people's tokens are made of the server's own token, and work up to an hour after they
are made; the server says so when it starts. If the server may not make the account's tokens, people can't open
shared storage in Procy storage, and the server logs why.

Organizations never see your account or Google's message. A failure of Procy storage (making tokens, listing or
restoring deleted files) answers them 503 `shared_storage_unavailable` in general words, and a device's problem with
it is told in general words too; the cause is only in the server's log.

* **Who gets it.** On a server with [platform operators](/docs/self-hosting/multi-tenancy/#operator-enabled-features),
  an operator turns Procy storage on for each organization, and may set its limit; organizations can ask for it. On a
  server without operators, every organization can choose it.
* **The limit is soft.** The server counts each organization's folder every hour. In between, what `procy` and the
  devices' copies and cloud drives report having written counts toward the limit at once, so it stops handing out
  write access within minutes of an organization going over, and for certain within an hour. Where devices connect to
  a separate [device process](/docs/self-hosting/postgres/#node-roles), what they upload counts only at the hourly
  count. Administrators are emailed at 80% and 100%. Only live files count: soft-deleted files are billed to you by
  Google, but not counted toward the limit.
* **Usage.** The hourly count, and the downloads and requests read from the usage logs, are the metrics
  `shared_storage_bytes`, `shared_storage_download_bytes` and `shared_storage_requests` of [usage
  metering](/docs/self-hosting/payment-provider/), on the Usage pages and in cost estimates. Without
  `procy_usage_logs_bucket`, only the bytes stored are counted.
* **Deletion.** An organization's folder is deleted 30 days after the organization is deleted, turns Procy storage
  off, moves shared storage away from it, or an operator turns Procy storage off for it; choosing it again before then
  cancels it. An empty folder is scheduled too, since tokens handed out before may still write into it. A folder is
  never deleted while the organization uses Procy storage: your switch is on for it, and its shared storage is on in
  Procy storage. The hourly job follows that: it schedules the deletion of a folder that has files and that nobody
  uses, and cancels one of a folder in use. So an organization's change that leaves Procy storage succeeds even when
  the deletion can't be scheduled at that moment; the hourly job catches up. Each step is in the audit log.
* **Jobs.** Counting, reading the logs and deleting run on one node of a cluster at a time.
* **Outbound access.** The server makes tokens with `sts.googleapis.com` and `iamcredentials.googleapis.com`, signs in
  at `oauth2.googleapis.com` (or the metadata server on Google Cloud, where the VM needs the access scope
  `cloud-platform`; IAM still limits it) and lists, restores and deletes at `storage.googleapis.com`, on TCP 443.
  People's computers and devices reach `storage.googleapis.com` themselves.
* **Costs.** Google bills you for what is stored (soft-deleted files too, for 7 days), the requests, and the data
  downloaded to the internet. See [Google's pricing](https://cloud.google.com/storage/pricing).
* **Privacy.** You can read the files in Procy storage, and Procy doesn't encrypt them. Tell your organizations, as
  procy.sh does in its [privacy policy](https://procy.sh/privacy).

### Locations without a key

Organizations can give a storage location access with **Procy's Google account** instead of a key of their own (see
[backups](/docs/devices/backups/#access-without-a-key)). That account is a service account of yours, the operator.
Server 0.50.0 and later; without `customer_account`, the choice isn't offered, and existing such locations get no
tokens.

```toml
[cloud_storage]
  ## The service account of storage locations without a key. Default: '' (not offered)
  #customer_account = 'procy-customers@example-project.iam.gserviceaccount.com'
```

Set it up once:

```shell
# The account that organizations give access to their buckets
gcloud iam service-accounts create procy-customers --project=example-project \
  --display-name="Procy for customers"

# The server's account (of procy_credentials, here the nodes' service account) makes its tokens
gcloud iam service-accounts add-iam-policy-binding procy-customers@example-project.iam.gserviceaccount.com \
  --project=example-project --role=roles/iam.serviceAccountTokenCreator \
  --member=serviceAccount:procy-node@example-project.iam.gserviceaccount.com
gcloud services enable iamcredentials.googleapis.com --project=example-project
```

* **Give the account no roles of its own.** Organizations give it roles on their own buckets: Storage Object Admin, and
  Storage Legacy Bucket Reader to read the bucket's labels. Never give it access to a bucket of yours. The server
  refuses `procy_bucket`, `procy_usage_logs_bucket` and the bucket of desktop recordings anyway.
* **The label.** Before it adds such a location, and before every new token, the server reads the bucket's label
  `procy-organization` with the account. It uses the bucket only when the label is the organization's id. So an
  organization can't name another one's bucket, even though the account is the same for all.
* **Tokens.** The server makes the account's tokens with `procy_credentials` (or the application default credentials),
  and limits them to the location's bucket and folder, as with a key. Devices see such a location as one with a key:
  clients need nothing new for it.
* **Outbound access.** `iamcredentials.googleapis.com`, `sts.googleapis.com` and `storage.googleapis.com`, on TCP 443.
* **A cluster.** Set the same `customer_account` on every node.

[Backups](/docs/devices/backups/) also email the organization's administrators when backups stop arriving. The emails
go through [`[smtp]`](/docs/self-hosting/2fa-messaging/#smtp).
