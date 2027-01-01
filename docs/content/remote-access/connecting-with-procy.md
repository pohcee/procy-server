---
title: "Connecting with procy"
weight: 9
slug: connecting-with-procy
---
{{< toc >}}

The `procy` command connects your computer to a service on a device (SSH, remote desktop, a web page, a database, any
TCP port) through your sign-in. No port is opened on the Procy server for it, and your computer needs only outgoing
HTTPS (port 443) to your Procy server. It works with hosted Procy and with self-hosted
servers, on Linux, macOS and Windows.

```shell
procy ssh web-01                    # an SSH session
procy rdp office-pc                 # your remote desktop app
procy forward erp-gateway 11112     # a port of the device on localhost:11112
```

## Install

On Linux, and on macOS in Terminal (run it again to update):

```bash
curl -fsSL https://procy.sh/install-cli | bash
```

On macOS the installer can't add missing programs for you; if it names one, such as `jq`, install it (for example with
Homebrew) and run the installer again.

On Windows, in PowerShell (run it again to update):

```powershell
irm https://procy.sh/install-cli.ps1 | iex
```

Then sign in, with the name of your own server if you host it yourself:

```shell
procy login --host procy.sh
```

The connections are made by a small program that comes with procy-cli: `procy.exe` on Windows, and on Linux and macOS
`procy-drive`, which `procy` downloads from the [release](https://github.com/pohcee/procy-cli/releases) of its version
the first time and checks. It runs on Linux (64-bit and 32-bit, Intel and ARM), macOS (Intel and Apple silicon) and
Windows. See [procy-cli](/docs/api-and-cli/cli/) for all commands.

You need the **tunnels** permission and access to the device, as for tunnels in the web interface.

`procy` is for people. For a machine that can't run it or sign in, such as a warehouse terminal, use a
[tunnel between devices](/docs/remote-access/tunnels-between-devices/) (beta).

## Forward a port

```shell
procy forward erp-gateway 11112
procy forward --local 8443 web-01 443
procy forward web-01 192.168.1.50:80
```

`procy forward DEVICE [HOST:]PORT` listens on your computer, on `localhost` only (`127.0.0.1` and `::1`), and passes
each connection to that port to the device. Give a host to reach another machine on the device's network; without
one it is the device itself. It prints:

```text
Connected to erp-gateway as jason. Encrypted from this computer to erp-gateway.
localhost:11112 → erp-gateway 127.0.0.1:11112        Ctrl+C to stop
```

* The local port is the device's port unless you give another one with `--local`. If it is in use, `procy` says so
  and stops; it never picks another port by itself.
* It runs until you press Ctrl+C. There is no idle limit. It stops when you sign out, lose access to the device, or
  the device or its settings refuse the connection. When the server or the device is away for a moment, it keeps
  listening (see [below](#when-the-server-or-the-device-is-away-for-a-moment)).
* Point your program at `localhost:11112`.

## SSH, files and remote desktop

These commands use the same connection, and need no port on the server:

```shell
procy ssh web-01
procy ssh web-01 "uptime"
procy scp ./backup.tar web-01:/tmp/
procy rsync ./site/ web-01:/var/www/site/
procy sshfs web-01:/home/admin ~/web-01
procy rdp office-pc
```

`procy rdp` listens on a free local port, opens your remote desktop app on it and stops when the app is closed.

**On Windows**, `procy rdp`, `procy forward` and `procy clients` need nothing else: SSH isn't needed on your computer
or on the device. Only `procy ssh` and `procy scp` use the OpenSSH client of Windows; if it isn't there, they say how
to add it (Settings → System → Optional features → OpenSSH Client).

`procy rsync` and `procy sshfs` are on Linux and macOS.

## Straight to the device

Normally the data goes through the Procy server, encrypted to the device. It can also go straight from your computer to the
device, without the server in between, encrypted with the same keys. It then
doesn't count as traffic of your organization:

```shell
procy scp --path direct-first backup.tar web-01:/srv/
procy --path direct forward web-01 8443
export PROCY_PATH=direct-first
```

| `--path` | What it does |
| --- | --- |
| `relay` | Through the Procy server. |
| `direct-first` | Direct where the networks allow it, else through the server. |
| `direct` | Only direct. If that isn't possible, `procy` stops with exit code 5 after 15 seconds at most. |

* With `direct-first`, the first connection waits up to 4 seconds for the direct way, or one second if the device wasn't reached
  directly lately. After a failure, connections to that device
  go through the server for 2 minutes without trying.
* It works for `ssh`, `scp`, `rsync`, `sshfs`, `rdp`, `forward` and `connect`. Put `--path` first among the options, or before the
  command. `PROCY_PATH` sets it for all commands.
* Without either, your organization's choice applies: **Settings → Organization → Direct connections → People's
  connections**, or `procy direct path` for administrators. It is `relay` unless an administrator changed it.
  It is a default and not a rule: a command can choose another way, and a `procy` before 1.17.0 always goes through the server.
* The first line of a command says which way it went.
* It needs `procy` 1.17.0, and 0.52.0 of the device's Procy client and of a server you host yourself. The connection must be one that
  is encrypted to the device.
* Your access counts as always: the server introduces the two ends, and a direct connection ends when your sign-in or your access
  does.
* A direct connection [goes on after a break](#connections-that-go-on-after-a-break) like the others: directly again, or with
  `direct-first` through the server if there is no direct way any more.
* `procy mount` always goes through the server, which signs in to the device for it.

What the networks have to allow is under [direct connections](/docs/devices/direct-connections/#what-the-network-must-allow).

## Your own SSH configuration

`procy connect --stdio DEVICE [HOST:]PORT` connects its standard input and output to the device's port. Use it as
`ProxyCommand`, for example in `~/.ssh/config`:

```text
Host web-01.procy
    User admin
    HostKeyAlias procy-web-01
    ProxyCommand procy connect --stdio --scheme ssh -- web-01 22
```

Then `ssh web-01.procy`, `scp`, `rsync -e ssh`, Git, VS Code Remote and any other program that reads this file work
through Procy. `--scheme` only names the service in [tunnel activity](/docs/remote-access/tunnel-activity/).

`procy connect --check DEVICE PORT` only asks the server whether you may connect, and prints its answer as JSON.

`procy connect` ends with one of these exit codes:

| Code | Meaning |
| --- | --- |
| `0` | done |
| `1` | an error: the network, a proxy, the sign-in ended |
| `2` | the server or the device refused the connection; `procy` doesn't try another way |
| `3` | the Procy server is too old for this (see [older servers](#older-servers-and-devices)) |
| `4` | `--end-to-end` was given, and the connection would not be encrypted to the device |
| `5` | `--path direct` was given, and there is no direct connection |

`procy ssh`, `scp`, `rsync` and `sshfs` stop with the same codes `2`, `4` and `5` when they can't connect; otherwise they
end with the code of `ssh`, `scp`, `rsync` or `sshfs`.

## When the server or the device is away for a moment

The Procy server restarts for an update, and devices reconnect now and then. `procy ssh`, `scp`, `rsync`, `sshfs`,
`rdp`, `forward` and `connect --stdio` wait for it while they connect, and say so in one line:

```text
The Procy server is stopping. Trying again for up to 60 s (Ctrl+C to stop).
```

* They wait up to 60 seconds, with pauses of 1 to 8 seconds that differ from one computer to the next, so that the
  computers of an organization don't all come back at once. Only connecting is tried again: nothing is sent twice.
* A device that has been offline for more than two minutes isn't waited for.
* Refusals are never tried again: your sign-in, your access, the rules of your organization, the device's settings.
  Waiting never lowers `--end-to-end` and never opens a port tunnel instead.
* `PROCY_CONNECT_WAIT=SECONDS` sets the wait, `PROCY_CONNECT_WAIT=0` turns it off; `procy connect` and
  `procy forward` also take `--wait SECONDS`. `procy connect --check` answers at once unless one of them is given.

### Connections that go on after a break

A connection encrypted from your computer to the device goes on after a short break of its way: a restart or update
of the Procy server, the load balancer cutting long connections, the device's or your computer's network, or your
computer sleeping for a moment. The device keeps its connection to the service (sshd, Remote Desktop, a database) open
while `procy` connects again by itself, through any server, and both ends send what the other missed. Your program sees
a stall, never a gap or a repeat: the shell is the same one, a copy goes on where it was.

```text
Connection to web-01 paused (server restarting); continuing…
Connection to web-01 continued after 7 s.
```

* Nothing is said for a pause under 3 seconds; `--quiet` says nothing about pauses.
* It needs server 0.42.0, a device's Procy client 0.42.0 and `procy` 1.13.0, or newer. With older ones, or a
  device that has it off, connections work as before. `PROCY_RESUME=0` turns it off in `procy`.
  `PROCY_CONNECT_WAIT` doesn't change it.
* The device holds a paused connection for 90 seconds unless its settings say otherwise; `procy` tries for that long
  and 15 seconds more, spread out so that many computers don't come back at once.
* Each new try is checked as a new connection: your sign-in, your access, the device not paused. A refusal ends the
  connection, and so does the server ending it (a sign-out, lost access, the transfer limit). The device must prove the
  same key as before, and only your `procy` can continue it: it needs your computer's key and a secret that the server
  never sees. A try that meets another key sends nothing and counts as failed: the next tries go on, and if none
  works in time, `procy` says that the key didn't match.
* When you lose access while the connection is paused, the device ends it. The Procy server can't continue it for
  anyone.
* A self-hosted server can turn this off with `resume = false` in the `[connect]` section of `rportd.conf`.
* Ctrl+C, or the end of the program, ends a paused connection at once; `procy` tells the device to close its side
  when it can reach it, else the device closes it at the end of its hold time.
* A restart of the device's Procy client, or of `procy` itself, ends the connection: then it is lost, as below.

When a connection is lost after it was open (it couldn't go on, or isn't one that can):

* `procy ssh` at a terminal, without a command, connects again and opens a new shell, and says that it is a new one.
  It does so three times in a row at most. Ctrl+C stops it.
* `procy ssh` with a command never runs it a second time. It says that the connection was lost and that the command
  may or may not have finished, and ends with the code of `ssh` (`255`).
* `procy scp` and `procy rsync` copy again from the start, three times at most, unless one side is standard input or
  output, a pipe, or a special file.
* `procy forward` and `procy rdp` keep listening. The open connection ends; new connections wait for the server or the
  device, and a waiting one ends as soon as its program closes it.
* `procy sshfs` reconnects by itself, and each new connection waits as above.

## What the messages mean

When it connects, `procy` says which way the connection goes. It says only what is true of that connection:

* **"Encrypted from this computer to DEVICE."** The device's Procy client is recent enough, and the connection is
  encrypted from `procy` on your computer to the device. Procy servers relay this traffic encrypted and don't see its
  contents.
* **"Encrypted to Procy, and from Procy to DEVICE."** The device's Procy client is older. The connection is
  encrypted from your computer to the Procy server and from there to the device; in between, the server can read it,
  as it can for a tunnel.
* **"Not encrypted between this computer and Procy."** Shown instead of the second sentence when your self-hosted
  server is reached over `http://`. Set it up with `https://`.

The first case holds only for `procy forward`, `procy connect` and the commands built on them, to a device with a
recent client. It doesn't hold for the website (browser terminal and remote desktop), [drives](/docs/remote-access/drives/),
port tunnels, or devices with an older client.

[Tunnel activity](/docs/remote-access/tunnel-activity/) shows for each connection who opened it and which of the first
two cases it was.

### Only encrypted to the device

To refuse any connection that wouldn't be encrypted to the device, add `--end-to-end`, or set `PROCY_END_TO_END=1`
for every command:

```shell
procy forward --end-to-end erp-gateway 11112
PROCY_END_TO_END=1 procy ssh web-01
```

`procy` then stops with exit code 4 before sending anything, and it never falls back to a port tunnel.

## Older servers and devices

* **A device with an older Procy client** keeps working: the connection is made as for a tunnel, and `procy` says
  "Encrypted to Procy, and from Procy to DEVICE." Update the client on the device to change that. As through a
  tunnel, when your side of such a connection stops sending, the device ends the connection both ways: a program
  that stops sending and then waits for the rest of the answer may not get all of it. SSH, `scp` and `rsync` aren't
  affected.
* **While the Procy servers are being updated**, a connection may go "Encrypted to Procy, and from Procy to DEVICE."
  for a few minutes, and `--end-to-end` stops with "The Procy server is being updated. Try again in a few minutes."
* **An older Procy server** can't connect through your sign-in. `procy forward`, `ssh`, `scp`, `rsync`, `sshfs` and
  `rdp` then open an [on-demand tunnel](/docs/remote-access/on-demand-tunnels/) open to your address only, as they did
  before, and say so: "This Procy server can't connect through a sign-in yet; using a tunnel." With `--end-to-end`
  they stop instead. If your organization has public ports off, there is no such tunnel: they stop with "This Procy
  server can't connect through a sign-in, and public ports are off in your organization. Ask an administrator."
* **A refused connection** (no access, the device is offline, `tunnel_allowed` on the device doesn't include the port)
  is never tried again another way.

## With public ports off

`procy` needs no public port. When your organization turns [public ports](/docs/hosted/organizations/#public-ports)
off, `procy forward`, `connect`, `ssh`, `scp`, `rsync`, `sshfs` and `rdp` keep working as before, and so do
[`procy mount`](/docs/remote-access/drives/) and the website.

Only `procy tunnel` opens a public port. With ports off it stops with exit code 2 and says what to use:

```text
$ procy tunnel web-01 443
Public ports are off in your organization. Use procy forward DEVICE PORT instead.
```

For an IP list that the organization requires, or one that is too wide, it prints the server's message. UDP needs a
public port: `procy forward` carries TCP only.

## Devices that refuse

A device can refuse some connections in its `rport.conf` (see
[what the device accepts](/docs/devices/install-and-run-a-client/#what-the-device-accepts)). `procy` then stops with
exit code 2 and the server's message, and tries no other way:

* **A device that doesn't accept people's procy:** "NAME doesn't accept connections from people's procy (its
  [connections] accept_people setting)." Nothing in `procy` reaches it. Use the website, if the device accepts it.
* **A device that doesn't accept connections made by the server** still takes `procy forward`, `ssh` and `rdp`,
  encrypted from your computer to the device. A connection that couldn't be encrypted to the device is refused.

## Proxies

`procy` reaches the server through an HTTPS proxy when you set one:

* `HTTPS_PROXY` (or `HTTP_PROXY`), for example `http://proxy.example.com:3128`, with `user:password@` if the proxy
  needs it. `NO_PROXY` lists hosts to reach without the proxy. Upper or lower case both work.
* On Windows, without these variables, the proxy set in Internet Options is used. Automatic configuration (PAC
  scripts, WPAD) isn't supported: set `HTTPS_PROXY` instead.
* The proxy must allow WebSocket connections to your Procy server.
* A proxy that inspects TLS presents its own certificate. Add its CA certificate to your computer's certificate store,
  or point `PROCY_CA_FILE` to it (a PEM file, one or more certificates).

## Scripts and API tokens

With an [API token](/docs/api-and-cli/api-authentication/) instead of a sign-in, set `PROCY_HOST` and
`PROCY_CREDENTIALS` as described in [procy-cli](/docs/api-and-cli/cli/#with-an-api-token). The token needs the scope
**Read + write**: read-only tokens can't connect.

## Limits

* Each connection is one HTTPS connection (a WebSocket) to the server. On hosted Procy the load balancer ends it after
  24 hours; `procy forward` keeps listening, and the next connection is a new one.
* TCP only. For UDP, use a [port tunnel](/docs/remote-access/managing-tunnels/), where your organization allows
  public ports.
* Your computer needs outgoing port 443 to the Procy server, nothing else, unless the data goes
  [straight to the device](#straight-to-the-device). See
  [network requirements](/docs/hosted/network-requirements/).
