#!/usr/bin/env bash
# The pinned procy (procy-cli's Go program) for the client archives, the packages and the MSI.
#
#   fetch-procy.sh OUTDIR
#     Reads the pin, opt/procy/VERSION, downloads the procy of each target from that procy-cli release, checks every
#     file against opt/procy/checksums.txt (committed with the pin by opt/procy/bump.sh, so a release whose files
#     are changed later fails here) and writes
#       OUTDIR/<goos>_<goarch>[_<goarm>]/procy[.exe]          (0755)
#       OUTDIR/<target>/LICENSES/procy/THIRD-PARTY.txt
#       OUTDIR/LICENSES/procy/THIRD-PARTY.txt
#       OUTDIR/VERSION                                        (the pinned version)
#     A file missing for a target the release should have is an error; a target not in the list gets nothing.
#
#   fetch-procy.sh versions OUTDIR TARGET RPORT_VERSION
#     Writes OUTDIR/TARGET/VERSIONS: "rport <ver>", and "procy <ver>" when OUTDIR/TARGET has a procy. GoReleaser
#     runs it after each rport build, so every client archive gets a VERSIONS file.
#
# Environment: PROCY_FETCH_FROM, a folder with the release files instead of GitHub (tests); PROCY_TARGETS, the
# targets to fetch (default all); PROCY_VERSION_FILE, the pin (default opt/procy/VERSION; checksums.txt is beside it);
# PROCY_CLI_REPO.
set -euo pipefail

ROOT=$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)

# target -> file name in a procy-cli release from P8 on, and in older ones (procy-cli <= 1.6.0, three targets)
declare -A NEW_NAME=(
  [linux_amd64]=procy-linux-amd64 [linux_arm64]=procy-linux-arm64 [linux_arm_6]=procy-linux-armv6
  [linux_arm_7]=procy-linux-armv7 [linux_386]=procy-linux-386 [windows_amd64]=procy-windows-amd64.exe
  [darwin_amd64]=procy-darwin-amd64 [darwin_arm64]=procy-darwin-arm64
  [freebsd_amd64]=procy-freebsd-amd64 [freebsd_arm64]=procy-freebsd-arm64
)
declare -A OLD_NAME=(
  [linux_amd64]=procy-drive-linux-amd64 [linux_arm64]=procy-drive-linux-arm64
  [windows_amd64]=procy-windows-amd64.exe
)
ALL_TARGETS="linux_amd64 linux_arm64 linux_arm_6 linux_arm_7 linux_386 windows_amd64 darwin_amd64 darwin_arm64
freebsd_amd64 freebsd_arm64"

die() { echo "fetch-procy: $*" >&2; exit 1; }

if [ "${1:-}" = versions ]; then
  [ $# -eq 4 ] || die "usage: fetch-procy.sh versions OUTDIR TARGET RPORT_VERSION"
  out=$2 target=$3 rport=$4
  mkdir -p "$out/$target"
  {
    echo "rport $rport"
    if [ -f "$out/$target/procy" ] || [ -f "$out/$target/procy.exe" ]; then echo "procy $(cat "$out/VERSION")"; fi
  } >"$out/$target/VERSIONS"
  exit 0
fi

[ $# -eq 1 ] || die "usage: fetch-procy.sh OUTDIR | fetch-procy.sh versions OUTDIR TARGET RPORT_VERSION"
OUT=$1
VERSION_FILE=${PROCY_VERSION_FILE:-$ROOT/opt/procy/VERSION}
VERSION=$(tr -d '[:space:]' <"$VERSION_FILE")
[[ $VERSION =~ ^[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z.-]+)?$ ]] || die "the pin isn't a version: $VERSION"
REPO=${PROCY_CLI_REPO:-pohcee/procy-cli}
TARGETS=${PROCY_TARGETS:-$ALL_TARGETS}

WORK=$(mktemp -d)
trap 'rm -rf "$WORK"' EXIT

# get FILE: the release file into $WORK
get() {
  if [ -n "${PROCY_FETCH_FROM:-}" ]; then
    [ -f "$PROCY_FETCH_FROM/$1" ] || return 1
    cp "$PROCY_FETCH_FROM/$1" "$WORK/$1"
  else
    curl -fsSL --retry 3 -o "$WORK/$1" "https://github.com/$REPO/releases/download/$VERSION/$1"
  fi
}
# check FILE: against the committed checksums.txt
check() {
  local want got
  want=$(awk -v f="$1" '$2 == f || $2 == "*" f {print $1}' "$WORK/checksums.txt")
  [ -n "$want" ] || die "$1 isn't in opt/procy/checksums.txt of procy-cli $VERSION"
  got=$(sha256sum "$WORK/$1" | awk '{print $1}')
  [ "$want" = "$got" ] || die "checksum mismatch for $1 of procy-cli $VERSION (expected $want, got $got)"
}

# a checkout on Windows may have CRLF line ends
tr -d '\r' <"$(dirname "$VERSION_FILE")/checksums.txt" >"$WORK/checksums.txt" || die "no checksums.txt beside $VERSION_FILE"
[ "$(head -n 1 "$WORK/checksums.txt")" = "# procy-cli $VERSION" ] ||
  die "opt/procy/checksums.txt isn't for procy-cli $VERSION: move the pin with opt/procy/bump.sh"
# A release from P8 on names its files procy-<os>-<arch>; before, only three targets existed, under other names.
if grep -qE '[[:space:]]\*?procy-linux-amd64$' "$WORK/checksums.txt"; then
  names=NEW_NAME
else
  names=OLD_NAME
  echo "fetch-procy: procy-cli $VERSION has the old file names: procy only for ${!OLD_NAME[*]}" >&2
fi
declare -n NAME=$names

get THIRD-PARTY.txt || die "no THIRD-PARTY.txt in procy-cli $VERSION"
check THIRD-PARTY.txt
mkdir -p "$OUT/LICENSES/procy"
cp "$WORK/THIRD-PARTY.txt" "$OUT/LICENSES/procy/THIRD-PARTY.txt"

for t in $TARGETS; do
  [ -n "${NEW_NAME[$t]:-}" ] || die "not a procy target: $t"
  f=${NAME[$t]:-}
  [ -n "$f" ] || continue # this release has no build for the target
  get "$f" || die "$f is missing in procy-cli $VERSION"
  check "$f"
  bin=procy
  [[ $t == windows_* ]] && bin=procy.exe
  mkdir -p "$OUT/$t/LICENSES/procy"
  install -m 0755 "$WORK/$f" "$OUT/$t/$bin"
  cp "$WORK/THIRD-PARTY.txt" "$OUT/$t/LICENSES/procy/THIRD-PARTY.txt"
  echo "procy $VERSION for $t: $f"
done
printf '%s\n' "$VERSION" >"$OUT/VERSION"
