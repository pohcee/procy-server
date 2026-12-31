# Procy connections: protocol

This file is the authority on how a person's `procy` program reaches a service on a device through the Procy
server (connections step 1: `procy forward`, `procy connect`). It replaces interfaces I-1, I-2, I-3 and I-5 of
the plan `docs/superpowers/plans/2026-12-19-connections-step1-forward.md` in pohcee/procy. A change to anything
here goes through the coordinator, who tells every stream.

The Go types are in this module (`github.com/pohcee/procy-server/share/session`, Apache-2.0, standard library
only), in `share/protocol.go` (`chshare.ConnectionRequest`) and in `server/clients/clienttunnel/session.go`
(`SessionRequest`, `Session`; aliased in `server/dispatch`).

## The rule above all others: old devices keep working

Some device clients can't be updated. A client before this protocol reads the data of **any** channel the server
opens as an address to connect to (it doesn't look at the channel type). So:

- The server opens a `procy-connect` channel, or sends any request of this protocol, only to a client that said at
  connect `ConnectVersion >= 1` (`session.Version`). Every other client gets today's `rport` channel with
  `host:port`, exactly as before.
- Everything a client sends is additive. A client that sends nothing new is decoded and stored exactly as before;
  an old server ignores the new fields, and a new client works with an old server (it never gets a `procy-connect`
  channel there).

## 1. What a device says at connect

`chshare.ConnectionRequest` (JSON with Go field names, as its other fields) gains:

| Field | Meaning |
|---|---|
| `ConnectVersion int` | `session.Version` (1) when the client handles `procy-connect` channels and has a readable device key; else 0. Every client before this protocol sends nothing, which is 0. |
| `DeviceKey string` | the fingerprint of the device key; `""` with `ConnectVersion` 0. |

A client whose `device.key` can't be read logs why and reports `ConnectVersion` 0. `put_capabilities` is unchanged.

The server copies both into the live client (`clientdata.Client`, JSON `connect_version`, `device_key`) on every
connect, so a device that reconnects with an older client loses them. They are stored with the client in its
details document (`server/clients/sqlite.go` `clientDetails`, used by SQLite and Postgres alike), omitted when zero,
so that a client that said nothing is stored byte for byte as before. No migration.

## 2. Keys

Two identities, always apart: the device's key (`<data_dir>/device.key`) and the person's key
(`<procy config dir>/person.key`) are different files and are never read in place of each other.

- Ed25519, PKCS#8 PEM, mode 0600 (on Windows: SYSTEM and Administrators for the device key, the user for the
  person key). `LoadOrCreateKey` creates a key only if the file doesn't exist; a damaged file is an error and is
  never replaced. On Unix an existing key file that group or others have any access to (mode `& 077`) is refused
  with an error naming the file and the fix (`chmod 600 <file>`); the file is never changed or replaced.
- Fingerprint: `SHA256:` followed by the unpadded standard base64 of the SHA-256 of the public key's SPKI DER
  (43 characters). `ParseFingerprint` accepts only this form and returns it unchanged.
- Certificate: self-signed, valid from 1970 to 9999. Dates are never checked (appliance clocks).

## 3. The channel between server and device

The server opens an SSH channel of type `procy-connect` (`session.ChannelType`) on the device's connection. Its
extra data is the JSON of `session.ChannelRequest`:

```json
{"v":1,"alpn":"procy-person/1","person":"jason","person_key":"SHA256:…","target":"127.0.0.1:22","connection_id":"…"}
```

`person` is for the device's log only. `person_key` is vouched for by the server (the person's sign-in).
`connection_id` is the key of the activity record.

The device, in this order:

1. parses the data; bad JSON, `v` other than 1 or `alpn` other than `procy-person/1`: reject the channel with
   `ConnectionFailed`. A `procy-connect` channel's data is never read as an address.
2. checks `tunnel_allowed` for `target`: reject with `Prohibited`, as for `rport` channels. With `tunnel_allowed`
   set, the host is resolved once here and every address must be allowed; the dial (step 3) goes only to these
   addresses, tried in order, never to the name again (no DNS rebinding past the check).
3. accepts the channel and runs `session.Accept` inside it (section 4): the peer's certificate must have the
   fingerprint `person_key`, and the hello's target must equal `target`.
4. sends the channel request `procy-connect-result` (`session.ResultRequest`) once, `want_reply` false, with the
   JSON of `session.Result`: `{"ok":true}` or `{"ok":false,"code":"wrong_key"}`. The code is the refusal's
   (section 4); a session that couldn't be set up otherwise (TLS failed: another TLS version or ALPN, no
   certificate, or the person went away before the hello) is `wrong_key`. It is sent before the device closes the
   channel. If the setup takes over 30 s, the device closes the channel without a result.
5. relays until both directions have ended.

A client with `ConnectVersion` 0 rejects `procy-connect` with `UnknownChannelType` (an updated client without a
key), or reads it as an address (a client before this protocol): this is why the server never sends it one.

## 4. The session inside the channel

TLS 1.3 between the person's program (client, `session.Dial`) and the device (server, `session.Accept`), over the
raw bytes of the channel as the server relays them.

- TLS 1.3 only; no session tickets or TLS resumption (resuming a stream, section 10, uses a new full handshake).
- Each side has exactly one ALPN protocol: `procy-person/1` (`session.ALPNPerson`) and checks the negotiated one.
  `procy-door/1` (`session.ALPNDoor`, step 3) is never accepted on a `procy-connect` channel.
- Certificates are checked by fingerprint only (`InsecureSkipVerify` with the pin checked in `VerifyConnection`):
  the person pins the `device_key` the server named, the device pins the `person_key` of the channel. The device
  requires a client certificate.
- First message each way, as a big-endian uint16 length and JSON, at most 4096 bytes (`session.MaxMessage`):
  - person → device: `session.Hello` `{"target":"host:port"}`, the target as the person gave it.
  - device → person: `session.Answer` `{"ok":true}` or `{"ok":false,"code":"…","message":"…"}`.
- The device dials nothing before TLS is up, the peer's fingerprint is the one named, ALPN is `procy-person/1`, the
  hello's target equals the channel's, and `tunnel_allowed` allows it. It dials with a 10 s timeout, then answers.
  It reads nothing after the hello before it has answered.
- `Dial` returns once the device has connected to the target (an answer with `ok` true); a refusal is a
  `*session.Refused` with the code.
- Codes: `not_allowed` (tunnel_allowed), `unreachable` (the target refused or timed out), `wrong_key` (the peer
  isn't the key that was named), `bad_hello` (the hello's target differs from the channel's, or can't be read).
- Then the bytes of the connection, both ways. `Relay` copies both ways and passes the end of one direction on with
  `CloseWrite`, so `scp` and `rsync` finish with every byte.
- `raw` has no deadlines (an SSH channel, a websocket): `Dial` and `Accept` close `raw` when `ctx` ends during the
  setup, and not afterwards. When they fail, `raw` is closed. `raw` must buffer writes as an SSH channel, a websocket
  or TCP does: both TLS 1.3 ends write at once, so an unbuffered `net.Pipe` deadlocks (tests use loopback TCP).
- The returned `Conn`'s `Close` closes `raw` first, so it never waits for a peer that doesn't read; `CloseWrite`
  sends TLS close_notify (the peer reads EOF) and leaves `raw` open for the other direction.

## 5. The API (used by `procy`)

### Preflight

`GET /api/v1/connect?client_id=ID&port=PORT[&host=HOST]`: permission `tunnels`. Its credentials are checked as those
of the websocket: what couldn't open a connection is refused here too (a read-only API token: 403 `forbidden`), so
that `procy` never says anything about a connection that can't open. It touches no device. Every answer has the
header `Procy-Connect: 1`.

```jsonc
// 200
{"data":{"version":1,"client_id":"…","client_name":"erp-gateway","user":"jason",
         "encrypted":true,          // what the device record says now: connect_version >= 1 and a device_key
         "device_key":"SHA256:…",   // "" when not encrypted
         "online":true,
         "direct":{"path":"relay","stun":["…"]}, // section 11
         "reason":"node_old"}}      // only when not encrypted: device_old | device_key_missing | node_old
// 4xx: the usual {"errors":[{"code":"…","title":"…"}]} with a code from the list below
```

`reason` says why a connection wouldn't be encrypted to the device. `node_old`: the node holding the device can't
open sessions (a rolling update): the API process asks it with a `/peer/v1/session` call without a request, which a
node with sessions refuses before it opens anything and an old node answers 404 (section 6). Otherwise
`device_key_missing` when the device said `ConnectVersion >= 1` without a key, else `device_old`. A server before
`reason` leaves it out; `procy` then takes `device_old`.

### The connection

`GET /api/v1/ws/connect?client_id=ID&host=HOST&port=PORT&key=SHA256:…&scheme=SCHEME[&end_to_end=1]`, a websocket.

- `host` defaults to `127.0.0.1`. `scheme` (`ssh`, `rdp`, `scp`, `rsync`, `sshfs`, `forward`) is for the activity
  only. `key` is the person key's fingerprint; without it the connection can't be encrypted to the device.
- Auth: `Authorization: Bearer …` or Basic (API tokens); read-only tokens are refused. Every HTTP answer of this
  route, errors of the auth middleware included, has `Procy-Connect: 1`. Before the upgrade, refusals are HTTP 401,
  403 or 429 with the usual error JSON.
- After the upgrade, text frames carry JSON control messages and binary frames carry bytes (at most 64 KiB each).

```jsonc
// server → procy, exactly once, first
{"type":"answer","v":1,"ok":true,
 "mode":"device",                       // "device": TLS to the device follows inside the binary frames; "server": plain bytes
 "client_id":"…","client_name":"erp-gateway","user":"jason",
 "device_key":"SHA256:…",               // mode device only
 "reason":"",                           // mode server: device_old | device_key_missing | no_person_key | node_old
 "half_close":true,                     // mode server only, optional: see "Half-close of a plain stream"
 "connection_id":"…"}
{"type":"answer","v":1,"ok":false,"code":"no_access","message":"There is no such device, or you don't have access to it."}

// either way, later
{"type":"eof"}                          // no more bytes from this side (mode server; in mode device TLS carries it)
// server → procy, then close 1000
{"type":"end","code":"signed_out","message":"…"}
```

#### Half-close of a plain stream

In mode `server` the server always passes the device's end on as `eof`. Procy's `eof` is negotiated:

- The answer has `"half_close":true`: the server passes procy's `eof` on to the device as the EOF of the `rport`
  channel (SSH `CloseWrite`), keeps relaying the device's bytes until the device's side ends, then sends `eof` and
  closes the websocket (close 1000). `procy` sends `eof` when its side ends writing, keeps reading until the
  server's `eof` (or `end`), and closes then.
- Without it (a server before half-close, 0.31.0-rc.2, or a stream that can't pass it on, such as a plain stream
  through a node too old for sessions): the server ignores procy's `eof`. `procy` doesn't send one: when its side
  ends writing, it closes the websocket, ending both directions as before.

What the device does with the EOF: every client, from openrport 0.9.14 and 0.26.0 to today's, ends an `rport`
channel in both directions at the end of either (`chshare.Pipe`), closing its connection to the target. So what the
device had read from the target before the EOF still reaches the person, and what the target would have answered
after it doesn't, as for a port tunnel. A protocol that half-closes and then waits for the whole answer (an echo,
`nc -N`) gets the same as through a port tunnel, not all of it; SSH, scp and rsync end inside SSH and aren't
affected. Mode `device` keeps the full half-close: TLS carries it, and the device passes it on to the target.

The server ends the stream and its activity record when the websocket closes, in every mode.

In mode `device`, `procy` runs `session.Dial` over the binary frames with `PeerKey` = the answer's `device_key`,
which must equal the preflight's when that had one.

The server pings every 30 s; `procy` answers, and pings every 30 s too. Either side ends after 75 s without a
frame. There is no idle limit. Every 30 s the server checks again: organization active, sign-in valid (and
extended as for terminals), `tunnels` permission, access to the device, no Plus tunnel rules, transfer allowed.
Losing any ends the connection with `end` within 30 s. Each check is given up after 10 s; a check that fails
(the server couldn't check: a store or resolver is away, not a refusal) leaves the connection open, but 3 failed in
a row (about 90 s) end it with `end` `server_error`.

### Codes

HTTP before the upgrade, `answer` or `end` after.

| Code | When | `procy` |
|---|---|---|
| `unauthorized` (401) | sign-in invalid | stop, "sign in again" |
| `forbidden` (403) | no `tunnels` permission, read-only token, organization suspended | stop |
| `transfer_limit` (403/429) | billing or transfer limit | stop |
| `no_access` | unknown device, other organization, no access | stop |
| `restricted_tunnels` | Plus tunnel rules on the person | stop, "use procy tunnel" |
| `device_offline`, `device_paused` | | stop |
| `device_old` | `end_to_end=1` and the device can't be encrypted to | stop |
| `node_updating` | `end_to_end=1` and the device's node is too old | stop, "try again in a few minutes" |
| `not_allowed` | `tunnel_allowed` refuses the target | stop |
| `unreachable` | the device can't reach the target (mode server; in mode device the TLS answer says it) | stop |
| `limit` | too many connections of the person or organization | stop |
| `bad_request` | host, port, key or scheme invalid | stop |
| `server_error` (500) | the server couldn't check or open the connection (a store or peer failed; not a refusal) | stop |
| `signed_out`, `access_lost`, `device_gone`, `server_stopping` | `end` only | the connection ends |

`end` codes: a recheck that finds the sign-in gone ends with `signed_out`; a device that went offline with
`device_gone`; `transfer_limit` and `device_paused` keep their code; any other lost check is `access_lost`; 3 checks
in a row that couldn't be made end with `server_error`.

**No downgrade after a refusal.** `procy` makes one attempt; a refused connection is never repeated over another
channel.

**Old server.** A 404 or 405 *without* `Procy-Connect` on the preflight means the server is too old: `procy` may
open a port tunnel instead, never with `--end-to-end`. Anything else without the header (a proxy's 403, a 502, a
captive portal) is a network error: `procy` says so and stops.

### Server settings

`[connect]` in `rportd.conf`: `disabled` (default `false`; `true` removes both routes, so the server looks old to
`procy`: 404 without `Procy-Connect`), `max_per_user` (100) and `max_per_organization` (1000) open connections
(`limit` beyond). Named `disabled` rather than the plan's `enabled`, as `[drives]` is.

## 6. Inside the server: sessions

`dispatch.Dispatcher.OpenSession(ctx, clientID, req SessionRequest) (*Session, error)`.

```go
type SessionRequest struct {        // clienttunnel; dispatch.SessionRequest is an alias
    StreamRequest                   // host, port, scheme, the person's address (JSON fields inline)
    Username     string `json:"username"`
    PersonKey    string `json:"person_key"`    // "" → plain only
    EndToEnd     bool   `json:"end_to_end"`    // refuse plain: ErrDeviceOld
    ConnectionID string `json:"connection_id"`
}
type Session struct {               // clienttunnel; dispatch.Session is an alias
    io.ReadWriteCloser `json:"-"`
    Encrypted bool   `json:"encrypted"`
    DeviceKey string `json:"device_key"`
    Reason    string `json:"reason"` // why not encrypted: clienttunnel.Reason*
    HalfClose bool   `json:"half_close,omitempty"` // a plain session whose CloseWrite reaches the device
}
var ErrDeviceOld // clienttunnel.ErrDeviceOld, dispatch.ErrDeviceOld
```

The node holding the device decides the mode from its live client: `procy-connect` if `ConnectVersion >= 1`, a
`DeviceKey` and a `PersonKey`; otherwise, unless `EndToEnd` (`ErrDeviceOld`, and no channel of any type is opened),
today's `rport` channel, with `Reason` `device_old`, `device_key_missing` or `no_person_key`. The device's
`procy-connect-result` sets the activity's status (`allowed`, or `failed` with the code). Sessions are metered,
limited and recorded as `OpenStream`'s streams, with `tunnelactivity.ProtocolConnect`, `Username` and `Encryption`.

Between nodes: a new peer path `/peer/v1/session`, built as `/peer/v1/stream`; the answer header `Procy-Session`
carries the `Session` JSON. An old node answers 404, which becomes `ErrStreamUnsupported`; the API process then
uses `OpenStream` (plain, reason `node_old`) unless `EndToEnd` (code `node_updating`).

`HalfClose`: a plain session's stream has `CloseWrite`, which sends the `rport` channel's EOF, and it keeps reading
until the device's side ends; its end without a byte is then an end, not `ErrTargetUnreachable`. Between nodes the
device's node says `half_close` in `Procy-Session` only for such a session; then the end of the request body is that
`CloseWrite` (else, as before and for `/peer/v1/stream`, it closes the stream), and the API process's stream gets a
`CloseWrite` that ends the request body. Its `Close` still ends the call (the node is given `streamCloseGrace` to take
what was written, then the call is cancelled). A node before it (0.31.0-rc.2) leaves `half_close` out: the API process
then offers no half-close to `procy`. An API process before it ignores the field and only ever closes.

The preflight asks the device's node whether it can open sessions (`peer.Dispatcher.SessionsSupported`): a POST to
`/peer/v1/session` without a request, which a node with sessions refuses (400, or 505 over HTTP/1.1) before opening
anything, and an old node answers 404.

The peer's wire errors gain kind `device_old` (`ErrDeviceOld` across nodes). The API-only
`NotConnectedDispatcher` returns its usual `ErrNotConnected`.

A device that closes its `procy-connect` channel without a `procy-connect-result` (setup past 30 s, a crash) is
recorded `failed` with code `no_result`. Only the first result counts. Plain sessions don't wait for the device's
first answer (`OpenStream`'s wait for RDP stays for streams).

## 7. Tunnel Activity

`tunnelactivity.Connection` gains `Username` (`username`: who opened it through a sign-in; `""` for a public port)
and `Encryption` (`encryption`: `"device"`, encrypted to the device; `"server"`, readable on the server; `""`, a
public port; constants `EncryptionDevice`, `EncryptionServer`). A person's connection has `Protocol`
`ProtocolConnect` (`"connect"`), `LocalPort` 0, `TunnelID` `""`, `Scheme` from the request and `Remote`
`host:port`. Browser terminals and drives also get `Username` and `Encryption` `"server"`: their
`clienttunnel.StreamRequest` carries `Person` (`person`, omitted when empty, so a node before it ignores it), which
the node holding the device records with `EncryptionServer`; their `Protocol` stays `proxy`. Both are stored
(SQLite `tunnel_activity/002_connect`, Postgres migration 2000, which also allows `protocol` `connect`), sent in the
ingest `Item` (`username`, `encryption`, omitted when empty; an item without them is stored as `""`), listed by
`GET /tunnel-activity` and the operator's list, and filtered by `filter[username]` (the operator's
`GET /operator/tunnel-activity` by `username=`; Postgres function `rport_operator_tunnel_connections` gains
`p_username` as its 7th argument, migration 2000).

## 8. Port use

Which public ports each organization still uses (task B6): one row per organization, port and protocol, with how
often a tunnel was opened on it and how many connections it let in, kept without a time limit. Operators only:
`GET /api/v1/operator/port-use[?org=&since=&limit=&offset=]`; a server that doesn't record it (no cluster) answers
404, which hides the UI's card. Stored in SQLite `tunnel_activity/003_port_use` and Postgres migration 2010, sent
through the outbox kind `port_use`. Recording never blocks or stops a tunnel.

## 9. Public ports and refusals

Connections step 2 (`docs/superpowers/plans/2026-12-20-connections-step2-public-ports.md` in the umbrella). Nothing
in this section sends a client anything new: what a device refuses travels only from the device.

### What a device says it refuses

A device's `[connections]` settings (`rport.conf`, below) are reported in the connection request as
`chshare.ConnectionRequest.Refuses`, a list of strings: `"server"` (`RefuseServer`, `accept_from_server = false`)
and/or `"people"` (`RefusePeople`, `accept_people = false`). The field is omitted when the list is empty, so a device
that refuses nothing sends the request of before, and every released client (0.26–0.30, openrport 0.9.x) sends
nothing; the server treats a missing field as accepting both, as before. Unknown values are kept and ignored. The
server keeps the list with the client (`clientdata.Client.Refuses`, stored as `refuses` in the client details,
omitted when empty, no migration) and asks `RefusesServer()` / `RefusesPeople()`. The client API shows it as
`"connections": {"accept_from_server": bool, "accept_people": bool, "reported": bool}`; `reported` is false, with
both true, for a client that sent nothing.

The device itself rejects a channel it refuses, with `ssh.Prohibited` and a message that starts with
`procy-refused:` (`chshare.RefusedPrefix`): `procy-refused: server` for an `rport` channel when it refuses the
server, `procy-refused: people` for a `procy-connect` channel (before TLS) when it refuses people. The server maps
that prefix to `clienttunnel.ErrDeviceRefuses` (also `dispatch.ErrDeviceRefuses`); an older server shows the message
as it is. The device's rejection is the guarantee; the server's early refusals below only give a clear answer.

### What the server does with it

From the live client, on the device's node (`ClientServiceProvider`): a device that refuses the server gets no
`rport` channel from the server — no browser terminal, desktop, files, drive or public port; a person's connection
to it only encrypted to the device (`mode device`), never `mode server`. A device that refuses people gets no
person's connection of any kind. A client that said nothing is never refused by the server.

| Path | Device refuses | Answer |
|---|---|---|
| Browser terminal, desktop, files (remote session protocol) | server | error `device_refuses` |
| Drive open (`procy mount`) | server | `ERR_CODE_DEVICE_REFUSES_SERVER` (409) |
| Port tunnel (API) | server | `ERR_CODE_DEVICE_REFUSES_SERVER` (409) |
| `/ws/connect` | people | `device_refuses` (in the answer; HTTP 403 on the preflight) |
| `/ws/connect` | server, and `mode device` impossible (no person key, node old, device without key) | `device_refuses` |
| `/ws/connect` | server, `mode device` possible | unchanged: encrypted to the device |

Across nodes the error travels as peer kind `device_refuses`; an older API node reads it as `other`. Messages, exact
(WAY is `procy ssh NAME`, or `procy rdp NAME` for a Windows device; never SSH for Windows):

- server: `NAME doesn't accept connections made by the Procy server, so the website can't open a terminal, desktop or files there. From your computer: WAY.`
- people: `NAME doesn't accept connections from people's procy (its [connections] accept_people setting).`
- port tunnel and drive: `NAME doesn't accept connections made by the Procy server (its [connections] accept_from_server setting).`

### The device's settings

```toml
[connections]
  ## Connections that the Procy server makes itself: terminal, desktop, files and web pages on the website, drives
  ## (procy mount), public ports, and older versions of procy. These can be read on the server.
  #accept_from_server = true
  ## People who use procy on their own computer. Their connections are encrypted to this device.
  #accept_people = true
```

`tunnel_allowed` applies to both, as before. Commands, scripts and file reception are not affected. With
`accept_from_server = false` the client's own `remotes` can't work: it logs
`remotes are ignored: [connections] accept_from_server = false`, sends none, still connects, and answers the
server's `check_tunnel_allowed` with not allowed.

### Public ports

An organization chooses `off`, `list` (every tunnel has an IP list, no entry wider than /8 for IPv4 or /32 for IPv6)
or `open` (as before; every existing organization). The effective mode is the lower of the stored one and
`rportd.conf` `[public_ports] max`; an organization without a stored row reads as `open`. The check
(`server/publicports`) runs in the process that holds the device, in `ClientServiceProvider.startTunnel`, before an
existing tunnel is returned and before anything listens; refusals are API errors with the codes
`ERR_CODE_PUBLIC_PORTS_OFF` (403), `…_LIST_REQUIRED` (400), `…_LIST_TOO_WIDE` (400) and `…_UNKNOWN` (503, the mode
couldn't be read). A device's connect never fails because of public ports: a refused own remote or kept tunnel is
skipped and logged. The client is sent nothing new.

The setting's API (stream B): `GET /organization/public-ports` (every member) answers
`{"data":{"mode","effective","max","choices","updated_at","updated_by"}}`; `GET /organization/public-ports/impact?mode=`
(administrators) answers `{"data":{"mode","tunnels","stored","devices","openers","etag"}}`; `PUT
/organization/public-ports` (administrators) takes `{"mode","confirm"}`. Lowering the effective mode with a non-empty
impact needs `confirm` equal to the impact's `etag`; otherwise 409
`{"errors":[{"code":"ERR_CODE_PUBLIC_PORTS_CONFIRM",…}],"meta":{"impact":{…}}}` (the impact at top-level
`meta.impact`). Lowering while nodes are updating is 409 `ERR_CODE_PUBLIC_PORTS_NODES_UPDATING`; a mode above
`max` is 400 `ERR_CODE_PUBLIC_PORTS_ABOVE_MAX`. The answer adds `closed` (the tunnels closed at once). The operator
organizations API (list and detail) has `public_ports: {"mode","effective"}`.

## 10. Resuming

A person's connection to a device survives a short break of the path (a server restart, a node update, the load
balancer's cut, a device's or the person's network dropping): the device holds the connection to the target, the
person's `procy` connects again through any node, both prove their keys again in a new TLS session, and each sends
what the other missed. The application sees a stall, never a gap, a repeat, or bytes out of order. Design:
`docs/superpowers/specs/2026-12-24-resumable-connections-design.md` in the umbrella; where it differs, this section
is the authority.

A stream is the connection between the person's `procy` process and the device's `rport` process. Each TLS session
that carries it is an *attachment*. A device process restart or a `procy` restart ends every stream it had (the bytes
in flight are in its memory).

### 10.1 Who says what

Resuming is used only when every part on the way is new; any older part means a connection exactly as in sections
3 and 4, byte for byte.

| Where | Field | Meaning; old readers |
|---|---|---|
| `chshare.ConnectionRequest` | `ResumeVersion int`, `json:",omitempty"` | `session.ResumeVersion` (1) when the client holds streams; omitted when 0, so the request of before |
| `models.Capabilities` | `ResumeVersion int`, `json:",omitempty"` | 1 when the server routes attachments; a device offers resuming only then |
| `session.ChannelRequest` | `resume bool`, `resume_of string`, omitted when unused | this connection may be made resumable; this channel is an attachment of the stream that started with that `connection_id` |
| `session.Result` | `resume bool`, omitted when false | the device made the connection resumable, or took the attachment |
| `session.Hello` | `resume`, omitted when nil | an offer, or an attachment (10.2, 10.4) |
| `session.Answer` | `resume`, omitted when nil | the agreement, or the answer to an attachment |

Every type encodes as v0.1.0 when its new fields are unused, and v0.1.0's types decode the new JSON
(`contract_test.go`, with copies of the v0.1.0 types and peers in both directions).

### 10.2 A new connection

The person offers only when the server's `/ws/connect` answer said `"resume":1` (the server's part is in the design,
section 5):

```json
{"target":"127.0.0.1:22","resume":{"offer":true,"window":262144}}
```

The device agrees only if it was given a `Holder` (the channel said `resume`, the capabilities said
`ResumeVersion >= 1`, `[connections] resume` is on) and the Holder's limits allow (10.6):

```json
{"ok":true,"resume":{"id":"…22 characters…","hold":90,"window":262144}}
```

- `id`: 128 random bits, base64url without padding. The stream's **secret**: it travels only inside TLS; the server
  never sees it.
- `window`, both ways: the first limit the sender of the message gives its peer (10.3), 256 KiB
  (`InitialWindow`), less (at least 64 KiB) when its budget is short. 0 or missing reads as 256 KiB.
- `hold`: seconds the device holds the stream after a drop; an answer with a `hold` below 0 or above 86400 ends
  `Dial` with an error.

From the answer on, both directions carry frames (10.3), if and only if the answer had `resume`. Without it the
connection is v0.1.0's. A v0.1.0 device ignores the offer (`json.Unmarshal`) and answers `{"ok":true}`; `Dial`
then returns a plain `Conn`. A hello with `resume` that isn't an offer, on a new connection's channel, is
`bad_hello`. An answer with a `resume` that wasn't offered ends `Dial` with an error.

### 10.3 Frames

Inside each attachment's TLS, both ways; integers big-endian:

| Type | Body | Meaning |
|---|---|---|
| `0x01` DATA | uint16 length (1–16381), bytes | the next bytes of this direction (offsets are implicit: TLS is ordered) |
| `0x02` ACK | uint64 offset, uint64 limit | the receiver's application has **read** everything before `offset` (its FIN counts one once read as EOF); the sender may send DATA up to `limit` |
| `0x03` FIN | uint64 offset | this direction ends at `offset`; the FIN takes one offset |
| `0x04` ABORT | none | the stream ends now by intent; drop everything, don't hold |
| `0x05` END | none | device → person only: the device ended the stream cleanly; it has everything |

A protocol error ends the stream on the side that sees it, which sends ABORT: any other type; DATA of 0 or more than
16381 bytes; DATA beyond the limit given, or after FIN; an ACK whose offset is below the last one or beyond what was
sent (`[base, end]`, or `end + 1` once the FIN went out); an ACK whose limit is lower than an earlier one; a FIN at
another offset than the next expected, or a second FIN; END sent to a device, or to a person whose own side isn't
done yet (10.5).

Rules:

1. **ACK what the application read, never stop reading the attachment.** The receiver's unread bytes are bounded by
   the limit it gave, so reading on costs nothing and a drop is seen at once even while the application reads
   nothing.
2. **A replaced attachment checks and changes nothing.** Its reader and writer stop at their next step.
3. ACKs go out at once after 64 KiB were read, else 20 ms after the first unacknowledged read, and first thing on
   every attachment (the last may have been lost, and it carries the limit).
4. **Credit.** The limit never goes down. It starts at the first limit (10.2) and is moved, with each ACK, to
   `credit` ahead of what the application read. `credit` starts at the first limit; each ACK that is due because
   64 KiB were read adds what was read since the last ACK, up to 4 MiB (`DefaultWindow`, `HolderOptions.Window`,
   `DialOptions.Window`). A slow reader's credit doesn't grow. The limit moves only as far as the budget (10.6)
   allows.
5. A sender keeps every byte its application wrote until it is acknowledged, at most 4 MiB, never beyond the peer's
   limit, within its budget; `Write` blocks beyond that, while attached or not. The target sees TCP back pressure, a
   stall.

### 10.4 Attaching again

A new attachment is a new channel (`resume_of` set) and a new TLS 1.3 session with the same pinned keys. The hello:

```json
{"target":"127.0.0.1:22","resume":{"id":"…","epoch":2,"received":1048577}}
```

- `epoch` counts the person's attachments, from 1 (the first connection) upwards, one more on every attempt.
- `received`: what the person received, its FIN counted.

The device, in this order, and **changing nothing before every check passed**:

1. The channel: `Holder.Find(resume_of)` knows the stream (held, or for the hold time an end marker of a clean end),
   its person key and target equal the channel's, and, unless `Holder.Ended(resume_of)` (nothing is connected any
   more), the device's settings still allow the target (the client, `client/`). Else the channel is rejected and
   nothing is dialed.
2. TLS; `Check(fingerprint, hello)` as for a new connection: the proven key is the channel's person key, the target
   is the channel's (`wrong_key`, `bad_hello`).
3. The hello is an attachment: `id` 1 to 64 characters, `epoch` above 0, no `offer` (`bad_hello`).
4. The held stream's person key, target and `id` (compared in constant time) equal the proven key, the hello's target
   and the hello's `id`. Else `resume_unknown`, whether the stream exists or not.
5. `epoch` above the last accepted one (`resume_stale`). A slow, late attempt never displaces a newer one.
6. `received` within what is kept (`resume_bad`: the stream ends on both sides; only the person can get here).
7. The current attachment, if any, ends (the newest wins; a half-dead one is displaced this way). The answer:
   `{"ok":true,"resume":{"received":R}}`, the device's own `received`; then each side sends from the other's
   `received`. Bytes the peer received but hasn't read stay kept until their ACK and aren't sent again.

A refused attempt, or one that is never finished, leaves the stream exactly as it was: the running attachment goes
on; a detached stream's hold time goes on counting from the drop.

Codes in the answer: `resume_unknown` (no such stream for this key, target and id: it ended, expired, or the device
restarted), `resume_closed` (it ended cleanly, 10.5), `resume_stale`, `resume_bad`, and those of section 4.

On the person's side:

- Every refusal in the device's answer ends the stream. An answer comes only from inside a TLS session with the
  pinned device key, so it is the device's (`*Refused`).
- A wrong device key in the TLS handshake proves nothing about the device: whoever relays the channel can show any
  key. The stream is left as it was, nothing is sent, and `Reattach` returns a `*WrongKeyError` (code `wrong_key`,
  not a `*Refused`). The caller may try again, through another path or later. (A first `Dial` with a wrong key
  fails as before: there is no stream yet.)
- A failure before the answer (network, TLS, an EOF, an answer that can't be read) leaves the stream detached for
  another attempt. If the device took an attachment whose answer never arrived, the next attempt has a higher epoch
  and displaces it.
- The running attachment, if any, carries the stream until TLS with the device is up. It ends just before the
  hello, because the hello's `received` must be final: DATA carries no offset.
- If the stream ends on the person's side while the answer is awaited, the device may already have taken the
  attachment: the person sends ABORT on it.

The setup of an attachment is bounded by 30 s on both sides, besides the caller's context. Nothing on the person's
side ends a detached stream by itself: the program that keeps it (the procy client) reattaches, and calls `Abort`
when it gives up.

### 10.5 Ends

- **Half-close:** `CloseWrite` sends FIN after the last byte; the device passes the person's FIN on as `CloseWrite`
  of the target's connection, and the target's EOF as its FIN (`Relay`).
- **Clean end:** both FINs sent and acknowledged and both read as EOF. The device ends the stream then: it keeps an
  **end marker** (`id`, person key, target) for the hold time, closes the target's connection, sends its last ACK
  and END, and closes the attachment. The person's stream ends cleanly only on END (inside TLS: the server can't
  forge it) or on `resume_closed` after attaching again when its own side was done; the end of the attachment alone
  is never taken for it (Go's TLS reports a transport EOF at a record boundary as `io.EOF`, without close_notify).
  So the last ACK of either side can be lost in a cut without leaving the other side waiting. The end marker is told
  only to the stream's own key, target and id; anyone else gets `resume_unknown`.
- **`Close`** is graceful once the application called `CloseWrite` and read EOF: the stream finishes in the
  background (it may need its last ACK, perhaps after a cut). Any other `Close`, and `Abort`, send ABORT.
- **ABORT** (`procy` on Ctrl-C or giving up; the device when the target resets; either side on a protocol error):
  the other side ends at once and closes the target. After ABORT the sender reads on until the peer closes, at most
  5 s, so that closing doesn't reset the transport before the ABORT arrived.
- **Drop:** anything else that ends an attachment. The device holds (10.6); `procy` attaches again.
- **Dropped by the server:** `Holder.Drop(connection_id, code)` ends the stream at once (ABORT if attached) and the
  target is closed. Used for `procy-connect-drop` and the reply to `procy-connect-held` (design, section 6.4).

### 10.6 Holding, memory and limits (the device's `Holder`)

- A detached stream is held for `hold` (`HolderOptions.Hold`, default 90 s) **from the drop**; a refused or
  unfinished attempt doesn't restart it, an accepted attachment stops it. At the end the target's connection is
  closed and the stream forgotten (no end marker: a late person gets `resume_unknown`).
- While detached it keeps writing to the target what it received, and keeps reading from the target until its credit
  or budget is used up.
- `Held()` lists the detached streams (longest first, at most 500) for `procy-connect-held`; `Find(resume_of)` gives
  the person key and target, for the channel's check before accepting it.
- **Budget** (`HolderOptions.MaxMemory`, default 64 MiB; `procy` uses one budget of 256 MiB for all its streams):
  counts, per stream, what the receiver promised its peer and the peer hasn't used up (`limit − read`) and what the
  sender keeps to resend, with at least 64 KiB each way taken for the stream's whole life. A new connection takes
  64 KiB each way plus up to 192 KiB more for its first limit; when even the 64 KiB each way don't fit, the answer has
  no `resume` (the connection works, as today). Limits stop growing and the device reads less from targets when the
  budget is short. An idle stream holds 64 KiB to send and its last promise (256 KiB unless it grew).
- **Streams** (`HolderOptions.Max`, default 256), attached or held: beyond it, no `resume` in the answer. End markers
  are bounded too (4 × Max; a lost one makes a late person's clean end an error, nothing worse).
- Why a connection isn't resumable is logged through `HolderOptions.Logf`, at most once a minute.

### 10.7 Go

`Dial` with `DialOptions.Resume` returns a `*session.Stream` when the device agreed. `Accept` with
`AcceptOptions.Holder` (and `ConnectionID`, `Person`) returns one as the inner `Conn`; the device runs
`Relay(inner, upstream)` as today. A `Stream`'s `Read` and `Write` block while detached; `Detached()` is closed when
the current attachment ends, `Done()` when the stream ended (`Err()` nil after a clean end). The person attaches
again with `Stream.Reattach(ctx, raw, opts)` over a channel to `/ws/resume`; the device takes an attachment channel
with `AcceptAttach(ctx, raw, opts, resume_of)`. `Stats()` counts attachments and resent bytes.

Measured on loopback (`RESUME_MEASURE=1 go test -run 'TestThroughput|TestReattachTime|TestIdleMemory' -v`;
the relay emulates a 2 MiB SSH window when a round trip is set): device → person at 0 / 10 / 50 ms round trip,
92 % / 98 % / 97 % of today's throughput; cut to attached again 0.6 ms; an idle stream about 5 KiB of heap more per
end than a connection of today.

## 11. Direct connections

The connection's bytes can go straight between the two ends, without the server (`direct.go`; `share/direct` has the links).
The session through the server is set up first, exactly as before, and proves both keys. It then stays open without bytes: when it
ends, the connection ends, so everything that ends a connection at the server still does. The same holds for tunnels between
devices, whose entry dials and whose exit accepts.

Paths: `relay` (through the server), `direct_first` (direct when that works, else through the server), `direct` (or not at all).

### 11.1 Who decides

The preflight's data and the server's `answer` have `direct`: `{"path": "relay", "stun": ["HOST:PORT", …]}`, the organization's
choice and the STUN servers. Both also have it when the connection isn't encrypted to the device, so that `procy` never makes a
connection another way that the organization wants direct only. A server before it leaves `direct` out: that is `relay`, and with
`direct` asked for on the command line, `procy` stops. `--path` and `PROCY_PATH` come before the organization's choice.

For a tunnel between devices the server sends the path with the tunnel. A server never sends one that goes only directly through
itself, nor to a client that doesn't know paths.

### 11.2 Setting up

1. The dialing end's `Hello` has `"direct": {}` when it wants a direct connection, or `{"link": "ID"}` with a link to this peer that
   it made earlier and that is still up. A link carries many connections.
2. The `Answer` has `direct`: `{"ticket": "…", "link": true}`; `link` says that the named link is up here too. `{"code": "…"}` says why
   not. An end from before this section leaves `direct` out, which counts as `update_needed`.
3. Without a common link, messages inside the TLS session follow, each a big-endian uint32 length (at most 256 KiB) and JSON:
   the dialing end sends `{"offers": [SDP, …], "link": "ID"}`, the other `{"answers": [SDP, …]}` or `{"code": "…"}`.
4. Last, the dialing end says what it uses: `{"path": "direct"}`, or `{"path": "relay", "code": "…"}`. After `relay` the bytes follow in
   the session, as always. After `direct` they go over a stream of the link: a WebRTC data channel with the label `procy-peer`,
   whose first message is the ticket. The ticket is a secret of this session, so it proves who opens the stream.
5. A side that closes a direct connection sends one byte, `0x01`, in the session first. A session that ends without it was ended
   from outside, and the connection ends at once.

With resuming (10), the frames go over the stream in the same way, and each new attachment decides anew.

The dialing end waits 4 s for a new link with `direct_first` and 15 s with `direct`. After a failure it doesn't try that peer again for
2 minutes with `direct_first`. A link without connections ends after 10 minutes.

Codes: `update_needed`, `refused_by_device`, `busy`, `no_direct_connection`.

### 11.3 What the server is told

An end that has the server's channel sends the channel request `procy-path` (no reply): `{"path": "direct", "sent": n, "received": n}`,
every 30 s and at the end, or once `{"path": "relay", "why": "…"}` when a connection that could have been direct isn't. The bytes are all
so far that went directly. They go into Tunnel Activity (`path` `direct`) and are never metered.

## Notes against the plan

Where the plan's interfaces didn't match the code, this file follows the code:

- I-2 says the client's new fields are "stored in the details JSON" of `clientdata.Client`. That struct isn't stored
  as it is: the stores keep `clientDetails` (`server/clients/sqlite.go`), shared by SQLite and Postgres through
  `EncodeStoredClient`. The fields are added there too, with `omitempty`.
- I-5's `Session` embeds `io.ReadWriteCloser`; it is tagged `json:"-"` so that the `Session` JSON of the peer header
  holds only the three fields.
- Added for the streams, not in the plan: `clienttunnel.Reason*` constants for the reasons of I-3,
  `dispatch.Session`/`dispatch.SessionRequest`/`dispatch.ErrDeviceOld` aliases, and
  `tunnelactivity.EncryptionDevice`/`EncryptionServer`.
- The functions of this module are built (tasks A1, A2): keys in `key.go`, `Dial` and `Accept` in `session.go`,
  `Relay` in `relay.go`; `notbuilt.go` is gone. The zero `Key` has no fingerprint or certificate; `Dial` and
  `Accept` refuse it.
- The device (task A3) keeps its key in `<data_dir>/device.key` and needs `data_dir` to exist (the client prepares
  it at start; it is never made with other owners). `rport --print-device-key [-c conf]` prints only the
  fingerprint, making the key if there is none.
- `Local.OpenSession` is in `server/dispatch/stream.go` and the peer one in `server/peer/stream.go`.
- A read-only token on any websocket route (`wsAuth`) is now 403 with code `forbidden`; it was a 500. The preflight
  checks its credentials the same way (the plan's I-3 allowed read-only tokens there; refused since 0.31.0-rc.3, as
  `procy` would otherwise say it connected before the first connection is refused).
- The client API doesn't expose `connect_version` or `device_key`; the preflight is where `procy` reads them.
- Step 2 (section 9): `ConnectionRequest.Refuses` has the tag `json:",omitempty"` (the plan said no tag, as the other
  fields), so that a client that refuses nothing encodes the request of before. `ClientServiceProvider.portPolicy`
  is a `*publicports.Policy` (the plan wrote a value; the policy holds a cache and a lock), set with
  `SetPublicPorts`. `publicports.Closed` has JSON tags (`client_id`, …, `open_connections`) for the API's `closed`
  list. Added for the streams: the codes and messages of I-1/I-3 as `publicports.ErrCode*`/`Msg*`, the ready
  refusals `Refused*`, the `Why*` constants, `publicports.Modes`, and the kinds `refuseStream`, `refuseTunnel`,
  `refuseSession` of `refuseFor`. `ParseMode`, `Rank`, `Min`, `Forget` and `Max` are built; `Check`, `Why`,
  `Effective`, `checkPorts` and `refuseFor` allow everything until tasks A1, A2 and C2.
- Step 2, stream A (enforcement, #55):
  - `portuse.Open` has I-6's `Username`, `ACLClass` and `Refused` (added by A, as I-6 wrote them). `ACLClass` is
    `publicports.Why(List, acl)` — I-6 wrote `Why(Open, acl)`, which is always "". A refused remote at a client's
    connect is recorded with `Opened` and `Refused` set (and `Port` 0 when it had no local port): the recorder (B)
    must count it as an opener only, never as a port opened.
  - Added to `publicports`: `Ports` (what a process holds: `CloseRefusedPorts`, `PortTenants`), `ProcessEnforcer`
    (`NewEnforcer`, `Enforce`, `EnforceAll`, `Policy`), `Watcher` (`NewWatcher`, `Run`; entity `Entity` =
    `public_ports`). A nil `Policy` reads `open`; a `Policy` without a store reads `max`.
  - `ClientServiceProvider`: `EnforcePorts(ctx, tid)` (the standalone API calls it after `Set`),
    `CloseRefusedPorts`, `PortTenants`, `SetPortsClosed`. Refusals (ports codes, `ErrDeviceRefuses`,
    `ERR_CODE_DEVICE_REFUSES_SERVER`) and any API error with a code come out of `StartClientTunnels` unwrapped; at a
    client's connect, refusals are skipped and logged and the client connects.
  - The tunnels `Enforce` closes are audited by the device process (`client.tunnel` `delete`,
    `{"reason":"public_ports"}`); the API audits only the tunnels it closes itself.
  - Activity reasons are `clienttunnel.EndPublicPorts` / `EndACLChanged`, recorded with
    `tunnelactivity.Conn.CloseBecause` (status `allowed`, with the reason).
  - `Server.setupPublicPorts(store, max)` wires the policy, audit and watcher; it is called once the store and
    `[public_ports] max` exist (stream B), after the client service is made and before `watchCluster`.
- Step 2, stream B: there is no `rport_create_tenant`; an `AFTER INSERT` trigger on `tenants` gives every new
  organization its `public_ports` row, `open` unless the creating transaction set `rport.public_ports_new`
  (`pgserver.SetNewPublicPorts`, used by the operator console, signup and `rportd tenant add` with
  `[public_ports] new_organizations`). Older nodes and the importer therefore make `open` organizations. Migration
  2050 stores `open` for every existing organization. The Postgres store is `server/storage/postgres/publicports`
  (sqlx is kept out of `server/publicports`); the openers reader is `server/storage/postgres/portuse`. A device
  process reads the setting through `device_public_ports(text)` and ships openers through `ingest_port_openers(jsonb)`
  (`postgres.PublicPortsDeviceFunctions`, granted by `rportd migrate --grant-device-to`); without the grant it reads
  every organization as `open` and warns once. Lowering is refused while `NodesUpdating`: a live node runs a release
  older than this node's, or a device role lacks the grant. SQLite keeps the setting in `clients.db` (008) and the
  openers in `tunnel_activity.db` (004); a new `clients.db` gives the default organization
  `[public_ports] new_organizations`, an existing one `open`.
- Step 2, integration: `setupPublicPorts` is called in `NewServer` with `Repositories.PublicPorts` and
  `[public_ports] max`. A device process with storage role `device` has no change feed (`DeviceCoordinator.Watch`
  delivers nothing; it reports `SeesNoChanges`): it forgets its cached modes and enforces every organization it holds
  every 30 s (`chserver.PublicPortsRecheck`), so a lowered setting reaches it within that time; the API's own
  closing of the listed tunnels (through the peer API) is immediate. `PUT /organization/public-ports` lists in
  `closed` the impact's tunnels it closed and those a device process's enforcement had already closed (answer
  `tunnel not found`); it audits only those it closed itself. A refused own remote without a local port is not
  recorded as an opener (Postgres openers need a port).
