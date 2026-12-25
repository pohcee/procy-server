---
title: "Add a device"
weight: 10
slug: install-and-run-a-client
aliases:
- /get-started/install-and-run-a-client/
- /get-started/install-and-run-rport-client/
- /docs/no05-client-on-other-os.html
---
{{< toc >}}

A device joins Procy when the Procy client (`rport`) runs on it and connects to your server. This page shows how to
install the client: with the one-line installer from the web interface on Linux and Windows, or by hand on macOS
and other systems. It applies to hosted Procy and to self-hosted servers.

## With the installer (Linux and Windows)

The web interface creates the device's credentials and gives you a one-line command that installs and configures the
client. This is called [pairing](/docs/devices/client-pairing/). On hosted Procy it works out of the box. On a
self-hosted server, [enable pairing](/docs/devices/client-pairing/#enable-pairing-self-hosted) first.

1. Open **Devices** and choose **Add device**.
2. Enter an **ID** for the device, or keep the generated one, and a **Password** of at least 12 characters (letters,
   digits and `_ + - . :`), and confirm.
3. In the **Install client** dialog, pick the connect URL the device should use. On hosted Procy, keep
   `https://connect.procy.sh`.
4. Choose the [installer options](#installer-options).
5. Copy the command for the device's system and run it on the device.

On Linux, as root or with `sudo`:

```shell
curl -fsSL https://procy.sh/pairing/<code> -o rport-installer.sh && sudo sh rport-installer.sh -x -r
```

On Windows, in PowerShell as Administrator:

```powershell
[Net.ServicePointManager]::SecurityProtocol = [Net.SecurityProtocolType]::Tls12
$url="https://procy.sh/pairing/<code>"
try {
  Invoke-WebRequest -UseBasicParsing -Uri $url -OutFile "rport-installer.ps1"
} catch {
  Write-Warning "Download failed: $_"
  Remove-Item rport-installer.ps1 -ErrorAction SilentlyContinue
}
powershell -ExecutionPolicy Bypass -File .\rport-installer.ps1 -x -r
```

The installer checks that the device can reach the server, downloads and checks the client, writes its configuration,
installs it as a service and starts it. Connection problems and temporary server errors are tried again for a short
while; if the server stays out of reach, the installer stops and says so. A
few seconds later the device shows up on the **Devices** page.

The command contains a code that works once and expires after an hour. If the download of the installer fails (for
example with "error: 404" for a used or expired code), nothing is run. For a new code, open **Settings → Client
access**, find the device's ID and choose **Install client** in its actions menu.

On hosted Procy, and any server on Postgres, the password is stored only as a hash, so it can't be shown again once
the **Add device** dialog is closed. **Install client** then offers **Generate a new password**: it replaces the
credential's password with a new one, shows it once and creates the install command with it. A device already
using the old password stays connected until its next login (a reconnect or a restart), then stops connecting until
you reinstall the client with the new command or put the new password in its `auth` setting. The
[API](/docs/self-hosting/client-authentication/#manage-credentials-through-the-api) does the same with
`POST /clients-auth/{id}/password`.

{{< hint type=note >}}
Each set of credentials is meant for one device. To add another device, choose **Add device** again.
{{< /hint >}}

### Installer options

| Option | Flag | What it does |
| --- | --- | --- |
| Enable remote script and command | `-x` | Lets Procy run any [command or script](/docs/automation/command-execution/) on the device. Without it, remote commands are off. |
| Give remote scripts and command sudo rights | `-s` | Linux only. Lets the client's user run anything with `sudo` (`/etc/sudoers.d/rport-all-cmd`). |
| Enable file transfer | `-r` | Lets you [send files](/docs/automation/file-reception/) to the device. |
| Enable file transfer sudo rights | `-b` | Linux only. Lets received files be written anywhere. Needs `-r`. |
| Install Tacoscript along with the RPort client | `-i` | Also installs Tacoscript, a script interpreter. |

{{< hint type=note >}}
On Linux, the installer currently ignores `-r` and `-b`: file reception is on, without sudo rights, after any install.
The [update script](/docs/devices/client-pairing/#updating-clients) applies both flags. On Windows, file reception
is on only with `-r`.
{{< /hint >}}

The Linux installer also takes `-g <tag>` (add a tag), `-a <user>` (run the client as another user than `rport`),
`-l` (SELinux), `-d` (a random ID instead of `/etc/machine-id`) and `-u` (uninstall). Run `sh rport-installer.sh -h`
for the full list.

### What the installer sets up

| | Linux | Windows |
| --- | --- | --- |
| Program | `/usr/local/bin/rport` | `C:\Program Files\rport\rport.exe` |
| Configuration | `/etc/rport/rport.conf` | `C:\Program Files\rport\rport.conf` |
| Log | `/var/log/rport/rport.log` | `C:\Program Files\rport\rport.log` |
| Service | `rport` (systemd or OpenRC) | `rport` |
| Runs as | the `rport` user | Local System |
| [`procy`](/docs/devices/procy-on-a-device/) | `/usr/local/bin/procy` | `C:\Program Files\rport\procy.exe`, in the system `PATH` |
| Its settings | `/etc/rport/procy.json` | `C:\Program Files\rport\procy.json` |

Installers of client releases that include `procy` also put it next to the client, so you can check, restart and
update the client on the device with `procy service` (see [procy on a device](/docs/devices/procy-on-a-device/)).
`procy.json` holds the pairing address that `procy service update` uses, and no credential. If `/usr/local/bin/procy`
is already another program, the installer leaves it alone and says so. Installing `procy` this way doesn't sign
anybody in.

It also writes an [attributes file](/docs/devices/attributes/) with the device's city and country as labels, and on
Debian, Ubuntu and SUSE the sudo rules the client needs to read the [update status](/docs/devices/supervising-update-status/).

To keep clients up to date, see [Updating clients](/docs/devices/client-pairing/#updating-clients).

## By hand (macOS and other systems)

The installer covers Linux and Windows. On macOS, FreeBSD or a system without the installer, install the client by
hand. You need:

- the **connect URL**: `https://connect.procy.sh` on hosted Procy, or your server's `[server] url`;
- the server's **fingerprint**, shown under **Settings → Server info**;
- a **client ID and password**: create them under **Settings → Device credentials** with **Add credential**.

Client packages for every system are on the [releases page](https://github.com/pohcee/procy-server/releases/latest).

### macOS

Download the client and create its directories:

```shell
VERSION=$(curl -fsSL https://api.github.com/repos/pohcee/procy-server/releases/latest \
  | sed -n 's/.*"tag_name": *"\([^"]*\)".*/\1/p')
curl -L -o rport-mac.tar.gz \
  "https://github.com/pohcee/procy-server/releases/download/${VERSION}/rport_${VERSION}_darwin_$(uname -m).tar.gz"
test -e /usr/local/bin/ || sudo mkdir /usr/local/bin
sudo tar xzf rport-mac.tar.gz -C /usr/local/bin/ rport
rport --version
tar tzf rport-mac.tar.gz | grep -qx procy && sudo tar xzf rport-mac.tar.gz -C /usr/local/bin/ procy
sudo mkdir -p /etc/rport /private/var/log/rport /private/var/lib/rport
sudo tar xzf rport-mac.tar.gz -C /etc/rport rport.example.conf
sudo mv /etc/rport/rport.example.conf /etc/rport/rport.conf
```

Set the server, credentials and fingerprint in the configuration:

```shell
CONNECT_URL="https://connect.procy.sh"
FINGERPRINT="<FINGERPRINT>"
CLIENT_ID="<CLIENT_ID>"
PASSWORD="<CLIENT_PASSWORD>"
CONFIG_FILE=/etc/rport/rport.conf
sudo sed -i '' "s|#*server = .*|server = \"${CONNECT_URL}\"|g" "$CONFIG_FILE"
sudo sed -i '' "s/#*auth = .*/auth = \"${CLIENT_ID}:${PASSWORD}\"/g" "$CONFIG_FILE"
sudo sed -i '' "s/#*fingerprint = .*/fingerprint = \"${FINGERPRINT}\"/g" "$CONFIG_FILE"
sudo sed -i '' "s/#*log_file = .*C.*Program Files.*/""/g" "$CONFIG_FILE"
sudo sed -i '' "s/#*log_file = /log_file = /g" "$CONFIG_FILE"
```

Test it in the foreground first:

```shell
sudo rport -c /etc/rport/rport.conf
```

It prints nothing when it works, and the device shows up in the web interface. Stop it with Ctrl+C.

The client should run as its own user, not as root and not as the built-in `daemon` user. Create a system user
`rport`:

```shell
cat <<"EOF" | sudo bash
set -e
username="rport"
if id ${username} >/dev/null 2>&1; then echo "User ${username} exists"; exit 0; fi
for (( uid = 500;; --uid )); do
  if ! id -u $uid &>/dev/null && ! dscl /Local/Default -ls Groups gid | grep -q [^0-9]$uid\$; then
    dscl /Local/Default -create Groups/_$username
    dscl /Local/Default -create Groups/_$username Password \*
    dscl /Local/Default -create Groups/_$username PrimaryGroupID $uid
    dscl /Local/Default -create Groups/_$username RealName "Procy client"
    dscl /Local/Default -create Groups/_$username RecordName _$username $username
    dscl /Local/Default -create Users/_$username
    dscl /Local/Default -create Users/_$username NFSHomeDirectory /private/var/lib/rport
    dscl /Local/Default -create Users/_$username Password \*
    dscl /Local/Default -create Users/_$username PrimaryGroupID $uid
    dscl /Local/Default -create Users/_$username RealName "Procy client"
    dscl /Local/Default -create Users/_$username RecordName _$username $username
    dscl /Local/Default -create Users/_$username UniqueID $uid
    dscl /Local/Default -create Users/_$username UserShell /bin/sh
    dscl /Local/Default -delete /Users/_$username AuthenticationAuthority
    dscl /Local/Default -delete /Users/_$username PasswordPolicyOptions
    break
  fi
done
chown rport /private/var/log/rport /private/var/lib/rport
EOF
```

Install and start the service with `procy`, which checks that `rport.conf` has a server and credentials first:

```shell
procy service install --config /etc/rport/rport.conf
procy service status
```

Releases before `procy` came along have no `procy` in the archive. Then install and start the service with `rport`
itself:

```shell
sudo rport --service install --service-user rport -c /etc/rport/rport.conf
sudo rport --service start
sudo launchctl list | grep "rport$"
```

The first column shows the process ID when the client runs, for example `9942 0 rport`. A `-` instead means the
service is installed but the client can't start. The usual cause is that the `rport` user can't write to the log
directory. To see the error, set `StandardOutPath` and `StandardErrorPath` in `/Library/LaunchDaemons/rport.plist` to
files under `/tmp`, then reload:

```shell
sudo launchctl unload /Library/LaunchDaemons/rport.plist
sudo launchctl load /Library/LaunchDaemons/rport.plist
sudo launchctl start rport
```

The service starts at boot. `procy service restart` and `procy service logs` restart the client and show its
log. macOS has no update script yet: to update the client, replace `rport` (and `procy`) with the files of a newer
archive and restart the service.

### Other systems

On other systems, download the archive for your system and architecture from the
[releases page](https://github.com/pohcee/procy-server/releases/latest), copy `rport` to a directory on the path, and
start from the included `rport.example.conf`: set `server`, `auth` and `fingerprint` in the `[client]` section.
If the archive has `procy` (on FreeBSD, for example), copy it next to `rport`, create a system user `rport`, and run
`procy service install --config <config file>`: it registers the service, running as the user `rport`, and
starts it. Without `procy`, `rport --service install -c <config file>` registers it as a service where the system
supports that.

## What the device accepts

By default a device accepts every connection Procy can make to it. The `[connections]` section of its `rport.conf`
can refuse two kinds:

```toml
[connections]
  ## Connections that the Procy server makes itself: terminal, desktop, files and web pages on the website, drives
  ## (procy mount), public ports, and older versions of procy. These can be read on the server.
  #accept_from_server = true
  ## People who use procy on their own computer. Their connections are encrypted to this device.
  #accept_people = true
```

Restart the client after a change.

**`accept_from_server = false`** refuses what the Procy server does itself: the website's terminal, remote
desktop and files, [drives](/docs/remote-access/drives/), [port tunnels](/docs/remote-access/managing-tunnels/)
including the device's own `remotes`, and `procy` connections that wouldn't be encrypted to the device. People still
connect with `procy ssh`, `procy rdp` and `procy forward`, encrypted from their computer to the device.

**`accept_people = false`** refuses [`procy`](/docs/remote-access/connecting-with-procy/) on people's computers:
`forward`, `connect`, `ssh`, `scp`, `rsync`, `sshfs` and `rdp`, also in scripts with an API token. The website, drives
and tunnels still work, unless `accept_from_server` is `false` too.

- **Commands, scripts and file reception aren't affected.** They are how the device is managed, not connections to
  it, and have their own settings.
- **`tunnel_allowed` applies to both**, as before: what is accepted may still reach only the targets it lists.
- **The device's own `remotes` need `accept_from_server`.** With `accept_from_server = false` the client ignores them,
  logs `remotes are ignored: [connections] accept_from_server = false`, and connects without them.
- **The device enforces it.** It rejects a connection it doesn't accept, whatever the server does. The server
  also knows the settings and refuses early, with a message that says what works instead.

The device's page shows what it accepts: "Accepts connections from: the Procy server" and "people with procy", each with
yes or no. Older clients don't have these settings and accept both; their page shows nothing.

When a device doesn't accept the server, the website says "NAME doesn't accept connections made by the Procy server,
so the website can't open a terminal, desktop or files there. From your computer: …" with the way in: `procy ssh NAME`,
or `procy rdp NAME` for a Windows device. Nothing on Windows needs SSH.

**To keep out a Procy server under someone else's control**, set both to `false`. A server could otherwise vouch for a
person's key of its own choosing. A list of people's keys that the device accepts whatever the server says
(`people_keys`) is not yet available. With both `false`, only commands, scripts and file reception remain.

### Connections that survive a break

A person's `procy` connection (`ssh`, `scp`, `rsync`, `rdp`, `forward`) continues after a short break of its path: a
restart or update of the Procy server, or a network change on either side. The application sees a pause, then
continues; nothing is lost or repeated. Meanwhile the device keeps its connection to the service (sshd, RDP, …) open.
Three settings in `[connections]` control this:

```toml
[connections]
  #resume = true
  #resume_hold = '90s'
  #resume_memory = '64MiB'
```

- **`resume`** turns it off with `false`. Connections then end at a break, as before.
- **`resume_hold`** is how long the device keeps a connection whose path broke, from `10s` to `10m`. After that it
  closes the connection to the service.
- **`resume_memory`** is the most memory for the data of all these connections, from `1MiB` to `4GiB`. Beyond it, new
  connections still work but end at the next break. A small device can set `'8MiB'`.

A value that can't be used doesn't stop the client: it logs the mistake and uses the default. Restart the client after
a change.

While such a connection is open, the device checks its connection to the server every 5 seconds, and takes it as lost
after 20 seconds in which nothing arrived. While it keeps a connection whose path broke, it connects again within 5
seconds. A connection it keeps is closed within about 15 seconds when the person lost access to the device. When the
person signed out during the break, nobody can continue it, and it is closed at the end of its hold time.

What it can't do: a restart of the client, or of the person's `procy`, ends the connections, as before. It needs a
client, a server and a `procy` that all have it; with an older one, connections work as before.

## Check the connection

If the device doesn't show up:

- Look at the client's log (see the table above).
- Check that the device can reach the server. For hosted Procy, see
  [Network requirements](/docs/hosted/network-requirements/#checking-from-a-device).
- Check that the credentials still exist under **Settings → Device credentials**, and that no other device uses them.

## Remove a device

1. On the device, uninstall the client: run `procy service uninstall` (on Windows, it asks for administrator
   rights), or on Linux the installer with `-u`; on other systems without `procy`, run
   `rport --service uninstall` and delete the files. A person's `procy` sign-in on the device stays.
2. In the web interface, delete the device and its credentials under **Settings → Device credentials**. A device whose
   credentials still exist can connect again.
