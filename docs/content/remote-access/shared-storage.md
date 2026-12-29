---
title: "Shared storage"
weight: 8
slug: shared-storage
---
{{< toc >}}

{{< hint type=note >}}
**Beta.** Shared storage is new. People open it with `procy` 1.16.0 or later. If you host Procy yourself, it needs
server 0.45.0 or later. Keep a backup of important files, and
[tell us](https://github.com/pohcee/procy-server/issues) if something goes wrong.
{{< /hint >}}

Shared storage is one storage place for the whole organization. Devices at every site copy folders into it, and people
open it as a drive on their own computer, instead of mapping a drive on each device. Files from many sites end up in
one place, stay reachable while a site is offline, and are a copy outside the site.

* **Devices** copy folders into it, each into its own folder, with the [copies](/docs/remote-access/cloud-storage/#copies)
  of cloud storage. A device can also have it as a [cloud drive](/docs/remote-access/cloud-storage/#cloud-drives).
* **People** open it as a drive on their Windows or Linux computer with [`procy mount shared`](#open-it-as-a-drive).
  What they may read and change is set by their user groups.

It is set up by an administrator under **Settings → Cloud storage → Shared storage**. It is off until an administrator
turns it on. An organization has one shared storage.

## Where your files go

```text
 sites                                     Google Cloud
┌──────────────────────────┐              ┌──────────────────────────┐
│ device ── folder / NAS   │ ── HTTPS ──▶ │ shared storage           │
└──────────────────────────┘              │ (your bucket, or         │
┌──────────────────────────┐              │  Procy storage)          │
│ your computer:           │ ◀─ direct ─▶ │                          │
│ procy mount shared (S:)  │              └──────────────────────────┘
└──────────▲───────────────┘
           │ settings, short-lived access
    ┌──────┴──────┐
    │ Procy       │  never receives file contents
    └─────────────┘
```

Files go directly between devices or people's computers and Google Cloud Storage; Procy servers never receive them. The
server keeps the settings and the rules, and hands out short-lived access that Google limits to the right folders.
Procy doesn't encrypt the files; Google encrypts them at rest. They are plain files that other programs and cloud
services can read.

## Your own bucket or Procy storage

Shared storage lives in one of two places:

| Place | What it is | Who pays |
| --- | --- | --- |
| **Your own bucket** | one of your [storage locations](/docs/remote-access/cloud-storage/#set-up-a-bucket) that uses a service account key, and optionally a folder in it | you pay Google, and keep control |
| **Procy storage** | a folder in a bucket that the server's operators run, with a size limit, for organizations without their own Google Cloud | metered ([below](#usage-and-costs)) |

**Your own bucket**: locations with the device's own access can't be used: people's computers don't have
it. The folder may not be one that the location's copies or cloud drives already use, or one inside or around it, and
no other storage location may use it in the same bucket.

The location's service account also needs two things in Google Cloud, so that people's access stops working after
15 minutes:

* the role **Service Account Token Creator** (`roles/iam.serviceAccountTokenCreator`) on itself;
* the **IAM Service Account Credentials API** (`iamcredentials.googleapis.com`) turned on in its project.

```shell
gcloud iam service-accounts add-iam-policy-binding procy-storage@example-project.iam.gserviceaccount.com \
  --project=example-project --role=roles/iam.serviceAccountTokenCreator \
  --member=serviceAccount:procy-storage@example-project.iam.gserviceaccount.com
gcloud services enable iamcredentials.googleapis.com --project=example-project
```

Without them, people can't open the drive: the message names what is missing, and administrators see it in the
settings for 30 minutes. Copies and cloud drives on devices don't need them.

While shared storage lives in a storage location, that location can't be deleted, and its bucket, folder and access
can't be changed.

**Procy storage** is offered when the server has it (on procy.sh it does). Procy's operators can read the files in Procy
storage. See [privacy](#security-and-privacy).

### Asking for Procy storage

Procy storage costs Procy's operators per organization, so on procy.sh, and on other servers with
[platform operators](/docs/self-hosting/multi-tenancy/#operator-enabled-features), they turn it on for each
organization. Until they do, the setting shows **Turned on by Procy's operators** and **Ask for it**:

1. Turn on the switch (below) to see **Where it lives**, and click **Ask for it**. In **Message** you may write what
   you need it for.
2. Click **Send request**. The operators are emailed. You and the other administrators get their answer by email.
3. While the request is open, the setting shows when it was asked, and **Withdraw**.

If the operators turn it on, you can choose it. If they decline, their answer is shown, with **Ask again**. Only
administrators can ask. Meanwhile you can use your own bucket.

## Turn it on

**Settings → Cloud storage → Shared storage**. Only administrators can change it; everybody else sees the settings, read
only, with their own access and their own open drives.

1. Turn on the switch (**Shared storage is on**).
2. **Name**: what people see as the drive's name. Default: "Shared storage".
3. **Where it lives**: **Procy storage**, or **Your own bucket** with a **Storage location** and, optionally, a
   **Folder in the location** such as `shared/`.
4. Click **Save**.
5. Add rules under **Who can use shared storage** (below). Until then, only administrators can use it.

## Who can use shared storage

Access is given to [user groups](/docs/hosted/users/), with folder rules. Each rule is:

| Field | What it is |
| --- | --- |
| **User group** | the group the rule is for |
| **Folder** | a folder in shared storage, such as `reports/`; empty for **Everything**. A rule covers the folders inside it |
| **Access** | **Read only** or **Read and write** |

Click **Add rule**, fill it in, and click **Save rules**.

* **Administrators** can always read and write everything. Everybody else needs a rule for one of their user groups.
  Without one, they have no access.
* **A person in several groups** gets each folder once, with the widest access any of their groups gives. For example,
  with `staff` **Read only** on **Everything** and `finance` **Read and write** on `reports/`, a person in both groups
  can change files in `reports/` and only read everything else.
* **Folders people may not see aren't shown** on their drive.
* **At most 10 folders per person.** Google limits each access to 10 folders, so rules that would give any person more
  than 10 folders, after merging, are refused. The message names the person: merge rules, or give a wider folder.
  A folder doesn't count if it is inside another of their folders that already gives the same or wider access.
* A group may have one rule per folder, and there are at most 200 rules.
* A rule for a group that doesn't exist yet applies once there is one.

**Changes take effect within 15 minutes**, also on drives that are open: a new rule, a removed rule, a person removed
from a group or from the organization.

## Open it as a drive

{{< hint type=note >}}
`procy mount shared` works on Linux (amd64 and arm64) and Windows, as [`procy mount`](/docs/api-and-cli/cli/#procy-mount)
does. It needs `procy` 1.16.0 or later. On Windows it needs no SSH, only the drive driver WinFsp, which
the [Windows installer](/docs/api-and-cli/cli/#procy-mount) of `procy` adds. On macOS it says it can't be mounted there.
{{< /hint >}}

Sign in with [`procy login`](/docs/api-and-cli/cli/), then:

```shell
procy mount shared S:                     # Windows: as a drive letter
procy mount shared ~/shared               # Linux: in an empty folder
procy mount shared S: --read-only         # change nothing, even where you may
procy mount shared S: --cache-size 20GB   # keep more of what you read on this computer
procy mount                               # your drives, and how to mount shared storage if you can
procy unmount shared
```

| Option | What it does |
| --- | --- |
| `--read-only` | the drive is read only, whatever your rules allow |
| `--cache-size SIZE` | how much of what was only read is kept on this computer, such as `20GB`. Default: 10 GiB |
| `--at-login` | mounts it again each time you sign in to this computer |

`procy mount` without arguments lists your drives and, if shared storage can be mounted here and isn't, how.

The drive works as a [cloud drive](/docs/remote-access/cloud-storage/#how-it-behaves) does:

* **Saving.** A file is saved on your computer first, and in shared storage a few seconds after you save it. Programs
  never wait for the network.
* **Reading.** Files are read in pieces, as programs ask for them, and kept in a cache on your computer.
* **Changed by someone else.** If a file was changed in shared storage after you opened it, your save doesn't replace
  it: it goes to a copy next to it with "conflict" in its name.
* **Read only folders.** In a folder you may only read, programs can't save: the system reports the folder as read
  only. A save that was waiting to go up when your access shrank stays on your computer, and `procy mounts` shows it
  with "Read only: your access to shared storage lets you read this folder, not change it."
* **Breaks.** Files that aren't saved in shared storage yet stay on your computer, also after a restart, and are saved
  when it can be reached again.

Don't keep databases, disks of virtual machines or files that several people write at the same time on it: two drives
don't lock files for each other. See [not for everything](/docs/remote-access/cloud-storage/#not-for-everything).

### Access is checked every 15 minutes

Your computer gets access from the Procy server that Google limits to your folders: read only where you may only read.
`procy` asks for new access at least every 15 minutes. So when a rule is removed or an administrator disconnects you, it
takes effect within 15 minutes:

* **Less access:** saving in a folder you may no longer change fails as read only, and folders you may no longer see
  are gone.
* **No access:** the drive says "You have no access to shared storage" and stops.
* **More than 10 folders:** when your groups change so that you would get more than 10 folders, the drive gets no
  more access until an administrator fixes the rules.
* **Turned off, or can't be used:** the drive says "Shared storage can't be used:" and the server's reason, and stops.
* **Disconnected by an administrator:** the drive says "An administrator ended this session of shared storage." and is
  unmounted.
* **Moved elsewhere by an administrator:** the drive says "An administrator moved shared storage to another place. Mount
  it again: procy mount shared".

In each case, what you saved and couldn't be saved in shared storage yet stays on your computer, in `procy`'s folder
for the drive. `procy` says how many files and where, and saves them when you mount shared storage again. Nothing is
silently dropped.

## Open drives

The website shows who has shared storage open:

* **Settings → Cloud storage → Shared storage**, under **Open drives**: who, on which computer, and read only or not.
  Administrators see everyone's; other people see **Your open drives**.
* **Tunnels**, in the list under **Drives**: each open drive is a **Shared storage** row with the person's computer,
  **Open on a computer** or **Open on a computer, read only**. On the map, shared storage is the cloud of the devices that
  copy into it or have it as a cloud drive; drives on people's computers are only in the list.

Administrators can **Disconnect** a drive. The drive closes within 15 minutes; files that weren't saved yet stay on
that computer. A drive not heard from for 30 minutes (its computer may be asleep or off) is shown as **Not heard from
for a while**. It stays listed for up to 7 days, since its computer may come back with it, so administrators can still
disconnect it meanwhile.

## Copies and cloud drives on devices

Devices copy into shared storage with the copies of cloud storage. Open the device, its **Files → Cloud storage** tab, click
**Add copy**, and choose shared storage (it has the name you gave it) under **To**. Its folder defaults to
`devices/<device name>/<last part of the folder>/`, so each device copies into its own folder. Every direction works:
Upload, Download and Both ways. A device can also have shared storage, or a folder in it, as a **cloud drive**.

* **Only administrators** add copies and cloud drives, as for any storage location. They read and write all of shared
  storage, so no rule is needed.
* **A device reaches only the folders of its own copies and cloud drives** in shared storage, not the rest of it. This
  is stricter than in your other storage locations, where a device reaches the whole location.
* **At most 10 folders per access.** A device gets one access for the folders it only reads and one for the folders it
  writes. If one of them would have more than 10 folders, it covers the one folder that holds them all instead, such as
  `devices/<device name>/`.
* **They follow shared storage.** Copies and drives point to shared storage, not to a bucket: when an administrator
  moves it, they use the new place.
* Devices need the Procy client 0.44.0 or later, as for cloud storage. A device with `allowed_buckets` in its
  [settings](/docs/devices/cloud-storage/#the-settings) must allow shared storage's bucket.

## The size limit (Procy storage)

In Procy storage, each organization has a size limit: 10 GB unless the operators set another. **Settings → Cloud
storage → Shared storage** shows how much is used of it.

* **Administrators are emailed** when 80% is used, and when it is full.
* **When it is full**, people and devices can still read, and delete files to free space, but nothing new can be
  written until files are deleted or the operators raise the limit. New saves on a drive fail, as on a full disk.
  Saves that were already waiting stay on the computer, `procy mounts` shows them with "Shared storage is full", and
  they are saved when there is room again. Copies that upload wait with "Procy storage is full, so this copy waits"
  for new and changed files, still pass on deletions, and start again by themselves once there is room. Download
  copies go on.
* **The limit is soft.** Files go straight to Google, so Procy only learns afterwards how much was written. What
  drives on people's computers and the copies and cloud drives of devices report having written counts toward the
  limit at once, within minutes; the hourly count of the folder then corrects it. So an organization can go somewhat
  over its limit before writing stops.
* Only the files that are there count; deleted files that can still be restored don't.

New writes are refused by procy 1.16.1 and later and by Procy clients 0.45.0 and later, which still delete. Older
ones get read-only access while it is full: they can't delete either, and their uploading copies show errors until
there is room.

Your own bucket has no limit in Procy, and Procy doesn't count it: Google bills you for it.

## Restore deleted files

A file that was deleted or overwritten can be restored while the bucket keeps it. In Procy storage, that is 7 days (on
a self-hosted server, as long as its operators set). In your own bucket, it is as long as its
[soft delete](/docs/remote-access/cloud-storage/#2-keep-deleted-files-for-a-while) setting says.

Administrators: **Settings → Cloud storage → Shared storage → Recently deleted**, **Show deleted files**. Enter a
**Folder** to see only that folder. Each file shows its size, when it was deleted, and how many more days it can be
restored. Click **Restore**: the file comes back under its name. A file that has that name now is never replaced: the
restore is refused with "A file with this name exists now: rename or delete it first." The same happens when you
restore a file that was restored already.

In your own bucket, the location's key needs the permissions `storage.objects.list` and `storage.objects.restore`.
The role `roles/storage.objectUser` from [setting up a bucket](/docs/remote-access/cloud-storage/#3-give-access) has
both.

## Change where it lives

Choose another place and click **Save**. **Move shared storage?** says what happens:

* **No files are moved.** The new place starts empty unless it already holds files. Copy files over yourself if you
  need them there.
* **Copies** start again in the new place, as new copies. **Mirror** and **Both ways** copies stop and ask before they
  delete anything (they are [held](/docs/remote-access/cloud-storage/#held-a-run-that-would-delete-a-lot) with a new
  index).
* **Cloud drives on devices** use the new place from their next access.
* **Open drives on people's computers** stop within 15 minutes and ask to be mounted again.
* **Leaving Procy storage** has its files deleted after 30 days, unless you choose Procy storage again before then.

Click **Move it** to go on.

## Turn it off

Turn off the switch and click **Save**. Drives and copies lose access to it. Files in your own bucket stay. In Procy
storage, **Turn off shared storage?** asks first: its files are deleted after 30 days, unless you turn it on again
before then.

The settings show the date the files in Procy storage are deleted on, also when the folder is empty. A folder is never
deleted while the organization uses Procy storage: while shared storage is on in it and Procy's operators have it on
for the organization. If the deletion can't be scheduled at the moment you move or turn off shared storage, your change
is saved all the same, and the deletion is scheduled within an hour.

## When the organization is deleted

When the organization is [deleted](/docs/hosted/organizations/#delete-your-organization), its files in Procy storage are
deleted 30 days after that. Procy never empties your own bucket: its files stay yours.

The operators can also turn Procy storage off for an organization. The administrators are emailed, people and devices
can no longer reach the files, and the files are deleted after 30 days unless Procy storage is turned on again before
then.

## Security and privacy

* **File contents go directly between devices or people's computers and Google Cloud Storage; Procy servers never
  receive them.** They are encrypted with HTTPS on the way.
* **Access is limited by Google.** People's computers and devices get access tokens that Google limits to the folders
  they may use, and to reading where they may only read. People's tokens stop working after 15 minutes, also when
  copied off the computer, so a removed rule or a disconnect takes effect within 15 minutes. Devices' tokens last up to
  an hour, as for their other copies; the server sends them new ones.
* **Procy storage.** Files in Procy storage are kept in Google Cloud Storage in the United States, not encrypted by
  Procy (Google encrypts them at rest), can be read by Procy's operators, are never used for anything else, can be
  restored for 7 days after deletion, and are deleted 30 days after your organization is deleted or turns Procy storage
  off. Moving shared storage away from Procy storage counts as turning it off. Procy counts how much each organization
  stores and downloads from the bucket's own access logs. On a self-hosted server, the bucket is wherever its operators
  put it. When Procy storage fails, people, devices and administrators get a general message, such as "Procy storage
  can't make your token at the moment; try again shortly". The details, which may name the operators' account or
  carry Google's message, go only to the server's log.
* **Your own bucket.** Its key is kept encrypted in the organization's [vault](/docs/automation/vault/) and never goes
  to a device or a computer. Procy never deletes your files in it, also not when shared storage is turned off or the
  organization is deleted.
* **Who may.** Administrators set up shared storage, its rules and its copies, restore files and disconnect drives.
  Everybody else gets only what their groups' rules give. See [permissions](/docs/hosted/permissions-model/#shared-storage).
* **The audit log** has every change of the settings and the rules, every drive opened, closed or disconnected, every
  restore, and when Procy storage's deletion was scheduled, cancelled and done. It never has a token or a key.

## Usage and costs

In Procy storage, Procy meters per organization the most stored on a day, the bytes downloaded and the requests. They
are on the [Usage page](/docs/hosted/billing-and-usage/#the-usage-page). Your own bucket isn't counted: Google bills you
for it, as for [cloud storage](/docs/remote-access/cloud-storage/#costs). Shared storage carries no data through Procy,
so it doesn't count toward your transfer.

## Through the API

See the [API reference](/docs/api/) (*Shared Storage* and *Features*):

| Endpoint | What it does |
| --- | --- |
| `GET`, `PUT /shared-storage` | the settings; `GET` also says what the caller may do |
| `GET`, `PUT /shared-storage/rules` | the rules |
| `GET`, `POST /shared-storage/sessions`; `PUT`, `DELETE /shared-storage/sessions/{id}` | open drives; an administrator's `DELETE` disconnects one |
| `POST /shared-storage/token` | short-lived access for an open drive (what `procy` uses) |
| `GET /shared-storage/deleted`; `POST /shared-storage/deleted/restore` | recently deleted files, and restoring one |
| `GET /features`; `POST`, `DELETE /features/{key}/requests` | features the operators turn on, and asking for one |

Copies and cloud drives into shared storage use the location id `shared` in the
[cloud storage API](/docs/remote-access/cloud-storage/#through-the-api).

## Self-hosted servers

Shared storage in your organizations' own buckets needs [cloud
storage](/docs/self-hosting/fine-tuning-the-server/#cloud-storage), and the server needs to reach
`iamcredentials.googleapis.com`. To offer Procy storage, you run a bucket for it: see [Procy
storage](/docs/self-hosting/fine-tuning-the-server/#procy-storage). Set its `procy_token_account`, so that people's
tokens stop working after 15 minutes. On a server with platform operators, they turn Procy storage on per
organization; see [operator-enabled features](/docs/self-hosting/multi-tenancy/#operator-enabled-features). A server
without operators offers it to every organization.
