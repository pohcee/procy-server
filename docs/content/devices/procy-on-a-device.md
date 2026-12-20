---
title: "procy on a device"
weight: 25
slug: procy-on-a-device
---
{{< toc >}}

`procy` is one program for two jobs. People use it to [connect to devices](/docs/remote-access/connecting-with-procy/).
On a device, the same `procy` manages the Procy client with `procy service`: it shows whether the client runs, starts
and stops it, shows its log and updates it. The client itself stays its own program and service, `rport`, with the
same files as before.

Client archives and installers that include `procy` put it next to the client:

| | Linux | Windows |
| --- | --- | --- |
| Installer (pairing) | `/usr/local/bin/procy` | `C:\Program Files\rport\procy.exe`, added to the system `PATH` |
| deb or rpm package | `/usr/bin/procy` | |
| MSI | | `C:\Program Files\rport\procy.exe`, added to the system `PATH` |

A [client update](/docs/devices/client-pairing/#updating-clients) installs or updates `procy` together with the
client, and rolls both back together. A device installed before `procy` came along gets it with its next update, and
keeps working the same way until then. If `/usr/local/bin/procy` is already another program, the installer and the
update leave it alone and say so; the client is installed or updated anyway.

On macOS and FreeBSD there is no installer: the client archive has `procy` next to `rport`, and you copy both by hand
(see [Add a device](/docs/devices/install-and-run-a-client/#by-hand-macos-and-other-systems)).

To check whether a device has it, run `procy service status`. If `procy` isn't found, or has no `service` command,
the device doesn't have it yet: [update the client](/docs/devices/client-pairing/#updating-clients),
or use the commands in [Without procy](#without-procy).

## Installing procy doesn't make a device

Installing `procy` and signing in to Procy never make a computer a device, and never let anybody reach it. Only
pairing does that: the install command from **Devices → Add device**, which writes the client's configuration with
the device's credentials and starts the client.

## Three switches

Every computer with `procy` has three switches:

| Switch | What it means | On a laptop after `procy login` | On a device after pairing |
| --- | --- | --- | --- |
| **Connect out** | Use services on other devices | On | Off, until somebody signs in |
| **Accept connections** | Let Procy reach services on this computer | Off | On |
| **Be managed** | Remote commands, scripts and file reception | Off | As chosen with the [installer options](/docs/devices/install-and-run-a-client/#installer-options) |

- **Connect out** is on for a user who has signed in with `procy login`, or who uses an API token. It is per user: if
  one person signs in on a device, it's on for that person only.
- **Accept connections** is on when the client is paired and runs. `tunnel_allowed` in the `[client]` section of
  `rport.conf` limits which services Procy can reach.
- **Be managed** is on when the device is paired and at least one of remote commands (`[remote-commands]`), remote
  scripts (`[remote-scripts]`) or file reception (`[file-reception]`) is enabled in `rport.conf`. To change them, edit
  `rport.conf` and run `procy service restart`.

Accept connections can be on while be managed is off.

### See the switches

```text
$ sudo "$(command -v procy)" status --switches
This computer: pacs-gateway
  Connect out          off   Nobody is signed in to Procy here.
  Accept connections   on    Device pacs-gateway on connect.procy.sh. The client is running.
                             Only these services: 127.0.0.1:22, 127.0.0.1:11112
  Be managed           on    Commands on, scripts off, file reception on.
Client: rport 0.31.0 (/usr/local/bin/rport, systemd). Last update: success, 0.30.3 to 0.31.0, 2026-12-20 10:04 UTC.
```

On a laptop where somebody signed in:

```text
$ procy status --switches
This computer: alex-laptop
  Connect out          on    Signed in to procy.sh as alex (Example Org) until 2027-01-18.
  Accept connections   off   This computer isn't a device. Pairing makes it one.
  Be managed           off   This computer isn't a device.
```

`procy status` without `--switches` prints what it printed before. `procy service` and `procy status --switches` also
work in the Bash version of `procy` on a person's computer, which runs the `procy` program for them. On Linux, a normal user can't read
`rport.conf`: without `sudo`, `procy status --switches` shows whether the client runs and says to run it with `sudo`
for the details. The example gives `sudo` the full path, because on some systems it doesn't search `/usr/local/bin`. `--json` prints the same as JSON.
Neither ever shows the client's password.

### What the client says itself

`rport --print-switches` prints the last two switches as JSON and exits. It only reads the configuration file: it
doesn't connect and changes nothing.

```shell
sudo rport --print-switches -c /etc/rport/rport.conf
```

On Windows:

```powershell
& 'C:\Program Files\rport\rport.exe' --print-switches -c 'C:\Program Files\rport\rport.conf'
```

```json
{
  "v": 1,
  "accept_connections": {
    "on": true,
    "device": {
      "id": "",
      "name": "pacs-gateway",
      "server": "https://connect.procy.sh"
    },
    "tunnel_allowed": ["127.0.0.1:22", "127.0.0.1:11112"],
    "accept_from_server": null,
    "accept_people": null
  },
  "be_managed": {
    "on": true,
    "commands": true,
    "scripts": false,
    "file_reception": true
  },
  "client": {
    "version": "0.32.0"
  }
}
```

- `v` is the version of the format.
- An empty `id` or `name` means that the client uses the system's ID or hostname.
- `tunnel_allowed` is `null` when every service is allowed.
- `accept_from_server` and `accept_people` are `null` when `rport.conf` doesn't set them, which accepts both.

The client writes the same JSON to `switches.json` in its data directory each time it starts (`/var/lib/rport` on
Linux, `C:\Program Files\rport\data` on Windows when installed with the installer). After a change of `rport.conf`,
restart the client.

Every user of the device may read the file, if they can open the data directory. Some Linux systems create that
directory for the client's user only; there, reading it still needs `sudo`. The file never holds a password or another
credential. If the client can't write it, it logs that and works as usual. Older clients don't write it.

## procy service

```shell
procy service status [--json]
procy service start | stop | restart [--yes]
procy service logs [-f] [-n LINES]
procy service install --pairing-code CODE --server URL [-- INSTALLER FLAGS]
procy service install --config FILE
procy service update [--unstable] [--server URL] [--wait | --no-wait] [-- UPDATE SCRIPT FLAGS]
procy service update --status [--json]
procy service uninstall [--server URL] [--yes]
```

| Command | What it does |
| --- | --- |
| `status` | The client's version, path, service manager, whether it runs, its configuration file and the last update's result. |
| `start`, `stop`, `restart` | Starts, stops or restarts the client with the system's service manager, and checks that it then runs or is stopped. |
| `logs` | The client's log: `log_file` of `rport.conf`, else the systemd journal. `-f` follows it, `-n` sets the number of lines. |
| `install --pairing-code` | Downloads and runs the installer of a pairing code, as the command from **Add device** does. Its flags go after `--`. |
| `install --config` | For a client installed by hand: registers and starts the service for a paired `rport.conf`. |
| `update` | Runs the [update script](/docs/devices/client-pairing/#updating-clients) as **Client update** does. Its flags go after `--`; `--unstable` for the unstable channel. On a terminal it waits for the result; from a script only with `--wait`. `--no-wait` never waits. |
| `update --status` | The last update's result: `success`, `rolled_back`, `rollback_failed` or `running`, with versions and times. |
| `uninstall` | Removes the client, as the installer's uninstall does. A person's sign-in stays. It asks first; `--yes` answers the question. |

`--config FILE` is for a configuration file in another place. It works with `status`, `logs` and `install`; the other
commands always use the installed service.

`status`, `logs` (where the log is readable) and `update --status` work as a normal user. The others need root or an
administrator. On Linux, macOS and FreeBSD, run from a terminal without `sudo`, `procy` runs itself again with `sudo` and
says so; from a script, it prints the command to run and exits with 1. On Windows, it asks for elevation in a terminal;
from a script, run it in a terminal opened as administrator.

On a system without `sudo`, `procy` prints the command to run as root.

`procy service update` and, on Linux, `procy service uninstall` need to know your server. They use `--server`, or the address the installer or the last update
saved in `procy.json`. A device installed before `procy` came along has no `procy.json` until its first update; until
then, add `--server https://procy.sh` (or your own server's address). Use `https`: over plain `http`, anybody on the
way can change the script that then runs as administrator, and `procy` warns about it.

If you type `sudo procy` yourself: on RHEL, Rocky and other systems whose `sudo` doesn't search `/usr/local/bin`, it
says "command not found". Use `sudo "$(command -v procy)"` there.

macOS and FreeBSD have no installer and no update script yet: there, `install --pairing-code` and `update` say so and
exit with 1. `install --config` and the other commands work.

### Over Procy itself

You may be connected to the device through the same client that you stop, for example with `procy ssh` or as a remote
command. `procy` takes care of that:

- **`restart`** runs in the background. Your connection breaks off, but the client is started again. Connect again and
  look at `procy service status`.
- **`stop` and `uninstall`** take the device offline, and nobody can bring it back through Procy. Over the client's own
  connection, `procy` says so and asks first; from a script, it changes nothing without `--yes`. Then it finishes in
  the background.

`procy` recognizes a remote command and an SSH session that come through this device's client. It can't recognize a
connection that reaches the device through another device. In a remote desktop session on Windows, it can't tell, so
it always asks.

### Uninstalling on Windows

`procy service uninstall` removes a client that the installer (pairing) set up. Remove one from the MSI in
**Settings → Apps**; `procy` says so. Windows can't delete a program while it runs, so `procy` runs the uninstall from
a copy of itself in a folder in `C:\Windows\Temp`, which only administrators can open. Windows deletes that copy at its
next restart.

### Exit codes

| Code | Meaning |
| --- | --- |
| 0 | Done. For `update --status`: the last update succeeded |
| 1 | Error |
| 2 | Wrong usage |
| 10 | An update is running |
| 11 | The update was rolled back: the old version runs again |
| 12 | The update failed, and so did its rollback |
| 13 | No update recorded |

`procy service update` ends with 11 and 12 too when it waits for the result.

## Two identities

A device has two kinds of credentials, and `procy` never uses one in place of the other:

| | The person's sign-in | The device's credential |
| --- | --- | --- |
| Made by | `procy login` | Pairing |
| Lives in | `~/.config/procy` (Windows: `%APPDATA%\Procy`) of that user | `/etc/rport/rport.conf` (Windows: `C:\Program Files\rport\rport.conf`) |
| Grants | What the person may do, until it expires | Only this device's connection to the server |

- `procy service` and `procy status` never send the device's credential anywhere and never print it.
- `procy login` never writes under `/etc/rport` or `C:\Program Files\rport`, and refuses to run as the client's own
  account (`rport`, or Local System on Windows).
- Run as root, `procy service` takes the server's address only from its command line, `/etc/rport/procy.json` or
  `rport.conf`, never from a user's sign-in or environment.

`procy.json` (`/etc/rport/procy.json`, `C:\Program Files\rport\procy.json`) holds the pairing address and where
`procy` was installed. It never holds a credential.

## Windows needs no SSH

Nothing in the installer, the update, the MSI or `procy service` asks for SSH or installs it. Remote desktop works
without it.

## Without procy

On a device without `procy`, the same tasks work as before:

| Task | Linux | Windows |
| --- | --- | --- |
| Status | `systemctl status rport` | `Get-Service rport` |
| Restart | `sudo systemctl restart rport` | `Restart-Service rport` (as administrator) |
| Log | `/var/log/rport/rport.log` | `C:\Program Files\rport\rport.log` |
| Update | [the update script](/docs/devices/client-pairing/#updating-clients) | [the update script](/docs/devices/client-pairing/#updating-clients) |
| Last update | `/var/lib/rport-update/status.json` | `C:\Program Files\rport\update\status.json` |

On Linux without systemd, use `sudo rc-service rport restart` (OpenRC) or `sudo service rport restart`.
