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
  0[Browser] -->|HTTPS| 1[rportd] -->|port 4822| 2[guacd] -->|one port per desktop| 1 -->|existing connection| 3[Procy client] --> 4[RDP]
{{< /mermaid >}}

`guacd` never connects to a device. For each desktop, `rportd` opens a port on `127.0.0.1` that takes one connection,
which must show a secret that only this desktop's `guacd` connection was given. Other programs on the machine get
nowhere with that port.

`guacd` reads what remote machines send, and it is written in C. So run it **fenced**: without privileges, and able to
connect to nothing but the ports of `rportd`. Otherwise a malicious machine that breaks into `guacd` can
reach your database, your internal network or your cloud's metadata server from there. The steps below do that.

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

`nftables.service` removes all rules when it starts or reloads. Let it load the fence again, with
`systemctl edit nftables`:

```ini
[Service]
ExecStartPost=-/usr/sbin/nft -f /etc/guacd.nft
ExecReload=-/usr/sbin/nft -f /etc/guacd.nft
```

If another tool on your server replaces all rules, such as your own `nft flush ruleset`, include the file there too.

`guacd` runs a process for each desktop, all as the same user. Keep them out of each other's memory, where the passwords are:

```shell
echo 'kernel.yama.ptrace_scope = 1' > /etc/sysctl.d/60-guacd.conf
sysctl -p /etc/sysctl.d/60-guacd.conf
```

Many distributions have this value already, but Debian doesn't. Leave a higher one as it is (`sysctl kernel.yama.ptrace_scope`).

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

## 3. Configure rportd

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
desktop of a tab that was closed more than 30 seconds ago makes room for a new one.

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

## Memory

A desktop of 1920 × 1080 needs about 80 MB: 75 MB in `guacd` and 5 MB in `rportd`, measured with `xrdp`. Windows may use
up to 100 MB more, because it keeps pictures at the other end to send them only once. So plan 200 MB for each. The largest
desktop, 3840 × 2160, needs about 260 MB with `xrdp`; plan 400 MB if your users have such screens. `max_sessions` times that is what `guacd` needs; its memory limit above should match.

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
