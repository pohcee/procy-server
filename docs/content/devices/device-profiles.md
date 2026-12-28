---
title: "Device profiles"
weight: 32
slug: device-profiles
---
{{< toc >}}

A device profile sets things on many devices at once. You keep it in Procy instead of in each device's `rport.conf`,
choose which [device groups](/docs/devices/client-groups/) it is for, and Procy sends it to their devices within
seconds, without a restart. A device that joins a group later gets the same. Profiles set how devices are
[monitored](/docs/devices/monitoring/) and which [tunnels between
devices](/docs/remote-access/tunnels-between-devices/) they have.

Devices need the Procy client 0.47.0, and you need server 0.47.0 if you host it yourself. Devices with older clients keep
working with their `rport.conf`. Tunnels in profiles need server 0.48.0, and no newer client.

## Create a profile

Administrators find the profiles under **Settings → Device profiles**.

1. Click **Add profile** and give it a name.
2. Choose the device groups it is for. You can add single devices too.
3. Tick what the profile sets. What you don't tick is left to the next profile and to each device's `rport.conf`.
4. Add [tunnels](#tunnels) if the devices need them.
5. Click **Create profile**. Open it from the list to see how it stands on each of its
   devices.

A profile can set:

- **Monitoring**: on or off.
- **Measure every**: 60 to 3600 seconds.
- **File system types**: only drives and mount points with these file systems are measured.
- **Drives and mount points left out**: such as `/mnt/*` or `h:`.
- **Network cards**: the card with the default route, whatever its name is on the device; one LAN and one WAN card by
  name; or none.

## Tunnels

A profile can give each of its devices a [tunnel between devices](/docs/remote-access/tunnels-between-devices/) of its
own, instead of you creating one per device. Click **Add tunnel** in the profile and choose the direction:

- **From each device**: machines on the network of each device connect to it, and reach one service elsewhere. For
  example, every branch office reaches the order system at the head office.
- **To each device**: machines at one place connect to a device there, and reach a service on or behind each device. For
  example, the head office reaches the printer of every branch office.

The other end is the same for all devices: one device, or up to 8 for
[failover](/docs/remote-access/tunnels-between-devices/#failover-several-entry-or-exit-devices). A device of the profile
that is itself the other end doesn't get the tunnel.

**Address** is where the entry device listens. From each device, you can choose **The device's network address**: each
device then listens on its own address, on the network card with the default route, and the tunnel follows when that
address changes. Devices need the Procy client 0.47.0 for that; for the other choices 0.46.0 is enough. Where devices
get their address by DHCP, reserve it, since the machines that connect need to know it.

**First port** and **Last port**: to each device, all tunnels start at the same entry device, so each needs a port of its
own. Procy gives each device a free port of the range, and the device keeps it. The profile's page shows which one.

**Allowed sources** starts with the private networks (`10.0.0.0/8`, `172.16.0.0/12` and `192.168.0.0/16`), since the sites'
networks differ. Enter narrower ones if you can.

These are ordinary tunnels: they are on the **Tunnels** page with their status and activity, and named after the
profile's tunnel and the device, such as "Orders (branch-12)". You change them in the profile only. Tunnels of several
profiles add up, and tunnels that you created yourself stay as they are. Like every device with a tunnel between devices,
these devices stay in the device list while they are offline, however long, until you delete them. They keep their
tunnels too, even if the profile's group is one of connected devices only.

{{< hint type=important >}}
When a device leaves the profile, or you delete the tunnel or the profile, Procy deletes the device's tunnel and its
connections end.
{{< /hint >}}

The profile's page shows each device's tunnel, or why it has none:

- **Being set up**: it is made or changed within seconds.
- **Waiting for the device to say its address**: its client is too old, or it hasn't connected since you updated it.
- **Another tunnel uses this address and port**: change one of the two.
- **No port of the range is free**: make the range larger.
- **The entry device has the most tunnels this server allows**: 50 unless the server sets something else
  ([`max_per_client`](/docs/remote-access/tunnels-between-devices/#limits)). Use another entry device for some of the devices.
- **The device at the other end no longer exists**: choose another one in the profile.

## Which setting counts

A device can be in several profiles. For each setting, the first of these that sets it counts:

1. the device's own settings
2. the profiles, in the order of the list; move them up and down with the arrows
3. the device's `rport.conf`

So a profile for all devices can set the interval, and one above it can set a shorter one for a few of them.

When you delete a profile, or a device leaves its group, the next in this order counts again.

## Settings of one device

The **Settings** tab of a device shows each setting, its value and where it comes from. Administrators change it for this
device alone with **Change for this device**. Under **Network cards → These cards** they
see the cards that the device reported.

The device can be in one of these states:

- **Applied**: the device runs with the settings.
- **Being sent**: the settings are on their way.
- **Waiting for the device**: the device is offline and gets them when it connects.
- **Problem**: the device can't use one of them, for example because it has no network card of that name, or it
  didn't take the settings. For one it can't use, its `rport.conf` applies; the others are used.
- **Needs an update**: its client is older than 0.47.0.
- **Refused by the device**: its `rport.conf` refuses settings from the server.

## Refuse settings from the server

To let only the file on a device decide, add this to its `rport.conf` and restart the client:

```toml
[client]
  settings_from_server = false
```

## Through the API

```shell
curl -s -u admin@example.com:$TOKEN -X POST https://procy.sh/api/v1/device-profiles \
  -H 'Content-Type: application/json' \
  --data-raw '{
    "name": "Branch offices",
    "client_group_ids": ["branches"],
    "settings": {
      "monitoring": {
        "interval_s": 300,
        "fs_path_exclude": ["/mnt/*"],
        "network": {"mode": "auto"}
      }
    },
    "tunnels": [{
      "name": "Orders",
      "direction": "from_device",
      "client_ids": ["head-office"],
      "listen_host": "lan",
      "port": 8080,
      "sources": ["192.168.0.0/16"],
      "target": "127.0.0.1:80"
    }]
  }'
```

`PUT /api/v1/device-profiles/{id}` replaces a profile (send the `id` of each tunnel back, or the devices get new
tunnels), `PUT /api/v1/device-profiles-order` changes the order, and
`/api/v1/clients/{client_id}/settings` has the settings of one device. See the [API reference](/docs/api/). Changes are
in the audit log.
