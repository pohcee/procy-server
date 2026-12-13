#!/usr/bin/env bash
# Posts a release announcement to Discord (an embed: highlights, whether devices need the client update, how to
# upgrade) through the webhook in DISCORD_RELEASE_WEBHOOK.
#
#   discord-release.sh <tag>
#
# Stable releases only: a pre-release tag (with a "-", e.g. 0.25.0-rc.1) is skipped. Highlights are the feat/fix/
# perf commits since the previous stable tag. Without DISCORD_RELEASE_WEBHOOK it prints the message and posts
# nothing (DRY_RUN=1 does the same with the webhook set).
set -euo pipefail

tag=${1:?usage: discord-release.sh <tag>}
repo=${GITHUB_REPOSITORY:-pohcee/procy-server}
site=${PROCY_SITE:-https://procy.sh}

if [[ $tag == *-* ]]; then
    echo "pre-release $tag: not announced"
    exit 0
fi

prev=$(git describe --tags --abbrev=0 --exclude '*-*' "$tag^" 2>/dev/null || true)
range=${prev:+$prev..}$tag

# Highlights: "feat(api): procy login (#30)" -> "Procy login (#30)"; features first, then fixes.
highlights=$(
    git log --no-merges --format=%s "$range" |
        grep -E '^(feat|fix|perf|security)(\([^)]*\))?!?: ' |
        sort -s -t: -k1,1 |
        sed -E 's/^(feat|fix|perf|security)(\([^)]*\))?!?: //' |
        awk '{ print toupper(substr($0, 1, 1)) substr($0, 2) }' || true
)
count=$(printf '%s' "$highlights" | grep -c . || true)
shown=$(printf '%s\n' "$highlights" | head -n 3 | sed '/^$/d; s/^/• /')
if [ "$count" -gt 3 ]; then
    shown+=$'\n'"…and $((count - 3)) more"
elif [ "$count" -eq 0 ]; then
    shown="Maintenance: documentation, tests and build changes."
fi

# The device client is built from client/ and cmd/rport/: any change there means a new client.
if [ -n "$prev" ] && git diff --quiet "$prev" "$tag" -- client cmd/rport; then
    devices="No client changes: devices can stay on their current version."
else
    devices="New client: run the built-in **Client update** library entry on your devices ([docs]($site/docs/automation/scripts/#library-entries))."
fi

release_url="https://github.com/$repo/releases/tag/$tag"
changes_url=${prev:+"https://github.com/$repo/compare/$prev...$tag"}
upgrade="**Hosted (procy.sh):** rolled out for you.
**Self-hosted:** install the new \`rportd\` from the [release]($release_url) and restart it; DEB/RPM packages are attached there too."

payload=$(jq -n \
    --arg title "Procy server $tag" \
    --arg url "$release_url" \
    --arg highlights "$shown" \
    --arg devices "$devices" \
    --arg upgrade "$upgrade" \
    --arg changes "${changes_url:-$release_url}" \
    --arg footer "${prev:+Changes since $prev}" \
    '{
        username: "Procy releases",
        embeds: [{
            title: $title,
            url: $url,
            color: 2450411,
            fields: [
                { name: "What'"'"'s new", value: ($highlights + "\n[All changes](" + $changes + ")") },
                { name: "Devices", value: $devices },
                { name: "Upgrade", value: $upgrade }
            ],
            footer: (if $footer == "" then null else { text: $footer } end)
        }]
    } | .embeds[0] |= with_entries(select(.value != null)) | {username, embeds}')

if [ -z "${DISCORD_RELEASE_WEBHOOK:-}" ] || [ -n "${DRY_RUN:-}" ]; then
    echo "not posted (DISCORD_RELEASE_WEBHOOK unset or DRY_RUN): the message would be:"
    printf '%s\n' "$payload"
    exit 0
fi

curl -fsS --retry 3 -H 'Content-Type: application/json' -d "$payload" "$DISCORD_RELEASE_WEBHOOK" >/dev/null
echo "announced $tag on Discord"
