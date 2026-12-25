---
title: "Remote desktops on your own server"
weight: 45
slug: remote-desktop
---
{{< toc >}}

[Remote desktops in the browser](/docs/remote-access/remote-desktop/) need one more program on the server: `guacd` 1.6
or later, the part of [Apache Guacamole](https://guacamole.apache.org/) that speaks RDP. You need nothing else of
Guacamole. Until `guacd` is set up, Procy doesn't offer remote desktops.

## How it works

{{< mermaid class="text-center">}}
flowchart LR
  0[Browser] -->|HTTPS| 1[Procy server] -->|port 4822| 2[guacd] -->|one port per desktop| 1 -->|existing connection| 3[Procy client] --> 4[RDP]
{{< /mermaid >}}

`guacd` never connects to a device. For each desktop, `rportd` opens a port on `127.0.0.1` that takes one connection,
which must show a secret that only this desktop's `guacd` connection was given. Other programs on the machine get
nowhere with that port.

`guacd` reads what remote machines send, and it is written in C. So run it **fenced**: without privileges, and able to
connect to nothing but the ports of `rportd`. Otherwise a malicious machine that breaks into `guacd` can
reach your database, your internal network or your cloud's metadata server from there. The steps below do that.

## One guacd, or one for each desktop

The fence keeps `guacd` away from everything else, but not desktops away from each other. `guacd` has a process for each
desktop, and each process inherits the open connections of the others and the port where new ones arrive. So with a single
`guacd`, **a machine that breaks into its desktop's process has to be treated as having all desktops on that server**: it can see
and control the open ones, and get the username and password of those that are opened after it.

* **One `guacd`** (steps 1 to 4) is simple. Use it if all your users may use all your devices anyway, and you trust the
  devices.
* **One for each desktop** ([below](#one-guacd-for-each-desktop)) keeps them apart. Use it if people who don't trust each
  other, or machines that you don't control, share the server.

## 1. Set up the fence

This works with `nftables` (`apt install nftables` or `dnf install nftables`) for a `guacd` that runs as the user ID 4822.
Save it as `/etc/guacd.nft`:

```shell
#!/usr/sbin/nft -f
# What guacd may connect to: rportd's ports for desktops ([remote_desktop] bridge_ports), and nothing else.
table inet guacd_fence
delete table inet guacd_fence
table inet guacd_fence {
  chain output {
    type filter hook output priority filter; policy accept;
    meta skuid 4822 jump guacd
    oifname "lo" ip daddr 127.0.0.1 tcp dport 31000-31099 ct state new meta skuid != 4822 reject with tcp reset
  }
  chain guacd {
    ct state established accept
    oifname "lo" ip daddr 127.0.0.1 tcp dport 31000-31099 accept
    counter reject
  }
}
```

Load it at boot, before anything can start `guacd`. Save this as `/etc/systemd/system/guacd-fence.service`:

```ini
[Unit]
Description=What guacd may connect to
After=nftables.service
PartOf=nftables.service
Before=docker.service guacd.service

[Service]
Type=oneshot
RemainAfterExit=yes
ExecStart=/usr/sbin/nft -f /etc/guacd.nft

[Install]
WantedBy=multi-user.target
```

```shell
systemctl daemon-reload
systemctl enable --now guacd-fence
```

`nftables.service` removes all rules when it starts or reloads. Let it load the fence again, or stop `guacd` if that fails, with
`systemctl edit nftables` (for the package, write `systemctl stop guacd` in place of `docker stop guacd`):

```ini
[Service]
ExecStartPost=-/bin/sh -c '/usr/sbin/nft -f /etc/guacd.nft || docker stop guacd'
ExecReload=-/bin/sh -c '/usr/sbin/nft -f /etc/guacd.nft || docker stop guacd'
```

If another tool on your server replaces all rules, such as your own `nft flush ruleset`, include the file there too.

## 2. Install guacd

### With Docker

```shell
docker run -d --name guacd --restart unless-stopped \
  --network host --user 4822:4822 \
  --read-only --tmpfs /tmp -e HOME=/tmp \
  --cap-drop ALL --security-opt no-new-privileges \
  --memory 1g --memory-swap 1g --pids-limit 1024 \
  guacamole/guacd:1.6.0 -b 127.0.0.1 -l 4822 -L warning
```

Use it as it is: `--network host` with `--user 4822:4822` is what the fence applies to, and `-b 127.0.0.1` keeps others from
connecting to it. Don't publish the port with `-p`. With rootless Docker or user namespaces (`userns-remap`), the fence
doesn't apply, because the user ID is another one on the server.

### As a package

EPEL 9 and 10 (RHEL, AlmaLinux, Rocky Linux) have `guacd` 1.6. The packages of Debian and Ubuntu are older or
missing, so use Docker there.

```shell
dnf install epel-release
dnf install guacd libguac-client-rdp
groupadd --system --gid 4822 procy-guacd
useradd --system --uid 4822 --gid 4822 --no-create-home --shell /sbin/nologin procy-guacd
```

Give it the user ID of the fence and take away what it doesn't need, with `systemctl edit guacd`:

```ini
[Service]
User=4822
Group=4822
ExecStart=
ExecStart=/usr/sbin/guacd -f -b 127.0.0.1 -l 4822 -L warning
Environment=HOME=/tmp
MemoryMax=1G
CapabilityBoundingSet=
NoNewPrivileges=yes
ProtectSystem=strict
ProtectHome=yes
PrivateTmp=yes
PrivateDevices=yes
```

Then `systemctl enable --now guacd`.

## 3. Configure the server

Add this to `rportd.conf` and restart `rportd`:

```toml
[remote_desktop]
  guacd_address = "127.0.0.1:4822"
  ## the ports that the fence allows
  bridge_ports = "31000-31099"
  ## how many desktops may be open at once, of all users
  max_sessions = 10
  ## how many of them one organization may have; without it, all
  # max_sessions_per_organization = 5
```

One user can have at most half of `max_sessions`, so that nobody keeps the others out. When all are in use, the
desktop of a tab that was closed more than 30 seconds ago makes room for a new one, or after 3 seconds for a new one of the
same user.

Keep `guacd` on the same machine as `rportd`: the connection between them isn't encrypted, and passwords go
over it.

`GET /api/v1/status` now reports `"remote_desktop": true` under `capabilities`, and devices with Windows have the button
**Remote desktop**. If not, look for `guacd` in the log of `rportd`.

This is not the `guacd_address` of the `[server]` section, which is for
[RDP tunnels with a proxy](/docs/remote-access/rdp-proxy/). The two can use the same `guacd`, but with this fence those
tunnels don't work.

## 4. Check the fence

Each of these must fail at once. `4822` is the user that `guacd` runs as:

```shell
setpriv --reuid 4822 --regid 4822 --clear-groups curl -m 3 https://example.com
setpriv --reuid 4822 --regid 4822 --clear-groups curl -m 3 http://127.0.0.1:3000   # the address of your Procy API
```

Try it again after `systemctl reload nftables`.

## One guacd for each desktop

Each `guacd` then serves one desktop at a time, with its own user and its own network, in which there is nothing but `rportd`.
Before it serves another desktop, `systemd` ends all its processes and its network and starts it anew. `rportd` waits for that,
and never gives a password to a `guacd` that had a desktop before. It asks for the restart through a Unix socket that only
`rportd` can use, and that can do nothing else.

You need Linux with `systemd` 252 or later, `nftables` and `iproute2`, and Docker or the package of `guacd` 1.6. `rportd` must
run as the user `rport`. The files are in
[opt/guacd/each](https://github.com/pohcee/procy-server/tree/main/opt/guacd/each). Do this in place of steps 1 to 4:

```shell
git clone --depth 1 https://github.com/pohcee/procy-server
cd procy-server/opt/guacd/each
./install.sh docker 3    # or: ./install.sh package 3
```

The number is how many desktops can be open at once. With `docker`, the image is only downloaded and unpacked to `/opt/guacd`:
no container runs, because containers with `--network host` could hand each other open connections. `guacd` runs as the
services `guacd@4831`, `guacd@4832` and so on. Run the script again for another number, or with a newer image in `GUACD_IMAGE`.

Then add this to `rportd.conf`, and restart `rportd`:

```toml
[remote_desktop]
  ## one guacd at each of these ports
  guacd_address = "127.0.0.1:4831-4833"
  guacd_restart_socket = "/run/guacd-restart.sock"
  ## one port for each guacd: the same numbers with a 2 in front
  bridge_ports = "24831-24833"
```

Only one `rportd` may use a set of `guacd`.

To check it, run `./test.sh` as root while nobody has a desktop open. It tries what a `guacd` that was broken into could do, such
as reaching your database or handing its port to another one, and it ends all desktops. Each line says `ok`, `WRONG`, or `SKIP`
for what your machine can't check. It needs `python3` and at least three `guacd`.

If `rportd` logs that the service manager refused, `journalctl -u 'guacd-restart@*'` says why. `rportd` doesn't use that `guacd`,
and tries again every 15 seconds.

## Memory

A desktop of 1920 × 1080 needs about 80 MB: 75 MB in `guacd` and 5 MB in `rportd`, measured with `xrdp`. A `guacd` without a
desktop needs 10 MB. With one `guacd` for each desktop, add 3 MB for its connections. Windows may use
up to 100 MB more, because it keeps pictures at the other end to send them only once. So plan 200 MB for each. The largest
desktop, 3840 × 2160, needs about 260 MB with `xrdp`; plan 400 MB if your users have such screens.
`max_sessions` times that is what `guacd` needs; its memory limit above should match.

A desktop where little moves needs hardly any CPU. One that shows a full-screen video uses a whole CPU core or more. Give
`guacd` a limit (`--cpus 1.5`, or `CPUQuota=150%` for the package) on a small server that also serves your devices.

## Reverse proxy

Let websockets under `/api/v1/ws/` stay open for long, for example `proxy_read_timeout 24h;` in nginx, as for the
[terminal](/docs/remote-access/terminal/#self-hosted-settings). With several API processes, each needs its own `guacd`
and ports on its machine, and the load balancer must send a browser to the same process each time (cookie affinity).
Without that, a desktop that loses its connection asks to connect again.

## Updates

`guacd` is exposed to every machine that your users connect to. Follow the
[security reports of Guacamole](https://guacamole.apache.org/security/), and update it soon after a fix. Open desktops end
when it restarts; users connect again and find their programs as they left them.
