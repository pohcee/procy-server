---
title: "Device profiles"
weight: 32
slug: device-profiles
---
{{< toc >}}

A device profile sets things on many devices at once. You keep it in Procy instead of in each device's `rport.conf`,
choose which [device groups](/docs/devices/client-groups/) it is for, and Procy sends it to their devices within
seconds, without a restart. A device that joins a group later gets the same settings. For now, profiles set how devices
are [monitored](/docs/devices/monitoring/).

Devices need the Procy client 0.47.0, and you need server 0.47.0 if you host it yourself. Devices with older clients keep
working with their `rport.conf`.

## Create a profile

Administrators find the profiles under **Settings → Device profiles**.

1. Click **Add profile** and give it a name.
2. Choose the device groups it is for. You can add single devices too.
3. Tick what the profile sets. What you don't tick is left to the next profile and to each device's `rport.conf`.
4. Click **Create profile**. Open it from the list to see how it stands on each of its
   devices.

A profile can set:

- **Monitoring**: on or off.
- **Measure every**: 60 to 3600 seconds.
- **File system types**: only drives and mount points with these file systems are measured.
- **Drives and mount points left out**: such as `/mnt/*` or `h:`.
- **Network cards**: the card with the default route, whatever its name is on the device; one LAN and one WAN card by
  name; or none.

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
    }
  }'
```

`PUT /api/v1/device-profiles/{id}` replaces a profile, `PUT /api/v1/device-profiles-order` changes the order, and
`/api/v1/clients/{client_id}/settings` has the settings of one device. See the [API reference](/docs/api/). Changes are
in the audit log.
