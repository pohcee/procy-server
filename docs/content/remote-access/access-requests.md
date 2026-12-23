---
title: "Access requests"
weight: 13
slug: access-requests
---
{{< toc >}}

Access requests let a site decide when someone may reach its devices. Turn them on for a client group, name the user group
whose members approve, and from then on people who are not administrators reach those devices only while someone from that
group has approved a request: for a set time, for a reason they gave, and with every step in the audit log.

This suits devices that a vendor or a support team maintains but the site owns, for example equipment in a hospital or a
bank branch: the vendor keeps their account and their ordinary rights, and the site keeps the say over when they use them.

## Turn it on for a client group

Administrators open **Client groups**, edit a group and set **Approval needed** with:

- **Approvers**: the user group whose members decide requests. Administrators can always decide them too.
- **Longest approval**: the most time one approval may give, from 5 minutes to 7 days (4 hours unless you change it).

Groups without the setting behave exactly as before. A device in several groups with the setting needs approval once; the
shortest longest approval among those groups applies, and any of their approver groups may decide.

On a server with several nodes, update every node, and grant the device role its new right with `rportd migrate
--grant-device-to` (see [Postgres](/docs/self-hosting/postgres/#upgrades)), before turning the setting on: until then the
server refuses to save it, because a node that can't read it wouldn't check it.

## What needs an approval

For a person who is not an administrator, on a device that needs approval, the server checks for a running approval before
each of these:

- remote sessions in the browser (terminal, remote desktop, VNC), drives and the files panel;
- `procy connect` and everything built on it (`procy ssh`, `procy scp`, `procy rdp`, `procy forward`, `procy mount`);
- commands, scripts and library entries run on the device, and file uploads to it;
- the device's tunnel settings and other actions on the device.

People still see the device in their list and its details, so they can ask for access. Nothing else changes for them: an
approval only opens what their usual rights and client group access already allow; it never adds rights.

Some things can't check an approval, so they are refused on devices that need one:

- **Public tunnels** (a port on the server open to anyone in its ACL, signed in or not) are off for those devices, for
  everyone, administrators included, and also the tunnels a device's own configuration asks for. Turning the setting on
  closes the ones already open (the answer lists them), and the server closes any that open later, within a minute, for
  example when a device joins the group. Each is in the audit log as `client.tunnel` `delete` with the reason
  `access_requests`. Use `procy forward` or `procy connect` instead, which check the approval on every connection.
- **Schedules** made by people who are not administrators can't target those devices, and a schedule that reaches one is
  refused at the time it would run and records why.

[Tunnels between devices](/docs/remote-access/tunnels-between-devices/) that administrators set up keep working: they are a
standing connection between two devices, not a person's use. Review them when you turn the setting on.

Administrators keep access without a request, public tunnels aside.

## Ask for access

On the device page, **Request access** asks for the whole device or one service on it (a host and port, such as the remote
desktop port), for a time up to the longest approval, with a reason. The approvers get an email, if the server can send
email (the `[smtp]` section of the server configuration, see [Email and 2FA messages](/docs/self-hosting/2fa-messaging/)),
and the request shows on their **Access requests** page.

One open request per device and service at a time. A request nobody decides within 24 hours expires.

## Approve or deny

Approvers open the request in Procy, signed in, and approve or deny it. The email only links to the request; it can't approve
anything by itself, and nor can an API token: approving always needs someone signed in. An approver may give less time than
asked, and may add a comment that the requester sees. Nobody can approve their own request.

The approval runs from the moment it's given. If by then the requester is no longer a user, or no longer has access to the
device through their groups, it can't be approved. Removing someone later ends their access at once, approval or not.

## When it ends

An approval ends:

- **at its end time**: sessions and `procy connect` connections that it opened close at that moment, on whichever node they
  run. The time is kept by the database, so it holds when a node restarts or its clock is a little off;
- **when an approver revokes it, or the requester ends it early**: open sessions close within 30 seconds;
- **when the person loses access** in other ways, as before.

A command or script started while the approval ran is not cut off; it runs to its own timeout.

## Audit log

Every step is in the audit log under `client.access_request`: `create`, `approve`, `deny`, `cancel`, `use` (the first time
an approval is used), `end` (ended early or by time) and `expire` (a request nobody decided). Changes to the group setting
are recorded as `update` and `delete`.

## API

| Method and path                                      | What it does                                                                                         |
|------------------------------------------------------|------------------------------------------------------------------------------------------------------|
| `GET /api/v1/access-requests/policies`               | the client groups that need approval                                                                 |
| `PUT /api/v1/access-requests/policies/{group_id}`    | turn it on or change it (administrators); `closed_public_tunnels` lists the public tunnels it closed |
| `DELETE /api/v1/access-requests/policies/{group_id}` | turn it off (administrators)                                                                         |
| `GET /api/v1/access-requests/devices`                | the devices you can see that need approval, and your approval                                        |
| `GET /api/v1/access-requests?state=pending`          | your requests and those you may decide (`pending`, `active`, `all`)                                  |
| `POST /api/v1/access-requests`                       | ask: `client_id`, optional `service` (`host`, `port`), `reason`, `minutes`                           |
| `GET /api/v1/access-requests/{id}`                   | one request                                                                                          |
| `POST /api/v1/access-requests/{id}/approve`          | approve, signed in: optional `minutes`, `comment`                                                    |
| `POST /api/v1/access-requests/{id}/deny`             | deny, signed in: optional `comment`                                                                  |
| `POST /api/v1/access-requests/{id}/end`              | cancel a pending request, or end a running approval early                                            |

A refused action answers `403` with the error code `access_request_required`.
