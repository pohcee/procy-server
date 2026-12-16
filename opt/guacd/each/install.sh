#!/bin/bash
# Installs a guacd for each desktop, with a network of its own. Run as root in this directory:
#   install.sh docker|package [how many desktops at once; 3]
# Needs systemd 252 or later, nftables, iproute2, Docker (only to download the image) or guacd 1.6, and a user "rport"
# that rportd runs as. Safe to run again.
set -euo pipefail
cd "$(dirname "$0")"
kind=${1:?docker or package} count=${2:-3} image=${GUACD_IMAGE:-guacamole/guacd:1.6.0}
[[ $kind == docker || $kind == package ]] && [[ $count =~ ^[1-9][0-9]?$ ]] || { echo "install.sh docker|package [1-99]" >&2; exit 2; }
last=$((4830 + count)) ports=$(seq -s ' ' 4831 $((4830 + count)))
services=()
for port in $ports; do services+=("guacd@$port.service"); done
for user in guacd-relay $(printf 'guacd-%s ' $ports); do
  getent passwd "$user" >/dev/null || useradd --system --user-group --no-create-home --home-dir /nonexistent --shell /usr/sbin/nologin "$user"
done

install -d /etc/systemd/system/guacd@.service.d
rm -f /etc/systemd/system/guacd@.service.d/image.conf
if [ "$kind" = docker ]; then
  # The image is only unpacked, systemd runs it: Docker can't put a container into a network that is there already.
  docker pull -q "$image" >/dev/null
  rm -rf /opt/guacd.new && install -d /opt/guacd.new
  container=$(docker create "$image")
  docker export "$container" | tar -x -C /opt/guacd.new
  docker rm "$container" >/dev/null
  cat > /etc/systemd/system/guacd@.service.d/image.conf <<'UNIT'
[Service]
RootDirectory=/opt/guacd
MountAPIVFS=yes
Environment=LD_LIBRARY_PATH=/opt/guacamole/lib
ExecStart=
ExecStart=/opt/guacamole/sbin/guacd -f -b 127.0.0.1 -l %i -L warning
UNIT
fi

cat > /etc/guacd.nft <<NFT
#!/usr/sbin/nft -f
# Who may connect to the relays of guacd, and where those may. guacd itself is in network namespaces of its own, without
# any network. If one ever runs outside, it gets nowhere. rportd runs as the user "rport".
table inet guacd_each
delete table inet guacd_each
table inet guacd_each {
  set guacd { type uid; elements = { $(printf 'guacd-%s, ' $ports) } }
  chain output {
    type filter hook output priority filter; policy accept;
    meta skuid @guacd counter reject
    meta skuid "guacd-relay" ct state new jump relay
    oifname "lo" tcp dport 24831-2$last ct state new meta skuid != "guacd-relay" counter reject with tcp reset
    oifname "lo" tcp dport 4831-$last ct state new meta skuid != "rport" counter reject with tcp reset
  }
  chain relay {
    oifname "lo" ip daddr 127.0.0.1 tcp dport 24831-2$last accept
    counter reject
  }
}
NFT
echo "$ports" > /etc/guacd.ports
install -m 755 guacd-restart /usr/local/sbin/
install -m 644 ./*.service ./*.socket /etc/systemd/system/
install -D -m 644 nftables-guacd.conf /etc/systemd/system/nftables.service.d/guacd.conf

systemctl daemon-reload
# rportd can ask for restarts again at the end: they would get in the way here
systemctl stop guacd-restart.socket 'guacd-restart@*.service'
systemctl stop guacd-fence.service 'guacd-net@*.service'
if [ "$kind" = docker ]; then
  rm -rf /opt/guacd
  mv /opt/guacd.new /opt/guacd
fi
# fewer than before: the others go
for port in /etc/systemd/system/multi-user.target.wants/guacd@*.service; do
  port=${port##*@} port=${port%.service}
  case " $ports " in *" $port "*) ;; *) systemctl disable "guacd@$port.service" 2>/dev/null || true ;; esac
done
systemctl enable guacd-fence.service guacd-restart.socket "${services[@]}"
systemctl start "${services[@]}" guacd-restart.socket
echo "rportd.conf: guacd_address = \"127.0.0.1:4831-$last\", bridge_ports = \"24831-2$last\""
