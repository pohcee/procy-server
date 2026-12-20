#!/usr/bin/env bash
# Builds the deb and rpm packages with deb-build.sh and rpm-build.sh in containers, from dist/ and dist-procy/ of a
# GoReleaser run, and checks them:
#   goreleaser release --snapshot --clean && bash .github/scripts/test/packages_test.sh
# - the amd64 packages have /usr/bin/procy (0755 root); an arch without a procy build gets a package without it
# - upgrading from the released package (PREV_VERSION, default the latest stable tag, not one of share/'s modules) keeps a changed
#   /etc/rport/rport.conf and brings this build's /usr/bin/procy (packages before 0.33.0 had none); removing the package
#   removes it
# - lintian and rpmlint run as in the release (the build scripts fail on their errors)
# Needs docker and network (distribution packages, the released packages from GitHub).
set -uo pipefail

HERE=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
ROOT=$(cd "$HERE/../../.." && pwd)
# shellcheck source=SCRIPTDIR/lib.sh
. "$HERE/lib.sh"

PREV_VERSION=${PREV_VERSION:-$(git -C "$ROOT" describe --tags --abbrev=0 --exclude '*-*' --exclude 'share/*')}
REL=https://github.com/pohcee/procy-server/releases/download/$PREV_VERSION
[ -x "$ROOT/dist/rport_linux_amd64_v1/rport" ] || { echo "no dist/: run goreleaser release --snapshot --clean first"; exit 1; }

# The files the build scripts read, copied into the container's /work (the scripts write there, as root).
COPY='mkdir -p /work && cd /src && cp -r --parents rport.example.conf opt/systemd .github/scripts dist-procy \
  dist/rport_linux_amd64_v1 dist/rport_linux_arm_7 /work/ && cd /work'

t_deb() {
  docker run --rm -i -v "$ROOT:/src:ro" -e REL="$REL" -e PREV_VERSION="$PREV_VERSION" debian:12 bash -s >"$T/log" 2>&1 <<EOF || fail "$(tail -n 30 "$T/log")"
set -euxo pipefail
export DEBIAN_FRONTEND=noninteractive
apt-get update -qq && apt-get install -y -qq curl ca-certificates sudo >/dev/null
# no systemd in the container; sudo only for the package dependency
printf '#!/bin/sh\nexec "\$@"\n' >/usr/local/bin/sudo
printf '#!/bin/sh\nexit 0\n' >/usr/local/bin/systemctl
printf '#!/bin/sh\nexit 0\n' >/usr/local/bin/deb-systemd-invoke
chmod +x /usr/local/bin/*
$COPY
export GITHUB_REF_NAME=99.0.0-test.1
bash .github/scripts/deb-build.sh amd64_v1
DEB=/work/rport_99.0.0~test.1_amd64.deb
dpkg-deb -c \$DEB | grep -E '^-rwxr-xr-x root/root .* \./usr/bin/procy$'
dpkg-deb -c \$DEB | grep -E '^-rwxr-xr-x root/root .* \./usr/bin/rport$'

if [ -d dist-procy/linux_arm_7 ]; then echo "arm_7 has a procy build, can't check a package without"; else
  bash .github/scripts/deb-build.sh arm_7
  ! dpkg-deb -c /work/rport_99.0.0~test.1_armhf.deb | grep -q 'usr/bin/procy'
  dpkg-deb -c /work/rport_99.0.0~test.1_armhf.deb | grep -q './usr/bin/rport$'
fi

curl -fsSL -o /tmp/old.deb "\$REL/rport_\${PREV_VERSION}_amd64.deb"
dpkg -i /tmp/old.deb
echo '# changed by hand' >>/etc/rport/rport.conf
dpkg -i --force-confdef --force-confold \$DEB
grep -q '^# changed by hand' /etc/rport/rport.conf
test -x /usr/bin/procy && test "\$(stat -c '%a %U %G' /usr/bin/procy)" = "755 root root"
sum=\$(sha256sum <dist-procy/linux_amd64/procy) && test "\$(sha256sum </usr/bin/procy)" = "\$sum"
dpkg -s rport | grep -q '^Version: 99.0.0~test.1'
id rport
dpkg -r rport
test ! -e /usr/bin/procy && test ! -e /usr/bin/rport
grep -q '^# changed by hand' /etc/rport/rport.conf
echo DEB-OK
EOF
  grep -q DEB-OK "$T/log" || fail "no DEB-OK"
}

t_rpm() {
  docker run --rm -i -v "$ROOT:/src:ro" -e REL="$REL" -e PREV_VERSION="$PREV_VERSION" rockylinux:9 bash -s >"$T/log" 2>&1 <<EOF || fail "$(tail -n 30 "$T/log")"
set -euxo pipefail
$COPY
export GITHUB_REF_NAME=99.0.0-test.1
bash .github/scripts/rpm-build.sh amd64_v1
RPM=/work/rport-99.0.0~test.1-1.x86_64.rpm
rpm -qlvp \$RPM | grep -E '^-rwxr-xr-x .* root +root .* /usr/bin/procy$'
rpm -e rport 2>/dev/null || true

curl -fsSL -o /tmp/old.rpm "\$REL/rport-\${PREV_VERSION}-1.x86_64.rpm"
rpm -i /tmp/old.rpm
echo '# changed by hand' >>/etc/rport/rport.conf
rpm -U \$RPM
grep -q '^# changed by hand' /etc/rport/rport.conf
test -x /usr/bin/procy && test "\$(stat -c '%a %U %G' /usr/bin/procy)" = "755 root root"
# rpmbuild strips programs, so procy differs from dist-procy's: the installed files are compared with the package
test -z "\$(rpm -V rport | grep /usr/bin/)"
rpm -e rport
test ! -e /usr/bin/procy && test ! -e /usr/bin/rport
echo RPM-OK
EOF
  grep -q RPM-OK "$T/log" || fail "no RPM-OK"
}

run_tests t_deb t_rpm
