---
title: "procy-cli"
weight: 20
slug: cli
---
{{< toc >}}

`procy` is one program for working with devices from your terminal: list them, open SSH sessions and remote
desktops, copy and sync files, map drives, forward ports and open tunnels, all through your sign-in to Procy. It runs on
Linux, macOS, FreeBSD and Windows, and works with hosted Procy and with self-hosted servers. The source is at [github.com/pohcee/procy-cli](https://github.com/pohcee/procy-cli).

## Install

On Linux, macOS and FreeBSD (run it again to update):

```bash
curl -fsSL https://procy.sh/install-cli | bash
```

On Windows, in PowerShell (run it again to update):

```powershell
irm https://procy.sh/install-cli.ps1 | iex
```

Then sign in, with the name of your own server if you host it yourself:

```shell
procy login --host procy.sh
```

The installer installs the newest release for you alone, without an administrator. On Linux, macOS and FreeBSD the
commands in `~/.local/bin` all lead to the one program, with completion for bash and zsh. Some commands use programs of
the system: `ssh`, `scp`, `rsync`, `sshfs` and, for [drives](#procy-mount), FUSE 3. The installer tells which are
missing and doesn't install anything else. With `PROCY_INSTALL_PACKAGES=yes` it installs them with your package
manager (Debian, Ubuntu, Fedora, openSUSE, Arch and their relatives), for which `sudo` may ask for your password.

On Windows, `procy.exe` has the same commands except `rsync` and `sshfs`. The installer also installs the driver for
drives, for which Windows asks for an administrator.

The commands use the proxy in `HTTPS_PROXY` or `ALL_PROXY` (also SOCKS5) and respect `NO_PROXY`. Behind a proxy that
inspects HTTPS, set `PROCY_CA_FILE` to its certificate.

To remove the commands from Linux, run `~/.local/share/procy/cli/uninstall.sh`.

### With an API token

For automation, or instead of signing in, create an [API token](/docs/api-and-cli/api-authentication/) (scope
**Read + write**, since the commands create tunnels) and set these in your shell profile:

```bash
export PROCY_HOST=procy.sh                          # the server; the API is https://$PROCY_HOST/api/v1
export PROCY_CREDENTIALS='you@example.com:<api-token>'
```

For a self-hosted server, set `PROCY_HOST` to its host name. The server must be reachable over HTTPS.

{{< hint type=note >}}
The commands were called `rport-*` before. `rport-clients`, `rport-ssh` and the others are still installed as
wrappers that run the matching `procy-*` command, and `RPORT_HOST` / `RPORT_CREDENTIALS` are still read when the
`PROCY_*` variables are not set. Move to the new names; the old ones will be removed in a future major release.
{{< /hint >}}

## How it finds and reaches devices

Commands take a device by its **name**, which must match exactly one device.

To reach a device, `procy ssh`, `scp`, `rsync`, `sshfs` and `rdp` connect through your sign-in, with
[`procy connect`](#procy-connect): no port is opened on the server, and your computer needs only outgoing port 443.
See [connecting with procy](/docs/remote-access/connecting-with-procy/) for what the messages about encryption mean.

When the server can't do this yet, they open (or reuse) an [on-demand tunnel](/docs/remote-access/on-demand-tunnels/)
to the device's port instead, allowed only from your current public IP address and closed after 5 idle minutes, and
say so. With `--end-to-end` or `PROCY_END_TO_END=1` they stop instead. If your organization has
[public ports](/docs/hosted/organizations/#public-ports) off, they stop too, with exit code 2: "This Procy server can't
connect through a sign-in, and public ports are off in your organization. Ask an administrator."

A device can refuse connections (see
[what the device accepts](/docs/devices/install-and-run-a-client/#what-the-device-accepts)). Then the commands print
the server's message, such as "NAME doesn't accept connections from people's procy (its [connections] accept_people
setting).", and stop with exit code 2. Nothing else is tried.

The SSH username comes from the device's default SSH [credential](/docs/remote-access/terminal/#credentials); add one on
the device's **Settings → Credentials & meta-data** tab. Without one, the device's `ssh-user` vault entry is used, then the username of its RDP
credential: a Windows device needs no SSH credential. Only the username is read: authenticate to SSH as usual, for
example with your SSH key.

With `--path direct-first` or `--path direct`, or with `PROCY_PATH`, the data goes straight to the device instead of through the
Procy server. See [straight to the device](/docs/remote-access/connecting-with-procy/#straight-to-the-device).

## Commands

All commands print help with `-h` or `--help`.

### procy-clients

List devices with their status, host name and number of tunnels.

```text
$ procy-clients
CLIENT_NAME   CLIENT_ID                              STATUS   HOSTNAME    TUNNELS
client-01     e0668077-d9b8-40aa-b5e6-420f38b05637   online   10.2.20.10  1
client-02     e0668077-d9b8-40aa-b5e6-420f38b05638   offline  10.2.20.11  0
```

* `--status=online` or `--status=offline` (`-o` is short for online) filters by status.
* `--json` prints the raw API response, for scripts.

### procy forward

Forward a port of a device, or of a host on its network, to `localhost` on your computer:

```text
$ procy forward erp-gateway 11112
Connected to erp-gateway as jason. Encrypted from this computer to erp-gateway.
localhost:11112 → erp-gateway 127.0.0.1:11112        Ctrl+C to stop
$ procy forward --local 8443 web-01 192.168.1.50:443
```

* `--local PORT` listens on another local port than the device's. A port in use is an error.
* `--end-to-end` refuses connections that wouldn't be encrypted to the device.
* `--path` says how the connections go: `relay`, `direct-first` or `direct`.
* `--wait SECONDS` is how long it waits for a server or device that is away for a moment (60 unless
  `PROCY_CONNECT_WAIT` says another time; `0` doesn't wait).

It listens on `127.0.0.1` and `::1` only, until Ctrl+C, a sign-out, the loss of your access, or a refusal by the
device. When the server or the device is away for a moment, it keeps listening and new connections wait. Details in
[connecting with procy](/docs/remote-access/connecting-with-procy/#forward-a-port).

### procy connect

Connect standard input and output to a port of a device, for `ProxyCommand` in your SSH configuration and for scripts:

```text
procy connect --stdio --scheme ssh -- web-01 22
procy connect --check -- web-01 22
```

* `--stdio` passes the bytes; the messages go to standard error. `--quiet` leaves out the first ones, but never the
  sentence that says the connection isn't encrypted to the device.
* `--check` only asks the server whether you may connect, and prints its answer as JSON. It answers at once unless
  `--wait` or `PROCY_CONNECT_WAIT` is given.
* `--wait SECONDS`: how long to wait while connecting when the server or the device is away for a moment (60 by
  default, `0` doesn't wait). See
  [when the server or the device is away](/docs/remote-access/connecting-with-procy/#when-the-server-or-the-device-is-away-for-a-moment).
* `--scheme` names the service (`ssh`, `rdp`, `scp`, `rsync`, `sshfs`, `forward`) in tunnel activity.
* A connection encrypted to the device goes on after a short break of its way, where the server and the device can;
  `PROCY_RESUME=0` turns that off. See
  [connections that go on after a break](/docs/remote-access/connecting-with-procy/#connections-that-go-on-after-a-break).
* `--end-to-end` refuses a connection that wouldn't be encrypted to the device.
* `--path` says how the connection goes: `relay`, `direct-first` or `direct`.

| Exit code | Meaning |
| --- | --- |
| `0` | done |
| `1` | an error: the network, a proxy, the sign-in ended |
| `2` | refused (no access, device offline, not allowed on the device, ...); nothing else is tried |
| `3` | the Procy server is too old for this; the caller may open a tunnel instead |
| `4` | `--end-to-end`, and the connection would not be encrypted to the device |
| `5` | `--path direct`, and there is no direct connection |

An `ssh_config` example is in [connecting with procy](/docs/remote-access/connecting-with-procy/#your-own-ssh-configuration).

### procy-status

Print the server's status as JSON (`GET /status`).

### procy-ssh

Open an SSH session on a device, or run one command there:

```text
procy-ssh client-01
procy-ssh client-01 "ls -l /tmp"
```

`-v` prints what it does, for troubleshooting, including the `ProxyCommand` it gives SSH. Host key checks are skipped,
as before.

On Windows, `procy ssh` uses the OpenSSH client of Windows (Settings → System → Optional features → OpenSSH Client).
Nothing else in procy needs it.

### procy-rdp

Open your computer's own remote desktop program on a device:

```text
procy rdp client-01
procy rdp -u 'CORP\jo' client-01
procy rdp client-01 3389 192.168.1.50
```

The device port is `3389` unless you give another one. With a third argument you connect through the device to another
host on its network.

It forwards a free local port to the device (as [`procy forward`](#procy-forward) does), starts your remote desktop
program on it, and stops when the program is closed. It starts the first program it finds: Remote Desktop Connection
(Windows), FreeRDP, Remmina, KRDC, rdesktop, or the app for `.rdp` files on macOS (Windows App). If there is none, it
says so and connects nothing.

The username is the one of the device's default remote desktop [credential](/docs/remote-access/terminal/#credentials),
or the one you give with `-u`. The program asks for the password: saved passwords are not used. `procy rdp` needs
procy-cli 1.3.0 or newer.

### procy-scp

Copy files to or from a device. Write the remote side as `<device name>:<path>`:

```text
procy-scp local-file.txt client-01:/tmp/remote-file.txt
procy-scp client-01:/var/log/syslog ./
```

### procy-rsync

Sync files or folders with rsync over SSH. `-d` deletes files at the destination that aren't in the source
(`rsync --delete`):

```text
procy-rsync ./site/ client-01:/var/www/site/
procy-rsync -d client-01:/etc/nginx/ ./nginx-backup/
```

### procy-sshfs

Mount a folder of a device locally with SSHFS:

```text
procy-sshfs client-01:/home/admin /mnt/client-01
```

### procy mount

{{< hint type=note >}}
This is a beta, since procy-cli 1.4.0. Keep a backup of important files.
{{< /hint >}}

[Map a folder of a device](/docs/remote-access/drives/), or a share on its network, as a drive of this computer. This
doesn't use SSH on your computer, and a Windows device needs none either.

```bash
procy mount web-01:/var/www ~/www               # a folder of a device
procy mount web-01://nas/projects ~/projects    # a share that the device can reach
procy mount 'office-pc:C:\Data' ~/data          # a folder of a Windows device
procy mounts                                    # your drives, and what isn't saved yet
procy mount                                     # the same, and how to mount shared storage if you can
procy unmount ~/www
```

| Option | What it does |
| --- | --- |
| `--as 'DOMAIN\user'` | signs in with this account: with its password saved in Procy, or you are asked |
| `--read-only` | changes nothing on the device |
| `--at-login` | maps the drive again each time you sign in to this computer |
| `procy unmount --now` | doesn't wait for files that aren't saved yet; they are sent when you map the drive again |
| `procy unmount --forget` | also ends `--at-login`, and deletes what is kept for the drive on this computer |
| `procy unmount --all` | unmaps all your drives |

`--forget` also deletes files that aren't saved yet, if you add `--now` or the drive isn't mapped.

**On Linux** you need FUSE 3 (the package `fuse3`), on amd64 or arm64. The first time, the command downloads the program
`procy-drive` from the [release](https://github.com/pohcee/procy-cli/releases) of its version and checks it.

**On Windows** you don't need Bash or the other commands. Run this in PowerShell. It installs `procy.exe` and the drive
driver [WinFsp](https://winfsp.dev), for which Windows asks for an administrator:

```powershell
irm https://procy.sh/install-cli.ps1 | iex
```

Then sign in to your server, and map a drive to a letter:

```shell
procy login --host procy.sh
procy mount office-pc:C:/ P:
```

A device with `accept_from_server = false` takes no drives. `procy mount` then prints "NAME doesn't accept connections
made by the Procy server (its [connections] accept_from_server setting).", and on Linux and macOS
"Use procy sshfs DEVICE instead.", and stops with exit code 2.

### procy mount shared

{{< hint type=note >}}
This is a beta, since procy-cli 1.16.0. It needs a server with shared storage (0.45.0 or later).
{{< /hint >}}

Open your organization's [shared storage](/docs/remote-access/shared-storage/) as a drive of this computer. An
administrator turns it on and gives user groups access on the website (**Settings → Cloud storage → Shared storage**).

```shell
procy mount shared S:                     # Windows: a drive letter
procy mount shared ~/shared               # Linux: an empty folder
procy mount shared S: --read-only
procy mount shared S: --cache-size 20GB   # how much of what was only read is kept here (default 10 GiB)
procy unmount shared
```

The files go directly between this computer and Google; the server only gives access, for 15 minutes at a time,
to the folders your user groups may use. Folders you may only read are read only on the drive, and folders you may
not see aren't shown. `--at-login` mounts it again at each sign-in, as for other drives. `--as` isn't for shared
storage: it uses your Procy sign-in. Like `procy mount`, it works on Linux (amd64 and arm64) and Windows.

| Message | What it means |
| --- | --- |
| "shared storage isn't turned on in this organization" | an administrator turns it on on the website |
| "you have no access to shared storage" | no rule gives one of your user groups access |
| a program can't save: read only | you may only read this folder. `procy mounts` shows saves that were waiting then with "Read only: …" |
| a program can't save: disk full | Procy storage is over its size limit. Saves that were waiting stay here (`procy mounts`) and go up later |
| "Shared storage can't be used: …" | shared storage was turned off, or its place can't be used now |
| "An administrator ended this session of shared storage." | the drive was disconnected on the website. Files not saved yet stay on this computer |
| "An administrator moved shared storage to another place." | mount it again: `procy mount shared` |
| "this Procy server has no shared storage" | the server is older than 0.45.0 |

### procy storage

{{< hint type=note >}}
This is a beta, since procy-cli 1.15.0. It needs a server with cloud storage (0.44.0 or later).
{{< /hint >}}

See and run the [cloud storage](/docs/remote-access/cloud-storage/) of your organization: copies of devices' folders to
Google Cloud Storage buckets, and cloud drives. They are set up on the website; these commands show them and start,
pause and resume copies.

```shell
procy storage locations          # the storage locations (buckets), and how devices reach them
procy storage list               # every copy and cloud drive, with its state
procy storage list file-server   # those of one device
procy storage run COPY           # start a copy now, not at its next check
procy storage pause COPY
procy storage resume COPY
procy storage continue COPY      # let a held copy go on that would delete many files
```

`COPY` is the id that `procy storage list` shows. `--json` prints what the server answered. Running, pausing,
resuming and continuing copies is for administrators. With a server that has no cloud storage, the commands say so.

`procy storage drive` and `procy storage capabilities` are for the Procy client on a device, which uses them to run
cloud drives. They aren't for people.

### procy operator

For platform operators, the administrators of the organization `_system`: the
[features that operators turn on](/docs/self-hosting/multi-tenancy/#operator-enabled-features) for each organization,
and the organizations' requests for them. Since procy-cli 1.16.0, with a server of 0.45.0 or later.

```shell
procy operator org show ORG                                # an organization's features and open requests
procy operator org set ORG procy-storage on --limit 50GB   # Procy storage, with the organization's size limit
procy operator org set ORG desktop-recordings off
procy operator requests                                    # the open requests of all organizations
procy operator requests --decline ID --answer "TEXT"       # the administrators are emailed the answer
```

`ORG` is an organization's id or name. Turning a feature on also closes its open request. Without `--limit`, the
organization keeps its limit, or the server's default. Turning Procy storage off stops its access at once, and its
files are deleted after 30 days unless it is turned on again before then. `--json` prints what the server answered.
Anybody else gets "Only Procy's operators (administrators of the organization _system) may do this."

### procy direct

For administrators: [direct connections](/docs/devices/direct-connections/).

```text
procy direct                                      # what is set for the organization
procy direct path direct-first                    # how procy connects unless a command says otherwise
procy direct key add 2026-a public.pem            # the key that your web application signs with
procy direct page add https://app.example.com     # its pages
procy direct tunnel DEVICE 8090                   # let the pages reach this one port of the device
procy direct tunnel DEVICE 8090 --path direct     # the same, but never through the Procy server
procy direct port DEVICE 7651                     # a UDP port that the site's router forwards to the device
procy direct check DEVICE                         # whether direct connections can work there
```

`procy direct --help` lists all commands. `--json` prints what the server answered.

### procy-tunnel

Open (or reuse) a tunnel and print how to reach it, for use in your own scripts. To reach a port without opening one on
the server, use [`procy forward`](#procy-forward) instead. The second argument is the device
port (default `22`):

```text
$ procy-tunnel client-01
admin|usc1-1.connect.procy.sh|20417
$ procy-tunnel client-01 3389
|usc1-1.connect.procy.sh|20533
```

The output is `<ssh-user>|<host>|<port>`; for a remote desktop (port 3389) no SSH username is needed and it is empty.
Give a third argument to forward through the device to another host on its network instead; the output is then
`<host>|<port>` and the tunnel closes after 60 idle minutes:

```text
$ procy-tunnel client-01 80 192.168.1.50
usc1-1.connect.procy.sh|20871
```

A tunnel is a public port, so it needs your organization's
[public ports](/docs/hosted/organizations/#public-ports) to allow it. When they don't, `procy tunnel` prints why on
standard error and stops with exit code 2:

* **Public ports off:** "Public ports are off in your organization. Use procy forward DEVICE PORT instead." For SSH and
  remote desktop it adds "(procy ssh DEVICE / procy rdp DEVICE connect without a port.)"
* **An IP list required, or one that is too wide:** the server's message, such as "This organization allows public
  ports only with an IP list. Add the addresses that may connect."

### procy-metadata

Print all [vault](/docs/automation/vault/) entries of a device as one JSON object:

```text
$ procy-metadata client-01
{
  "ssh-user": "admin"
}
```

### procy credentials

List the saved credentials of a device, without passwords or keys. `--json` prints them as JSON:

```shell
procy credentials client-01
```

## Troubleshooting

* **Authentication failed (HTTP 401):** check `PROCY_CREDENTIALS` (username and token). The commands stop at the
  first `401`, because repeated failures get you temporarily banned.
* **Rate limited (HTTP 429):** too many failed attempts; wait before trying again.
* **Unable to find exact match for client:** the name matches no device, or several. Check with `procy-clients`.
* **Client is not connected:** the device is offline.
* **A proxy, or TLS inspection:** set `HTTPS_PROXY`, and `PROCY_CA_FILE` for a proxy with its own certificate; see
  [proxies](/docs/remote-access/connecting-with-procy/#proxies).
* **No SSH username for the device:** add an SSH credential, or on Windows an RDP one, on the device's **Settings → Credentials & meta-data** tab.
