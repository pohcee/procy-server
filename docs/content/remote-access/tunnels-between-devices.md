---
title: "Tunnels between devices"
weight: 11
slug: tunnels-between-devices
aliases:
- /remote-access/local-doors/
---
{{< toc >}}

{{< hint type=note >}}
**Beta.** Tunnels between devices are new. With version 0.46.0 or later of the Procy client on both devices, and of the
Procy server if you host it yourself, you set them up in Procy alone. Clients from 0.33.0 on work too, but need
[lines in their `rport.conf`](#lines-in-rportconf).
{{< /hint >}}

A tunnel between devices lets a machine that can't run Procy, such as a warehouse terminal or a controller, reach **one** service at
another site. The machine connects to an address on a nearby device. The connection comes out at a second device, which
passes it on to the service.

```text
LAN machine ─────────▶ entry device ═════════▶ Procy ═════════▶ exit device ─────────▶ target
192.0.2.31             192.0.2.20:11112                                                127.0.0.1:11112
       not encrypted               encrypted from the entry               not encrypted
       by Procy                    device to the exit device              by Procy
```

| Name | What it is |
| --- | --- |
| **Entry device** | the device where the tunnel starts: it listens for the LAN machines |
| **Exit device** | the device that connects to the target |
| **Target** | the one `host:port` that the tunnel leads to, as seen from the exit device |
| **Allowed sources** | the addresses of the LAN machines that may use the tunnel |

The LAN machine needs no software, VPN or password. You only give it another address to connect to. A tunnel between
devices carries any TCP protocol unchanged, and TCP only. Both devices must be in the same organization.

`rport.conf`, `rportd.conf` and the API call these tunnels *doors*: `[doors]`, `[[doors.entry]]`, `/doors`.

To reach a device from your own computer, use a [tunnel to a device](/docs/remote-access/managing-tunnels/) or
[`procy`](/docs/remote-access/connecting-with-procy/) instead. For a worked example, read this page first, then
[An application through a tunnel](/docs/remote-access/tcp-tunnel/).

## What is encrypted

Procy servers relay this traffic encrypted and don't see its contents. With [How the data goes](#how-the-data-goes) it can
also go straight from device to device, encrypted in the same way. Procy doesn't encrypt the two other parts of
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

The server does see which tunnel is used, the source address, the times and the number of bytes.

### What this doesn't cover

A tunnel between devices protects the traffic that goes through it. It doesn't close the other ways into the two
devices. Someone who controls the Procy server, or an administrator's account, could use these:

* **Commands, scripts and file reception**, where they are on. They run as the same user as the client, so they could
  read the device's key or change its configuration.
* **Saved sign-ins.** An SSH or Windows sign-in saved in Procy, or used through it, opens the device itself.
* **Tunnels to the device and other connections** to the same target, if the device accepts them.
* **Client updates** that come through Procy.
* **The tunnel itself.** Procy tells the devices where a tunnel leads. Whoever controls Procy could change its target,
  or lead it to another device.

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

   Change these sections where they already exist in the file; a section may appear only once. Tunnels between devices
   keep working with all of these off. The terminal, remote desktop, drives, tunnels to the device and `procy` don't.
2. Fix the tunnel in the file: put `from_server = false` under `[doors]`, and add the tunnel's
   [lines](#lines-in-rportconf). Procy can then neither open another tunnel between devices there nor lead this one
   somewhere else. With commands or connections off, as above, `false` is the default.
3. If you keep connections on, set `tunnel_allowed` to a list that leaves out the tunnel's target. It doesn't apply
   to tunnels that have lines.
4. Delete the device's saved sign-ins from Procy.
5. Read the device keys on the devices themselves, as in [read the device keys](#read-the-device-keys).
6. Install client updates on the device itself.

## Set up a tunnel between devices

{{< anchor "set-up-a-door" "1-prepare-the-server-and-the-devices" >}}

You need to be an **administrator** in Procy. You enter the tunnel once, in Procy, and Procy sets it up on both devices.
There is nothing to edit or restart on them.

The examples use an entry device `warehouse-gateway` with the address `192.0.2.20`, LAN machines in `192.0.2.0/28`,
and an exit device `erp-gateway` that runs on the target machine.

### 1. Update both clients

[Update the client](/docs/devices/client-pairing/#updating-clients) on both devices to 0.46.0 or later. There is nothing
to turn on. If you can't update a device, or its `rport.conf` turns commands or connections from Procy off, it needs
[lines in its `rport.conf`](#lines-in-rportconf); the tunnel's page in Procy says so.

### 2. Create the tunnel in Procy

{{< anchor "2-create-the-door-in-procy" >}}

Open **Tunnels**, choose **New tunnel**, and let it start at an address on a device. Enter:

* **Name**: 1 to 100 characters.
* **Entry device**, **address** and **port**: one of the device's own IP addresses and a free port, for example
  `192.0.2.20` and `11112`. Names aren't accepted here.
* **Allowed sources**: at least one address or network, for example `192.0.2.31` or `192.0.2.0/28`. For a tunnel that
  listens on `127.0.0.1`, use `127.0.0.1`. Networks wider than `/8` (IPv4) or `/32` (IPv6) are refused.
* **Exit device**, **target** and **port**: for example `127.0.0.1` and `11112`. A host name is allowed as the target;
  the exit device looks it up. If the exit device has a `tunnel_allowed` list in its `rport.conf`, it must allow the
  target.

In the API and in `rport.conf`, the address and the port are one value, with IPv6 addresses in brackets:
`[2001:db8::20]:11112`.

* **How the data goes**: through the Procy server, unless you choose something else. See [below](#how-the-data-goes).

The devices take the tunnel within seconds. You can also create it [through the API](#api).

If many devices need the same tunnel, set it up once in a [device profile](/docs/devices/device-profiles/#tunnels): Procy
then creates one for each of its devices, also for those that join later.

### 3. Let the entry device listen

{{< anchor "5-let-the-entry-device-listen" >}}

The operating system of the entry device may still stop the LAN machines. If you can run commands on the device through
Procy, you can do this step from there.

**Windows: open the firewall** on the entry device, for the tunnel's port and the LAN machines only. In PowerShell as
Administrator:

```powershell
New-NetFirewallRule -DisplayName 'Procy tunnel 11112' -Direction Inbound -Protocol TCP `
  -LocalPort 11112 -RemoteAddress 192.0.2.0/28 -Action Allow
```

**Linux:** if the entry device has a firewall, allow the same there.

**Linux with a port below 1024**, such as 515: the client doesn't run as root, so systemd has to allow it. Run
`sudo systemctl edit rport` and add:

```ini
[Service]
AmbientCapabilities=CAP_NET_BIND_SERVICE
```

Then restart the client: `sudo systemctl restart rport`. Windows needs no such step.

The exit device needs no open port, and the Procy server neither: tunnels between devices also work when your
organization has [public ports](/docs/hosted/organizations/#public-ports) off.

### 4. Check the tunnel

{{< anchor "7-check-the-door" "7-check-the-tunnel" >}}

1. The tunnel's status in Procy is **listening**. If not, see [status](#status).
2. Connect the LAN machine to the entry device's address, here `192.0.2.20:11112`. To only test the port from a Windows
   machine among the allowed sources:

   ```powershell
   Test-NetConnection 192.0.2.20 -Port 11112
   ```

   This shows that the entry device answers, not that the target does.
3. Look at the connection in [tunnel activity](/docs/remote-access/tunnel-activity/). `allowed` means that the exit
   device reached the target.

## How the data goes

The data of a tunnel can go straight from the entry device to the exit device, without the Procy server in between. That is
often faster, and it doesn't count as traffic of your organization. Choose it in the tunnel's form:

| Choice | What it does |
| --- | --- |
| **Through the Procy server** | As always. Works on every network that lets the devices reach Procy. |
| **Directly when possible** | Direct where the two networks allow it, else through the Procy server. |
| **Only directly** | Never through the Procy server. Where the networks don't allow it, connections are refused. |

Both devices need the Procy client 0.52.0, and the server too if you host it yourself. Nothing is set on the devices. The first
connection takes a moment longer while the two find each other: with **Directly when possible** at most 4 seconds, after which it
goes through the server. If there was no direct way, the next try is after 2 minutes. An open connection stays on the way it
started on; when a direct one breaks, the application has to connect again.

The tunnel's page and the **Map** show how many of the open connections are direct. What the networks have to allow, and how to
check it, is under [direct connections](/docs/devices/direct-connections/).

## Lines in rport.conf

Skip this section when the tunnel's page in Procy asks for nothing on the devices. A device needs a few lines for each
of its tunnels when:

* its client is older than 0.46.0 and can't be updated;
* its `rport.conf` has `[remote-commands] enabled = false` or `[connections] accept_from_server = false`. It then takes
  no tunnels between devices from Procy, unless you add `from_server = true` under `[doors]`;
* its `rport.conf` allows only chosen commands, with an `allow`, `deny` or `order` of its own under `[remote-commands]`,
  and scripts are off. The same applies then;
* you want to fix its tunnels in the file, so that Procy can't change them. Add `from_server = false` under `[doors]`:

  ```toml
  [doors]
    from_server = false
  ```

Such a device uses only the tunnels that are both in its lines and in Procy. The tunnel's other device doesn't need
lines just because this one has them. The tunnel's page shows the lines for each device that needs them, filled in.

When a client is updated to 0.46.0 or later and takes its tunnels from Procy, you can leave its lines where they are.
The settings in Procy then take priority, with two exceptions: `sources` in the lines still lets only those machines in, and the
targets in `[[doors.exit]]` stay allowed even if `tunnel_allowed` leaves them out.

### Read the device keys

{{< anchor "3-read-both-device-keys" >}}

Each device has its own key. The lines from Procy already contain the fingerprint of the other device's key. Compare it
with the one that the other device prints, so that you don't have to rely on the server for it.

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

### Add the lines

{{< anchor "4-add-the-lines-on-each-device" >}}

Edit `/etc/rport/rport.conf` on Linux. On Windows, open the file from PowerShell as Administrator:

```powershell
notepad 'C:\Program Files\rport\rport.conf'
```

On the **entry** device, add at the end of the file:

```toml
[[doors.entry]]
  # tunnel Warehouse to ERP, to the exit device erp-gateway
  listen = '192.0.2.20:11112'
  target = '127.0.0.1:11112'
  exit_key = 'SHA256:<key of erp-gateway>'
  sources = ['192.0.2.0/28']
```

On the **exit** device:

```toml
[[doors.exit]]
  # tunnel Warehouse to ERP, from the entry device warehouse-gateway
  target = '127.0.0.1:11112'
  entry_keys = ['SHA256:<key of warehouse-gateway>']
```

The lines are enough: they turn tunnels between devices on for this client. Add the lines of further tunnels below them.

A wrong value in these lines doesn't stop the client. It then runs without any tunnels between devices, and the tunnel's
status and the client's log name the mistake.

#### Clients of version 0.33.0

A client of 0.33.0 uses the lines only with this section above them:

```toml
[doors]
  enabled = true
```

**`[doors]` may appear only once in the file.** With a second one, the client can't read the file and doesn't start, and
the device stays offline until you correct the file on the device. Later versions keep working with the section. There,
`enabled = false` turns all tunnels between devices off on this device, whatever lines the file has.

### Restart the client

{{< anchor "6-restart-both-clients" >}}

On Linux with systemd:

```shell
sudo systemctl restart rport
```

On Windows, in PowerShell as Administrator:

```powershell
Restart-Service rport
```

## Status

The first one that applies is shown, with a detail that names the device or setting.

| Status | What to do |
| --- | --- |
| `listening` | Nothing. The entry device listens, and the exit device lets it in. Procy doesn't test the target. |
| `degraded` | A tunnel with [several devices](#failover-several-entry-or-exit-devices) works, but at least one of its devices doesn't. The detail, and the state of each device, say which. |
| `disabled` | The tunnel is turned off in Procy. Turn it on. |
| `entry_offline`, `exit_offline` | The device isn't connected to Procy. See [the client doesn't start](#the-client-doesnt-start). |
| `entry_needs_update`, `exit_needs_update` | Update the client on that device to 0.33.0 or later. If the detail says the server is being updated, just wait. |
| `entry_no_key`, `exit_no_key` | The client can't use its `device.key`. Its log says why, for example that other users can read the file. |
| `entry_not_configured`, `exit_not_configured` | The device doesn't take the tunnel from Procy, and its `rport.conf` lacks [the lines](#lines-in-rportconf), doesn't match, or has a wrong value. Or `tunnel_allowed` on the exit device doesn't allow the target. The detail says which. Update the client or correct the file, then restart the client. |
| `address_in_use` | Another program on the entry device uses the port. Stop it or choose another port. See below. |
| `error` | The entry device can't listen. The detail says why. See below. |

`listening` with a detail: `sources` on the entry device lets fewer machines in than the tunnel does.

For a target that is a host name, the status doesn't check `tunnel_allowed`. Connections that it doesn't allow fail with
`not_configured`.

In a detail, settings are counted from 0: `doors.exit[1]` is the second `[[doors.exit]]`.

After you free a port that was in use, the client tries again within 5 minutes, or at once when you turn the tunnel off
and on in Procy.

Details of `error`:

* `permission denied`: a [port below 1024](#3-let-the-entry-device-listen) on Linux.
* `cannot assign requested address`: the entry device doesn't have that IP address.
* `hasn't answered for this tunnel yet`: wait a moment and look again.
* `couldn't ask the node of the entry device`: the server is being updated, or whoever runs it has to look at its log.

### The client doesn't start

The client can't read its `rport.conf`, for example because a section such as `[doors]` appears twice. It names the line or the setting.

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
| Connection refused | no entry | The entry device isn't connected to Procy, or the tunnel is off or not set up. |
| Connection closed | `source not allowed` | The address isn't an allowed source. These appear within about a minute, grouped. |
| Connection closed | `exit_offline` | The exit device isn't connected. |
| Connection closed | `exit_needs_update` | The exit device's client is too old, or the server was being updated. The tunnel's status says which. |
| Connection closed | `exit_not_ready` | The exit device takes no tunnels from Procy and has no lines, or can't use its key. The tunnel's status says which. |
| Connection closed | `unreachable` | The target refused the connection or didn't answer within 10 seconds. |
| Connection closed | `wrong_key` | The exit device's key isn't the one that the entry device expects: from `exit_key` in its lines, or from Procy. |
| Connection closed | `exit_unknown` | The entry device asked for an exit device that the tunnel doesn't have (any more). |
| Connection closed | `not_configured` | `tunnel_allowed` or the `[[doors.exit]]` lines of the exit device don't allow this target for the entry device. |
| Connection closed | `no_direct_connection` | The tunnel goes [only directly](#how-the-data-goes), and the two networks don't allow it. See [direct connections](/docs/devices/direct-connections/#what-the-network-must-allow). |
| Connection closed | `door limit: …` | The tunnel reached a [limit](#limits). |
| Connection closed | `the organization's transfer limit` | The organization reached its [transfer cap](/docs/hosted/billing-and-usage/). |

**The status is `listening`, but a machine is refused:** its address must be allowed in Procy **and**, if the entry
device has lines, in their `sources`. The status names the difference when `sources` is the narrower list.

## Change, turn off or delete a tunnel

{{< anchor "change-turn-off-or-delete-a-door" >}}

Changes in Procy take effect within seconds, without a restart:

* **Turning a tunnel off, deleting it, or changing its address, target or devices** ends its open connections.
* **Removing an allowed source** ends that source's connections.
* **On a device with [lines](#lines-in-rportconf)**, change the lines too, and restart its client: for another address
  or target, and for a new allowed source if the lines have `sources`. Remove a deleted tunnel's lines.
* **On Windows**, change the entry device's firewall rule for another port or a new allowed source.
* **Moving a device to another organization** isn't possible while a tunnel between devices uses it.
  Delete those tunnels first, or take the device out of the [device profile](/docs/devices/device-profiles/#tunnels) they
  come from.

Changes are in the audit log as `client.door`, with the old and new values. Deleting a device from Procy deletes the
tunnels between devices of which it is the only entry device or the only exit device. From a tunnel that has others of
its role, it is only removed; when it was the first, the next one takes its place. The dialog lists both before you
confirm, and the audit log has each change.

With `purge_disconnected_clients` on, a device that is an entry or exit device of a tunnel is never purged for being
offline longer than `keep_disconnected_clients`: it stays in the device list until you delete it. While it is offline
that long, it doesn't count against an organization's device limit on a Postgres cluster, and when it connects again
it is admitted as a new device: an organization at its device limit refuses it. Mind this for a standby exit device
that is off for long: leave room under the limit for it, or delete devices you no longer use.

A tunnel that comes from a [device profile](/docs/devices/device-profiles/#tunnels) says so on its page. Change or remove it
in the profile.

## Failover: several entry or exit devices

{{< hint type=important >}}
**New connections continue, open ones drop.** When a device of a tunnel fails, the connections open through it end.
The LAN machine's application has to connect again; its new connection goes through a device that works. Procy never
sends a byte twice: a connection that moves to another exit device hasn't sent anything yet.
{{< /hint >}}

A tunnel can have up to 8 entry devices and up to 8 exit devices. It needs version 0.36.0 or later of the client on
every device, and of the server if you host it yourself. An older entry device still works, but only through the
first exit device: the tunnel's status is then `degraded` and names it.

### Several exit devices

The entry device tries the exit devices in the order of the tunnel. It moves to the next one when an exit device
isn't connected, refuses, can't reach the target, or doesn't answer within 12 seconds. An exit device that failed is
tried last for a while (from 5 seconds up to a minute), so new connections don't wait for it each time. While an exit
device leaves a connection unanswered for more than 3 seconds, new connections try the others first.

Measured in a test: when the first exit device stops, or its target refuses, new connections don't notice. When its
target or its connection to Procy goes silent, the connections that already wait for it take about 10 seconds longer,
and new ones go to the next exit device after 3 seconds. No connection failed in either case.

When all fail, a new connection waits while the outage is young: the entry device tries again for up to 30 seconds. An
exit device that has been down for longer than `reconnect_grace` (30 seconds) gets one try per connection, and the
connection is then closed at once, as without failover. At most as many connections of a tunnel as its limit of open
connections (100) wait at a time; more are refused at once, and the activity shows them as refused.

To take an exit device out of a tunnel, remove it in Procy. The entry devices stop using it at once, even while their
lines still have its key; take the key out there later.

In the examples below, an older application on the LAN reaches a database on port 5432 through two exit devices at
the database's site. Add both exit devices to the tunnel in Procy; that is all.

Only on devices with [lines](#lines-in-rportconf), each exit device needs the target and the keys of **all** entry
devices, and each entry device lists all exit devices' keys: `exit_key` for the first, `exit_keys` for the others. The
lines Procy shows for each device have them.

```toml
[[doors.entry]]
  listen    = '192.0.2.20:5432'
  target    = '127.0.0.1:5432'
  exit_key  = 'SHA256:…'                # the first exit device
  exit_keys = ['SHA256:…']              # the others, in order
  sources   = ['192.0.2.0/28']
```

### Several entry devices

The LAN machines connect to one address. Something at the site must move that address to an entry device that
works. Procy doesn't move addresses; it tells the tool that does whether the entry device is ready:

```shell
rport --doors-health -c /etc/rport/rport.conf
```

It prints `ok` and exits with 0 when the client runs, is connected to Procy, and listens on its tunnels' addresses;
otherwise it writes the reason to standard error and exits with 1. For 10 seconds after its connection to Procy
closed, it still exits with 0 while the client keeps the addresses: when Procy restarts, every entry device loses it
at once, and the address shouldn't move.

When a tunnel has several entry devices, each client listens on the address as soon as the address moves to its device. If an
entry device has any tunnel with such a shared address, only those tunnels count for the check. On a device with
[lines](#lines-in-rportconf), the entry says so with `shared_address = true`:

```toml
[[doors.entry]]
  listen         = '192.0.2.20:5432'   # the shared address
  target         = '127.0.0.1:5432'
  exit_key       = 'SHA256:…'
  shared_address = true
```

#### Linux: keepalived

On two Linux entry devices with [keepalived](https://www.keepalived.org/), on the same network as the LAN machines,
use the same `/etc/keepalived/keepalived.conf` on both:

```text
global_defs {
  enable_script_security
  script_user root
}

vrrp_script procy_tunnels {
  script "/usr/local/bin/rport --doors-health -c /etc/rport/rport.conf"
  interval 2
  fall 2
  rise 2
  weight -50
}

vrrp_instance procy {
  state BACKUP
  interface eth0
  virtual_router_id 51
  priority 100
  advert_int 1
  virtual_ipaddress {
    192.0.2.20/24
  }
  track_script {
    procy_tunnels
  }
}
```

Use the paths, the interface and a free `virtual_router_id` of your network. `rport --doors-health` reads the client's
data directory from the `rport.conf` that `-c` names. keepalived runs the check only if the `rport` program belongs to
root and nobody else can change it, as the installer leaves it.

How this behaves, as measured in a test with this configuration:

* The device that holds the address and stops working loses its priority, and the other one takes the address: new
  connections fail for 6 to 10 seconds when the client stops, about 4 seconds when the whole device hangs or goes off,
  and about 20 seconds when its connection to Procy stops answering without closing (15 seconds to notice, then the move).
* When it works again, it doesn't take the address back: both have the same priority, so the address moves only when
  the device that has it fails. Open connections aren't cut a second time.
* The exception is a device that froze as a whole and goes on later, such as a paused virtual machine: it still believes
  that it has the address. If its own IP address is the higher of the two, it takes the shared address back, and open
  connections end again.
* When only the client freezes and the device goes on, new connections hang for up to 20 seconds before the address moves.
* When both devices lose Procy at once, for example while Procy restarts, the check stays good for 10 seconds, so the
  address stays where it is. New connections wait meanwhile and then go on (up to about 8 seconds in the test, none
  failed). If Procy is away longer, both lose priority, and the address goes to the one that is back first; connections
  that waited at the other device fail.

#### Windows

Nothing on Windows needs SSH for this. Choose one of these:

* **Two small Linux entry devices** (virtual machines are enough) with keepalived as above, next to the Windows
  machines. The exit devices can be Windows.
* **A Windows failover cluster**: add the Procy client (`rport` service) as a *Generic Service* role, with a *client
  access point* that has the shared address. The cluster moves the address and starts the service on the other node.
  Add both nodes to the tunnel as entry devices.
* **An application that knows two destinations**: give each entry device its own address and tunnel, and enter both
  addresses in the application.

### Restarts and updates of Procy

A client keeps its tunnels' addresses for 30 seconds after it loses its connection to Procy. It accepts new
connections meanwhile and serves them as soon as it is connected again; connections open at that moment end. Set
`reconnect_grace` under `[doors]` (`0s` to `5m`; `0s` stops listening at once, as before).

The client reads nothing from a connection it holds, so it doesn't notice when the application gives up on it
meanwhile: such a connection still takes one of the tunnel's places for waiting connections, and when the client is
connected again it is set up through an exit device like the others, so the target may see a connection that ends at
once without data.

On an entry device of a tunnel with several exit devices or a shared address, a connection to Procy from which nothing
arrives for 15 seconds is closed, and the client connects again. Any data counts, so a busy, slow link isn't cut. Other
devices keep the client's own `keep_alive` timing.

## Limits

| Limit | Value |
| --- | --- |
| Open connections per tunnel | 100 |
| New connections per tunnel | 20 a second, up to 100 at once |
| Tunnels per entry device | 50 |
| Time to set up a connection | 30 seconds |
| Idle time | no limit |

You can [change them](/docs/self-hosting/fine-tuning-the-server/#tunnels-between-devices) on your own server, except the idle time.

* **An open connection ends when either device loses its connection to Procy**, for example when a client restarts. On
  hosted Procy, expect this at least once a day. The application has to connect again. With
  [failover](#failover-several-entry-or-exit-devices), its new connection works at once.
* A tunnel has at most 8 entry devices and 8 exit devices.
* The bytes count as tunnel traffic of the entry device that took the connection, once per connection. Those of
  [direct](#how-the-data-goes) connections don't count.

## API

In the API, a tunnel between devices is a *door*. Administrators manage them. Users with the `tunnels` permission see those
whose devices they can all access. The examples use an [API token](/docs/api-and-cli/api-authentication/):

```bash
export PROCY=https://procy.sh/api/v1
export CREDS='you@example.com:<api-token>'

curl -s -u "$CREDS" -X POST "$PROCY/doors" -H 'Content-Type: application/json' --data-raw '{
  "name": "Warehouse to ERP",
  "entry_client_id": "warehouse-gateway",
  "listen": "192.0.2.20:11112",
  "sources": ["192.0.2.0/28"],
  "exit_client_id": "erp-gateway",
  "target": "127.0.0.1:11112"
}'
```

`entry_client_id` and `exit_client_id` are the devices' IDs, not their names. The answer has the tunnel's `id`, the
`entry_config` and `exit_config` lines for devices that need them, both fingerprints, and `status` with `status_detail`.
In `devices`, `from_server` says for each device whether Procy sets the tunnel up on it: `on`, `off` (its `rport.conf`
doesn't allow it) or `needs_update` (its client is older than 0.46.0).

* `GET /doors` lists them; `filter[client_id]` limits the list to one device. `GET /doors/{id}` returns one.
* `PUT /doors/{id}` replaces the **whole** tunnel, so send every field. `"enabled": false` turns it off; without
  `enabled`, the tunnel is turned on.
* `path` says [how the data goes](#how-the-data-goes): `relay` (the default), `direct_first` or `direct`. Left out of a `PUT`, it
  stays as it is. `open_direct` in the answer is how many of the open connections are direct.
* `DELETE /doors/{id}` deletes it.
* For [failover](#failover-several-entry-or-exit-devices), send `entry_client_ids` and `exit_client_ids` with all the
  devices, in order, instead of `entry_client_id` and `exit_client_id`. The answer has both lists and `devices`, the
  state and lines of each device. A `PUT` without the lists keeps the other devices, as long as the first stays.

On a server that has tunnels between devices [turned off](/docs/self-hosting/fine-tuning-the-server/#tunnels-between-devices),
these routes answer `404`.
