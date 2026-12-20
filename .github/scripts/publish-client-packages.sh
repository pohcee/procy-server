#!/usr/bin/env bash
# Publishes a release's client archives to the downloads site, where the install and update scripts fetch them:
#   <DEST>/<channel>/rport_linux_<arch>.tar.gz, rport_windows_x86_64.zip, SHA256SUMS, VERSION
# and, where the archive carries procy, the same bytes as procy_linux_<arch>.tar.gz and procy_windows_x86_64.zip
# (the name people look for). A release from before procy, or an arch without a procy build, publishes as before.
# A release (1.2.3) goes to stable and unstable, a pre-release (1.2.3-rc.1) to unstable only. A channel that
# already has a newer version is left alone, so re-running an older tag can't downgrade it.
# Needs: gh (GH_TOKEN), gcloud authenticated for DEST, GITHUB_REF_NAME (the tag), DEST (gs://.../downloads/rport).
set -euo pipefail

TAG=${GITHUB_REF_NAME:?}
DEST=${DEST:?}
if ! [[ $TAG =~ ^v?([0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z.-]+)?)$ ]]; then
  echo "::notice::$TAG is not a version tag, nothing to publish"
  exit 0
fi
VERSION=${BASH_REMATCH[1]}
CHANNELS="unstable"
[[ $VERSION == *-* ]] || CHANNELS="stable unstable"

WORK=$(mktemp -d)
trap 'rm -rf "$WORK"' EXIT
cd "$WORK"

LINUX_ARCHS="arm64 armv6 armv7 i386 x86_64"
# published name -> file of the release
declare -A FROM=([rport_windows_x86_64.zip]="rport_${VERSION}_windows_x86_64.zip")
for a in $LINUX_ARCHS; do FROM[rport_linux_${a}.tar.gz]="rport_${VERSION}_linux_${a}.tar.gz"; done
patterns=(-p checksums.txt)
for n in "${!FROM[@]}"; do patterns+=(-p "${FROM[$n]}" -p "procy_${FROM[$n]#rport_}"); done
gh release download "$TAG" -R "$GITHUB_REPOSITORY" -D dl "${patterns[@]}"
(cd dl && sha256sum --check --ignore-missing --strict checksums.txt)

# has_procy ARCHIVE: procy (procy.exe) is in it
has_procy() {
  case $1 in
    *.zip) grep -qxE '(\./)?procy\.exe' <<<"$(unzip -Z1 "$1")" ;;
    *) grep -qxE '(\./)?procy' <<<"$(tar tzf "$1")" ;;
  esac
}

mkdir pub
for n in "${!FROM[@]}"; do
  f=dl/${FROM[$n]}
  [ -f "$f" ] || { echo "::error::$TAG has no ${FROM[$n]}"; exit 1; }
  grep -q " \*\?${FROM[$n]}\$" dl/checksums.txt || { echo "::error::${FROM[$n]} isn't in checksums.txt"; exit 1; }
  cp "$f" "pub/$n"
  p=dl/procy_${FROM[$n]#rport_}
  if [ -f "$p" ] && has_procy "$f"; then
    cmp -s "$f" "$p" || { echo "::error::$(basename "$p") isn't the same bytes as ${FROM[$n]}"; exit 1; }
    cp "$p" "pub/procy_${n#rport_}"
  fi
done
(cd pub && shopt -s nullglob && sha256sum rport_* procy_* > SHA256SUMS)
printf '%s\n' "$VERSION" > pub/VERSION
cat pub/SHA256SUMS

# newer A B: A is a newer version than B. Semver order: 1.2.3 is newer than 1.2.3-rc.1, which sort -V gets wrong.
newer() {
  local a=${1%%-*} b=${2%%-*}
  if [ "$a" != "$b" ]; then
    [ "$(printf '%s\n%s\n' "$a" "$b" | sort -V | tail -n1)" = "$a" ]
  elif [[ $1 != *-* ]]; then
    [[ $2 == *-* ]]
  elif [[ $2 != *-* ]]; then
    false
  else
    [ "$(printf '%s\n%s\n' "$1" "$2" | sort -V | tail -n1)" = "$1" ] && [ "$1" != "$2" ]
  fi
}

for c in $CHANNELS; do
  current=$(gcloud storage cat "$DEST/$c/VERSION" 2>/dev/null | tr -d '[:space:]' || true)
  if [ -n "$current" ] && newer "$current" "$VERSION"; then
    echo "::warning::$c already has $current, newer than $VERSION: left alone"
    continue
  fi
  # Archives first, then SHA256SUMS, then VERSION: a script that reads the new VERSION finds the new files.
  # Fixed names whose content changes in place: no hour-long public cache.
  gcloud storage cp pub/*.tar.gz pub/*.zip "$DEST/$c/" --cache-control="no-cache"
  gcloud storage cp pub/SHA256SUMS "$DEST/$c/" --cache-control="no-cache"
  gcloud storage cp pub/VERSION "$DEST/$c/" --cache-control="no-cache"
  echo "published $VERSION to $c (was ${current:-none})"
done
