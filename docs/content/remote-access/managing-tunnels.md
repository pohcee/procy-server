---
title: "Managing tunnels"
weight: 10
slug: managing-tunnels
aliases:
- /get-started/managing-tunnels/
- /docs/no09-managing-tunnels.html
- /docs/content/get-started/no09-managing-tunnels.md
---
{{< toc >}}

A tunnel leads to one port behind a device, without a VPN and without opening a port on the device's network. There are
three kinds. They differ in where they start:

| Tunnel | Starts at | Leads to | Use it when |
| --- | --- | --- | --- |
| **To a device** | a port on the Procy server | a port on or behind a device | you need SSH, remote desktop or a web page of a device from another computer |
| **Between devices** (beta) | an address on one device | a port on or behind a second device | a machine without Procy must reach one service elsewhere |
| **From web pages** (beta) | the browser of somebody using your web application | one program on a device | your application uses data kept on a device |

This page covers tunnels **to a device**: creating, using and closing them in the web interface and through the API. For
the others, see [tunnels between devices](/docs/remote-access/tunnels-between-devices/) and
[tunnels from web pages](/docs/devices/direct-connections/#tunnels-from-web-pages). All work on hosted Procy and on self-hosted
servers.

![On-demand tunnels: the device connects out and waits; you request a tunnel; the server opens a port and tells the device over its existing connection; you connect to that port and land on the device's port](/docs/images/procy-on-demand-tunnel.svg)

The device keeps one outbound connection to the server. When you ask for a tunnel, the server opens a port (the
**server port**) and forwards everything that arrives there, over the device's connection, to a port on the device
(the **device port**). Nothing is open until you ask, and tunnels close themselves when they are idle.

{{< hint type=note >}}
**Without a port on the server:** [`procy forward`](/docs/remote-access/connecting-with-procy/) and the `procy ssh`,
`scp`, `rsync`, `sshfs` and `rdp` commands reach a device's port through your sign-in, over port 443, and open no
port on the server. Use a port tunnel when a program on another computer must connect, or for UDP, and only where
your organization allows public ports.
{{< /hint >}}

The **Tunnels** page lists all kinds. Its **Map** shows your devices with their tunnels. Data that goes
[directly](/docs/devices/direct-connections/), without the Procy server, is a line straight between the two ends. The map, and the
**Drives** choice of the list, also show the [mapped drives](/docs/remote-access/drives/), [cloud drives and copies](/docs/remote-access/cloud-storage/#the-tunnels-page)
of each device.

To create tunnels your user group needs the **tunnels** permission (see [permissions](/docs/hosted/permissions-model/)),
and you only see the devices you have access to.

## Public ports in your organization

Every tunnel to a device is a public port: anyone on the internet can try to connect to it, and only its IP list
keeps them out. Tunnels between devices use no port on the server, so none of this applies to them.
Your organization's administrators choose how much of that is allowed, under
**Settings → Organization → Public ports** (see [organizations](/docs/hosted/organizations/#public-ports)):

| Public ports | What you can open |
| --- | --- |
| **Off** | No tunnels to devices at all. Connect with [`procy`](/docs/remote-access/connecting-with-procy/) or the website. |
| **With an IP list** | Tunnels with an IP list only. No entry may be wider than /8 for IPv4 or /32 for IPv6. |
| **Open to everyone** | Tunnels with or without an IP list, as before. |

Organizations that existed before the setting came keep **Open to everyone** until an administrator changes it. Every
member sees the setting on the Organization page.

The setting covers every way a port opens: the tunnel form, the API, `procy tunnel`, saved tunnels, a changed IP
list, the device's [own tunnels](#tunnels-the-device-opens-itself) and the tunnels a device gets back when it
reconnects. It is checked on the server that holds the device, right before the port opens.

**With ports off**, the **Tunnels** tab of a device shows the `procy` command that works instead, with **Copy**:
`procy ssh NAME` for a terminal on a device that isn't Windows, `procy rdp NAME` for a remote desktop and for any
Windows device, and `procy forward NAME PORT` for anything else. Web pages of devices need `procy forward` too, for
now. UDP isn't possible without a public port: `procy forward` carries TCP only.

**With an IP list**, the list allows by address. Everyone whose connection comes from an allowed address gets in: all
the computers behind an office's NAT address, for example, when that address is in the list.

## Open a device in your own app

For SSH and remote desktop you don't have to set up a tunnel yourself. The device must be online.

* **SSH:** open the menu next to **Terminal** on the device's page and choose **Open in my SSH app**.
* **Remote desktop:** click **Remote desktop** on a Windows device, or choose **Open in my remote desktop app** in its
  menu. Other devices have this entry in the **...** menu when they have a saved remote desktop credential.

Both are also in the **...** menu of the device's page and of the device list, on phones too.

The window first shows the `procy` command for the device, such as `procy ssh web-01` or `procy rdp office-pc`, to
copy into a terminal. It needs no port on the server; **Install procy** leads to
[connecting with procy](/docs/remote-access/connecting-with-procy/). With public ports off, that is all the window
shows. Otherwise, under **Without procy**, Procy opens a tunnel to
the device that only your current IP address can use, and hands the address and the saved username to your app: as
an `ssh://` link, and for remote desktop as an `.rdp` file or an `rdp://` link, depending on your preference. The
tunnel closes after 5 minutes without a connection. If you already have a suitable tunnel, it is used again; one that
is open to everyone, or only to other addresses, never is.

* **If no app opens**, use the command or address in the window, with **Copy**. A website can't see which apps you have.
* **Your app asks for the password**, or uses your own SSH key. Procy doesn't pass on saved passwords.
* **The port** is the one saved with the device's [credential](/docs/remote-access/terminal/#credentials), else 22 for
  SSH and 3389 for remote desktop. The username is the credential's. If you change it in the window, this browser
  remembers it for the device.
* **If your IP address changes**, for example from Wi-Fi to mobile data, open it again. Tunnels need an IPv4 address.

To make your own app the way the main button works, set **Settings → Profile → Preferences → Open sessions in**, for SSH
and remote desktop separately. The setting is kept in your browser.

{{< hint type=note >}}
Server ports are used again for other devices. Your SSH client may then warn that the host key of an address has changed,
because it saw another device there. Remove the old entry with `ssh-keygen -R '[<host>]:<port>'`. If you get the warning
for a tunnel to the same device as before, find out why before you continue.
{{< /hint >}}

## Create a tunnel in the web interface

You can start from the **Tunnels** page (pick the device under **New tunnel**) or from a device's page, tab
**Tunnels**, **Add tunnel**. Both show the same form.

1. **Service**: pick what you want to reach. The device port is filled in for you:

   | Service | Device port |
   | --- | --- |
   | SSH | 22 |
   | RDP | 3389 |
   | VNC | 5900 |
   | HTTP | 80 |
   | HTTPS | 443 |
   | Other | any port; choose TCP, UDP or TCP + UDP |
   | Forwarding | a port on *another* host the device can reach (see [service forwarding](#reach-other-hosts-through-a-device)) |

   Change **Device port** if the service listens elsewhere.
2. **Server port**: leave **Random free port**. The server picks a free port from its tunnel range.
3. **Allowed from**: who may connect to the server port.
   * **Only my current IP address** (default): only the public address you are browsing from.
   * **Specific network range**: a comma-separated list of IP addresses or CIDR ranges, for example
     `198.51.100.0/24,203.0.113.7`. Only IPv4 is supported.
   * **No restrictions (anyone can access)**: anyone who finds the port can reach the device. You must tick
     **I am aware of the risk**. Avoid this for anything sensitive. This choice is there only when your organization's
     public ports are **Open to everyone**.

   With an IP list required, the form refuses an entry wider than /8, such as `10.0.0.0/7`.
4. **Close automatically**:
   * **After inactivity of *N* min** (on by default, 5 minutes): the tunnel closes when no data has passed for that
     long. Untick it to keep the tunnel open while idle.
   * **Destroy after *h* h *m* min**: closes the tunnel after a fixed time, whether it is used or not (at most 31
     days).
5. Optionally tick **Store in library for later re-use** and give it a name. The tunnel's settings are saved on the
   device's **Tunnels** tab under **Stored tunnels and service forwarding**.
6. Click **Create tunnel**.

If the server can't create the tunnel, the form says so. The usual causes are that nothing listens on the device
port, a tunnel to that port with the same access list already exists, or your organization's public ports don't allow
it.

With public ports off, the form isn't there. The tab says "Public ports are off in this organization." and shows the
`procy` command for the device instead.

{{< hint type=note >}}
The server checks that the device port is listening before it opens the tunnel. A device can also limit which
targets tunnels may reach with `tunnel_allowed` in its `rport.conf`; a tunnel outside that list is refused with
"Tunnel destination is not allowed by client configuration."

A device whose `rport.conf` has `accept_from_server = false` takes no tunnels from the server (see
[what a device accepts](/docs/devices/install-and-run-a-client/#what-the-device-accepts)). Use `procy forward` to
reach it.
{{< /hint >}}

## Connect

Active tunnels are listed on the **Tunnels** page and on the device's **Tunnels** tab, with the server port, who is
allowed to connect and when the tunnel closes. Select a tunnel on the Tunnels page to see **Connect to *device***
with a ready-made command and a **Copy** button. The **Connect** (or **Open**) button launches a client for you:

* **SSH**: asks for the username on the device, then opens your system's SSH client through an `ssh://` link, or
  the Secure Shell extension for Chrome if you turned that on. The command it shows looks like
  `ssh -p 20417 <user>@usc1-1.connect.procy.sh`.
* **RDP**: downloads an `.rdp` file for any RDP client, or opens an `rdp://` link, depending on your preference.
* **VNC**: opens a `vnc://` link in your VNC viewer.
* **HTTP / HTTPS**: opens the page in a new browser tab.

Set your defaults under **Settings → Profile**: **Default RDP username**, **Preferred window width** and **height**,
**Open non-browser-based RDP connections with**, and **Use Secure Shell Extension for Chrome**. These are stored in
your browser.

The tunnel's host is the server holding the device's connection. On hosted Procy that is a regional node such as
`usc1-1.connect.procy.sh`, with ports 20000–30000; your firewall must allow these outbound (see
[network requirements](/docs/hosted/network-requirements/)). Always use the host and port the tunnel shows.

## Close a tunnel

Click the close action next to the tunnel on the Tunnels page, or **Delete** in the tunnel's menu on the device's
Tunnels tab. Open connections through the tunnel are cut.

Tunnels also close when an administrator turns public ports down: from **Open to everyone** to **With an IP list**,
every tunnel without a list or with an entry wider than allowed closes; to **Off**, every tunnel closes. Their open
connections end with them. [Tunnel activity](/docs/remote-access/tunnel-activity/#why-a-connection-ended) shows such
a connection as "Closed: public ports were turned down".

## When the device reconnects

A tunnel opened on the website, through the API or with `procy tunnel` comes back when its device reconnects: after a
network break, after the device or the server restarted, and on a cluster also when the device comes back to another
node. It keeps its id, its port when that port is free (else it gets another one, for a port the server had chosen),
its IP list, its proxy and basic auth settings, and the time it was opened.

Each one is checked again as if it were opened now: your organization's public ports, approved access requests, the
device's `tunnel_allowed` and `accept_from_server`, and the server's allowed ports. A tunnel doesn't come back when:

* someone closed it;
* the organization's public ports no longer allow it;
* its **Destroy after** time has passed. It keeps that time: a tunnel opened for two hours closes two hours after it
  was opened, also when the device was away in between;
* it was idle for its **inactivity** time. The time counts from the tunnel's last use, which the server notes when
  the device leaves and every few minutes while the tunnel is in use; reconnecting doesn't reset it. For a tunnel noted
  by a server of 0.41 or earlier, which didn't note its use, the time counts from when the tunnel was opened;
* it can't come back as it was: a port you chose that is taken now (or no free port at all), a proxy or basic auth
  the server can't set up;
* it was opened in another organization, for example before the device was moved. Moving a device doesn't take its
  open tunnels along;
* the device's `tunnel_allowed` check fails or doesn't answer: the device checks its tunnels one after another, and
  those not answered within about 10 seconds of the reconnect don't come back;
* the device's version can't be read, as with a build of its own;
* on a cluster, two nodes hold different copies of the tunnel (another IP list, auth or target) and it can't be told
  which is newer.

A tunnel that comes back while the device's access requests can't be checked yet is tried again for two minutes, and
not after its **Destroy after** time; it isn't listed until it is open. After that it is given up.

A tunnel that comes back keeps the transfer limit of its organization as it is: when the organization is over its
plan's transfer, the tunnel comes back at the slowed rate, as tunnels that stayed open are.

On a cluster, closing a tunnel or narrowing its IP list is in the database before the change is answered, so that it
holds when the node stops right after; if the database can't be reached at that moment, the change is still made and
answered, and written once the database is back.

The server's log says which tunnel didn't come back and why. The device itself connects either way.

When the device comes back on a new connection before the server noticed that the old one is gone (a short network
break), the server closes the old connection first and waits up to about 3 seconds for its tunnels to stop, so that
they come back on the same ports.

A tunnel with a subdomain gets its own route in the web server for that subdomain. When the tunnel ends and the route
can't be removed at once, the server tries again in the background and keeps the tunnel's port out of use until the
route is gone, so that the subdomain never leads to another device.

The host of a tunnel that came back is the node holding the device now: on a cluster with a name per node, the host
can change while the port stays. Always use the host and port the tunnel shows.

## Reach other hosts through a device

A device can forward to other hosts on its network, for example a printer's web page, a switch or a server without
the Procy client. Pick **Forwarding** as the service, choose the **Forwarded service** (SSH, RDP, HTTP, ...), enter the
**Destination IP / hostname** as the device sees it (such as `192.168.1.20`), and set the **Device port**.

The device must be allowed to reach that target. By default it may reach any address; its administrator can restrict
this with `tunnel_allowed` in `rport.conf`, for example `tunnel_allowed = ['127.0.0.0/8']` to allow tunnels to the
device itself only. An entry with only a port, such as `':22'`, allows that port on the device itself; to allow it on
every host the device can reach, write `'0.0.0.0/0:22'`. Clients up to version 0.30.1 took `':22'` as port 22 on every
host. See `rport.example.conf` for more examples.

## Manage tunnels through the API

Everything above is available through the API. The examples use an [API token](/docs/api-and-cli/api-authentication/)
and hosted Procy; for your own server, replace `procy.sh` with its address.

```shell
export PROCY=https://procy.sh/api/v1
export CREDS='you@example.com:<api-token>'
```

### List tunnels

All active tunnels you can see:

```shell
curl -s -u "$CREDS" "$PROCY/tunnels" | jq
```

The tunnels of one device are part of the device's details:

```shell
CLIENT_ID=2ba9174e-640e-4694-ad35-34a2d6f3986b
curl -s -u "$CREDS" "$PROCY/clients/$CLIENT_ID" | jq '.data.tunnels'
```

### Create a tunnel

`PUT /clients/{client_id}/tunnels` with the settings as query parameters:

```shell
curl -s -u "$CREDS" -X PUT -G "$PROCY/clients/$CLIENT_ID/tunnels" \
  -d remote=22 \
  -d scheme=ssh \
  -d acl=203.0.113.7 \
  -d idle-timeout-minutes=15 | jq
```

*`-G` makes curl append the `-d` pairs to the URL.*

The response contains the new tunnel:

```json
{
  "data": {
    "id": "1",
    "lhost": "0.0.0.0",
    "lport": "20417",
    "rhost": "0.0.0.0",
    "rport": "22",
    "lport_random": true,
    "scheme": "ssh",
    "acl": "203.0.113.7",
    "idle_timeout_minutes": 15,
    "tunnel_host": "usc1-1.connect.procy.sh"
  }
}
```

Connect to `tunnel_host` (or your server's address, when it is empty) on port `lport`.

Parameters:

`remote` (required)
: The device port, such as `22`, or `<host>:<port>` to forward through the device to another host, such as
  `192.168.1.20:80`.

`local`
: The server port. Leave it out to get a random free port. It must be within the server's `used_ports` (default
  `20000-30000`) and not in `excluded_ports`.

`scheme`
: What the tunnel carries: `ssh`, `rdp`, `vnc`, `http`, `https`, or another URI scheme of up to 15 characters. Used
  to build links and to choose the browser proxy.

`protocol`
: `tcp` (default), `udp` or `tcp+udp`.

`acl`
: Comma-separated IPv4 addresses or CIDR ranges allowed to connect, such as `203.0.113.7,198.51.100.0/24`. Leave it
  out to allow anyone.

`idle-timeout-minutes`
: Close the tunnel after this many idle minutes. Default 5, at most one week (10080).

`skip-idle-timeout`
: `1` keeps the tunnel open while idle. Don't combine it with `idle-timeout-minutes`.

`auto-close`
: Close the tunnel after a fixed time, as a duration such as `90m` or `2h30m` (at most 31 days).

`check_port`
: `0` skips the check that the device port is listening (TCP only; on by default).

`name`
: A label for the tunnel.

`http_proxy`, `host_header`, `auth_user`, `auth_password`
: The built-in browser proxy on self-hosted servers; see [the reverse proxy below](#reverse-proxy-for-web-pages).

Errors come back with a code you can test for, for example `ERR_CODE_TUNNEL_TO_PORT_EXIST` (a tunnel to that port
with the same access list exists), `ERR_CODE_REMOTE_PORT_NOT_OPEN` (nothing listens on the device port),
`ERR_CODE_LOCAL_PORT_IN_USE` and `ERR_CODE_INVALID_ACL`. On hosted Procy, an organization at its
[hard transfer limit](/docs/hosted/billing-and-usage/#when-you-reach-the-transfer-allowance) gets `403` with
`ERR_CODE_TRANSFER_LIMIT` for new tunnels.

When your organization's [public ports](#public-ports-in-your-organization) don't allow the tunnel, the answer comes
before the device is asked anything:

| Code | HTTP | Message |
| --- | --- | --- |
| `ERR_CODE_PUBLIC_PORTS_OFF` | 403 | Public ports are off in this organization. Connect with procy forward instead: procy forward DEVICE PORT. |
| `ERR_CODE_PUBLIC_PORTS_LIST_REQUIRED` | 400 | This organization allows public ports only with an IP list. Add the addresses that may connect. |
| `ERR_CODE_PUBLIC_PORTS_LIST_TOO_WIDE` | 400 | *entry* is wider than this organization allows (at most /8 for IPv4, /32 for IPv6). |
| `ERR_CODE_PUBLIC_PORTS_UNKNOWN` | 503 | The server couldn't check this organization's public ports setting. Try again in a minute. |

`ERR_CODE_PUBLIC_PORTS_UNKNOWN` means the server couldn't read the setting. It opens no new port then, and closes none
that is open. A device that refuses connections made by the server answers `409` with
`ERR_CODE_DEVICE_REFUSES_SERVER`: "NAME doesn't accept connections made by the Procy server (its [connections]
accept_from_server setting)."

### Change who may connect

Replace the access list of a running tunnel:

```shell
curl -s -u "$CREDS" -X PUT "$PROCY/clients/$CLIENT_ID/tunnels/1/acl" \
  -H 'Content-Type: application/json' \
  --data-raw '{"acl": "203.0.113.7,198.51.100.0/24"}'
```

Connections that are open from an address the new list doesn't allow end at once; those from allowed addresses go on.
Tunnel activity shows each ended one as "Ended: no longer in the tunnel's IP list". Through the browser proxy, open
pages and websockets from such an address end too. A list that isn't valid changes nothing, and neither does one that
your organization's public ports don't allow: the answer is the code of the table above.

### Close a tunnel through the API

```shell
curl -s -u "$CREDS" -X DELETE "$PROCY/clients/$CLIENT_ID/tunnels/1"
```

Add `?force=1` to close it even while connections are open.

### Stored tunnels

Stored tunnels are saved tunnel settings per device: `GET`, `POST`, `PUT` and `DELETE` on
`/clients/{client_id}/stored-tunnels`. See the [API reference](/docs/api/).

Saving a tunnel that your organization's public ports wouldn't start is refused with the same code as starting it.
Saved tunnels from before a change stay; the web interface marks those that can't start, for example "Can't start
while public ports are off".

## Tunnels the device opens itself

A device can also open tunnels when it starts, listed as `remotes` in its `rport.conf`:

```toml
[client]
  remotes = ['22', '3389:3389']
```

`'22'` makes the device's port 22 available on a random server port; `'2222:22'` uses server port 2222. These
tunnels stay up as long as the device is connected and keep a port open the whole time, so prefer
[on-demand tunnels](/docs/remote-access/on-demand-tunnels/) unless you need a fixed port.

The device's own tunnels follow your organization's public ports like any other. A tunnel that the setting doesn't
allow isn't opened; the device still connects, and everything else works: commands, scripts, terminals and
`procy forward`. This holds for older clients too. A device with `accept_from_server = false` opens no tunnels of its
own: it logs `remotes are ignored: [connections] accept_from_server = false` and connects without them.

## Reverse proxy for web pages

**Self-hosted only.** A self-hosted server can put its own HTTPS reverse proxy in front of a tunnel, so you open a
device's web interface (router, switch, NAS) with the server's valid certificate instead of the device's
self-signed one, and optionally behind a username and password. The same proxy serves
[noVNC](/docs/remote-access/novnc-proxy/) and [RDP in the browser](/docs/remote-access/rdp-proxy/). It isn't
available on hosted Procy; the web interface hides the option when the server doesn't offer it.

{{< mermaid class="text-center">}}
flowchart LR
  0[Your browser] --> 1[HTTPS proxy on the server] --> 2[Tunnel] --> 3[Procy client] --> 4[Web server]
{{< /mermaid >}}

Enable it with a certificate and key in the `[server]` section of `rportd.conf`, then restart `rportd`:

```toml
[server]
  tunnel_proxy_cert_file = "/etc/rport/tunnels.crt"
  tunnel_proxy_key_file = "/etc/rport/tunnels.key"
```

The certificate must match the host name you open tunnels with, so reach the server by name, not by IP address.
If you run the API on the same name, you can use the same certificate. You can also let the server get a
certificate itself with `tunnel_enable_acme` (see
[the built-in ACME](/docs/self-hosting/securing-rportd-with-https/#use-the-built-in-acme)).

With the proxy enabled, the tunnel form shows **Open in browser via built-in HTTP proxy** for HTTP and HTTPS. Through
the API, add `http_proxy=1`:

```shell
curl -s -u "$CREDS" -X PUT -G "https://procy.example.com/api/v1/clients/$CLIENT_ID/tunnels" \
  -d remote=192.168.1.1:443 \
  -d scheme=https \
  -d acl=203.0.113.7 \
  -d http_proxy=1 \
  -d host_header=router.lan \
  -d auth_user=admin \
  -d auth_password='<password>' | jq
```

* The proxy listens on the tunnel's server port; the raw tunnel behind it is bound to localhost only. The access list
  applies to the proxy.
* `host_header` replaces the `Host` header sent to the device, for web servers that need a particular name. By
  default the header from your browser is passed on.
* `auth_user` and `auth_password` (both or neither) put HTTP basic authentication in front of the page.

Open `https://procy.example.com:<lport>/`, or the `tunnel_url` from the response if the server uses
[subdomains](/docs/remote-access/tunnels-on-subdomains/).
