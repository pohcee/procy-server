# Protocol of drives

Spoken over the websocket `/api/v1/ws/remote-sessions`, which signs in to the storage first.

## Opening (text frames)

The access token goes in `Authorization: Bearer …` (or Basic, for API tokens); `access_token` in the address works as before.

```jsonc
{"type":"open","kind":"sftp",            // or "smb"
 "client_id":"…","host":"","port":0,      // "" = the device itself; 0 = 22 or 445
 "credential_id":0,"key_id":0,"username":"","password":"","save":false,
 "drive":{"share":"projects",             // smb only, required: one name, such as "C$"
          "path":"sub/dir",               // sftp: absolute, "" = the home folder; smb: inside the share
          "read_only":false,"computer":"office-laptop","mounted_as":"P:","app":"procy-drive/1.4.0"}}
```

The sign-in then uses the frames of terminals (`status`, `auth_required`/`auth`, `prompt`/`answers`, `host_key_changed`/`accept_host_key`, `error`), and ends with:

```jsonc
{"type":"ready","username":"…","credential_id":0,"notice":"",
 "drive":{"protocol":1,"id":"…","read_only":false,"encrypted":true,"case_sensitive":false,
          "read_window":4194304,"write_start":262144,"max_data":262144,"max_requests":32}}
```

`encrypted` is whether the way between the Procy server and the storage is. New error codes: `drives_unavailable`, `share_not_found`, `path_not_found`, `insecure_server` (no signing, or a guest sign-in). Text frames after `ready`: from the computer `{"type":"state","unsaved_files":2,"unsaved_bytes":123}` when it changes, and `{"type":"disconnect"}`; from the server `{"type":"exit","reason":"disconnected|access_lost|device_offline|connection_lost|server_stopping"}`. After `disconnected` and `access_lost` the program doesn't connect again by itself. A dropped drive isn't resumed but opened again; the server keeps nothing.

## Requests (binary frames, after `ready`)

`type (1 byte) | request id (uint32, big endian) | payload`

| Type | From | Payload |
|---|---|---|
| 1 | computer | the request, JSON |
| 1 | server | the answer, JSON; always the last frame of a request, and exactly one |
| 2 | both | data, at most `max_data` bytes |
| 3 | computer | the end of the data of a `put`, no payload |
| 4 | both | credit: uint32, so many more bytes of data may be sent |
| 5 | computer | cancel, no payload |

The computer picks the ids, and counts them up: a late frame for an answered request is ignored, one for a new request with the same id isn't. Text frames may also be `{"type":"ping"}`, answered with `pong`; websocket pings come every 20 s and must be answered. At most `max_requests` at a time. A `read` starts with a credit of `read_window`, a `put` with `write_start`; the server gives a `put` more as it can. Data beyond the credit ends the drive with `bad_request`.

| `op` | Fields | Answer |
|---|---|---|
| `list` | `path` | data: each frame a JSON array of entries |
| `stat` | `path` | `entry` |
| `read` | `path`, `offset`, `length` (0 = to the end), `expect` | data, then `entry` (the file as it was read) |
| `put` | `path`, `size`, `mtime`, `expect` | after the data: `entry`, once the file is complete and in place |
| `mkdir`, `rmdir` | `path` | `rmdir` only empty folders |
| `remove` | `path`, `expect` | only files and links |
| `rename` | `path`, `to`, `replace`, `expect` (of what is at `to`) | `entry` |
| `set_time` | `path`, `mtime`, `expect` | `entry` |
| `space` | | `total`, `free` (bytes) |

- `path` is relative to the drive, with `/`, without `.`, `..`, empty parts or NUL; `""` is the drive itself.
- `entry`: `{"name":"a.txt","size":1,"mtime":1797405547000000000,"dir":false,"read_only":false}`. `mtime` is in nanoseconds, as exact as the storage has it. Links are followed; broken ones, and what is neither a file nor a folder, are left out of lists.
- `expect`: absent (anything), `{"absent":true}`, or `{"size":1,"mtime":…}` from an earlier entry.
- Answer: `{"entry":{…}}`, `{"total":1,"free":1}`, `{}` or `{"error":{"code":"…","message":"…"}}`. Codes: `not_found`, `exists`, `changed` (the file isn't what `expect` says), `denied`, `read_only`, `not_empty`, `is_dir`, `not_dir`, `in_use`, `no_space`, `bad_name`, `bad_request`, `canceled`, `unsupported`, `failed`. `incomplete`: a `put` broke off and the file on the device is now damaged; send it again.

**A file that the computer damaged itself.** Some files can only be rewritten in place. Until everything is there, such a file has one byte more than was announced, and that last byte is zero. So after a `put` that got no answer, the computer asks for `stat`:

- The size and `mtime` that it sent: saved. The `mtime` may be rounded, to seconds over SFTP and to 100 ns over SMB.
- One byte more than it sent, and a `read` of that byte gives zero: damaged by this computer. Send it again, and expect that entry. Its `mtime` can be any, as the connection may have ended before the server could set it.
- Anything else: somebody else changed it, so keep both (conflict copy).

**Frames.** Data frames should be as large as `max_data` and the credit allow. At most 256 of one `put` may wait, so a computer that sends tiny ones is disconnected.

**Audit log.** The server records `put`, `mkdir`, `rmdir`, `remove` and `rename`, with `damaged` for a `put` that broke off after the old contents were gone. It doesn't record `set_time` or what was read.

