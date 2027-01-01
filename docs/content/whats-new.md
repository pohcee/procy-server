---
title: "What's new"
weight: 5
slug: whats-new
---
{{< toc >}}

The biggest changes to Procy, newest first. Each links to the page with the details. Older clients and devices keep
working with every change listed here: where a feature needs a newer client, it says so.

## January 2027

### Direct connections: faster, and Procy shows where they work (beta)

[Direct connections](/docs/devices/direct-connections/) are several times faster over long distances and when packets get lost, and
about twice as fast in a fast local network. In the list of devices and on the map, an icon says which devices can connect directly.
Procy uses what it learned to lose less time where there is no direct way. A **speed test** compares both ways from your browser.

Tunnels from web pages can now go through Procy where there is no direct way, encrypted from end to end, if you and the application
both allow it. And such an application can set up its tunnels itself: you approve it once, and enter no keys.

It needs the Procy client 0.53.0 on the devices, `procy` 1.18.0 on your computer, and server 0.53.0 if you host it yourself.

## December 2026

### Direct connections: tunnels without a server in between (beta)

The data of a tunnel can now go straight between its two ends, encrypted from one to the other, and not through the Procy server.
Procy only introduces the two to each other. It works for tunnels between devices, for `procy ssh`, `scp`, `rsync`, `sshfs`, `rdp` and
`forward`, and for a new kind of tunnel: from the pages of your own web application to one program on a device.

You choose it for each tunnel, and for `procy` for the organization or in a command: through the server as always, directly when
possible, or only directly. Everything is set in Procy, and nothing on the devices. The map shows direct connections as a line straight
between the two ends, and each device can be checked and tested from your browser. Most networks need no change; for the others, one
UDP port can be forwarded to the device. Nothing changes until you choose it.

It needs the Procy client 0.52.0 on the devices, `procy` 1.17.0 on your computer, and server 0.52.0 if you host it yourself. See
[direct connections](/docs/devices/direct-connections/).

### Fewer menu items and device tabs

What you use together now shares one place. In the menu, **Run** holds Execute, Schedules and the Script library;
**Tunnels** holds the tunnels and their activity; **Audit** holds the audit log and Recordings; **Usage & billing** is one
item. A device's page has 7 tabs instead of 12: **Files** holds uploads, Drives and Cloud storage; **Run** holds Schedules;
**Settings** holds the device's credentials and meta-data; **Overview** shows what the Inventory tab did. The operator
console and the Settings page are grouped the same way. Old links and bookmarks keep working.

### Backups: copy the backups that devices make, and keep one per week (beta)

The new **Backups** section copies the newest backup that a device already makes into a folder, such as a nightly
backup, to your own Google Cloud Storage bucket on a schedule. Procy waits until the backup is finished, checks in the
bucket that every file arrived, keeps one backup per week for 4 weeks by default (or the latest few), and deletes only
backups it copied itself. Nothing is deleted while the newest backup is smaller than usual, until an administrator
accepts it. Administrators get an email when backups stop arriving. Backups go to an **add-only** storage location:
devices can add files there, but never change or delete one. A location can now also use **Procy's Google account**
instead of a key: you give that account access to your bucket and label the bucket with your organization's id.
Schedules can now run in a time zone of their own, with `CRON_TZ=`. Procy copies backups; it doesn't make them. It needs
the Procy client 0.50.0 on the devices, and server 0.50.0 if you host it yourself. See [backups](/docs/devices/backups/)
and [schedules](/docs/automation/schedules/#time-zones).

### Device profiles: copies and cloud drives for each device

A [device profile](/docs/devices/device-profiles/#cloud-storage) can now give each of its devices copies to cloud storage
and cloud drives: set up once, for all devices of a group and those that join it later. Each device that writes gets a
folder of its own in the storage location. It needs server 0.49.0 if you host it yourself, and the Procy client 0.44.0 on
the devices.

### Device profiles: a tunnel for each device

A [device profile](/docs/devices/device-profiles/#tunnels) can now give each of its devices a tunnel between devices: from
each device to one service elsewhere, or from one place to a service on or behind each device. Procy creates the tunnels,
gives each its address and port, follows changes, and does the same for devices that join a group later. It needs server
0.48.0 if you host it yourself, and the Procy client 0.46.0 on the devices (0.47.0 to listen on each device's own network
address).

### Device profiles: settings for many devices at once

How devices are monitored can now be set in Procy instead of in each device's `rport.conf`. A **device profile** holds
the settings and says which device groups and devices it is for; Procy sends it to them within seconds, without a restart,
and to devices that join a group later. The new **Settings** tab of a device shows each value and where it comes from, and
administrators can set something else for that device alone. Profiles can also measure the network card with the default
route, whatever its name is on each device. It needs the Procy client 0.47.0 on the devices, and server 0.47.0 if you host
it yourself; devices with older clients keep using their file. `settings_from_server = false` under `[client]` refuses
settings from the server. See [device profiles](/docs/devices/device-profiles/).

### Tunnels between devices are set up in Procy alone

Creating or changing a tunnel between devices no longer needs lines in `rport.conf` or a restart on either device: you
enter it once, and Procy sets it up on both devices within seconds. It needs the Procy client 0.46.0 on the devices, and
server 0.46.0 if you host it yourself. Devices with older clients keep working with their lines, and still need them
for new tunnels. A device that takes no commands or connections from Procy takes no tunnels between devices from it
either, and `from_server = false` under `[doors]` fixes a device's tunnels in its own file. See [tunnels between
devices](/docs/remote-access/tunnels-between-devices/).

### Shared storage for the whole organization (beta)

One storage place for all sites and people of an organization. Devices copy folders into it, each into its own folder,
and people open it as a drive on their own Windows or Linux computer with `procy mount shared`, instead of mapping a
drive on each device. Administrators give user groups read only or read and write access to folders, see who has it
open and can disconnect them, and restore deleted or overwritten files. It lives in your own Google Cloud Storage
bucket, or in **Procy storage**, a folder in a bucket that Procy runs, with a size limit, for organizations without a
Google Cloud account; Procy's operators turn that on, and administrators can ask for it. As with cloud storage, files go
directly between devices or people's computers and Google, never through Procy. It needs server 0.45.0 if you host it
yourself, and `procy` 1.16.0. See [shared storage](/docs/remote-access/shared-storage/).

### Features that the operators turn on

Features that cost the operators per organization, Procy storage and recordings of remote desktops, are now turned on
by them for each organization. Organizations that record remote desktops already keep doing so. Where such a feature
is off, administrators see **Turned on by Procy's operators** and can ask for it. Operators answer in the console or
with `procy operator`. Self-hosted servers without operators have every feature on. See [operator-enabled
features](/docs/self-hosting/multi-tenancy/#operator-enabled-features).

### Copy folders to Google Cloud Storage, and use a bucket as a drive (beta)

Devices can now copy a folder, or a shared drive on their network, to a bucket in your own Google Cloud Storage: one
way, or both ways with deletions, on a schedule, within a daily window if you like. A large first copy is fine:
unchanged files are never sent again, interrupted uploads continue where they stopped, and a run that would delete many
files, or everything because a folder is suddenly empty, stops and asks first. Copies only ever delete files they copied
themselves, and two copies or drives that write may not share a folder of a bucket. A device can also have a **cloud
drive**, a drive letter or folder whose contents are a bucket, with a local cache like gcsfuse, so programs on it save
into the cloud without being changed. File contents go directly between your device and your Google Cloud Storage
bucket; Procy servers never receive them. Set them up under **Settings → Cloud storage** and on the device's **Cloud
storage** tab. The Tunnels page now shows mapped drives, cloud drives and copies on the map, and in a **Drives** list.
It needs the device's Procy client 0.44.0 (and server 0.44.0 if you host it yourself); `procy` 1.15.0 adds `procy
storage`. Older clients keep working and don't get it. See [cloud storage](/docs/remote-access/cloud-storage/) and [the
device side](/docs/devices/cloud-storage/).

### Connections that survive a restart

`procy ssh`, `scp`, `rsync`, `rdp`, `forward` and `connect` now go on after a short break: the server restarts for an
update, the device reconnects, or your computer changes networks. The shell stays the same one and a copy goes on where
it was. The device keeps the connection open for 90 seconds, which its settings can change or turn off. Each time,
your access is checked again as for a new connection. It needs `procy` 1.13.0 and the device's Procy client 0.42.0, or
newer; with older ones, connections work as before. Drives, terminals and desktops on the website, and tunnels between
devices don't go on yet. See [connections that go on after a
break](/docs/remote-access/connecting-with-procy/#connections-that-go-on-after-a-break).

### procy tries again by itself

When the server or the device is away for a moment, `procy` 1.13.0 waits up to a minute instead of failing, and
`procy forward` keeps listening. A lost shell is opened again as a new one, and a copy starts again. A command is never
run a second time. This works with any server and device. See [when the server or the device is
away](/docs/remote-access/connecting-with-procy/#when-the-server-or-the-device-is-away-for-a-moment).

### Tunnels come back on a cluster

On a cluster, a tunnel opened on the website or through the API now comes back when its device reconnects after a
device process restarted, for example during an update, or when the device moves to another node. Before, it had to be
opened again. It keeps its port where it can, and is checked again as if it were opened now: one that was closed,
expired or that the organization's public ports no longer allow stays closed. See [when the device
reconnects](/docs/remote-access/managing-tunnels/#when-the-device-reconnects).

### Procy in your language

The website, sign-in, the portal and the viewers' controls now also come in German, French, Spanish, Brazilian
Portuguese, Japanese and Italian. Procy starts in your browser's language; choose another on the sign-in page
or under **Profile**, and it follows you to your other browsers. These docs come in the
same languages, except the API reference. The command line and the programs on your devices stay in English.

Procy's emails follow too: signup, sign-in and two-factor codes, invitations, access requests, billing and deletion
notices. Each member gets the language of their profile; administrators set the organization's language for everyone
else, and a signup in another language starts with it. See [languages of the
emails](/docs/self-hosting/multi-tenancy/#languages-of-the-emails).

### See who can reach a device, and give access in two clicks

Each device's Overview tab has an **Access** card: who can reach the device and why (administrators, user groups
through a device group, or the device's own list), with **Give access** to add a user group to the device's own list.
The **Device groups** card says why the device is in each group, and lets administrators add it to or remove it from
groups of chosen devices. People who aren't administrators see how they reach it. See
[Who can reach a device](/docs/devices/who-can-reach-a-device/).

### Device groups and user groups, edited where you'd look for them

Client groups are now called **Device groups** on the website (the API keeps "client groups"). A group's editor
chooses devices one by one, by tag, or by rules, including the new label rule, and previews the devices that match
before you save. The user group page shows and changes its members, its permissions and the device groups it may reach.
Deleting a user group removes it from every device group and device. **Client access** is now **Device credentials**.
See [Device groups](/docs/devices/client-groups/).

### Tags and labels are kept by Procy

You can change a device's tags and labels while it is offline. A device's attributes file now only gives its tags and
labels when it first connects; after that, Procy keeps them, and changing the file on the device no longer changes
them. Your devices need no update. See [Tags and labels](/docs/devices/attributes/).

### procy ssh signs in with your SSH keys in Procy

`procy ssh`, `procy scp` and `procy rsync` can sign in with an SSH key you keep in Procy, so a computer needs no copy of
the private key. Turn on **Use with procy ssh** for the key: generated keys have it on, imported keys have it off. The
key stays on the server, which signs only a sign-in to a device you can connect to at that moment, and records each
signature in the audit log. It needs `procy` 1.12.0 or newer, signed in with `procy login`; API tokens can't use your
keys. Your devices need no update. See [Use with procy ssh](/docs/remote-access/terminal/#use-with-procy-ssh).

### Recordings of remote desktops

An organization can record the remote desktops opened on the website and replay them there, as it can terminals: off,
when possible, or required. A recording holds pictures of the screen, about once a second, and the pointer; keys as
typed, the clipboard and sound aren't recorded. The person sees that the desktop is recorded. Recordings are encrypted
with the organization's own key and deleted after the time you set. It is off until an administrator turns it on, and
your devices need no update. Connections with `procy rdp`, tunnels and VNC aren't recorded. See
[Recording remote desktops](/docs/remote-access/session-recording/#remote-desktops).

### Approvals for a recorded remote desktop

An approval can now be for a recorded remote desktop on the website, or for both a recorded terminal and a recorded
desktop. The desktop is always recorded, also where the organization doesn't record desktops, and ends when the
recording stops or the approval ends. Its clipboard is off both ways, since it isn't recorded. Nothing else opens with
it: no tunnel, VNC or `procy rdp`. A client group can allow
recorded terminals, recorded desktops or both. See [Recorded remote
desktop only](/docs/remote-access/access-requests/#recorded-remote-desktop-only).

### Operators are told of new operators

When a platform operator is added, invited, renamed or removed, on the website, through the API or on the server's
command line, every other operator gets an email: who did it, whom, when and how to undo it. The operator removed is
told too, and a renamed one at both addresses. It can't be turned off. A signup never takes over the last operator's
account. See [the operators are told of new
operators](/docs/self-hosting/multi-tenancy/#the-operators-are-told-of-new-operators).

The operator overview's **Out** and the traffic of each server now count terminals, desktops and drives on the
website once instead of twice. Figures from before the upgrade stay as they were.

### Operators see what each organization costs

The operator overview estimates each organization's monthly cost from its traffic and storage, recordings included,
with the prices you set, and exports it as a CSV file. See [Cost estimates for
operators](/docs/self-hosting/payment-provider/#cost-estimates-for-operators).

### Google and Microsoft, side by side

Everything you can do with a Google account you can do with a Microsoft work or school account: sign up, sign in, accept
an invitation, and run a server as a platform operator. Your profile lists your **Ways to sign in**, where you can add a
second account that opens the same Procy user. Personal Microsoft accounts aren't accepted. Operators now add and remove
other operators on the website. See [Sign in with Google or Microsoft](/docs/self-hosting/oidc/).

### AI agents, within limits you set

An AI agent, such as Claude or an assistant in your editor, can do a few chosen things on your devices and nothing else.
An administrator publishes scripts and web requests to it, on devices picked one by one. Risky calls wait for a person's
approval, every call is in the audit log, and one switch stops all agents. It is off until an administrator turns it on.
See [AI agents](/docs/automation/agent-access/).

### Tunnels between devices can fail over

A tunnel can have several entry and exit devices. When one fails, new connections go through another; connections that
were open through it end, and the application has to connect again. It needs client 0.36.0 or later on the tunnel's
devices. See [Failover](/docs/remote-access/tunnels-between-devices/#failover-several-entry-or-exit-devices).

### Approvals for a recorded terminal only

For a client group that needs approval, administrators can allow nothing but a recorded terminal in the browser: no
recording, no session. See [Recorded terminal only](/docs/remote-access/access-requests/#recorded-terminal-only).

### Access requests: time-limited, approved access

Administrators can require approval for the devices of a client group. People who aren't administrators then ask for
access with a reason, someone from the approver group allows it for a set time, and access ends by itself when that time
is over. This covers the website and the `procy` commands. Public ports are closed on those devices, and every request and
decision is in the audit log. Tunnels between devices that administrators set up keep working.

Groups without the setting work as before. See [Access requests](/docs/remote-access/access-requests/).

### Recordings of browser terminals

An organization can record the terminals its people open on the website and replay them later. It is off until an
administrator turns it on: **Record when possible**, or **Required** (no recording, no terminal). The person sees that the
session is recorded.

Recordings show what was on the screen. Connections through `procy` and tunnels are encrypted to the device and can't be
recorded. See [Recording terminals and remote desktops](/docs/remote-access/session-recording/).

### You are told when an operator gets access

When a platform operator (on procy.sh, the people who run it) joins your organization, adds or removes an administrator,
moves a device in or out, or downloads its export, your administrators get an email. Operators can't turn that off. See
[Organizations](/docs/hosted/organizations/).

### Several sign-in providers on one server

A self-hosted server can offer more than one sign-in provider, for example Google, Microsoft and your own, and one
organization can have members of each. See [Sign in with OpenID Connect](/docs/self-hosting/oidc/).

### Connections through your sign-in, by default

Reaching a device no longer needs a port on the internet. `procy ssh`, `scp`, `rsync`, `sshfs`, `rdp`,
[`procy forward`](/docs/remote-access/connecting-with-procy/#forward-a-port) and `procy connect` go through your sign-in
to Procy, over outgoing port 443 only, also through a proxy. Procy checks who you are, your organization and your
access to the device for every connection.

- With a device that has client 0.31.0 or newer, the connection is encrypted from `procy` on your computer to the
  device: Procy servers relay this traffic encrypted and don't see its contents. This doesn't apply to the website's
  terminal and remote desktop, drives, or port tunnels. `--end-to-end` refuses any other kind of connection.
- [Tunnel activity](/docs/remote-access/tunnel-activity/#person-and-encryption) shows who connected and whether the
  connection was encrypted to the device.

See [Connecting with procy](/docs/remote-access/connecting-with-procy/).

### Public ports: your choice per organization

A port tunnel is a public port: anyone can try to connect to it, and only its IP list keeps them out. Administrators
now choose under **Settings → Organization → Public ports** whether their organization has them at all: **Off**,
**With an IP list**, or **Open to everyone**.

- On procy.sh, **new organizations start with Off**: people connect through their sign-in. Organizations that existed
  before keep their setting until an administrator changes it.
- With ports off, the website shows the `procy` command that works instead of the tunnel form.

See [Public ports](/docs/hosted/organizations/#public-ports).

### Devices decide what they accept

A device's own config can refuse connections that the server makes for it, or connections from people. Procy respects
that and says why, and the `procy` commands stop without trying another way in. `procy status --switches` shows what a
computer allows: connect out, accept connections, be managed. See
[What the device accepts](/docs/devices/install-and-run-a-client/#what-the-device-accepts).

### Tunnels between devices

The Tunnels page now has two kinds of tunnel: **To a device**, as before, and **Between devices**. A tunnel between
devices lets programs on one site reach a service at another, for example terminals in a warehouse reaching their ERP server, through
the Procy clients on both sides. Procy servers relay this traffic encrypted and don't see its contents. Nothing opens
on the internet, and both devices' configs must agree.

Tunnels between devices are on by default with client 0.34.0 or newer, as soon as a device's config has a tunnel's
lines. See [Tunnels between devices](/docs/remote-access/tunnels-between-devices/) and the
[worked example](/docs/remote-access/tcp-tunnel/).

### One `procy` program

All `procy` commands are now one program, on Linux, macOS, FreeBSD and Windows, with the same names, options and exit
codes as before.

- It no longer needs `jq` or `curl`, and the installer only installs other packages when you ask it to.
- It works through proxies, also SOCKS5 and proxies that inspect HTTPS.
- On Windows, `procy.exe` has every command except `rsync` and `sshfs`. Remote desktop, forwarding and drives need
  no SSH, on your computer or on the device.
- `procy service` manages the Procy client of the computer it runs on: status, start and stop, logs, update and
  removal.

See [procy-cli](/docs/api-and-cli/cli/) and [procy on a device](/docs/devices/procy-on-a-device/).

### Drives (beta)

`procy mount` maps a folder of a device, or a Windows share that a device can reach, as a drive on your own computer,
on Linux and Windows. Nothing has to be shared to the internet. See [Drives](/docs/remote-access/drives/).

### More reliable

- A connected device is no longer shown offline after its connection resumed (server 0.33.1).
- The link between the server and devices is faster (server 0.30.4).
- Device credentials are no longer shown in the API or in logs (server 0.30.4).
