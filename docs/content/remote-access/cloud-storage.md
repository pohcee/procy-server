---
title: "Cloud storage"
weight: 8
slug: cloud-storage
---
{{< toc >}}

{{< hint type=note >}}
**Beta.** Cloud storage is new. It needs version 0.44.0 or later of the Procy client on the device, and of the Procy
server if you host it yourself. Keep a backup of important files, and
[tell us](https://github.com/pohcee/procy-server/issues) if something goes wrong.
{{< /hint >}}

Cloud storage connects a device to a bucket in your own Google Cloud Storage. It does two things:

* **Copies.** Copy a folder of a device, or a shared drive on its network, to a bucket. One way, or both ways with
  deletions. Copies run on a schedule, and the first one may be very large.
* **Cloud drives.** Make a drive letter or a folder on the device whose contents are a bucket. Programs on the device
  open and save files there as on a local disk. A cache on the device's disk keeps saving fast.

Both are set up on the website, on the device's **Files → Cloud storage** tab. The device does the work. To give many devices the
same copies and cloud drives at once, use a [device profile](/docs/devices/device-profiles/#cloud-storage).

To copy the backups that a device already makes, and keep one per week, see [backups](/docs/devices/backups/). A copy
keeps a whole folder in step with the bucket; a backup copies only the newest backup in a folder, on a schedule, and
devices can't delete anything there.

For one storage place that all sites and people of the organization share, which people also open as a drive on their
own computer, see [shared storage](/docs/remote-access/shared-storage/). Copies and cloud drives can go into it too.

## Where your files go

```text
 site                                                         Google Cloud
┌───────────────────────────────────────────┐               ┌───────────────────┐
│ device: Procy client ── folder / NAS      │ ── HTTPS ───▶ │ your bucket       │
│           └─ cloud drive (Z:)             │ ◀── direct ──▶│                   │
└─────────────▲─────────────────────────────┘               └───────────────────┘
              │ settings, short-lived access, status
       ┌──────┴──────┐
       │ Procy       │  never receives file contents
       └─────────────┘
```

File contents go directly between your device and your Google Cloud Storage bucket; Procy servers never receive them.
Procy keeps the bucket's name, the settings, the status the device reports, the file paths in error messages and, if
you choose, the service account key, encrypted.

So a large first copy runs at the speed of the site's own internet connection, and doesn't count toward your Procy
transfer. Google bills you for the bucket.

## Names

| Name | What it is |
| --- | --- |
| **Storage location** | a bucket, with an optional folder in it, and how devices reach it. Set up once for the organization |
| **Copy** | a folder or shared drive of one device, copied to a folder of a storage location on a schedule |
| **Cloud drive** | a folder of a storage location that appears as a drive or folder on one device |
| **Add-only location** | a storage location where devices can add and read files, but never change or delete one. [Backups](/docs/devices/backups/) need one |

## Set up a bucket

You need a Google Cloud project with billing, and the [`gcloud`](https://cloud.google.com/sdk/docs/install) command.
Procy doesn't create buckets. The examples use the project `example-project` and the bucket `example-archive`.

### 1. Create the bucket

```shell
gcloud storage buckets create gs://example-archive --project=example-project \
  --location=europe-west1 --uniform-bucket-level-access
```

Choose a location near your devices: traffic between regions, and to the internet, costs more.

### 2. Keep deleted files for a while

A two-way copy, a **Mirror** copy and a cloud drive delete files in the bucket when they are deleted on the device. Make
sure that a mistake can be undone:

* **Soft delete** keeps deleted files for a number of days. Google turns it on for new buckets, for 7 days, unless your
  organization changed that. To set it yourself:

  ```shell
  gcloud storage buckets update gs://example-archive --soft-delete-duration=14d
  ```

* **Object versioning** also keeps the versions that a file had before it was replaced. Add a lifecycle rule that
  deletes old versions after some time, or they are kept, and billed, for ever.

  ```shell
  gcloud storage buckets update gs://example-archive --versioning
  ```

**Check access** on the website shows how long deleted files can be recovered.

### 3. Give access

Choose how devices reach the bucket. You can't mix them in one storage location, but you can have several locations for
the same bucket.

| Access | Procy keeps | The device gets |
| --- | --- | --- |
| **Service account key** (the default) | the key, encrypted in the organization's [vault](/docs/automation/vault/) | only tokens that last an hour and work only in this bucket and folder |
| **Procy's Google account** | nothing secret: you give Procy's own Google account access to the bucket | the same short tokens as with a key |
| **The device's own access** | nothing secret | nothing from Procy: it uses Google credentials that are already on it |

**With a service account key**, make a service account, give it access to the bucket, and make a key:

```shell
gcloud iam service-accounts create procy-storage --project=example-project \
  --display-name="Procy cloud storage"

gcloud storage buckets add-iam-policy-binding gs://example-archive \
  --member=serviceAccount:procy-storage@example-project.iam.gserviceaccount.com \
  --role=roles/storage.objectUser

# Optional: lets Check access read the bucket's soft delete setting
gcloud storage buckets add-iam-policy-binding gs://example-archive \
  --member=serviceAccount:procy-storage@example-project.iam.gserviceaccount.com \
  --role=roles/storage.legacyBucketReader

gcloud iam service-accounts keys create procy-storage.json \
  --iam-account=procy-storage@example-project.iam.gserviceaccount.com
```

Give the role on the bucket, not on the project, so the key opens this bucket only. Upload `procy-storage.json` in the
next step, then delete the file. If your organization doesn't allow service account keys, use Procy's Google account or
the device's own access.

**With Procy's Google account**, you keep no key at all. The website shows this choice only when the server offers it.
It shows the account's email and the commands to run, with your bucket and organization filled in:

```shell
gcloud storage buckets add-iam-policy-binding gs://example-archive \
  --member=serviceAccount:<Procy's account> --role=roles/storage.objectAdmin
gcloud storage buckets add-iam-policy-binding gs://example-archive \
  --member=serviceAccount:<Procy's account> --role=roles/storage.legacyBucketReader
gcloud storage buckets update gs://example-archive --update-labels=procy-organization=<organization id>
```

Procy's account is the same for every organization. So the bucket must carry the label
`procy-organization=<organization id>`, which says that it belongs to your organization: no other organization can use
your bucket through Procy. Procy reads the label before it adds the location, and before it gives a device new access.
See [access without a key](/docs/devices/backups/#access-without-a-key).

**With the device's own access**, the device uses, in this order:

1. the key file in `google_credentials` of its [`[storage]` settings](/docs/devices/cloud-storage/);
2. the file named by the `GOOGLE_APPLICATION_CREDENTIALS` environment variable of the Procy client;
3. gcloud's application default credentials (`gcloud auth application-default login`) of the account the client runs
   as;
4. on a Google Cloud VM, the VM's service account. The VM needs the storage access scope "Read Write" or "Full".

Give that account `roles/storage.objectUser` on the bucket, or `roles/storage.objectViewer` if it only downloads.
Procy can't check this access for you: each copy and cloud drive shows what the device found.

{{< hint type=warning >}}
**The device's own access lends its Google identity to your administrators.** The organization's administrators can
set up a copy or cloud drive on the device for any bucket that the device's account can reach, not only the ones you
had in mind. Limit it with `allowed_buckets` in the device's
[`[storage]` settings](/docs/devices/cloud-storage/#the-settings), and give the device's account roles only on the
buckets it needs.
{{< /hint >}}

### 4. Add the storage location

**Settings → Cloud storage → Add location**. Enter:

* **Name**, such as "Archive".
* **Bucket**: its name, `example-archive`.
* **Folder in the bucket** (optional): devices see only this folder, such as `procy/`. Empty for the whole bucket.
* **Access**: upload the key file, choose Procy's Google account, or choose the device's own access.
* **Devices can only add files** (optional): see [add-only locations](#add-only-locations).

The key is never shown again. To replace it, upload a new one. With a key or Procy's Google account, Procy then checks the
access: it lists the folder, writes and deletes a 1-byte file `.procy-check-…` in it, and reads the bucket's soft delete
setting. It shows which of these worked. **Check access** in the location's menu does it again.

Changing the bucket or the folder of a location, and deleting it, is refused while copies or cloud drives use it. The
message lists them.

**A storage location is the boundary between sites.** Every device with a copy or cloud drive on a location can read
and write everything under the location's folder, not only its own copy's folder: the tokens that Procy makes are
limited to the location's bucket and folder. Devices that only download or have only read-only drives on it get
read-only access. To keep sites or departments apart, give each its own location, with its own folder (or bucket), such
as `site-1/` and `site-2/`. In an [add-only location](#add-only-locations), each item reaches only its own folder.

### Add-only locations

With **Devices can only add files**, devices get access that can add files and read them, but never change or delete
one. A device that is broken into can't harm what is already in the bucket. It works with a key and with Procy's Google
account, not with the device's own access.

[Backups](/docs/devices/backups/) need such a location. Besides backups, it takes only Upload copies with **Keep**,
Download copies and read-only cloud drives. Copies that delete or change files in the bucket, and drives that write,
can't use it. **Check access** also tries to delete its test file with a device's access: **Devices can't delete files,
as it should be** is the good result.

In an add-only location, each copy, cloud drive or backup gets access to its own folder only, not to the whole
location. So devices can share the location without reading each other's backups. An item whose folder is the
location's top still reaches the whole location: give each one a folder of its own.

An add-only location can't share its folder with another storage location of the organization in the same bucket: not
the same folder, one inside it or one around it. [Shared storage](/docs/remote-access/shared-storage/) can't be in an
add-only location.

## Copies

Open the device, its **Files → Cloud storage** tab, and click **Add copy**.

| Setting | Choices | Default |
| --- | --- | --- |
| **From** | a folder on the device (`D:\Exports`, `/srv/exports`, `\\nas01\exports`), or a saved shared drive and a folder in it | — |
| **To** | a storage location, or [shared storage](/docs/remote-access/shared-storage/#copies-and-cloud-drives-on-devices), and a folder in it | `<device name>/<last part of the folder>/` (in shared storage `devices/<device name>/<last part of the folder>/`), or a free one ([below](#one-folder-one-writer)) |
| **Direction** | **Upload** (device → bucket), **Download** (bucket → device), **Both ways** | Upload |
| **Deletions** (one way) | **Keep**: a file deleted at the source stays at the other side. **Mirror**: it is deleted there too, if this copy copied it | Keep |
| **When both sides changed a file** (both ways) | **Keep both**, **Newer wins**, **Device wins**, **Bucket wins** | Keep both |
| **Check every** | 1 minute to 24 hours | 5 minutes |
| **Only during a daily window** | from and until, in the device's local time, such as 20:00 to 06:00 | always |
| **Speed limit** | Mbit/s | no limit |
| **Skip files named** | one pattern per line; `*` stands for any characters | `~$*`, `*.tmp`, `Thumbs.db`, `desktop.ini`, `.DS_Store` |
| **Stop and ask if a run would delete more than** | a percentage of the files | 25 % |

Each copy shows its state, its last run, the files and bytes in sync, how many conflicts it saved, and the errors of
its last run (up to 20 paths). Its menu has **Run now**, **Pause** and **Resume**, **Edit** and **Delete**.

**Delete** stops the copy. It deletes nothing, in the bucket or on the device. The device keeps the copy's index for 7
days, in case it comes back.

### One folder, one writer

In one storage location, two copies or cloud drives may not use the same folder, or one inside the other (`a/` and
`a/b/`; the location's top holds every folder), when at least one of them writes to the bucket: an Upload or two-way
copy, or a cloud drive that isn't read-only. They would overwrite and delete each other's files. This holds across all
the devices of the organization. Download copies and read-only drives may share a folder.

Adding or editing such a copy or drive is refused, with a message that lists the copies and drives in the way. Choose
another folder. The default folder of a new copy avoids a taken folder: if `web-01/Exports/` is taken, it becomes
`web-01/Exports 2/`, then `web-01/Exports 3/`. It can't avoid a cloud drive that writes to the whole location, or to
the device's folder (`web-01/`): give such a drive a folder of its own, or read-only access.

### Direction and deletions

* **Upload**: the bucket gets what the device has. A file changed in the bucket is replaced by the device's version
  the next time Procy compares the whole bucket (see [large copies](#large-copies)). Files that are only in the
  bucket stay, unless they were copied there from the device and then deleted on it, with **Mirror**.
* **Download**: the device gets what the bucket has. The same, the other way.
* **Both ways**: changes on either side go to the other one, deletions too. It is a true two-way sync, so it has no
  Deletions setting.

**Mirror** deletes at the destination only files that this copy copied and that were later deleted at the source.
Files it never copied, such as files that were in the bucket folder before, or that someone else put there, are never
deleted. A two-way copy likewise never deletes a file it has no record of: a file found on one side only is copied to
the other.

### Both ways: the rules

Procy keeps, for each file, the state that both sides last agreed on. A run compares each side with it:

| Device | Bucket | What happens |
| --- | --- | --- |
| changed | unchanged | uploaded |
| unchanged | changed | downloaded |
| changed | changed, to the same content | nothing moves |
| changed | changed | **When both sides changed a file** decides |
| new | new, different | **When both sides changed a file** decides |
| deleted | unchanged | deleted in the bucket |
| unchanged | deleted | deleted on the device |
| deleted | changed | downloaded: a change beats a deletion |
| changed | deleted | uploaded |

When both sides changed a file:

| Choice | What happens |
| --- | --- |
| **Keep both** | the device's file keeps its name on both sides; the bucket's version is saved next to it (below) |
| **Newer wins** | the version that was modified last is kept on both sides; the device's when the times are equal |
| **Device wins** | the device's version is kept on both sides |
| **Bucket wins** | the bucket's version is kept on both sides |

With **Keep both**, the bucket's version is saved on both sides as `name (conflict, bucket, 2026-12-25 14.03).ext`. The
time is the device's local time; `, 2`, `, 3` and so on are added when the name is taken.

**Newer wins** compares the files' modified times, so a device whose clock is wrong picks the wrong winner.

Only **Keep both** keeps both versions. With the others, the version that loses is gone, unless the bucket keeps
deleted or old versions (see [step 2](#2-keep-deleted-files-for-a-while)), or the device has a backup.

### Held: a run that would delete a lot

A run stops before it changes anything, and the copy shows **Held**, when:

| Reason | What Procy saw |
| --- | --- |
| The folder to copy from is missing | the folder isn't there, but files were copied before. A disk or shared drive may be disconnected |
| The folder to copy from is empty | it is there and empty, and the run would delete files at the other side |
| The bucket folder is empty | it is empty, and the run would delete files on the device |
| A new index | the copy's index is new or was rebuilt (see [large copies](#large-copies)), and the run would delete files |
| Too many deletions | the run would delete more than the set percentage of the copy's files |
| Procy storage is full | the copy uploads into [shared storage in Procy storage](/docs/remote-access/shared-storage/#the-size-limit-procy-storage), which is over its size limit. It starts again by itself once there is room; there is no **Continue** |

An empty source or bucket folder holds a run that would delete files, whatever the index records. The first run
after a new or rebuilt index never deletes anything without **Continue**. A run that deletes 10 files or fewer is
never held for the percentage. A percentage of 0 or 100 turns that check off; the others still hold.

Look at what happened. If the deletions are right, click **Continue**: the run goes on, this time. **Cancel and pause**
pauses the copy and deletes nothing. For too many deletions, raising the percentage in **Edit** lets the
next run go on too.

### The daily window

A run only starts inside the window. Files that are being copied when the window closes are finished; the rest waits
for the next window. **Run now** outside the window waits for it too. Without a window, the copy runs at any time.

### Large copies

Copies are made for folders with many files and for first copies of terabytes.

* **Nothing is copied twice.** A file with the same size and content (CRC32C) on both sides is never transferred. So if
  the bucket already has the files, for example from `gcloud storage rsync`, the first run only compares them.
* **Interrupted uploads continue.** Files over 8 MiB are uploaded in parts. After a restart of the device, of the
  client, or a lost connection, the upload continues where it stopped, for up to six days.
* **Unchanged files aren't read again.** The device keeps an index of what it copied. A file whose size and modified
  time are unchanged isn't read.
* **The bucket isn't listed every run.** An Upload copy lists the bucket on its first run, then once a day, after a
  run that didn't finish cleanly, and when the bucket refused a write because something changed there. In between it
  trusts its index, so a run over a million unchanged files makes no request to Google at all. Download and two-way
  copies list the bucket every run.
* **Files being written wait.** A file changed in the last 10 seconds is left for the next run.
* **Several files at once.** 8 by default; the device's `max_parallel` setting changes it.
* **Checked content.** Every upload carries its CRC32C, so Google refuses a file that changed on the way. Downloads are
  written to a temporary file `.procy-….tmp` next to the file, checked, and then renamed into place. Nothing in the
  bucket that changed meanwhile is overwritten: Procy looks again in the next run.

The index is in the device's data folder, `storage/copies/<copy id>`. If it is deleted, the next run compares both
sides completely. Files that are already the same aren't copied again, and that run deletes nothing without
**Continue**.

Memory use doesn't grow with the number of files. A 32-bit device can copy up to about 10 million files in one copy.

### What isn't copied

* **Links and special files** (symbolic links, Windows junctions, devices, and cloud placeholders that can't be read)
  are left alone. They are never deleted on either side.
* **Names the other side can't hold**, such as `a:b.txt` on Windows, are skipped. They are listed in the copy's errors,
  never renamed.
* **Hard links and permissions.** A file with two hard links is copied twice. Files in the bucket have no owner or
  permissions; files the device downloads get the folder's defaults.
* **The modified time is kept**, in the object's `goog-reserved-file-mtime`, as `gcloud storage` does.
* **Empty folders** become `folder/` objects in the bucket, as the Google Cloud console makes them.
* **Skipped files** and the temporary files `.procy-*.tmp`.

### A shared drive as the source

A copy can read a shared drive that is [saved on the device's Drives tab](/docs/remote-access/drives/#save-a-shared-drive).
The device then receives the shared drive's password to read it. It is sealed so that only this device can open it,
kept only in the device's memory, and dropped when the copy is deleted. The device reads the share as the drive does:
signed, encrypted when the file server offers it, never as a guest.

If you don't want the device to receive the password, have the device's operating system connect the share, and copy
it as a folder: `\\nas01\exports`, or `/mnt/exports` on Linux. The Procy client must be able to read it as the account
it runs as. On Windows that is Local System, which reaches a share with the computer's own account in a domain.

## Cloud drives

{{< hint type=note >}}
Cloud drives work on Linux (amd64 and arm64) and Windows devices. They need the `procy` program next to the Procy
client, which the installers put there. See [the device side](/docs/devices/cloud-storage/#cloud-drives).
{{< /hint >}}

Open the device, its **Files → Cloud storage** tab, and click **Add cloud drive**.

| Setting | Choices | Default |
| --- | --- | --- |
| **Storage location** | a storage location, or shared storage, and a folder in it | — |
| **As a drive letter** or **In an empty folder** | Windows: a letter (`Z:`) or an empty folder; Linux: an empty folder (`/mnt/x`) | Windows: a free letter |
| **Read only** | yes or no | no |
| **Local cache**, **At most** | how much of the device's disk the cache may use, in GiB (1,024 MiB) | 10 GiB |
| **Leave free on disk** | the cache leaves at least this much of the disk free | 1 GiB |
| **Keep unused files for** | files nobody opened for this long are dropped from the cache | 7 days |
| **Upload after** | seconds a file must be closed and unchanged before it is uploaded | 5 seconds |
| **Refresh folder listings after** | how long a folder listing is trusted; changes others make in the bucket show up after this long | 60 seconds |
| **For all users of the device** | on: every account of the device sees the drive; off: only the account of the Procy client | on |

A folder is made if it doesn't exist. On Windows, without a choice, the drive gets the first letter from `Z:` down that
no other cloud drive of the device has. Procy can't see which letters are taken on the device: pick one that isn't.

Each drive shows whether it is mounted (or why not), the cache it uses, the files that wait to be uploaded, the
conflicts it saved, and its last errors.

### How it behaves

* **Reading.** Files are read in pieces, as programs ask for them, and kept in the cache. Opening a 10 GB file to read
  its first page reads only that page.
* **Saving.** A file is saved to the cache first, and uploaded once it has been closed and unchanged for **Upload
  after**. Programs never wait for the network.
* **Restarts and breaks.** Files that aren't uploaded yet stay in the cache, also when the device or the client
  restarts, and are uploaded when the bucket can be reached again. Files that are in the cache can still be read while
  the bucket can't.
* **Changed by someone else.** If a file was changed in the bucket after a program on the device read it, the save
  doesn't replace it: it goes to a copy next to it with "conflict" in its name.
* **Folders.** A folder is a name that the files in it start with, or a `folder/` object. So buckets written by other
  programs look right. Renaming a file copies it and deletes the old one. Renaming a folder renames each file in it,
  one after another: for a moment, others see some files under each name.
* **Space.** The drive shows the free space of the cache's disk. The bucket has no size.
* **Who sees it.** On Windows the drive belongs to the Procy client's service and every account sees it, as a network
  drive. On Linux, **For all users** needs `user_allow_other` in `/etc/fuse.conf`, or the client running as root.
  Without it, only the client's account sees the drive, and its status says so. Files show as owned by the client's
  account.

**Delete** waits until every file that waits has been uploaded, up to 10 minutes, then removes the drive. Nothing is
deleted in the bucket. Files that couldn't be uploaded by then stay in the device's cache folder.

### Not for everything

Don't keep these on a cloud drive:

* databases, disks of virtual machines and Outlook data files (`.pst`);
* files that several programs or computers write at the same time. Two cloud drives on the same bucket don't lock files
  for each other.

Copy those with the program's own backup instead.

## The Tunnels page

The **Tunnels** page shows drives and cloud storage too:

* On the **map**, each device shows its mapped drives, cloud drives and copies. Each storage location is a cloud on the
  right, with a line to every device that uses it. The line moves while files are copied or uploaded, and is red and
  dashed when something needs attention. Click a device to see its drives and copies, with buttons to **Map drive** and
  to open **Cloud storage**.
* In the **list**, choose **Drives** to list the mapped drives (who mapped them, from which computer), the cloud drives
  and the copies, by device. Each links to its tab. [Shared storage](/docs/remote-access/shared-storage/#open-drives)
  that people have open on their computers is listed too.

## States and troubleshooting

### States of a copy

| State | Meaning |
| --- | --- |
| **Waiting for the device** | the device hasn't reported the copy yet. It gets the settings when it is online |
| **Waiting** | until the next run, or until the window opens |
| **Scanning** | comparing the device with the bucket |
| **Copying** | files are moving; it shows how many and how much is left |
| **Up to date** | the last run finished |
| **Held** | see [held](#held-a-run-that-would-delete-a-lot) |
| **Paused** | someone paused it |
| **Error** | the run failed; the message says why |
| **Refused** | the device didn't take it; see below |

### States of a cloud drive

| State | Meaning |
| --- | --- |
| **Mounted** | in use; it says how many files wait to be uploaded |
| **Mounting** | starting |
| **Not mounted** | the message says why |
| **Stopping** | uploading what waits before it is removed |

When the device is offline, both show its last report, with its time.

### Common problems

| Message or symptom | What to do |
| --- | --- |
| "Update the Procy client on NAME to 0.44.0 or newer to use cloud storage." | [Update the client](/docs/devices/client-pairing/#updating-clients). Older clients keep working; they just don't get cloud storage |
| Refused: "Not allowed by this device's configuration" | not in `allowed_paths` or `allowed_buckets`, a protected folder, or receiving files is off. See [the device side](/docs/devices/cloud-storage/#what-the-device-refuses) |
| Saving says another copy or cloud drive uses the same folder | another copy or drive of the location uses the same folder, or one inside or around it, and one of them writes. See [one folder, one writer](#one-folder-one-writer) |
| A shared drive copy stopped: wrong password | it waits until the saved password changes, the copy is edited, or **Run now** |
| "NAME has cloud storage turned off in its configuration" | `[storage] enabled = false` in its `rport.conf`, or a mistake there |
| Refused: unsupported | a cloud drive on a device that can't run one: not Linux or Windows, or no usable `procy` next to the client |
| Refused by the server | the location or saved shared drive is gone, the vault is locked, or the key can't make a token. The message says which |
| "The bucket doesn't have your organization's label yet" | with Procy's Google account: run the label command that the website shows, then save again |
| Saving says the storage location is add-only | only backups, Upload copies with **Keep**, Download copies and read-only drives may use it. See [add-only locations](#add-only-locations) |
| 403 or "permission denied" from Google | the account lacks the role on the bucket. **Check access** shows what works |
| Can't write files | only Download copies and read-only drives work. Give `roles/storage.objectUser`, not `objectViewer` |
| Held: the folder is missing or empty | reconnect the disk or share. **Continue** only if it really is empty now |
| Some files are listed as errors | names the other side can't hold, or files that were locked. Other files are still copied |
| The drive is seen only by the client's account (Linux) | add `user_allow_other` to `/etc/fuse.conf` |

The device's log has the details: see [logs](/docs/devices/cloud-storage/#logs).

## Costs

Google bills you for the bucket: storage, operations (each list, read and write is a request), and data that leaves
Google's network or crosses regions. Uploading into Google is free of transfer charges; downloading to a device isn't.
Soft delete and old versions are billed as stored data while they are kept. See
[Google's pricing](https://cloud.google.com/storage/pricing).

Procy carries none of the data, so cloud storage costs nothing on the Procy side and doesn't count toward your
[transfer](/docs/hosted/billing-and-usage/).

Copies keep Google's request count low: an Upload copy lists the bucket once a day, not every run, and unchanged files
make no request. A Download or two-way copy lists its folder in the bucket every run, one request per 1,000 files, so
choose a longer **Check every** for large two-way copies.

## Security and privacy

* **File contents go directly between your device and your Google Cloud Storage bucket; Procy servers never receive
  them.** They are encrypted with HTTPS on the way.
* **The service account key** is kept encrypted in the organization's vault and never shown again. It never goes to a
  device. The server uses it to make tokens that last an hour and that Google limits to the location's bucket and
  folder: read-only for Download copies and read-only drives.
* **Procy's Google account** needs no key. It uses only buckets that carry your organization's label, and the server
  limits its tokens to the location's bucket and folder, as with a key.
* **Add-only locations** give devices tokens that can add and read files, never change or delete one, and only in
  their own item's folder.
* **The storage location is the security boundary.** A device with any copy or cloud drive on a location can read
  and write everything under the location's folder, not only its own copy's or drive's folder (read only, if all it
  has there are Download copies and read-only drives). Use one location per site or folder to keep sites apart.
* **The device's own access** lends the device's Google identity to the organization's administrators, for any
  bucket that the device's account can reach. Limit it with `allowed_buckets` on the device.
* **Secrets for one device.** Tokens and share passwords are sealed with a key that only the device has
  (`storage.key` in its data folder). Procy servers that pass them on can't open them. The device keeps them in memory
  only.
* **The device decides too.** `[storage] enabled = false` in its `rport.conf` turns cloud storage off (it is off by
  default when remote commands are off), and `allowed_paths` and `allowed_buckets` limit what the website can set up.
  System folders and the client's own folders are always write-protected. See
  [the device side](/docs/devices/cloud-storage/).
* **Who may.** Everybody who can see a device sees its copies and cloud drives. Only administrators add, change, run
  and delete them. Only administrators with the `vault` permission manage storage locations. See
  [permissions](/docs/hosted/permissions-model/#cloud-storage).
* **The audit log** has every change to locations, copies and drives, and every **Run now**, **Pause**, **Resume** and
  **Continue**. It never has a key, a token or a password.

As with commands and scripts, an administrator can already run anything on a device. Cloud storage doesn't change
that. Turn it off on devices that must never copy files out.

## Through the API

The API has everything the website does. See the [API reference](/docs/api/) (*Cloud Storage*):

| Endpoint | What it does |
| --- | --- |
| `GET`, `POST /storage/locations`; `GET`, `PUT`, `DELETE /storage/locations/{id}` | storage locations |
| `POST /storage/locations/{id}/check` | check a location's access |
| `/backups` | [backups](/docs/devices/backups/#through-the-api) |
| `GET /storage` | every copy and cloud drive you can see, with its status |
| `GET /clients/{id}/storage` | a device's copies and cloud drives, and whether it supports them |
| `GET`, `POST /clients/{id}/storage/copies`; `GET`, `PUT`, `DELETE …/copies/{copy_id}` | copies |
| `POST …/copies/{copy_id}/run`, `/pause`, `/resume`, `/continue` | Run now, Pause, Resume, Continue |
| `GET`, `POST /clients/{id}/storage/drives`; `GET`, `PUT`, `DELETE …/drives/{drive_id}` | cloud drives |

A copy or cloud drive into [shared storage](/docs/remote-access/shared-storage/#through-the-api) has the location id
`shared`. `GET /storage/locations` doesn't list it.

```shell
curl -s -u 'you@example.com:<api-token>' -X POST \
  https://procy.sh/api/v1/clients/<client-id>/storage/copies/<copy-id>/run
```

## From the command line

[`procy`](/docs/api-and-cli/cli/#procy-storage) 1.15.0 or later:

```shell
procy storage locations          # the storage locations, and how devices reach them
procy storage list               # every copy and cloud drive, with its state
procy storage list file-server   # those of one device
procy storage run COPY           # start a copy now
procy storage pause COPY
procy storage resume COPY
procy storage continue COPY      # let a held copy go on
```

## Self-hosted servers

Cloud storage is on by default. The server needs outbound HTTPS to Google for locations with a key. See
[cloud storage](/docs/self-hosting/fine-tuning-the-server/#cloud-storage) in the server settings.

If you turn cloud storage off on the server, or go back to a server older than 0.44, the devices of 0.44 that connect
to it stop all their copies and cloud drives, also those that use the device's own access. Nothing is deleted: the
copies' indexes and the drives' caches stay on the devices, for when it is on again.
