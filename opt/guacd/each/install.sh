#!/bin/bash
# Installs a guacd for each of three desktops. Run as root in this directory: install.sh docker|package
# Needs systemd, nftables, Docker or guacd 1.6, and a user "rport" that rportd runs as.
set -euo pipefail
cd "$(dirname "$0")"
kind=${1:?docker or package}
for port in 4831 4832 4833; do
  getent group "$port" >/dev/null || groupadd --system --gid "$port" "guacd-$port"
  getent passwd "$port" >/dev/null ||
    useradd --system --uid "$port" --gid "$port" --no-create-home --shell /usr/sbin/nologin "guacd-$port"
done
install -m 644 guacd-each.nft /etc/guacd.nft
install -m 755 guacd-restart /usr/local/sbin/
install -m 644 guacd-fence.service guacd-restart.socket guacd-restart@.service "$kind/guacd@.service" /etc/systemd/system/
install -D -m 644 nftables-guacd.conf /etc/systemd/system/nftables.service.d/guacd.conf
systemctl daemon-reload
systemctl enable guacd-fence guacd-restart.socket guacd@{4831,4832,4833}
systemctl restart guacd-fence guacd-restart.socket guacd@{4831,4832,4833}
