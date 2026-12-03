#!/usr/bin/env bash
# Publishes a release's client archives to the downloads site, where the install and update scripts fetch them:
#   <DEST>/<channel>/rport_linux_<arch>.tar.gz, rport_windows_x86_64.zip, SHA256SUMS, VERSION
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
patterns=(-p checksums.txt -p "rport_${VERSION}_windows_x86_64.zip")
for a in $LINUX_ARCHS; do patterns+=(-p "rport_${VERSION}_linux_${a}.tar.gz"); done
gh release download "$TAG" -R "$GITHUB_REPOSITORY" -D dl "${patterns[@]}"
(cd dl && sha256sum --check --ignore-missing --strict checksums.txt)
test "$(ls dl | wc -l)" -eq 7 # checksums.txt + 5 Linux + 1 Windows

mkdir pub
for a in $LINUX_ARCHS; do cp "dl/rport_${VERSION}_linux_${a}.tar.gz" "pub/rport_linux_${a}.tar.gz"; done
cp "dl/rport_${VERSION}_windows_x86_64.zip" pub/rport_windows_x86_64.zip
(cd pub && sha256sum rport_* > SHA256SUMS)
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
  gcloud storage cp pub/rport_* "$DEST/$c/" --cache-control="no-cache"
  gcloud storage cp pub/SHA256SUMS "$DEST/$c/" --cache-control="no-cache"
  gcloud storage cp pub/VERSION "$DEST/$c/" --cache-control="no-cache"
  echo "published $VERSION to $c (was ${current:-none})"
done
