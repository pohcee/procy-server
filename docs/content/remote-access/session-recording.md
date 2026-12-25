---
title: "Recording terminals and remote desktops"
weight: 7
slug: session-recording
---
{{< toc >}}

An organization can record the [terminals in the browser](/docs/remote-access/terminal/) and the
[remote desktops in the browser](/docs/remote-access/remote-desktop/) that its people open, and replay them later: what
was shown on the screen, at the speed it was shown. Each is off until an administrator turns it on, and each has its own
setting. It applies to hosted Procy and to self-hosted servers. Remote desktops are recorded from server 0.38.0 (not
released yet); see [remote desktops](#remote-desktops) below.

A recording shows the screen, not the commands. It is evidence of what a terminal or desktop showed, not of everything
that was done on a device.

## What is recorded, and what is not

| Session | Recorded |
| --- | --- |
| Terminal in the browser | Yes, when the organization turns recording on |
| Terminal in the browser on an approval of a [recorded terminal](/docs/remote-access/access-requests/#recorded-terminal-only) | Always, also with recording **Off**: no recording, no session |
| Commands and scripts run on devices, the library, schedules | No |
| The terminal's file panel (uploads, downloads) | No: the audit log lists each file |
| [Drives](/docs/remote-access/drives/) | No |
| [Remote desktop in the browser](/docs/remote-access/remote-desktop/) (RDP) | Pictures of the screen, when the organization turns desktop recording on. Never keys, clipboard, sound or files |
| Remote desktop in the browser on an approval of a [recorded remote desktop](/docs/remote-access/access-requests/#recorded-remote-desktop-only) | Always, also with desktop recording **Off**: no recording, no session |
| VNC, the [RDP proxy](/docs/remote-access/rdp-proxy/), an RDP program through a tunnel | No |
| [`procy connect`](/docs/remote-access/connecting-with-procy/), `procy rdp`, `procy ssh`, `ssh` through a tunnel | No, and cannot be |
| [Tunnels between devices](/docs/remote-access/tunnels-between-devices/) | No, and cannot be |
| The script that adds your SSH key to a device | No |

This holds also when recording is **Required**: Required applies to terminals in the browser, and for desktops to
remote desktops in the browser, only. The other ways in above stay open to whoever has the permission for them;
recording doesn't close them.

The Procy server runs the SSH connection of a terminal in the browser, so it sees what the terminal shows, and records
it there. The person in the terminal can't switch the recording off.

Connections through `procy connect`, `ssh` and tunnels are encrypted end to end: Procy servers relay this traffic
encrypted and don't see its contents, so they can't record it.

**The recording is of the screen: output and terminal sizes.** Keystrokes aren't recorded as such, but whatever appears
on the screen is, including what you type when the shell echoes it. A password typed at a prompt that doesn't echo isn't
on the screen, so it isn't recorded. The other way round, a person can keep things off the screen: turn off echo, send
output elsewhere, or run commands whose output they hide. So a recording holds whatever was shown, secrets included:
treat recordings as sensitive. And it doesn't prove that nothing else was done.

## Turning it on

**Settings → Organization → Recordings** (administrators), for terminals:

* **Off**: nothing is recorded. The default.
* **Record when possible**: terminals are recorded. If a recording can't start or fails, the session goes on
  unrecorded, and the person is told.
* **Required**: no recording, no session. A terminal that can't be recorded doesn't start, and one whose recording fails
  or fills its size limit ends, with "The session ended because it could not be recorded".
* **Keep recordings for**: from the server's minimum (1 day unless the server sets one) up to its maximum (default 90
  days). Recordings are deleted that long after they end.

Turning recording off, or shortening how long recordings are kept, asks for a confirmation and is written to the audit
log as such. A shortened retention deletes nothing for 7 days: until then, recordings are kept as long as before, so a
mistake, or a change made to get rid of a recording, can be noticed and undone.

People see it before and during a session: the terminal says "This session will be recorded" while it connects, and its
bar shows **Recorded** for as long as the recording runs. On a server that doesn't record, or can't now, the terminal
doesn't say it will be recorded.

Each change of the setting is in the audit log, as is a mode the server gives back from its copy (below), by `_system`,
as long as the server's audit log is on (on a self-hosted server, `enable_audit_log` in `[api]`).

When an organization switches to **Required**, terminals that are already open stay unrecorded. The settings show how
many are open, and an administrator can end them. In a cluster the count covers the node that answers; ending them ends
them on every node within about 10 seconds, or within a minute when recording was made required just before.

## Remote desktops

The Procy server runs the connection of a remote desktop in the browser (through guacd), so it sees the pictures the
desktop sends to the browser, and records them there. It follows the drawing on a screen of its own and keeps a picture
of what changed, at most once a second by default.

* **Off**: the default. **Record when possible** and **Required** work as for terminals, with their own setting:
  desktops can be required while terminals are off, or the other way round. Recordings of both are kept for the same
  time.
* The person is told before anything of the desktop is shown ("This remote desktop is recorded."), and the desktop's bar
  shows **Recorded** while the recording runs.
* **Required**: a desktop that can't be recorded doesn't open. One whose recording fails, or reaches its size limit,
  ends at once, and nothing more of it is shown. What it showed just before,
  not stored yet, can be missing: usually some seconds, and more than half a minute if the store is slow.
* **When the recording can't keep up** with the desktop (the store is slow, or the desktop draws more than the server
  can follow): a desktop that must be recorded is slowed down to what the recording can follow, and ends as above only
  when the recording makes no progress for 5 seconds. Another one never waits: its recording ends, the person is told
  that the rest isn't recorded, and the recording is kept as **failed** with the end reason `recording_behind`. A store
  that doesn't take a part within 30 seconds ends the recording in the same way. Both are in the audit log (a `failed`
  entry of the recording).
* **Memory:** a server records only as many desktops at once as `desktop_memory_mb` allows (below). A desktop that
  doesn't fit isn't recorded, or doesn't open if it must be recorded; the person is told to try again later.
* A desktop whose connection drops and comes back, also in another tab, goes on in the same recording.
* When an organization switches desktops to **Required**, desktops that are already open stay unrecorded. The settings
  list them with the terminals, and **End them** ends both, on every node, as for terminals.

**What is recorded:** pictures of the screen, and where the pointer is. **What is not:** keys typed, the clipboard (both
ways), sound, files and drives, printing. What was typed shows only when the desktop shows it, as with a terminal.

**What can be missing:** something that is shown for less than a second (or less than the time between two pictures) may
not be in the recording. Pictures are stored in parts, every 10 seconds. A server that stops without closing a
recording, such as on a crash, loses what it hadn't stored: with a store that answers at once, the last 10 seconds at
most and what was still being drawn: 8 seconds at most, and for a desktop that must be recorded, which is slowed down
instead, about what the server draws in a second and a half (some 2 seconds measured under heavy load). With a slow
store, parts wait for the one before them, and up to about a minute and a half can be lost.

Turning desktop recording on needs a server that can record desktops: remote desktops on, recording not disabled, a
[store for desktop recordings](#where-desktop-recordings-are-kept) that passed its check and, in a cluster, every node
on 0.38 or later sharing that store. Until then the setting says why it can't be turned on. Changing it is in the audit
log, like the terminals' setting.

**Turned on by Procy's operators.** Desktop recordings are kept in the operators' storage, so on procy.sh, and on other
servers with [platform operators](/docs/self-hosting/multi-tenancy/#operator-enabled-features), the operators turn them on
for each organization. Until they do, the desktops' setting stays **Off** and shows **Turned on by Procy's operators**
with **Ask for it**: an administrator sends a request, with an optional message, and the administrators get the
operators' answer by email. Organizations that recorded desktops before this came (server 0.45.0) keep them on.
Terminal recordings don't need the operators. If the operators turn desktop recordings off, desktops that are recorded
now stay recorded until an administrator turns their recording off, but their recording can't be turned on or made
stricter, and recorded desktops can't be chosen for new
[approvals](/docs/remote-access/access-requests/). A standalone server, or one without operators, has them on for every organization.

## Replaying

**Recordings** in the menu lists them, newest first, with the device, who used it and as which account, when, how long
and how large. Open one to replay it: play, pause, 1× to 8×, skip long pauses, and go to any point. A desktop's replay
starts at the whole picture before the point you go to.

* **Who may replay:** administrators, all recordings. Members of a group with the `recordings` permission, the
  recordings of the devices they can access now; recordings of devices that were deleted, only administrators. It is
  separate from every other permission: being able to open terminals doesn't let anyone watch them.
* **Recordings of an approval:** a terminal or desktop opened on an approval of a recorded terminal or desktop keeps the
  approval's ID. The
  request's page links to its recordings, for those who may replay them (the requester only with the `recordings`
  permission).
* **Who may delete:** administrators. A recording that is still running can't be deleted. A desktop recording's files
  are deleted first, then its row; if the store doesn't answer, it disappears from the list at once and its files are
  deleted later.
* **Audit log:** every replay from the start, and one entry per person and recording
  within 30 minutes for other parts, every deletion, the deletions by
  retention, the start of each recording, and a desktop's recording that failed before its session ended. These are
  written only while the server's audit log is on; on a self-hosted server, check `enable_audit_log` in `[api]` before
  relying on them.
* **API tokens:** a token acts as its user, with the user's current permissions and devices. A read-only token can
  replay; deleting needs a read and write token.

### Seal

When a recording ends, the server seals it: who, which device and account, when, how it ended, how many chunks and
bytes, and a hash chained over its chunks, encrypted with the recording's own key. The replay shows **Sealed** when the
recording still matches its seal, and **Incomplete or changed** when it doesn't, for example when a row or a chunk was
changed or removed in the database. A recording whose server stopped before its end has no seal, and shows **Not
sealed**. So does one whose seal was removed in the database: a session that ended normally, with a recording that
isn't sealed, deserves a look.

A desktop recording's seal covers its list of parts, with the authentication tag of each. When it is replayed, each part
is read from the store, checked against its tag and opened with the recording's key; a part that is missing, changed,
cut short, or taken from another recording or organization is not shown, and the replay names it, with what follows
it up to the next whole picture.

The seal shows changes made through the database. It doesn't stop somebody who controls the server: with the vault key,
they can change a recording and seal it again. Copy recordings that must hold as evidence to storage that the server's
administrators can't change.

### Who can read recordings on hosted Procy

The organization's administrators, and its members with the `recordings` permission as above. Procy's operators have no
way to list or replay an organization's recordings in their tools. An operator can make themselves an administrator of
an organization: that shows in the organization's members and audit log, and each replay is in the audit log like
anybody's. Where vault keys come from a key management service, as in a cluster set up that way, the database alone, or
a copy of it, doesn't reveal recordings.

The replay treats the recording as untrusted: links in it aren't opened, it can't write to your clipboard or change the
window's title, and nothing you type goes anywhere.

## States

| State | Meaning |
| --- | --- |
| recording | The session is running. |
| complete | Recorded to the end. |
| truncated | It reached its size limit; the rest is missing. |
| failed | It couldn't be stored; the rest is missing. |
| interrupted | Its server stopped without closing it, for example a crash. At most the last 5 seconds are missing (10 for a desktop). |

A server that is stopped or upgraded normally closes its recordings first. Open terminals end then, as they always do.

## Storage, limits and deletion

Recordings are kept in the server's own database: `recordings.db` in the data directory of a standalone server, the
Postgres database of a cluster. Any node of a cluster can replay any recording. Output is compressed and stored in
chunks of up to 64 KiB, at least every 5 seconds; a chunk holds at most 4 MiB of output, so output that compresses very
well makes few chunks. Terminal output compresses well: an hour of typical work takes 50 to 500 KB, and printing a
100 MB log about 15 MB; 64 MB of `yes` takes 17 chunks and about 350 KB.

* **Per session:** 50 MB stored by default, and 1 GB of output before compression. Past either, the recording is
  truncated: with **Required**, the session ends.
* **Per organization:** 1 GB stored by default. Each chunk counts half a kilobyte more than it stores, for the cost of a
  row. When it is full, required sessions can't start and others aren't recorded until recordings are deleted or the
  retention is shortened.

On procy.sh the limits are 25 MB per session and 250 MB per organization.

Desktop recordings count apart from terminals, with their own limits: 1 GB per session and 10 GB per organization by
default. Each part counts 256 bytes more than it stores. Past half its limit a desktop recording takes a picture every 2
seconds at most, past 80% every 5 seconds, so that a screen that changes all the time reaches the limit later. An hour
of a desktop takes from a few MB (office work) to a few hundred MB (video or constant scrolling).

Each recording is encrypted with a key of its own (AES-256-GCM), and that key with the organization's vault key. On a
self-hosted server with a passphrase vault, recordings can't be made or replayed while the vault is locked: with
**Required**, terminals don't start then.

Deleting a recording, by hand or by retention, deletes its chunks and its key (a desktop recording's files too). A standalone server overwrites the space
they took in `recordings.db` right away. Postgres frees it at its next vacuum, which runs on its own. Backups of the
database keep a recording until those backups expire.

The server counts what each organization stores as recordings are written and deleted, and checks the count against
the recordings themselves every hour; a difference is corrected and logged.

### A damaged recordings.db

A standalone server whose `recordings.db` can't be opened still starts, because it also gives remote access. It runs
without recordings then: nothing is recorded or replayed, the settings can't be changed, its log says
`RECORDINGS ARE UNAVAILABLE` with the reason, and the organization's recording settings show the problem.

Terminals are refused only where recording must not be skipped. The server keeps a copy of each organization's mode,
with when it was chosen, next to the database: `recording-modes.json`, written whenever a setting changes and every
hour, and every minute while writing it fails (the settings show that too). With the database unreadable:

| The copy says | Terminals |
| --- | --- |
| Required | refused |
| On | open, not recorded, with a notice |
| Off, or the organization isn't in it | open, as before |
| nothing: the copy is missing or damaged | refused, as the mode can't be known |

A missing copy means "off" only when `recordings.db` was never used: it didn't exist, is empty, or never got its tables
(its creation failed, for example on a full disk). A server writes an empty copy before it creates `recordings.db` for
the first time.

To recover, restore `recordings.db` from a backup, or move it away to start with no recordings, and restart the server.
Before it accepts a terminal, the server compares the database with the copy: for each organization the mode chosen
last wins, so neither a new database nor an older backup turns **Required** off, and a change made after the backup
isn't undone. When they can't be told apart by time, the stricter mode wins. A mode given back this way is in the log
(`RECORDING MODE RESTORED`) and the audit log.

What the copy can't protect against: **deleting both** `recordings.db` and `recording-modes.json`, or going back to a
server version from before recording existed, starts every organization at **Off**. Keep both files in your backups,
and check the setting after such a change.

## Server settings

Self-hosted servers can change the limits in `rportd.conf`:

```toml
[recordings]
  ## This server records nothing. Organizations that require recording get no terminals here; recordings made
  ## before can still be replayed and deleted.
  #disabled = false
  ## The most one recording stores, in MiB.
  #max_session_mb = 50
  ## The most output of one session that is recorded, in MiB, before compression.
  #max_session_output_mb = 1024
  ## The most all recordings of one organization store, in MiB.
  #max_organization_mb = 1024
  ## The longest an organization may keep recordings, in days.
  #max_retention_days = 3650
  ## The retention of an organization that didn't choose one, in days.
  #default_retention_days = 90
  ## The shortest retention an organization may choose, in days: what your rules require to keep.
  #min_retention_days = 1
  ## Pictures of a desktop each second at most: from 0.1 to 2.
  #desktop_rate = 1
  ## The most one desktop recording stores, in MiB.
  #max_desktop_session_mb = 1024
  ## The most all desktop recordings of one organization store, in MiB.
  #max_desktop_organization_mb = 10240
  ## The memory all desktop recordings of this server may take, in MiB. Default: a quarter of the machine's memory,
  ## at least 256.
  #desktop_memory_mb = 0
```

### Where desktop recordings are kept

Server 0.38.0 and later. Recordings of remote desktops are not kept in the database: an hour can
take hundreds of MB. Each part is encrypted with the recording's own key before it is written, so whoever can read the
store sees only encrypted files.

```toml
[recordings]
  ## "directory", "gcs" or "none".
  #desktop_store = "directory"
  ## For "directory": an absolute path.
  #desktop_directory = "/var/lib/rport/desktop-recordings"
  ## For "gcs": the bucket.
  #desktop_bucket = "<bucket>"
```

* **A directory** is the default on a standalone server: `desktop-recordings` in the data directory. Files and
  directories are created readable by the server's user only.
* **A cluster** (`[storage] backend = "postgres"`) keeps no desktop recordings unless a store is set. With
  `"directory"`, set `desktop_directory`, and give every node the same shared directory at that path, for example an
  NFS mount. The store holds a random ID (the file `store-id`), made by the first node that looks for it, so that a
  node that doesn't share the directory can be found.
* **A Google Cloud Storage bucket** (`"gcs"`): the server uses the machine's own service account, and stores no key.
  The account needs `storage.objects.create`, `get`, `list` and `delete` on the bucket, for example the role Storage
  Object User. Keep the bucket private.

The server writes a part at most every 10 seconds while the screen changes, and more often only while more than 2 MiB
change in 10 seconds: about 360 writes per recorded hour, about 600 while scrolling without a pause, none while nothing
changes. In a bucket that is at most a few tenths of a cent per recorded hour in write operations. Every 6 hours a node
lists the store to delete files that no recording counts (after a day) and to finish deletions that stopped halfway.

When an organization is deleted, its desktop recordings' files are deleted before its rows.

At start the server writes, reads and deletes a test file in the store. If that fails, it logs an error that says
what failed, and desktops can't be recorded on that server until it is fixed and the server restarted.

Recording a desktop takes memory while it runs: up to about 100 MiB for 1920x1080 and 315 MiB for 3840x2160, most
of it only while a picture as large as the screen arrives. Measured, a desktop of 1920x1080 held about 40 MiB, three
about 105 MiB, and one of 4096x2160 about 140 MiB. The server keeps the most for each desktop it records, gives it back
when the recording ends (also one that fails while its desktop stays open), and records no more than fit in
`desktop_memory_mb`: a server with 2 GB of memory records five desktops of 1920x1080 at once by
default. A screen larger than 4096x2160 (more than the website asks for) isn't recorded.

Every minute, each node of a cluster writes the ID of its store in the database and compares it with the IDs the
other live nodes wrote. A node that writes none (just started, its store failed its check, no store, or 0.37) counts
for nothing. When the IDs differ, such as with a node added later with a directory of its own, the nodes that see the
store most nodes see keep recording; of a tie, the choice falls on one store the same way on every node. The others
log which nodes they differ from, record no desktops and open none that must be recorded, until it is fixed. If the
database doesn't answer, a node keeps its last answer.

In a cluster, update every node before turning recording on: nodes of an older version don't record, and don't refuse
terminals or desktops that must be recorded. The setting of desktops can't be turned on while a node runs an earlier
release, or while a node sees another store. A node that runs only the API process isn't listed among the live
nodes, so it can't be compared: give it the same store. A terminal stays on the node that opened it; with the load balancer's session
affinity, a dropped connection comes back to it (see [the terminal](/docs/remote-access/terminal/)).
