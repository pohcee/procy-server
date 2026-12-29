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
phone. If one of [your SSH keys](#your-own-ssh-keys) or a saved credential works, you are signed in right away.
Otherwise Procy asks for a username and password, and offers **Save to this device** if you have the `vault` permission.

If the SSH server asks for more, such as a one-time code or a new password in place of an expired one, Procy shows its
question. A saved password is only given as the answer to a question for the password.

The menu next to the button has **Other connection…** for another port, another username, one of your SSH keys, or
another machine on the device's network.

Windows devices have [**Remote desktop**](/docs/remote-access/remote-desktop/) as their main button. Most of them have no
SSH server, so **Terminal** is in the menu next to it only when an SSH credential is saved for the device.

**You need:** the `tunnels` permission and access to the device (see
[permissions](/docs/hosted/permissions-model/)). **The device needs** a running SSH server. On Windows that is the
optional feature "OpenSSH Server". The Procy client must allow the connection: its `tunnel_allowed` setting applies to
terminals as it does to tunnels.

A device whose `rport.conf` has `accept_from_server = false` doesn't let the website in (see
[what the device accepts](/docs/devices/install-and-run-a-client/#what-the-device-accepts)). Its page then shows
**Terminal** and **Files** turned off, and the way in from your computer, to copy: `procy ssh NAME`, or `procy rdp NAME`
for a Windows device. A terminal refused anyway says "NAME doesn't accept connections made by the Procy server, so the
website can't open a terminal, desktop or files there. From your computer: …" and isn't tried again. See
[connecting with procy](/docs/remote-access/connecting-with-procy/).

Very old SSH servers, such as those that only know `diffie-hellman-group1-sha1` or CBC ciphers, are refused because
their encryption can be broken. Update them, or reach them from another machine.

### Use your own SSH client instead

Choose **Open in my SSH app** in the same menu. Procy opens a tunnel for your IP address and starts your SSH client with
the saved username; see [open a device in your own app](/docs/remote-access/managing-tunnels/#open-a-device-in-your-own-app).
To make that what **Terminal** does, set **Open sessions in** under **Settings → Profile → Preferences**.

## Credentials

A device's sign-in details are on its **Settings → Credentials & meta-data** tab, in the **Credentials** card: a username with a password or a
private key, or only a username.

| You want to | You need |
| --- | --- |
| open a terminal with a saved credential | `tunnels`, access to the device, and to be in the credential's user group if it has one |
| see a saved password, or add, change or delete credentials | `vault`, and the credential's user group if it has one |

* **Using isn't seeing.** Someone with `tunnels` can sign in with a saved password without it being shown to them.
* **Each time a password is shown**, it is written to the audit log. Private keys can be replaced but never shown.
* **A saved password is only ever sent to its own address:** the device itself, or the host and port saved with the
  credential. The password for another address is always asked for.
* **The default credential is tried first**, then the others, three attempts at most. Your own SSH keys go before them
  and don't count as attempts.
  If you pick a credential or a key yourself, only that one is tried.
* **A first command** that is saved with a credential (with the API: `first_command`) is typed into the shell only if
  the device asked for nothing but the credential's own password or private key. It doesn't run when you signed in with
  your own key, typed a password or a one-time code, or were asked anything else. Procy can't tell if the device checked
  the password and also waited for your approval on a phone without saying so: then the command does run.
* Credentials are deleted with the device, and when the device moves to another organization.

{{< hint type=tip >}}
Someone who controls the device can capture a password sent to it. A private key doesn't have this problem, so
prefer keys.
{{< /hint >}}

### Move `ssh-user` and `ssh-pass` entries

Earlier versions kept the SSH username in a [vault](/docs/automation/vault/) entry called `ssh-user`. It still works:
a device without an SSH credential uses it. If there is an `ssh-pass` entry too, it is used only for people with the
`vault` permission.

To turn them into a credential, choose **Move to credentials** on the device's **Settings → Credentials & meta-data** tab. For the whole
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

## Your own SSH keys

With a key of your own you sign in as yourself, and no password is shared. You keep it under **Settings → Profile → SSH
keys**, and it works in the terminal on every device that knows its public half.

1. Choose **Generate a key**, or **Import a key** that you have, in OpenSSH or PEM format. A PuTTY key (`.ppk`) has to
   be converted first: in PuTTYgen, choose **Conversions → Export OpenSSH key**. An RSA key needs at least 2048 bits.
2. Give it a name. A **username** is only needed if you sign in with the same one everywhere. Without it, Procy takes
   the one you last used on the device, then that of the device's default credential.
3. Put the public key on your devices. Open a terminal with a saved credential and choose **Add my key to this device**
   in its menu: that adds the key to `~/.ssh/authorized_keys` of the account you are signed in to. Or copy the public
   key and add it yourself, for example on Windows, or where `sshd_config` names another file.

A key of yours that has worked on the device lately is tried first, else your default key, then another one of yours,
then the device's credential. If your key wasn't accepted, the terminal says so and which sign-in worked. For the next
five minutes Procy may skip that key with that username on this device: a device may lock out who is refused too often.
For the same reason it skips your keys for a few seconds when several sign-ins to a device have just failed. Pick the
key in the sign-in form to try it anyway. That, like a password that you type, may then wait up to 15 seconds before it
is sent.

### Use with procy ssh

A key with **Use with procy ssh** turned on also signs in for `procy ssh` on your computer. The private key stays on
the server: when your SSH client signs in, Procy signs that one request for it. A generated key has it on; an imported
one, which you may use elsewhere too, has it off until you turn it on. Procy signs only a request to sign in to a device
that you can connect to at that moment, at most 20 a minute per key, and records each one in the audit log. For a key
with a passphrase, `procy ssh` asks for it.

### Who can use a key

Only you, when you are signed in to Procy. The private key is kept encrypted on the server and is never shown or sent to
anyone, not to you and not to devices either. API tokens can't use your keys.

* **Administrators** can see the name, the fingerprint and when a key was last used, and can remove it (**Settings →
  Users → SSH keys**). They can't use it.
* **If somebody else could sign in as you, your keys without a passphrase go.** Procy deletes them when:
  * an administrator resets your password, changes your two-factor settings, or unlinks your Google or Microsoft account;
  * an administrator lets you keep a password that you had to change;
  * your login name changes, also if you change it yourself;
  * you change your password or two-factor settings with an API token or basic authentication, not signed in;
  * you change a password that somebody else gave you, or that you chose before your server had this feature, in another
    session than the one that added the keys. The password form in your profile names the keys that this deletes, and
    says how many it deletes in your other organizations.
* **Look at the keys that are left** after you changed a password that somebody gave you. Whoever signed in with it may
  have added a key with a passphrase of theirs. Delete what you don't know, and never add it to a device.
* **You may need a passphrase.** Somebody else may know your password if an administrator gave it to you, or if you
  chose it before your server had this feature: Procy then refuses a key without a passphrase. Give the key one, which
  also keeps the keys that you have. Or change the password first and add the key before you sign out; that deletes
  your earlier keys without a passphrase, in all your organizations. After you sign in again, the same applies to the
  next key: Procy can't tell whether you chose the password yourself or got it from somebody.
* **Your first key without a passphrase ends your other sessions.** If Procy says that you signed in before your way to
  sign in was changed, sign out and in again. That is also the message if the server couldn't record how you signed in,
  which its log tells.
* **A passphrase** protects the key even then, and in a stolen copy of the server's data. Procy doesn't store it: the
  terminal asks for it, and can remember it until you close or reload the tab. It can't be recovered or changed. If you
  forget it, delete the key and add a new one.
* **Each organization has its own copy.** With **Also add to my other organizations** you add it to all of them at once.
  Your keys in an organization are deleted when you leave it.

Delete users in the web UI or with the API. On a standalone server, `rportd user delete`, or deleting a user directly in
the user database, doesn't reach their sessions and keys, which somebody who gets the same username later would find.

Deleting a key doesn't end terminals that are open, nor their file panels, and devices keep the public key until you
remove it from `authorized_keys` there.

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

## Recording

An organization can record its terminals in the browser: what the screen shows, including typed text that the shell
echoes, and the terminal's sizes. The terminal says so before it connects, and its bar shows **Recorded**. Commands,
scripts, the file panel, drives, remote desktops and connections through `procy connect`, `ssh` or a tunnel are not
recorded. See [recording terminal sessions](/docs/remote-access/session-recording/).

## Audit log

The audit log records the start and end of each session, with the user, the device and the credential or the fingerprint
of the SSH key. Adding, using and deleting an SSH key is recorded too. What was typed or shown is not recorded. Each
file that was uploaded, downloaded, renamed or deleted in the file panel is listed with its path and size, also if the
transfer failed; its content is not recorded. The connection is also listed in the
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

Before upgrading a server that keeps its data in SQLite, copy `clients.db` and `api_sessions.db` from its data
directory: an older version doesn't start with the upgraded files.

On a standalone server the [vault](/docs/automation/vault/#self-hosted-initialize-unlock-and-lock) must be unlocked to
use or save passwords and keys, also your own SSH keys. While it's locked, Procy asks for the password.

If you change a user's password or two-factor address with the `rportd user` command or in the user database, the user's
SSH keys without a passphrase are useless from then on, in every organization, and are deleted when they are next looked
at. Switching two-factor sign-in on or off in the configuration does the same to users who have an address or an
authenticator saved.

In a [cluster](/docs/self-hosting/postgres/), upgrade the device processes before the API processes. Until then the
terminal says that the server is being updated. Upgrade all API processes before people add SSH keys: an older one
doesn't delete them when it resets a password. With several API processes, the load balancer must send a browser to the
same one each time (cookie affinity), or a dropped session can't be continued and the file panel doesn't find its
terminal.
