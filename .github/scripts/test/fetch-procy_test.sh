#!/usr/bin/env bash
# Tests .github/scripts/fetch-procy.sh against the fake procy-cli release in fixtures/procy-release.
# Run: bash .github/scripts/test/fetch-procy_test.sh
set -uo pipefail

HERE=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
SCRIPT="$HERE/../fetch-procy.sh"
FIXTURE="$HERE/fixtures/procy-release"
# shellcheck source=SCRIPTDIR/lib.sh
. "$HERE/lib.sh"

PINNED=$(tr -d '[:space:]' <"$HERE/../../../opt/procy/VERSION")
NEW_TARGETS="linux_amd64 linux_arm64 linux_arm_6 linux_arm_7 linux_386 windows_amd64 darwin_amd64 darwin_arm64 freebsd_amd64 freebsd_arm64"

# release DIR: a copy of the fixture release to change, and the pin with its checksums in $T/pin
release() { mkdir -p "$1" && cp "$FIXTURE"/* "$1/" && pin "$1"; }
# pin DIR: pins what DIR holds now, as bump.sh does
pin() {
  mkdir -p "$T/pin"
  export PROCY_VERSION_FILE="$T/pin/VERSION"
  echo "$PINNED" >"$T/pin/VERSION"
  { echo "# procy-cli $PINNED"; (cd "$1" && sha256sum procy-* THIRD-PARTY.txt); } >"$T/pin/checksums.txt"
}

t_every_target() {
  release "$T/rel"
  PROCY_FETCH_FROM="$T/rel" bash "$SCRIPT" "$T/out" >"$T/log" 2>&1 || fail "fetch failed: $(cat "$T/log")"
  for t in $NEW_TARGETS; do
    f=procy; [[ $t == windows_* ]] && f=procy.exe
    assert_file "$T/out/$t/$f"
    [ -x "$T/out/$t/$f" ] || fail "$t/$f is not executable"
    assert_file "$T/out/$t/LICENSES/procy/THIRD-PARTY.txt"
  done
  cmp -s "$T/out/linux_arm_6/procy" "$T/rel/procy-linux-armv6" || fail "linux_arm_6 has the wrong file"
  cmp -s "$T/out/windows_amd64/procy.exe" "$T/rel/procy-windows-amd64.exe" || fail "windows has the wrong file"
  assert_file "$T/out/LICENSES/procy/THIRD-PARTY.txt"
  assert_eq "$PINNED" "$(cat "$T/out/VERSION")" "VERSION is the pin"
}

t_changed_byte_fails() {
  release "$T/rel"
  printf 'x' >>"$T/rel/procy-linux-arm64"
  if PROCY_FETCH_FROM="$T/rel" bash "$SCRIPT" "$T/out" >"$T/log" 2>&1; then fail "a changed file passed"; fi
  grep -qi checksum "$T/log" || fail "no word of the checksum: $(cat "$T/log")"
}

t_replaced_release_fails() {
  # the release's files and its own checksums.txt changed after the pin was committed
  release "$T/rel"
  printf 'x' >>"$T/rel/procy-linux-arm64"
  (cd "$T/rel" && sha256sum procy-* THIRD-PARTY.txt >checksums.txt)
  if PROCY_FETCH_FROM="$T/rel" bash "$SCRIPT" "$T/out" >"$T/log" 2>&1; then fail "a replaced release passed"; fi
  grep -q 'checksum mismatch for procy-linux-arm64' "$T/log" || fail "another error: $(cat "$T/log")"
}

t_checksums_of_another_version_fail() {
  release "$T/rel"
  echo 99.0.0 >"$T/pin/VERSION"
  if PROCY_FETCH_FROM="$T/rel" bash "$SCRIPT" "$T/out" >"$T/log" 2>&1; then fail "checksums of another version passed"; fi
  grep -q bump.sh "$T/log" || fail "doesn't say what to do: $(cat "$T/log")"
}

t_crlf() {
  release "$T/rel"
  sed -i 's/$/\r/' "$T/pin/checksums.txt"
  PROCY_FETCH_FROM="$T/rel" bash "$SCRIPT" "$T/out" >"$T/log" 2>&1 || fail "CRLF checksums failed: $(cat "$T/log")"
}

t_committed_pin() {
  assert_eq "# procy-cli $PINNED" "$(head -n 1 "$HERE/../../../opt/procy/checksums.txt")" "opt/procy/checksums.txt is the pin's"
}

t_missing_target_fails() {
  release "$T/rel"
  rm "$T/rel/procy-darwin-arm64"
  pin "$T/rel"
  if PROCY_FETCH_FROM="$T/rel" bash "$SCRIPT" "$T/out" >"$T/log" 2>&1; then fail "a missing target passed"; fi
  grep -q darwin-arm64 "$T/log" || fail "the missing file isn't named: $(cat "$T/log")"
}

t_old_names() {
  # A release from before P8 (procy-cli <= 1.6.0): procy-drive-linux-*, procy-windows-*.exe, nothing else.
  mkdir -p "$T/rel"
  cp "$FIXTURE/procy-linux-amd64" "$T/rel/procy-drive-linux-amd64"
  cp "$FIXTURE/procy-linux-arm64" "$T/rel/procy-drive-linux-arm64"
  cp "$FIXTURE/procy-windows-amd64.exe" "$FIXTURE/THIRD-PARTY.txt" "$T/rel/"
  pin "$T/rel"
  PROCY_FETCH_FROM="$T/rel" bash "$SCRIPT" "$T/out" >"$T/log" 2>&1 || fail "old names failed: $(cat "$T/log")"
  cmp -s "$T/out/linux_amd64/procy" "$T/rel/procy-drive-linux-amd64" || fail "linux_amd64 from procy-drive-linux-amd64"
  cmp -s "$T/out/linux_arm64/procy" "$T/rel/procy-drive-linux-arm64" || fail "linux_arm64 from procy-drive-linux-arm64"
  assert_file "$T/out/windows_amd64/procy.exe"
  for t in linux_arm_6 linux_arm_7 linux_386 darwin_amd64 freebsd_amd64; do
    [ ! -e "$T/out/$t" ] || fail "$t has a procy in an old-name release"
  done
}

t_old_names_missing_fails() {
  mkdir -p "$T/rel"
  cp "$FIXTURE/procy-linux-amd64" "$T/rel/procy-drive-linux-amd64"
  cp "$FIXTURE/procy-windows-amd64.exe" "$FIXTURE/THIRD-PARTY.txt" "$T/rel/"
  pin "$T/rel"
  if PROCY_FETCH_FROM="$T/rel" bash "$SCRIPT" "$T/out" >"$T/log" 2>&1; then fail "a missing old-name target passed"; fi
}

t_mips_gets_nothing() {
  release "$T/rel"
  PROCY_FETCH_FROM="$T/rel" bash "$SCRIPT" "$T/out" >"$T/log" 2>&1 || fail "fetch failed"
  [ -z "$(find "$T/out" -path '*mips*')" ] || fail "mips got something"
  bash "$SCRIPT" versions "$T/out" linux_mips_hardfloat 0.31.0 || fail "versions for mips failed"
  assert_eq "rport 0.31.0" "$(cat "$T/out/linux_mips_hardfloat/VERSIONS")" "mips VERSIONS"
  [ ! -e "$T/out/linux_mips_hardfloat/procy" ] || fail "mips got a procy"
}

t_versions() {
  release "$T/rel"
  PROCY_FETCH_FROM="$T/rel" bash "$SCRIPT" "$T/out" >"$T/log" 2>&1 || fail "fetch failed"
  bash "$SCRIPT" versions "$T/out" linux_amd64 0.31.0 || fail "versions failed"
  assert_eq "rport 0.31.0
procy $PINNED" "$(cat "$T/out/linux_amd64/VERSIONS")" "linux_amd64 VERSIONS"
  bash "$SCRIPT" versions "$T/out" windows_amd64 0.31.0 || fail "versions failed"
  grep -qx "procy $PINNED" "$T/out/windows_amd64/VERSIONS" || fail "windows VERSIONS"
}

t_only_some_targets() {
  release "$T/rel"
  PROCY_TARGETS=windows_amd64 PROCY_FETCH_FROM="$T/rel" bash "$SCRIPT" "$T/out" >"$T/log" 2>&1 || fail "fetch failed"
  assert_file "$T/out/windows_amd64/procy.exe"
  [ ! -e "$T/out/linux_amd64" ] || fail "fetched a target not asked for"
}

t_bad_pin_fails() {
  release "$T/rel"
  echo '1.6.0; rm -rf /' >"$T/VERSION"
  if PROCY_VERSION_FILE="$T/VERSION" PROCY_FETCH_FROM="$T/rel" bash "$SCRIPT" "$T/out" >"$T/log" 2>&1; then
    fail "a pin that isn't a version passed"
  fi
}

run_tests t_every_target t_changed_byte_fails t_replaced_release_fails t_checksums_of_another_version_fail t_crlf t_committed_pin t_missing_target_fails t_old_names t_old_names_missing_fails \
  t_mips_gets_nothing t_versions t_only_some_targets t_bad_pin_fails
