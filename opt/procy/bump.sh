#!/usr/bin/env bash
# Moves the procy pin (opt/procy/VERSION) to the latest procy-cli release, or to the version given.
# Run it before tagging each server release, and commit the change with the release:
#   opt/procy/bump.sh            # latest procy-cli release (not pre-releases)
#   opt/procy/bump.sh 1.7.0      # a given one
# It never moves the pin back. Environment: PROCY_VERSION_FILE (default opt/procy/VERSION), PROCY_CLI_REPO, GH_TOKEN.
set -euo pipefail

FILE=${PROCY_VERSION_FILE:-$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)/VERSION}
REPO=${PROCY_CLI_REPO:-pohcee/procy-cli}
die() { echo "bump: $*" >&2; exit 1; }

if [ $# -ge 1 ]; then
  new=$1
else
  auth=()
  [ -z "${GH_TOKEN:-}" ] || auth=(-H "Authorization: Bearer $GH_TOKEN")
  new=$(curl -fsSL "${auth[@]}" -H "Accept: application/vnd.github+json" \
    "https://api.github.com/repos/$REPO/releases/latest" | sed -n 's/.*"tag_name": *"\([^"]*\)".*/\1/p' | head -n1)
  [ -n "$new" ] || die "no latest release of $REPO"
fi
new=${new#v}
[[ $new =~ ^[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z.-]+)?$ ]] || die "not a version: $new"
old=$(tr -d '[:space:]' <"$FILE")

if [ "$old" = "$new" ]; then
  echo "procy pin stays at $old"
  exit 0
fi
# sort -V puts 1.7.0-rc.1 after 1.7.0; the pin follows releases, so compare the release parts first
if [ "$(printf '%s\n%s\n' "${old%%-*}" "${new%%-*}" | sort -V | tail -n1)" != "${new%%-*}" ]; then
  die "$new is older than the pin $old"
fi
printf '%s\n' "$new" >"$FILE"
echo "procy pin: $old to $new"
