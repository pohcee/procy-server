#!/bin/sh
#
# Procy client update supervisor. Written and started by the update script, detached from the rport
# client (systemd-run or setsid), because restarting the client kills everything it started.
#
# It installs the staged client, restarts the service and checks that the new client connects to the
# server. If it does not, it restores the previous binary and config and restarts again, so a failed
# update never leaves the machine unreachable.
#
# Settings come from the environment or from the file given as $1:
#   STAGE          root-only work dir holding previous/ (backup) and new/ (the staged client)
#   RPORT_BIN      path of the binary the service runs
#   CONFIG_FILE    rport.conf
#   LOG_FILE       client log file ("" = read the systemd journal)
#   FROM_VERSION, TO_VERSION
#   CHANGE         what is changed, for the messages (default "$FROM_VERSION to $TO_VERSION")
#   PKG_KIND       tarball (default), deb or rpm; deb/rpm install $STAGE/new/rport.<kind>
#   HEALTH_TIMEOUT seconds to wait for a connection (default 120)
#   STABLE_SECS    seconds the client must keep running after connecting (default 20)
#   SERVICE_CMD    optional command taking start|stop|status instead of the service manager
#   HANDOVER_DELAY seconds to wait before stopping the client, so it can report the result of the
#                  command that started the update (default 5)
#   PROCY_BIN      where procy goes ("" = leave procy alone: someone else's program is there). procy never
#                  decides over the client: $STAGE/new/procy is installed there only after the new client is
#                  healthy, and a failure is only reported. A deb or rpm installs procy together with the
#                  client; after a rollback of the client, what was there before is put back.
#   PROCY_WAS_THERE 1 if something was at PROCY_BIN before ($STAGE/previous/procy with a deb or rpm), 0 if
#                  nothing was, "" if unknown (then it isn't restored)
#   PROCY_OLD      our procy at another place, removed once PROCY_BIN is in place
#   PROCY_CHANGE   what changes with procy, for the messages, for example " (procy 1.6.0 to 1.8.0)"
#   PROCY_JSON, PAIRING_URL  procy.json and the pairing URL written to it after a success
#
# Result: $STAGE/status.json ({"status": running|success|rolled_back|rollback_failed, ...}) and
# $STAGE/update.log.
#
# shellcheck disable=SC1090
[ -n "$1" ] && . "$1"
set -u
HEALTH_TIMEOUT=${HEALTH_TIMEOUT:-120}
STABLE_SECS=${STABLE_SECS:-20}
PKG_KIND=${PKG_KIND:-tarball}
SERVICE_CMD=${SERVICE_CMD:-}
LOG_FILE=${LOG_FILE:-}
HANDOVER_DELAY=${HANDOVER_DELAY:-5}
PROCY_BIN=${PROCY_BIN:-}
PROCY_WAS_THERE=${PROCY_WAS_THERE:-}
PROCY_OLD=${PROCY_OLD:-}
PROCY_CHANGE=${PROCY_CHANGE:-}
PROCY_NOTE=""
PROCY_JSON=${PROCY_JSON:-}
PAIRING_URL=${PAIRING_URL:-}
CHANGE=${CHANGE:-"$FROM_VERSION to $TO_VERSION"}
STARTED=$(date -u +%Y-%m-%dT%H:%M:%SZ)
ULOG="$STAGE/update.log"

log() {
    echo "$(date -u +%Y-%m-%dT%H:%M:%SZ) $*" >>"$ULOG"
    command -v logger >/dev/null 2>&1 && logger -t rport-update "$*"
    true
}

# status <state> <message>; messages must not contain double quotes or backslashes
status() {
    finished=""
    [ "$1" != running ] && finished=$(date -u +%Y-%m-%dT%H:%M:%SZ)
    cat >"$STAGE/status.json.tmp" <<EOF
{"status": "$1", "from": "$FROM_VERSION", "to": "$TO_VERSION", "started": "$STARTED", "finished": "$finished", "message": "$2"}
EOF
    chmod 0644 "$STAGE/status.json.tmp"
    mv -f "$STAGE/status.json.tmp" "$STAGE/status.json"
}

svc() {
    if [ -n "$SERVICE_CMD" ]; then
        "$SERVICE_CMD" "$1"
    elif command -v systemctl >/dev/null 2>&1 && [ -d /run/systemd/system ]; then
        case "$1" in
        status) systemctl is-active --quiet rport ;;
        *) systemctl "$1" rport ;;
        esac
    elif [ -x /etc/init.d/rport ]; then
        case "$1" in
        status) pidof rport >/dev/null 2>&1 ;;
        *) /etc/init.d/rport "$1" ;;
        esac
    else
        case "$1" in
        status) pidof rport >/dev/null 2>&1 ;;
        *) service rport "$1" ;;
        esac
    fi
}

log_size() {
    if [ -n "$LOG_FILE" ] && [ -f "$LOG_FILE" ]; then
        wc -c <"$LOG_FILE" | tr -d ' '
    else
        echo 0
    fi
}

# True if the client logged a connection to the server after log offset $1 / time $2.
connected_since() {
    if [ -n "$LOG_FILE" ] && [ -f "$LOG_FILE" ]; then
        size=$(log_size)
        if [ "$size" -lt "$1" ]; then
            # rotated or truncated: the whole file is new
            grep -q "Connected to " "$LOG_FILE"
        else
            tail -c +"$(($1 + 1))" "$LOG_FILE" | grep -q "Connected to "
        fi
    else
        journalctl -u rport --since "@$2" -o cat 2>/dev/null | grep -q "Connected to "
    fi
}

# wait_healthy <log offset> <start time>: the service runs, connects within HEALTH_TIMEOUT and
# keeps running for STABLE_SECS after that.
wait_healthy() {
    waited=0
    while [ "$waited" -lt "$HEALTH_TIMEOUT" ]; do
        if connected_since "$1" "$2"; then
            sleep "$STABLE_SECS"
            if svc status; then
                return 0
            fi
            HEALTH_ERROR="the client connected but stopped within ${STABLE_SECS}s"
            return 1
        fi
        sleep 1
        waited=$((waited + 1))
    done
    if svc status; then
        HEALTH_ERROR="the client is running but did not connect to the server within ${HEALTH_TIMEOUT}s"
    else
        HEALTH_ERROR="the client did not start or did not connect to the server within ${HEALTH_TIMEOUT}s"
    fi
    return 1
}

# same_file <a> <b>: both exist and have the same checksum
same_file() {
    [ -f "$1" ] && [ -f "$2" ] || return 1
    sf_sum=$(sha256sum <"$1" 2>/dev/null || cksum <"$1" 2>/dev/null)
    [ -n "$sf_sum" ] && [ "$sf_sum" = "$(sha256sum <"$2" 2>/dev/null || cksum <"$2" 2>/dev/null)" ]
}

# fits <file> <dir>: there is room for a copy and 1 MiB more, so the client can go on writing its log
fits() {
    ft_free=$(df -Pk "$2" 2>/dev/null | awk 'NR == 2 {print $4}')
    case "$ft_free" in
    '' | *[!0-9]*) return 0 ;;
    esac
    [ "$ft_free" -ge $(($(wc -c <"$1") / 1024 + 1024)) ]
}

# Put the staged procy in place, after the client is healthy. Whatever goes wrong is reported; the update
# stays a success and the procy that was there stays.
install_procy() {
    [ "$PKG_KIND" = tarball ] && [ -n "$PROCY_BIN" ] && [ -f "$STAGE/new/procy" ] || return 0
    if [ "$PROCY_WAS_THERE" != 1 ] && { [ -e "$PROCY_BIN" ] || [ -L "$PROCY_BIN" ]; }; then
        log "$PROCY_BIN appeared during the update; left alone"
    elif ! fits "$STAGE/new/procy" "$(dirname "$PROCY_BIN")"; then
        log "procy could not be written to $PROCY_BIN: not enough free space"
    elif {
        rm -f "$PROCY_BIN.new"
        mkdir -p "$(dirname "$PROCY_BIN")" && cp "$STAGE/new/procy" "$PROCY_BIN.new" &&
            { chown 0:0 "$PROCY_BIN.new" 2>/dev/null || true; } && chmod 0755 "$PROCY_BIN.new" &&
            same_file "$STAGE/new/procy" "$PROCY_BIN.new" && mv -f "$PROCY_BIN.new" "$PROCY_BIN"
    } >>"$ULOG" 2>&1; then
        PROCY_WAS_THERE=1
        log "procy installed to $PROCY_BIN"
        return 0
    else
        rm -f "$PROCY_BIN.new" 2>/dev/null
        log "procy could not be written to $PROCY_BIN"
    fi
    PROCY_CHANGE=""
    PROCY_NOTE="; procy was not updated, see $ULOG"
    return 0
}

# Our procy at the place used before, once the one at PROCY_BIN is there.
remove_old_procy() {
    [ -n "$PROCY_OLD" ] && [ "$PROCY_OLD" != "$PROCY_BIN" ] && [ -f "$PROCY_BIN" ] || return 0
    rm -f "$PROCY_OLD" && log "$PROCY_OLD removed: procy is at $PROCY_BIN now"
    return 0
}

# After a rollback of the client: a deb or rpm changed procy too. Put back what was there, or nothing. A
# tarball update hasn't touched procy at this point.
restore_procy() {
    [ "$PKG_KIND" != tarball ] && [ -n "$PROCY_BIN" ] || return 0
    if [ "$PROCY_WAS_THERE" = 0 ]; then
        if [ -e "$PROCY_BIN" ] || [ -L "$PROCY_BIN" ]; then
            rm -f "$PROCY_BIN" && log "procy removed: it wasn't there before the update"
        fi
        return 0
    fi
    [ "$PROCY_WAS_THERE" = 1 ] || return 0
    if [ ! -L "$STAGE/previous/procy" ]; then
        [ -f "$STAGE/previous/procy" ] || return 0
        [ ! -L "$PROCY_BIN" ] && same_file "$STAGE/previous/procy" "$PROCY_BIN" && return 0
    fi
    rm -f "$PROCY_BIN.rollback"
    if { cp -Pp "$STAGE/previous/procy" "$PROCY_BIN.rollback" &&
        { [ -L "$PROCY_BIN.rollback" ] || same_file "$STAGE/previous/procy" "$PROCY_BIN.rollback"; } &&
        mv -f "$PROCY_BIN.rollback" "$PROCY_BIN"; } >>"$ULOG" 2>&1; then
        log "procy restored"
    else
        rm -f "$PROCY_BIN.rollback" 2>/dev/null
        log "procy could not be restored"
    fi
    return 0
}

json_string() {
    printf '%s' "$1" | sed 's/\\/\\\\/g; s/"/\\"/g'
}

# After a success: procy.json with this server's pairing URL and the procy in place (never a credential).
write_procy_json() {
    [ -n "$PROCY_JSON" ] && [ -d "$(dirname "$PROCY_JSON")" ] || return 0
    pj_bin=""
    if [ "$PKG_KIND" != tarball ] && ! { dpkg -L rport 2>/dev/null || rpm -ql rport 2>/dev/null; } | grep -qxF "$PROCY_BIN"; then
        # a package without procy: what is at its place isn't ours
        PROCY_BIN=""
    elif [ "$PKG_KIND" = tarball ] && [ "$PROCY_WAS_THERE" != 1 ]; then
        # neither ours before nor installed now: somebody else put it there meanwhile
        PROCY_BIN=""
    fi
    for pj_place in "$PROCY_BIN" "$PROCY_OLD"; do
        if [ -z "$pj_bin" ] && [ -f "$pj_place" ] && [ ! -L "$pj_place" ]; then
            pj_bin=$pj_place
        fi
    done
    pj_sha=""
    [ -n "$pj_bin" ] && pj_sha=$(sha256sum "$pj_bin" 2>/dev/null | awk '{print $1}')
    if ! { printf '{"v":1,"pairing_url":"%s","procy_bin":"%s","procy_sha256":"%s","written_by":"update"}\n' \
        "$(json_string "$PAIRING_URL")" "$(json_string "$pj_bin")" "$pj_sha" >"$PROCY_JSON.tmp" &&
        chmod 0644 "$PROCY_JSON.tmp" && mv -f "$PROCY_JSON.tmp" "$PROCY_JSON"; }; then
        log "writing $PROCY_JSON failed"
        return 0
    fi
    # recorded: the staged copy isn't needed any more to recognise it (see remember_staged_procy in update.sh)
    rm -f "$STAGE/new/procy"
    return 0
}

install_new() {
    case "$PKG_KIND" in
    deb) DEBIAN_FRONTEND=noninteractive apt-get --yes -o Dpkg::Options::="--force-confold" install "$STAGE/new/rport.deb" >>"$ULOG" 2>&1 ;;
    rpm) rpm -U --force "$STAGE/new/rport.rpm" >>"$ULOG" 2>&1 ;;
    *)
        cp "$STAGE/new/rport" "$RPORT_BIN.new" && chmod 0755 "$RPORT_BIN.new" && mv -f "$RPORT_BIN.new" "$RPORT_BIN" && return 0
        # a partial file would take the space the rollback needs
        rm -f "$RPORT_BIN.new"
        return 1
        ;;
    esac
}

# put_back <backup> <file>: make the file what the backup is, with its owner and mode, or leave it as it is. A
# file that is the same is left alone; otherwise a checked copy beside it is renamed over it, so that a full
# disk never leaves a part of a file.
put_back() {
    same_file "$1" "$2" && return 0
    if [ ! -s "$1" ]; then
        log "restoring $2 failed: no backup"
        return 1
    fi
    # -p: the backup's owner and mode (busybox cp gives a file it writes to root, and the client's user could
    # no longer read its config)
    if { cp -p "$1" "$2.rollback" && same_file "$1" "$2.rollback" && mv -f "$2.rollback" "$2"; } >>"$ULOG" 2>&1; then
        return 0
    fi
    rm -f "$2.rollback"
    log "restoring $2 failed; it was left as it is"
    return 1
}

restore_previous() {
    # A package install may have moved the binary; put the previous one back where it was.
    put_back "$STAGE/previous/rport" "$RPORT_BIN" && chmod 0755 "$RPORT_BIN"
    # a config that is a link stays one
    put_back "$STAGE/previous/rport.conf" "$(readlink -f "$CONFIG_FILE" 2>/dev/null || echo "$CONFIG_FILE")"
    if [ -f "$STAGE/previous/rport.service" ]; then
        put_back "$STAGE/previous/rport.service" /etc/systemd/system/rport.service
        systemctl daemon-reload
    fi
}

recent_output() {
    if [ -n "$LOG_FILE" ] && [ -f "$LOG_FILE" ]; then
        tail -c +"$(($1 + 1))" "$LOG_FILE" | tail -n 20
    else
        journalctl -u rport --since "@$2" -n 20 --no-pager 2>/dev/null
    fi
}

log "update started: $CHANGE$PROCY_CHANGE ($PKG_KIND)"
status running "updating $CHANGE$PROCY_CHANGE"

if [ "$HANDOVER_DELAY" -gt 0 ]; then
    log "waiting ${HANDOVER_DELAY}s so the client can report the result of the update command"
    sleep "$HANDOVER_DELAY"
fi
offset=$(log_size)
t0=$(date +%s)
svc stop >>"$ULOG" 2>&1 || log "stopping the client failed, continuing"
if ! install_new; then
    log "installing $TO_VERSION failed"
    restore_previous
    svc start >>"$ULOG" 2>&1
    restore_procy
    status rolled_back "installing $TO_VERSION failed; kept $FROM_VERSION"
    exit 1
fi
svc start >>"$ULOG" 2>&1 || log "starting the new client returned an error"
HEALTH_ERROR=""
if wait_healthy "$offset" "$t0"; then
    log "update to $TO_VERSION succeeded: the client is connected"
    install_procy
    write_procy_json
    remove_old_procy
    status success "updated $CHANGE$PROCY_CHANGE; the client is connected$PROCY_NOTE"
    exit 0
fi

log "update to $TO_VERSION failed: $HEALTH_ERROR. Last client output:"
recent_output "$offset" "$t0" >>"$ULOG" 2>&1
FIRST_ERROR=$HEALTH_ERROR
log "rolling back to $FROM_VERSION"
svc stop >>"$ULOG" 2>&1
restore_previous
offset=$(log_size)
t0=$(date +%s)
svc start >>"$ULOG" 2>&1
if wait_healthy "$offset" "$t0"; then
    restore_procy
    log "rollback to $FROM_VERSION succeeded: the client is connected"
    status rolled_back "$TO_VERSION failed ($FIRST_ERROR); rolled back to $FROM_VERSION, which is connected"
    exit 1
fi
restore_procy
log "rollback to $FROM_VERSION did not reconnect: $HEALTH_ERROR"
status rollback_failed "$TO_VERSION failed ($FIRST_ERROR) and $FROM_VERSION did not reconnect after the rollback: $HEALTH_ERROR"
exit 2
