# Local doors: protocol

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

A door channel carries a door ID, never an address, in both directions. The exit client never reads a
`procy-door-exit` channel's data as an address; the entry never takes a target from the server: a `Definition`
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
  `DoorsVersion >= 1`; otherwise the reply is `false` with an error text, and nothing listens. A client without
  `[doors] enabled` answers `put_doors` as any unknown request (`false`, "unknown request"), as before.
- A client without `[doors] enabled` rejects a `procy-door-exit` channel with `UnknownChannelType`, as does one whose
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
[doors]
  enabled = false
  [[doors.entry]]
    listen  = '192.0.2.20:11112'
    target  = '127.0.0.1:11112'
    exit_key = 'SHA256:…'
    sources = ['192.0.2.31', '192.0.2.0/28']   # optional; the lines Procy shows have the door's
  [[doors.exit]]
    target = '127.0.0.1:11112'
    entry_keys = ['SHA256:…']
```

A mistake in `[doors]` never stops the client, since it may be the only way to reach the device: it runs without doors,
logs the mistake and reports only `error` in `DoorsConfig`; the door's status is `entry_not_configured` or
`exit_not_configured` with it. Two `[[doors.exit]]` entries may have one target: the keys of both may use it. The lines
generated for a device whose counterpart's key isn't known are all comments.

`clientconfig.Config.Doors` (`DoorsConfig`, `DoorEntry`, `DoorExit`) is part of the configuration the client already
reports; only fingerprints are in it. It is omitted when zero. `ConnectionRequest.DoorsVersion` is `doors.Version`
(1) when `[doors] enabled = true`, the config is valid, `ConnectVersion >= 1` and the device key is readable; else 0,
and omitted. `models.Capabilities.DoorsVersion` is 1 when the server's `[doors] enabled = true`, omitted otherwise.
The server keeps the client's value as `clientdata.Client.DoorsVersion` (`doors_version`, omitted when 0, no
migration). `tunnel_allowed` doesn't apply to doors: an exit entry is the permission. `[connections]
accept_from_server = false` (step 2) leaves doors working: they aren't connections the server makes. The client
hands a `procy-door-exit` channel to its doors before it checks that setting, and an organization's public ports
mode doesn't apply to doors either: they use no port on the server.

## 4. Server (server/doors)

`Door` (tenant, ID, name, entry client and listen address, sources, exit client and target, enabled, who and when),
`Store` (the API's, tenant from the context), `DeviceStore` (what a device process reads), `ExitOpener` (local in
3a, through `/peer/v1/door` in 3b; `ErrExitOffline`, `ErrExitOld`, `ErrRefused`), `Service` (`HandleEntryChannel`,
`HandleDenials`, `Sync`, `Changed`, `ClientGone`, `Status`). For each entry channel the server parses `EntryOpen`,
loads the door (enabled, the client's organization, **this** client as its entry), takes it from the door's rate (a
source that isn't allowed too: beyond the rate it is a `limit`), checks the source and the other limits, opens the
exit's channel **before** accepting the entry's, relays raw bytes, waits for `procy-door-result` up to the setup
timeout, records and meters. `[doors]` in `rportd.conf`: `enabled` (off), `max_connections` 100 per door,
`new_per_second` 20, `burst` 100, `max_per_client` 50, `setup_timeout` 30 s. API `/api/v1/doors` (only with
`[doors] enabled`; otherwise 404); audit `client.door`. The API answers without waiting for the entry client:
`Changed` runs in the background (one at a time per door, the later changes once after the running one). The
generated `[[doors.entry]]` lines carry the door's `sources`, so the entry's own config caps what the server can
allow. `ClientGone` (at a client's disconnect) forgets the client's synced doors and last reply; a client's sync lock
lives only while it is held.

## 5. Activity, metering, peer

A door connection is recorded once by the entry's node: `tunnelactivity.ProtocolDoor` (`door`), client the entry,
tunnel ID the door ID, local port 0, remote `<target> via <exit name>`, the LAN machine as source, encryption
`device`, username "", status allowed, failed (code in the reason) or denied (from `door_denials`, with the count).
Bytes are metered once, for the entry client, as tunnel bytes. In a cluster (3b): `POST /peer/v1/door` (callers with
the device or api role; the exit's node reads the door again and trusts only the door ID, tenant and source; 404
from an old node is `ErrExitOld`, "node updating") and `POST /peer/v1/doors/changed` (api role; 404 ignored, the
5-minute sync catches up).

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
