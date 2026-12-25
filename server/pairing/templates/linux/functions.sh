set -e
if which tput >/dev/null 2>&1; then
    true
else
    alias tput=true
fi

throw_fatal() {
    echo 2>&1 "[!] $1"
    echo "[=] Fatal Exit. Don't give up. Good luck with the next try."
    false
}

throw_hint() {
    echo "[>] $1"
}

throw_info() {
    echo "$(tput setab 2 2>/dev/null)$(tput setaf 7 2>/dev/null)[*]$(tput sgr 0 2>/dev/null) $1"
}

throw_warning() {
    echo "[:] $1"
}

throw_debug() {
    echo "$(tput setab 4 2>/dev/null)$(tput setaf 7 2>/dev/null)[-]$(tput sgr 0 2>/dev/null) $1"
}

#---  FUNCTION  -------------------------------------------------------------------------------------------------------
#          NAME:  require_download_base
#   DESCRIPTION:  Client packages only come from the downloads site configured on the pairing service.
#----------------------------------------------------------------------------------------------------------------------
require_download_base() {
    if [ -z "${RPORT_DOWNLOAD_BASE:-}" ]; then
        throw_fatal "No downloads URL configured (RPORT_DOWNLOAD_BASE). Get this script from your pairing service."
    fi
}

#---  FUNCTION  -------------------------------------------------------------------------------------------------------
#          NAME:  latest_rport_version
#   DESCRIPTION:  Set LATEST_VERSION to the version published in ${RPORT_DOWNLOAD_BASE}/rport/<release>/VERSION.
#                 Not for use in $(...): download counts the time lost to failed tries in a variable.
#----------------------------------------------------------------------------------------------------------------------
latest_rport_version() {
    LATEST_VERSION=""
    VERSION_FILE=$(mktemp)
    if download "${RPORT_DOWNLOAD_BASE}/rport/${RELEASE}/VERSION" "$VERSION_FILE"; then
        LATEST_VERSION=$(tr -d '[:space:]' <"$VERSION_FILE")
        [ -n "$LATEST_VERSION" ] || DOWNLOAD_ERROR="the file is empty"
    fi
    rm -f "$VERSION_FILE"
    [ -n "$LATEST_VERSION" ]
}

#---  FUNCTION  -------------------------------------------------------------------------------------------------------
#          NAME:  download
#   DESCRIPTION:  Download a URL to a file with curl or wget. Network errors and temporary server errors are tried
#                 again, with growing random pauses, because many devices may run this in the same second.
#                 Failed tries and pauses may take DOWNLOAD_RETRY_SECS seconds in one run of the script, all
#                 downloads together; after that, the next failure is final. Always to a file, never to a pipe:
#                 the start of a broken transfer would stay in front of the next try.
#    PARAMETERS:  1) URL  2) file  3) optional user:password for HTTP basic authentication
#       RETURNS:  0 if the file is complete, 1 otherwise: then the file is gone, DOWNLOAD_ERROR says why and
#                 DOWNLOAD_HTTP_CODE is the HTTP status (000 if there was no answer)
#----------------------------------------------------------------------------------------------------------------------
DOWNLOAD_RETRY_SECS=${DOWNLOAD_RETRY_SECS:-100}
DOWNLOAD_LOST_SECS=0
download() {
    dl_try=1
    dl_pause=2
    while :; do
        dl_start=$(date +%s)
        if download_once "$@"; then
            return 0
        fi
        dl_lost=$(($(date +%s) - dl_start))
        # the clock may have been set back
        [ "$dl_lost" -ge 0 ] || dl_lost=0
        DOWNLOAD_LOST_SECS=$((DOWNLOAD_LOST_SECS + dl_lost))
        if [ "$DOWNLOAD_TRANSIENT" -eq 0 ] || [ "$dl_try" -ge 8 ] ||
            [ $((DOWNLOAD_LOST_SECS + dl_pause)) -ge "$DOWNLOAD_RETRY_SECS" ]; then
            rm -f "$2"
            return 1
        fi
        # Emptied, not removed: in /tmp, somebody else could take the name during the pause.
        : >"$2"
        # half to all of dl_pause, in hundredths of a second
        dl_wait=$((dl_pause * 50 + $(random_number) % (dl_pause * 50 + 1)))
        dl_wait=$(printf '%d.%02d' $((dl_wait / 100)) $((dl_wait % 100)))
        throw_warning "Download of $1 failed (${DOWNLOAD_ERROR}); trying again in ${dl_wait}s." >&2
        # not every sleep takes fractions
        sleep "$dl_wait" 2>/dev/null || sleep "$dl_pause"
        DOWNLOAD_LOST_SECS=$((DOWNLOAD_LOST_SECS + dl_pause))
        dl_try=$((dl_try + 1))
        [ "$dl_pause" -ge 16 ] || dl_pause=$((dl_pause * 2))
    done
}

# One try of download. Sets DOWNLOAD_ERROR, DOWNLOAD_HTTP_CODE and DOWNLOAD_TRANSIENT (1 = trying again may help).
download_once() {
    DOWNLOAD_ERROR=""
    DOWNLOAD_HTTP_CODE=000
    DOWNLOAD_TRANSIENT=0
    dl_rc=0
    if command -v curl >/dev/null 2>&1; then
        # A slow transfer may take its time, but not one that stands still for 30 seconds.
        dl_out=$(curl -fsSL --connect-timeout 15 --speed-limit 1 --speed-time 30 ${3:+-u "$3"} \
            -w '\nhttp_code=%{http_code}\n' -o "$2" "$1" 2>&1) || dl_rc=$?
        [ "$dl_rc" -eq 0 ] && return 0
        DOWNLOAD_HTTP_CODE=$(printf '%s\n' "$dl_out" | sed -n 's/^http_code=//p' | tail -n 1)
        # only this line: after a certificate error, curl explains a lot more
        DOWNLOAD_ERROR=$(printf '%s\n' "$dl_out" | grep '^curl: (' | tail -n 1)
        case "$dl_rc" in
        5 | 6 | 7 | 16 | 18 | 28 | 35 | 52 | 55 | 56 | 92) DOWNLOAD_TRANSIENT=1 ;;
        22) is_transient_http_code "$DOWNLOAD_HTTP_CODE" && DOWNLOAD_TRANSIENT=1 ;;
        esac
    elif command -v wget >/dev/null 2>&1; then
        if [ -n "${3:-}" ]; then
            DOWNLOAD_ERROR="a download with a user name and password needs curl"
            return 1
        fi
        # -t 1: no retries of its own (busybox wget has none and ignores it). Messages go to a file: busybox's TLS
        # helper can outlive wget and would keep a pipe open.
        dl_log=$(mktemp)
        wget -nv -S -t 1 -T 30 -O "$2" "$1" >"$dl_log" 2>&1 || dl_rc=$?
        dl_out=$(cat "$dl_log")
        rm -f "$dl_log"
        [ "$dl_rc" -eq 0 ] && return 0
        dl_code=$(printf '%s\n' "$dl_out" | sed -n 's/.*HTTP\/[0-9.]* \([0-9][0-9][0-9]\).*/\1/p' | tail -n 1)
        DOWNLOAD_HTTP_CODE=${dl_code:-000}
        DOWNLOAD_ERROR=$(printf '%s\n' "$dl_out" | grep . | grep -v '^  ' | tail -n 1)
        # wget has few exit codes (busybox: only 1), so look at the answer and the message.
        case "$DOWNLOAD_HTTP_CODE" in
        000 | 2??)
            if [ "$dl_rc" -ne 3 ] && [ "$dl_rc" -ne 5 ] &&
                ! printf '%s\n' "$dl_out" | grep -qi -e certificate -e 'no space left'; then
                DOWNLOAD_TRANSIENT=1
            fi
            ;;
        *) is_transient_http_code "$DOWNLOAD_HTTP_CODE" && DOWNLOAD_TRANSIENT=1 ;;
        esac
    else
        DOWNLOAD_ERROR="no download tool found, install curl or wget"
        return 1
    fi
    [ -n "$DOWNLOAD_ERROR" ] || DOWNLOAD_ERROR="exit code $dl_rc"
    return 1
}

# HTTP answers that may be different a moment later. Not 429: asking again makes that worse.
is_transient_http_code() {
    case "$1" in
    408 | 500 | 502 | 503 | 504) return 0 ;;
    esac
    return 1
}

# A random number from 0 to 65535. Not seeded by the clock: many devices run this in the same second.
random_number() {
    rnd=$(od -An -N2 -tu2 /dev/urandom 2>/dev/null | tr -d ' ')
    case "$rnd" in
    '' | *[!0-9]*) rnd=$(echo "$$ $(hostname 2>/dev/null) $(cat /proc/sys/kernel/random/uuid 2>/dev/null)" | cksum | cut -d ' ' -f 1) ;;
    esac
    echo $((rnd % 65536))
}

#---  FUNCTION  -------------------------------------------------------------------------------------------------------
#          NAME:  version_newer
#   DESCRIPTION:  true if version $1 is newer than version $2
#----------------------------------------------------------------------------------------------------------------------
version_newer() {
    [ "$1" != "$2" ] && [ "$(printf '%s\n%s\n' "$1" "$2" | sort -V | tail -n1)" = "$1" ]
}

#---  FUNCTION  -------------------------------------------------------------------------------------------------------
#          NAME:  verify_rport_download
#   DESCRIPTION:  Check a downloaded package against ${RPORT_DOWNLOAD_BASE}/rport/<release>/SHA256SUMS
#    PARAMETERS:  1) local file  2) package file name as published
#----------------------------------------------------------------------------------------------------------------------
verify_rport_download() {
    if ! command -v sha256sum >/dev/null 2>&1; then
        throw_warning "sha256sum not found; skipping the checksum check of $2."
        return 0
    fi
    SUMS_FILE=$(mktemp)
    if ! download "${RPORT_DOWNLOAD_BASE}/rport/${RELEASE}/SHA256SUMS" "$SUMS_FILE"; then
        if [ "$DOWNLOAD_HTTP_CODE" = 404 ]; then
            throw_fatal "No checksum published for $2: there is no ${RPORT_DOWNLOAD_BASE}/rport/${RELEASE}/SHA256SUMS."
        else
            throw_fatal "Could not fetch ${RPORT_DOWNLOAD_BASE}/rport/${RELEASE}/SHA256SUMS to check $2: $DOWNLOAD_ERROR"
        fi
        return 1
    fi
    EXPECTED=$(awk -v f="$2" '$2 == f || $2 == "*" f {print $1}' "$SUMS_FILE")
    rm -f "$SUMS_FILE"
    if [ -z "$EXPECTED" ]; then
        throw_fatal "No checksum published for $2."
        return 1
    fi
    ACTUAL=$(sha256sum "$1" | awk '{print $1}')
    if [ "$EXPECTED" != "$ACTUAL" ]; then
        throw_fatal "Checksum mismatch for $2 (expected $EXPECTED, got $ACTUAL)."
        return 1
    fi
    throw_info "Checksum of $2 verified."
}

wait_for_rport() {
    i=0
    while [ "$i" -lt 40 ]; do
        pidof rport >/dev/null 2>&1 && return 0
        echo "$i waiting for the Procy client to come up ..."
        sleep 0.2
        i=$((i + 1))
    done
    return 1
}

is_rport_subprocess() {
    if [ -n "$1" ]; then
        SEARCH_PID=$1
    else
        SEARCH_PID=$$
    fi
    PARENT_PID=$(ps -o ppid= -p "$SEARCH_PID" | tr -d ' ')
    PARENT_NAME=$(ps -p "$PARENT_PID" -o comm=)
    if [ "$PARENT_NAME" = "rport" ]; then
        return 0
    elif [ "$PARENT_PID" -eq 1 ]; then
        return 1
    fi
    is_rport_subprocess "$PARENT_PID"
}
#---  FUNCTION  -------------------------------------------------------------------------------------------------------
#          NAME:  is_available
#   DESCRIPTION:  Check if a command is available on the system.
#    PARAMETERS:  command name
#       RETURNS:  0 if available, 1 otherwise
#----------------------------------------------------------------------------------------------------------------------
is_available() {
  if command -v "$1" >/dev/null 2>&1; then
    return 0
  else
    return 1
  fi
}

#---  FUNCTION  -------------------------------------------------------------------------------------------------------
#          NAME:  uninstall
#   DESCRIPTION:  Uninstall everything and remove the user
#----------------------------------------------------------------------------------------------------------------------
uninstall() {
  if pgrep rportd >/dev/null; then
    echo 1>&2 "You are running the rportd server on this machine. Uninstall manually."
    exit 0
  fi
  stop_rport >/dev/null 2>&1 || true
  rc-service rport stop >/dev/null 2>&1 || true
  pkill -9 rport >/dev/null 2>&1 || true
  rport --service uninstall >/dev/null 2>&1 || true
  # procy only if it is ours (procy.json is removed with /etc/rport below)
  if [ -f "$PROCY_DEST" ] && ours_procy "$PROCY_DEST"; then
    rm -f "$PROCY_DEST" && echo " [ DELETED ] File $PROCY_DEST"
  fi
  FILES="/usr/local/bin/rport
    /usr/local/bin/rport
    /etc/systemd/system/rport.service
    /etc/sudoers.d/rport-update-status
    /etc/sudoers.d/rport-all-cmd
    /usr/local/bin/tacoscript
    /etc/init.d/rport
    /var/run/rport.pid
    /etc/runlevels/default/rport
    /etc/apt/sources.list.d/rport.list"
  for FILE in $FILES; do
    if [ -e "$FILE" ]; then
      rm -f "$FILE" && echo " [ DELETED ] File $FILE"
    fi
  done
  if id rport >/dev/null 2>&1; then
    if is_available deluser; then
      deluser --remove-home rport >/dev/null 2>&1 || true
      deluser --only-if-empty --group rport >/dev/null 2>&1 || true
    elif is_available userdel; then
      userdel -r -f rport >/dev/null 2>&1
    fi
    if is_available groupdel; then
      groupdel -f rport >/dev/null 2>&1 || true
    fi
    echo " [ DELETED ] User rport"
  fi
  FOLDERS="/etc/rport
    /var/log/rport
    /var/lib/rport"
  for FOLDER in $FOLDERS; do
    if [ -e "$FOLDER" ]; then
      rm -rf "$FOLDER" && echo " [ DELETED ] Folder $FOLDER"
    fi
  done
  if dpkg -l 2>&1 | grep -q "rport.*Remote access"; then
      apt-get -y remove --purge rport
  fi
  echo "Procy client successfully uninstalled."
}

#---  FUNCTION  -------------------------------------------------------------------------------------------------------
#          NAME:  print_distro
#   DESCRIPTION:  print name of the distro
#----------------------------------------------------------------------------------------------------------------------
print_distro() {
  if [ -e /etc/os-release ]; then
    # shellcheck source=/dev/null
    . /etc/os-release 2>/dev/null || true
    echo "Detected Linux Distribution: ${PRETTY_NAME}"
  fi
}

#---  FUNCTION  -------------------------------------------------------------------------------------------------------
#          NAME:  has_sudo
#   DESCRIPTION:  Check if sudo is installed and sudo rules can be managed as separated files
#       RETURNS:  0 (success,  sudo os present), 1 (fail, sudo can't be used by rport)
#----------------------------------------------------------------------------------------------------------------------
has_sudo() {
  if ! which sudo >/dev/null 2>&1; then
    return 1
  fi
  if [ -e /etc/sudoers.d/ ]; then
    return 0
  fi
  return 1
}

#---  FUNCTION  -------------------------------------------------------------------------------------------------------
#          NAME:  create_sudoers_all
#   DESCRIPTION:  create a sudoers file to grant full sudo right to the rport user
#----------------------------------------------------------------------------------------------------------------------
create_sudoers_all() {
  SUDOERS_FILE=/etc/sudoers.d/rport-all-cmd
  if [ -e "$SUDOERS_FILE" ]; then
    throw_info "You already have a $SUDOERS_FILE. Not changing."
    # not a failure: "[ -s ] && create_sudoers_all" would end the installer run over an install
    return 0
  fi

  if has_sudo; then
    echo "#
# This file has been auto-generated during the installation of the rport client.
# Change to your needs or delete.
#
${USER} ALL=(ALL) NOPASSWD:ALL
" >$SUDOERS_FILE
    echo "A $SUDOERS_FILE has been created. Please review and change to your needs."
  else
    echo "You don't have sudo installed. No sudo rules created. The Procy client will not be able to get elevated right."
  fi
}

#---  FUNCTION  -------------------------------------------------------------------------------------------------------
#          NAME:  create_sudoers_updates
#   DESCRIPTION:  create a sudoers file to allow rport supervise the update status
#----------------------------------------------------------------------------------------------------------------------
create_sudoers_updates() {
  SUDOERS_FILE=/etc/sudoers.d/rport-update-status
  if [ -e "$SUDOERS_FILE" ]; then
    throw_info "You already have a $SUDOERS_FILE. Not changing."
    return 0
  fi

  if has_sudo; then
    echo '#
# This file has been auto-generated during the installation of the rport client.
# Change to your needs.
#' >$SUDOERS_FILE
    if is_available apt-get; then
      echo "${USER} ALL=NOPASSWD: SETENV: /usr/bin/apt-get update -o Debug\:\:NoLocking=true" >>$SUDOERS_FILE
    fi
    #if is_available yum;then
    #  echo 'rport ALL=NOPASSWD: SETENV: /usr/bin/yum *'>>$SUDOERS_FILE
    #fi
    #if is_available dnf;then
    #  echo 'rport ALL=NOPASSWD: SETENV: /usr/bin/dnf *'>>$SUDOERS_FILE
    #fi
    if is_available zypper; then
      echo "${USER} ALL=NOPASSWD: SETENV: /usr/bin/zypper refresh *" >>$SUDOERS_FILE
    fi
    #if is_available apk;then
    #  echo 'rport ALL=NOPASSWD: SETENV: /sbin/apk *'>>$SUDOERS_FILE
    #fi
    echo "A $SUDOERS_FILE has been created. Please review and change to your needs."
  fi
}

#---  FUNCTION  -------------------------------------------------------------------------------------------------------
#          NAME:  abort
#   DESCRIPTION:  Exit the script with an error message.
#----------------------------------------------------------------------------------------------------------------------
abort() {
  echo >&2 "$1 Exit!"
  clean_up
  exit 1
}

#---  FUNCTION  -------------------------------------------------------------------------------------------------------
#          NAME:  confirm
#   DESCRIPTION:  Print a success message.
#----------------------------------------------------------------------------------------------------------------------
confirm() {
  echo "Success: $1"
}

#---  FUNCTION  -------------------------------------------------------------------------------------------------------
#          NAME:  check_prerequisites
#   DESCRIPTION:  Check if prerequisites are fulfilled.
#----------------------------------------------------------------------------------------------------------------------

check_prerequisites() {
  if [ "$(id -u)" -ne 0 ]; then
    abort "Execute as root or use sudo."
  fi

  if command -v sed >/dev/null 2>&1; then
    true
  else
    abort "sed command missing. Make sure sed is in your path."
  fi

  if command -v tar >/dev/null 2>&1; then
    true
  else
    abort "tar command missing. Make sure tar is in your path."
  fi
}

is_terminal() {
  if echo "$TERM" | grep -q "^xterm"; then
    return 0
  else
    echo 1>&2 "You are not on a terminal. Please use command line switches to avoid interactive questions."
    return 1
  fi
}

#---  FUNCTION  -------------------------------------------------------------------------------------------------------
#          NAME:  install_tacoscript
#   DESCRIPTION:  install or update Tacoscript from ${RPORT_DOWNLOAD_BASE}/tacoscript/<release>/ if published there
#----------------------------------------------------------------------------------------------------------------------
install_tacoscript() {
  require_download_base
  TACO_URL="${RPORT_DOWNLOAD_BASE}/tacoscript/${RELEASE}/tacoscript_linux_${ARCH}.tar.gz"
  TACO_TMP=$(mktemp -d)
  if ! download "${TACO_URL}" "${TACO_TMP}/tacoscript.tar.gz"; then
    throw_warning "Tacoscript is not available from ${TACO_URL} (${DOWNLOAD_ERROR}). Skipping."
    rm -rf "${TACO_TMP}"
    return 0
  fi
  tar xzf "${TACO_TMP}/tacoscript.tar.gz" -C "${TACO_TMP}" tacoscript
  if [ -e /usr/local/bin/tacoscript ] && cmp -s "${TACO_TMP}/tacoscript" /usr/local/bin/tacoscript; then
    throw_info "Nothing to do. Tacoscript is on the latest version."
  else
    mv -f "${TACO_TMP}/tacoscript" /usr/local/bin/tacoscript
    chmod 0755 /usr/local/bin/tacoscript
    throw_info "Tacoscript installed $(/usr/local/bin/tacoscript --version | grep -o "Version:.*")"
  fi
  rm -rf "${TACO_TMP}"
}

version_to_int() {
  echo "$1" |
    awk -v 'maxsections=3' -F'.' 'NF < maxsections {printf("%s",$0);for(i=NF;i<maxsections;i++)printf("%s",".0");printf("\n")} NF >= maxsections {print}' |
    awk -v 'maxdigits=3' -F'.' '{print $1*10^(maxdigits*2)+$2*10^(maxdigits)+$3}'
}

runs_with_selinux() {
  if command -v getenforce >/dev/null 2>&1 && getenforce | grep -q Enforcing; then
    return 0
  else
    return 1
  fi
}

enable_file_reception() {
  if [ "$(version_to_int "$TARGET_VERSION")" -lt 6005 ]; then
    # Version does not handle file reception yet.
    return 0
  fi
  if [ "$ENABLE_FILEREC" -eq 0 ]; then
    echo "File reception disabled."
    FILEREC_CONF="false"
  else
    echo "File reception enabled."
    FILEREC_CONF="true"
  fi
  if grep -q '^[[:space:]]*\[file-reception\]' "$CONFIG_FILE"; then
    echo "File reception already configured"
  else
    cat <<EOF >>"$CONFIG_FILE"


[file-reception]
  ## Receive files pushed by the server, enabled by default
  # enabled = true
  ## The Procy client will reject writing files to any of the following folders and its subfolders.
  ## Wildcards (glob) are supported.
  ## Linux defaults
  # protected = ['/bin', '/sbin', '/boot', '/usr/bin', '/usr/sbin', '/dev', '/lib*', '/run']
  ## Windows defaults
  # protected = ['C:\Windows\', 'C:\ProgramData']

EOF
  fi
  toml_set "$CONFIG_FILE" file-reception enabled $FILEREC_CONF
  # Clean up from pre-releases
  test -e /etc/sudoers.d/rport-filepush && rm -f /etc/sudoers.d/rport-filepush
  if [ "$ENABLE_FILEREC_SUDO" -eq 0 ]; then
    # File receptions sudo rules not desired, end this function here
    return 0
  fi
  # Create a sudoers file
  FILERCV_SUDO="/etc/sudoers.d/rport-filereception"
  if [ -e $FILERCV_SUDO ]; then
    echo "Sudo rule $FILERCV_SUDO already exists"
  else
    cat <<EOF >$FILERCV_SUDO
# The following rule allows the rport client to change the ownership of any file retrieved from the rport server
rport ALL=NOPASSWD: /usr/bin/chown * /var/lib/rport/filepush/*_rport_filepush

# The following rules allows the rport client to move copied files to any folder
rport ALL=NOPASSWD: /usr/bin/mv /var/lib/rport/filepush/*_rport_filepush *

EOF
  fi
}

enable_lan_monitoring() {
  if [ "$(version_to_int "$TARGET_VERSION")" -lt 5008 ]; then
    # Version does not handle network interfaces yet.
    return 0
  fi
  if grep "^\s*net_[wl]" "$CONFIG_FILE"; then
    # Network interfaces already configured
    return 0
  fi
  echo "Enabling Network monitoring"
  for IFACE in /sys/class/net/*; do
    IFACE=$(basename "${IFACE}")
    [ "$IFACE" = 'lo' ] && continue
    if ip addr show "$IFACE" | grep -E -q "inet (10|192\.168|172\.16)\."; then
      # Private IP
      NET_LAN="$IFACE"
    else
      # Public IP
      NET_WAN="$IFACE"
    fi
  done
  if [ -n "$NET_LAN" ]; then
    sed -i "/^\[monitoring\]/a \ \ net_lan = ['${NET_LAN}' , '1000' ]" "$CONFIG_FILE"
  fi
  if [ -n "$NET_WAN" ]; then
    sed -i "/^\[monitoring\]/a \ \ net_wan = ['${NET_WAN}' , '1000' ]" "$CONFIG_FILE"
  fi
}

detect_interpreters() {
  if [ "$(version_to_int "$TARGET_VERSION")" -lt 5008 ]; then
    # Version does not handle interpreters yet.
    return 0
  fi
  if grep -q "\[interpreter\-aliases\]" "$CONFIG_FILE"; then
    # Config already updated
    true
  else
    echo "Updating config with new interpreter-aliases ..."
    echo '[interpreter-aliases]' >>"$CONFIG_FILE"
  fi
  SEARCH="bash zsh ksh csh python3 python2 perl pwsh fish"
  for ITEM in $SEARCH; do
    FOUND=$(command -v "$ITEM" 2>/dev/null || true)
    if [ -z "$FOUND" ]; then
      continue
    fi
    echo "Interpreter '$ITEM' found in '$FOUND'"
    if grep -q -E "^\s*$ITEM =" "$CONFIG_FILE"; then
      echo "Interpreter '$ITEM' already registered."
      continue
    fi
    # Append the found interpreter to the config
    sed -i "/^\[interpreter-aliases\]/a \ \ $ITEM = \"$FOUND\"" "${CONFIG_FILE}"
  done
}

toml_set() {
  TOML_FILE="$1"
  BLOCK="$2"
  KEY="$3"
  VALUE="$4"
  if [ -w "$TOML_FILE" ]; then
    true
  else
    echo 2>&1 "$TOML_FILE does not exist or is not writable."
    return 1
  fi
  # The line that sets the key in this block, else the first one that is a comment, else the block's header with an "h".
  # Not past the block's end: the next block, also one that is a comment, may have the same key.
  LINE_NO=$(awk -v key="$KEY" -v head="[$BLOCK]" '
    { line = $0; sub(/^[ \t]+/, "", line) }
    !inside { if (index(line, head) == 1) inside = NR; next }
    { text = line; sub(/^[# \t]+/, "", text) }
    line ~ /^\[/ || text ~ /^\[\[?[A-Za-z0-9_.-]+\]\]?[ \t\r]*$/ { exit }
    substr(text, 1, length(key)) == key && substr(text, length(key) + 1) ~ /^[ \t]*=/ {
      if (line !~ /^#/) { found = NR; exit }
      if (!comment) comment = NR
    }
    END { if (found) print found; else if (comment) print comment; else if (inside) print inside "h" }' "$TOML_FILE")
  case "$LINE_NO" in
  "")
    echo 2>&1 "$TOML_FILE has no block [$BLOCK]"
    return 1
    ;;
  *h) sed -i "${LINE_NO%h}s/\$/\n  ${KEY} = ${VALUE}/" "$TOML_FILE" ;;
  *) sed -i "${LINE_NO}s/.*/  ${KEY} = ${VALUE}/" "$TOML_FILE" ;;
  esac
}

gen_uuid() {
  if [ -e /proc/sys/kernel/random/uuid ]; then
    cat /proc/sys/kernel/random/uuid
    return 0
  fi
  if which uuidgen >/dev/null 2>&1; then
    uuidgen
    return 0
  fi
  if which dbus-uuidgen >/dev/null 2>&1; then
    dbus-uuidgen
    return 0
  fi
  # Use a internet-based fallback
  curl -s https://www.uuidtools.com/api/generate/v4 | tr -d '"[]'
}

get_ip_from_fqdn() {
  if which getent >/dev/null; then
    getent hosts "$1" | awk '{ print $1 }'
    return 0
  fi
  ping "$1" -c 1 -q 2>&1 | grep -Po "(\d{1,3}\.){3}\d{1,3}"
}

start_rport() {
  if is_available systemctl; then
    systemctl daemon-reload
    systemctl start rport
    systemctl enable rport
  elif [ -e /etc/init/rport.conf ]; then
    # We are on an upstart system
    start rport
  elif is_available service; then
    service rport start
  fi
  if pidof rport >/dev/null 2>&1; then
      return 0
  else
      return 1
  fi
}

stop_rport() {
  if is_available systemctl; then
    systemctl stop rport
  elif [ -e /etc/init/rport.conf ]; then
    # We are on an upstart system
    stop rport
  elif is_available service; then
    service rport stop
  fi
}

backup_config() {
    if [ -z "$CONFIG_FILE" ]; then
        throw_fatal "backup_config() \$CONFIG_FILE undefined."
    fi
    CONFIG_BACKUP="/tmp/.rport-conf.$(date +%s)"
    cp "$CONFIG_FILE" "$CONFIG_BACKUP"
    throw_debug "Configuration file copied to $CONFIG_BACKUP"
}

clean_up_legacy_installation() {
    # If this is a migration from the old none deb-based installation, clean up
    if [ -e /etc/systemd/system/rport.service ]; then
        throw_info "Removing old systemd service /etc/systemd/system/rport.service"
        rm -f /etc/systemd/system/rport.service
        systemctl daemon-reload
    fi
    if [ -e /usr/local/bin/rport ]; then
        throw_info "Removing old version /usr/local/bin/rport"
        rm -f /usr/local/bin/rport
    fi
}

validate_custom_user() {
    if [ "$USER" != "rport" ]; then
        throw_fatal "RPM/DEB packages cannot be used with a custom user. Try '-p'"
    fi
}

# Check if it's a supported debian system
is_debian() {
    if which apt-get >/dev/null 2>&1 && test -e /etc/apt/sources.list.d/; then
        true
    else
        return 1
    fi
    DIST_SUPPORTED="noble jammy focal bionic trixie bookworm bullseye buster"
    for DIST in $DIST_SUPPORTED; do
        if grep -qi "CODENAME.*$DIST" /etc/os-release; then
            return 0
        fi
    done
    return 1
}

is_rhel() {
    if grep -q "VERSION=.[6-7]" /etc/os-release; then
        throw_info "RHEL/CentOS too old for RPM installation. Switching to tar.gz package."
        return 1
    fi

    if which rpm >/dev/null 2>&1 && test -e /etc/yum.repos.d; then
        return 0
    fi
    return 1
}

validate_pkg_url() {
    if echo "${PKG_URL}" | grep -q -E "https*:\/\/.*_linux_$(uname -m)\.(tar\.gz|deb|rpm)$"; then
        true
    else
        throw_fatal "Invalid PKG_URL '$PKG_URL'."
    fi
}

download_pkg_url() {
    DL_AUTH=""
    if [ -n "$RPORT_INSTALLER_DL_USERNAME" ] && [ -n "$RPORT_INSTALLER_DL_PASSWORD" ]; then
        DL_AUTH="${RPORT_INSTALLER_DL_USERNAME}:${RPORT_INSTALLER_DL_PASSWORD}"
        throw_info "Download will use HTTP basic authentication"
    fi
    throw_info "Downloading from ${PKG_URL} ..."
    PKG_DOWNLOAD=$(mktemp)
    if ! download "${PKG_URL}" "${PKG_DOWNLOAD}" "${DL_AUTH}"; then
        throw_fatal "Download of ${PKG_URL} failed: ${DOWNLOAD_ERROR}"
        return 1
    fi
    if [ -n "$(find "${PKG_DOWNLOAD}" -empty)" ]; then
        rm -f "${PKG_DOWNLOAD}"
        throw_fatal "Download of ${PKG_URL} failed: the file is empty"
        return 1
    fi
    throw_info "Download to ${PKG_DOWNLOAD} completed"
}

install_from_deb_download() {
    validate_pkg_url
    if echo "${PKG_URL}" | grep -q "deb$"; then
        true
    else
        throw_fatal "URL not pointing to a debian package"
    fi
    download_pkg_url
    mv "${PKG_DOWNLOAD}" "${PKG_DOWNLOAD}".deb
    PKG_DOWNLOAD=${PKG_DOWNLOAD}.deb
    chmod 0644 "${PKG_DOWNLOAD}"
    throw_info "Installing debian package ${PKG_DOWNLOAD}"
    DEBIAN_FRONTEND=noninteractive apt-get --yes -o Dpkg::Options::="--force-confold" install "${PKG_DOWNLOAD}"
    rm -f "${PKG_DOWNLOAD}"
    clean_up_legacy_installation
}

install_from_rpm_download() {
    validate_pkg_url
    if echo "${PKG_URL}" | grep -q "rpm$"; then
        true
    else
        throw_fatal "URL not pointing to an rpm package"
    fi
    download_pkg_url
    throw_info "Installing rpm package"
    rpm -U "${PKG_DOWNLOAD}"
    rm -f "${PKG_DOWNLOAD}"
    clean_up_legacy_installation
}

abort_on_rport_subprocess() {
    if is_rport_subprocess; then
        throw_hint "Execute the update in a process decoupled from its parent, e.g."
        throw_hint "  nohup sh -c \"curl -fsSL ${RPORT_PAIRING_URL}/update -o rport-update.sh && sh rport-update.sh\" >/tmp/rport-update.log 2>&1 &"
        throw_fatal "You cannot update the Procy client from one of its own subprocesses."
    fi
}

#---  FUNCTION  -------------------------------------------------------------------------------------------------------
#          NAME:  set_client_servers
#   DESCRIPTION:  Point [client] at a new server: set_client_servers <rport.conf> <server> [fallback ...]
#                 Replaces the live "server" line and every live "fallback_servers" key (also one over several
#                 lines) in the [client] section; nothing else changes. Fails, leaving the file untouched, if
#                 [client] has no live "server" line.
#----------------------------------------------------------------------------------------------------------------------
set_client_servers() {
    scs_conf=$1
    shift
    scs_server=$1
    shift
    scs_fallback=""
    for scs_v in "$scs_server" "$@"; do
        case "$scs_v" in
        *'"'* | *'\'* | '') throw_fatal "Invalid server address: '$scs_v'" ; return 1 ;;
        esac
    done
    for scs_v in "$@"; do
        [ -n "$scs_fallback" ] && scs_fallback="${scs_fallback}, "
        scs_fallback="${scs_fallback}\"${scs_v}\""
    done
    # The config holds the client credentials: the rewritten copy is private (umask 077) from the start.
    (umask 077 && SCS_SERVER="$scs_server" SCS_FALLBACK="$scs_fallback" awk -v q="'" '
    BEGIN { sec = ""; done = 0; skip = 0; strre = "\"[^\"]*\"|" q "[^" q "]*" q }
    {
        line = $0; cr = ""
        if (sub(/\r$/, "", line)) cr = "\r"
        if (skip) {
            rest = line; gsub(strre, "", rest)
            if (rest ~ /\]/) skip = 0
            next
        }
        if (line ~ /^[ \t]*\[[^]=]*\][ \t]*(#.*)?$/) {
            sec = line; sub(/^[ \t]*\[[ \t]*/, "", sec); sub(/[ \t]*\].*$/, "", sec)
        }
        if (sec == "client" && line ~ /^[ \t]*fallback_servers[ \t]*=/) {
            rest = line; sub(/^[^=]*=/, "", rest); gsub(strre, "", rest)
            if (rest !~ /\]/) skip = 1
            next
        }
        if (sec == "client" && !done && line ~ /^[ \t]*server[ \t]*=/) {
            print "  server = \"" ENVIRON["SCS_SERVER"] "\"" cr
            print "  fallback_servers = [" ENVIRON["SCS_FALLBACK"] "]" cr
            done = 1
            next
        }
        print $0
    }
    END { if (!done) exit 3 }
    ' "$scs_conf" >"${scs_conf}.switch") || {
        rm -f "${scs_conf}.switch"
        throw_fatal "No server setting found in the [client] section of ${scs_conf}"
        return 1
    }
    # cat keeps the owner and mode of the config
    cat "${scs_conf}.switch" >"$scs_conf"
    rm -f "${scs_conf}.switch"
}

#----------------------------------------------------------------------------------------------------------------------
#   procy, the Procy command, beside the client. /etc/rport/procy.json records where it was put and its checksum,
#   and the pairing URL for "procy service update". It never holds a credential. A procy that isn't ours (a link, or
#   a file with another checksum) is never replaced; the client is installed or updated anyway.
#----------------------------------------------------------------------------------------------------------------------
PROCY_DEST=${PROCY_DEST:-/usr/local/bin/procy}
PROCY_JSON=${PROCY_JSON:-/etc/rport/procy.json}
# Where the rport deb or rpm puts procy
PROCY_PKG=${PROCY_PKG:-/usr/bin/procy}
# The checksum of the procy an interrupted update had staged (see prepare_stage in update.sh): ours, too
PROCY_STAGED_SHA=""

file_sha256() {
    sha256sum "$1" 2>/dev/null | awk '{print $1}'
}

# The procy_sha256 recorded in procy.json, "" without one.
recorded_procy_sha() {
    [ -f "$PROCY_JSON" ] || return 0
    sed -n 's/.*"procy_sha256"[[:space:]]*:[[:space:]]*"\([0-9a-f]*\)".*/\1/p' "$PROCY_JSON" | head -n 1
}

# ours_procy <path>: true if procy may be written there: nothing there, or a regular file (not a link) with the
# checksum procy.json recorded, or of the procy an interrupted update put there before it wrote procy.json.
ours_procy() {
    [ -L "$1" ] && return 1
    [ -e "$1" ] || return 0
    [ -f "$1" ] || return 1
    op_sha=$(file_sha256 "$1")
    [ -n "$op_sha" ] || return 1
    [ "$op_sha" = "$(recorded_procy_sha)" ] || [ "$op_sha" = "$PROCY_STAGED_SHA" ]
}

# rport_owns <path>: the installed rport package (deb or rpm) brings this file.
rport_owns() {
    { dpkg -L rport 2>/dev/null || rpm -ql rport 2>/dev/null; } | grep -qxF "$1"
}

#---  FUNCTION  -------------------------------------------------------------------------------------------------------
#          NAME:  find_procy_place
#   DESCRIPTION:  Set PROCY_BIN to where our procy is or may be put: the rport package's place if the package brings
#                 procy, else PROCY_DEST. "" if someone else's program is there.
#    PARAMETERS:  1) optional: more text for the message about it
#----------------------------------------------------------------------------------------------------------------------
find_procy_place() {
    PROCY_BIN=""
    if rport_owns "$PROCY_PKG" && [ ! -L "$PROCY_PKG" ]; then
        PROCY_BIN=$PROCY_PKG
    elif [ -f "$PROCY_DEST" ] && ours_procy "$PROCY_DEST"; then
        PROCY_BIN=$PROCY_DEST
    elif [ -e "$PROCY_PKG" ] || [ -L "$PROCY_PKG" ]; then
        throw_warning "${PROCY_PKG} is another program; not replaced.${1:-}"
    elif ours_procy "$PROCY_DEST"; then
        PROCY_BIN=$PROCY_DEST
    else
        throw_warning "${PROCY_DEST} is another program; not replaced.${1:-}"
    fi
}

#---  FUNCTION  -------------------------------------------------------------------------------------------------------
#          NAME:  install_procy
#   DESCRIPTION:  Put procy from the unpacked package ($1) at its place, unless another program is there. Sets
#                 PROCY_RECORD_BIN and PROCY_RECORD_SHA for procy.json. Never fails: procy is optional.
#----------------------------------------------------------------------------------------------------------------------
install_procy() {
    PROCY_RECORD_BIN=""
    PROCY_RECORD_SHA=""
    find_procy_place " The Procy client is installed."
    if [ "$PROCY_BIN" = "$PROCY_PKG" ]; then
        throw_info "procy is installed by the package (${PROCY_PKG}); ${PROCY_DEST} not written."
    elif [ -n "$PROCY_BIN" ] && [ -f "$1" ]; then
        rm -f "${PROCY_BIN}.new" 2>/dev/null || true
        if { mkdir -p "$(dirname "$PROCY_BIN")" && cp "$1" "${PROCY_BIN}.new" && chown root:root "${PROCY_BIN}.new" &&
            chmod 0755 "${PROCY_BIN}.new" && [ "$(file_sha256 "$1")" = "$(file_sha256 "${PROCY_BIN}.new")" ] &&
            mv -f "${PROCY_BIN}.new" "$PROCY_BIN"; } 2>/dev/null; then
            confirm "procy installed to ${PROCY_BIN}"
        else
            rm -f "${PROCY_BIN}.new" 2>/dev/null || true
            throw_warning "${PROCY_BIN} can't be written; procy not installed. The Procy client is installed."
        fi
    fi
    # also one placed before, if this package has no procy
    if [ -n "$PROCY_BIN" ] && [ -f "$PROCY_BIN" ]; then
        PROCY_RECORD_BIN=$PROCY_BIN
        PROCY_RECORD_SHA=$(file_sha256 "$PROCY_BIN")
    fi
    return 0
}

json_string() {
    printf '%s' "$1" | sed 's/\\/\\\\/g; s/"/\\"/g'
}

#---  FUNCTION  -------------------------------------------------------------------------------------------------------
#          NAME:  write_procy_json
#   DESCRIPTION:  Write PROCY_JSON (root, 0644, atomic): write_procy_json <written_by> <procy_bin> <procy_sha256>
#----------------------------------------------------------------------------------------------------------------------
write_procy_json() {
    pj_dir=$(dirname "$PROCY_JSON")
    [ -d "$pj_dir" ] || return 0
    pj_tmp="${PROCY_JSON}.tmp"
    printf '{"v":1,"pairing_url":"%s","procy_bin":"%s","procy_sha256":"%s","written_by":"%s"}\n' \
        "$(json_string "${RPORT_PAIRING_URL:-}")" "$(json_string "$2")" "$3" "$1" >"$pj_tmp" &&
        chown root:root "$pj_tmp" && chmod 0644 "$pj_tmp" && mv -f "$pj_tmp" "$PROCY_JSON"
}
