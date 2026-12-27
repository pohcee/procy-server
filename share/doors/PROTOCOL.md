# Tunnels between devices: protocol

The website and the docs say *tunnel between devices*. Here, in the code, the config files, the API and the database it
is a *door*; installed software uses that name, so it stays.

Connections step 3 (`docs/superpowers/plans/2026-12-20-connections-step3-local-doors.md` in the umbrella; design
`docs/superpowers/specs/2026-12-17-local-doors-design.md`). This file is the authority for what follows, as
`share/session/PROTOCOL.md` is for step 1.

A machine on a LAN connects to an address on a local Procy client, the *entry*. The connection reaches exactly one
`host:port` behind a second Procy client, the *exit*. The two clients encrypt to each other; the server checks who
may use the door, relays the bytes, counts them and records each connection, and doesn't see the contents.

## The rule above all others: old clients keep working

Installed clients (openrport 0.9.x, procy 0.26–0.30, step 1's release; some can't be updated) never get anything of
doors:

- The server sends `put_doors`, opens a `procy-door-exit` channel, or lists a client as ready for doors only when
  that client said at connect `DoorsVersion >= 1`, `ConnectVersion >= 1` and gave a `DeviceKey`. A client before
  step 1 reads any channel's data as an address, because it doesn't look at the channel type.
- A new client sends its door channel and requests only to a server whose `put_capabilities` says
  `DoorsVersion >= 1`. Against an older server it doesn't listen, logs why once, and works as before.
- Every new field is additive and omitted when empty: a client without doors encodes its connection request byte for
  byte as step 1's (`share/protocol_test.go`, `TestConnectionRequestNoDoors`), and a server without doors sends the
  capabilities of before (`share/models`, `TestCapabilitiesOldClient`).

## 1. The session and the keys (share/session, unchanged)

Doors use step 1's module as it is, with ALPN `procy-door/1` (`session.ALPNDoor`) and each device's one key,
`<data_dir>/device.key` (`session.LoadOrCreateKey`; its fingerprint is printed by `rport --print-device-key`). The
entry runs `session.Dial` with its key, `PeerKey` the `exit_key` of its own config, and `Hello{Target}` the target of
its own config. The exit runs `session.Accept` with its key; `Check` finds an exit entry whose normalized target is
the hello's and whose `entry_keys` hold the proven fingerprint, else refuses with `not_configured`
(`doors.CodeNotConfigured`, a plain string in `Answer.Code`, which `share/session` passes through without checking);
`Dial` dials only that entry's own target. Nothing is dialed before TLS 1.3 is up and the entry's key is proven, and
no application data leaves the entry before the exit's answer `ok`. There is no plain fallback, ever.

The exit never learns the door ID inside TLS: its config has no IDs; doors are paired by target and key. ALPNs stay
apart: a `procy-door-exit` channel accepts only `procy-door/1`, a `procy-connect` channel only `procy-person/1`.

## 2. Channels and requests (share/doors, wire.go)

| Name | Kind | Direction | Data |
|---|---|---|---|
| `procy-door` | SSH channel | entry client → server | `EntryOpen` JSON: `v`, `door_id`, `source_ip`, `source_port` |
| `procy-door-result` | channel request on `procy-door`, once, no reply | entry → server | `session.Result` |
| `procy-door-exit` | SSH channel | server → exit client | `ExitOpen` JSON: `v`, `door_id`, `entry_name`, `connection_id` (for the exit's log) |
| `put_doors` | global request, want reply | server → entry client | `Put` (the full list of `Definition`s); reply `PutReply` (a `Status` per door) |
| `door_denials` | global request, no reply | entry → server | `Denials`: per door, source and minute; at most 500 items, the rest counted in a last item with `source_ip` "" |

The rest of this section, and sections 3 and 7, describe a client that uses only the doors of its own file; section 8
says what differs for one that takes them from the server.

An entry's door channel carries a door ID, never an address. The exit client uses nothing of a
`procy-door-exit` channel's data but for its log; the entry never takes a target from the server: a `Definition`
whose listen or target isn't in the entry's config, after normalization, isn't used, and its status
(`not_configured`) says which setting differs. States: `listening`, `not_configured`, `address_in_use`, `no_key`,
`error`.

Addresses (task A1): one host and one port, IPv6 in brackets; IPs in `netip` form (`::ffff:a.b.c.d` is
`a.b.c.d`), names in lower case; no port 0, no CIDR, no empty host, no zone. Sources are addresses or CIDRs, at least
one; names, and ranges wider than `/8` (IPv4, also IPv4-mapped IPv6) or `/32` (IPv6), as the public ports' IP list,
are refused (`0.0.0.0/1` with `128.0.0.0/1` would allow everything); the client checks the server's list with the
same rule; matching unmaps first.

What the client does (stream A, `client/doors`):

- `put_doors` is answered only on the current connection, and only after that connection's `put_capabilities` said
  `DoorsVersion >= 1`; otherwise the reply is `false` with an error text, and nothing listens. A client whose
  doors are off (section 3) answers `put_doors` as any unknown request (`false`, "unknown request"), as before.
- A client whose doors are off rejects a `procy-door-exit` channel with `UnknownChannelType`, as does one whose
  `device.key` can't be used; data that isn't an `ExitOpen` of version 1 (for example an address) is rejected with
  `ConnectionFailed`. The exit sends no `procy-door-result`.
- Two definitions of one `Put` with the same listen address: the first is used, the second gets `error`. A `Put` that
  changes only a door's sources (or name) keeps its listener and ends the connections no longer allowed; a changed
  door ID on the same address ends all of them.
- `procy-door-result` codes: the exit's refusal code (`wrong_key` when the exit isn't the pinned key, `unreachable`,
  `bad_hello`, `not_configured`), or `setup_failed` (`doors.CodeSetupFailed`) when TLS or the channel failed
  otherwise. When the setup runs out of time (30 s) the entry closes the channel and sends no result.
- `door_denials` is sent every 60 s and when the connection ends (if it still can), only to a server with doors. The
  last item of a capped message has `door_id` and `source_ip` "" and the sum of the dropped attempts. Between two
  sends at most 1024 (door, source, minute) are counted one by one; attempts beyond them go into that last item.

## 3. Client config, connection request, capabilities

```toml
[[doors.entry]]
  listen  = '192.0.2.20:11112'
  target  = '127.0.0.1:11112'
  exit_key = 'SHA256:…'
  sources = ['192.0.2.31', '192.0.2.0/28']   # optional; the lines Procy shows have the door's
[[doors.exit]]
  target = '127.0.0.1:11112'
  entry_keys = ['SHA256:…']
```

From 0.34.0, doors are on when the file has at least one such entry, unless it says otherwise with `enabled` under
`[doors]`. 0.33.0 needs `[doors]` with `enabled = true`. The client resolves this when it loads the file, so
`DoorsConfig.Enabled` in the connection request is what applies. Without any entry the request is the one of before.

A mistake in `[doors]` never stops the client, since it may be the only way to reach the device: it runs without doors,
logs the mistake and reports only `error` in `DoorsConfig`; the door's status is `entry_not_configured` or
`exit_not_configured` with it. Two `[[doors.exit]]` entries may have one target: the keys of both may use it. The lines
generated for a device whose counterpart's key isn't known are all comments.

`clientconfig.Config.Doors` (`DoorsConfig`, `DoorEntry`, `DoorExit`) is part of the configuration the client already
reports; only fingerprints are in it. It is omitted when zero. `ConnectionRequest.DoorsVersion` is `doors.Version`
(1) when the client's doors are on, the config is valid, `ConnectVersion >= 1` and the device key is readable; else 0,
and omitted. `models.Capabilities.DoorsVersion` is 1 when the server has doors on (the
default from 0.34.0), omitted otherwise.
The server keeps the client's value as `clientdata.Client.DoorsVersion` (`doors_version`, omitted when 0, no
migration). `tunnel_allowed` doesn't apply to doors: an exit entry is the permission. `[connections]
accept_from_server = false` (step 2) leaves doors working: they aren't connections the server makes. The client
hands a `procy-door-exit` channel to its doors before it checks that setting, and an organization's public ports
mode doesn't apply to doors either: they use no port on the server.

## 4. Server (server/doors)

`Door` (tenant, ID, name, entry client and listen address, sources, exit client and target, enabled, who and when),
`Store` (the API's, tenant from the context), `DeviceStore` (what a device process reads), `ExitOpener` (the exit
on this node, or through another node, section 6; `ErrExitOffline`, `ErrExitOld`, `ErrExitNotReady`, `ErrRefused`), `Service`
(`HandleEntryChannel`, `HandleDenials`, `Sync`, `Changed`, `Recheck`, `ClientGone`, `Statuses`, and for other nodes
`OpenForPeer`, `ChangedHere`, `StatesHere`). For each entry channel the server parses `EntryOpen`,
loads the door (enabled, the client's organization, **this** client as its entry), takes it from the door's rate (a
source that isn't allowed too: beyond the rate it is a `limit`), checks the source and the other limits, opens the
exit's channel **before** accepting the entry's, relays raw bytes, waits for `procy-door-result` up to the setup
timeout, records and meters. `[doors]` in `rportd.conf`: `enabled` (on; off before 0.34.0), `max_connections` 100 per
door, `new_per_second` 20, `burst` 100, `max_per_client` 50, `setup_timeout` 30 s. API `/api/v1/doors` (404 when
doors are off); audit `client.door`. The API answers without waiting for the entry client:
`Changed` runs in the background (one at a time per door, the later changes once after the running one). The
generated `[[doors.entry]]` lines carry the door's `sources`, so the entry's own config caps what the server can
allow. `ClientGone` (at a client's disconnect) forgets the client's synced doors and last reply; a client's sync lock
lives only while it is held.

## 5. Activity and metering

A door connection is recorded once by the entry's node: `tunnelactivity.ProtocolDoor` (`door`), client the entry,
tunnel ID the door ID, local port 0, remote `<target> via <exit name>`, the LAN machine as source, encryption
`device`, username "", status allowed, failed (code in the reason; below) or denied (from `door_denials`, with the count).
Bytes are metered once, for the entry client, as tunnel bytes. The exit's node records and meters nothing.

When the exit can't be opened, the reason is `exit_offline`, `exit_refused`, `exit_needs_update` or `exit_not_ready`.
`exit_needs_update`: the exit client is older than the first release with doors, or its node is. `exit_not_ready`: the
client is new enough but didn't say at connect that it takes doors, because its `rport.conf` has no doors or
turns them off, or its `device.key` can't be read. A build from source has no usable version: it counts as new enough when it has
`ConnectVersion >= 1` or reports `[doors] enabled = true`.

## 6. Between the nodes of a cluster (server/peer/doors.go)

The peer listener's mutual TLS and roles (`server/peer`). A process with `[doors]` off has none of these paths and
makes none of these calls. A node from before them answers 404 to an api process and 403 to a device process (it
checks the role before the path); both mean the same: it can't do this yet.

| Path | Callers | Request | Answer |
|---|---|---|---|
| `POST /peer/v1/door` | device, api | header `Procy-Door`: JSON `tenant`, `door_id`, `entry_client_id`, `connection_id`, `source_ip` | 200 and the stream, or an error with its kind |
| `POST /peer/v1/doors/changed` | api | JSON `tenant`, `door_id` | 204 at once; the work is done after it |
| `POST /peer/v1/doors/state` | api | JSON `tenant`, `door_ids` (1 to 500) | `states`: door ID to the entry's last state, only for doors whose entry is connected to this node |

Every other path takes api processes only. A path added later does too, unless it is registered with more roles.

**Opening the exit.** The entry's node opens the exit's channel itself if the exit is connected to it. Otherwise it
looks up the exit's node and calls `/peer/v1/door` there. The exit's node trusts the names in the request and nothing
else: it reads the door from its own store and refuses (`exit_refused`) when the door is gone or off, belongs to
another organization, has another entry client, or doesn't allow the source. Then it opens `procy-door-exit` on the
exit client that the stored door names, under the same condition as anywhere: only if that client said that it takes
doors. Errors:

| Kind | Meaning | The entry's node |
|---|---|---|
| `exit_offline` | the exit isn't connected to that node | `ErrExitOffline`; also when no live node has it or the node can't be reached |
| `exit_old` | the exit's client is from before doors | `ErrExitOld` |
| `exit_not_ready` | the exit's client is new enough, but takes no doors now | `ErrExitNotReady` |
| `exit_refused` | the check above, or the exit client refused | `ErrRefused` |
| (404 or 403 without a kind) | the node is from before these calls | `ErrExitOld`, "node updating" in the log |

There is no other way to the exit: when the call fails, the connection fails.

Both nodes read the door once more after they registered the connection and before anything is sent to the exit: a
change before the registration is seen by that read, and one after it ends the registered connection.

**The stream.** The request's body is entry to exit, the answer's body exit to entry; both carry the two clients' TLS
records as they are. The end of the request's body is passed to the exit's channel as a half-close. The answer's body
can't end alone: its end ends the stream. Applications' half-closes work in both directions anyway, because the
clients carry them inside their TLS (`close_notify`) and end the channel only when both directions are done. When
the caller goes away, the exit's node closes the exit's channel.

**A change.** The API process tells every live node that holds devices, in parallel and for at most 3 s, not only the
entry's: the exit's node and the node of a connection that is still open act too. Each node drops what it has cached
of the door, sends the entry its new list if the entry is connected to it, and ends the connections that the door no
longer allows. A node that doesn't answer, or answers 404, isn't an error: every minute each node does the same for
its own devices and its open connections.

**The status.** The API asks each node once for all doors of a request whose entries are there (one more question per
further 500), for at most 2 s in all. Without an answer the status is `error` with "the server couldn't ask the node of
the entry device"; nothing is guessed.

**Moving a device** to another organization is refused (409, `device_has_doors`) while a door names it as entry or
exit, also as a further one (section 7). Deleting a device deletes the doors whose first entry or exit it is, and takes
it out of the others.

## 7. Failover: several entries and exits (version 2)

A door may have up to 8 entry devices and up to 8 exit devices, in order. Their first are the door's
`entry_client_id` and `exit_client_id` as before; the others are stored apart (`door_members`, SQLite `clients.db`
migration 014, Postgres 2280), so that a process from before reads a working door with its first entry and exit. A
device is never an entry and an exit of the same door. Deleting a device that is the first entry (exit) of a door with
others of that role moves the next one up (a trigger on `clients`, in the same migrations); the last entry or exit of a
door still takes the door with it.

**What it promises.** New connections keep working while at least one entry and one exit work. Connections that are
open through a device that fails end; the application connects again, and its new connection takes a device that
works. Bytes are never sent twice: an entry reads nothing from the LAN connection until an exit has accepted it
(`procy-door-result` ok), so a connection that moves to another exit has sent nothing yet.

**Keys.** Each device's own config still names every key it accepts; the server can narrow but never add one. An entry
for several exits lists them all:

```toml
[[doors.entry]]
  listen   = '192.0.2.20:5432'
  target   = '127.0.0.1:5432'
  exit_key = 'SHA256:…'             # the first exit: a client before version 2 uses only this one
  exit_keys = ['SHA256:…']          # the others, at most 8 keys in all
  shared_address = true             # optional: the address moves between entries (keepalived, a cluster)
```

Each exit lists the keys of all the door's entries in `entry_keys`.

**Versions.** `ConnectionRequest.DoorsVersion` and `Capabilities.DoorsVersion` are 2 (`doors.VersionFailover`) for a
client and a server that do failover. A server of version 2 sends a `Definition` the list `exits` (`id`, `name`, `key`:
the exit's device-key fingerprint as it reported it) whenever it knows the key of at least one exit, also when the door
has one, and `max_connections`. An entry of version 2 tries only the exits that are both in the server's list and in its
own config (by key), in the server's order, and opens `procy-door` with `v` 2, `exit_id` and `conn_id`. It never falls
back to a key of its config that the list doesn't name (it may be that of an exit that was removed): without `exits`
the door is `not_configured` on it until the server knows an exit's key. Only with a server of version 1 does an entry
use the first key of its config, as before. The server
accepts `v` 1 (the first exit) and 2; an `exit_id` that isn't an exit of the door is rejected (`exit_unknown`,
`Prohibited`) before anything is sent to any exit. `ExitOpen` stays version 1: an exit doesn't know or care that it is
one of several. A version-1 entry of a door with several exits uses its first exit only; its status says so.

**When the entry moves on** (client/doors): the server's rejections `exit_offline`, `exit_needs_update`,
`exit_not_ready`, `exit_refused` and `exit_unknown`, and the exit's `unreachable`, `not_configured`, `wrong_key`,
`bad_hello`, `setup_failed`, or no answer within 12 s for one exit (when there is another), all move to the next exit.
`bad_request`, `not_allowed`, `limit` and `transfer_limit` are about the door and are never retried. An exit that
failed is tried last for 5 s, doubling to 60 s, and is reset by a success; one that has left an attempt unanswered for
3 s is tried last by new connections until it answers. Attempts that were under way when an exit's failure was noted
count with it, once. When all failed and one of the failures may pass (`exit_offline`, `setup_failed`, no answer), the
entry tries again after 0.5 s, doubling to 4 s, within the setup time (30 s), but only while the outage is young: an
exit that has failed for longer than `reconnect_grace` (from its first failure in a row) gets one try per connection,
and the connection is then closed at once, as before failover; with `reconnect_grace = 0` that is so from the start.

**The attempts of one LAN connection** carry the same `conn_id` (random, at most 64 characters). The server counts
only the first against the door's rate (`new_per_second`) and records the connection once: one that works is recorded
as it goes on; a failure is written when no other attempt follows within 6 s (the entry's longest pause between
rounds, 4 s, and a margin) when one of the connection's failures was one the entry waits out (`exit_offline`,
`setup_failed`, `no_result`), else within 2 s (the entry tries its other exits at once, or gives up), and at most the
setup time and 5 s after the last attempt started. An attempt is a retry only when the conn_id's last attempt
failed and none of its attempts is under way, and only after the door's source and transfer checks; any other attempt
with the same conn_id (in parallel, or after one that worked) counts as a connection of its own. At most 12 rounds over
the door's exits count as one connection (the entry makes about 10 in its setup time); later attempts are new
connections. The server keeps the retries of at most 256 LAN connections per entry device; beyond that, attempts are
ordinary connections. The 256 are shared by the entry device's doors: one busy door can take them all, and the
retries of its other doors then count as new connections against their rates. A failure waits in the server's memory
for those 2 to 6 s before it is written: if the server stops meanwhile, it is not recorded.

**An exit's first or new key** (a device that connects for the first time, or was reinstalled) reaches the entries
within seconds: a node keeps a key it read from the database for 5 min (`SyncEvery`), so four things read it again.
The node the exit connects to, when it can list the doors (not a device process), tells every node about each door of
the exit when the key isn't the one it saw there last (four doors at a time at most, as after a restart every key is new to it);
each reads the door's exits again and syncs its entries. A node
that sends an entry a door without any exit's key reads the keys again after 10 s, doubling up to 5 min, while that
lasts. An attempt that fails with `wrong_key` makes the entry's node read that exit's key again and sync the entry, at
most every 10 s. An entry that answers a door with exits `not_configured` (its config may name only the exit's new key,
and then it never attempts) makes its node read the exits' keys again, at the same waits as a door without keys: on a
device process, an entry whose door has been so for long gets a reinstalled exit's key only after the wait it reached,
up to 5 min. Pinning is unchanged: the entry uses only keys that its own config names. An exit found offline is
answered as `exit_offline` for 1 s without looking again (in a cluster each look is a query). The server bounds the opening of an exit's channel to 10 s
(`doors.ExitOpenTimeout`), also through another node.

**Waiting connections are bounded.** An entry lets at most `max_connections` (the server's, else 100) LAN connections
of a door wait for an exit, in setup or held while it reconnects; another one is closed at once and counted in
`door_denials` with `reason` `busy` (sent only to a server of version 2, which records it as such).

**A connection that died without anyone noticing.** The client pings the server every 5 s. Any bytes that arrive from
the server count as a sign of life, not only the answer, which a busy, slow link delays behind other data. A device that
is the entry of a door with several exits, or of one with `shared_address`, ends its connection when nothing at all
arrived for 15 s after a ping, and connects again (to any node); any other device keeps the client's own keepalive
timing (`keep_alive`, `keep_alive_timeout`), as before failover. For the
reconnect, an entry keeps its listeners for `[doors] reconnect_grace` (30 s; 0 turns it off): it accepts new LAN
connections and holds them until the server sends its doors again, then serves them. A connection that the grace
runs out on is closed without a byte having been read.

**Local health** (for keepalived and other local tools): the client writes `<data_dir>/doors-health.json` every
2 s while it runs (and removes it when it stops), and `rport --doors-health` exits 0 when the file is fresh (at most
10 s old, either way, so that a clock set back doesn't make an old file look new), the client is connected to the
server and something arrived from it within 15 s, and every entry with `shared_address` listens or waits for its address
(or, without any, every entry listens); 1 otherwise, with the reason on stderr. For 10 s after its connection to the
server closed (not when the client closed it because nothing arrived), held entries pass too: when the server restarts
every entry loses it at once, and the address shouldn't move to whichever is back first. The check reads only a regular
file, not a link, of at most 64 KiB. It reads `data_dir` from the config that `-c` names. `shared_address = true` lets an entry listen on an address that
isn't on the machine yet (Linux: `IP_FREEBIND`; elsewhere it tries to bind every 2 s).

**Peers.** `PeerOpen` has `exit_client_id` (omitted for the first exit). A node from before ignores it and opens the
door's first exit; the entry's pinned key then refuses it (`wrong_key`) and the entry tries the next. The state answer
(`/peer/v1/doors/state`) has `entries`: the last reply and open connections of each entry client connected to that
node, next to `reply` and `open` as before; the API asks the node of every entry and merges the answers.

**Status.** The API's door has `entry_client_ids`, `exit_client_ids` and `devices`, one state per device (`client_id`,
`role`, `name`, `fingerprint`, `status`, `detail`, `config`, `open`). An entry's status is one of the entry statuses
(listening when it works); an exit's is `ready` or one of the exit statuses. The door is `listening` when every device
works, `degraded` when at least one entry and one exit work and another device doesn't (the detail names each), and
otherwise the first problem in the usual order. A PUT without `entry_client_ids` (`exit_client_ids`) whose
`entry_client_id` (`exit_client_id`) is unchanged keeps the others, so that an older client of the API doesn't drop
them.

**Postgres.** Device processes read the members through `device_door_members(text, text[])` and
`device_member_entry_doors(text, text)` (2281), granted by `migrate.GrantDevice` with the other device functions
(`postgres.DoorMembersDeviceFunctions`). They are optional: a device process without the grant serves every door with
its first entry and exit, and logs once that it lacks them. Rollout and rollback are those of
docs/content/self-hosting/postgres.md: `rportd migrate --grant-device-to ROLE` (2280, 2281 and the grant), then update
every node, the bootstrap node first; give a door a second entry or exit only when all nodes run the new release. A
device process of the release before that starts while the grant is given refuses to start (an unknown SECURITY
DEFINER function), so don't restart old nodes between the migration and their update. Rollback: revoke the two
functions, then run the older release; the table stays and is ignored, and the doors keep their first entry and
exit.

## 8. Doors set from the server (version 3)

Decided 2026-12-27: a tunnel is set in one place, Procy, and not also in a file on each device. This replaces the rule
that every door needs a config edit at both sites. That rule stays for clients that don't take doors from the server.

`DoorsVersion` 3 (`doors.VersionManaged`), in the connection request and in the capabilities, says that the side knows
this. Whether the device allows it is `[doors] from_server` in its file, reported as `from_server` in `DoorsConfig`
(omitted when off). When the file doesn't set it, it is on if the
server may run commands freely (`[remote-commands] enabled`, with scripts on or with the default `allow`, `deny` and
`order`) and may connect through the device (`[connections] accept_from_server`): it can then already do what a door does. `[doors] enabled = false` turns this off too. A client without lines whose `from_server`
is on also reports `DoorsVersion` 3 and takes `put_doors`; its `enabled` stays false.

**The entry** uses each `Definition` as it is: it listens on `listen` (an IP), asks for `target`, allows `sources`, and pins
the keys of `exits`. A `[[doors.entry]]` of its file for the same address no longer decides the target or the keys; its
`sources` still narrow the server's, and its `shared_address` still counts. `Definition.shared` (the door has several
entries) has the effect of `shared_address`. A changed target ends the connections to the old one. Without a key of any
exit the state is `error`, and the server sends the door again when it knows one (section 7).

**The exit** gets `target` and `entry_key` in `ExitOpen` (still `v` 1), which the server sends only to a client of version 3.
It takes the connection when the proven key is `entry_key` and the entry asks for `target`, and dials it only if
`tunnel_allowed` allows it (the addresses that were checked are the ones dialed): through a door, the server
reaches nothing that it couldn't reach through a tunnel to the device. A `[[doors.exit]]` with the target and the key
is still a permission of its own, without `tunnel_allowed`. Everything else is refused with `not_configured`.

**In a cluster**, `PeerOpen.entry_key` is the key that the entry reported to its node. The exit's node doesn't pass it on: it
gives the exit the key it has stored for the entry, and reads that again (at most once a second) when the other
node's differs, so that a reinstalled entry works at once.

**What this changes in trust.** The keys and targets come from the server, so whoever controls the Procy server can point
a door at another device or target, as they could open a tunnel or run a command. Procy servers still relay only
what the two devices encrypted. A site that wants its devices to decide sets `from_server = false` and keeps the lines.

**Old and new.** A client before version 3 ignores `shared`, isn't sent `target` and `entry_key`, and needs its lines. A version-3 client on an older server uses only its lines. The API says for each device
whether it takes the door from the server: `from_server` `on`, `off` or `needs_update`. While a cluster is being updated,
an exit connected to a node before version 3 refuses doors without lines (`not_configured`) though its status is fine;
that ends when the node is updated.

A client without any door has no health file and sends no pings for doors.

## Claim

Only this sentence, and wherever it is shown, the two plain hops (LAN to the entry, the exit to the target) with
it: "Procy servers relay this traffic encrypted and don't see its contents."

## Notes against the plan

Where the plan's interfaces didn't match the code, this file follows the code:

- `Config.Doors` is tagged `json:"doors,omitzero"`: `omitempty` doesn't omit a struct in `encoding/json`, and the
  plan asks that a client without doors sends the configuration of before.
- `ConnectionRequest.DoorsVersion` is tagged `json:",omitempty"` (the plan wrote no tag) so that a client without
  doors encodes step 1's bytes; the same for `Capabilities.DoorsVersion` as the plan wrote.
  `clientdata.Client.DoorsVersion` is `doors_version,omitempty`. Task 0 adds the field only; stream C (task C1)
  copies it at connect and stores it in `clientDetails`.
- `server/doors/model.go` also holds `StatusView` (task B2 builds `ComputeStatus` and doesn't redeclare it),
  `Limits` and `ServiceOptions` (what `NewService` takes), `Door`'s `created_at`/`updated_at`/`created_by`/
  `updated_by` tags, and the errors `ErrListenTaken`, `ErrTooMany`, `ErrExitOffline`, `ErrExitOld`, `ErrRefused`.
  `NewService` and `Door.Validate` return "not built yet"; `HandleEntryChannel` rejects the channel
  (`UnknownChannelType`) until task C2. Nothing calls them yet.
- `share/doors.MaxDenials` (500) is added for the cap of `Denials`.
- Stream A: a `listen` address must be an IP (a target may be a name; decision 4: the exit resolves it once and
  dials only those addresses). Config errors name the entry with a 0-based index (`doors.entry[0].listen: …`).
  `client/doors.Manager` has `PutOn(conn, put) (PutReply, error)` next to the plan's `Put(put)`, so that a `Put` of a
  connection that already ended changes nothing. `doors.CodeSetupFailed` is added.
- SQLite migrations: step 2 (public ports) takes `clients/008_public_ports` and `tunnel_activity/004_port_openers`,
  so doors take **`clients/009_doors`** and **`tunnel_activity/005_door`** (the plan expected 008 and 004).
  Postgres: 2100–2149 as planned (step 2 has 2050–2099).
- 3b: `ExitOpener.OpenExit` also takes the connection's source address, which the exit's node checks.
