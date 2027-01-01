# Direct connections

A web page opens byte streams straight to **one local port of one device**. The data goes from browser to device over
WebRTC, encrypted between those two. When the two networks don't allow a direct connection, there are two possibilities, and the
application and the administrator both decide: the data goes [through Procy's server](#through-procys-server), still encrypted
between the two ends, or the page is told `no_direct_connection` and uses another way.

```
             1. may I?  → token, device's key
  web page ─────────────────────────────────── application's server
     │  2. token + offers                              (signs tokens)
     ├────────── introducer ──────────┐
     │                                ▼ POST /v1/offer
     │  3. streams            ┌─ procy-direct ─┐   one TCP connection   ┌─ your program ─┐
     └═══════ WebRTC ════════▶│    (device)    │──── for each stream ──▶│ 127.0.0.1:8090 │
                              └────────────────┘                        └────────────────┘
```

The introducer carries one request and its answer, and none of the data. It is Procy's server, for devices with
the Procy client, or the application's own server.

## What it promises

- **One port, chosen beforehand.** `target` is a setting, in Procy or in the device's configuration without it. Nothing that a
  browser or a token says can name another port or address.
- **Direct only, unless both allow more.** The device takes no relay address from an offer. Data goes through Procy's server only
  if the tunnel and the token both allow it, and the server can't read it.
- **The token comes first.** The device answers no offer whose token isn't good for this device and this browser's key.
- **The page knows the device.** The client compares the key in the answer with the one that the application's server
  names. An introducer that swaps keys gets no connection.
- **Your program knows the browser.** Every stream starts with a line that says which key the browser proved to have.
- **Nothing piles up.** A reader that stops makes the writer at the other end stop. The device holds about 1 MiB of a
  stream at most.
- **Quiet logs.** No tokens, no IP addresses, none of the data.

Your program still has to check that the browser may have what it asks for: the tunnel says who, not what.

## With Procy

The Procy client (0.52.0 or later) runs the device's part as a process of its own. Everything is set in Procy, and nothing on the
device: the target, whether it is on, the program's group and a forwarded port for each device, and for the organization the
public keys and the pages that may ask. [The docs](https://procy.sh/docs/devices/direct-connections/) say where. In the API:

- `PUT /api/v1/organization/direct` with `{"keys": [{"id": "2026-12", "key": "…"}], "origins": ["https://app.example.com"]}`. The
  answer also has `path`, where pages send their offers, and `stun_servers`, which they need too.
- `PUT /api/v1/clients/DEVICE/direct` with `{"tunnel": {"name": "Files", "target": "127.0.0.1:8090", "enabled": true}}`. The `target`
  is a loopback address. `"path"` in it is `direct` (the default), `direct_first` or `relay`. `"forwarded": {"udp_port": 4000}` sets
  the forwarded port. A part that is left out stays as it is.
- `GET /api/v1/clients/DEVICE/direct/check` has the last check of the device at once, and `POST` checks now.
- `GET /api/v1/direct-status` says what to expect of direct connections with each device: `works`, `depends`, `unlikely` or `unknown`.

An application can do all of this [by itself](#applications-that-set-themselves-up), after one approval.

Pages send their offers to `/api/v1/direct/ORGANIZATION/connect` there: that is the `url` to answer in `authorize`. Both check
every token, the server and the device. Per minute and server node, 300 attempts of one address, 10 of one browser key and 120 to
one device are let through. `max_browsers` is 64.

With `stun_listen = "0.0.0.0:3478"` in the `[direct]` of its `rportd.conf`, Procy's server is a STUN server too. `stun_servers` names
those that devices and pages use.

## The device without Procy

`go build ./cmd/procy-direct`, then `procy-direct -config direct.json`:

```json
{
  "listen": "127.0.0.1:7650",
  "target": "127.0.0.1:8090",
  "dir": "/var/lib/procy-direct",
  "program_group": "myprogram",
  "stun": ["stun:stun.example.com:3478"],
  "device": "the ID that tokens name",
  "keys": { "2026-12": "public key, 32 bytes in base64url" },
  "udp_port": 4000,
  "outside_port": 7651,
  "outside_addresses": ["203.0.113.10"],
  "max_browsers": 16,
  "idle_seconds": 900
}
```

| | |
|---|---|
| `listen` | Where offers come in. A loopback address only. |
| `target` | Your program. A loopback address with a port. |
| `dir` | Holds the device's permanent key (`key.pem`) and `program.json`, both made at the first start. `/var/lib/procy-direct` by default, on Windows `C:\Program Files\procy-direct`. |
| `program_group` | The group that your program runs in, which may read `program.json`. On Windows, a group or a user. Without it only the user of procy-direct and administrators can. |
| `stun` | Finds the device's public address. Without one, only browsers in the same network get through. |
| `udp_port` | A UDP port of the device that the site forwards to it; see below. Off by default. |
| `outside_port` | The forwarded port on the outside. The same as `udp_port` by default. |
| `outside_addresses` | The site's outside IP addresses. By default the one that the STUN server sees. |
| `device`, `keys` | This device's ID in tokens, and who signs them, by key ID. Two keys at a time allow a change without a break. Without both it doesn't start. |
| `unchecked_tokens` | `true` in place of `keys`: **no token is checked**, and whoever knows the secret is trusted to have done it. For tests, or an introducer on the device that checks them itself. |
| `max_browsers` | Browsers at a time. One more gets `busy`. |
| `idle_seconds` | A connection without an open stream ends after this. One that never got a byte from your program ends after two minutes. |

`program.json` tells your program and the introducer's end on the device what they need. More fields may follow:

```json
{"v": 1, "device": "…", "target": "127.0.0.1:8090", "fingerprint": "AB:CD:…", "secret": "…", "api": "http://127.0.0.1:7650"}
```

`fingerprint` is that of the device's key, the SHA-256 of its certificate. Your program reports it to the application's
server, over a way that the server trusts. `target` is where streams go: a program that finds another address than its own there
gets none. The secret stays the same until the file is removed.

The Procy client puts the file into `dir`'s default when that folder is there or can be made, and else into the folder `direct` in
its data directory; Procy shows where it is. The folder must belong to the client's user or root, and nobody else may write to it.

Without a group, the file gets that of the folder, if it isn't the client's own: an installer can make the folder for its program's
group beforehand (`install -d -o rport -g myprogram -m 2750 /var/lib/procy-direct`). On Windows, whoever has the right to read the
folder, given on the folder itself, may read the file. Groups that everybody is in are refused by name and ignored on the folder.

### A forwarded port

Some routers use another outside port for every destination (symmetric NAT). Unless the browser's side is unusually open,
the two then can't find each other. The site can forward one UDP port to the device instead. All connections share it, and
the other ways are still tried. The port answers nobody who wasn't announced by an offer: garbage, unknown names and wrong
passwords get no answer.

The answers that the device sends from its `udp_port` must leave from the forwarded outside address and port too. Most
routers do that by themselves; one with several outside addresses may need a rule for it.

With several devices behind one router, each gets an outside port of its own: 7651 to the first device's `udp_port`, 7652
to the second's. The `udp_port` can be the same on both. The token says which device a browser reaches, and one page can
be connected to several.

Over IPv6 nothing is forwarded, but a firewall can be opened for the `udp_port`.

### The interface for the introducer

The HTTP interface on `listen` is for programs on the device. Every request needs `Authorization: Bearer <secret>`, and
one with an `Origin` is refused.

| | |
|---|---|
| `POST /v1/offer` | `{"token", "offers": [SDP]}` → `{"connection", "answers": [SDP]}` |
| `GET /v1/identity` | `{"fingerprint": "AB:…"}` |
| `GET /v1/connections` | Open connections and those that ended lately: bytes, streams, path |
| `DELETE /v1/connections/{id}` | Closes one |
| `DELETE /v1/connections?all=true` | Closes all |

Errors are `{"code", "message"}`.

## Your program

It listens on `target` and gets one TCP connection for each stream. It listens all the time, also while no page is connected: a
check connects to it, and says `unavailable` with the reason `program` when it can't. The first line of a stream is JSON:

```json
{"v":1,"secret":"…","connection":"0f62f9f1…","fingerprint":"AB:CD:…"}
```

Every stream starts with this line. It comes from the device's side and not from the browser, and it stays: later versions may add
fields, but won't leave it out or change these as long as `v` is 1.

Check `secret` before anything else, and close the connection when it's wrong: other programs on the device can connect
to the port too. Ignore fields that you don't know. After the newline come the browser's bytes. Closing the sending side ends that direction only, and a
reset breaks off both. What the bytes mean is up to you and your page; HTTP works.

## The token

A JWT signed with Ed25519 (`"alg": "EdDSA"`, and `kid`). Claims, all needed but `path`:

| | |
|---|---|
| `aud` | `procy-direct` |
| `device` | The one device |
| `fp` | The fingerprint of the browser's key, which the page sends when it asks |
| `exp` | At most 5 minutes away; clocks may differ by a minute |
| `path` | `direct`: only directly; the same as leaving it out. `direct_first`: through Procy's server where there is no direct way. `relay`: through the server at once. Needs the Procy client 0.53.0; older ones refuse the last two, so leave it out unless you mean it. |

Others are ignored. A token opens a connection and says nothing about how long that lasts: close it on the device when
access ends.

## Through Procy's server

With `"path": "direct_first"` in the token and in the tunnel, the module goes through the server by itself when there is no direct
way. The page does nothing for it: streams work the same. The stricter of tunnel and token counts, and the option `path: 'direct'` of
the client narrows it further. `client.way` is `direct` or `relay`, and with `relay`, `client.directError` says why it isn't direct.

- `authorize` is called a second time, with `way: 'relay'` and the fingerprint of another key. Answer as for the first.
- The server takes the device's `relayable` into account: with an older client the code is `update_needed`.
- The data counts as traffic of the organization. A limit of the browser's speed is the server's line, not the client's settings.
- The server's answer to the offers has `"unlikely": true` when the device wasn't reached directly lately. The client then goes
  through the server after 1 second instead of 4, and still goes on with the direct attempt for up to 10.

On the wire, it is one WebSocket, `/api/v1/direct/ORGANIZATION/relay` in place of `/connect`:

1. The browser makes a P-256 key for this connection and sends `{"token", "key"}`: `key` is the uncompressed public key (65 bytes) in
   base64url, and the token's `fp` is the SHA-256 of these bytes, written like a certificate's.
2. The server checks the origin and the token, and passes both to the device, which checks the token too. The device answers
   `{"cert", "key", "sig"}`: its certificate, its own P-256 key for this connection, and an ECDSA signature (SHA-256, r‖s) with the
   certificate's key over the transcript. Or the server or the device answers `{"code", "message", "retry_after"}` and it is over.
3. The transcript is SHA-256 of `procy-direct-relay/1\n` ‖ browser's key ‖ device's key ‖ SHA-256(token) ‖ SHA-256(certificate). The
   browser checks that the certificate has the fingerprint that the application named, and then the signature.
4. Both derive two AES-256-GCM keys from the ECDH secret: HKDF-SHA256 with the transcript as the salt and `to device` or `to browser` as the
   info. Every message is sealed, with the number of the message in its direction as the nonce (12 bytes, big endian). One that is missing,
   repeated or changed ends the connection.
5. A message holds a stream's number (4 bytes, big endian), a kind (1 text, 2 binary, 3 close) and the content. Stream 0 is
   `procy-control`; the others speak the same as `procy-stream` [below](#on-the-wire).

## Applications that set themselves up

An application can ask an administrator once, and then make its tunnels itself; nobody copies keys. It makes an Ed25519 key, keeps
the private part on its server, and sends the administrator's browser to

    https://procy.sh/connect-application?request=R

`R` is this JSON in base64url, without padding. It holds only public data:

```json
{
  "v": 1,
  "id": "my-app",
  "name": "My application",
  "keys": [{"id": "my-app-1", "key": "public key, 32 bytes in base64url"}],
  "origins": ["https://app.example.com"],
  "targets": ["127.0.0.1:8090"],
  "path": "direct",
  "return_url": "https://app.example.com/settings?state=…"
}
```

| | |
|---|---|
| `id` | 1 to 64 small letters, digits and hyphens. It stays the same for good. |
| `keys` | One or two, for its requests and for the tokens of its pages |
| `origins` | The pages that may connect, and ask |
| `targets` | 1 to 10 loopback addresses that it may set tunnels to, on any device |
| `path` | `direct`, or `direct_first`: its data may go through Procy's server too |
| `return_url` | Optional: where the browser goes afterwards, on one of the `origins` and with https |

The administrator sees all of it, and approves or declines. `return_url` gets the query parameters `status` (`approved` or `declined`), and
after an approval `organization` and `application`. They are no proof: check with a request below. Put a random value of your own into
`return_url` to know which session asked. A link with an `id` that is approved already shows the administrator what would change, and
replaces it; its tunnels stay.

Its server then sends requests, with `Content-Type: application/json` where there is a body, and with a token that it signs as it needs them:
`Authorization: Bearer …`, a JWT like that of the pages, with

| | |
|---|---|
| `aud` | `procy-direct-manage` |
| `iss` | The application's `id` |
| `device` | The device as in the address; empty for the keys |
| `act` | `read`, `write` (also reads) or `keys` |
| `exp` | At most 5 minutes away |

| Request, below `/api/v1/direct/ORGANIZATION` | |
|---|---|
| `GET /devices/DEVICE` | How the device and its tunnel are. `DEVICE` is the ID, or the name if only one has it. |
| `PUT /devices/DEVICE` | `{"enabled": true, "target": "127.0.0.1:8090", "path": "direct"}` makes or changes the tunnel. What is left out stays. |
| `PUT /keys` | `{"keys": […]}` replaces its keys. Send the old and the new one, sign with the new one, then send only that. |

```json
{"id": "…", "name": "files-1", "connected": true, "supported": true, "relayable": true, "applied": true, "taken": false,
 "tunnel": {"target": "127.0.0.1:8090", "enabled": true, "path": "direct"}, "state": "ready", "reason": ""}
```

`applied`: the device has the tunnel as it is here. `taken`: somebody else made the device's tunnel, and an application never changes
that. `state` and `reason` are those of the check. Errors are `{"code", "message"}`: `refused`, `not_found`, `ambiguous` (several devices have
the name), `target_not_allowed`, `path_not_allowed`, `taken`, `bad_request`, `rate_limited` and `unavailable`. 1200 requests a minute are taken.

## The introducer

The page sends its offers to the `url` that `authorize` returned: a POST with `Content-Type: application/json`, without
cookies, and with the body `{"token": "…", "offers": ["v=0…", …]}`. From another origin the browser asks first (CORS
preflight), so allow the page's origin and the `Content-Type` header.

The introducer checks the token, takes the device from its `device` claim and nowhere else, and brings the same body to
that device's `POST /v1/offer`, with the secret (`Authorization: Bearer …`). It passes the status and body of the answer
back: `{"connection": "…", "answers": ["v=0…", …]}`, of which the page needs only `answers`.

An error has a status other than 2xx and the body `{"code": "busy", "message": "…"}`; `code` becomes the client's
`error.code`. Without one it's `signaling`. The status alone says one thing: 429 is `rate_limited`, and the header
`Retry-After` has the seconds (for another origin, name it in `Access-Control-Expose-Headers`; 60 without it). When the
device isn't connected, use the code `offline`.

## The page

`npm ci && npm run build` in `web/` makes `dist/index.js`, one module without dependencies.

```js
const client = new DirectClient({
	stun: ['stun:stun.example.com:3478'],
	// fingerprint is this browser's key. The server answers { url, token, device }; device is the device's fingerprint.
	authorize: ({ fingerprint }) => askMyServer(fingerprint),
});
try {
	await client.connect();
} catch (e) {
	// e.code: no_direct_connection, busy, rate_limited (e.retryAfter), refused, wrong_device, …
	return useAnotherWay();
}
// connect() is done with the first connection. The others follow within moments, and streams go to the least busy one.
client.addEventListener('connections', () => console.log(client.openConnections));
client.addEventListener('close', () => console.log(client.error.code));

const stream = client.open();
const w = stream.writable.getWriter();
await w.write(new TextEncoder().encode('one\n'));
await w.close();
const data = await new Response(stream.readable).arrayBuffer();
```

- `await client.test()` in place of `connect()` finds out whether a connection can be made, and closes it. It needs a token as
  `connect()` does, opens no stream, and never fails: `{"ok": true, "way": "local", "rtt": 0.002, "ms": 210}`, or
  `{"ok": false, "reason": "no_direct_connection", "detail": "device_udp", "message": "…", "ms": 10480}`. A client tests or connects
  once; make a new one for the next.
- `signal(authorization, offers)` in the options takes the place of the POST to `url`, and returns the answers. To try it
  without Procy, have your server pass token and offers on to the device's `/v1/offer`.
- `client.stats()` has the round trip time (`rtt`, in seconds), the bytes and the `way` of each connection: `local`, `ipv6`,
  `forwarded`, `stun` or `relay`.
- The event `connections` says that another connection opened or that one broke, and `client.openConnections` how many are
  open. A stream stays on its connection, so for the full speed open some streams only when there are several.
- One connection carries about 48 MB/s at most: the device spreads out what it sends, because browsers lose packets that come in
  bursts. `connections: 8` in the options makes more of them; 4 are the default.
- For several devices, make a client for each.
- `client.open({ connection: 2 })` picks a connection.
- `client.open({ window: 4 << 20 })` lets more be on its way, for one fast stream over a long distance: a stream gets at
  most `window` per round trip.
- In a worker: make a `MessageChannel`, call `client.openTo(port1)`, send `port2` to the worker, and use
  `portStream(port2)` there.

### Codes

`error.code` of the client, `reason` of a test:

| | |
|---|---|
| `no_direct_connection` | The networks don't allow one. `detail`: UDP is blocked at the browser's end (`browser_udp`), at the device's (`device_udp`), at both (`both_udp`), or the routers are too strict (`no_path`), as far as can be told |
| `offline` | The device isn't connected to Procy |
| `not_set_up` | It has no tunnel, or the tunnel is off |
| `update_needed` | Its Procy client is before 0.52.0 |
| `refused_by_device` | Its own configuration doesn't allow the target |
| `unavailable` | The program can't be reached or broke off, or the device's part doesn't work |
| `refused` | The token isn't good |
| `wrong_device` | The answer isn't from the expected device |
| `busy`, `rate_limited` | Too many browsers or streams; too many attempts (`error.retryAfter`, in seconds) |
| `relay_only` | The tunnel goes through Procy's server only, and the page or the token allows only a direct connection |
| `unsupported` | The browser has no WebRTC, or it is turned off |
| `signaling` | The introducer can't be reached, or the page's origin may not ask: the browser doesn't show the page such an answer |
| `bad_request` | Something that can't be used |
| `idle`, `closed`, `lost`, `cancelled` | The end of a connection: unused, by the device, it broke, by the page |

## On the wire

One ICE connection for each offer, 8 at most, all made with one browser key (one SHA-256 fingerprint). Offers and answers
hold all their candidates; there is no trickle. The browser makes the data channels, all ordered and reliable:

- `procy-control`, before the offer. The device sends `{"hello":1}` when it's ready and `{"error":code}` before it closes.
- `procy-stream`, one for each stream. Binary messages, 32 KiB at most from the device, are data. Text messages are
  `{"more":n}` (the sender can take n bytes more; no data is sent before the first), `{"end":true}` (this direction is
  over) and `{"error":code}` (both are).

Unknown text messages are ignored.

## Speed and tests

`web/test/run.sh` runs Chrome and a device behind two simulated routers; `web/test/net.sh` has the settings.
With `PROCY=1` a Procy server introduces them, and the Procy client runs on the device.

The device's side is a Go implementation of SCTP with changes of ours (`third_party/sctp/PROCY.md`): after a lost packet
it goes down to what the line carried lately, as TCP Westwood does, and doesn't halve its speed each time.

Megabytes a second between two machines with one connection, directly / through Procy's server halfway between them:

| | Nothing lost | 0.01% lost | 0.1% lost |
|---|---|---|---|
| 100 Mbit/s, < 1 ms | 11.4 / 11.9 | 11.4 / 11.9 | 11.4 / 11.9 |
| 100 Mbit/s, 30 ms | 11.2 / 11.7 | 11.2 / 11.0 | 11.0 / 3.2 |
| 100 Mbit/s, 80 ms | 10.9 / 11.3 | 11.0 / 8.5 | 9.9 / 1.3 |
| 1 Gbit/s, 30 ms | 22.5 / 24.8 | 36.1 / 13.9 | 22.6 / 3.6 |
| 1 Gbit/s, 80 ms | 21.8 / 14.4 | 25.4 / 6.4 | 15.9 / 1.3 |

Chrome with 4 connections to a device next to it: about 150.

| Routers | Result |
|---|---|
| Both keep a port the same for all destinations | direct |
| The device's or the browser's uses another for each | `no_direct_connection`, after about 10 s |
| The same for the device's or for both, with a forwarded port | direct |
| Both, with IPv6 | direct |
| No UDP | `no_direct_connection`, after about 12 s |
