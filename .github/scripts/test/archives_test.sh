#!/usr/bin/env bash
# Checks the client archives GoReleaser made in DIST (default dist):
#   goreleaser release --snapshot --clean && bash .github/scripts/test/archives_test.sh dist
# What old installers and updaters rely on must hold: rport and rport.example.conf by name, nothing removed. procy and
# VERSIONS are added where the pinned procy-cli release has a build for the target; procy_ archives are the same bytes.
set -uo pipefail

HERE=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
DIST=$(cd "${1:-dist}" && pwd)
PINNED=$(tr -d '[:space:]' <"$HERE/../../../opt/procy/VERSION")
# shellcheck source=SCRIPTDIR/lib.sh
. "$HERE/lib.sh"

# list ARCHIVE: its files, sorted, without folders
list() {
  case $1 in
    *.zip) unzip -Z1 "$1" | grep -v '/$' | sort ;;
    *) tar tzf "$1" | grep -v '/$' | sed 's|^\./||' | sort ;;
  esac
}
one() { # PATTERN: the one archive in DIST matching it
  # shellcheck disable=SC2206 # the pattern is meant to glob
  local m=("$DIST"/$1)
  [ ${#m[@]} -eq 1 ] && [ -f "${m[0]}" ] || fail "expected one $1, found: ${m[*]}"
  echo "${m[0]}"
}
TODAY="LICENSE
LICENSES/MIT-rport-openrport.txt
NOTICE
VERSIONS
rport
rport.example.conf"

t_linux_amd64() {
  a=$(one 'rport_*_linux_x86_64.tar.gz')
  assert_eq "LICENSE
LICENSES/MIT-rport-openrport.txt
LICENSES/procy/THIRD-PARTY.txt
NOTICE
VERSIONS
procy
rport
rport.example.conf" "$(list "$a")" "files of $a"
  (cd "$T" && tar xzf "$a" rport) || fail "tar xzf A rport failed"
  [ "$(ls "$T")" = rport ] || fail "tar xzf A rport extracted more: $(ls "$T")"
  (cd "$T" && tar xzf "$a" rport.example.conf) || fail "tar xzf A rport.example.conf failed"
  grep -qx "procy $PINNED" <<<"$(tar xzOf "$a" VERSIONS)" || fail "VERSIONS has no procy $PINNED"
  grep -qE '^rport [0-9]' <<<"$(tar xzOf "$a" VERSIONS)" || fail "VERSIONS has no rport line"
  [ "$(tar tvzf "$a" procy | cut -c1-10)" = "-rwxr-xr-x" ] || fail "procy isn't 0755"
  if [ "$(uname -sm)" = "Linux x86_64" ]; then
    (cd "$T" && tar xzf "$a" procy && ./procy version) >"$T/v" 2>&1 || fail "procy version failed: $(cat "$T/v")"
    grep -q "$PINNED" "$T/v" || fail "procy version doesn't print $PINNED: $(cat "$T/v")"
  fi
}

t_linux_arm64_has_procy() {
  grep -qx procy <<<"$(list "$(one 'rport_*_linux_arm64.tar.gz')")" || fail "no procy for linux arm64"
}

t_windows() {
  a=$(one 'rport_*_windows_x86_64.zip')
  grep -qx procy.exe <<<"$(list "$a")" || fail "no procy.exe in $a"
  grep -qx rport.exe <<<"$(list "$a")" || fail "no rport.exe in $a"
  grep -qx rport.example.conf <<<"$(list "$a")" || fail "no rport.example.conf in $a"
}

t_mips_unchanged() {
  for a in "$DIST"/rport_*_linux_mips*.tar.gz "$DIST"/rport_*_linux_s390x.tar.gz; do
    assert_eq "$TODAY" "$(list "$a")" "files of $(basename "$a")"
    assert_eq 1 "$(tar xzOf "$a" VERSIONS | wc -l | tr -d ' ')" "VERSIONS lines of $(basename "$a")"
  done
}

t_every_archive_consistent() {
  n=0
  for a in "$DIST"/rport_*.tar.gz "$DIST"/rport_*.zip; do
    case $(basename "$a") in rportd_*) continue ;; esac
    n=$((n + 1))
    files=$(list "$a")
    for f in rport rport.example.conf VERSIONS LICENSE NOTICE; do
      grep -qxE "$f(\.exe)?" <<<"$files" || fail "$(basename "$a") lacks $f"
    done
    case $a in *.zip) v=$(unzip -p "$a" VERSIONS) ;; *) v=$(tar xzOf "$a" VERSIONS) ;; esac
    if grep -qxE 'procy(\.exe)?' <<<"$files"; then
      grep -qx "procy $PINNED" <<<"$v" || fail "$(basename "$a") has procy, VERSIONS doesn't say so"
    else
      grep -q '^procy' <<<"$v" && fail "$(basename "$a") has no procy, VERSIONS names one"
    fi
    # the procy_ archive of the target: the same bytes
    p="$DIST/procy_${a##*/rport_}"
    [ -f "$p" ] || fail "no $(basename "$p")"
    cmp -s "$a" "$p" || fail "$(basename "$p") isn't the same bytes as $(basename "$a")"
  done
  [ "$n" -gt 20 ] || fail "only $n client archives"
}

t_checksums() {
  for a in "$DIST"/*.tar.gz "$DIST"/*.zip; do
    want=$(awk -v f="$(basename "$a")" '$2 == f {print $1}' "$DIST/checksums.txt")
    [ -n "$want" ] || fail "$(basename "$a") isn't in checksums.txt"
    assert_eq "$want" "$(sha256sum "$a" | awk '{print $1}')" "checksum of $(basename "$a")"
  done
}

run_tests t_linux_amd64 t_linux_arm64_has_procy t_windows t_mips_unchanged t_every_archive_consistent t_checksums
