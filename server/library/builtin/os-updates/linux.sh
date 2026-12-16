#!/bin/sh
# Procy OS updates (Linux): installs all pending OS updates and restarts the host if they need it.
# Works alongside automatic updates (unattended-upgrades, dnf-automatic): it waits for their locks and
# installs whatever is still pending. An `apt-get update` that has held the package lists lock for over
# an hour is taken as hung and stopped (it only downloads indexes, so this is safe). Package holds are respected; local config files are kept.
#   apt (Debian, Ubuntu; full upgrade on Proxmox VE), dnf/yum (RHEL family), zypper (SUSE).
# Refreshing the package lists is tried up to 3 times, unless the mirror just doesn't have them (404).
# Installing updates is never repeated.
# Restart: when an update needs one, the host restarts 1 minute after this script reports. A host that
# runs the Procy server (rportd) is never restarted automatically. Set REBOOT=never to skip restarts.
# Result: /var/lib/procy-os-updates/last.json
REBOOT=${REBOOT:-auto}
STATE_DIR=${STATE_DIR:-/var/lib/procy-os-updates}
LOCK_WAIT=${LOCK_WAIT:-600}
STALE_UPDATE_SEC=${STALE_UPDATE_SEC:-3600}

started=$(date -u +%Y-%m-%dT%H:%M:%SZ)
out=$(mktemp)
err=$(mktemp)
trap 'rm -f "$out" "$err"' EXIT

log() { printf '%s %s\n' "$(date -u +%H:%M:%S)" "$*"; }

result() { # <status> <updated count> <reboot: yes|no|pending> <message>
  mkdir -p "$STATE_DIR"
  esc=$(printf '%s' "$4" | sed 's/\\/\\\\/g; s/"/\\"/g')
  printf '{"status":"%s","updated":%s,"reboot":"%s","started":"%s","finished":"%s","message":"%s"}\n' \
    "$1" "$2" "$3" "$started" "$(date -u +%Y-%m-%dT%H:%M:%SZ)" "$esc" > "$STATE_DIR/last.json"
  echo "RESULT: $1 - $4"
}

fail() {
  result failed 0 no "$1"
  exit 1
}

[ "$(id -u)" -eq 0 ] || fail "needs root: run this with sudo"

in_container() {
  command -v systemd-detect-virt >/dev/null 2>&1 && systemd-detect-virt -cq
}

# A newer kernel is installed than the one running, or the OS says a restart is needed.
reboot_needed() {
  [ -f /var/run/reboot-required ] && return 0
  case $pm in
    dnf|yum)
      if command -v needs-restarting >/dev/null 2>&1; then
        needs-restarting -r >/dev/null 2>&1 || return 0
      fi
      return 1 ;;
    zypper)
      zypper needs-rebooting >/dev/null 2>&1; [ $? -eq 102 ] && return 0
      return 1 ;;
  esac
  in_container && return 1
  newest=$(ls /lib/modules 2>/dev/null | sort -V | tail -1)
  [ -n "$newest" ] && [ "$newest" != "$(uname -r)" ]
}

runs_procy_server() {
  command -v systemctl >/dev/null 2>&1 && systemctl is-active -q rportd 2>/dev/null
}

# Restarts services that still use replaced libraries (needrestart, Debian/Ubuntu), after this script
# has reported, so the rport client restarting doesn't cut off the result.
restart_services_later() {
  command -v needrestart >/dev/null 2>&1 || return 0
  if command -v systemd-run >/dev/null 2>&1; then
    systemd-run --quiet --on-active=60 --unit "procy-needrestart-$(date +%s)" needrestart -r a -q >/dev/null 2>&1 &&
      log "services that use updated libraries restart in 1 minute"
  fi
}

# apt's DPkg::Lock::Timeout only waits for the dpkg lock: the package lists and download cache locks
# fail at once. Runs "$@" (output in $out) and, while it fails on a lock, waits up to LOCK_WAIT.
apt_locked() {
  grep -qE 'Could not get lock|Unable to lock|locked by another process' "$out"
}
lock_holder() {
  sed -n 's/.*held by process \([0-9][0-9]*\).*/\1/p; s/.*another process with pid \([0-9][0-9]*\).*/\1/p' "$out" | head -1
}
# A hung `apt-get update` / `apt update` (never dpkg or an upgrade) running for over STALE_UPDATE_SEC.
stale_update() {
  age=$(ps -o etimes= -p "$1" 2>/dev/null | tr -d ' ')
  args=$(ps -o args= -p "$1" 2>/dev/null)
  [ -n "$age" ] && [ "$age" -gt "$STALE_UPDATE_SEC" ] || return 1
  case " $args " in
    *dpkg*|*upgrade*|*install*) return 1 ;;
    *apt-get\ *\ update\ *|*apt-get\ update\ *|*/apt\ update\ *|*apt\ update\ *) return 0 ;;
  esac
  return 1
}
with_apt_lock() {
  waited=0
  while :; do
    "$@" >"$out" 2>&1 && return 0
    apt_locked || return 1
    holder=$(lock_holder)
    if [ -n "$holder" ] && stale_update "$holder"; then
      log "stopping a hung '$(ps -o args= -p "$holder")' (pid $holder, running $(ps -o etime= -p "$holder" | tr -d ' '))"
      pkill -TERM -P "$holder" 2>/dev/null; kill -TERM "$holder" 2>/dev/null; sleep 5
      kill -0 "$holder" 2>/dev/null && { pkill -KILL -P "$holder" 2>/dev/null; kill -KILL "$holder" 2>/dev/null; sleep 1; }
      continue
    fi
    if [ "$waited" -ge "$LOCK_WAIT" ]; then
      [ -n "$holder" ] && log "still locked by: $(ps -o pid=,etime=,args= -p "$holder" 2>/dev/null || echo "pid $holder")"
      return 1
    fi
    [ "$waited" -eq 0 ] && log "waiting up to ${LOCK_WAIT}s for the apt lock (held by ${holder:+pid $holder: }$(ps -o args= -p "${holder:-0}" 2>/dev/null || echo 'another process'))"
    sleep 10
    waited=$((waited + 10))
  done
}

# Packages the mirror no longer has (404), e.g. after an OS release has gone out of support.
missing_downloads() {
  grep -qE 'Failed to fetch .* 404|404 +Not Found' "$out"
}

# The only complaint in file $1 (output of apt-get or yum) is that the mirror doesn't have the package lists.
only_missing() {
  errors=$(grep -E '^[EW]: (Failed to fetch |The repository .* a Release file)|\[Errno 14\] ' "$1")
  [ -n "$errors" ] && ! printf '%s\n' "$errors" | grep -qvE ' 404 |Error 404|a Release file'
}

# After a failed refresh of the package lists: waits 30 to 90 seconds and returns 0 if it is worth another try,
# at most 3 tries and no new one after 5 minutes of trying (a try against a dead mirror can take minutes). The
# pause is random, so hosts that failed together don't come back together, and not seeded by the clock.
tries=1
try_started=$(date +%s)
tried_sec=0
try_again() { # <what failed> <seconds of the try spent waiting for a lock>
  tried_sec=$((tried_sec + $(date +%s) - try_started - $2))
  [ "$tries" -lt 3 ] && [ "$tried_sec" -lt 300 ] || return 1
  random=$(od -An -N2 -tu2 /dev/urandom 2>/dev/null | tr -d ' ')
  pause=$((30 + ${random:-$$} % 61))
  log "$1 failed, trying again in ${pause}s"
  sleep "$pause"
  tries=$((tries + 1))
  try_started=$(date +%s)
}

# apt-get update says success even when some lists, or all of them, could not be downloaded.
apt_refresh() {
  with_apt_lock env LC_ALL=C apt-get -q -o DPkg::Lock::Timeout="$LOCK_WAIT" -o Acquire::Retries=3 update
  apt_refresh_exit=$?
  [ $apt_refresh_exit -eq 0 ] && ! grep -q 'Some index files failed to download' "$out"
}

boot_space_ok() {
  mountpoint -q /boot 2>/dev/null || return 0
  free_kb=$(df -Pk /boot | awk 'NR==2{print $4}')
  [ "${free_kb:-0}" -ge 204800 ]
}

if command -v apt-get >/dev/null 2>&1; then pm=apt
elif command -v dnf >/dev/null 2>&1; then pm=dnf
elif command -v yum >/dev/null 2>&1; then pm=yum
elif command -v zypper >/dev/null 2>&1; then pm=zypper
else fail "no supported package manager (apt, dnf, yum, zypper)"
fi
. /etc/os-release 2>/dev/null
log "OS updates on $(hostname) (${PRETTY_NAME:-unknown OS}, $pm)"
boot_space_ok || fail "less than 200 MB free in /boot; remove old kernels first"

updated=0
note=""
case $pm in
  apt)
    export DEBIAN_FRONTEND=noninteractive NEEDRESTART_SUSPEND=1 APT_LISTCHANGES_FRONTEND=none
    APT="apt-get -q -y -o DPkg::Lock::Timeout=$LOCK_WAIT -o Acquire::Retries=3 -o Dpkg::Options::=--force-confdef -o Dpkg::Options::=--force-confold"
    # Finish an install that was interrupted earlier.
    with_apt_lock dpkg --configure -a || { cat "$out"; fail "dpkg --configure -a failed (see above)"; }
    try_started=$(date +%s)
    until apt_refresh; do
      if apt_locked; then cat "$out"; fail "apt-get update failed: another process holds the apt lock (see above)"; fi
      if ! only_missing "$out" && try_again "apt-get update" "$waited"; then continue; fi
      if [ $apt_refresh_exit -ne 0 ]; then cat "$out"; fail "apt-get update failed (see above)"; fi
      grep -qE '^(Hit|Get):' "$out" || { cat "$out"; fail "apt-get update could not download any package list (see above)"; }
      # One broken repository must not keep the updates of the others from the host.
      note="; some package lists could not be refreshed (see above), so updates may be missing"
      break
    done
    grep -E '^(W|E):' "$out"
    if command -v pveversion >/dev/null 2>&1; then
      mode=dist-upgrade # Proxmox VE requires a full upgrade
    else
      mode="upgrade --with-new-pkgs"
    fi
    # shellcheck disable=SC2086
    apt-get -s $mode >"$out" 2>&1 || { tail -40 "$out"; fail "apt-get could not work out the updates (see above)"; }
    pending=$(grep -c '^Inst ' "$out")
    log "$pending package(s) to update ($mode)"
    if [ "$pending" -gt 0 ]; then
      awk '/^Inst /{print "  " $2}' "$out" | head -100
      ok=no
      # shellcheck disable=SC2086
      with_apt_lock $APT $mode && ok=yes
      if [ $ok = no ] && missing_downloads; then
        # The package index may have changed under us: refresh it and try once more.
        log "some packages could not be downloaded (404); refreshing the package lists and retrying"
        with_apt_lock apt-get -q -o DPkg::Lock::Timeout=$LOCK_WAIT -o Acquire::Retries=3 update
        # shellcheck disable=SC2086
        with_apt_lock $APT $mode && ok=yes
      fi
      if [ $ok = no ]; then
        tail -40 "$out"
        missing_downloads && fail "the package mirror no longer has some updates (404, see above); if ${PRETTY_NAME:-this OS release} is out of support, upgrade the OS"
        apt_locked && fail "apt-get $mode failed: another process holds the apt lock (see above)"
        fail "apt-get $mode failed (see above)"
      fi
      grep -E '^[0-9]+ upgraded' "$out"
      updated=$pending
    fi
    held=$(apt-mark showhold 2>/dev/null | tr '\n' ' ')
    [ -n "$held" ] && log "held (not updated): $held"
    ;;
  dnf|yum)
    # Exit code: 0 = no updates, 100 = updates available, anything else = it could not find out.
    while :; do
      $pm -q check-update >"$out" 2>"$err"
      rc=$?
      case $rc in 0|100) break ;; esac
      if only_missing "$err" || ! try_again "$pm check-update" 0; then
        tail -20 "$err"
        fail "$pm check-update failed (see above)"
      fi
    done
    pending=$(awk 'NF==3' "$out" | wc -l)
    # yum breaks the lines of long package names, so the count can miss some
    [ "$rc" -eq 100 ] && [ "$pending" -eq 0 ] && pending=1
    log "$pending package(s) to update"
    if [ "$pending" -gt 0 ]; then
      $pm -y upgrade >"$out" 2>&1 || { tail -40 "$out"; fail "$pm upgrade failed (see above)"; }
      tail -5 "$out"
      updated=$pending
    fi
    ;;
  zypper)
    until zypper -n --gpg-auto-import-keys refresh >"$out" 2>&1; do
      try_again "zypper refresh" 0 || { tail -20 "$out"; fail "zypper refresh failed (see above)"; }
    done
    zypper -n -q list-updates >"$out" 2>&1 || { tail -20 "$out"; fail "zypper list-updates failed (see above)"; }
    pending=$(grep -c '^v ' "$out")
    log "$pending package(s) to update"
    if [ "$pending" -gt 0 ]; then
      zypper -n update --auto-agree-with-licenses >"$out" 2>&1 || { tail -40 "$out"; fail "zypper update failed (see above)"; }
      updated=$pending
    fi
    ;;
esac

summary="updated $updated package(s)$note"
if reboot_needed; then
  if [ "$REBOOT" = never ]; then
    result success "$updated" pending "$summary; a restart is needed (REBOOT=never)"
  elif runs_procy_server; then
    result success "$updated" pending "$summary; a restart is needed but this host runs the Procy server, so restart it by hand"
  else
    shutdown -r +1 "Procy OS updates: restarting to finish installing updates" >/dev/null 2>&1 ||
      fail "$summary but scheduling the restart failed"
    result success "$updated" yes "$summary; restarting in 1 minute"
  fi
else
  restart_services_later
  result success "$updated" no "$summary; no restart needed"
fi
exit 0
