#!/usr/bin/env bash
# Tests .github/scripts/publish-client-packages.sh with a fake gh (a folder of release files) and a fake gcloud
# (a folder as the bucket). Run: bash .github/scripts/test/publish_test.sh
set -uo pipefail

HERE=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
SCRIPT="$HERE/../publish-client-packages.sh"
# shellcheck source=SCRIPTDIR/lib.sh
. "$HERE/lib.sh"

LINUX="arm64 armv6 armv7 i386 x86_64"

# fakes: gh release download TAG -R REPO -D DIR -p PATTERN...; gcloud storage cat|cp
fakes() {
  mkdir -p "$T/bin" "$T/bucket" "$T/release"
  cat >"$T/bin/gh" <<'EOF'
#!/usr/bin/env bash
set -eu
shift 2 # release download
shift   # TAG
dir=. pats=()
while [ $# -gt 0 ]; do
  case $1 in -R) shift 2 ;; -D) dir=$2; shift 2 ;; -p) pats+=("$2"); shift 2 ;; *) exit 2 ;; esac
done
mkdir -p "$dir"; n=0
for p in "${pats[@]}"; do
  for f in "$FAKE_RELEASE"/$p; do [ -f "$f" ] && cp "$f" "$dir/" && n=$((n + 1)); done
done
[ "$n" -gt 0 ] || { echo "no assets match the file pattern" >&2; exit 1; }
EOF
  cat >"$T/bin/gcloud" <<'EOF'
#!/usr/bin/env bash
set -eu
[ "$1" = storage ] || exit 2
case $2 in
  cat) f="$FAKE_BUCKET/${3#gs://}"; [ -f "$f" ] && cat "$f" ;;
  cp)
    shift 2; files=()
    while [ $# -gt 0 ]; do case $1 in --*) shift ;; *) files+=("$1"); shift ;; esac; done
    dest="$FAKE_BUCKET/${files[-1]#gs://}"; unset 'files[-1]'
    mkdir -p "$dest"
    for f in "${files[@]}"; do cp "$f" "$dest/"; echo "cp $(basename "$f") ${dest#"$FAKE_BUCKET"/}" >>"$FAKE_BUCKET/../gcloud.log"; done ;;
  *) exit 2 ;;
esac
EOF
  chmod +x "$T/bin/gh" "$T/bin/gcloud"
}

# archive NAME [procy]: a client archive in the fake release, with procy in it if asked
archive() {
  local d="$T/src/$1" bin=rport
  mkdir -p "$d"
  [[ $1 == *windows* ]] && bin=rport.exe
  echo "$1" >"$d/$bin"; echo conf >"$d/rport.example.conf"
  if [ "${2:-}" = procy ]; then
    if [[ $1 == *windows* ]]; then echo p >"$d/procy.exe"; else echo p >"$d/procy"; fi
  fi
  case $1 in
    *.zip) (cd "$d" && zip -q -r "$T/release/$1" .) ;;
    *) tar czf "$T/release/$1" -C "$d" . ;;
  esac
}

# release VERSION with|without|partial: rport_ archives, and procy_ ones (same bytes) as GoReleaser makes them now
release() {
  local v=$1 mode=$2 a p
  for a in $LINUX; do
    p=procy
    { [ "$mode" = without ] || { [ "$mode" = partial ] && [ "$a" = armv7 ]; }; } && p=""
    archive "rport_${v}_linux_${a}.tar.gz" $p
    [ "$mode" = without ] || cp "$T/release/rport_${v}_linux_${a}.tar.gz" "$T/release/procy_${v}_linux_${a}.tar.gz"
  done
  p=procy; [ "$mode" = without ] && p=""
  archive "rport_${v}_windows_x86_64.zip" $p
  [ "$mode" = without ] || cp "$T/release/rport_${v}_windows_x86_64.zip" "$T/release/procy_${v}_windows_x86_64.zip"
  archive "rport_${v}_linux_mips_softfloat.tar.gz"
  (cd "$T/release" && sha256sum ./*.tar.gz ./*.zip | sed 's| \./| |' >checksums.txt)
}

publish() { # TAG
  PATH="$T/bin:$PATH" FAKE_RELEASE="$T/release" FAKE_BUCKET="$T/bucket" GITHUB_REF_NAME=$1 \
    GITHUB_REPOSITORY=pohcee/procy-server DEST=gs://b/downloads/rport bash "$SCRIPT" >"$T/out" 2>&1
}

t_with_procy() {
  fakes; release 1.2.3 with
  publish 1.2.3 || fail "publish failed: $(cat "$T/out")"
  for c in stable unstable; do
    d="$T/bucket/b/downloads/rport/$c"
    for a in $LINUX; do
      assert_file "$d/rport_linux_$a.tar.gz"
      assert_file "$d/procy_linux_$a.tar.gz"
      cmp -s "$d/rport_linux_$a.tar.gz" "$d/procy_linux_$a.tar.gz" || fail "procy_linux_$a differs"
    done
    assert_file "$d/rport_windows_x86_64.zip"
    assert_file "$d/procy_windows_x86_64.zip"
    assert_eq 12 "$(wc -l <"$d/SHA256SUMS" | tr -d ' ')" "SHA256SUMS lines in $c"
    (cd "$d" && sha256sum --check --strict --quiet SHA256SUMS) || fail "SHA256SUMS doesn't check in $c"
    assert_eq 1.2.3 "$(cat "$d/VERSION")" "VERSION in $c"
    [ ! -e "$d/rport_linux_mips_softfloat.tar.gz" ] || fail "mips published"
  done
}

t_order() {
  fakes; release 1.2.3 with
  publish 1.2.3 || fail "publish failed: $(cat "$T/out")"
  # per channel: every archive, then SHA256SUMS, then VERSION
  for c in stable unstable; do
    grep -E " b/downloads/rport/$c/?\$" "$T/gcloud.log" | awk '{print $2}' >"$T/order"
    assert_eq 14 "$(wc -l <"$T/order" | tr -d ' ')" "files copied to $c"
    assert_eq "SHA256SUMS
VERSION" "$(tail -n 2 "$T/order")" "last two copied to $c"
  done
}

t_old_release() {
  # an old tag, republished: no procy_ archives, no procy inside
  fakes; release 1.2.3 without
  publish 1.2.3 || fail "publish failed: $(cat "$T/out")"
  d="$T/bucket/b/downloads/rport/stable"
  assert_eq 6 "$(wc -l <"$d/SHA256SUMS" | tr -d ' ')" "SHA256SUMS lines"
  [ -z "$(find "$T/bucket" -name 'procy_*')" ] || fail "procy_ published for an old release"
  assert_eq 1.2.3 "$(cat "$d/VERSION")" "VERSION"
}

t_arch_without_procy() {
  # the pinned procy-cli has no build for armv7: its procy_ archive has no procy and isn't published
  fakes; release 1.2.3 partial
  publish 1.2.3 || fail "publish failed: $(cat "$T/out")"
  d="$T/bucket/b/downloads/rport/stable"
  [ ! -e "$d/procy_linux_armv7.tar.gz" ] || fail "procy_linux_armv7 published without procy"
  assert_file "$d/rport_linux_armv7.tar.gz"
  assert_eq 11 "$(wc -l <"$d/SHA256SUMS" | tr -d ' ')" "SHA256SUMS lines"
}

t_missing_rport_fails() {
  fakes; release 1.2.3 with
  rm "$T/release/rport_1.2.3_linux_armv6.tar.gz"
  if publish 1.2.3; then fail "published without rport_linux_armv6"; fi
  [ -z "$(find "$T/bucket" -type f)" ] || fail "something was published"
}

t_procy_not_same_bytes_fails() {
  fakes; release 1.2.3 with
  archive procy_1.2.3_linux_arm64.tar.gz procy # other bytes than the rport_ one
  (cd "$T/release" && sha256sum ./*.tar.gz ./*.zip | sed 's| \./| |' >checksums.txt)
  if publish 1.2.3; then fail "published a procy_ archive that isn't the rport_ one"; fi
}

t_prerelease_unstable_only() {
  fakes; release 1.2.4-rc.1 with
  publish 1.2.4-rc.1 || fail "publish failed: $(cat "$T/out")"
  [ ! -e "$T/bucket/b/downloads/rport/stable" ] || fail "a pre-release went to stable"
  assert_file "$T/bucket/b/downloads/rport/unstable/procy_linux_x86_64.tar.gz"
}

run_tests t_with_procy t_order t_old_release t_arch_without_procy t_missing_rport_fails t_procy_not_same_bytes_fails \
  t_prerelease_unstable_only
