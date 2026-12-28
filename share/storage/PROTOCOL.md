# Procy cloud storage: protocol

This file is the authority on what the Procy server, the device client (`rport`) and the `procy` program exchange for
cloud storage: **copies** of a device folder or shared drive to a Google Cloud Storage bucket, and **cloud drives** (a
drive letter or folder on the device whose contents are a bucket). The design is
`docs/superpowers/specs/2026-12-25-cloud-storage-design.md` in pohcee/procy. A change to anything here goes through the
coordinator, who tells every stream.

The Go types are in this module (`github.com/pohcee/procy-server/share/storage`, Apache-2.0, standard library only):
`wire.go` (server ↔ device), `helper.go` (`rport` ↔ `procy storage drive`), and the GCS client in `gcs/` with its fake
in `gcs/gcstest/`. The connect-time fields are in `share/protocol.go` and `share/models/capabilities.go`.

File contents never pass through Procy: they go directly between the device and Google. Procy holds settings, makes
short-lived access, and shows status.

## The rule above all others: old devices keep working

Some device clients can't be updated, so:

- The server sends `put_storage` (or anything else of this protocol) only to a client whose connection request says
  `StorageVersion >= 1` **and** has a `SecretsKey`. Every other client gets nothing new and sees no difference.
- Every new field is `omitempty`/`omitzero`: a client without cloud storage sends the connection request of before,
  byte for byte, and a server without it sends the capabilities of before.

## 1. What each side says at connect

| Where | Field | Meaning |
|---|---|---|
| `chshare.ConnectionRequest` (client → server) | `StorageVersion int` | `storage.Version` (1) when the client's storage is on and it has a secrets key; else 0 (every client before it sends nothing, which is 0). Storage is on with `[storage] enabled = true`; when the file doesn't set it, it follows `[remote-commands] enabled` (on by default). |
| | `SecretsKey string` | the client's X25519 public key for sealed secrets: standard base64 of 32 bytes, from `<data_dir>/storage.key` (0600, made by the client on first start); `""` with `StorageVersion` 0. |
| `models.Capabilities` (server → client) | `StorageVersion int` | `storage.Version` when the server's `[storage] enabled = true`; omitted when 0. A client starts cloud storage work only when it is >= 1. When a connected server says 0, the client stops every copy and cloud drive without deleting anything (copies keep their index; drives upload what waits for up to 600 s and keep their cache) and starts them again with the next `put_storage`; a plain disconnect changes nothing. |

## 2. SSH requests on the device's connection

The payload of each request is the JSON of the Go type named.

| Request type (constant) | Direction | Payload | Reply |
|---|---|---|---|
| `put_storage` (`PutStorageRequest`) | server → client | `Put` | `PutReply` (want-reply) |
| `storage_status` (`StatusRequest`) | client → server | `Report` | none (no want-reply) |
| `storage_secrets` (`SecretsRequest`) | client → server | `NeedSecrets` | none; an API process answers with a new `put_storage` |

### `put_storage`: the whole desired set

`Put` is the **whole** desired cloud storage set of the device: `Locations` used by its items, `Copies`, `Drives`, and
`Sealed` secrets. It is sent on connect, within seconds of a change, and every 30 minutes (so tokens are renewed
before they expire). Items not in it are stopped and forgotten: copies keep their index for 7 days in case they come
back; cloud drives unmount after uploading what waits.

The client answers `put_storage` outside its request loop (checking a folder may wait for a disk or share), in the
order the puts came: a put whose checks end after those of a newer one is answered but not applied. A folder whose
check takes more than 5 s is accepted, shown in error ("can't check the folder (the disk or share doesn't answer)")
and checked again before each run or start.

- `Location`: `ID`, `Kind` (`"gcs"`), `Bucket`, `Prefix` (`""` or ending in `/`), `Access` (`AccessKey` = `"key"`:
  the device gets only short-lived tokens; `AccessDevice` = `"device"`: the device's own Google credentials), `Full`
  (`full`, omitted when false; only sent to clients reporting `StorageVersion >= storage.VersionFull` (2)): the
  location is over its size limit, its tokens may not write, and copies that write to it (upload, two-way) are held
  with `HeldReason` `"storage_full"` (`storage.HeldStorageFull`) until it isn't; download copies run. A client that
  understands `Full` reports `StorageVersion` 2; `storage.Version` (1) stays the lowest version either side talks to.
  An item of an add-only location (server 0.50.0 and later) is sent with a location of its own, so that its tokens
  reach only its folder: `ID` = `"<location id>:<item id>"`, `Prefix` = the location's prefix + the item's, and the
  item's `Prefix` `""`. Object names are the same as with the location itself; nothing changes for the client (any
  version), which takes it as any other location.
- `Copy`: `LocationID` and `Prefix` (inside the location's prefix, `""` or ending in `/`; objects are named
  `Location.Prefix + Copy.Prefix + <slash path of the file>`); the source (`SourceKind` `"folder"` with an absolute
  `SourcePath`, or `"share"` with `Share` and a folder inside it); `Direction` (`"upload"`, `"download"`, `"both"`);
  `Deletions` (`"keep"`/`"mirror"`, one-way only; `"mirror"` deletes at the destination only files and folders this
  copy copied or found equal, as its index records, that are gone at the source — never one it never had); `Conflicts` (`"keep_both"`, `"newer"`, `"device"`, `"bucket"`,
  two-way only); `IntervalS`; the optional daily window `WindowFrom`/`WindowTo` (`"HH:MM"`, device local time, both
  empty = always); `RateKbps` (0 = no limit); `Skip` globs; `MaxDeletePct` (a run that would delete more is *Held*;
  0 = never hold, 100 = off); `Paused`; `RunRequested` and `ContinueRequested`, which change when someone presses
  *Run now* or *Continue* — the client acts once per new value.
- `Drive`: `LocationID`, `Prefix`, `Mount` (`"Z:"` or an absolute folder), `ReadOnly`, `AllUsers`, and the cache
  settings `CacheMaxMB`, `CacheMinFreeMB`, `CacheAgeH`, `SaveAfterS`, `FreshS`.

`PutReply.Items` has one `ItemAccept` per copy and drive: `OK`, or `Refused` = `"config"` (not allowed by the device's
settings: `[storage] allowed_paths`/`allowed_buckets`; a write into, inside or around a built-in system folder or a
`[file-reception] protected` one; a download or two-way copy or a cloud drive that isn't read-only while
`[file-reception] enabled = false`; a copy that would read the client's data folder or a folder holding its
configuration file), `"disabled"` (storage is off), `"unsupported"` (e.g. a cloud drive without a usable `procy`
program), `"invalid"`, with a `Message`.

### Backups (`Copy.Backup`)

A copy with `Backup` is a backup; it is sent only to clients reporting `StorageVersion >= storage.VersionBackup` (3),
which a client that knows it reports (older ones would take it for an ordinary copy). It must be `SourceKind` `"folder"`,
`Direction` `"upload"`, `Deletions` `"keep"` (or empty); `Backup.Pattern` is 1 to 4 slash-separated parts, each valid for
`path.Match`, none empty, `.` or `..`; `Backup.SettleS` is 60 to 86400; else the copy is refused as `"invalid"`.
`IntervalS` and the window aren't used (any value is accepted). The folder rules of copies apply.

- **When.** Never by an interval or at start: a run starts for a new `RunRequested`, acted on once also across
  restarts. A run under way goes on after a restart; a newer `RunRequested` that comes meanwhile is taken by it.
  `Paused` stops it; it goes on when resumed.
- **Which set.** The entries (files or folders, never links) that match the pattern, without skipped ones; the newest is
  the one with the newest modified time of its files. If it isn't newer than the last set uploaded, the run ends
  `nothing_new` (older sets are never uploaded, also when the server deleted them from the bucket). The set is finished
  when its paths, sizes and times stayed the same for `SettleS`, as seen by looking again over time (a file written on a
  network share may keep an old time), and its newest time is `SettleS` old. Device times aren't trusted ahead of the
  device's clock: a file time more than 5 minutes later than the clock is left out of its set's time, a set with only
  such times is never taken (so a set dated, say, 2099 never hides the sets after it), and when every set is like that
  the run fails with a message naming one and saying the device's clock or the files' times are wrong. A last uploaded
  time in the future is ignored too. `MadeAt` is never later than the device's clock. With the device's state lost
  (a new index), the newest set is taken whatever its times; what is in the bucket already counts as uploaded.
- **Upload.** Objects are `Location.Prefix + Copy.Prefix + <slash path of the file in the source folder>`, with the copy
  engine (resumable uploads, CRC32C, `RateKbps`, `Skip`), always with `ifGenerationMatch=0`: nothing is replaced or
  deleted, so add-only tokens are enough. An object that is there with the same size and CRC32C counts as uploaded; with
  other content the run fails. A set that changes after it was taken as finished fails the run. Failures that may pass
  (a broken line, an expired token, 5xx) are tried again every 5 minutes; the run stays `running` with a `Message`.
- **Status.** `CopyStatus.Backup` (`BackupRun`) is the last run, also after a restart. `Files` and `Bytes` count the
  objects below the set's folder whose names don't end in `/`: an empty folder in the set gets a 0-byte `folder/`
  object, which isn't counted. `CopyStatus.State` is `up_to_date` after `uploaded` or `nothing_new`, `error` with the
  message after `failed`, else `waiting`, `scanning` or `copying`; `Files`/`Bytes` are those of the last set uploaded.
- **What the server does with it.** It takes `MadeAt` for display only and orders sets by when it recorded them. A set
  name that doesn't match the pattern, or isn't clean, fails the run. A `nothing_new` naming a set the server hasn't
  recorded is checked like an `uploaded` one. A refusal reported for the copy after the run was asked for ends the run
  as failed, as does a connected client older than `VersionBackup`.

### Sealed secrets

`Put.Sealed` is `nacl/box.SealAnonymous` (golang.org/x/crypto/nacl/box) of the JSON of `Secrets` to the device's
`SecretsKey`; empty when no item needs a secret. Secrets are made **only in API processes** (device processes of a
cluster have no vault); device processes and peers relay `Sealed` but can't open it. The client opens it with the
private half of `storage.key`, keeps secrets in memory only, and drops them with the item.

`Secrets`:

- `Tokens`, keyed by `TokenKey(locationID, write)` = `"<location id>/ro"` or `"<location id>/rw"`: a `Token`
  (`AccessToken`, `Expires`) for `AccessKey` locations. It is made from the location's service-account key (OAuth2
  JWT-bearer, `gcs.ServiceAccountKey(key, gcs.ScopeCloudPlatform)` — STS refuses a source token without the
  cloud-platform scope — minted fresh for each exchange) and then downscoped by Google's STS (`gcs.Downscope`) to the
  location's bucket and prefix: `ro` (`roles/storage.objectViewer`) for Download copies and read-only drives, `rw`
  (`roles/storage.objectUser`) for the others. `Expires` is what STS says (about an hour). For an add-only location
  the `rw` token may add and read objects but not replace or delete one, and each item has its own location and
  tokens (above).
- `Shares`: the SMB password of each `SourceShare` copy, by copy ID.

`AccessDevice` locations carry no token: the device uses `gcs.DeviceCredentials([storage] google_credentials)`.

### `storage_status`

`Report` has a `CopyStatus` per copy and a `DriveStatus` per drive, the device's `Features` (`"copy"`, and `"drive"`
only with a usable `procy` program) and the `Procy` program's version. The client sends it every 30 s while anything
runs, every 60 s when idle, and at once on a change of state.

- Copy states: `waiting`, `scanning`, `copying`, `up_to_date`, `held` (with `HeldReason` = `"source_missing"`,
  `"source_empty"`, `"bucket_empty"`, `"new_index"`, `"too_many_deletes"` or `"storage_full"`, and `HeldDeletes`), `paused`, `error`, `refused` (with `Message`).
- Drive states: `mounted`, `mounting`, `not_mounted` (with `Message`), `stopping`.
- `UploadedBytes`/`DownloadedBytes` (copies) and `UploadedB`/`DownloadedB` (drives) are totals since the client
  started; the server meters the increase. `Errors` holds at most 20 paths.

### `storage_secrets`

`NeedSecrets.Reason`: `"start"` (the client has items but no secrets, e.g. after a restart), `"expiring"` (a token
expires within minutes), `"rejected"` (Google refused a token). An API process answers with a new `put_storage`.

## 3. The `procy storage drive` helper (`helper.go`)

`rport` runs one `procy storage drive` per cloud drive, with no arguments, and talks to it in JSON lines: one
`HelperMessage` per line on the helper's stdin (from `rport`) and stdout (from the helper). Stderr is the helper's log.

| `Type` | Direction | Fields | Meaning |
|---|---|---|---|
| `config` (`HelperConfig`) | rport → helper | `Drive`, `Location`, `CacheDir`, `GoogleCredentials` (AccessDevice: key file path or `""`) | first message, then again on change |
| `token` (`HelperToken`) | rport → helper | `Token` | a fresh token (AccessKey locations) |
| `stop` (`HelperStop`) | rport → helper | `DeadlineS` | upload what waits (up to `DeadlineS` seconds), unmount, exit 0. A removed (or suspended) drive gets 600; when `rport` itself stops it sends 1 and kills the helper after 3 s. |
| `status` (`HelperStatus`) | helper → rport | `Status` (`DriveStatus`) | every 10 s and on change |

`procy storage capabilities` prints `HelperCapabilities` (`Version` = `HelperVersion`, `Procy` = its version, `Features`
= `["drive"]` where mounting works on the platform) as JSON and exits 0; `rport` uses it to find a usable helper,
looked up beside `rport`, then at `[storage] procy_path`. `rport` restarts a helper that exits, with backoff, and
reports "procy not found / too old" when the capabilities command fails.

## 4. The GCS client (`gcs/`)

A client for the JSON API of Google Cloud Storage, standard library only (no Google SDK). Its guarantees, which the copy
engine and the cloud drive rely on:

**Requests.** Objects are addressed at `/storage/v1/b/BUCKET/o/NAME` with `NAME` escaped as one path segment (a `/` is
`%2F`); uploads at `/upload/storage/v1/b/BUCKET/o`. `Options.Endpoint` defaults to `$STORAGE_EMULATOR_HOST` when set
(and then no token is sent, so credentials never go in clear to a host named by the environment), else
`https://storage.googleapis.com`. Object names are checked before sending: 1–1024 bytes of UTF-8, no CR or LF,
not `.` or `..`.

**Objects.** `Object` has `Size`, `CRC32C`, `Generation`, `Metageneration`, `Updated`, custom `Metadata`, and `MTime`:
metadata `goog-reserved-file-mtime` (Unix seconds, as `gcloud storage` and gcsfuse write it), else `Updated`. `Put` and
`StartUpload` write `goog-reserved-file-mtime` when `PutOptions.MTime` is not zero, `SetMTime` always; `Copy` keeps the source's metadata.

**Preconditions.** `IfGenerationMatch` `0` means "must not exist", `n` means "its generation is n". A failed
precondition is `ErrPrecondition` (412); a missing object or generation is `ErrNotFound` (404, and 410 for a gone
upload session). Every other API error is a `*gcs.Error` with `Op`, `Name`, `Status`, `Message`.

**Integrity.** CRC32C is written as base64 of the 4 big-endian bytes. `Put` computes the content's CRC32C and sends it
(`X-Goog-Hash` and the resource's `crc32c`), so Google refuses a body that changed on the way, and checks the stored
size and CRC32C. A resumable upload sends `crc32c` in the session's resource **only when `PutOptions.CRC32C` is given**
— callers should give it (the copy engine computes it while scanning), because only that catches a file that changed
while it was being uploaded; Google then refuses the upload at its end. Without it, `Send` still checks the stored
size, and, for a session it followed from byte 0, that the stored CRC32C is the one of the bytes it read and sent. Reading a whole object checks its CRC32C at the end (not for
gzip-stored objects). A read keeps to the generation of its first answer, so a resumed read can't mix two versions.

**Retries.** Exponential backoff from `Options.Backoff` (1 s) doubling to 32 s, with jitter, up to `Options.Attempts`
(6) sends; contexts are honored while waiting.

| Request | Retried on 408, 429, 5xx, broken connections |
|---|---|
| `Stat`, `List` (per page), `Read` (and resuming a broken or stalled download where it stopped), `SoftDeleteDays`, opening an upload session, resumable chunks and status queries, `Copy` calls that continue a rewrite token, `SetMTime`, `Downscope` | yes |
| `Put`, `Delete`, `Copy` **with** a generation precondition | yes; a 412 or 404 on a retry, after an earlier attempt whose answer was lost, is checked (with a retried Stat; when that fails the error says the outcome is unknown, never a false 412) (`Put`: the object has the sent size, CRC32C and metadata; `Delete`: gone; `Copy`: the destination has the source's size and CRC32C; `SetMTime`: the metadata is set) and is then success |
| `Put`, `Delete`, `Copy` **without** a precondition | only when the attempt surely didn't reach Google (connection refused, DNS, 429). After a doubtful failure `Put` returns success if the object has the sent content and metadata, `Copy` if the destination has the source's, `Delete` if the object is gone; else the error is returned and the caller decides |

401, 403, 400 and other 4xx are never retried, nor are certificate errors. A token source that can't make a token for a lasting reason (refused
grant, no credentials, no metadata server) is not retried either.

**Resumable uploads.** `StartUpload` opens a session (the precondition is checked when it completes); `Upload.Send`
sends 16 MiB chunks (`Options.ChunkSize`, a multiple of 256 KiB) with `Content-Range`, follows Google's `308` and its
`Range` header, and after a failure asks for the committed size (`Content-Range: bytes */SIZE`) and goes on from there;
`progress(n)` gets the bytes newly committed by each chunk. A chunk that moves no byte for `Options.IdleTimeout`
(2 min) is cut and resumed. The session URI (`Upload.URI`) can be kept: `ResumeUpload(uri, size)` continues after a
restart (Google keeps sessions a week); a gone session is `ErrNotFound`. Session URIs must be on the endpoint's host,
and chunks are sent without the access token (the URI is the authority).

**Bounds.** Answers are untrusted: one object's JSON at most 1 MiB, a listing page at most 32 MiB and 5000 entries,
error bodies 8 KiB; names outside the asked prefix or invalid are dropped from listings; a repeated page token stops
the listing with an error.

**Listing.** `List(prefix, delim, obj, dir)` asks `maxResults=1000` and
`fields=items(name,size,crc32c,generation,metageneration,updated,metadata),prefixes,nextPageToken`, and calls `obj`
and `dir` (prefixes, only with a delimiter) together in name order. `PrefixSize(prefix)` sums the live objects'
sizes with `fields=items(name,size),nextPageToken` (soft-deleted objects are not counted).

**Soft-deleted objects.** With a bucket soft-delete policy, deleted and overwritten generations are kept until their
hard-delete time. `ListSoftDeleted(prefix, obj)` lists them (`softDeleted=true`; objects carry `SoftDeleteTime` and
`HardDeleteTime`). `Restore(name, generation)` first reads the soft-deleted generation (`softDeleted=true&generation=G`),
and the live object, then `POST .../o/NAME/restore?generation=G&ifGenerationMatch=LIVE` (`LIVE` 0 when there is
none): the object becomes live again with a new generation (a live object of the name is replaced, and soft-deleted in
turn). The precondition makes retries safe: a 404 or 412 on a retry, or a doubtful failure, is success when the live
object is newer than both and has the soft-deleted generation's size, CRC32C and mtime. A second `Restore` call after
one that succeeded may answer `ErrNotFound`. Restoring needs `storage.objects.restore`.

**Credentials.**

- `StaticToken`, and `MetadataToken()` (the metadata server, `$GCE_METADATA_HOST` or `169.254.169.254`, never through
  a proxy; off a Google machine it fails fast with an explanation).
- `ServiceAccountKey(json, scope)`: JWT-bearer grant signed RS256 with the key; the key's `token_uri` must be a
  Google token endpoint. Tokens are cached until 5 minutes before they expire.
- `DeviceCredentials(path)`: `path`, else `$GOOGLE_APPLICATION_CREDENTIALS`, else gcloud's
  `application_default_credentials.json` (`$CLOUDSDK_CONFIG`, else `~/.config/gcloud`, `%APPDATA%\gcloud` on
  Windows), else the metadata server. Files may hold a `service_account` key or `authorized_user` credentials.
- `Downscope(ctx, hc, source, bucket, prefix, write)`: `source` must have scope `ScopeCloudPlatform`. A token exchange at `https://sts.googleapis.com/v1/token`
  (`grant_type=urn:ietf:params:oauth:grant-type:token-exchange`, subject and requested token types
  `urn:ietf:params:oauth:token-type:access_token`, `options` = the Credential Access Boundary JSON from
  `AccessBoundary`). The boundary has one rule: `availablePermissions` `inRole:roles/storage.objectViewer` (or
  `objectUser` with `write`), `availableResource` `//storage.googleapis.com/projects/_/buckets/BUCKET`, and, when
  `prefix` is not `""` (it must end in `/`), the condition
  `resource.name.startsWith('projects/_/buckets/BUCKET/objects/PREFIX') || api.getAttribute('storage.googleapis.com/objectListPrefix', '').startsWith('PREFIX')`,
  which allows the objects under the prefix and listings of it. A downscoped token can't read bucket metadata, so
  `SoftDeleteDays` needs the undownscoped credentials. When STS gives no `expires_in` (a person's source token, whose
  downscoped token expires with it), `Downscope` says 30 minutes from now.
- `DownscopeRules(ctx, hc, source, bucket, rules)`: one boundary with one access boundary rule per `gcs.Rule`
  (`Prefix`, `Write`), built as above, in order; 1 to `gcs.MaxRules` (10, Google's limit) rules, else an error before
  anything is sent. The token may do what any rule allows. `Downscope` is `DownscopeRules` with one rule and sends the
  same bytes as before.

**The fake (`gcs/gcstest`).** `gcstest.New(t)` serves one bucket (`example-bucket`) with everything above, plus
Google's OAuth token endpoint, STS (which refuses key-made source tokens without the cloud-platform scope, and holds
its tokens to their boundary, of one or more rules — `Rules(token)`; `ScopedToken(rules...)` makes such a token
without an exchange; an `AddOnly` rule may add objects but not replace or delete them: 412 when `ifGenerationMatch`
fails, else 403) and a metadata server (`UseForAuth`). With
`SetSoftDeleteDays(n)` it keeps deleted and overwritten generations (`SoftDeleted()`), lists and restores them.
Fault hooks: `Fail(op, n, status)` (status 0 drops the connection), `LoseAnswer(op, n)` (the request takes effect, the
answer is lost), `CutUpload(after)`, `CutRead(after)`, `ExpireUploads()`; `Calls(op)` and `LastQuery(op)` count and
show requests. `TestEmulator` runs the client against fsouza/fake-gcs-server when `PROCY_TEST_GCS_EMULATOR` is its URL.
The fake ignores `fields=` (it always answers whole resources) and has no per-object write rate limit (Google answers
429 to more than about one write per second to one name); inject that with `Fail(op, n, 429)`.
