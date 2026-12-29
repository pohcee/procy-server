---
title: "Remote desktop in the browser"
weight: 6
slug: remote-desktop
---
{{< toc >}}

Use the desktop of a Windows device, or of a Linux device with `xrdp`, from any browser, also on a phone. You need no
app, extension or tunnel, and the device needs no open port.

Hosted Procy shows this where it is available. A self-hosted server needs `guacd` once, see
[remote desktops on your own server](/docs/self-hosting/remote-desktop/).

## Open a remote desktop

Open the device and click **Remote desktop**. **Other connection…** in the menu next to it is for another port, another
username, or another machine on the device's network.

On Linux and macOS the button opens a terminal. There the menu has **Remote desktop** if the device has an RDP credential,
and **Other connection…** always has it as a type.

If the device has a saved [credential](/docs/remote-access/terminal/#credentials) of the type RDP you are signed in
right away. Otherwise Procy asks for a username and password, and offers **Save to this device** if you have the
`vault` permission. Write a domain account as `DOMAIN\name` or `name@domain`. [SSH keys](/docs/remote-access/terminal/#your-own-ssh-keys)
are for terminals only: they can't sign in to a remote desktop.

**You need:** the `tunnels` permission and access to the device (see
[permissions](/docs/hosted/permissions-model/)).

**The device needs:**

* **Windows:** Remote Desktop turned on (**Settings → System → Remote Desktop**). Windows Home doesn't have it. The
  account must be allowed to sign in remotely and have a password.
* **Linux:** `xrdp`.
* The Procy client must allow the connection: its `tunnel_allowed` setting applies as it does to tunnels.

A device whose `rport.conf` has `accept_from_server = false` doesn't let the website in (see
[what the device accepts](/docs/devices/install-and-run-a-client/#what-the-device-accepts)). Its page then shows
**Remote desktop** turned off, with the command to use from your computer instead: `procy rdp NAME`. It opens your own
remote desktop app, and needs no SSH, on your computer or on the device. A desktop refused anyway says "NAME doesn't
accept connections made by the Procy server, so the website can't open a terminal, desktop or files there. From your
computer: procy rdp NAME." See [connecting with procy](/docs/remote-access/connecting-with-procy/).

Windows has one desktop for each user: if you sign in as somebody who is signed in elsewhere, also at the machine itself,
you take over that desktop.

## Keyboard, mouse and clipboard

* **Size.** The desktop follows the size of your window. A fixed size is in the settings; **Actual size** in the menu
  shows it without scaling.
* **Keys.** Keys go to the desktop. Those that your browser or system keeps for itself, such as Ctrl+Alt+Del, Alt+Tab and
  the Windows key, are in the menu of the keyboard button. On a Mac, Command with C, V, X, A or Z works like Ctrl.
* **Keyboard layout.** The layout in the settings must be the one of the remote desktop. The first choice is made from your
  browser's language. A layout in the credential comes first.
* **Leave the desktop** with the keyboard alone: press Ctrl, Alt and Shift together and let go. The focus moves to the
  bar at the top.
* **Clipboard.** Paste with Ctrl+V: the text on your clipboard goes to the desktop only then. When text is copied on the
  desktop, Procy asks before it replaces your clipboard. **Always** stops asking until the tab is closed. Text only, up
  to 256 KB; files and pictures aren't copied.
* **Sound** is off until you turn it on in the settings.

### On a phone or tablet

| Gesture | Moves the pointer (default) | Direct touch |
| --- | --- | --- |
| move one finger | moves the pointer, as on a touchpad | moves the picture, or scrolls if you see all of it |
| tap | clicks where the pointer is | clicks there |
| hold, or tap with two fingers | right click | right click |
| hold, then move | drags | drags |
| two fingers | scroll, or zoom by pinching | scroll, or zoom by pinching |

The bar at the bottom has the keyboard, the way to point, and the keys that a phone doesn't have.

## Settings

The settings button changes the open window. **Save as my default** keeps it for all of them; the defaults are also under
**Settings → Profile → Preferences**.

## When the connection drops

The tab reconnects by itself, and so does reloading it. Procy signs in again for that, for up to 5 minutes, with the
password you used. It is kept in the server's memory only. If that was a saved credential that has been changed or deleted
meanwhile, or that you can't use any more, the session ends instead.

Programs on the desktop usually go on running after a session ends, because the machine keeps the desktop. To close them,
sign out on the desktop itself.

A session ends when:

* you click **Disconnect** or sign out on the desktop;
* somebody else signs in to the same desktop;
* you sign out of Procy, lose the permission or the access to the device, or your organization is suspended (within a
  minute);
* nothing changed on the screen and nobody did anything for 30 minutes, or you did nothing for 12 hours;
* the server restarts, or the device goes offline.

Terminals and remote desktops count together: each user can have 10 open. The server has a limit for remote desktops, too,
and one user or organization gets only a part of it. When it is reached, Procy says so. A desktop whose tab was closed makes room for a new one after 30
seconds then.

## Is it really that machine?

Machines with Remote Desktop have a certificate. Procy remembers it the first time, as it does SSH host keys, and checks it
**before** it sends a password. If it is different, Procy stops and shows both fingerprints.

Windows renews its certificate by itself, by default every 6 months, so this will happen without an attack. Compare the new
fingerprint with the machine's: run this there in PowerShell as administrator.

```powershell
$t = (Get-CimInstance -Namespace root/cimv2/TerminalServices Win32_TSGeneralSetting).SSLCertificateSHA1Hash
$c = Get-ChildItem Cert:\LocalMachine -Recurse | Where-Object Thumbprint -eq $t | Select-Object -First 1
[BitConverter]::ToString([Security.Cryptography.SHA256]::Create().ComputeHash($c.RawData)).Replace('-', ':').ToLower()
```

Accepting the new certificate needs the `vault` permission. A certificate from your own certificate authority that you
renew yourself avoids surprises.

### Network level authentication (NLA)

With NLA, the password is proved to the machine and checked before a desktop is started. Windows uses it unless somebody
turned it off. Procy insists on it for Windows and for machines behind a device, and doesn't send the password without it.

`xrdp` has no NLA. The password then goes through the encrypted connection to the machine whose certificate was checked.
Procy accepts that for a Linux device. For another machine, or a Windows without NLA, allow it in the credential (**Allow a
machine without NLA**) or in **Other connection…**. Turning on NLA is better.

Without NLA, Procy can't see whether a password that you typed was right. If you save it and it was wrong, the desktop asks
for it again: change it on the device's **Settings → Credentials & meta-data** tab. For the same reason such a password never replaces one that is
saved already.

Machines that offer only the old RDP encryption, without TLS, are refused.

{{< hint type=tip >}}
Someone who controls the device can capture a password typed on its desktop, and without NLA also one sent to it. Use an
account with only the rights that are needed.
{{< /hint >}}

## With an approval of a recorded desktop

On a device that needs [an approved access request](/docs/remote-access/access-requests/), an approval of a
[recorded remote desktop](/docs/remote-access/access-requests/#recorded-remote-desktop-only) opens the desktop here, and
only here: it is always recorded, also where the organization doesn't record desktops, and you are told before anything
is shown. If the server can't record it now, the desktop doesn't open and you see why. It ends when the recording stops
or the approval ends. The clipboard is off both ways, since it isn't recorded. VNC, `procy rdp` and tunnels stay
closed with such an approval.

## Audit log

The audit log records the start and end of each session, with the user, the device and the credential. What was typed is
never recorded; what was shown is recorded only when the organization
[records remote desktops](/docs/remote-access/session-recording/#remote-desktops). The connection is also listed in
the [tunnel activity](/docs/remote-access/tunnel-activity/) with your IP address.

## If it doesn't work

* **No remote desktop answered:** Remote Desktop is on, the port is right (3389), and the device's firewall and the client's
  `tunnel_allowed` let it through.
* **Sign-in not accepted:** check the username, domain and password. The account must be in the group "Remote Desktop Users"
  or an administrator, and not have an empty or expired password. `xrdp` shows its own sign-in window instead of this message.
* **No network level authentication:** turn on NLA on the machine, or see above.
* **The wrong characters:** the keyboard in the settings must be the layout of the remote desktop.
* **The server is busy:** the server's limit of remote desktops is reached. Try again later, or ask who runs it.

### What isn't supported

Machines that send the connection on to another machine or ask for a second one: farms with a connection broker, and the
remote login of GNOME (`gnome-remote-desktop`). Open the final machine directly, or use an app of your own.

To use an app of your own instead, choose **Open in my remote desktop app** in the device's menu.
