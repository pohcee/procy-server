---
title: "Recording terminal sessions"
weight: 7
slug: session-recording
---
{{< toc >}}

An organization can record the [terminals in the browser](/docs/remote-access/terminal/) that its people open, and
replay them later: what was shown on the screen, at the speed it was shown. It is off until an administrator turns it
on. It applies to hosted Procy and to self-hosted servers.

## What is recorded, and what is not

| Session | Recorded |
|---|---|
| Terminal in the browser | Yes, when the organization turns recording on |
| [Remote desktop](/docs/remote-access/remote-desktop/) (RDP), VNC | No |
| [Drives](/docs/remote-access/drives/) | No |
| [`procy connect`](/docs/remote-access/connecting-with-procy/), `procy ssh`, `ssh` through a tunnel, [tunnels between devices](/docs/remote-access/tunnels-between-devices/) | No, and cannot be |

The Procy server runs the SSH connection of a terminal in the browser, so it sees what the terminal shows, and records
it there. The person in the terminal can't switch the recording off.

Connections through `procy connect`, `ssh` and tunnels are encrypted end to end: Procy servers relay this traffic
encrypted and don't see its contents, so they can't record it. If your rules say that every session must be recorded,
allow only terminals in the browser for that work.

**Only output and terminal sizes are recorded, never keystrokes.** What you type, passwords included, is not stored.
What the shell echoes back is part of the output, as it is on the screen. So a recording holds whatever was shown,
secrets included: treat recordings as sensitive.

## Turning it on

**Settings → Organization → Terminal recordings** (administrators):

* **Off**: nothing is recorded. The default.
* **Record when possible**: terminals are recorded. If a recording can't start or fails, the session goes on
  unrecorded, and the person is told.
* **Required**: no recording, no session. A terminal that can't be recorded doesn't start, and one whose recording fails
  or fills its size limit ends, with "The session ended because it could not be recorded".
* **Keep recordings for**: 1 day up to the server's maximum (default 90 days). Then they are deleted.

People see it before and during a session: the terminal says "This session will be recorded" while it connects, and its
bar shows **Recorded** for as long as the recording runs. Each change of the setting is in the audit log.

## Replaying

**Recordings** in the menu lists them, newest first, with the device, who used it and as which account, when, how long
and how large. Open one to replay it: play, pause, 1× to 8×, skip long pauses, and go to any point.

* **Who may replay:** members of a group with the `recordings` permission, and administrators. It is separate from
  every other permission: being able to open terminals doesn't let anyone watch them.
* **Who may delete:** administrators. A recording that is still running can't be deleted.
* **Audit log:** every replay (one entry per person and recording within 30 minutes), every deletion, the deletions by
  retention, and the start of each recording.

The replay treats the recording as untrusted: links in it aren't opened, it can't write to your clipboard or change the
window's title, and nothing you type goes anywhere.

## States

| State | Meaning |
|---|---|
| recording | The session is running. |
| complete | Recorded to the end. |
| truncated | It reached its size limit; the rest is missing. |
| failed | It couldn't be stored; the rest is missing. |
| interrupted | Its server stopped without closing it, for example a crash. At most the last 5 seconds are missing. |

A server that is stopped or upgraded normally closes its recordings first. Open terminals end then, as they always do.

## Storage, limits and deletion

Recordings are kept in the server's own database: `recordings.db` in the data directory of a standalone server, the
Postgres database of a cluster. Any node of a cluster can replay any recording. Output is stored in compressed chunks
of up to 64 KiB, at least every 5 seconds. Terminal output compresses well: an hour of typical work takes 50 to 500 KB,
and printing a 100 MB log about 15 MB.

* **Per session:** 50 MB stored by default.
* **Per organization:** 1 GB stored by default. When it is full, required sessions can't start and others aren't
  recorded until recordings are deleted or the retention is shortened.

Each recording is encrypted with a key of its own (AES-256-GCM), and that key with the organization's vault key. On a
self-hosted server with a passphrase vault, recordings can't be made or replayed while the vault is locked: with
**Required**, terminals don't start then.

Deleting a recording, by hand or by retention, deletes its chunks and its key. A standalone server overwrites the space
they took in `recordings.db` right away. Postgres frees it at its next vacuum, which runs on its own. Backups of the
database keep a recording until those backups expire.

## Server settings

Self-hosted servers can change the limits in `rportd.conf`:

```toml
[recordings]
  ## Turn the feature off on this server: no recording, no settings, no replay.
  #disabled = false
  ## The most one recording stores, in MiB.
  #max_session_mb = 50
  ## The most all recordings of one organization store, in MiB.
  #max_organization_mb = 1024
  ## The longest an organization may keep recordings, in days.
  #max_retention_days = 3650
  ## The retention of an organization that didn't choose one, in days.
  #default_retention_days = 90
```

In a cluster, update every node before turning recording on: nodes of an older version don't record.
