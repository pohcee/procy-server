# Cloud storage API (`/api/v1`)

Storage locations (Google Cloud Storage buckets), copies of device folders or shared drives to them, cloud drives
(a location as a drive on a device), and backups (the newest backup a device's site made, copied to a location on a
schedule; design `docs/superpowers/specs/2026-12-28-backup-copies.md`). Design: `docs/superpowers/specs/2026-12-25-cloud-storage-design.md` of the
umbrella repository; wire types to devices: `share/storage/wire.go`. The OpenAPI description is in
`api-doc/openapi` (tag *Cloud Storage*).

- Present when `GET /status` reports `"storage": true` (`[cloud_storage] enabled`, the default). Otherwise every route
  below answers 404.
- Every answer is wrapped as usual: `{"data": …}`; errors are `{"errors":[{"code","title","detail"}]}`. A setting that
  isn't valid is 400 with code `invalid_storage` and a title that starts with the field (`"bucket: …"`).
- Times are RFC 3339 UTC; `null` where never.
- Nothing secret is ever answered or written to the audit log: not a location's key, not a share password, not a token.

## Who may

| What | Who |
|---|---|
| `GET /storage` | every signed-in user; they see the copies and drives of the devices they can see (administrators: all), and the locations those use (administrators: all) |
| `GET /storage/locations…` | administrators |
| `POST|PUT|DELETE /storage/locations…`, `POST …/check` | administrators with the `vault` permission (the key is kept in the vault, which must be unlocked to add or replace one) |
| `GET /clients/{id}/storage…` | whoever can see the device |
| `POST|PUT|DELETE /clients/{id}/storage/…`, copy actions | administrators |
| `GET /backups…` | whoever can see the backup's device (administrators: all) |
| `POST|PUT|DELETE /backups…`, backup actions | administrators |

Audit log (application / actions): `storage.location` create, update, delete, check; `client.storage.copy` create,
update, delete, run, pause, resume, continue; `client.storage.drive` create, update, delete;
`storage.backup` create, update, delete, run, pause, resume, accept; `storage.backup.set` delete (by the server, user
`procy`: `{"backup_id", "set", "bucket", "prefix", "objects", "bytes"}` of each set it deletes, or the error of a
deletion that failed and will be tried again). Values are `{"old", "new"}`
of the item (a location without its key; `key_changed: true` when a new key was given).

## Storage locations

### Input (`POST /storage/locations`, `PUT /storage/locations/{location_id}`)

```json
{
  "name": "Archive",
  "bucket": "example-archive",
  "prefix": "procy/",
  "access": "key",
  "key": "{ …the service account key JSON… }",
  "add_only": false
}
```

- `name` 1–100 characters. `bucket` by Google's rules. `prefix` optional: slashes for backslashes, no `.`/`..` parts,
  stored as `""` or ending in `/`.
- `access`: `"key"` (default; the server makes short-lived tokens from the key, downscoped to the bucket and prefix),
  `"device"` (each device uses its own Google credentials; no key; `key` must be empty), or `"procy"` (no key: the server
  makes the tokens of its own Google account for customers, `[cloud_storage] customer_account`; see [Locations without a
  key](#locations-without-a-key)). `"procy"` is offered only when `GET /status` has `storage_procy_account`; otherwise
  400 `procy_unavailable`.
- `add_only`: devices may add files and read them, but never replace or delete one (their write tokens are Google's
  objectCreator and objectViewer), and each item reaches only its own folder. Only for `"key"` and `"procy"` (400 `invalid_storage` for `"device"`, which the
  server can't limit). Left out of a PUT, the location's value is kept. See [Add-only locations](#add-only-locations).
- `key`: required for a new `"key"` location; left out (or `""`) of a PUT, the stored key is kept. It must be a service
  account key with an RSA private key and Google's `token_uri`. Switching a location to `"device"` drops its key.

### Location (`GET /storage/locations` → array, `GET|POST|PUT …/{location_id}` → one)

```json
{
  "id": "4c0b…",
  "name": "Archive",
  "kind": "gcs",
  "bucket": "example-archive",
  "prefix": "procy/",
  "access": "key",
  "key_email": "copier@example-project.iam.gserviceaccount.com",
  "created_at": "2026-12-25T10:00:00Z",
  "created_by": "admin",
  "updated_at": "2026-12-25T10:00:00Z",
  "updated_by": "admin",
  "has_key": true,
  "add_only": false,
  "used_by": [
    {"kind": "copy", "id": "8f1e…", "client_id": "c1", "client_name": "web-01"}
  ]
}
```

`used_by` kinds are `copy`, `drive` and `backup`; `key_email` of a `"procy"` location is the server's account for
customers (the email to give access to the bucket).

`POST` answers 201, `PUT` 200, `DELETE` 204. Deleting a location that copies or drives use, or changing its `bucket`
or `prefix` (their copies would find everything gone and could delete on the other side), is refused, with what uses
it. The check is in the same transaction as the change, which waits for copies and drives being added to the location
at the same moment (the PUT's title is "the bucket or folder of a storage location in use can't change"):

```json
409
{
  "errors": [{"code": "location_in_use", "title": "the storage location is in use",
              "detail": "delete or move the copies and cloud drives that use it first"}],
  "used_by": [{"kind": "drive", "id": "…", "client_id": "c2", "client_name": "files-01"}]
}
```

### `POST /storage/locations/{location_id}/check`

Key locations: with the key's own token, lists one object under the prefix, writes and deletes a 1-byte
`<prefix>.procy-check-<random>` and reads the bucket's soft delete policy.

```json
{"read": true, "write": true, "delete": false, "soft_delete_days": 7, "error": "deleting procy/.procy-check-…: …"}
```

`soft_delete_days` is `null` when it couldn't be read (0 = soft delete off); `error` is left out when all worked.

`"procy"` locations are checked the same way with the server's account for customers, after reading the bucket's label
(`marked`). Add-only locations (key or procy) are checked with the location's own access as above (it can delete the
check object), and in between the server tries to delete the check object with a device's add-only token:
`device_delete: false` is the good result (devices can't delete there).

```json
{"read": true, "write": true, "delete": true, "soft_delete_days": 7, "add_only": true, "device_delete": false,
 "marked": true}
```

- `add_only` (true, else left out) and `device_delete` (`null` when it couldn't be tried, e.g. writing failed; left
  out for locations that aren't add-only).
- `marked` (only for `"procy"`): the bucket has the label `procy-organization=<organization id>`. When false, `error`
  says the command that sets it, and nothing else is tried.
Device locations: `{"device": true}` (each device checks its own access; see its copies' and drives' status).

## Copies

### Input (`POST /clients/{client_id}/storage/copies`, `PUT …/copies/{copy_id}`)

```json
{
  "location_id": "4c0b…",
  "source_kind": "folder",
  "source_path": "D:\\Exports",
  "credential_id": 0,
  "prefix": "web-01/Exports/",
  "direction": "upload",
  "deletions": "keep",
  "conflicts": "",
  "interval_s": 300,
  "window_from": "20:00",
  "window_to": "06:00",
  "rate_kbps": 0,
  "skip": ["~$*", "*.tmp", "Thumbs.db", "desktop.ini", ".DS_Store"],
  "max_delete_pct": 25,
  "paused": false
}
```

| Field | Rule | Left out |
|---|---|---|
| `location_id` | a location of the organization | required |
| `source_kind` | `folder` (a path on the device) or `share` (a saved shared drive) | `folder` |
| `source_path` | folder: absolute (`/srv/data`, `D:\Exports`, `\\host\share\dir`); share: the folder in the share, `""` its root | required for folder |
| `credential_id` | share only: an `smb` credential of this device whose settings name a `share`, visible to the user | — |
| `prefix` | folder in the location (inside the location's prefix), normalised as above; `""` is the location's top; may not overlap another item of the location (see [Overlapping folders](#overlapping-folders)) | new copy: `<device name>/<last part of the source>/` (the share's name for a share's root), with ` 2`, ` 3`… added to the last part while that overlaps another item of the location; PUT: the copy's |
| `direction` | `upload` (device → bucket), `download`, `both` | `upload` |
| `deletions` | `keep` or `mirror`; one-way only, `""` for `both`. `mirror` deletes at the destination only files this copy copied and that were later deleted at the source; files it never copied are never deleted | `keep` |
| `conflicts` | `keep_both`, `newer`, `device`, `bucket`; `both` only, `""` otherwise | `keep_both` |
| `interval_s` | 60–86400 | 300 |
| `window_from`, `window_to` | `HH:MM` device local time, both or neither, not equal | always |
| `rate_kbps` | 0 (no limit) – 10,000,000 | 0 |
| `skip` | ≤ 100 glob patterns (`path.Match`), each ≤ 256 bytes; `[]` for none | new copy: the five shown; PUT: the copy's |
| `max_delete_pct` | 0–100: a run that would delete more than this % of the files is held until Continue; 0 = never hold, 100 = off | new copy: 25; PUT: the copy's |
| `paused` | | false for a new copy; a PUT keeps the copy's |

A PUT replaces all settings (left out = default again), except `prefix`, `skip`, `max_delete_pct` and `paused` (kept
when left out), and keeps `run_requested_at` and `continue_requested_at`.

Besides `max_delete_pct`, the device holds (until Continue) a run that would delete because its source or bucket folder
is empty — also after its index was rebuilt — and never deletes in the first run after a new or rebuilt index without
Continue. Two-way copies never delete a file they have no record of. `conflicts: "newer"` compares modified times: a
device with a wrong clock picks the wrong winner.

### Copy (`GET …/copies` → array, `GET|POST|PUT …/copies/{copy_id}` and the actions → one)

```json
{
  "id": "8f1e…",
  "client_id": "c1",
  "location_id": "4c0b…",
  "source_kind": "folder",
  "source_path": "D:\\Exports",
  "credential_id": 0,
  "prefix": "web-01/Exports/",
  "direction": "upload",
  "deletions": "keep",
  "conflicts": "",
  "interval_s": 300,
  "window_from": "",
  "window_to": "",
  "rate_kbps": 0,
  "skip": ["~$*", "*.tmp", "Thumbs.db", "desktop.ini", ".DS_Store"],
  "max_delete_pct": 25,
  "paused": false,
  "run_requested_at": null,
  "continue_requested_at": null,
  "created_at": "2026-12-25T10:00:00Z",
  "created_by": "admin",
  "updated_at": "2026-12-25T10:00:00Z",
  "updated_by": "admin",
  "client_name": "web-01",
  "location_name": "Archive",
  "status": { …ItemStatus… }
}
```

Actions, `POST …/copies/{copy_id}/run|pause|resume|continue` (no body): `run` sets `run_requested_at`, `continue`
sets `continue_requested_at` (lets a held run go on), `pause`/`resume` set `paused`. Each answers the copy (200) and
sends the device its settings at once.

## Cloud drives

### Input (`POST /clients/{client_id}/storage/drives`, `PUT …/drives/{drive_id}`)

```json
{
  "location_id": "4c0b…",
  "prefix": "shared/",
  "mount": "Z:",
  "read_only": false,
  "cache_max_mb": 10240,
  "cache_min_free_mb": 1024,
  "cache_age_h": 168,
  "save_after_s": 5,
  "fresh_s": 60,
  "all_users": true
}
```

| Field | Rule | Left out (0) |
|---|---|---|
| `prefix` | folder in the location (inside the location's prefix); `""` is the location's top; may not overlap another item of the location (see [Overlapping folders](#overlapping-folders)) | `""` (a PUT too) |
| `read_only` | the drive only reads the bucket | false |
| `mount` | a drive letter `A:`–`Z:` (stored in capitals) or an absolute, non-UNC folder; unique per device (409 `mount_taken`) | Windows devices: the first letter from `Z:` down that no other cloud drive of the device has (a PUT keeps the drive's letter; the automatic pick stops at `D:`); other devices: required (400) |
| `cache_max_mb` | MiB, 64 MiB – 16 TiB | 10240 (10 GiB) |
| `cache_min_free_mb` | MiB, ≥ 0 (0: no minimum; only leaving it out gives the default) | 1024 (1 GiB) |
| `cache_age_h` | 1 – 8760 | 168 |
| `save_after_s` | 1 – 3600 (0 = the default) | 5 |
| `fresh_s` | 1 – 3600 (0 = the default) | 60 |
| `all_users` | all users of the device, or only the Procy client's account | true |

### Drive (`GET …/drives` → array, `GET|POST|PUT …/drives/{drive_id}` → one)

```json
{
  "id": "a71c…",
  "client_id": "c2",
  "location_id": "4c0b…",
  "prefix": "shared/",
  "mount": "Z:",
  "read_only": false,
  "cache_max_mb": 10240,
  "cache_min_free_mb": 1024,
  "cache_age_h": 168,
  "save_after_s": 5,
  "fresh_s": 60,
  "all_users": true,
  "created_at": "…", "created_by": "admin", "updated_at": "…", "updated_by": "admin",
  "client_name": "files-01",
  "location_name": "Archive",
  "status": { …ItemStatus… }
}
```

## Overlapping folders

In one location, two items (copies or cloud drives, on any devices of the organization) may not have the same folder
(`prefix`), or one inside the other (`a/` and `a/b/`; `""` holds every folder), when at least one of the two writes to
the bucket: a copy with `direction` `upload` or `both`, a cloud drive that isn't `read_only`. Download-only copies and
read-only drives may share folders. A POST or PUT of a copy or drive (and a copy action) that would overlap is refused
— checked in the same transaction as the write, one item of a location at a time:

```json
409
{
  "errors": [{"code": "prefix_overlap",
              "title": "another copy or cloud drive uses the same folder of the storage location, a folder inside it or one around it",
              "detail": "choose another folder (prefix), or make both download-only copies or read-only cloud drives"}],
  "used_by": [{"kind": "copy", "id": "8f1e…", "client_id": "c1", "client_name": "web-01"}]
}
```

`used_by` has the shape of `location_in_use`'s. Items of different locations are not compared, even in the same
bucket: give each site its own location (see the security note in the docs).

## ItemStatus

```json
{
  "state": "copying",
  "stale": false,
  "seen_at": "2026-12-25T10:05:00Z",
  "refused": "config",
  "message": "Not allowed by this device's configuration",
  "copy": { …share/storage CopyStatus, as the device sent it… },
  "drive": { …share/storage DriveStatus… }
}
```

- `state`: the device's last reported state — copies `waiting`, `scanning`, `copying`, `up_to_date`, `held`, `paused`,
  `error`; drives `mounted`, `mounting`, `not_mounted`, `stopping` — or `pending` (nothing heard yet) or `refused`.
- `stale`: the device isn't connected now; this is what it said last.
- `refused` (with `message`): `config` (not allowed by the device's `[storage]` settings), `disabled` (its
  `[storage] enabled = false`), `unsupported` (e.g. a cloud drive without a usable procy program), `invalid`, or
  `server` (the server couldn't send it: its location or saved shared drive is gone, the vault is locked, the key
  can't make a token — `message` says which). A refusal holds until the device reports the item again.
- `copy` / `drive` (only the one of the item's kind, left out until reported): see `CopyStatus` / `DriveStatus` in
  `share/storage/wire.go` — e.g. `held_reason`, `held_deletes`, `last_run_started`, `last_run_finished`, `next_run`,
  `files`, `bytes`, `pending_files`, `pending_bytes`, `bytes_per_sec`, `uploaded_bytes`, `downloaded_bytes`,
  `conflicts`, `errors: [{path, message}]` (≤ 20), `message`; drives `cache_bytes`, `unsaved_files`, `unsaved_bytes`.
  The increase of `uploaded_bytes` of copies and drives into shared storage in Procy storage counts toward the
  organization's limit at once (on a server process that has Procy storage; a separate device process leaves it to
  the hourly measuring).

## Device view

`GET /clients/{client_id}/storage`:

```json
{
  "device": {
    "client_id": "c1",
    "name": "web-01",
    "connected": true,
    "client_version": "0.44.0",
    "supported": true,
    "reason": "client_too_old",
    "features": ["copy", "drive"],
    "procy": "1.15.0",
    "seen_at": "2026-12-25T10:05:00Z",
    "pushed_at": "2026-12-25T10:04:58Z",
    "push_error": "…"
  },
  "copies": [ …Copy… ],
  "drives": [ …Drive… ]
}
```

- `supported`: the device's client said at its last connect that it takes cloud storage. Else `reason`:
  `client_too_old` (older client, or its `[storage] enabled = false`) or `never_connected`.
- `features`: what it last said it can do (`[]` until then); `"drive"` only with a usable `procy` program beside the
  client (`procy` is its version).
- `pushed_at`: when it last answered its settings; `push_error` what the server couldn't send it then.
  `reason` and `push_error` are left out when empty.

## Overview

`GET /storage` (the Tunnels page):

```json
{
  "locations": [{"id": "4c0b…", "name": "Archive", "kind": "gcs", "bucket": "example-archive", "prefix": "procy/", "access": "key"}],
  "copies": [ …Copy… ],
  "drives": [ …Drive… ],
  "devices": [ …device view of each device that has a copy or drive, by client id… ]
}
```

## Copies and cloud drives of device profiles

A device profile (`/device-profiles`, `storage`) makes copies and cloud drives. They have `profile_id`,
`profile_item_id`, `profile_folder` (the device's own folder) and `profile_name`; `PUT` and `DELETE` of them answer 409
`managed_by_profile`, `run`, `pause`, `resume` and `continue` work.

## Add-only locations

A location with `add_only: true` gives devices write tokens that can add objects and read them, never replace or delete
one. Each item that uses it (copy, cloud drive, backup) gets tokens for its own folder only (the location's `prefix` and
the item's), read-only ones too: a device can't list, read or add in another item's folder, also not in the folder of
another device's backup in the same location. The server deletes there only for backups, with the location's own
access, and only objects it recorded itself.

- May use it: upload copies with `deletions: "keep"`, download copies, read-only cloud drives, and backups. Anything
  else (a POST or PUT of a copy or drive, also of a device profile's entry) is refused:

  ```json
  400
  {"errors": [{"code": "add_only", "title": "location_id: the storage location is add-only: only upload copies that keep deleted files, download copies, read-only cloud drives and backups may use it", "detail": ""}]}
  ```

- A backup needs an add-only location (400 `add_only`, title `"location_id: a backup needs an add-only storage
  location"`), and never shared storage.
- Turning `add_only` on while something that may not use it uses the location, or off while a backup uses it, is 409
  `location_in_use` with `used_by` (only the items in the way), title `"the storage location is used by items that an
  add-only location doesn't allow"` or `"backups use this storage location: it must stay add-only"`. Changing `access`
  of a location that backups use to `"device"` is refused the same way (it can't be add-only). Turning it on while
  shared storage is in the location is 409 `location_in_use` (`used_by` kind `shared_storage`), and shared storage
  can't be put in an add-only location (400 `invalid_shared_storage`): people replace and delete files there.
- An add-only location shares its folder with no other location of the organization in the same bucket: not the same
  folder, one inside it or one around it (`""` is around everything), whether the other is add-only or not (devices
  with the other one could replace or delete what the backups rely on). A POST, or a PUT that changes `bucket`,
  `prefix` or `add_only` of either one, is refused in the same transaction as the write:

  ```json
  409
  {"errors": [{"code": "location_overlap",
               "title": "an add-only storage location can't share its folder with another location in the same bucket: storage location \"Backups\" (id 4c0b…) is in the same bucket at this folder, one inside it or one around it",
               "detail": "choose another bucket or folder for one of the two"}],
   "used_by": [{"kind": "location", "id": "4c0b…", "client_id": "", "client_name": ""}]}
  ```

  Two locations that aren't add-only may still overlap.

## Locations without a key

`access: "procy"`: the organization gives the server's account for customers (`GET /status` → `storage_procy_account`)
access to its bucket — Storage Object Admin, and reading the bucket's labels (for example Storage Legacy Bucket
Reader) — and marks the bucket as its own with the label `procy-organization=<organization id>`. The server mints
tokens of that account, limits them to the bucket and folder as with keys, and reads the label with the account before
every new token (cached tokens are used until they are near their end). Devices see such a location as `"key"`.

- A POST or PUT of a `"procy"` location (one that changes bucket or access) reads the label first. Without it:

  ```json
  403
  {"errors": [{"code": "bucket_not_marked",
               "title": "the bucket isn't marked as this organization's",
               "detail": "gcloud storage buckets update gs://example-backups --update-labels=procy-organization=<organization id>"}]}
  ```

  The same text is the device's `push_error` when the label is gone later (no new token is made).
- A bucket of this Procy server itself (Procy storage, its usage logs, desktop recordings) is refused (400
  `invalid_storage`, `"bucket: …"`).
- When `customer_account` isn't set: 400 `procy_unavailable`; existing `"procy"` locations get no tokens (`push_error`).
- The label value is the organization id itself, so an id that isn't a label value as it is (1 to 63 lower-case
  letters, digits, `-` or `_`; ids made with upper-case letters, e.g. by `rportd tenant add`) can't use `"procy"`:
  `"Acme"` would match the label of `"acme"`. 400 `organization_id_not_label` on POST and PUT; the check answers it as
  `error`, and existing locations get no tokens.

## Backups

A backup copies the newest set (a folder or file in `source_path` that matches `pattern`) of a device to an add-only
location, when its schedule fires or on Run now, keeps one set per week (or the latest few), and emails administrators
when sets stop arriving. File contents go from the device to Google directly.

### Input (`POST /backups`, `PUT /backups/{backup_id}`)

```json
{
  "name": "Nightly",
  "client_id": "c1",
  "location_id": "4c0b…",
  "prefix": "web-01/Nightly/",
  "source_path": "D:\\Backups",
  "pattern": "*",
  "settle_s": 600,
  "rate_kbps": 0,
  "skip": [],
  "keep_weekly": 4,
  "keep_latest": 0,
  "alert_after_h": 192,
  "paused": false
}
```

| Field | Rule | POST: left out |
|---|---|---|
| `name` | 1–100 characters | required |
| `client_id` | a device the user can see; can't change (a PUT with another is 400) | required |
| `location_id` | an add-only location of the organization (400 `add_only`); not shared storage | required |
| `prefix` | folder in the location, normalized as copies'; may not overlap another item of the location ([Overlapping folders](#overlapping-folders): a backup writes) | `<device name>/<name>/`, with ` 2`, ` 3`… added while that overlaps |
| `source_path` | absolute folder on the device | required |
| `pattern` | which entries of `source_path` are sets: a slash glob, each part a `path.Match` pattern, 1–4 parts, no `.`/`..` or empty parts; `*` is every entry, `*/nightly_*` the entries `nightly_…` one folder down | `*` |
| `settle_s` | a set is finished when nothing in it changed for this long, 60–86400 | 600 |
| `rate_kbps`, `skip` | as for copies | 0, `[]` |
| `keep_weekly` | 0–52: the newest set of each of the most recent this many ISO weeks (UTC) that have a set | 4 |
| `keep_latest` | 0–100: the newest this many sets; not 0 together with `keep_weekly` (400) | 0 |
| `alert_after_h` | email when no complete set arrived for this long, 0 = off, at most 8760 | 192 |
| `paused` | | false |

A PUT keeps every field it leaves out. A backup that a device profile made answers 409 `managed_by_profile` to PUT
and DELETE; run, pause, resume and accept work. Changing `location_id` or `prefix` leaves the sets made before in the
bucket and in the list (they are no longer counted for what is kept, and never deleted by the server).

### Backup (`GET /backups` → array, `GET|POST|PUT /backups/{backup_id}` and the actions → one)

```json
{
  "id": "b9d2…",
  "client_id": "c1",
  "client_name": "web-01",
  "location_id": "4c0b…",
  "location_name": "Backups",
  "name": "Nightly",
  "prefix": "web-01/Nightly/",
  "source_path": "D:\\Backups",
  "pattern": "*",
  "settle_s": 600,
  "rate_kbps": 0,
  "skip": [],
  "keep_weekly": 4,
  "keep_latest": 0,
  "alert_after_h": 192,
  "paused": false,
  "run_requested_at": "2026-12-28T02:00:00Z",
  "resumed_at": null,
  "created_at": "…", "created_by": "admin", "updated_at": "…", "updated_by": "admin",
  "state": "ok",
  "message": "",
  "supported": true,
  "connected": true,
  "late_since": null,
  "last_run": { …Run… },
  "last_set": { …Set… },
  "kept": {"sets": 4, "bytes": 21474836480},
  "schedules": [{"id": "5e1a…", "name": "Nightly backups"}],
  "status": { …ItemStatus of the backup's copy, as the device reports it… }
}
```

- `state`: `unsupported` (the device's client is older than 0.50.0: it is never sent the backup; the website says
  "Update the Procy client to 0.50.0"), `paused`, `running` (a run is going and the device is connected), `waiting_device`
  (a run is going and the device isn't connected: it starts when it connects), `smaller` (the newest set is smaller than
  half the largest set kept since the last accepted one and wasn't accepted: nothing is deleted), `error` (the last run failed: `message`), `late`
  (no complete set for `alert_after_h`, counted from the last complete set, else from `resumed_at` or `created_at`),
  `never_ran`, `ok`. The first that applies, in this order.
- `late_since`: when it became late; `null` when not late (or alerts are off, or it's paused).
- `last_set`: the newest complete set (`null` before the first). `kept`: the sets still in the bucket (not deleted).
- `schedules`: the schedules that run it (directly or through its device profile entry).
- Profile marks as copies: `profile_id`, `profile_item_id`, `profile_folder`, `profile_name` (left out when empty).

### Run (`GET /backups/{backup_id}/runs` → array, newest first, at most 100)

```json
{
  "id": "71f0…",
  "requested_at": "2026-12-28T02:00:00Z",
  "requested_by": "admin",
  "schedule_id": "5e1a…",
  "job_id": "1d2c…",
  "state": "succeeded",
  "set": "2026-12-28_nightly",
  "made_at": "2026-12-28T01:12:00Z",
  "files": 1532,
  "bytes": 5368709120,
  "started_at": "2026-12-28T02:00:03Z",
  "finished_at": "2026-12-28T02:14:40Z",
  "message": ""
}
```

`state`: `requested` (the device didn't start it yet), `running`, `verifying` (the device says it uploaded the set; the
server lists it in the bucket), `succeeded` (the set is complete and recorded), `nothing_new` (the newest set was
copied by an earlier run), `failed` (`message`: what the device said, or what the server's check found). `schedule_id`
and `job_id` (the multi-job of the schedule's run) are `""` for Run now; `requested_by` is the user, or `schedule`.
`made_at` is when the device says the set was made, never later than when the server recorded it: shown only.

No run stays open: it ends `failed` when the device refuses the backup (`message`: the device's reason), when the
server refuses it for the device, when the connected device's client is too old for backups (`"the device's Procy
client is too old for backups: update it to 0.50.0 or later"`), when the backup is paused (`"the backup was paused"`), or when its location, folder,
source folder or pattern change (`"the backup's location, folder, source folder or pattern changed during the run"`).

### Set (`GET /backups/{backup_id}/sets` → array, newest first by `completed_at`)

```json
{
  "id": "e3a9…",
  "name": "2026-12-28_nightly",
  "made_at": "2026-12-28T01:12:00Z",
  "completed_at": "2026-12-28T02:14:40Z",
  "files": 1532,
  "bytes": 5368709120,
  "state": "complete",
  "kept_as": "weekly",
  "accepted": false,
  "bucket": "example-backups",
  "prefix": "procy/web-01/Nightly/",
  "deleted_at": null,
  "message": ""
}
```

- `made_at`: what the device said, never later than `completed_at` (shown only: a device's clock is not trusted).
  `completed_at`: when the server found the set complete; it orders sets and decides their week.
- `state`: `complete`, `smaller` (less than half the bytes of the largest set kept since the last accepted one, see
  [What is kept](#what-is-kept)), `deleting` (the server deletes its objects; a deletion that fails is tried again,
  `message` says why; a set of which an object was deleted is deleted to the end, even if it would be kept again),
  `deleted`.
- `kept_as`: `weekly` (the newest set of a kept week), `latest` (one of the newest `keep_latest`), `""` (deleted or
  being deleted, or made in another location or folder of the backup than its current one). A set kept for both
  says `weekly`.
- `bucket` and `prefix` are where its objects are: `prefix` + `name` (+ `/…` for a folder).

### Actions

`POST /backups/{backup_id}/run|pause|resume|accept` (no body), each answers the backup (200):

- `run`: records a run and sets `run_requested_at`; the device gets it at once (or when it connects). 409
  `backup_running` while a run is going, 409 `backup_paused` for a paused backup ("the backup is paused: resume it
  first"), 409 `client_too_old` for a device whose client is older than 0.50.0.
- `pause` / `resume`: `paused`; `resume` sets `resumed_at` (the time without a set counts from it). `pause` ends a
  run that is going as failed. A paused backup sends no alerts and starts no runs (a schedule's run records it as failed: "the backup is paused").
- `accept`: accepts the newest smaller set(s); then what isn't kept is deleted. 409 `nothing_to_accept` without one.

`DELETE /backups/{backup_id}`: 204; the sets stay in the bucket. While a schedule runs it: 409 `backup_scheduled`, with
`schedules: [{"id", "name"}]`. Deleting a device deletes its backups, never their sets in the bucket.

### What is kept

Decided only right after a new set is complete and the server's check of it succeeded (and after `accept`): of the
complete sets of the backup's current location and folder, by `completed_at` (when the server recorded them, never the
device's times), the newest set of each of the most recent `keep_weekly` ISO weeks (UTC) that have a set, the newest
set's week included, and the newest `keep_latest`. The newest set, and the set just recorded, are always kept. The
rest is deleted: only sets the server recorded, each object by the generation it recorded, with the location's own
access. Objects it didn't record are never touched, nor objects (same bucket, name and generation) that another set
still kept (`complete` or `smaller`) recorded too: those are only forgotten. An object only sets being deleted share
is deleted once, and forgotten in all of them. The server deletes at most 500 objects per organization a minute,
after the round's alerts; a larger set goes on in the next rounds.

A new set is smaller when it has less than half the bytes of the largest complete set kept since the last accepted
one (all kept sets when none was accepted), so a set that shrinks slowly over several runs is caught too. While the
newest set is smaller (and not accepted), nothing is deleted. A failed run, or a set that doesn't check out, deletes
nothing.

### How the server checks a set

When the device reports the run `uploaded` with `set`, `files` and `bytes`, the server lists `<location prefix><backup
prefix><set>` with the location's own access: a file set is the object of that name, a folder set the objects below
`<set>/`. Objects whose names end with `/` (folder objects) are recorded but not counted. The set is complete only
when the count and the sum of sizes of the others are the device's `files` and `bytes`; else the run fails (`"the
bucket has 1530 files of 1532"`) and nothing is recorded or deleted. A set recorded before (the same name in the same
place) makes the run `succeeded` without a new set; a set of that name the server is deleting (the backup doesn't
keep it) is not recorded again: the run fails (`"the server is deleting this set (the backup doesn't keep it): it
isn't recorded again"`). A run the device ends `nothing_new` with a set the server has not recorded in the backup's
current place is checked and recorded the same way; when that set isn't there at all (the backup's location or
folder changed since it was copied), the run stays `nothing_new` with a message saying the next new set is copied
there. A set that is there with other counts still fails the run.

The server refuses a set whose name doesn't match the backup's `pattern` (as many parts, each matching) or isn't clean
(empty, `.` or `..` parts, control characters, not UTF-8, longer than 1024 bytes): the run fails.

A check that fails for a reason that may pass (the location's vault is locked, an error of Google, the bucket's label
couldn't be read) keeps the run `verifying` with `message` `"checking the set again soon: …"` and is tried again
every 2 minutes; 24 hours after the server began to check it (by the server's clock, not the device's) the run fails (`"the set couldn't be checked for 24h0m0s: …"`). Only a real
mismatch fails it at once.

### Alerts

Emails to the organization's administrators, in their language, once per incident: late (no complete set for
`alert_after_h`), a smaller set, and complete sets arriving again after a late one. A paused backup sends none. One
node of a cluster claims an alert before mailing it. An alert is done when at least one administrator got it (an
address that fails is logged, the others are not mailed again); when none could be mailed it is kept, logged, and
tried again later. A server that sends no email keeps the alerts and says so in its log once.

### Errors

400 `invalid_storage` (`"field: …"`), 400 `add_only`, 404 (no such backup, or its device isn't visible), 409
`prefix_overlap` (with `used_by`), 409 `managed_by_profile`, 409 `backup_running`, 409 `backup_paused`, 409
`client_too_old`, 409 `nothing_to_accept`, 409 `backup_scheduled` (with `schedules`).

## Schedules of type backup

`POST /schedules` with `"type": "backup"` and `"backup_id": "b9d2…"`, or `"profile_backup_id": "…"` for the backups
that a device profile's entry made on all its devices (fields of the schedule itself, like `library_entry_id`; exactly
one of the two; `client_ids`, `group_ids`,
`tags`, `command`, `script` are not used). Only administrators may make or change one. Each run is a multi-job with
one job per device, in the run history: the job is `running` until the backup's run ends, then `successful` (result
summary e.g. `"2026-12-28_nightly: 1532 files, 5.4 GB, 14m37s"`, or `"nothing new: 2026-12-28_nightly was copied
before"`) or `failed` (`error`: why). While a backup's run is going, the schedule's next run skips it: its job is
`successful` with summary `"skipped: a run of the backup is still going"`, or `failed` (`"skipped: the run asked for at
<time> is still going after more than N hours"`) once that run was asked for more than `alert_after_h` hours ago (24
when alerts are off). A device that isn't connected starts when it connects; its job stays `running` until then. A job
whose end was lost (the server stopped as the run ended) is closed by the next periodic pass.

`schedule` (every schedule, not only backups) is a cron spec or descriptor that may start with a time zone:
`"CRON_TZ=America/Chicago 30 4 * * 2,4,6"` runs at 4:30 Chicago time on Tuesdays, Thursdays and Saturdays, daylight
saving included (`TZ=` works too; without a zone, the server's). An unknown zone is 400 `"Invalid schedule."` with
detail `unknown time zone "…": use an IANA name such as America/Chicago`. All nodes of a cluster start a run once.

While a device's run waits to try again after an error (the device reports it `running` with `"waiting to try again:
…"`), its job stays `running`; the job's result summary is set when the run ends (`succeeded`, `nothing_new` or
`failed`), and the schedule's next run skips the backup while it waits.

## Backups of device profiles

`storage.backups` of a device profile (`/device-profiles`), entries like its copies, with `{device}` required in
`prefix`:

```json
{"id": "…", "name": "Nightly", "location_id": "4c0b…", "prefix": "{device}/Nightly/", "source_path": "D:\\Backups",
 "pattern": "*", "settle_s": 600, "rate_kbps": 0, "skip": [], "keep_weekly": 4, "keep_latest": 0,
 "alert_after_h": 192, "paused": false}
```

Each device of the profile gets one backup per entry (`profile_id`, `profile_item_id`); a device whose client doesn't
take backups yet has it with state `unsupported` (and the profile's `storage_devices` problem `unsupported`) until its
client is updated. A device leaving the profile, or the entry going, deletes the device's backup setting, never its sets
in the bucket. An entry's `paused` is how a device's backup starts; pausing and resuming each device's backup stays.

- A PUT whose `storage` has no `backups` (a website before backups) keeps the profile's backups.
- An entry's location must be add-only: 400 `add_only`; an unknown location: 400 `unknown_location`.
- Taking away an entry that a schedule runs (`profile_backup_id`), or deleting its profile, answers 409
  `backup_scheduled`.

## Status

`GET /status` adds to `capabilities` `"backups": true` (this server has backups) and `"storage_procy_account": "<email>"` (the account for
locations without a key; left out when `[cloud_storage] customer_account` isn't set).
