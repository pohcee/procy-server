#!/bin/sh
# Procy restart (Linux): restarts the host 1 minute after this script reports, so the result gets back.
# A host that runs the Procy server (rportd) is not restarted unless FORCE=yes.
# Result: /var/lib/procy-restart/last.json
FORCE=${FORCE:-no}
STATE_DIR=/var/lib/procy-restart

result() { # <status> <message>
  mkdir -p "$STATE_DIR"
  esc=$(printf '%s' "$2" | sed 's/\\/\\\\/g; s/"/\\"/g')
  printf '{"status":"%s","at":"%s","message":"%s"}\n' "$1" "$(date -u +%Y-%m-%dT%H:%M:%SZ)" "$esc" > "$STATE_DIR/last.json"
  echo "RESULT: $1 - $2"
}

fail() {
  result failed "$1"
  exit 1
}

[ "$(id -u)" -eq 0 ] || fail "needs root: run this with sudo"

if [ "$FORCE" != yes ] && command -v systemctl >/dev/null 2>&1 && systemctl is-active -q rportd 2>/dev/null; then
  fail "this host runs the Procy server (rportd); restart it by hand, or set FORCE=yes"
fi

reason=""
[ -f /var/run/reboot-required ] && reason=" (a restart was pending)"
shutdown -r +1 "Procy: restarting" >/dev/null 2>&1 || fail "scheduling the restart failed"
result success "restarting $(hostname) in 1 minute$reason"
exit 0
