---
title: "Who can reach a device"
weight: 35
slug: who-can-reach-a-device
---
{{< toc >}}

This page explains who can reach a device, how to give a user group access to one device or to many, and how to see why
someone can reach a device. It applies to hosted Procy and to self-hosted servers.

## The short answer

A person can reach a device if one of these is true:

1. They are an **administrator** (a member of the `Administrators` user group). Administrators reach every device.
2. One of their user groups is on the **device's own list**.
3. One of their user groups is allowed on a **device group** the device is in.

That decides which devices they reach. What they can do there comes from the
[function permissions](/docs/hosted/permissions-model/#function-permissions) of their user groups: a user group with only
`tunnels` can open tunnels and remote desktops, but can't run commands. On devices that need
[access requests](/docs/remote-access/access-requests/), people who aren't administrators also need an approval each
time.

A device with nobody on its own list, and in no device group that allows a user group, can be reached by administrators
only.

## Give a user group access to one device

1. Open the device. On its **Inventory** tab, find the **Access** card.
2. Choose **Give access** and pick one or more user groups.
3. Save.

Members of those groups can reach the device at once. To take access away, remove the user group from the list. Only
administrators change the list.

Use this for a single device or a handful. For many devices, use a device group.

## Give a user group access to many devices

A [device group](/docs/devices/client-groups/) (called a client group in the API) is a named set of devices. A user group
allowed on a device group reaches every device in it, also devices that join the group later.

1. Open **Settings → Device groups** and choose **Add group**.
2. Choose which devices belong to it:
   - **Chosen devices**: pick devices from the list.
   - **Devices with a tag**: every device with that tag, for example `ci`.
   - **Custom rules**: rules on the name, OS, labels and more (see [How rules match](#how-rules-match)).
3. Check the **preview**. It lists the devices that match right now, and which rule matched each one.
4. Under **Allowed user groups**, pick the user groups that may reach these devices, for example `support`.
5. Save.

You can also do it from the user group's side: open **Settings → User groups**, open a group and choose the device
groups it is allowed on.

To add one device to a group of chosen devices, open the device and choose **Add to group** on its **Access** card.
This works for groups of chosen devices only. A group that selects devices by rules takes the devices that match its
rules: to put a device in such a group, change the device's tags or labels, or change the group's rules.

## The user group's side

Open **Settings → User groups** and open a group to see everything about it in one place:

- its **members**, which administrators can change here;
- its **permissions**, which say what members can do on the devices they reach;
- the **device groups** it is allowed on, which administrators can change here;
- the **devices that list it** on their own list;
- the **number of devices** it reaches, through either way.

Deleting a user group tells you where it is used first. Deleting it also removes it from every device group and every
device's own list, so a group made later with the same name doesn't get its access.

## How rules match

A device group's rules decide which devices are in it.

- A device must match **every** rule (AND). Within one rule, **one** value is enough (OR). For example, tag `ci` and OS
  family `linux*` selects Linux devices with the tag `ci`.
- `*` is a wildcard: `web-*` matches `web-01` and `web-02`.
- Matching ignores case: `Linux` matches `linux`.
- A tag rule matches devices with **any** of its tags, or, if you choose **all**, only devices with every one of them.
- A label rule names a label key and the values it may have, for example `site` = `lab-*`. The device must have the label,
  and its value must match one of the values.
- A group **without rules matches no device**.
- **Removing a rule widens the group**: the rule no longer limits it, so more devices may match. Check the preview before
  you save.

Rules can match the client ID, name, hostname, OS, OS family, architecture, kernel, IP addresses, tags, labels, client
version, the device credential it connects with, and whether it is online. A group that matches on whether the device is
online gives and takes access as devices connect and disconnect.

## What the device reports and what administrators set

Some values come from the device each time it connects: its **name, hostname, OS, addresses and client version**.
Someone with a shell on the device can change them.

Others are kept by Procy and can't be changed from the device:

- the **client ID** and the **device credential** it connects with;
- its **tags and labels**. A new device's [attributes file](/docs/devices/attributes/) sets them on its first connection.
  After that you change them on the website or through the API, online or offline. Editing the file on the device no
  longer changes them.

For device groups that give access, and above all for groups that [need approval](/docs/remote-access/access-requests/),
match on client IDs, credentials, tags or labels, not on what the device reports.

## See why

**On the device.** The **Access** card lists who can reach the device and how:

- **Administrators**, always;
- each user group, with every way it reaches the device: "on this device's list", or "through device group `ci-runners`";
- whether an approval is needed, from whom and for how long;
- the device groups the device is in, and for each one which rules matched, for example "tag `ci`";
- device groups the device is held in by access requests although it no longer matches them.

People who aren't administrators see how they themselves reach the device.

**On a device group.** The editor's preview lists the devices that match, with the rule values that matched. When a change
would remove devices from the group, it lists them before you save.

**Through the API.** `GET /api/v1/clients/{client_id}/access` returns the same as the Access card:

```shell
curl -s -u admin@example.com:$TOKEN https://procy.sh/api/v1/clients/web-01/access
```

```json
{
  "data": {
    "client_id": "web-01",
    "admins_only": false,
    "own_list": ["support"],
    "groups": [
      {
        "id": "ci-runners",
        "member": true,
        "held": false,
        "list_group": false,
        "rules": [
          { "rule": "tag", "operator": "or", "patterns": ["ci*"], "values": ["ci", "linux"],
            "matched": true, "matched_values": ["ci"] }
        ],
        "allowed_user_groups": ["dev"],
        "approval": null
      }
    ],
    "user_groups": [
      { "name": "dev", "via": [{ "kind": "client_group", "id": "ci-runners" }], "approval": null },
      { "name": "support", "via": [{ "kind": "device" }], "approval": null }
    ]
  }
}
```

`via` says how a user group reaches the device: `device` is the device's own list, `client_group` a device group.
Administrators get every device group, also those the device isn't in, with the rules that didn't match. Other users get
only what concerns their own user groups, and `you` says how they reach the device.

## Device credentials are not access

**Settings → Device credentials** (client authentication IDs in the API) lists the credentials devices use to connect to
Procy. They let a device connect. They don't decide who can reach the device: that's the device's own list and its device
groups. See [Install and run a Procy client](/docs/devices/install-and-run-a-client/).

## API reference

Replace `https://procy.sh` with your own server's address if you self-host. See
[API authentication](/docs/api-and-cli/api-authentication/) for tokens. All of these need an administrator, except
`GET /clients/{client_id}/access`.

| Endpoint | Does |
| --- | --- |
| `POST /api/v1/clients/{client_id}/acl` | sets the device's own list: `{"allowed_user_groups": ["support"]}` |
| `GET /api/v1/clients/{client_id}/access` | who can reach the device and why |
| `GET`, `POST`, `PUT`, `DELETE /api/v1/client-groups` | device groups, see [Device groups](/docs/devices/client-groups/) |
| `POST /api/v1/client-groups/preview` | the devices that given rules match, before you save |
| `POST /api/v1/client-groups/{id}/clients` | adds one device to a group of chosen devices |
| `DELETE /api/v1/client-groups/{id}/clients/{client_id}` | removes one device from a group of chosen devices |
| `GET /api/v1/user-groups/{name}/access` | a user group's members, device groups and devices |
| `PUT /api/v1/user-groups/{name}/members` | sets a user group's members |
| `PUT /api/v1/user-groups/{name}/client-groups` | sets the device groups a user group is allowed on |

`GET /api/v1/status` reports `capabilities.device_access` as `true` on servers that have these endpoints.
