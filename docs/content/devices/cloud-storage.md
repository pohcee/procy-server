---
title: "Cloud storage on a device"
weight: 27
slug: cloud-storage
---
{{< toc >}}

{{< hint type=note >}}
**Beta.** Cloud storage needs version 0.44.0 or later of the Procy client.
{{< /hint >}}

[Cloud storage](/docs/remote-access/cloud-storage/) copies folders of a device to a Google Cloud Storage bucket, and
makes cloud drives on it. It is set up on the website, but the device does the work, and its `rport.conf` decides what
the website may set up. This page is about the device side.

Copies and cloud drives into the organization's [shared storage](/docs/remote-access/shared-storage/) work the same way
on the device: shared storage is one more storage location for it, with the id `shared`.

## The settings

Cloud storage is in clients from 0.44.0. The `[storage]` section of `rport.conf` sets it. These are the defaults:

```toml
[storage]
  ## On when [remote-commands] is on (its default); with remote commands off, off unless set to true
  #enabled = true
  ## Only these folders (with everything in them) may be copied or used for cloud drives. Not set: any.
  #allowed_paths = []
  ## Only these buckets may be used, exactly as named. Not set: any.
  #allowed_buckets = []
  ## A Google key file, for storage locations with the device's own access
  #google_credentials = ''
  ## The procy program that runs cloud drives, when it isn't next to rport
  #procy_path = ''
  ## Files that one copy transfers at once, 1 to 64
  #max_parallel = 8
```

Restart the client after a change. The section may appear only once in the file; on Linux and Windows the installers
put it before `[file-reception]`.

| Setting | What it does |
| --- | --- |
| `enabled` | `false` turns cloud storage off: the website can't set up anything on this device. Not set: on, but off when `[remote-commands] enabled = false` |
| `allowed_paths` | the folders that copies and cloud drives may use, with everything in them; `\\host\share` for shared drives; `Z:` for a letter |
| `allowed_buckets` | the bucket names that may be used. Set it on devices that use their own Google access (below) |
| `google_credentials` | an absolute path to a Google key file, for [the device's own access](/docs/remote-access/cloud-storage/#3-give-access). Only the path is reported to the server, never the file |
| `procy_path` | an absolute path to `procy`, if it isn't next to the client |
| `max_parallel` | how many files one copy transfers at once |

With remote commands off, cloud storage is off too unless `enabled = true` is set.

With [the device's own access](/docs/remote-access/cloud-storage/#3-give-access), the organization's administrators can
use any bucket that the device's Google account reaches. Name the buckets in `allowed_buckets`.

With `allowed_buckets` set, a copy or cloud drive into [shared storage](/docs/remote-access/shared-storage/) is refused
unless shared storage's bucket is in the list too. The refusal names the bucket. In shared storage, devices reach only
the folders of their own copies and drives, with tokens from the server, never with their own Google access. A device
gets one token for the folders it only reads and one for the folders it writes. If one of them would have more than
10 folders, it covers the one folder that holds them all instead, such as `devices/<device name>/`.

A mistake in the section, such as a relative path, turns cloud storage off. The client starts and works as usual
otherwise, and its log says what is wrong.

### Allow only some folders

```toml
[storage]
  allowed_paths = ['D:\Exports', '\\nas01\exports', 'Z:']
  allowed_buckets = ['example-archive']
```

```toml
[storage]
  allowed_paths = ['/srv/exports', '/mnt/archive']
```

With these, a copy of `D:\Exports\2026` is allowed, a copy of `D:\Finance` is not, and a cloud drive may use the letter
`Z:` only. A path is checked after following symbolic links and `..`.

### What the device refuses

The device checks every copy and cloud drive the server sends. One that it refuses shows **Refused** on the website,
with the reason:

| Refusal | Why |
| --- | --- |
| **config**: "Not allowed by this device's configuration" | not in `allowed_paths` or `allowed_buckets`, or a folder or item that isn't allowed (below) |
| **disabled** | `[storage] enabled = false`, or the section has a mistake |
| **unsupported** | a cloud drive on a device that can't run one (see [cloud drives](#cloud-drives)) |
| **invalid** | a setting the device can't use, such as a malformed window |

Whatever `allowed_paths` says, the device also refuses:

* any folder that is, or holds, the client's data folder, which holds its keys;
* as the folder a copy reads from, one that is or holds the client's data folder or its configuration file;
* a path that goes through a Windows junction or another mount point;
* with `[file-reception] enabled = false`: Download and two-way copies, and cloud drives that aren't read-only. The
  device then takes nothing in from cloud storage, as it takes no files sent to it;
* as a folder that a copy writes into (Download and two-way copies) or a cloud drive's folder: the root of a disk, such
  as `C:\` or `/`, a write-protected folder (below), and a folder that is, is in, or holds a `protected` folder of
  [`[file-reception]`](/docs/automation/file-reception/).

The write-protected folders are always there, whatever `[file-reception]` says:

| System | Folders |
| --- | --- |
| Linux, Unix | `/etc`, `/boot`, `/bin`, `/sbin`, `/lib`, `/lib32`, `/lib64`, `/usr`, `/root`, `/var/spool/cron`, `/var/lib/rport` |
| Windows | the Windows folder, `Program Files`, `Program Files (x86)`, `ProgramData\Microsoft\Windows\Start Menu` |

And on every system: the client's data folder, the folder of its configuration file and, on Windows, the client's
install folder.

## What the device needs

**Copies** work on every system the client runs on. The device needs HTTPS to `storage.googleapis.com`, and, with its
own access, to `oauth2.googleapis.com` (see [network requirements](/docs/hosted/network-requirements/#cloud-storage)).
Copies use the client's `proxy` setting of `[client]`, or else the system's proxy.

**Shared storage in Procy storage** has a size limit. While it is full, a client of 0.45.0 or later holds its copies
that upload, and starts them again by itself once there is room. Older clients get read-only access then, and their
uploading copies show errors until there is room.

A copy of a shared drive that is saved in Procy reads the share itself, over SMB, port 445, from the device. If the
file server refuses the saved password, the device stops trying, so the account isn't locked out, until the shared
drive's password is changed in Procy, the copy is edited, or someone clicks **Run now**.

### Cloud drives

Cloud drives need Linux on amd64 or arm64, or Windows, and the `procy` program next to the client. The installers of
Linux and Windows put it there (see [procy on a device](/docs/devices/procy-on-a-device/)). The client starts one
`procy storage drive` for each cloud drive, and starts it again if it stops.

* **Linux**: FUSE 3, the package `fuse3`. Containers often have no `/dev/fuse`, and then nothing can be mounted. The
  client runs as the `rport` user, so the drive is the `rport` user's. For a drive that every account sees, add
  `user_allow_other` to `/etc/fuse.conf`. The drive's folder must be empty, or one the `rport` user can create.
* **Windows**: the WinFsp driver, which the installer adds. The drive belongs to the client's service (Local System),
  so every account of the device sees it, as a network drive.

When `procy` is missing or too old, the device's Cloud storage tab says so, and copies still work. Check it on the
device with:

```shell
procy storage capabilities
```

## Where the device keeps things

In the client's data folder (`/var/lib/rport` on Linux, `C:\Program Files\rport\data` on Windows with the installer):

| Path | What it is |
| --- | --- |
| `storage.key` | the device's secrets key, made on the first start (readable by the client only). Tokens and passwords for cloud storage are sealed to it |
| `storage/copies/<copy id>/` | each copy's index: what both sides last agreed on, and uploads in progress |
| `storage/drives/<drive id>/` | each cloud drive's cache, with the files that aren't uploaded yet |

* **Don't copy `storage.key` to another device.** The client never replaces it by itself. If it is lost, the client
  makes a new one at the next start, and the server sends new secrets.
* **Deleting a copy's index** makes the next run compare both sides completely. Nothing is copied again that is the
  same on both sides, and that run deletes nothing without **Continue** on the website.
* **A deleted copy's index** is kept for 7 days, in case the copy comes back.
* **A cloud drive's cache** is removed with the drive once everything is uploaded. If something couldn't be uploaded,
  the cache stays.

The device keeps no list of its copies and drives. After a restart of the client, they start again when the server
sends them, right after the client connects.

* **When the client stops**, cloud drives get one second to unmount and are stopped after three seconds. Files that weren't
  uploaded yet stay in the cache and go up when the drive starts again.
* **A lost connection** changes nothing: copies and drives go on, and report when the device is back.
* **A Procy server without cloud storage** (older than 0.44.0, or with it turned off): when the device connects to
  one, it stops its copies and cloud drives, and deletes nothing. Copies keep their index; drives upload what waits,
  for up to 10 minutes, then unmount and keep their cache. They start again when a server with cloud storage sends
  them.

## Logs

The client logs cloud storage in its log (`/var/log/rport/rport.log`, `C:\Program Files\rport\rport.log`), with
`storage` in each line. What `procy storage drive` logs is there too, under `drive <id>`. The device's Cloud storage tab
on the website shows the last errors of each copy and drive.

## Turn it off

To keep a device from copying anything to cloud storage, or making cloud drives:

```toml
[storage]
  enabled = false
```

Restart the client. Copies and cloud drives stop. Files already copied stay where they are, and nothing is deleted.
Files of a cloud drive that weren't uploaded yet stay in its cache folder. The device's Cloud storage tab says "NAME
has cloud storage turned off in its configuration", and keeps its copies and drives in case you turn it on again.

To remove a cloud drive cleanly, delete it on the website first: the device then uploads what waits before it removes
the drive.

Clients older than 0.44.0 have no cloud storage and need nothing.

### When the server turns it off

If the server's cloud storage is turned off, or the server is older than 0.44, a device of 0.44 that is connected to it
stops all its copies and cloud drives, also those that use the device's own access. Nothing is deleted: the copies'
indexes and the drives' caches stay, with files that weren't uploaded yet, and everything starts again when the
server sends the settings again.
