#!/usr/bin/env bash
# Tests opt/procy/bump.sh with a fake curl that answers like the GitHub API.
# Run: bash .github/scripts/test/bump-procy_test.sh
set -uo pipefail

HERE=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
SCRIPT="$HERE/../../../opt/procy/bump.sh"
# shellcheck source=SCRIPTDIR/lib.sh
. "$HERE/lib.sh"

# fake_curl TAG: curl prints a latest-release answer with TAG
fake_curl() {
  mkdir -p "$T/bin"
  cat >"$T/bin/curl" <<EOF
#!/bin/sh
echo "\$@" >>"$T/curl.log"
printf '{"tag_name": "%s", "name": "Release %s"}\n' "$1" "$1"
EOF
  chmod +x "$T/bin/curl"
}

t_latest() {
  echo 1.6.0 >"$T/VERSION"
  fake_curl 1.7.0
  PATH="$T/bin:$PATH" PROCY_VERSION_FILE="$T/VERSION" bash "$SCRIPT" >"$T/out" 2>&1 || fail "bump failed: $(cat "$T/out")"
  assert_eq 1.7.0 "$(cat "$T/VERSION")" "pin"
  grep -q 'releases/latest' "$T/curl.log" || fail "didn't ask for the latest release"
  grep -q '1.6.0 to 1.7.0' "$T/out" || fail "doesn't say what changed: $(cat "$T/out")"
}

t_same() {
  echo 1.7.0 >"$T/VERSION"
  fake_curl 1.7.0
  PATH="$T/bin:$PATH" PROCY_VERSION_FILE="$T/VERSION" bash "$SCRIPT" >"$T/out" 2>&1 || fail "bump failed"
  assert_eq 1.7.0 "$(cat "$T/VERSION")" "pin"
}

t_given() {
  echo 1.6.0 >"$T/VERSION"
  PROCY_VERSION_FILE="$T/VERSION" bash "$SCRIPT" 1.6.1 >"$T/out" 2>&1 || fail "bump failed"
  assert_eq 1.6.1 "$(cat "$T/VERSION")" "pin"
}

t_not_a_version() {
  echo 1.6.0 >"$T/VERSION"
  fake_curl 'nope; rm -rf /'
  if PATH="$T/bin:$PATH" PROCY_VERSION_FILE="$T/VERSION" bash "$SCRIPT" >"$T/out" 2>&1; then fail "took a bad tag"; fi
  assert_eq 1.6.0 "$(cat "$T/VERSION")" "pin unchanged"
}

t_no_downgrade() {
  echo 1.7.0 >"$T/VERSION"
  fake_curl 1.6.0
  if PATH="$T/bin:$PATH" PROCY_VERSION_FILE="$T/VERSION" bash "$SCRIPT" >"$T/out" 2>&1; then fail "moved the pin back"; fi
  assert_eq 1.7.0 "$(cat "$T/VERSION")" "pin unchanged"
}

run_tests t_latest t_same t_given t_not_a_version t_no_downgrade
