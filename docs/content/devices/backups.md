---
title: "Backups"
weight: 28
slug: backups
---
{{< toc >}}

{{< hint type=note >}}
**Beta.** Backups need version 0.50.0 or later of the Procy client on the device, and of the Procy server if you host it
yourself.
{{< /hint >}}

Many devices already make backups: a program on the device writes one into a folder every night, for example. Procy
**Backups** copies the newest of those backups to a bucket in your own Google Cloud Storage, on a schedule. It keeps
one backup per week by default, deletes older ones, and emails the administrators when backups stop arriving.

Procy copies backups. It doesn't make them: the device, or a program on it, must still write them into the folder.

Backups are built on [cloud storage](/docs/remote-access/cloud-storage/). File contents go directly from the device to
Google; Procy servers never receive them. Google bills you for the bucket.

## Copies and backups

| | Copy | Backup |
| --- | --- | --- |
| What it copies | a whole folder, kept in step with the bucket | only the newest backup in a folder, once it is finished |
| When | every few minutes, or within a daily window | when a [schedule](#when-it-runs) says so, or on **Run now** |
| What the device may do in the bucket | add, change and delete files, unless the location is add-only | only add and read files |
| Old files | kept, or deleted with **Mirror** | Procy keeps one per week, or the latest few, and deletes the rest |
| Alerts | none | an email when no backup arrived in time |

## Names

| Name | What it is |
| --- | --- |
| **Backup** | the setting: which device and folder, which storage location, what to keep and when it runs |
| **A backup the device made** | one folder or file in the device's folder, such as `nightly_2026-12-28`. Procy copies it as a whole |
| **Add-only storage location** | a [storage location](/docs/remote-access/cloud-storage/#names) where devices can add and read files, but never change or delete one |

## Set it up

You need a Google Cloud project with billing, and the [`gcloud`](https://cloud.google.com/sdk/docs/install) command.
The examples use the project `example-project` and the bucket `example-backups`.

### 1. Create the bucket

```shell
gcloud storage buckets create gs://example-backups --project=example-project \
  --location=europe-west1 --uniform-bucket-level-access --public-access-prevention
```

Use a bucket of its own for backups. Choose a location near your devices.

### 2. Keep deleted files for 7 days

Turn on **soft delete** for 7 days, so that a backup that Procy deleted can still be brought back for a week:

```shell
gcloud storage buckets update gs://example-backups --soft-delete-duration=7d
```

Google turns it on for new buckets, for 7 days, unless your organization changed that. **Check access** on the website
shows how long deleted files can be recovered. Soft-deleted files are billed as stored data while they are kept.

### 3. Give Procy access

An administrator with the `vault` permission adds the storage location under **Settings → Cloud storage → Add location**.
Backups need a location where **Devices can only add files** is on. For **Access**, choose one of these:

* **Procy's Google account**: no key to keep. You give Procy's own Google account access to your bucket (see [access
  without a key](#access-without-a-key)). The website shows this choice only when the server offers it.
* **Service account key**: as for copies, see [give access](/docs/remote-access/cloud-storage/#3-give-access). The key's
  account needs `roles/storage.objectUser` on the bucket. Procy deletes old backups with it.

**The device's own access** can't be used for backups, because Procy can't limit what the device does with it.

Then tick **Devices can only add files** and save. Procy checks the access and shows what worked (see [add-only
locations](#add-only-locations)).

### 4. Add the backup

Open **Backups** in the menu and click **Add backup**. You can also click **Add backup** on a device's **Files → Cloud storage** tab.

| Setting | What it is | Default |
| --- | --- | --- |
| **Name** | such as "Nightly backups" | none |
| **Device** | the device that makes the backups. It can't change later | none |
| **Folder** | where the device saves its backups, such as `D:\Backups` or `/srv/backups` | none |
| **Which entries are backups** | a pattern; see [which entries are backups](#which-entries-are-backups) | `*` |
| **Storage location** | an add-only location | none |
| **Folder in the location** | where the backups go in the bucket | `<device name>/<backup name>/` |
| **What to keep** | **One per week, for the last** so many **weeks**, and **Also the latest** so many **backups** | one per week, for the last 4 weeks |
| **When it runs** | **On these days**, **Every day**, **Cron**, or **Only Run now**, with **At** and **Time zone** | Sundays at 03:00, in your time zone |
| **Email the administrators when no backup arrived for** | hours; 0 turns alerts off | 192 hours |
| **Finished after no change for** (under **Advanced**) | see [when a backup is finished](#when-a-backup-is-finished) | 10 minutes |
| **Speed limit** (under **Advanced**) | Mbit/s | no limit |
| **Skip files named** (under **Advanced**) | one pattern per line; `*` stands for any characters | none |

The form saves the backup and, unless you chose **Only Run now**, a [schedule](/docs/automation/schedules/) of type
**Backup** that runs it.

### 5. The first run

Click **Run now** in the backup's menu, or wait for the schedule. The backup's page shows the run: **Waiting to start**,
**Running**, **Checking the bucket**, then **Backed up**. Under **Copied backups** you see the backup that arrived, with
its size and how it is kept.

## Access without a key

With **Procy's Google account**, Procy keeps no key of yours. The website shows the account's email and the commands to
run, with your bucket and organization filled in. Run them in Google Cloud Shell, or wherever `gcloud` is signed in to
your project:

```shell
# 1. Access to its files and labels
gcloud storage buckets add-iam-policy-binding gs://example-backups \
  --member=serviceAccount:<Procy's account> --role=roles/storage.objectAdmin
gcloud storage buckets add-iam-policy-binding gs://example-backups \
  --member=serviceAccount:<Procy's account> --role=roles/storage.legacyBucketReader

# 2. The label of your organization
gcloud storage buckets update gs://example-backups --update-labels=procy-organization=<organization id>
```

* **Storage Object Admin** lets Procy list the files, give devices access to add files, and delete old backups.
* **Storage Legacy Bucket Reader** lets Procy read the bucket's labels and its soft delete setting.
* **The label** `procy-organization=<organization id>` says that the bucket belongs to your organization. Procy's
  account is the same for every organization. Without the label, anyone who knows your bucket's name could try to use
  it through Procy. Procy reads the label before it adds the location, and again before it gives a device new access.
  If the label is missing or names another organization, Procy doesn't use the bucket.

Give the roles on the bucket, not on the project, so that Procy's account reaches this bucket only. To take Procy's
access away, remove the two role bindings.

## Add-only locations

In a location with **Devices can only add files**, devices get access that can add files and read them, but never change
or delete one. So a device that is broken into, or a program on it that goes wrong, can't delete or overwrite the
backups that are already in the bucket.

Old backups are deleted by the Procy server, with the location's own access, never by a device. The server's access is
never sent to a device.

Each backup, copy or cloud drive in an add-only location gets access to its own folder only. So several devices can
share one location, and none of them can read or add to another device's backups. An item whose folder is empty (the
location's top) still reaches the whole location: give each one a folder of its own.

An add-only location needs a folder of its own in the bucket. Another storage location of the organization in the same
bucket may not have the same folder, one inside it or one around it, whether it is add-only or not. Shared storage
can't be in an add-only location.

**Check access** on an add-only location checks, besides reading and writing:

* **Devices can't delete files, as it should be**: Procy tried to delete its test file with a device's access, and Google
  refused. That is the good result.
* **Procy can delete old backups**: the location's own access can delete. If it can't, old backups stay in the bucket.
* **The bucket has this organization's label** (only with Procy's Google account).

Besides backups, an add-only location can take only Upload copies with **Keep**, Download copies, and read-only cloud
drives.

## Which entries are backups

**Which entries are backups** is a pattern for the entries in **Folder**. Each folder or file that matches is one
backup. Each run copies only the newest one, once it is finished. Older ones are never copied.

* `*` takes every entry of the folder. This fits a program that writes each backup as a file or folder of its own, such
  as `D:\Backups\2026-12-28.zip`.
* `*/nightly_*` takes the entries whose names start with `nightly_`, one folder down. With the folder `/srv/backups`,
  that is `/srv/backups/web/nightly_2026-12-28` and `/srv/backups/mail/nightly_2026-12-28`, but not
  `/srv/backups/web/weekly_2026-12-27`.

A pattern has up to 4 parts, separated by `/`. In each part, `*` stands for any characters and `?` for one character.
Links are never taken, and files in **Skip files named** are left out. The form shows an example path under the field.

To find the newest backup, the device looks at the modified times of its files. A file dated more than 5 minutes in the
future is left out of that, since a wrong clock made its time. If every backup is dated in the future, the run fails
with a message about the device's clock.

## When a backup is finished

A backup is finished when nothing in it changed for **Finished after no change for**, 10 minutes by default: no file was
added, removed, or changed in size or time. A backup that is still being written waits until then. If your backups take
long and pause while they are written, set a longer time.

If a backup changes while it is being uploaded, the run fails, and the next run tries again.

After the upload, the Procy server lists the backup's files in the bucket itself and compares their number and size with
what the device uploaded. Only when they match does the backup count as complete. If Procy can't check for a reason
that may pass, such as an error at Google, it tries again every 2 minutes, for up to 24 hours. A real difference fails
the run at once.

## When it runs

A backup runs only when a schedule of type **Backup** says so, or when someone clicks **Run now**. It never runs on its
own.

In the form, **When it runs** offers:

* **On these days**: at one time on the days you choose, such as Tuesdays, Thursdays and Saturdays at 04:30.
* **Every day**: at one time every day.
* **Cron**: a [cron expression](/docs/automation/schedules/#cron-expressions).
* **Only Run now**: no schedule.

**Time zone** is your own time zone by default, or the server's time. Times follow daylight saving time in that zone.
Run the backup an hour or more after the device usually finishes making its backup.

You can also make the schedule on the **Schedules** page: **New schedule**, then **Backup** under **What to run**.
There you write the time zone into the cron expression, as `CRON_TZ=America/Chicago 30 4 * * 2,4,6` (see [time
zones](/docs/automation/schedules/#time-zones)). A schedule can run a single backup, or the backup of a device profile
on all of the profile's devices. Each run is in the schedule's run history.

If the previous run is still going when the schedule fires again, that run of the schedule is skipped. The skipped run
counts as failed once the run that is going was asked for longer ago than **Email the administrators when no backup
arrived for**, or 24 hours when alerts are off.

## Offline devices and interrupted uploads

* **The device is offline** when the run is due: the run starts when the device connects. The backup shows **Waiting for
  the device**.
* **The connection breaks** during the upload, or the device or the client restarts: large files continue where they
  stopped. Procy tries again every 5 minutes until the backup is complete.
* **Nothing new**: if the newest backup was copied by an earlier run, the run ends as **Nothing new**.
* **A file in the bucket with other content**: if a file of the backup is already in the bucket with different content,
  the run fails. Procy never replaces it.

## What is kept

**What to keep** decides which of the complete backups stay in the bucket. Procy goes by the time each backup arrived
completely in the bucket, not by the times on the device: that time decides which backup is the newest, and which
week it belongs to.

* **One per week, for the last** so many **weeks**: the newest backup of each week, for that many of the most recent
  weeks that have a backup, this week included. Weeks start on Monday, in UTC. The default is one per week, for the last
  4 weeks.
* **Also the latest** so many **backups**: the newest ones, whatever their week. With 0 weeks, set this to 1 or more.

A backup may count for both. The newest backup is always kept. If the schedule runs more often than once a week, the
newer backup replaces that week's older one once it is complete.

Procy deletes the rest right after a new backup is complete, and only then. So when backups stop arriving, nothing is
deleted.

* **Only what Procy copied.** Procy deletes only backups it copied itself, in the backup's own folder. Other files in the
  bucket are never touched.
* **Deleting a backup, or changing its location or folder,** deletes nothing in the bucket.
* **A deletion that fails** is tried again. Every deletion is in the audit log.

### Smaller than usual

If the newest backup is less than half the size of the largest backup kept since the last one that was accepted, the
backup shows **Smaller than usual**, and the administrators get an email. So a backup that shrinks a little at each
run is caught too. Procy keeps the new backup, but deletes nothing until a backup of the usual size arrives.

Check that the device made it right, for example that nothing was missing. If it is right, click **Accept** on the
backup's page: Procy then keeps and deletes backups as usual.

## Alerts

Emails go to the organization's administrators, in their language, once each time:

* **Late**: no complete backup arrived for **Email the administrators when no backup arrived for**. It is counted from
  the last complete backup, or, before the first, from when the backup was added or resumed.
* **Smaller than usual**: see [above](#smaller-than-usual).
* **Arriving again**: complete backups arrive again after a late one.

The form suggests the longest time between two runs of the schedule, and a day more: 192 hours for a weekly schedule.
A paused backup sends no emails.

## Restore a backup

Procy doesn't restore backups. Download a backup from the bucket with `gcloud`, or in the Google Cloud console.

On the backup's page, **Copied backups** lists each backup and its name. In the bucket, it is in the location's folder,
then the backup's folder, then its name:

```shell
gcloud storage ls gs://example-backups/web-01/Nightly/
gcloud storage cp --recursive gs://example-backups/web-01/Nightly/nightly_2026-12-28 ./restore/
```

A backup that Procy deleted in the last 7 days can be brought back with soft delete:

```shell
gcloud storage ls --soft-deleted gs://example-backups/web-01/Nightly/**
gcloud storage restore gs://example-backups/web-01/Nightly/nightly_2026-12-14/** --async
```

{{< hint type=important >}}
**Test a restore.** A backup is only as good as the restore. Now and then, download a backup to another machine and
check that the program that made it can read it.
{{< /hint >}}

## States

| State | Meaning |
| --- | --- |
| **Up to date** | the last backup arrived |
| **Running** | looking for the newest backup and uploading it |
| **Waiting for the device** | the run starts when the device is online |
| **Late** | no complete backup arrived in time. Is the device still making backups in the folder? |
| **Error** | the last run failed; the message says why |
| **Smaller than usual** | see [smaller than usual](#smaller-than-usual) |
| **Paused** | schedules skip it and no alerts are sent until it is resumed |
| **Needs a client update** | the device's Procy client is older than 0.50.0 |
| **Never ran** | no backup has arrived yet |

The backup's menu has **Run now**, **Pause** and **Resume**, **Edit** and **Delete**. **Run now** isn't possible while
the backup is paused. **Pause** ends a run that is going, as failed. **Delete** stops copying. The
backups copied so far stay in the bucket. A backup that a schedule runs can't be deleted until the schedule is deleted
or changed.

## Backups in device profiles

A [device profile](/docs/devices/device-profiles/#backups) can give each of its devices a backup. Then add a schedule of
type **Backup** for it on the **Schedules** page: it runs on all devices of the profile.

## Troubleshooting

| Message or symptom | What to do |
| --- | --- |
| "The bucket doesn't have your organization's label yet" (`bucket_not_marked`) | run the label command that the website shows, then save again |
| The device's backup says the bucket isn't marked as this organization's | the label was removed later. Set it again |
| "This server doesn't offer Procy's Google account for storage locations." | use a service account key, or see [the server settings](/docs/self-hosting/fine-tuning-the-server/#locations-without-a-key) |
| No storage location to choose | backups need a location with **Devices can only add files** on. Turn it on, or add one |
| "… is in the bucket with other content; it isn't replaced" | a file of that name is in the backup's folder already. Pick another **Folder in the location** |
| "nothing in … matches …" | no entry matches **Which entries are backups**. Compare the folder and the pattern with the example in the form |
| "every set is dated in the future …" | the device's clock, or the times of the backup's files, are wrong. Set the clock right |
| "the newest set, …, has no files" | the newest entry is an empty folder. Check that the device's backups work |
| **Needs a client update** | [update the client](/docs/devices/client-pairing/#updating-clients) to 0.50.0 or newer. Until then the backup is saved but doesn't run |
| **Late** | check that the device still writes backups into the folder, and that the schedule runs |
| **Smaller than usual** | check the newest backup, then **Accept** it, or wait for a backup of the usual size |
| "Procy can't delete files: old backups will stay" | give Procy's account Storage Object Admin on the bucket, or the key's account Storage Object User |
| Refused: "Not allowed by this device's configuration" | the folder or bucket isn't allowed in the device's [`[storage]` settings](/docs/devices/cloud-storage/#what-the-device-refuses) |

The device's log has the details: see [logs](/docs/devices/cloud-storage/#logs).

## Who may

Everybody who can see a device sees its backups. Only administrators add, change, run, pause, accept and delete them,
and make schedules of type **Backup**. See [permissions](/docs/hosted/permissions-model/#cloud-storage).

## Through the API

See the [API reference](/docs/api/) (*Cloud Storage*):

| Endpoint | What it does |
| --- | --- |
| `GET`, `POST /backups`; `GET`, `PUT`, `DELETE /backups/{id}` | backups |
| `POST /backups/{id}/run`, `/pause`, `/resume`, `/accept` | Run now, Pause, Resume, Accept |
| `GET /backups/{id}/runs` | the last 100 runs, newest first |
| `GET /backups/{id}/sets` | the backups that Procy copied, newest first |
| `POST /schedules` with `"type": "backup"` | a schedule that runs a backup |

```shell
curl -s -u 'you@example.com:<api-token>' -X POST https://procy.sh/api/v1/backups/<backup-id>/run
```
