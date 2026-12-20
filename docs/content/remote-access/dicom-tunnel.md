---
title: "DICOM through a tunnel"
weight: 12
slug: dicom-tunnel
aliases:
- /remote-access/local-doors-dicom/
---
{{< toc >}}

{{< hint type=note >}}
**Beta.** Tunnels between devices are new. Test with made-up studies first.
{{< /hint >}}

Send studies from a modality to a PACS at another site through a
[tunnel between devices](/docs/remote-access/tunnels-between-devices/). The modality only gets a new address for the
PACS. This page covers what is special about DICOM; the general page has the setup steps.

Procy servers relay this traffic encrypted and don't see its contents. Procy doesn't encrypt the two other parts of
the path: from the modality to the entry device, and from the exit device to the PACS. DICOM is usually not encrypted
there.

{{< hint type=important >}}
**Real patient data on hosted Procy:** ask your compliance officer before you send any.
{{< /hint >}}

## Where to put the two devices

* **Exit device: the PACS server itself**, with the target `127.0.0.1:11112` (use your PACS's port). The unencrypted part
  then stays on that server.
* **Entry device: on the same switch or VLAN as the modality.** A modality can't run the Procy client, so a small
  computer next to it does.

## How many tunnels you need

{{< anchor "how-many-doors-you-need" >}}

| What you use | Tunnels |
| --- | --- |
| C-ECHO, C-STORE, C-FIND, C-GET | one, from the modality to the PACS |
| C-MOVE | two: the PACS opens a new connection to the receiving system, so a second tunnel leads back |

Storage commitment can also need the second tunnel, when the PACS sends its answer over a new connection.

## Set up sending to the PACS

1. [Set up a tunnel between devices](/docs/remote-access/tunnels-between-devices/#set-up-a-tunnel-between-devices):

   | Setting | Example |
   | --- | --- |
   | Entry device, listens on | `ct-gateway`, `192.0.2.20:11112` |
   | Allowed sources | the modality, `192.0.2.31` |
   | Exit device | `pacs-gateway` |
   | Target | `127.0.0.1:11112` |

2. On the modality, change the PACS's **host** to `192.0.2.20` and its **port** to `11112`. Keep the AE titles: they pass
   through unchanged.
3. On the PACS, check whether it compares the sender's IP address with the AE title. It now sees the **exit device's
   address** for every sender, or `127.0.0.1` when the exit device is the PACS server. Change the modality's entry there
   if needed. Several modalities behind one tunnel all have this address, and only their AE titles tell them apart.
4. Run the modality's connection test (C-ECHO), then send a made-up study.

To test with [DCMTK](https://dicom.offis.de/dcmtk) from a computer among the allowed sources, with your own AE titles:

```shell
echoscu -v -aet CT1 -aec PACS 192.0.2.20 11112
```

It ends with `Received Echo Response (Success)` when the PACS answered.

## Add the way back for C-MOVE

Create a second tunnel in the other direction. The entry device is now the one at the PACS:

| Setting | Example |
| --- | --- |
| Entry device, listens on | `pacs-gateway`, `127.0.0.1:11113` |
| Allowed sources | `127.0.0.1` |
| Exit device | `ct-gateway` |
| Target | the receiving system, `192.0.2.31:104` |

`127.0.0.1` is right when `pacs-gateway` is the PACS server. Otherwise, listen on that device's LAN address and allow the
PACS's address.

On the PACS, set the host of the receiving AE title (the move destination) to `127.0.0.1` and its port to `11113`. Here
too, Procy doesn't encrypt the part from the exit device `ct-gateway` to the receiving system.

Each device is now the entry device of one tunnel and the exit device of the other. Its `rport.conf` has both parts. On
`pacs-gateway`:

```toml
[[doors.exit]]
  # tunnel CT to PACS, from the entry device ct-gateway
  target = '127.0.0.1:11112'
  entry_keys = ['SHA256:<key of ct-gateway>']

[[doors.entry]]
  # tunnel PACS to CT, to the exit device ct-gateway
  listen = '127.0.0.1:11113'
  target = '192.0.2.31:104'
  exit_key = 'SHA256:<key of ct-gateway>'
  sources = ['127.0.0.1/32']
```

A client of 0.33.0 also needs the
[`[doors]` section](/docs/remote-access/tunnels-between-devices/#clients-of-version-0330) above them.

Restart both clients, and check that both tunnels are `listening`.

## What to expect

* **An open association ends when one of the two devices reconnects to Procy.** On hosted Procy, expect this at least
  once a day. Whether an interrupted study is sent again depends on the modality, so check that it retries, and that
  studies arrive complete.
* **There is no failover yet.** Don't make a tunnel the only way for urgent studies.
* **Port 104 on a Linux entry device** needs
  [one more step](/docs/remote-access/tunnels-between-devices/#5-let-the-entry-device-listen). Or let the tunnel listen on
  11112: its port doesn't have to be the PACS's port.

When an association fails, see [when a connection fails](/docs/remote-access/tunnels-between-devices/#when-a-connection-fails).
If the connection shows as `allowed` in [tunnel activity](/docs/remote-access/tunnel-activity/) but the PACS rejects the
association, check the AE titles and the sender's address on the PACS.
