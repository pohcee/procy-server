---
title: "Access requests"
weight: 13
slug: access-requests
---
{{< toc >}}

Access requests let a site decide when someone may reach its devices. Turn them on for a
[device group](/docs/devices/client-groups/) (a client group in the API), name the user group whose members approve, and
from then on people who are not administrators reach those devices only while someone from that group has approved a
request: for a set time, for a reason they gave, and with every step in the audit log.

This suits devices that a vendor or a support team maintains but the site owns, for example machines in a factory or a
bank branch: the vendor keeps their account and their ordinary rights, and the site keeps the say over when they use them.

## Turn it on for a device group {#turn-it-on-for-a-client-group}

Administrators open **Settings → Device groups**, edit a group and set **Approval needed** with:

- **Approvers**: the user group whose members decide requests. Administrators can always decide them too. Leave it empty
  and only administrators decide.
- **Longest approval**: the most time one approval may give, from 5 minutes to 7 days (4 hours unless you change it).
- **Recorded sessions only** (optional): approvals of the group's devices allow a recorded terminal in the browser, a
  recorded remote desktop on the website, or both, and nothing else. See [Recorded terminal
  only](#recorded-terminal-only) and [Recorded remote desktop only](#recorded-remote-desktop-only).

Groups without the setting behave exactly as before. A device in several groups with the setting needs approval once; the
shortest longest approval among those groups applies, and only someone in the approver group of every one of them (or an
administrator) may decide. Only those people get the email.

Only administrators see who the approvers of a group are and who set the setting; others see which groups need approval
and for how long at most.

### Match the group on something the device can't change

Device groups match devices on what the devices report about themselves (name, hostname, OS, addresses, client version)
or on what Procy keeps (client ID, device credential, tags and labels). Whole-device access (a shell, commands, an approval
for SSH or remote desktop) lets someone change what a device reports, for example its hostname. Tags and labels are
[kept by Procy](/docs/devices/attributes/): the device's attributes file sets them only on its first connection, and
editing it later changes nothing. For a group that needs approval, **match on client IDs, device credentials, tags or
labels**, not on name, hostname, OS, addresses or version. The device group editor warns when a group that needs approval
matches only on what devices report.

Procy doesn't let such a change take a device out of the group. Once a device has matched a group that needs approval, it
keeps needing approval under that group's setting, also after what it reports no longer matches, until an administrator
releases it. This holds across reconnects, server restarts and nodes, for a device that was offline when it changed, and
for a device that is deleted and comes back with the same client ID. The server records what a device matches when it
connects, before it opens a public port and every minute, so a device that enters a group and leaves it again between two
of those checks is held too.

The device's credential (its client authentication ID) holds too. Someone with root on a held device could start the
client under a new client ID with the same credentials, as a device that matches nothing, and a device reinstalled under
a new client ID signs in the same way. A device added later with the credential of a device in this group is held until
an administrator releases it: every client ID that first signs in with that credential after the device became a
member, from its first check. A credential that other devices already used when the device joined holds nobody: Procy
can't tell those devices apart. Give each device in a group that needs approval its own credential. **Add device** on
the website does that: it makes a new credential for each device. A credential is shared when you install with an
existing one (**Install** on a credential in Device credentials), use the single `auth =` of the server configuration (see
[client authentication](/docs/self-hosting/client-authentication/)), or install many devices from a script with one
credential. The device group editor reminds you when you turn approval on. Several devices held through one credential
can be released together in the device group editor.

Every minute the server looks for devices that no longer match a group they're held in, or that are held by a credential.
It records each one in the audit log (`client.access_request` `hold`, at most 10 entries a day per device and group, for a
device that keeps flipping) and emails the administrators about it: one email per check listing the devices, and each
device and group at most once a day. Administrators see such devices in
the device group editor and on the device's **Access** card ("no longer matches the group, still needs approval"), with **Release**:
after that the device needs approval under the group only while it matches it. Releasing is recorded as `release`. A
device that matches the group again needs no release.

What administrators change themselves takes effect at once, without a release, wherever Procy can tell it apart from a
change by the device:

- **editing the group's rules**: a device that matched the old rules and doesn't match the new ones leaves the group. A
  device that had already stopped matching the old rules by itself stays held;
- **tags and labels an administrator changes on the website or through the API**: the device leaves the groups it matched before the change
  and doesn't match after;
- **turning the setting off, or deleting the group**: every device leaves it. Turning it on again starts with the devices
  that match then.

Both edits record the devices they release in the audit log as `release`. Anything else that makes a device stop
matching, such as a new name, hostname or address, counts as a change by the device.

Through Procy itself, someone who isn't an administrator can't change a device's tags or labels so that it leaves a group
that needs approval: the server refuses the change. The device's own list of user groups, its device credential, device groups and moving a
device to another organization are for administrators only.

A group that matches on the connection state still needs approval for its devices while they are offline. Access requests
don't go by the connection state, so a group whose only rule is the connection state covers every device of the
organization: the device group editor warns about that.

On a server with several nodes, update every node, and grant the device role its new right with `rportd migrate
--grant-device-to` (see [Postgres](/docs/self-hosting/postgres/#upgrades)), before turning the setting on: until then the
server refuses to save it, because a node that can't read it wouldn't check it. The server learns that the last node
updated within about a minute; nodes of an earlier release neither check approvals nor record what devices match.

Device processes serve the devices of every organization, so the device role's right takes the organization as an
argument: it reads which client groups of an organization need approval and whether a device is held, and records that
a device matches such a group. It never reads requests or approvals, ends a membership or releases a device. A device
process taken over could at most make devices of another organization need approval, until an administrator releases
them.

## What needs an approval

For a person who is not an administrator, on a device that needs approval, the server checks for a running approval before
each of these:

- remote sessions in the browser (terminal, remote desktop, VNC), drives and the files panel;
- `procy connect` and everything built on it (`procy ssh`, `procy scp`, `procy rdp`, `procy forward`, `procy mount`);
- commands, scripts and library entries run on the device, and file uploads to it;
- the device's tunnel settings and other actions on the device;
- the values kept in the vault for the device (its passwords): a person who isn't an administrator sees, changes or adds
  them only with an approval of the whole device. Values for no device, and those of other devices, are as before. While
  any client group of the organization needs approval, the values kept for a device that no longer exists are for
  administrators only, if the device was held in a group or had a request; those of other devices are as before.

People still see the device in their list and its details, so they can ask for access. Nothing else changes for them: an
approval only opens what their usual rights and device access already allow; it never adds rights.

An approval of one service lets its holder sign in to that service, also with a password saved for the device, but not
save a password or accept a host key for the device: that needs an approval of the whole device. That includes the first
host key (or remote desktop certificate) Procy sees for a service: an approval of one service can't trust it, so the
session stops and says so. Have an administrator connect to the device once first, so Procy knows the key, or ask for the
whole device. An approval for SSH or remote desktop is in effect whole-device access, as it gives a shell or a desktop on
the device.

Some things can't check an approval, so they are refused on devices that need one:

- **Public tunnels** (a port on the server open to anyone in its ACL, signed in or not) are off for those devices, for
  everyone, administrators included, and also the tunnels a device's own configuration asks for. Turning the setting on
  closes the ones already open (the answer lists them), and the server closes any that open later, within a minute, for
  example when a device joins the group. Each is in the audit log as `client.tunnel` `delete` with the reason
  `access_requests`. Use `procy forward` or `procy connect` instead, which check the approval on every connection.
- **Schedules** made by people who are not administrators can't target those devices, and a schedule that reaches one is
  refused at the time it would run and records why.

[Tunnels between devices](/docs/remote-access/tunnels-between-devices/) that administrators set up keep working: they are a
standing connection between two devices, not a person's use. But whoever reaches a tunnel's entry reaches the service behind
a device that needs approval without asking. Turning the setting on lists such tunnels (`doors_into_devices`), and Procy
warns on them and when you make a new one. Review them. A tunnel with [failover](/docs/remote-access/tunnels-between-devices/#failover-several-entry-or-exit-devices)
is listed when any of its exit devices needs approval, a further one too (`exit_client_ids`).

Administrators keep access without a request, public tunnels aside.

## Recorded terminal only

An approval can be for a **recorded terminal only**. With it, the person may open the device's terminal in the browser,
and nothing else on the device: no files panel, commands, scripts, library entries, schedules, uploads, drives, remote
desktop or VNC, `procy connect` (nor `procy ssh`, `procy scp`, `procy forward`, `procy mount`), tunnels, vault values of
the device, seeing or saving a password, trusting a new host key, or the script that adds an SSH key. The terminal can
sign in with a password saved for the device, without showing it, or with the person's own SSH key, as any terminal can.
An approval for the whole device lets the recorded terminal reach any SSH server the device can reach whose host key an
administrator already trusted for that device; one for an SSH server, only that server.

The terminal is always [recorded](/docs/remote-access/session-recording/), whatever the organization's recording
setting, also when it is **Off**. If the recording can't start (the vault is locked, the recordings are full, their
storage doesn't answer), the terminal doesn't start; if the recording stops, the terminal ends. A recording keeps the ID of
the approval, and the request's page links to its recordings for those who may replay them.

Ask for it on the device page (**Request access**, then **Recorded terminal only**), for the whole device or for one SSH
server. An approver who gets a request for the whole device may approve it as a recorded terminal only; never the other
way round. A device group may require it (**Recorded terminal only** in its setting): then every request for its devices
is for a recorded terminal. Requests of the device that wait or run on its devices are rewritten to recorded terminals
when the setting is saved, and within a minute for a device that joins the group later; each is in the audit log as
`narrow`, by `(procy-server)`, and the person sees it on the device page. Turning the setting off again doesn't widen
them: people ask again. A device in several groups needs it if one of them requires it.

Someone who holds an approval of the device and one of a recorded terminal gets the wider one, unless a group requires
recorded terminals. When the wider approval ends and only the recorded one remains, a terminal opened under the wider
one ends (it wasn't recorded); open a new one.

Know what this does and doesn't do. It limits the ways in through Procy to one recorded terminal. A recording shows the
screen, not everything done: someone with a shell on the device can start other programs, keep things off the screen,
or open their own way in from the device, which Procy doesn't see. The terminal in the browser runs through the Procy
server, which sees what it shows: that's how it is recorded. Administrators keep their access without a request, as
everywhere else on this page.

On a server with several nodes, approvals of a recorded terminal, and groups that require them, can be used only once
every node runs this release: until then the server answers `409` (`ERR_CODE_NODES_UPDATING`), as for the setting itself.
A node of an earlier release reads an approval of a recorded terminal as no approval at all, also one that was rewritten
because a group requires it, so going back never widens an approval. An earlier release doesn't know the setting itself:
there, new requests of the device are of the whole device again. Approvals of a recorded terminal stay in a Postgres
database, where an earlier release reads them as nothing; the SQLite downgrade deletes them.

## Recorded remote desktop only

An approval can be for a **recorded remote desktop only**: the person may open the device's
[remote desktop](/docs/remote-access/remote-desktop/) on the website, recorded, and nothing else on the device. That
rules out, as for a recorded terminal, the terminal, files, commands, scripts, schedules, uploads, drives, vault values,
tunnels, `procy connect`, `procy rdp` and `procy forward`: those connections are encrypted to the device, so Procy can't
record them. VNC isn't recorded either: it is refused with a message that says so. The clipboard is off both ways,
since it isn't recorded: nothing is copied to or pasted from the desktop. Sound works and isn't recorded; drives and
printing are off. The desktop can sign in with a password saved for the device without showing it, or with one the
person types; trusting a new certificate is left to an administrator.

The desktop is always [recorded](/docs/remote-access/session-recording/#remote-desktops), whatever the organization's
setting, also when it is **Off**. If the recording can't start (the server has no place for desktop recordings, the
vault is locked, the recordings are full), the desktop doesn't open and the person is told why, before signing in; if
the recording stops, the desktop ends. It also ends when the approval ends.

An approval of **recorded sessions** allows both: a recorded terminal and a recorded remote desktop. Ask for it as
**Recorded terminal and desktop**. Two approvals of different kinds for the same device don't add up to more than each:
a recorded terminal and a recorded desktop allow just those two, and never a tunnel.

A device group allows **recorded terminals**, **recorded remote desktops** or **both** (its **Recorded sessions only**
setting). Then a request for its devices is of that kind, or of a part of it. An approval of the device counts as one
of that kind, and requests of the device that wait or run are rewritten to it, as for recorded terminals. A device in
several groups gets what all of them allow: a group of recorded terminals and one of recorded desktops allow nothing
together, and the device page says so. Where a device's groups allow no recorded terminal, approvals of a recorded
terminal for it end, and their requests are cancelled. Groups that required recorded terminals before this release
keep requiring recorded terminals.

Recorded desktops and sessions can be chosen only where they can work now: the server opens remote desktops, records
them (desktop recording isn't turned off in its configuration), has a working place to keep them that every node
shares, and every node runs this release. Otherwise the choice is greyed out with the reason, and the API answers `409`
(`desktop_recording_unavailable`). AI agents get nothing from any recorded approval.

A node of 0.37 or earlier reads approvals of a recorded desktop or of recorded sessions as no approval at all, and a group of
recorded desktops, or of both, as one of recorded terminals only. For going back, see
[Postgres](/docs/self-hosting/postgres/#going-back-from-038-to-037) and
[SQLite](/docs/self-hosting/quick-start/#going-back-from-038-to-037).

## Ask for access

On the device page, **Request access** asks for the whole device or one service on it (a host and port, such as the remote
desktop port), or for a recorded terminal, a recorded remote desktop or both, for a time up to the longest approval,
with a reason. The approvers get an email, if the server can send
email (the `[smtp]` section of the server configuration, see [Email and 2FA messages](/docs/self-hosting/2fa-messaging/)),
and the request shows on their **Access requests** page.

One open request per device and service at a time, at most 10 waiting for a decision and 30 a day per person. A request
nobody decides within 24 hours expires. The service's host must be a hostname or an IP address. Write a host name with
characters outside ASCII in its punycode form (`xn--…`), as DNS has it. The email doesn't contain the reason: approvers
read it in Procy.

## Approve or deny

Approvers open the request in Procy in the browser, signed in, and approve or deny it. The email only links to the request;
it can't approve anything by itself, and nor can an API token, a password sent with the request or a `procy login` session:
deciding always needs someone signed in on the website. (Sessions from before this release may need to sign in again.) An
approver may give less time than asked, may approve a request for the device as a recorded terminal or desktop only (and
one of recorded sessions as either of the two), and may add a comment that the requester sees. Nobody can approve their own request.

The approval runs from the moment it's given. If by then the requester is no longer a user, or no longer has access to the
device through their groups, it can't be approved. Removing someone later ends their access at once, approval or not.

## When it ends

An approval ends:

- **at its end time**: sessions and `procy connect` connections that it opened close at that moment, on whichever node they
  run. The time is kept by the database, so it holds when a node restarts or its clock is a little off;
- **when an approver revokes it, or the requester ends it early**: open sessions close within half a minute;
- **when the person loses access** in other ways, as before;
- **when the user is deleted or renamed, or the device is deleted or moved to another organization**: their requests are
  cancelled and approvals ended, so that a new user of the same name, or a device with the same ID, starts with none. The
  server also checks every minute for requests and approvals of devices that no longer exist, for example deleted while
  a node was down, and ends them: only when the database says the device doesn't exist, on two checks at least a minute
  apart. A check that fails ends nothing.

If the server can't check an approval at its end time (the database doesn't answer), the session or connection ends: it
isn't kept open on a check that can't tell.

A command or script started while the approval ran is not cut off; it runs to its own timeout.

## When the setting can't be read

Each check reads the group settings of the organization. If the database doesn't answer:

- with settings read since the node started, it decides by the last ones it read (and logs it);
- with none read yet, a device in no client group can't need approval and is allowed; for a device in a group, the check
  fails as any failed check does: sessions retry it, a request is answered `503` (`access_request_unknown`), and a public
  tunnel the device's own configuration asks for is skipped and tried again every 30 seconds.

A node that has read nothing yet doesn't know the devices held in a group they no longer match either: while its
database doesn't answer, such a device, in no client group now, is allowed there. A node reads the settings at its first
check, so this is only a node that started while its database was away, and then only for a person who could still sign
in to it.

Every minute the server also checks again what it checked when the setting was turned on (every node on this release, the
device role granted), and logs a loud error for each organization with the setting on while it isn't so.

## Audit log

Every step is in the audit log under `client.access_request`: `create`, `approve`, `deny`, `cancel`, `use` (the first time
an approval is used), `end` (ended early, by time, or with the user or device) and `expire` (a request nobody decided). What
the server does by itself is recorded under the name `(procy-server)`. Changes to the group setting are recorded as
`update` and `delete`. A device that no longer matches a group it's held in is recorded as `hold`, and its release as
`release`, both with the ID `member:{group_id}/{client_id}`.

## API

| Method and path                                                    | What it does                                                                            |
|--------------------------------------------------------------------|-----------------------------------------------------------------------------------------|
| `GET /api/v1/access-requests/policies`                             | the client groups that need approval (approvers and who set it: administrators only)    |
| `PUT /api/v1/access-requests/policies/{group_id}`                  | turn it on or change it (administrators): `closed_public_tunnels`, `doors_into_devices` |
| `GET /api/v1/access-requests/doors`                                | tunnels between devices into devices that need approval (administrators)                |
| `DELETE /api/v1/access-requests/policies/{group_id}`               | turn it off (administrators)                                                            |
| `GET /api/v1/access-requests/held`                                 | devices that no longer match a group they're held in (administrators)                   |
| `POST /api/v1/access-requests/held/{group_id}/{client_id}/release` | release a held device (administrators); `409` while it still matches the group          |
| `GET /api/v1/access-requests/devices`                              | the devices you can see that need approval, and your approval                           |
| `GET /api/v1/access-requests/kinds`                                | the kinds of approval that can be chosen now, and why not                               |
| `GET /api/v1/access-requests?state=pending`                        | your requests and those you may decide (`pending`, `active`, `all`)                     |
| `POST /api/v1/access-requests`                                     | ask: `client_id`, optional `service` (`host`, `port`) and `kind`, `reason`, `minutes`   |
| `GET /api/v1/access-requests/{id}`                                 | one request                                                                             |
| `POST /api/v1/access-requests/{id}/approve`                        | approve, signed in: optional `minutes`, `comment`, `kind` (only narrower)               |
| `POST /api/v1/access-requests/{id}/deny`                           | deny, signed in: optional `comment`                                                     |
| `POST /api/v1/access-requests/{id}/end`                            | cancel a pending request, or end a running approval early                               |

A refused action answers `403` with the error code `access_request_required`; too many requests answer `429`. `kind` is
`device` (the default), `recorded_terminal`, `recorded_desktop` or `recorded_session` (both). A policy's
`recorded_terminal_only` requires recorded sessions, and its `recorded_kind` says which (`recorded_terminal` when
empty); a client that sends only `recorded_terminal_only` keeps the kind. Recordings of
an approval are listed by `GET /api/v1/recordings?access_request_id={id}`.
