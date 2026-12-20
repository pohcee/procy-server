#!/usr/bin/env bash
# fetch.sh VERSION DIR: downloads the released rport and rportd (Linux x86_64) of VERSION into DIR, checks them
# against the release's checksums.txt and unpacks them to DIR/rport and DIR/rportd. "latest" is the latest release.
# Uses gh when it is there (also for a private repository), else curl.
set -euo pipefail
version=${1:?usage: fetch.sh VERSION DIR}
dir=${2:?usage: fetch.sh VERSION DIR}
repo=${PROCY_SERVER_REPO:-pohcee/procy-server}
mkdir -p "$dir"
cd "$dir"
if [ "$version" = latest ]; then
  if command -v gh >/dev/null; then
    version=$(gh release view -R "$repo" --json tagName -q .tagName)
  else
    version=$(curl -fsSL "https://api.github.com/repos/$repo/releases/latest" | sed -n 's/.*"tag_name": *"\([^"]*\)".*/\1/p')
  fi
fi
files=("rport_${version}_linux_x86_64.tar.gz" "rportd_${version}_linux_x86_64.tar.gz" checksums.txt)
for f in "${files[@]}"; do
  [ -s "$f" ] && continue
  if command -v gh >/dev/null; then
    gh release download "$version" -R "$repo" -p "$f" --clobber
  else
    curl -fsSLo "$f" "https://github.com/$repo/releases/download/$version/$f"
  fi
done
grep -E " (rport|rportd)_${version}_linux_x86_64\.tar\.gz\$" checksums.txt | sha256sum -c -
tar -xzf "rport_${version}_linux_x86_64.tar.gz" rport
tar -xzf "rportd_${version}_linux_x86_64.tar.gz" rportd
echo "$version" > version
echo "rport and rportd $version in $dir"
