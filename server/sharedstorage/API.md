# Shared storage API (`/api/v1`)

One storage place per organization that its devices copy into and its people open as a drive (`procy mount shared`).
Design: `docs/superpowers/specs/2026-12-25-shared-storage-design.md` of the umbrella repository. Present with cloud
storage (`[cloud_storage] enabled`); otherwise every route answers 404. Answers are wrapped as usual (`{"data": …}`);
errors are `{"errors":[{"code","title","detail","meta"}]}`, some with more fields beside `errors` (below). A setting
that isn't valid is 400 `invalid_shared_storage`. `GET /status` reports `capabilities.shared_storage: true` where these
routes are.

Wherever shared storage's place is needed (sessions, tokens, deleted files), a place that can't be used as set up
answers 409 `shared_storage_unusable` (its location is gone or has no key, its key's account may not make
short-lived tokens, this server no longer offers Procy storage); off, 409 `shared_storage_off`; Procy storage turned
off by Procy's operators, 403 `feature_off`; Procy storage failing for a moment, 503 `shared_storage_unavailable`.
In Procy storage, failures of Google or of the server's own account (tokens, listing or restoring deleted files) are
always that 503 with a generic message: the operators' account and Google's answer are logged on the server only.

## Who may

| What | Who |
|---|---|
| `GET /shared-storage` | every signed-in user (where it is only for administrators and users a rule gives access) |
| `PUT /shared-storage`, `GET|PUT /shared-storage/rules`, `GET /shared-storage/deleted`, `POST /shared-storage/deleted/restore` | administrators |
| `POST /shared-storage/sessions`, `POST /shared-storage/token` | users a rule gives access, and administrators (who read and write everything) |
| `PUT|DELETE /shared-storage/sessions/{id}` | its user; administrators `DELETE` anyone's (a disconnect) |
| `GET /shared-storage/sessions` | everyone: their own open sessions; administrators: all |

Audit log: `storage.shared` update (`{"old","new"}` settings: turned on or off, place, name); `storage.shared.rules`
update (`{"old","new"}` rules); `storage.shared.session` start, end, disconnect; `storage.shared.file` restore.

## Settings

`GET /shared-storage`:

```json
{"enabled": true, "name": "Shared storage", "place": "location", "location_id": "…", "folder": "shared/",
 "my_access": "write", "my_rules": [{"folder": "", "write": true}],
 "procy": null, "procy_offered": false, "problem": ""}
```

- `place`: `""` (not chosen), `"procy"` (Procy storage) or `"location"` (`location_id`, a key-based storage location
  that isn't add-only).
  `folder` is `""` or ends with `/`. Users without access get `place`, `location_id` and `folder` empty.
- `my_access`: `write`, `read` or `none`; `my_rules` the folders the caller may use (merged).
- `procy` (administrators, place `procy`): `{bytes, limit_bytes, measured_at, full, delete_after}`.
- `problem`: why shared storage, turned on, can't be used now (users who aren't administrators get a general text for
  passing failures) (its location lost its key, Procy storage turned off by
  the operator, …).

`PUT /shared-storage` `{enabled, name, place, location_id, folder, confirm}` answers the view above.

- `name` defaults to "Shared storage" (at most 100 characters).
- A location with `access: "device"` can't be the place (400): people's computers can't use a device's own access.
- A folder that the location's own copies or drives use (or one inside or around it), or another storage location
  in the same bucket at that folder (inside or around it), is 409 `prefix_overlap` with `used_by`.
- `place: "procy"` without Procy storage on this server: 400. While Procy's operators haven't turned it on for the
  organization: 403, as other operator-enabled features: `{"errors":[{"code": "feature_off", "detail":
  "procy_storage", "meta": {"feature": "procy_storage"}}]}`.
- Changing the place (or folder) of shared storage that had one without `confirm: true`: 409
  `confirm_place_change` with `copies`, `drives`, `sessions` (open) and `schedules_procy_deletion` (it leaves Procy
  storage, whose folder is deleted after 30 days unless chosen again). Nothing is moved: copies start in the new place
  with a fresh index (two-way and mirror copies hold with `new_index` before deleting anything), drives and sessions
  get the new place with their next token.
- Turning it off, or leaving Procy storage, schedules the deletion of the organization's Procy storage folder in 30
  days (even an empty one); choosing Procy storage again cancels it. When the deletion can't be scheduled, the change
  is saved and answered all the same: the hourly job of Procy storage schedules it. A folder is never deleted while
  the organization uses Procy storage (shared storage on in it, and the operators' switch on).

While shared storage is on in a storage location, that location can't be deleted nor its bucket, folder or access
changed (409 `location_in_use`, `used_by: [{"kind": "shared_storage", "id": "shared"}]`), and copies or drives of that
location can't use shared storage's folder, and no location can be made or moved to that folder of the same bucket
(409 `prefix_overlap`).

## Rules

`GET /shared-storage/rules` → `[{id, group, folder, access}]`; `PUT /shared-storage/rules` takes the whole list
(`id` ignored) and answers it as stored. `access` is `read` or `write`; `folder` `""` (everything) or a folder (a
trailing `/` is added). At most 200 rules; one rule per group and folder.

A person's rules are merged: each folder once with the widest access, folders inside one that gives the same or
more dropped. A token carries at most 10 folders, so rules that would give any user more are refused: 422
`too_many_rules` with `"user"` and `"count"`. Administrators always read and write everything.

## Sessions and tokens (procy)

- `POST /shared-storage/sessions` `{computer, mount, read_only, capabilities}` → 201 the session `{id, username,
  computer, mount, read_only, capabilities, bytes_written, bytes_read, opened_at, seen_at, ended_at, ended_by,
  stale}`. `read_only` is true when asked or when the person's rules give read access only (each token brings it up
  to date when the rules change). `capabilities` (optional): `["storage_full"]` from clients that refuse new writes
  themselves while Procy storage is full (procy 1.16.1+); unknown ones are dropped, older clients send none. 403 `no_access` without a rule; 409
  `shared_storage_off`; 422 `too_many_rules` (with `"user"` and `"count"`) when the person's groups changed since the
  rules were saved and now give more than 10 folders (an administrator narrows the rules; nothing to retry).
- `POST /shared-storage/token` `{session_id, read_only}` → `{bucket, root, token, expires_at, rules: [{folder,
  write}], full, storage_full}` (`Cache-Control: no-store`). `token` is a Google access token limited to `rules`
  (folders relative to `root` in `bucket`); read only when asked, when the session was opened read only, when the
  person's rules give read access only, or while Procy storage is full (`storage_full`, also `full`) for a session
  without the capability `storage_full`. A session with it keeps its write rules while full: its client refuses new
  writes, and people can still delete to free space.
  `expires_at` is at most 15 minutes away: ask again before then. 410 `session_ended` once the session ended or an
  administrator disconnected it (procy unmounts); 403 `no_access` once no rule gives access; 404 for another's
  session; 422 `too_many_rules` when the person's groups changed since the rules were saved and now give more than 10
  folders. The token is the session's heartbeat: a session not heard of for 30 minutes is `stale`.
- `PUT /shared-storage/sessions/{id}` `{bytes_written, bytes_read}` (totals since it opened, never deltas: the same
  report twice counts once) → 204; 410 when ended. What a read-only session, or a person whose rules give read
  access only, says it wrote isn't counted; one report adds at most 100 GiB to Procy storage's estimate (the hourly
  count corrects it).
- `DELETE /shared-storage/sessions/{id}` → 204.
- `GET /shared-storage/sessions` → the sessions not ended, newest first, each with `stale`: not heard of for 30
  minutes (its computer may be asleep). Stale sessions are listed until they are forgotten (7 days unheard of), since
  their computer may come back with them; an administrator may disconnect them meanwhile.

People's tokens are made of a 15-minute token of the account that reaches the bucket (iamcredentials
`generateAccessToken`), so a token copied off a computer stops working when `expires_at` says:

- A storage location's key: its service account needs the role Service Account Token Creator
  (`roles/iam.serviceAccountTokenCreator`) on itself, besides its access to the bucket, and the IAM Service Account
  Credentials API (`iamcredentials.googleapis.com`) must be on in its project. Without, `POST /shared-storage/token`
  answers 409 `shared_storage_unusable` saying which, and administrators see it as `problem` in `GET /shared-storage`
  (for 30 minutes, or until a token is made).
- Procy storage: the account `[cloud_storage] procy_token_account`. Without it set, people's tokens are made of the
  server's own token and work up to an hour after they are made, though procy still comes back every 15 minutes.

Devices' tokens for copies and cloud drives into shared storage are made like those of their other copies (up to an
hour; the server pushes new ones).

## Recently deleted

`GET /shared-storage/deleted?folder=` → `[{name, size, generation, deleted_at, hard_delete_at}]` (names relative to
shared storage's root; at most 1000), from the bucket's soft delete (an own bucket's key needs
`storage.objects.list` with soft-deleted objects and `storage.objects.restore`). `POST /shared-storage/deleted/restore`
`{name, generation}` → 204. A file of that name that exists now (the same one restored already, or one written
since) is never replaced: 409 `file_exists` ("A file with this name exists now: rename or delete it first."). The
restore is sent with `ifGenerationMatch=0`, so the check and the restore are one step.

## Copies and cloud drives into shared storage

Copies and device cloud drives take `location_id: "shared"` (400 while shared storage is off). A copy's folder
defaults to `devices/<device name>/<last part of the source>/`. They follow shared storage when it moves; devices get
the location `shared` with the resolved bucket and folder, `full` for clients reporting storage version 2, and tokens
limited to the folders of their own items. While Procy storage is full, clients reporting storage version 2 keep
their write token (their copies upload nothing new but still delete); older clients, and devices with a writable
cloud drive in shared storage (procy's helper doesn't hold its writes yet), get a read-only one. Becoming full or
not full pushes the devices their settings with fresh tokens at once. In Procy storage, what devices report of their
items in shared storage hides service accounts and Google's messages (the server logs them). `GET /storage/locations` never lists `shared`.
