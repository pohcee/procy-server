#!/bin/sh
# Procy server switch: points the client at the server's connect URLs ([server] url), checks it reconnects
# and restores the previous rport.conf otherwise; result /var/lib/rport-update/status.json
set -e
url="{{server_url}}/pairing/update"
dir=$(mktemp -d)
trap 'rm -rf "$dir"' EXIT
script="$dir/rport-update.sh"

# One try to fetch the update script. Sets rc (0 = done), error, and again=1 if trying again may help: after
# network errors and temporary server errors, not after 404, 429 or certificate errors.
fetch() { # <seconds left>
  rc=0 again=0
  if command -v curl >/dev/null 2>&1; then
    out=$(curl -fsSL --connect-timeout 15 --speed-limit 1 --speed-time 20 --max-time "$1" \
      -w '\nhttp_code=%{http_code}\n' -o "$script" "$url" 2>&1) || rc=$?
    code=$(printf '%s\n' "$out" | sed -n 's/^http_code=//p' | tail -n 1)
    error=$(printf '%s\n' "$out" | grep '^curl: (' | tail -n 1) || true
    case $rc in
      5|6|7|16|18|28|35|52|55|56|92) again=1 ;;
      22) case $code in 408|500|502|503|504) again=1 ;; esac ;;
    esac
  elif command -v wget >/dev/null 2>&1; then
    # to a file: busybox's TLS helper can outlive wget and would keep a pipe open
    wget -nv -S -t 1 -T 15 -O "$script" "$url" >"$dir/log" 2>&1 || rc=$?
    out=$(cat "$dir/log")
    error=$(printf '%s\n' "$out" | grep . | grep -v '^  ' | tail -n 1) || true
    code=$(printf '%s\n' "$out" | sed -n 's/.*HTTP\/[0-9.]* \([0-9][0-9][0-9]\).*/\1/p' | tail -n 1)
    case $code in
      408|500|502|503|504) again=1 ;;
      ''|2??) printf '%s\n' "$out" | grep -qi -e certificate -e 'no space left' || again=1 ;;
    esac
  else
    error="neither curl nor wget found" rc=127
  fi
}

# A random number that differs between devices starting in the same second (so not from the clock).
random() {
  n=$(od -An -N2 -tu2 /dev/urandom 2>/dev/null | tr -d ' ')
  case $n in ''|*[!0-9]*) n=$(echo "$$ $(cat /proc/sys/kernel/random/uuid)" | cksum | cut -d ' ' -f 1) ;; esac
  echo "$n"
}

# Try for up to 75 seconds, well under the time limit of this script, with growing random pauses.
start=$(date +%s)
left=75 pause=2 try=1
while fetch "$left"; [ "$rc" -ne 0 ]; do
  left=$((75 - $(date +%s) + start))
  if [ "$again" -eq 0 ] || [ "$try" -ge 8 ] || [ "$left" -gt 75 ] || [ $((left - pause)) -lt 5 ]; then
    echo "Could not fetch $url (try $try): ${error:-exit code $rc}" >&2
    exit "$rc"
  fi
  wait=$((pause * 50 + $(random) % (pause * 50 + 1))) # half to all of pause, in hundredths of a second
  wait=$(printf '%d.%02d' $((wait / 100)) $((wait % 100)))
  echo "Fetching the update script failed (${error:-exit code $rc}); trying again in ${wait}s." >&2
  sleep "$wait" 2>/dev/null || sleep "$pause"
  left=$((left - pause)) try=$((try + 1))
  [ "$pause" -ge 16 ] || pause=$((pause * 2))
done

sh "$script" -S
