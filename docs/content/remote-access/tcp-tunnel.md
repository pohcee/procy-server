---
title: "An application through a tunnel"
weight: 12
slug: tcp-tunnel
aliases:
- /remote-access/local-doors-dicom/
- /remote-access/dicom-tunnel/
---
{{< toc >}}

{{< hint type=note >}}
**Beta.** Tunnels between devices are new. Test with made-up data first.
{{< /hint >}}

This example connects the terminals in a warehouse to the server of an older line-of-business application, an ERP, at
another site, through a [tunnel between devices](/docs/remote-access/tunnels-between-devices/). The terminals only get a
new address for the server. The same steps fit any application that talks to its server over TCP: a program and its
database, a machine and its controller, an application and its license server. This page covers what to look out for
with such an application; the general page has the setup steps.

A tunnel carries any TCP protocol unchanged. The application and its server don't need to know about Procy, and Procy
doesn't need to know their protocol.

Procy servers relay this traffic encrypted and don't see its contents. Procy doesn't encrypt the two other parts of
the path: from the terminals to the entry device, and from the exit device to the server. Many older protocols aren't
encrypted there.

{{< hint type=important >}}
**Sensitive data on hosted Procy:** check the rules that apply to your data before you send any.
{{< /hint >}}

## Where to put the two devices

* **Exit device: the application's server itself**, with the target `127.0.0.1:11112` (use your server's port). The
  unencrypted part then stays on that server.
* **Entry device: on the same switch or VLAN as the terminals.** The terminals don't run the Procy client, so a small
  computer next to them does.

## How many tunnels you need

{{< anchor "how-many-doors-you-need" >}}

A tunnel leads one way: connections can't be opened from its target back to the LAN machines.

| What the application does | Tunnels |
| --- | --- |
| The terminals open every connection to the server | one, from the terminals to the server |
| The server also opens connections to the warehouse, for example to print labels | two: a second tunnel leads back |

A protocol that agrees on new ports while it runs, and then connects to them, needs a tunnel for each such port. Many
applications let you set those ports to fixed numbers.

## Set up the way to the server

1. [Set up a tunnel between devices](/docs/remote-access/tunnels-between-devices/#set-up-a-tunnel-between-devices):

   | Setting | Example |
   | --- | --- |
   | Entry device, listens on | `warehouse-gateway`, `192.0.2.20:11112` |
   | Allowed sources | the terminals, `192.0.2.0/28` |
   | Exit device | `erp-gateway` |
   | Target | `127.0.0.1:11112` |

2. On the terminals, change the server's **host** to `192.0.2.20` and its **port** to `11112`. Everything else, such as
   user names and the application's own settings, passes through unchanged.
3. On the server, check whether it tells its clients apart by their IP address, for example in an allow list or a
   license per address. It now sees the **exit device's address** for every terminal, or `127.0.0.1` when the exit
   device is the server itself. Change the server's settings if needed. Several terminals behind one tunnel all have
   this address, and only what they send tells them apart.
4. Run the application's own connection test, then work with made-up data.

To only test the port from a Windows machine among the allowed sources:

```powershell
Test-NetConnection 192.0.2.20 -Port 11112
```

This shows that the entry device answers, not that the server does. Look at the connection in
[tunnel activity](/docs/remote-access/tunnel-activity/): `allowed` means that the exit device reached the server.

## Add the way back

Create a second tunnel in the other direction, here for the server to print to a label printer in the warehouse. The
entry device is now the one at the server:

| Setting | Example |
| --- | --- |
| Entry device, listens on | `erp-gateway`, `127.0.0.1:11113` |
| Allowed sources | `127.0.0.1` |
| Exit device | `warehouse-gateway` |
| Target | the label printer, `192.0.2.40:515` |

`127.0.0.1` is right when `erp-gateway` is the server itself. Otherwise, listen on that device's LAN address and allow
the server's address.

On the server, set the printer's host to `127.0.0.1` and its port to `11113`. Here too, Procy doesn't encrypt the part
from the exit device `warehouse-gateway` to the printer.

Each device is now the entry device of one tunnel and the exit device of the other. Its `rport.conf` has both parts. On
`erp-gateway`:

```toml
[[doors.exit]]
  # tunnel Warehouse to ERP, from the entry device warehouse-gateway
  target = '127.0.0.1:11112'
  entry_keys = ['SHA256:<key of warehouse-gateway>']

[[doors.entry]]
  # tunnel ERP to label printer, to the exit device warehouse-gateway
  listen = '127.0.0.1:11113'
  target = '192.0.2.40:515'
  exit_key = 'SHA256:<key of warehouse-gateway>'
  sources = ['127.0.0.1/32']
```

A client of 0.33.0 also needs the
[`[doors]` section](/docs/remote-access/tunnels-between-devices/#clients-of-version-0330) above them.

Restart both clients, and check that both tunnels are `listening`.

## What to expect

* **An open connection ends when one of the two devices reconnects to Procy.** On hosted Procy, expect this at least
  once a day. Whether interrupted work is sent again depends on the application, so check that it reconnects, and that
  what it sends arrives complete.
* **There is no failover yet.** Don't make a tunnel the only way for urgent work.
* **A firewall on the entry device** has to let the terminals in, on the tunnel's port only. See
  [Let the entry device listen](/docs/remote-access/tunnels-between-devices/#5-let-the-entry-device-listen). The exit
  device needs no open port.
* **A port under 1024 on a Linux entry device**, for example when the terminals can only use the protocol's standard
  port, needs [one more step](/docs/remote-access/tunnels-between-devices/#5-let-the-entry-device-listen). Or let the
  tunnel listen on a higher port: its port doesn't have to be the server's port.

When a connection fails, see [when a connection fails](/docs/remote-access/tunnels-between-devices/#when-a-connection-fails).
If the connection shows as `allowed` in [tunnel activity](/docs/remote-access/tunnel-activity/) but the server turns the
application away, check the server's settings for the sender's address.
