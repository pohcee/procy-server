# Changes to go-smb2 for Procy

A copy of [cloudsoda/go-smb2](https://github.com/cloudsoda/go-smb2) at `95be04a983b8` (BSD license, see `LICENSE`). The
first commit of this directory is the unmodified copy; each change below is a commit of its own, with a test that fails
without it. `git log -- third_party/go-smb2` shows them.

Procy speaks SMB through a device that could be hijacked. So that device must not be able to read or change files, or to
harm the server that this runs in.

| Change | Test |
|---|---|
| `smbtest`: a server for tests, which signs and encrypts, and can be made to lie | |
| A guest or anonymous session is refused in the last answer to a sign-in too, if signing is required (`ErrInsecure`). Before, whoever wrote that answer turned signing off. | `guest_test.go` |
| An answer without the right signature gives `ErrInsecure`, to tell it from one that is only broken. | `guest_test.go` |
| Everything is encrypted whenever the server can do it (SMB 3), and not only when it insists. `Session.Encrypted` and `Share.Encrypted` tell. A server that insists without having agreed to a cipher gets an error; before, that was a panic. | `encrypt_test.go` |
| Before SMB 3.1.1, the server is asked again, now signed, what was negotiated (`FSCTL_VALIDATE_NEGOTIATE_INFO`). Otherwise whoever is in the middle could make both sides speak a version that can't encrypt. | `downgrade_test.go` |
| `File.Stat`, lists, and other questions ask for an answer no larger than the credits that were there pay for. With many requests at once there weren't always enough, and servers refused with "invalid parameter": 11% of `File.Stat` with 16 at once. `Share.Stat` never asks that question, so it never failed. | `credits_test.go` |
| New: `Share.OpenWith` (chooses the share mode, so that nobody else has a file open while it is written), `File.Opened`, `File.Rename`, `File.DeleteOnClose`, `File.SetTime` and `Share.IsDisk`. `OpenFile` always lets everybody in, and renaming by name can hit another file than the one that was written. | `open_test.go` |
| The reason why a server refuses a sign-in is returned as `ResponseError` too if the server says so in its first answer. | `status_test.go` |
| Links that the server leaves to the client: an answer whose last part isn't padded was taken for broken, `..` was sent to the server, which doesn't take it, and a target above the share is now "not found". | `links_test.go` |
| Before and during the sign-in, nothing that a server says makes the client panic, go round forever or take much memory: the dialect must be one that was offered, sizes no smaller than servers must support, and an answer no longer than one can be (64 KiB before the sign-in, 1 MiB and a bit after it; 16 MiB were reserved at once before). | `hostile_test.go`, `internal/ntlm` |
| The same for files and folders: a write that says that 0 bytes were written (it was tried again forever) or more than were sent, entries of a list that overlap (gigabytes from 1 MiB), lists that never have anything in them, short resume keys. | `answers_test.go`, `internal/smb2` |
| When a connection ends, whoever waits for an answer or asks later gets an error, also after `Logoff` (that panicked, or waited forever), and also while a server takes nothing more (everybody waited forever). `Session.Done` tells. | `end_test.go` |
| A `File` that was forgotten isn't closed by its finalizer: that one waited for the server, and held up every other finalizer of the process. So close files. | `end_test.go` |

Not changed, but to know: give the library no context that can end while a request is being sent (`WithContext`). What was
to be sent is then used for the next request while it is still being sent, and the count of credits is wrong afterwards.
`server/drives/smb` lets its callers leave without waiting, and the request run on by itself.
