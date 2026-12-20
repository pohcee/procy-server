---
title: "Local doors"
weight: 12
slug: local-doors
---
{{< toc >}}

{{< hint type=note >}}
**Beta.** Local doors are new. They need version 0.33.0 or later of the Procy client on both devices, and of the Procy
server if you host it yourself.
{{< /hint >}}

A local door lets a machine that can't run Procy, such as a scanner or a controller, reach **one** service at another
site. The machine connects to an address on a nearby device. The connection comes out at a second device, which passes
it on to the service.

```text
LAN machine ─────────▶ entry device ═════════▶ Procy ═════════▶ exit device ─────────▶ target
192.0.2.31             192.0.2.20:11112                                                127.0.0.1:11112
       not encrypted               encrypted from the entry               not encrypted
       by Procy                    device to the exit device              by Procy
```

| Name | What it is |
| --- | --- |
| **Entry device** | the device that listens for the LAN machines |
| **Exit device** | the device that connects to the target |
| **Target** | the one `host:port` that the door leads to, as seen from the exit device |
| **Allowed sources** | the addresses of the LAN machines that may use the door |

The LAN machine needs no software, VPN or password. You only give it another address to connect to. A door carries TCP
only, and both devices must be in the same organization.

For medical imaging, read this page first, then [local doors for DICOM](/docs/remote-access/local-doors-dicom/).

## What is encrypted

Procy servers relay this traffic encrypted and don't see its contents. Procy doesn't encrypt the two other parts of
the path: from the LAN machine to the entry device, and from the exit device to the target.

| Part of the path | Encrypted |
| --- | --- |
| LAN machine → entry device | only if the application does it |
| Entry device → Procy → exit device | yes, with TLS 1.3 from device to device |
| Exit device → target | only if the application does it |

Keep the two unencrypted parts short:

* **Run the exit device's client on the target machine itself**, with a target such as `127.0.0.1:11112`. That part then
  never leaves the machine.
* **Put the entry device on the same switch or VLAN as the LAN machine.** If the sending machine can run the Procy
  client, make it the entry device and listen on `127.0.0.1`.

The server does see which door is used, the source address, the times and the number of bytes.

### What this doesn't cover

A door protects the traffic that goes through it. It doesn't close the other ways into the two devices. Someone who
controls the Procy server, or an administrator's account, could use these:

* **Commands, scripts and file reception**, where they are on. They run as the same user as the client, so they could
  read the device's key or change its configuration.
* **Saved sign-ins.** An SSH or Windows sign-in saved in Procy, or used through it, opens the device itself.
* **Tunnels and other connections** to the same target, if the device accepts them.
* **Client updates** that come through Procy.

To close them, do this on **both** devices:

1. Turn off what you don't need, and refuse other connections, in `rport.conf`:

   ```toml
   [remote-commands]
     enabled = false
   [remote-scripts]
     enabled = false
   [file-reception]
     enabled = false
   [connections]
     accept_from_server = false
     accept_people = false
   ```

   Change these sections where they already exist in the file; a section may appear only once. Doors keep working with
   all of these off. The terminal, remote desktop, drives, tunnels and `procy` don't.
2. If you keep connections on, set `tunnel_allowed` to a list that leaves out the door's target. It doesn't apply to
   doors.
3. Delete the device's saved sign-ins from Procy.
4. Read the device keys on the devices themselves, as in [step 3](#3-read-both-device-keys).
5. Install client updates on the device itself.

## Set up a door

You need to be an **administrator** in Procy, and to be able to edit `rport.conf` on both devices. Every door is
written in three places: in Procy, on the entry device and on the exit device. It works only when all three match. So
the Procy server alone can't open a door, or lead it somewhere else.

The examples use an entry device `ct-gateway` with the address `192.0.2.20`, LAN machines in `192.0.2.0/28`, and an
exit device `pacs-gateway` that runs on the target machine.

### 1. Prepare the server and the devices

1. **Self-hosted only:** turn doors on in `rportd.conf` and restart `rportd`. See
   [the server's settings](/docs/self-hosting/fine-tuning-the-server/#local-doors).

   ```toml
   [doors]
     enabled = true
   ```

2. [Update the client](/docs/devices/client-pairing/#updating-clients) on both devices to 0.33.0 or later.

### 2. Create the door in Procy

Open **Local doors** and choose **New door**. Enter:

* **Name**: 1 to 100 characters.
* **Entry device**, **address** and **port**: one of the device's own IP addresses and a free port, for example
  `192.0.2.20` and `11112`. Names aren't accepted here.
* **Allowed sources**: at least one address or network, for example `192.0.2.31` or `192.0.2.0/28`. For a door that
  listens on `127.0.0.1`, use `127.0.0.1`. Networks wider than `/8` (IPv4) or `/32` (IPv6) are refused.
* **Exit device**, **target** and **port**: for example `127.0.0.1` and `11112`. A host name is allowed as the target;
  the exit device looks it up.

In `rport.conf` and the API, the address and the port are one value, with IPv6 addresses in brackets:
`[2001:db8::20]:11112`.

Procy then shows the lines for each device's `rport.conf`. You can also do this [through the API](#api).

### 3. Read both device keys

Each device has its own key. The lines from Procy already contain its fingerprint. Compare it with the one that the
device prints, so that you don't have to rely on the server for it.

On Linux:

```shell
sudo rport --print-device-key -c /etc/rport/rport.conf
```

On Windows, in PowerShell as Administrator:

```powershell
& 'C:\Program Files\rport\rport.exe' --print-device-key -c 'C:\Program Files\rport\rport.conf'
```

It prints one line that starts with `SHA256:`. The **exit** device's key belongs in the **entry** device's file
(`exit_key`), and the **entry** device's key in the **exit** device's file (`entry_keys`).

If every line starts with `#` and the key is `SHA256:…`, Procy doesn't know the other device's key yet. Put the printed
key there and remove the first `#` of each line, or connect the other device once with a client of 0.33.0 or later and
copy the lines again.

### 4. Add the lines on each device

Edit `/etc/rport/rport.conf` on Linux. On Windows, open the file from PowerShell as Administrator:

```powershell
notepad 'C:\Program Files\rport\rport.conf'
```

On the **entry** device:

```toml
[doors]
  enabled = true

[[doors.entry]]
  # door CT to PACS, to the exit device pacs-gateway
  listen = '192.0.2.20:11112'
  target = '127.0.0.1:11112'
  exit_key = 'SHA256:<key of pacs-gateway>'
  sources = ['192.0.2.0/28']
```

On the **exit** device:

```toml
[doors]
  enabled = true

[[doors.exit]]
  # door CT to PACS, from the entry device ct-gateway
  target = '127.0.0.1:11112'
  entry_keys = ['SHA256:<key of ct-gateway>']
```

Procy shows the part that starts with `[[doors.entry]]` or `[[doors.exit]]`. Add the `[doors]` part above it yourself.

{{< hint type=caution >}}
**`[doors]` may appear only once in the file.** With a second one, the client can't read the file and doesn't start, and
the device stays offline until you correct the file on the device. Make sure that you can reach it without Procy. Put the
lines of further doors below the first ones.

A wrong value in the `[doors]` part doesn't stop the client. It then runs without any doors, and the door's status and the
client's log name the mistake.
{{< /hint >}}

### 5. Let the entry device listen

**Windows: open the firewall** on the entry device, for the door's port and the LAN machines only. In PowerShell as
Administrator:

```powershell
New-NetFirewallRule -DisplayName 'Procy door 11112' -Direction Inbound -Protocol TCP `
  -LocalPort 11112 -RemoteAddress 192.0.2.0/28 -Action Allow
```

**Linux:** if the entry device has a firewall, allow the same there.

**Linux with a port below 1024**, such as 104: the client doesn't run as root, so systemd has to allow it. Run
`sudo systemctl edit rport` and add:

```ini
[Service]
AmbientCapabilities=CAP_NET_BIND_SERVICE
```

Windows needs no such step. The exit device needs no open port, and the Procy server neither: doors also work when your
organization has [public ports](/docs/hosted/organizations/#public-ports) off.

### 6. Restart both clients

On Linux with systemd:

```shell
sudo systemctl restart rport
```

On Windows, in PowerShell as Administrator:

```powershell
Restart-Service rport
```

### 7. Check the door

1. The door's status in Procy is **listening**. If not, see [status](#status).
2. Connect the LAN machine to the entry device's address, here `192.0.2.20:11112`. To only test the port from a Windows
   machine among the allowed sources:

   ```powershell
   Test-NetConnection 192.0.2.20 -Port 11112
   ```

   This shows that the entry device answers, not that the target does.
3. Look at the connection in [tunnel activity](/docs/remote-access/tunnel-activity/). `allowed` means that the exit
   device reached the target.

## Status

The first one that applies is shown, with a detail that names the device or setting.

| Status | What to do |
| --- | --- |
| `listening` | Nothing. The entry device listens, and both configurations match. Procy doesn't test the target. |
| `disabled` | The door is turned off in Procy. Turn it on. |
| `entry_offline`, `exit_offline` | The device isn't connected to Procy. See [the client doesn't start](#the-client-doesnt-start). |
| `entry_needs_update`, `exit_needs_update` | Update the client on that device to 0.33.0 or later. If the detail says the server is being updated, just wait. |
| `entry_no_key`, `exit_no_key` | The client can't use its `device.key`. Its log says why, for example that other users can read the file. |
| `entry_not_configured`, `exit_not_configured` | That device's `rport.conf` doesn't match, or has a wrong value. Correct it, then restart the client. |
| `address_in_use` | Another program on the entry device uses the port. Stop it or choose another port. See below. |
| `error` | The entry device can't listen. The detail says why. See below. |

`listening` with a detail: `sources` on the entry device lets fewer machines in than the door does.

In a detail, settings are counted from 0: `doors.exit[1]` is the second `[[doors.exit]]`.

After you free a port that was in use, the client tries again within 5 minutes, or at once when you turn the door off
and on in Procy.

Details of `error`:

* `permission denied`: a [port below 1024](#5-let-the-entry-device-listen) on Linux.
* `cannot assign requested address`: the entry device doesn't have that IP address.
* `hasn't answered for this door yet`: wait a moment and look again.

### The client doesn't start

The client can't read its `rport.conf`, for example because `[doors]` appears twice. It names the line or the setting.

On Linux with systemd:

```shell
sudo journalctl -u rport -n 20
```

On Windows, start the client by hand in PowerShell as Administrator. It prints the mistake and ends:

```powershell
& 'C:\Program Files\rport\rport.exe' -c 'C:\Program Files\rport\rport.conf'
```

If it keeps running, the file is correct: stop it with Ctrl+C and run `Start-Service rport`.

## When a connection fails

The LAN machine only sees that the connection is closed or refused. The reason is in
[tunnel activity](/docs/remote-access/tunnel-activity/), in words, and in the logs of both clients. The API returns the
values in this table.

| What the LAN machine sees | Reason in tunnel activity | What happened |
| --- | --- | --- |
| Connection refused | no entry | The entry device isn't connected to Procy, or the door is off or not set up. |
| Connection closed | `source not allowed` | The address isn't an allowed source. These appear within about a minute, grouped. |
| Connection closed | `exit_offline` | The exit device isn't connected. |
| Connection closed | `exit_needs_update` | The exit device's client is too old, or the server was being updated. The door's status says which. |
| Connection closed | `exit_not_ready` | The exit device has doors off, or can't use its key. The door's status says which. |
| Connection closed | `unreachable` | The target refused the connection or didn't answer within 10 seconds. |
| Connection closed | `wrong_key` | `exit_key` on the entry device isn't the key of the exit device. |
| Connection closed | `not_configured` | The exit device has no `[[doors.exit]]` with this target and the entry device's key. |
| Connection closed | `door limit: …` | The door reached a [limit](#limits). |
| Connection closed | `the organization's transfer limit` | The organization reached its [transfer cap](/docs/hosted/billing-and-usage/). |

**The status is `listening`, but a machine is refused:** its address must be allowed in Procy **and** in `sources` on the
entry device. The status names the difference when `sources` is the narrower list.

## Change, turn off or delete a door

* **Turning a door off or deleting it** takes effect without a restart, and ends its open connections. Afterwards,
  remove a deleted door's lines from both devices.
* **Removing an allowed source** in Procy also takes effect without a restart, and ends that source's connections.
* **Adding an allowed source:** change it in Procy, copy the new `sources` line to the entry device and restart its
  client. If the entry device has no `sources` line, Procy's list alone applies.
* **Moving a device to another organization** isn't possible while a door uses it. Delete its doors first.
* **Changing an address or the target:** change it in Procy and on the devices, then restart the clients.

Changes are in the audit log as `client.door`, with the old and new values. Deleting a device from Procy deletes its
doors.

## Limits

| Limit | Value |
| --- | --- |
| Open connections per door | 100 |
| New connections per door | 20 a second, up to 100 at once |
| Doors per entry device | 50 |
| Time to set up a connection | 30 seconds |
| Idle time | no limit |

You can [change them](/docs/self-hosting/fine-tuning-the-server/#local-doors) on your own server, except the idle time.

* **An open connection ends when either device loses its connection to Procy**, for example when a client restarts. On
  hosted Procy, expect this at least once a day. The application has to connect again.
* There is no failover to a second entry or exit device.
* The bytes count as tunnel traffic of the entry device, once per door.

## API

Administrators manage doors. Users with the `tunnels` permission see the doors whose two devices they can access. The
examples use an [API token](/docs/api-and-cli/api-authentication/):

```bash
export PROCY=https://procy.sh/api/v1
export CREDS='you@example.com:<api-token>'

curl -s -u "$CREDS" -X POST "$PROCY/doors" -H 'Content-Type: application/json' --data-raw '{
  "name": "CT to PACS",
  "entry_client_id": "ct-gateway",
  "listen": "192.0.2.20:11112",
  "sources": ["192.0.2.0/28"],
  "exit_client_id": "pacs-gateway",
  "target": "127.0.0.1:11112"
}'
```

`entry_client_id` and `exit_client_id` are the devices' IDs, not their names. The answer has the door's `id`, the
`entry_config` and `exit_config` lines for the devices, both fingerprints, and `status` with `status_detail`.

* `GET /doors` lists the doors; `filter[client_id]` limits the list to one device. `GET /doors/{id}` returns one.
* `PUT /doors/{id}` replaces the **whole** door, so send every field. `"enabled": false` turns it off; without
  `enabled`, the door is turned on.
* `DELETE /doors/{id}` deletes it.

On a server with doors turned off, these routes answer `404`.
