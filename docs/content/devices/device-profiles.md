---
title: "Device profiles"
weight: 32
slug: device-profiles
---
{{< toc >}}

A device profile sets things on many devices at once. You keep it in Procy instead of in each device's `rport.conf`,
choose which [device groups](/docs/devices/client-groups/) it is for, and Procy sends it to their devices within
seconds, without a restart. A device that joins a group later gets the same. Profiles set how devices are
[monitored](/docs/devices/monitoring/), and which [tunnels between
devices](/docs/remote-access/tunnels-between-devices/), copies, [cloud
drives](/docs/remote-access/cloud-storage/) and [backups](/docs/devices/backups/) they have.

Devices need the Procy client 0.47.0, and you need server 0.47.0 if you host it yourself. Devices with older clients keep
working with their `rport.conf`. Tunnels in profiles need server 0.48.0, and no newer client. Copies and cloud
drives in profiles need server 0.49.0, and the client 0.44.0. Backups in profiles need server 0.50.0, and the client
0.50.0.

## Create a profile

Administrators find the profiles under **Settings → Device profiles**.

1. Click **Add profile** and give it a name.
2. Choose the device groups it is for. You can add single devices too.
3. Tick what the profile sets. What you don't tick is left to the next profile and to each device's `rport.conf`.
4. Add [tunnels](#tunnels), [copies and cloud drives](#cloud-storage), and [backups](#backups), if the devices need
   them.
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

**How the data goes**: through the Procy server, directly between the two devices when possible, or only directly. It applies to the
tunnel of every device. Directly needs the Procy client 0.52.0 on both; see
[direct connections](/docs/devices/direct-connections/).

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

## Cloud storage

A profile can give each of its devices [copies](/docs/remote-access/cloud-storage/#copies) and [cloud
drives](/docs/remote-access/cloud-storage/#cloud-drives), into a storage location or into [shared
storage](/docs/remote-access/shared-storage/). For example, every branch office copies `D:\Exports` to the same bucket,
each into a folder of its own. Click **Add copy** or **Add cloud drive** in the profile. The settings are those of a
single device's copy or drive, except for these:

- **Folder in the location**: `{device}` stands for each device's own folder. It must be one of the folders when the
  devices write there, so that they don't overwrite each other's files: `{device}/Exports/` becomes `branch-12/Exports/`
  on the device "branch-12". Without it, all devices use the same folder, which only a Download copy and a read-only
  drive can.
- **Folder on each device**: a Windows folder such as `D:\Exports`, or one such as `/srv/exports` for the other devices.
  For a group with both, add one copy for each. Saved shared drives can't be used, since they belong to one device.
- **First free drive letter**: each Windows device gets the first letter from Z: down that no other cloud drive of it has.
  Procy can't see which other letters are taken there. Choose a letter if it must be the same on every device.

A device's folder gets the device's name when its copy or drive is made, or the name with a number if another copy or
drive uses that folder already. It stays the same when you rename the device later.

A folder that a device wrote to stays that device's, also after you remove the device from the profile or delete it. Another
device with the same name gets a folder with a number, so it never mixes its files with those of the first.

These are ordinary copies and cloud drives: each is on the **Files → Cloud storage** tab of its device, where you can also run or
pause a copy. You change and delete them in the profile only. Those of several profiles add up, and the ones that you
created yourself stay as they are.

{{< hint type=important >}}
When a device leaves the profile, or you delete the copy, the drive or the profile, the copy stops, and the drive is
removed after the files that wait were uploaded. All other files stay, on the device and in the bucket.
{{< /hint >}}

The profile's page shows how each device's copy or drive is doing, or why it has none:

- **Another copy or cloud drive uses this folder of the storage location**: see [one folder, one
  writer](/docs/remote-access/cloud-storage/#one-folder-one-writer). Choose another folder in the profile.
- **Another cloud drive of the device has this drive letter or folder**: change one of the two.
- **This folder is for another operating system**, or **this isn't a Windows device**: nothing to do if the group has both
  kinds of devices.
- **The storage location no longer exists, or shared storage is turned off**: choose another one in the profile.
- **The Procy client on this device doesn't take cloud storage**: update it, or remove `enabled = false` under
  [`[storage]`](/docs/devices/cloud-storage/) in its `rport.conf`.

## Backups

A profile can give each of its devices a [backup](/docs/devices/backups/). For example, every branch office copies the
newest backup in `D:\Backups` to the same bucket, each into a folder of its own. Click **Add backup** in the profile.
The settings are those of a single device's backup, except for these:

- **Folder in the location**: `{device}` stands for each device's own folder, and must be one of the folders, such as
  `{device}/Nightly/`.
- **Folder on each device**: a Windows folder such as `D:\Backups`, or one such as `/srv/backups` for the other devices.

The profile doesn't say when the backups run. Once the profile is saved, add a schedule of type **Backup** for it on the
**Schedules** page: choose the profile's backup under **What to run**. It runs on all devices of the profile.

Each device whose Procy client is 0.50.0 or later gets one backup. These are ordinary backups: each is on the
**Backups** page and its device's **Files → Cloud storage** tab, where you can also run and pause it. You change and delete
them in the profile only.

{{< hint type=important >}}
When a device leaves the profile, or you delete the backup or the profile, Procy deletes the device's backup setting. The
backups copied so far stay in the bucket.
{{< /hint >}}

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
      "target": "127.0.0.1:80",
      "path": "direct_first"
    }]
  }'
```

`PUT /api/v1/device-profiles/{id}` replaces a profile (send the `id` of each tunnel, copy, cloud drive and backup back,
or the devices get new ones), `PUT /api/v1/device-profiles-order` changes the order, and
`/api/v1/clients/{client_id}/settings` has the settings of one device. See the [API reference](/docs/api/). Changes are
in the audit log.
