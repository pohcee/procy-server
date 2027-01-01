---
title: "Direct connections"
weight: 28
slug: direct-connections
---
{{< toc >}}

{{< hint type=note >}}
**Beta.** Direct connections need version 0.52.0 or later of the Procy client on the device. `procy` on your computer needs
version 1.17.0. Version 0.53.0 of the client and 1.18.0 of `procy` are faster, and with that client the data of web pages can
go through Procy where there is no direct way.
{{< /hint >}}

With a direct connection, data goes straight between its two ends, encrypted from one to the other. This is also called
point to point. Procy only introduces the two to each other: it passes on a short request and its answer. **The data
itself doesn't go through Procy.** When both ends are in the same network, it doesn't leave that network, and the speed of the
internet line doesn't matter. See [when direct is faster](#how-fast-it-is).

This page is for administrators of an organization in Procy, and for the people who run the network at a site. Those will
find what they need under [what the network must allow](#what-the-network-must-allow).

## What can go directly

| Connection | Where you choose it | If there is no direct way |
| --- | --- | --- |
| [Between two devices](/docs/remote-access/tunnels-between-devices/) | in the tunnel, or in the [device profile](/docs/devices/device-profiles/#tunnels) it comes from | your choice: through Procy, or not at all |
| [From a computer with `procy`](/docs/remote-access/connecting-with-procy/#straight-to-the-device) | for the organization, or in the command | your choice, as above |
| [From web pages](#tunnels-from-web-pages) of your own application to a program on a device | in the tunnel; the application can allow less | your choice, as above |

There are three choices:

| Choice | In the API | What it does |
| --- | --- | --- |
| **Through the Procy server** | `relay` | As always. Works on every network that lets the devices reach Procy. This is the default. |
| **Directly when possible** | `direct_first` | Direct where the networks allow it, else through the Procy server. |
| **Only directly** | `direct` | Never through the Procy server. Where the networks don't allow a direct connection, there is none. |

With **Directly when possible**, the first connection may wait up to 4 seconds while it tries. If the device wasn't reached
directly lately, it waits one second only, and the attempt goes on in the background. See
[which devices can connect directly](#which-devices-can-connect-directly).

Either way, the data is encrypted from one end to the other: the Procy server passes on what it can't read.

With `procy`, these can go directly: `ssh`, `scp`, `rsync`, `sshfs`, `rdp`, `forward` and `connect`.

These stay on the Procy server: public ports, since they are ports of that server; the terminal, remote desktop and file
pages of the website; and `procy mount`, because the server signs in to the device for it.

**You set all of this in Procy, and nothing on the devices.** Changes reach a connected device within seconds, without a
restart.

## What the network must allow

Often there is nothing to change. Both ends ask a server on the internet for their outside address (this is called STUN) and
then send packets to each other from inside. Most routers let the answers in.

**Out**, from the network of each end:

| From | Destination | Port | Why |
| --- | --- | --- | --- |
| Device | `connect.procy.sh` | TCP 80 or 443 | The device's connection to Procy, see [network requirements](/docs/hosted/network-requirements/#devices-the-procy-client) |
| Computers and browsers | `procy.sh` | TCP 443 | The introduction |
| All of them | `us-central1.connect.procy.sh`, `us-east1.connect.procy.sh` | UDP 3478 | Learning the outside address (STUN) |
| All of them | any | UDP, any port | The direct connection itself |

These are the names of hosted Procy. For your own server, use the names in its [settings](#on-your-own-server). The fixed
addresses are under [network requirements](/docs/hosted/network-requirements/#if-your-firewall-allows-ip-addresses-only).

**In**, nothing, unless the routers are too strict. Some routers and firewalls use another outside port for every
destination (symmetric NAT), which is common in company networks. When both ends have such a router, or one has it and the
other lets only known senders in, they can't find each other. Then [forward one UDP port](#forward-a-port) to the device.

### Forward a port

One UDP port is enough for all direct connections of a device, of every kind. The rule on the router or firewall:

| Rule | Value |
| --- | --- |
| Protocol | UDP |
| Outside port | one port of your choice, such as 7651 |
| Forward to | the device's inside address, and a UDP port there that is free, such as 7651 |
| Allowed sources | any address, if people or browsers can be anywhere; else the addresses of the other ends |

Then tell Procy: open the device's page, tab **Tunnels**, card **Direct connections**, and choose **Set up** next to
**Forwarded UDP port**.

- **UDP port of the device**: the one that the rule leads to.
- **Port outside**: only if it is another one.
- **Public addresses of the site**: usually empty, since Procy finds the address itself. If the site has several internet
  lines or outside addresses, enter those that the port is forwarded from.

Saving ends the device's open direct connections; new ones use the port.

Mind these three on the network's side:

- **Give the device a fixed address** in its network, or the rule leads elsewhere one day.
- **The device's own firewall** must let the port in too:

  ```sh
  sudo ufw allow 7651/udp                                                         # Ubuntu, Debian with ufw
  sudo firewall-cmd --permanent --add-port=7651/udp && sudo firewall-cmd --reload # Red Hat and others with firewalld
  ```

  On Windows, in PowerShell as administrator:

  ```powershell
  New-NetFirewallRule -DisplayName 'Procy direct connections' -Direction Inbound -Action Allow `
    -Protocol UDP -LocalPort 7651 -Program 'C:\Program Files\rport\rport.exe'
  ```

- **What the device sends from that port** has to leave from the same outside address and port that are forwarded. Most
  routers do this by themselves. At a site with several outside addresses you may have to add an outgoing (source) NAT rule
  for the port.

Over IPv6 nothing is forwarded. If your firewall blocks incoming IPv6, you can open the same UDP port to the device.

### Several devices behind one router

Each device needs an outside port of its own. The port on the device can be the same:

| Outside | Forwarded to | In Procy, for that device |
| --- | --- | --- |
| `203.0.113.10`, UDP 7651 | `10.1.0.2`, UDP 7651 | UDP port 7651 |
| `203.0.113.10`, UDP 7652 | `10.1.0.3`, UDP 7651 | UDP port 7651, port outside 7652 |

### What the open port exposes

- **It answers only announced connections.** Each one must first be announced through Procy, which checks who asks. Anything
  else that arrives at the port gets no answer at all, so a port scan can't tell that something is there.
- **It leads only to what is set in Procy.** A web page reaches one program, a tunnel between devices its one target, and a
  person what their access allows. The device checks again what its own settings refuse.
- **All traffic is encrypted** between the two ends, and each checks the other's key.
- **It is no way to maintenance.** Nobody can sign in to the device or to Procy through the port. The connection that Procy
  itself uses for the device is another one, which the device opens from inside.
- **Logs** have no outside addresses, no tokens and none of the data.

## Between devices

Create or edit a [tunnel between devices](/docs/remote-access/tunnels-between-devices/#set-up-a-tunnel-between-devices), and
under **How the data goes** choose **Directly when possible** or **Only directly**. In a device profile, the choice is in
the tunnel's form and applies to the tunnel of every device. Both devices need the Procy client 0.52.0; with an older one,
**Directly when possible** goes through the Procy server, and **Only directly** shows that the device needs an update.

Everything else stays as it is: the allowed sources, the devices' keys, failover, limits and activity. The two devices also
keep their encrypted connection through Procy open as long as the direct one is used. It carries no data then, but when
it ends, for example because you turn the tunnel off, the direct connection ends too.

## People with procy

Under **Settings → Organization → Direct connections**, **People's connections** says how `procy` connects unless a command
says otherwise. See [straight to the device](/docs/remote-access/connecting-with-procy/#straight-to-the-device).

## Tunnels from web pages

Some web applications show or load data that is kept on a computer at a site. Usually that data takes a detour through a
server on the internet. With a tunnel from web pages, the application's pages in a person's browser exchange it straight with
one program on the device. The browser needs nothing installed; it may ask the person once whether the page may reach
devices on the local network.

You need to be an **administrator** in Procy, and the application must [support it](#for-developers).

1. **Once for the organization:** open **Settings → Organization → Direct connections**. Add the public key that the
   application signs with, and the addresses of its pages, such as `https://app.example.com`. The application's provider gives
   you both. The card also shows the **Address for the application** and the **STUN servers**, which the provider needs.
2. **For each device:** open **Tunnels**, choose **New tunnel**, and let it start from web pages. Choose the device, and enter
   a name and the **port** on which the program listens on the device. Under **How the data goes**, choose whether the data may go
   through Procy where there is no direct way.

Some applications do both steps themselves. Such an application sends you to Procy once, to a page that says what it asks for:
the addresses of its pages, the ports on devices, and whether data may go through Procy. After **Approve** it sets up its tunnels
to your devices, only to those ports, and you enter no keys. If there is an approval of the same application already, the page shows
what would change; approve that only if you expected it. Under **Settings → Organization → Direct connections** you can turn an
application off, or remove it with its tunnels. What it changes is in the audit log under its name.

The program must listen on the device itself (`127.0.0.1`), so the port isn't open in the device's network. It must listen
all the time, also while no page is connected: otherwise the check says that the program doesn't answer (`unavailable` with
the reason `program`). A device can have one tunnel from web pages, and up to 64 browsers can be connected to it at once. One
page can be connected to several devices, each with its own tunnel.

{{< hint type=important >}}
**Check the port.** Pages reach whatever program listens there. The program must check
[the first line](#the-first-line) of each connection, so that nothing else on the device can pretend to come from Procy. Don't
enter the port of a database, a file share or another program that wasn't made for this.
{{< /hint >}}

**Who gets in.** For each connection, the application signs a token for one browser and one device, which expires within
5 minutes. Procy's server and the device both check it with the public key, and the server lets only the pages that you
entered ask. Without a key, nobody gets in. What a person may see or do is up to the application.

**How the data goes** is the stricter of two choices: yours in the tunnel, and the application's in the token. Unless the
application allows the way through Procy, its data goes only directly. Data that goes through Procy counts as traffic of your
organization, and a device needs the Procy client 0.53.0 for it.

A token opens this one program and nothing else: no other port or device, and no maintenance access. If the device's
`rport.conf` has a `tunnel_allowed` list that leaves out the port, or refuses connections from the server, there is no tunnel.
Changes of the tunnel are in the audit log as `client.direct`, with the old and new values and who made them; those of the
keys and pages as `organization.direct`.

### The program's file

The Procy client writes a file, `program.json`, that tells the program what it needs. It is in the first of these folders that
is there or can be made; the tunnel's page shows which:

| | Linux | Windows |
| --- | --- | --- |
| First | `/var/lib/procy-direct` | `C:\Program Files\procy-direct` |
| Else | the folder `direct` in the client's data directory, usually `/var/lib/rport/direct` | the folder `direct` in the client's data directory |

```json
{"v": 1, "device": "…", "target": "127.0.0.1:8090", "fingerprint": "AB:CD:…", "secret": "…", "api": "http://127.0.0.1:7650"}
```

| Field | What it is |
| --- | --- |
| `device` | The device's ID, which tokens name |
| `target` | The address of the tunnel. A program that finds another address than its own there gets no connections |
| `fingerprint` | That of the device's key, which the application's pages check |
| `secret` | Proves to the program that a connection comes from the Procy client. It stays the same until the file is removed |
| `api` | Where programs on the device can list and close connections |

More fields may follow. The file is written whenever the tunnel changes, so read it again when the secret doesn't match.

**Who may read it.** The client's own user and administrators can. A program that runs as another user gets access through a
group, in one of two ways:

- **The folder has the group.** Whoever installs the program makes the folder beforehand, and nothing needs to be entered in
  Procy. On Linux, for a program in the group `example-app`:

  ```sh
  sudo install -d -o rport -g example-app -m 2750 /var/lib/procy-direct
  ```

  On Windows, in PowerShell as administrator:

  ```powershell
  New-Item -ItemType Directory 'C:\Program Files\procy-direct'
  icacls 'C:\Program Files\procy-direct' /grant 'example-app:(OI)(CI)RX'
  ```

- **The group is in the tunnel**, under **Group of the program**. On Linux, the client's user must be in that group, and the
  program needs a way into the folder.

Groups that everybody is in, such as `users`, `nogroup`, `Everyone` or `Domain Users`, are refused in the tunnel, and ignored on
the folder. The client uses the folder only if it belongs to the client's user or to root and others can't write to it.

### The first line

The program gets one TCP connection for each stream that a page opens. The Procy client **always sends one line first**, before
anything from the page:

```json
{"v":1,"secret":"…","connection":"0f62f9f1…","fingerprint":"AB:CD:…"}
```

It is JSON and ends with a newline. The program compares `secret` with the one in `program.json`, and closes the connection when
it is wrong or missing. `fingerprint` is that of the browser's key, the one that the application's token was signed for.
After the newline come the page's bytes.

**This line is part of the interface and stays.** Later versions may add fields to it, which programs must ignore, but won't
leave it out or change what these fields mean as long as `v` is 1.

## Which devices can connect directly

Procy remembers for each device that uses direct connections how well they work, and shows it with an icon next to the device's
status in the list of devices, in the list of tunnels and on the map:

| State | What it means |
| --- | --- |
| **Works directly** | Most others can connect to it directly |
| **Directly with some networks** | It depends on the network at the other end |
| **Goes through Procy** | It couldn't be reached directly lately, or its network or its client doesn't allow it |
| **Not checked lately** | Not known: the device is offline, or its last check is too old |

Hover over the icon to see why, and when it was checked and last reached directly. The device's page says it too. In the list of
devices you can filter by the state.

The state comes from checks when a device connects, is updated or gets another setting, and at least every hour after that; and
from real connections, tests and speed tests. A check counts for 3 hours and a failed connection for one hour, since networks
change. The state is only a hint that saves waiting: **Directly when possible** still tries the direct way each time, and **Only
directly** always does in full.

## Check and test

You find both on the device's page, tab **Tunnels**, card **Direct connections**, and on the page of a tunnel from web pages.

**Check now** asks the device what it can see: whether the STUN servers answer it, what kind of router it is behind, whether the
forwarded port is reached from outside, and whether the program takes connections. Procy also does this by itself about every
10 minutes for devices with a tunnel from web pages. A check never disturbs open connections.

| Result | What it means |
| --- | --- |
| **Ready** | Most browsers, computers and devices get through |
| **Depends on the network** | It depends on the network at the other end. A forwarded port solves it |
| **UDP is blocked at …** | The device got no answer over UDP from the internet. Others in the same network may still reach it |
| **The forwarded port isn't reached** | The rule on the router, or a firewall |
| **The program doesn't answer** | Nothing takes connections at the tunnel's port |
| **Not known**, **Not checked yet** | The check itself failed, or there was none yet. Try again |

The page also names a device that is offline, needs an update or doesn't allow direct connections.

**Test from this browser** makes a real direct connection from the browser that you sit at to the device, and closes it again. It
sends nothing to the program. This is the test to use: if it works from outside the site, the network is right. If it fails, it
says at which end UDP is blocked, as far as that can be told.

**Speed test**, next to it, measures how fast data goes between your browser and the device: first directly, then through Procy, in
both directions, some seconds each. So you see which way is faster from where you are. At most 50 MB in each direction go through
Procy and count as traffic. Your own network matters: at home the result is another one than in the office.

With `procy`, `procy --path direct forward DEVICE PORT` tries the same from your computer, and `procy direct check DEVICE` shows the
check.

### If it doesn't work

| What you see | Likely reason |
| --- | --- |
| It works in the site's network, but not from outside | A strict router or blocked UDP. [Forward a port](#forward-a-port) |
| The forwarded port isn't reached | The device's own firewall, a wrong outside port or address, or a missing outgoing rule |
| It works from some places only | The other network blocks UDP, for example in a hotel or a strict company network |
| A tunnel between devices goes "through the Procy server for now" | No direct way just now. It is tried again after 2 minutes |

A port scanner can't check the forwarded port, because it doesn't answer. To see whether packets arrive, run this on a Linux
device and send something from **outside** the network:

```sh
sudo tcpdump -n -i any udp port 7651          # on the device
echo test | nc -u -w1 203.0.113.10 7651       # outside
```

The packet must show up at the device. There is no answer, and that is right.

## What you see in Procy

- The **Tunnels** page lists tunnels from web pages with the others. Its **Map** draws direct connections as a line straight
  between the two ends.
- [Tunnel activity](/docs/remote-access/tunnel-activity/) says **Direct** for each connection of a tunnel between devices and of
  `procy` that went directly. The two ends report its bytes, and they don't count as traffic of your organization. Connections
  from web pages aren't listed there; the tunnel's page shows how many browsers are connected directly.

## How fast it is

Direct takes the shortest way, and that decides when it is faster:

- **Both ends in one network: direct, by far.** Data through Procy leaves the network over the internet line and comes back. At a
  site with 30 Mbit/s upload, that is at most about 4 MB/s, whatever the network inside can do. Directly, the same file goes at the
  speed of the network inside: over 100 MB/s from a browser in a network with 1 or 2.5 Gbit/s, on a computer that is fast enough.
- **You are somewhere else: about the same** when the upload of the site is the slowest part, because both ways need it.
- **Long or imperfect lines: usually direct.** It slows down less when packets get lost, see the table.
- **Both ends with fast lines, far apart, and no packet lost:** the way through Procy can be somewhat faster, because its server is
  on the way and answers sooner.

Direct data also never goes out of the cloud again. So it isn't traffic of your organization, and large files cost no data transfer
out of the cloud (egress).

Measured in a laboratory, one connection with version 0.53 and a server halfway between the ends, in MB/s **directly / through
Procy**:

| Line | Round trip | No packets lost | 1 in 10,000 lost | 1 in 1,000 lost |
| --- | --- | --- | --- | --- |
| 100 Mbit/s | < 1 ms | 11 / 12 | 11 / 12 | 11 / 12 |
| 100 Mbit/s | 30 ms | 11 / 12 | 11 / 11 | **11** / 3 |
| 100 Mbit/s | 80 ms | 11 / 11 | **11** / 9 | **10** / 1 |
| 1 Gbit/s | 30 ms | 23 / 25 | **36** / 14 | **23** / 4 |
| 1 Gbit/s | 80 ms | **22** / 14 | **25** / 6 | **16** / 1 |

- **Your lines are others.** Use the [speed test](#check-and-test) on the device's page, or copy a large file with
  `procy --path direct` and with `procy --path relay`.
- **On very fast networks the computers are the limit**, since a program encrypts each packet. One connection of `procy` or between
  two devices reached about 60 MB/s; browsers use several at once and reached about 150 MB/s.
- **Version 0.52 was much slower** directly over a distance. Update the Procy client on the device, and `procy`.
- **Making the connection** takes up to about a second longer than through the server.

## On your own server

Server 0.52.0 has direct connections. Unless all devices and people are in one network, it needs STUN servers in `rportd.conf`:

```toml
[direct]
  stun_listen = "0.0.0.0:3478"
  stun_servers = ["stun1.example.com:3478", "stun2.example.com:3478"]
```

- `stun_listen` makes this server a STUN server on that UDP address. Open the port in its firewall. STUN tells a computer its
  own outside address, and nothing else; it carries no data.
- `stun_servers` are those that devices, browsers and `procy` ask: usually this server's own name. Name two with different IP
  addresses if you can, or Procy can't tell how strict a device's router is. Other STUN servers work too.

In a cluster, `stun_servers` must be the same on every node. See also [upgrading to 0.52](/docs/self-hosting/postgres/#upgrading-to-052).

## For developers

The application signs the tokens, and its pages use a small JavaScript module without dependencies. The module, the format of the
tokens, the protocol and how an application asks to be approved and sets up its tunnels are described
[with the source code](https://github.com/pohcee/procy-server/blob/main/share/direct/PROTOCOL.md).

**The application decides with the token** whether data may go through Procy: with the claim `"path": "direct_first"` it may where
there is no direct way, and without it, it goes only directly. The page does nothing else for it. `client.way` says which way it is.

**Test before you rely on it.** `test()` in the module finds out from a person's browser whether a direct connection can be made,
so that the application can use another way when it can't. It needs a signed token, as a connection does, and doesn't open a stream
to the program. It answers with JSON such as

```json
{"ok": false, "reason": "no_direct_connection", "detail": "device_udp", "message": "…", "ms": 10480}
```

| `reason` | What it means |
| --- | --- |
| `no_direct_connection` | The networks don't allow it; `detail` says more, see below |
| `offline` | The device isn't connected to Procy |
| `not_set_up` | The device has no tunnel from web pages, or it is turned off |
| `update_needed` | The device's Procy client is too old |
| `refused_by_device` | The device's own `rport.conf` doesn't allow it |
| `unavailable` | Direct connections don't work on the device; its page in Procy says why |
| `refused` | The token isn't good |
| `relay_only` | The tunnel is set to go through the Procy server only |
| `wrong_device` | The answer came from another device than the application expected |
| `busy`, `rate_limited` | Too many connections or attempts. Try again later |
| `unsupported` | The browser can't make direct connections, or its settings turn them off |
| `signaling` | Procy's server couldn't be reached, or the page isn't one of the organization's: the browser keeps the server's refusal from such a page |

With `no_direct_connection`, `detail` says what is probably in the way, as far as that can be told: UDP is blocked at the browser's end
(`browser_udp`), at the device's (`device_udp`) or at both (`both_udp`), or the routers are too strict (`no_path`).

**From your application's server**, the [API](https://procy.sh/docs/api/) has the check of a device. It takes a user or an API token with the
**tunnels** permission:

```sh
curl -s -u "$CREDS" https://procy.sh/api/v1/clients/DEVICE_ID/direct/check           # the last one, at once
curl -s -u "$CREDS" -X POST https://procy.sh/api/v1/clients/DEVICE_ID/direct/check   # check now
```

The answer has `result` (`ready`, `depends`, `unavailable` or `unknown`), `reason` and `checked_at`. `unavailable` means that no
browser could get through, and `unknown` that the check itself failed. Administrators set tunnels with
`PUT /clients/{client_id}/direct`, and the organization's keys and pages with `PUT /organization/direct`.
