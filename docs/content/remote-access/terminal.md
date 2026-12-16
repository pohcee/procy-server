---
title: "Terminal in the browser"
weight: 5
slug: terminal
---
{{< toc >}}

Open a terminal on a device from any browser, also on a phone. You need no SSH client, extension or app, and no open
port: the connection uses the one the Procy client already holds open.

## Open a terminal

Open the device and click **Terminal**. The session opens in a new browser tab, or full screen in the same tab on a
phone. If the device has a saved credential you are signed in right away. Otherwise Procy asks for a username and
password, and offers **Save to this device** if you have the `vault` permission.

If the SSH server asks for more, such as a one-time code or a new password in place of an expired one, Procy shows its
question. A saved password is only given as the answer to a question for the password.

On Windows the button opens a [remote desktop](/docs/remote-access/remote-desktop/) if the server offers it, and the
terminal is in the menu next to it.

The menu has **Other connection…** for another port, another username, or another machine on the
device's network.

Windows devices have **Remote desktop** as their main button. Their terminal is in the menu next to it.

**You need:** the `tunnels` permission and access to the device (see
[permissions](/docs/hosted/permissions-model/)). **The device needs** a running SSH server. On Windows that is the
optional feature "OpenSSH Server". The Procy client must allow the connection: its `tunnel_allowed` setting applies to
terminals as it does to tunnels.

Very old SSH servers, such as those that only know `diffie-hellman-group1-sha1` or CBC ciphers, are refused because
their encryption can be broken. Update them, or reach them from another machine.

### Use your own SSH client instead

Choose **Open in my SSH app** in the same menu. Procy opens a tunnel for your IP address and starts your SSH client with
the saved username; see [open a device in your own app](/docs/remote-access/managing-tunnels/#open-a-device-in-your-own-app).
To make that what **Terminal** does, set **Open sessions in** under **Settings → Profile → Preferences**.

## Credentials

A device's sign-in details are on its **Meta-data** tab, in the **Credentials** card: a username with a password or a
private key, or only a username.

| You want to | You need |
| --- | --- |
| open a terminal with a saved credential | `tunnels`, access to the device, and to be in the credential's user group if it has one |
| see a saved password, or add, change or delete credentials | `vault`, and the credential's user group if it has one |

* **Using isn't seeing.** Someone with `tunnels` can sign in with a saved password without it being shown to them.
* **Each time a password is shown**, it is written to the audit log. Private keys can be replaced but never shown.
* **A saved password is only ever sent to its own address:** the device itself, or the host and port saved with the
  credential. The password for another address is always asked for.
* **The default credential is tried first**, then the others, three attempts at most. If you pick one yourself, only
  that one is tried.
* Credentials are deleted with the device, and when the device moves to another organization.

{{< hint type=tip >}}
Someone who controls the device can capture a password sent to it. A private key doesn't have this problem, so
prefer keys.
{{< /hint >}}

### Move `ssh-user` and `ssh-pass` entries

Earlier versions kept the SSH username in a [vault](/docs/automation/vault/) entry called `ssh-user`. It still works:
a device without an SSH credential uses it. If there is an `ssh-pass` entry too, it is used only for people with the
`vault` permission.

To turn them into a credential, choose **Move to credentials** on the device's Meta-data tab. For the whole
organization, use the API. Look at the result of a dry run first:

```shell
curl -s -u "$CREDS" -X POST "$PROCY/credentials/convert-legacy" \
  -H 'Content-Type: application/json' --data-raw '{"dry_run": true}' | jq
```

Then run it with `"dry_run": false`. Devices that have an SSH credential are skipped, so you can run it again. The old
entries stay until you delete them.

{{< hint type=important >}}
Moving a password lets more people use it: from those with the `vault` permission to everyone who can open tunnels to
the device. Set a user group on the credential to limit that.
{{< /hint >}}

## Files

In an open terminal, click **Files** to see the files of the device next to it. You can open folders, upload and
download files, create folders, and rename and delete. To upload, choose files or drop them on the panel. A path can
also be typed, such as `/var/log` or `~/backup`.

It uses the terminal's own SSH connection (SFTP), so you are the same user as in the terminal, with the same rights:
`sudo` in the terminal doesn't change what the file panel may do. The SSH server of the device must offer SFTP, as
OpenSSH usually does.

* **Files can be of any size.** Up to 4 transfers run at once, and the terminal stays usable meanwhile.
* **Keep the terminal open.** A transfer stops when its terminal ends, also for a download that your browser shows in
  its own list. A stopped transfer can't be continued, only started again.
* **An upload is complete or not there.** Until it is done, it's a hidden file that ends in `.part`, next to its final
  place. If the terminal ends or the device goes offline in the middle, that file stays; delete it yourself. The
  exception: where you may write a file but not its folder, the file itself is written to, and is incomplete if the
  upload stops.
* **Replacing a file is asked for first.** The new file keeps the old one's permissions. Renaming never replaces
  anything.
* **Only empty folders can be deleted.** For a whole folder, use `rm -r` in the terminal.

Transfers count toward the transfer limit of your plan, as the terminal's own data does.

## Settings

Font size, colors, cursor, scrollback, copying on selection and screen reader support are in the terminal's own settings
and, as the default for every terminal, under **Settings → Profile → Preferences**.

## When the connection drops

A session goes on for 5 minutes without your browser, for example when a phone locks or changes networks. The tab
reconnects by itself and continues where it was, and so does reloading it.

A session ends when:

* you click **Disconnect** or leave the shell;
* you sign out, lose the permission or the access to the device, or your organization is suspended (within a minute);
* nothing was sent either way for 30 minutes, or you typed nothing for 12 hours;
* the server restarts, or the device goes offline.

Each user can have 10 sessions open, terminals and remote desktops together. Use `screen` or `tmux` on the device for work that has to outlive a session.

## When the device's identity changed

Procy remembers the SSH host key of each device the first time it connects. If the key is different later, Procy stops
before it sends a password and shows both fingerprints. That is expected after the device was reinstalled. If it
wasn't, find out why first. Accepting the new key needs the `vault` permission.

## Audit log

The audit log records the start and end of each session, with the user, the device and the credential. What was typed
or shown is not recorded. Each file that was uploaded, downloaded, renamed or deleted in the file panel is listed with
its path and size, also if the transfer failed; its content is not recorded. The connection is also listed in the
[tunnel activity](/docs/remote-access/tunnel-activity/) with your IP address.

## Self-hosted settings

The terminal needs no setup. To change how long sessions may stay unused, set in the `[server]` section of
`rportd.conf`:

```toml
[server]
  ## end a session after this long without traffic in either direction
  remote_session_idle_timeout = "30m"
  ## end a session after this long without input
  remote_session_input_timeout = "12h"
```

Behind a reverse proxy, let websockets under `/api/v1/ws/` stay open for long, for example `proxy_read_timeout 24h;` in
nginx. A proxy that cuts them earlier only causes a short reconnect.

For the file panel, the proxy must pass files on as they come, without a size limit or its own copy. In nginx:

```nginx
location /api/v1/remote-sessions/ {
  proxy_pass http://127.0.0.1:3000;
  client_max_body_size 0;
  proxy_request_buffering off;
  proxy_buffering off;
}
```

Before upgrading a server that keeps its data in SQLite, copy `clients.db` from its data directory: an older version
doesn't start with the upgraded file.

On a standalone server the [vault](/docs/automation/vault/#self-hosted-initialize-unlock-and-lock) must be unlocked to
use or save passwords and keys. While it's locked, Procy asks for the password.

In a [cluster](/docs/self-hosting/postgres/), upgrade the device processes before the API processes. Until then the
terminal says that the server is being updated. With several API processes, the load balancer must send a browser to
the same one each time (cookie affinity), or a dropped session can't be continued and the file panel doesn't find its
terminal.
