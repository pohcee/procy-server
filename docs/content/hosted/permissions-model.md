---
title: "Permissions model"
weight: 40
slug: "permissions-model"
aliases:
- /get-started/permissions-model/
---
{{< toc >}}

This page explains who can do what in Procy. It applies to hosted Procy and to self-hosted servers. A user needs two
things to work on a device: a **permission** for the function (for example tunnels) from one of their user groups, and
**access to the device**, given per device or through a device group. Administrators need neither. See
[Who can reach a device](/docs/devices/who-can-reach-a-device/) for the whole picture.

![The permissions model: administrators can do everything; other users need a function permission from one of their user groups and access to the client, per client or per client group](/docs/images/procy-permissions.svg)

## Administrators

Members of the **Administrators** user group can do everything, on every device. Only administrators manage users,
user groups, device credentials, device groups, billing, usage and the organization settings.

## Function permissions

A user who isn't an administrator can do nothing until one of their user groups grants permissions. You set them under
**Settings → User groups**, or with the `/user-groups` API (see [Users and user groups](/docs/hosted/users/)).

| Permission | Lets the user |
| --- | --- |
| `commands` | run commands and scripts on devices, and use the script library |
| `tunnels` | open and close tunnels, and open a [terminal](/docs/remote-access/terminal/), signing in with your own SSH keys or the device's saved credentials without seeing them, its [file panel](/docs/remote-access/terminal/#files) included, or a [remote desktop](/docs/remote-access/remote-desktop/), or [map a drive](/docs/remote-access/drives/), with the saved credentials |
| `scheduler` | create and change schedules, except schedules of backups, which are for administrators |
| `uploads` | send files to devices |
| `vault` | read and use the vault, and see and manage the devices' saved credentials |
| `monitoring` | see monitoring data |
| `auditlog` | read the audit log |
| `recordings` | list and replay [recorded terminals and remote desktops](/docs/remote-access/session-recording/) of the devices the member can access (deleting them, and turning recording on, is for administrators) |

[Your own SSH keys](/docs/remote-access/terminal/#your-own-ssh-keys) need no permission and no permission gives access
to somebody else's, not even to administrators.

A user gets every permission of every group they're in. Permissions only add up: a second group can't take away
what a first one grants.

## Cloud storage

[Cloud storage](/docs/remote-access/cloud-storage/) and [backups](/docs/devices/backups/) have no permission of their
own:

| What | Who |
| --- | --- |
| See a device's copies and cloud drives, and their state | everybody who can reach the device |
| Add, change, run, pause, continue and delete copies and cloud drives | administrators |
| See storage locations | administrators |
| Add, change, check and delete storage locations | administrators with the `vault` permission, because the key is kept in the vault |
| See a device's backups, their runs and the backups copied | everybody who can reach the device |
| Add, change, run, pause, accept and delete backups | administrators |
| Make and change schedules of type **Backup** | administrators |

Every change is in the audit log.

### Shared storage

[Shared storage](/docs/remote-access/shared-storage/) uses user groups too, with its own folder rules:

| What | Who |
| --- | --- |
| See its name and your own access; see your own open drives | everybody |
| Open it as a drive (`procy mount shared`) | administrators (read and write everything), and members of a user group that a rule gives a folder |
| Turn it on or off, choose where it lives, change its rules, restore deleted files, see everyone's open drives and disconnect them | administrators |
| Ask Procy's operators for Procy storage | administrators |
| Copies and cloud drives on devices into it | administrators, as for every storage location |

## Device access

Function permissions say what a user can do, not on which devices. A user also needs access to the device. There are
two ways to give it, and they add up.

### Per device

Open the device and choose **Give access** on its **Access** card (Overview tab). Members of the user groups on the
device's list can reach the device. Through the API, send the whole list to `POST /api/v1/clients/{client_id}/acl`:

```json
{ "allowed_user_groups": ["Operators", "Support"] }
```

### Per device group {#per-client-group}

A [device group](/docs/devices/client-groups/) (a client group in the API) is a named set of devices, chosen one by
one or by rules such as tags or the operating system. Give user groups access to the device group, and its members can
reach every device in it,
including devices that join the group later. This is usually the easier way to manage access for many devices.

Set the allowed user groups when you create or edit a device group under **Settings → Device groups**, from the user
group under **Settings → User groups**, or in the `allowed_user_groups` field of the `/client-groups` API.

An empty list means **administrators only**, on a device and on a device group. A device with nobody on its own list,
and in no device group that allows a user group, can be reached by administrators only. The device's **Access** card
shows who can reach it and why.

## Example

You want your support team to open remote desktop sessions on customer workstations, but not run commands.

1. Create a user group `Support` with only the `tunnels` permission.
2. Create a device group `workstations` for the devices tagged `workstation`, and allow `Support` on it.
3. Add the support people to `Support`.

They can now open tunnels to the workstations, and nothing else.

## Self-hosted: where permissions are stored

On a self-hosted server, group permissions are stored in the `group_details` table of the
[user database](/docs/self-hosting/user-authentication/#database) (`auth_group_details_table`).

{{< hint type=important title="Deny by default" >}}
Without a `group_details` table, for example with a JSON `auth_file` or a single static user, permissions can't be
evaluated. Then only members of `Administrators` can use these functions, and other users get "403 Forbidden".
`rportd` logs a notice about this at startup.
{{< /hint >}}
