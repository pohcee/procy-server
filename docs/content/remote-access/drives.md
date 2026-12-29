---
title: "Map a drive"
weight: 8
slug: drives
---
{{< toc >}}

{{< hint type=note >}}
**Beta.** Drives are new. Keep a backup of important files, and
[tell us](https://github.com/pohcee/procy-cli/issues) if something goes wrong.
{{< /hint >}}

Use a folder of a device, or a shared drive on its network, as a drive on your Windows or Linux computer. Programs open
and save files there as on any other drive. The device needs no open port and no new software, and neither does the file
server.

| What you map | How the server reaches it |
| --- | --- |
| a disk or folder of a Windows device | Windows file sharing on the device itself |
| a folder of a Linux device | the device's SSH server |
| a shared drive (Windows, Samba, a NAS) | through a device on the same network, also a Linux one |

To copy a device's folder to a Google Cloud Storage bucket, or to make a bucket a drive on the device itself, see
[cloud storage](/docs/remote-access/cloud-storage/). For one place that the whole organization opens as a drive, without
a device in between, see [shared storage](/docs/remote-access/shared-storage/).

## Map a drive

1. Open the device, and its **Files → Drives** tab. **Map drive** at the top of the page leads there too.
2. Click **Map as drive** on a disk, a folder or a shared drive.
3. Copy the command, and run it on your computer.

```shell
procy mount office-pc:C:/ P:
procy mount office-pc://nas/projects P:
procy mount web-01:/var/www ~/www
```

The first time on a computer, install `procy` and sign in with `procy login`:

```text
curl -fsSL https://procy.sh/install-cli | bash      on Linux
irm https://procy.sh/install-cli.ps1 | iex          on Windows, in PowerShell
```

**First time on this computer?** below the command shows this too. On Windows, the installer also
installs the drive driver (WinFsp), for which Windows asks for an administrator. Mapping a drive needs none: do it from a
normal prompt, because Explorer doesn't show the drives of one that was opened with "Run as administrator".

You are signed in with the device's saved [credential](/docs/remote-access/terminal/#credentials), or asked for a username
and password.

**You need:** the `tunnels` permission and access to the device (see
[permissions](/docs/hosted/permissions-model/)).

A device whose `rport.conf` has `accept_from_server = false` takes no drives, because the Procy server signs in to the
files itself (see [what the device accepts](/docs/devices/install-and-run-a-client/#what-the-device-accepts)). Its
**Map as drive** is turned off, and `procy mount` stops with "NAME doesn't accept connections made by the Procy server
(its [connections] accept_from_server setting)." On Linux and macOS, `procy sshfs NAME:/path ~/mountpoint` mounts a
folder of a device with an SSH server instead, encrypted from your computer to the device. For a Windows device, use
`procy rdp NAME`: no SSH is needed there.

## Save a shared drive

Click **Add shared drive** on the Drives tab, and enter its address, such as `\\nas\projects`, and an account. Others then
map it with one click and never see the password. This needs the `vault` permission. You can limit a shared drive to a user
group, and make it **read only** for everyone who maps it with this account. Drives that are open end within a minute when
you do, or when you delete it.

## Windows devices

File sharing must be turned on, and the account must be allowed to use it. Windows opens whole disks (`C$`) only to the
built-in Administrator and to administrators of a domain. For other accounts, share the folder that you need and map that
share, or set `LocalAccountTokenFilterPolicy` on the device, which gives all its local administrators full rights over the
network.

A saved RDP credential of the device opens the device's own shares too, so you don't need a second one.

## Saving, and broken connections

A file that you save is first kept on your computer, and sent a few seconds later. The Drives tab shows how many files are
**not saved yet**, and so does `procy mounts`.

* **When the connection drops**, the program connects again by itself. What you saved in the meantime is sent then.
* **When you unmap a drive**, `procy unmount` waits until everything is sent. With `--now` it doesn't, and the rest is sent
  when you map the drive again.
* **When your computer is switched off too early**, the rest is sent when you map the drive again, too.
* **When somebody else has changed the file** after your program read it, nothing is overwritten: your version is saved next
  to it as a copy with "conflict" in its name, and so are your next saves until you rename or delete the copy.
* **When a file can't be saved for some minutes**, or the drive needs your password, a message on your screen says so.

A program that has read the newest version replaces it as usual. Deleting a file deletes it, even if somebody has changed
it since you saw it.

What others change shows within half a minute, in huge folders within a few minutes.

Opening a file that another program has locked may fail, and locks that you set aren't seen by others. Don't keep databases
or Outlook data files on a mapped drive.

## Who has mapped what

**Mapped now** on the Drives tab lists the drives of a device: who has mapped them, on which computer, and what isn't saved
yet. You can disconnect your own drives there, and administrators everybody's. The Tunnels page shows them as well: on
the map, on each device, and in the list when you choose **Drives**, with the [cloud drives and copies](/docs/remote-access/cloud-storage/#the-tunnels-page)
of the devices.

The audit log has who opened and closed a drive, and the name and size of each file that was changed
through it. It also says when a file was damaged because saving it broke off. It never has what is in a file, nor which files were read.

## Security

* The contents of files pass through the Procy server, which doesn't store them. They are encrypted between your computer
  and the server, and between the server and the device.
* Connections to a shared drive that is neither signed nor encrypted are refused, and so are guest accounts. A share that is
  signed but **not encrypted** is marked so: the device, and the network between it and the file server, could read what
  passes.
* NFS is not supported yet. Map the folder of a Linux device that has mounted the NFS share.

## Self-hosted settings

Drives need no setup. To change the limits, or turn drives off:

```toml
[drives]
  #disabled = false
  ## at once, in this process, and of one user
  #max_drives = 50
  #max_per_user = 10
  ## of one organization; without it, there is no limit of its own
  #max_per_organization = 10
```

Copying files takes up to 30 MB of memory in `rportd` for each drive, and 60 MB at worst, with very large folders. An idle
drive takes hardly any. Behind a reverse proxy, let websockets
under `/api/v1/ws/` stay open for long, as for the [terminal](/docs/remote-access/terminal/#self-hosted-settings).
