---
title: "Direct connections"
weight: 28
slug: direct-connections
---
{{< toc >}}

{{< hint type=note >}}
**Beta.** Direct connections need version 0.52.0 or later of the Procy client.
{{< /hint >}}

This page is for the IT and network administrators of a site where a web application uses direct connections. It
explains what they are, what to allow in the firewall, and what that opens.

## What they are for

Some web applications show or load data that is kept on a computer at your site: the **device**. Without a direct
connection, that data takes a detour through a server on the internet. With one, a person's browser and the device
exchange it straight with each other, encrypted from end to end. When both are in the same network, the data stays in it.
A browser may then ask the person once whether the page may reach devices on the local network.

Procy is the software on the device that makes this possible. Its server only introduces the browser and the device to each
other: it passes on one short request and its answer. **The data itself never goes through Procy.**

When the two can't reach each other directly, there is no direct connection, and the browser learns that after
10 to 12 seconds. The application then uses its other way, if it has one. Ask its provider what that is.

## Do you need to change anything?

Often not. Browser and device both ask a server on the internet for their outside address (this is called STUN), and
then send packets to each other from inside. Most routers let the answers in, so nothing has to be opened.

This doesn't work when the router or firewall uses **another outside port for every destination** (also called
symmetric NAT), which is common in company networks. Then forward one port to the device, as described below.

## What the firewall must let through

**Out**, from the device and from the browsers:

| From | Destination | Port | Why |
| --- | --- | --- | --- |
| Device | `connect.procy.sh` | TCP 80 or 443 | The device's connection to Procy, see [network requirements](/docs/hosted/network-requirements/#devices-the-procy-client) |
| Browsers | `procy.sh` | TCP 443 | The introduction |
| Device and browsers | the STUN servers in the device's settings | UDP, usually 3478 | Learning the outside address |
| Device and browsers | any | UDP, any port | The direct connection itself |

**In**, only if you forward a port:

| Rule | Value |
| --- | --- |
| Protocol | UDP |
| Outside port | one port of your choice, such as 7651 |
| Forward to | the device's inside address, its `udp_port` |
| Allowed sources | any address: people's browsers can be anywhere |

- The device's own firewall must let the port in too, see the [examples](#examples).
- The rule must also cover what the device **sends** from that port: it has to leave from the same outside address and
  port that are forwarded. Most routers do this by themselves for a forwarded port. At a site with several outside
  addresses you may have to set it explicitly, as an outgoing (source) NAT rule for this port.
- Over IPv6 nothing is forwarded. If your firewall blocks incoming IPv6, you can open the same UDP port to the device.

## What the open port exposes

- **It answers only announced connections.** A connection must first be announced through Procy, with a pass that the
  application signed for one browser and this one device, and that expires within minutes. Anything else that arrives at
  the port gets no answer at all, so a port scan can't tell that something is there.
- **It leads to one program only.** The device's settings name the one local program that browsers reach. Neither a
  browser, nor the application's pass, nor Procy's server can choose another program, port or computer.
- **It gives no maintenance access.** Remote access to the device with Procy uses another connection, which the device
  opens from inside. Direct connections run as a process of their own.
- **All traffic is encrypted** between browser and device, and each checks the other's key.
- **Logs** have no addresses of browsers, no passes and none of the data.

What a person may see or do is up to the application, as without a direct connection.

## The settings

They are in the `[direct]` section of the client's configuration file: `/etc/rport/rport.conf` on Linux,
`C:\Program Files\rport\rport.conf` on Windows. The application's provider gives you `target`, `keys` and `stun`.

| Setting | Default | What it does |
| --- | --- | --- |
| `enabled` | `false` | Turns direct connections on |
| `target` | none, needed | The program on the device that browsers reach. An address on the device itself, such as `127.0.0.1:8090` |
| `keys` | none, needed | The application's public keys, as `'ID:KEY'`. The device lets nobody in without a pass signed with one of them |
| `stun` | none | Servers that tell the device its outside address, as `'NAME:PORT'` |
| `udp_port` | any free port | The device's port that you forward to. Not set: nothing needs to be forwarded |
| `outside_port` | same as `udp_port` | The forwarded port on the outside, if it is another one |
| `outside_addresses` | what the STUN server sees | Your outside IP addresses that the port is forwarded from |
| `program_group` | none | The group that the program runs in, see [below](#the-programs-access). On Windows also a user |
| `max_browsers` | `16` | The most browsers connected at once |
| `idle` | `'15m'` | How long a connection that isn't used stays open |
| `listen` | `'127.0.0.1:7650'` | Where programs on the device ask about connections. Only an address on the device itself |
| `dir` | the folder `direct` in `data_dir` | Holds the device's key and `program.json`, which tells the program its address and secret |

Restart the client after a change. A mistake in the section turns direct connections off, and the client's log says
what is wrong. Everything else keeps working.

**Several outside addresses or internet lines:** list every address that the port is forwarded from in
`outside_addresses`. Without it, the device names only the one that it uses to go out, which can be another one than the
forwarded one.

### The program's access

The program on the device reads its address and secret from `program.json`. Administrators can read the file. A program
that runs as another user gets access with `program_group`. On Linux the client's own folder is closed to others, so give
the files a folder of their own, here for a program in the group `example-app`:

```sh
sudo usermod -aG example-app rport
sudo install -d -o rport -g example-app -m 750 /var/lib/procy-direct
```

```toml
  dir = '/var/lib/procy-direct'
  program_group = 'example-app'
```

## Examples

### Linux

In `/etc/rport/rport.conf`:

```toml
[direct]
  enabled = true
  target = '127.0.0.1:8090'
  keys = ['2026-a:11qYAYKxCrfVS_7TyWQHOg7hcvPapiMlrwIaaPcHURo']
  stun = ['stun.example.com:3478']
  udp_port = 7651
  outside_addresses = ['203.0.113.10']
```

Then open the port on the device and restart the client:

```sh
sudo ufw allow 7651/udp                                                         # Ubuntu, Debian with ufw
sudo firewall-cmd --permanent --add-port=7651/udp && sudo firewall-cmd --reload # Red Hat and others with firewalld
sudo systemctl restart rport
```

### Windows

The same section goes into `C:\Program Files\rport\rport.conf`. Then, in PowerShell as administrator:

```powershell
New-NetFirewallRule -DisplayName 'Direct connections' -Direction Inbound -Action Allow `
  -Protocol UDP -LocalPort 7651 -Program 'C:\Program Files\rport\rport.exe'
Restart-Service rport
```

### Two devices behind one router

Each device needs an outside port of its own. The port on the device can be the same:

| Outside | Forwarded to | Settings of that device |
| --- | --- | --- |
| `203.0.113.10`, UDP 7651 | `10.1.0.2`, UDP 7651 | `udp_port = 7651` |
| `203.0.113.10`, UDP 7652 | `10.1.0.3`, UDP 7651 | `udp_port = 7651` and `outside_port = 7652` |

The application says which device a browser is to reach. One page can be connected to several at once.

## Check that it works

**1. The client.** After a restart, its log (`/var/log/rport/rport.log`, `C:\Program Files\rport\rport.log`) has a line
with `direct:` and `msg=ready`. If it says `Direct connections are off`, the reason is next to it.

**2. The forwarded port.** A port scanner can't check it, because the port doesn't answer. Look at the device instead
whether packets arrive. On Linux:

```sh
sudo tcpdump -n -i any udp port 7651
```

Then send something from **outside** your network, for example from a Linux computer:

```sh
echo test | nc -u -w1 203.0.113.10 7651
```

The packet must show up at the device. There is no answer, and that is right.

**3. A connection.** Open the application from outside your network and use it. Then list the connections on the device:

```sh
S=$(sudo sed -n 's/.*"secret": *"\([^"]*\)".*/\1/p' /var/lib/rport/direct/program.json) # or in your dir
curl -s -H "Authorization: Bearer $S" http://127.0.0.1:7650/v1/connections
```

A connection with `links` above 0 is open. Those that ended in the last hour are listed too.

| What you see | Likely reason |
| --- | --- |
| No line with `msg=ready` | `enabled` isn't `true`, or the client is older than 0.52.0 |
| The test packet doesn't arrive | The forwarding rule, or a firewall before the device |
| The packet arrives, but there is no connection | The device's own firewall, a wrong `outside_port` or `outside_addresses`, or a missing outgoing rule |
| It works from some places only | The other network blocks UDP. The application uses its other way there |

## For developers of an application

The application signs the passes, and its pages use a small JavaScript module. The protocol, the module and the format
of the passes are described
[with the source code](https://github.com/pohcee/procy-server/blob/main/share/direct/PROTOCOL.md). An administrator of
the Procy organization sets the application's keys and the addresses of its pages with the
[API](https://procy.sh/docs/api/): `PUT /organization/direct`.
