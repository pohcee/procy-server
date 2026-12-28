# Cloud storage API (`/api/v1`)

Storage locations (Google Cloud Storage buckets), copies of device folders or shared drives to them, and cloud drives
(a location as a drive on a device). Design: `docs/superpowers/specs/2026-12-25-cloud-storage-design.md` of the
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

Audit log (application / actions): `storage.location` create, update, delete, check; `client.storage.copy` create,
update, delete, run, pause, resume, continue; `client.storage.drive` create, update, delete. Values are `{"old", "new"}`
of the item (a location without its key; `key_changed: true` when a new key was given).

## Storage locations

### Input (`POST /storage/locations`, `PUT /storage/locations/{location_id}`)

```json
{
  "name": "Archive",
  "bucket": "example-archive",
  "prefix": "procy/",
  "access": "key",
  "key": "{ …the service account key JSON… }"
}
```

- `name` 1–100 characters. `bucket` by Google's rules. `prefix` optional: slashes for backslashes, no `.`/`..` parts,
  stored as `""` or ending in `/`.
- `access`: `"key"` (default; the server makes short-lived tokens from the key, downscoped to the bucket and prefix) or
  `"device"` (each device uses its own Google credentials; no key; `key` must be empty).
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
  "used_by": [
    {"kind": "copy", "id": "8f1e…", "client_id": "c1", "client_name": "web-01"}
  ]
}
```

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
