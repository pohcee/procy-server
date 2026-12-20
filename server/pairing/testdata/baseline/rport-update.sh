#!/bin/sh -e
MY_COMMAND="$0 $*"
exit_trap() {
  # shellcheck disable=SC2181
  if [ $? -eq 0 ]; then
    return 0
  fi
  echo ""
  echo "An error occurred."
  echo "Try running in debug mode with 'sh -x ${MY_COMMAND}'"
  echo ""
}
trap exit_trap EXIT

# BEGINNING of templates/header.txt ----------------------------------------------------------------------------------|

##
## This is the Procy client installer script.
## It helps you to quickly install the Procy client (rport) on a variety of Linux distributions.
## The scripts creates a initial configuration and connects the client to your server.
##
## Documentation: https://procy.sh/docs/
## Issues: https://github.com/pohcee/procy-server/issues
##
## Copyright cloudradar GmbH, Potsdam Germany, 2022
## Maintainer openrport, Lille, France, 2023
## Maintainer Procy, https://procy.sh, 2026
## Released under the MIT open-source license.
## https://github.com/pohcee/procy-server/blob/main/LICENSE
##
# END of templates/header.txt ----------------------------------------------------------------------------------------|

RPORT_DOWNLOAD_BASE="@@DOWNLOADS@@"
RPORT_PAIRING_URL="@@PAIRING@@"
RPORT_CONNECT_URLS="@@CONNECT@@"

# BEGINNING of templates/linux/vars.sh -------------------------------------------------------------------------------|

#
# Global Variables for installation and update
#
CONF_DIR=/etc/rport
CONFIG_FILE=${CONF_DIR}/rport.conf
USER=rport
ARCH=$(uname -m | sed s/"armv\(6\|7\)l"/'armv\1'/ | sed s/aarch64/arm64/)
# END of templates/linux/vars.sh -------------------------------------------------------------------------------------|


# BEGINNING of templates/linux/functions.sh --------------------------------------------------------------------------|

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
        echo "$i waiting for rport process to come up ..."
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
  echo "RPort client successfully uninstalled."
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
    return 1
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
    echo "You don't have sudo installed. No sudo rules created. RPort will not be able to get elevated right."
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
  if grep -q '\[file-reception\]' "$CONFIG_FILE"; then
    echo "File reception already configured"
  else
    cat <<EOF >>"$CONFIG_FILE"


[file-reception]
  ## Receive files pushed by the server, enabled by default
  # enabled = true
  ## The rport client will reject writing files to any of the following folders and its subfolders.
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
  if grep -q "\[$BLOCK\]" "$TOML_FILE"; then
    true
  else
    echo 2>&1 "$TOML_FILE has no block [$BLOCK]"
    return 1
  fi
  LINE=$(grep -n -A100 "\[$BLOCK\]" "$TOML_FILE" | grep "${KEY} = ")
  if [ -z "$LINE" ]; then
    echo 2>&1 "Key $KEY not found in block $BLOCK"
    return 1
  fi
  LINE_NO=$(echo "$LINE" | cut -d'-' -f1)
  sed -i "${LINE_NO}s/.*/  ${KEY} = ${VALUE}/" "$TOML_FILE"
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
    DIST_SUPPORTED="jammy focal bionic bullseye buster bookworm"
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
        throw_hint "Execute the rport update in a process decoupled from its parent, e.g."
        throw_hint "  nohup sh -c \"curl -fsSL ${RPORT_PAIRING_URL}/update -o rport-update.sh && sh rport-update.sh\" >/tmp/rport-update.log 2>&1 &"
        throw_fatal "You cannot update rport from an rport subprocess."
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

# END of templates/linux/functions.sh --------------------------------------------------------------------------------|


# write_update_supervisor writes templates/linux/update_supervisor.sh
write_update_supervisor() {
    cat >"$1" <<'RPORT_SUPERVISOR_EOF'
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

install_new() {
    case "$PKG_KIND" in
    deb) DEBIAN_FRONTEND=noninteractive apt-get --yes -o Dpkg::Options::="--force-confold" install "$STAGE/new/rport.deb" >>"$ULOG" 2>&1 ;;
    rpm) rpm -U --force "$STAGE/new/rport.rpm" >>"$ULOG" 2>&1 ;;
    *)
        cp "$STAGE/new/rport" "$RPORT_BIN.new" && chmod 0755 "$RPORT_BIN.new" && mv -f "$RPORT_BIN.new" "$RPORT_BIN"
        ;;
    esac
}

restore_previous() {
    # A package install may have moved the binary; put the previous one back where it was.
    cp "$STAGE/previous/rport" "$RPORT_BIN.rollback" && chmod 0755 "$RPORT_BIN.rollback" && mv -f "$RPORT_BIN.rollback" "$RPORT_BIN"
    cp "$STAGE/previous/rport.conf" "$CONFIG_FILE"
    if [ -f "$STAGE/previous/rport.service" ]; then
        cp "$STAGE/previous/rport.service" /etc/systemd/system/rport.service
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

log "update started: $CHANGE ($PKG_KIND)"
status running "updating $CHANGE"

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
    status rolled_back "installing $TO_VERSION failed; kept $FROM_VERSION"
    exit 1
fi
svc start >>"$ULOG" 2>&1 || log "starting the new client returned an error"
HEALTH_ERROR=""
if wait_healthy "$offset" "$t0"; then
    log "update to $TO_VERSION succeeded: the client is connected"
    status success "updated $CHANGE; the client is connected"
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
    log "rollback to $FROM_VERSION succeeded: the client is connected"
    status rolled_back "$TO_VERSION failed ($FIRST_ERROR); rolled back to $FROM_VERSION, which is connected"
    exit 1
fi
log "rollback to $FROM_VERSION did not reconnect: $HEALTH_ERROR"
status rollback_failed "$TO_VERSION failed ($FIRST_ERROR) and $FROM_VERSION did not reconnect after the rollback: $HEALTH_ERROR"
exit 2
RPORT_SUPERVISOR_EOF
}

# BEGINNING of templates/linux/update.sh -----------------------------------------------------------------------------|

set -e
# Updates are installed by a supervisor running detached from the rport client (see
# update_supervisor.sh). It keeps the previous binary and config, checks that the new client
# connects to the server and rolls back if it does not.
UPDATE_STAGE=/var/lib/rport-update
HEALTH_TIMEOUT=${HEALTH_TIMEOUT:-120}
STABLE_SECS=${STABLE_SECS:-20}

#---  FUNCTION  -------------------------------------------------------------------------------------------------------
#          NAME:  current_binary
#   DESCRIPTION:  Print the path of the binary the service runs: /usr/bin/rport for package installs, else /usr/local/bin/rport
#----------------------------------------------------------------------------------------------------------------------
current_binary() {
    if [ -e /usr/bin/rport ]; then
        echo /usr/bin/rport
    elif [ -e /usr/local/bin/rport ]; then
        echo /usr/local/bin/rport
    else
        throw_fatal "No rport client found in /usr/bin or /usr/local/bin. Nothing to update." >&2
    fi
}

current_version() {
    "$(current_binary)" --version | awk '{print $2}'
}

# The client's log file from rport.conf; empty if it logs to stdout (the systemd journal).
client_log_file() {
    sed -n "s/^[[:space:]]*log_file[[:space:]]*=[[:space:]]*[\"']\([^\"']*\)[\"'].*/\1/p" "$CONFIG_FILE" | head -n 1
}

#---  FUNCTION  -------------------------------------------------------------------------------------------------------
#          NAME:  prepare_stage
#   DESCRIPTION:  Create the root-only work dir and back up the current binary and config, before anything is changed
#----------------------------------------------------------------------------------------------------------------------
prepare_stage() {
    if [ -f "${UPDATE_STAGE}/status.json" ] && grep -q '"status": "running"' "${UPDATE_STAGE}/status.json" &&
        pgrep -f "${UPDATE_STAGE}/supervise.sh" >/dev/null 2>&1; then
        throw_fatal "Another update is running. See ${UPDATE_STAGE}/update.log"
    fi
    mkdir -p "$UPDATE_STAGE"
    chown root:root "$UPDATE_STAGE"
    chmod 0755 "$UPDATE_STAGE"
    rm -rf "${UPDATE_STAGE}/previous" "${UPDATE_STAGE}/new" "${UPDATE_STAGE}/supervise.sh" "${UPDATE_STAGE}/env"
    mkdir -m 0700 "${UPDATE_STAGE}/previous" "${UPDATE_STAGE}/new"
    cp -p "$RPORT_BIN" "${UPDATE_STAGE}/previous/rport"
    cp -p "$CONFIG_FILE" "${UPDATE_STAGE}/previous/rport.conf"
    if [ -f /etc/systemd/system/rport.service ]; then
        cp -p /etc/systemd/system/rport.service "${UPDATE_STAGE}/previous/rport.service"
    fi
    throw_info "Backed up ${RPORT_BIN} (${CURRENT_VERSION}) and ${CONFIG_FILE} to ${UPDATE_STAGE}/previous"
}

#---  FUNCTION  -------------------------------------------------------------------------------------------------------
#          NAME:  stage_download
#   DESCRIPTION:  Download and verify the latest client from RPORT_DOWNLOAD_BASE into the stage
#----------------------------------------------------------------------------------------------------------------------
stage_download() {
    TEMP=$(mktemp -d)
    DL_FILE="rport_linux_${ARCH}.tar.gz"
    if ! download "${RPORT_DOWNLOAD_BASE}/rport/${RELEASE}/${DL_FILE}" "${TEMP}/rport.tar.gz"; then
        rm -rf "$TEMP"
        throw_fatal "Download of ${RPORT_DOWNLOAD_BASE}/rport/${RELEASE}/${DL_FILE} failed: ${DOWNLOAD_ERROR}"
    fi
    if ! verify_rport_download "${TEMP}/rport.tar.gz" "${DL_FILE}"; then
        rm -rf "$TEMP"
        return 1
    fi
    tar xzf "$TEMP/rport.tar.gz" -C "${UPDATE_STAGE}/new" rport
    rm -rf "$TEMP"
    PKG_KIND=tarball
}

#---  FUNCTION  -------------------------------------------------------------------------------------------------------
#          NAME:  stage_custom_package
#   DESCRIPTION:  Put the package given with -z (URL or local file; tar.gz, deb or rpm) into the stage.
#                 Its checksum is verified if PKG_SHA256 is set.
#----------------------------------------------------------------------------------------------------------------------
stage_custom_package() {
    case "$PKG_URL" in
    *.tar.gz) PKG_KIND=tarball ;;
    *.deb) PKG_KIND=deb ;;
    *.rpm) PKG_KIND=rpm ;;
    *) throw_fatal "-z must point to a .tar.gz, .deb or .rpm file: $PKG_URL" ;;
    esac
    PKG_DOWNLOAD="${UPDATE_STAGE}/new/download"
    if [ -f "$PKG_URL" ]; then
        cp "$PKG_URL" "$PKG_DOWNLOAD"
    else
        DL_AUTH=""
        if [ -n "${RPORT_INSTALLER_DL_USERNAME:-}" ] && [ -n "${RPORT_INSTALLER_DL_PASSWORD:-}" ]; then
            DL_AUTH="${RPORT_INSTALLER_DL_USERNAME}:${RPORT_INSTALLER_DL_PASSWORD}"
        fi
        throw_info "Downloading ${PKG_URL} ..."
        if ! download "$PKG_URL" "$PKG_DOWNLOAD" "$DL_AUTH"; then
            throw_fatal "Download of ${PKG_URL} failed: ${DOWNLOAD_ERROR}"
        fi
    fi
    if [ -n "${PKG_SHA256:-}" ]; then
        [ "$(sha256sum "$PKG_DOWNLOAD" | awk '{print $1}')" = "$PKG_SHA256" ] || throw_fatal "Checksum mismatch for $PKG_URL"
        throw_info "Checksum of $PKG_URL verified."
    else
        throw_warning "No PKG_SHA256 given; the checksum of $PKG_URL is not verified."
    fi
    case "$PKG_KIND" in
    tarball)
        tar xzf "$PKG_DOWNLOAD" -C "${UPDATE_STAGE}/new" rport
        rm -f "$PKG_DOWNLOAD"
        ;;
    deb)
        mv "$PKG_DOWNLOAD" "${UPDATE_STAGE}/new/rport.deb"
        chmod 0644 "${UPDATE_STAGE}/new/rport.deb"
        TARGET_VERSION=$(dpkg-deb -f "${UPDATE_STAGE}/new/rport.deb" Version)
        ;;
    rpm)
        mv "$PKG_DOWNLOAD" "${UPDATE_STAGE}/new/rport.rpm"
        TARGET_VERSION=$(rpm -qp --qf '%{VERSION}' "${UPDATE_STAGE}/new/rport.rpm")
        ;;
    esac
}

#---  FUNCTION  -------------------------------------------------------------------------------------------------------
#          NAME:  start_supervisor
#   DESCRIPTION:  Start the update supervisor detached from this process: restarting the client kills
#                 everything it started, including this script when it runs as an rport command.
#----------------------------------------------------------------------------------------------------------------------
start_supervisor() {
    cat >"${UPDATE_STAGE}/env" <<EOF
STAGE='${UPDATE_STAGE}'
RPORT_BIN='${RPORT_BIN}'
CONFIG_FILE='${CONFIG_FILE}'
LOG_FILE='$(client_log_file)'
FROM_VERSION='${CURRENT_VERSION}'
TO_VERSION='${TARGET_VERSION}'
CHANGE='${CHANGE:-}'
PKG_KIND='${PKG_KIND}'
HEALTH_TIMEOUT='${HEALTH_TIMEOUT}'
STABLE_SECS='${STABLE_SECS}'
EOF
    write_update_supervisor "${UPDATE_STAGE}/supervise.sh"
    chmod 0600 "${UPDATE_STAGE}/env"
    chmod 0700 "${UPDATE_STAGE}/supervise.sh"
    rm -f "${UPDATE_STAGE}/status.json"
    if command -v systemd-run >/dev/null 2>&1 && [ -d /run/systemd/system ]; then
        UNIT="rport-update-$(date +%s)"
        systemd-run --unit="$UNIT" --collect --quiet /bin/sh "${UPDATE_STAGE}/supervise.sh" "${UPDATE_STAGE}/env" 2>/dev/null ||
            systemd-run --unit="$UNIT" --quiet /bin/sh "${UPDATE_STAGE}/supervise.sh" "${UPDATE_STAGE}/env"
        throw_info "Update supervisor started as systemd unit ${UNIT}."
    else
        setsid /bin/sh "${UPDATE_STAGE}/supervise.sh" "${UPDATE_STAGE}/env" </dev/null >/dev/null 2>&1 &
        throw_info "Update supervisor started in the background."
    fi
}

# Wait for the supervisor and print its result. Returns 0 if the new version is connected.
wait_for_supervisor() {
    limit=$((2 * (HEALTH_TIMEOUT + STABLE_SECS) + 120))
    waited=0
    while [ "$waited" -lt "$limit" ]; do
        if [ -f "${UPDATE_STAGE}/status.json" ] && ! grep -q '"status": "running"' "${UPDATE_STAGE}/status.json"; then
            break
        fi
        sleep 2
        waited=$((waited + 2))
    done
    cat "${UPDATE_STAGE}/status.json" 2>/dev/null || echo "No result yet; see ${UPDATE_STAGE}/update.log"
    grep -q '"status": "success"' "${UPDATE_STAGE}/status.json" 2>/dev/null
}

#---  FUNCTION  -------------------------------------------------------------------------------------------------------
#          NAME:  update
#   DESCRIPTION:  update to the latest version or exit if not update available
#----------------------------------------------------------------------------------------------------------------------
update() {
  check_prerequisites
  RPORT_BIN=$(current_binary)
  CURRENT_VERSION=$(current_version)
  TARGET_VERSION=""
  if [ -z "$PKG_URL" ]; then
      require_download_base
      if ! latest_rport_version; then
          throw_fatal "Could not read the latest version from ${RPORT_DOWNLOAD_BASE}/rport/${RELEASE}/VERSION: ${DOWNLOAD_ERROR}"
      fi
      if ! version_newer "$LATEST_VERSION" "$CURRENT_VERSION"; then
          throw_info "Nothing to do. RPort is on the latest version ${CURRENT_VERSION}."
          [ "$ENABLE_TACOSCRIPT" -eq 1 ] && install_tacoscript
          exit 0
      fi
  fi
  # Back up before anything is changed, including the config questions below.
  prepare_stage
  check_scripts
  check_sudo
  cd /tmp

  if [ -n "$PKG_URL" ]; then
      throw_info "Updating from ${PKG_URL}. Checking the current version skipped."
      stage_custom_package
  else
      stage_download
  fi
  if [ -z "$TARGET_VERSION" ]; then
      TARGET_VERSION=$("${UPDATE_STAGE}/new/rport" --version | awk '{print $2}')
  fi
  throw_info "Updating from ${CURRENT_VERSION} to ${TARGET_VERSION}"
  if command -v dpkg >/dev/null 2>&1 && dpkg -s rport >/dev/null 2>&1 && command -v apt-mark >/dev/null 2>&1 && [ "$PKG_KIND" = tarball ]; then
      apt-mark hold rport >/dev/null && throw_info "Package 'rport' put on hold so apt keeps this version."
  fi
  create_sudoers_updates
  detect_interpreters
  enable_monitoring
  enable_lan_monitoring
  enable_file_reception
  insert_watchdog
  [ "$ENABLE_TACOSCRIPT" -eq 1 ] && install_tacoscript

  start_supervisor
  if is_rport_subprocess; then
      throw_info "The update runs in the background, because this script was started by the rport client."
      throw_info "The client restarts; if ${TARGET_VERSION} does not connect within ${HEALTH_TIMEOUT}s, ${CURRENT_VERSION} is restored."
      throw_info "Result: ${UPDATE_STAGE}/status.json, log: ${UPDATE_STAGE}/update.log"
      exit 0
  fi
  throw_info "Waiting for the new client to connect (up to ${HEALTH_TIMEOUT}s, then ${STABLE_SECS}s to confirm) ..."
  if wait_for_supervisor; then
      finish
      return 0
  fi
  fail
  exit 1
}

#---  FUNCTION  -------------------------------------------------------------------------------------------------------
#          NAME:  switch_server
#   DESCRIPTION:  Point the client at this server's connect URLs (RPORT_CONNECT_URLS, from [server] url): the first as
#                 server, the others as fallback_servers. Supervised like an update: if the client does not reconnect,
#                 the previous rport.conf is restored.
#----------------------------------------------------------------------------------------------------------------------
switch_server() {
  check_prerequisites
  RPORT_BIN=$(current_binary)
  CURRENT_VERSION=$(current_version)
  # shellcheck disable=SC2086
  set -- ${RPORT_CONNECT_URLS:-}
  if [ $# -eq 0 ]; then
      throw_fatal "No public connect URL configured on the server ([server] url). Nothing changed."
  fi
  case "$*" in
  *"'"*) throw_fatal "Invalid connect URL: $*" ;;
  esac
  # Check the config can be changed before anything else is touched.
  SWITCH_CHECK=$(mktemp)
  cp "$CONFIG_FILE" "$SWITCH_CHECK"
  if ! set_client_servers "$SWITCH_CHECK" "$@"; then
      rm -f "$SWITCH_CHECK"
      throw_fatal "${CONFIG_FILE} can't be changed. Nothing changed."
  fi
  rm -f "$SWITCH_CHECK"
  prepare_stage
  cp -p "$RPORT_BIN" "${UPDATE_STAGE}/new/rport"
  PKG_KIND=tarball
  TARGET_VERSION=$CURRENT_VERSION
  SWITCH_SERVER=$1
  shift
  CHANGE="server to ${SWITCH_SERVER}"
  [ $# -gt 0 ] && CHANGE="${CHANGE} (fallback $*)"
  set_client_servers "$CONFIG_FILE" "$SWITCH_SERVER" "$@"
  throw_info "Switching the ${CHANGE}"

  start_supervisor
  if is_rport_subprocess; then
      throw_info "The switch runs in the background, because this script was started by the rport client."
      throw_info "The client restarts; if it does not connect within ${HEALTH_TIMEOUT}s, the previous config is restored."
      throw_info "Result: ${UPDATE_STAGE}/status.json, log: ${UPDATE_STAGE}/update.log"
      exit 0
  fi
  throw_info "Waiting for the client to connect (up to ${HEALTH_TIMEOUT}s, then ${STABLE_SECS}s to confirm) ..."
  if wait_for_supervisor; then
      throw_info "Server switched: ${CHANGE}"
      return 0
  fi
  fail
  exit 1
}

#---  FUNCTION  -------------------------------------------------------------------------------------------------------
#          NAME:  ask_yes_no
#   DESCRIPTION:  Ask a question and wait for a confirmation
#    PARAMETERS:  Question to be asked
#----------------------------------------------------------------------------------------------------------------------
ask_yes_no() {
  if [ -z "$1" ]; then
    printf "Do you want to proceed?"
  else
    printf "%s" "$1"
  fi
  echo " (y/n)"
  while read -r INPUT; do
    if echo "$INPUT" | grep -q "^[Yy]"; then
      return 0
    elif echo "$INPUT" | grep -q "^[Nn]"; then
      return 1
    fi
    echo "Type (y/n) or abort with Ctrl-C"
  done
}

#---  FUNCTION  -------------------------------------------------------------------------------------------------------
#          NAME:  insert_scripts
#   DESCRIPTION:  Insert the missing remote scripts block
#----------------------------------------------------------------------------------------------------------------------
insert_scripts() {
  echo "[remote-scripts]
  enabled = ${ENABLE_SCRIPTS}
" >>"$CONFIG_FILE"
}

#---  FUNCTION  -------------------------------------------------------------------------------------------------------
#          NAME:  check_scripts
#   DESCRIPTION:  check if scripts can be activated
#----------------------------------------------------------------------------------------------------------------------
check_scripts() {
  if grep -q remote-scripts "$CONFIG_FILE"; then
    return 0
  fi

  if [ "$ENABLE_SCRIPTS" = 'true' ]; then
    if grep -q "\[remote-scripts\]" "$CONFIG_FILE"; then
        insert_scripts
        return 0
      fi

  fi
  if is_terminal; then
    true
  else
    echo 1>&2 "Please use the switches -x/-d to enable or disable script execution."
    help
    # shellcheck disable=SC2317  # Don't warn about unreachable commands in this function
    exit 1
  fi
  if ask_yes_no "Do you want to activate script execution?"; then
    ENABLE_SCRIPTS=true
    insert_scripts
  fi
}

#---  FUNCTION  -------------------------------------------------------------------------------------------------------
#          NAME:  check_sudo
#   DESCRIPTION:  check if user wants to enable sudo
#----------------------------------------------------------------------------------------------------------------------
check_sudo() {
  if [ -e /etc/sudoers.d/rport-all-cmd ]; then
    return 0
  fi
  if [ "$ENABLE_SUDO" -eq 1 ]; then
    create_sudoers_all
    return 0
  fi
  if [ "$ENABLE_SUDO" -eq 0 ]; then
    return 0
  fi
  if is_terminal; then
    true
  else
    echo 1>&2 "Please use the switches -s/-n to enable or disable sudo rights."
    help
    # shellcheck disable=SC2317  # Don't warn about unreachable commands in this function
    exit 1
  fi
  if ask_yes_no "Do you want to activate sudo rights for RPort remote script execution?"; then
    create_sudoers_all
  fi
}

clean_up() {
  true
}

enable_monitoring() {
  if [ "$(version_to_int "$TARGET_VERSION")" -lt 5000 ]; then
    # Version does not handle monitoring yet.
    return 0
  fi
  if grep -q "\[monitoring\]" "$CONFIG_FILE"; then
    echo "Monitoring already enabled."
    return 0
  fi
  cat <<EOF >>"$CONFIG_FILE"
[monitoring]
  ## The rport client can collect and report performance data of the operating system.
  ## Monitoring is enabled by default
  enabled = true
  ## How often (seconds) monitoring data should be collected.
  ## A value below 60 seconds will be overwritten by the hard-coded default of 60 seconds.
  # interval = 60
  ## RPort monitors the fill level of almost all volumes or mount points.
  ## Change the below defaults to include or exclude volumes or mount points from the monitoring.
  #fs_type_include = ['ext3','ext4','xfs','jfs','ntfs','btrfs','hfs','apfs','exfat','smbfs','nfs']
  ## List of excluded mount points or device letters
  #fs_path_exclude = []
  ## Example:
  # fs_path_exclude = ['/mnt/*','h:']
  ## Having fs_path_exclude_recurse = false the specified path
  ## must match a mountpoint or it will be ignored
  ## Having fs_path_exclude_recurse = true the specified path
  ## can be any folder and all mountpoints underneath will be excluded
  #fs_path_exclude_recurse = false
  ## To avoid monitoring of so-called mount binds,
  ## mount points are identified by the path and device name.
  ## Mountpoints pointing to the same device are ignored.
  ## What appears first in /proc/self/mountinfo is considered as the original.
  ## Applies only to Linux
  #fs_identify_mountpoints_by_device = true
  ## Monitor the bandwidth usage of the following maximum two network cards:
  ## 'net_lan' and 'net_wan'.
  ## You must specify the device name and the maximum speed in Megabits.
  ## On Windows use 'Get-Netadapter' to discover adapter names.
  ## Examples:
  ## net_lan = [ 'eth0' , 1000 ]
  ## net_wan = ['Ethernet0', 1000]
  #net_lan = ['', 1000]
  #net_wan = ['', 1000]
EOF
  echo "Monitoring enabled."
}

insert_watchdog() {
  if [ "$(version_to_int "$TARGET_VERSION")" -lt 8007 ]; then
    # Version does not handle watchdog integration yet.
    echo "Version $TARGET_VERSION does not support watchdog_integration yet"
    return 0
  fi
  if grep -q watchdog_integration "$CONFIG_FILE"; then
    # Watchdog integration already present
    return 0
  else
    WATCHDOG_SNIPPET=$(sed ':a $!{N; ba}; s/\n/\\n/g'<<EOF
  ## Write a state file to {data_dir}/state.json that can be evaluated by external watchdog implementations.
  ## On Linux this also enables the systemd watchdog integration using the systemd notify socket.
  ## Requires max_retry_count = -1 and keep_alive > 0
  ## Disabled by default.
  #watchdog_integration = false
EOF
)
    sed -i "/max_retry_interval/a\\\n${WATCHDOG_SNIPPET}" "$CONFIG_FILE"
  fi
}

#---  FUNCTION  -------------------------------------------------------------------------------------------------------
#          NAME:  finish
#   DESCRIPTION:  print some information
#----------------------------------------------------------------------------------------------------------------------
finish() {
  echo "
#
#  Update of the Procy client (rport) finished: $(rport --version 2>/dev/null) is connected.
#
#  Client log: $(client_log_file), update log: ${UPDATE_STAGE}/update.log
#
"
}

fail() {
  echo "
#
# -------------!!   ERROR  !!-------------
#
# The update did not succeed. The supervisor restores the previous version if the new one does not
# connect; the result above says whether it did.
#
# Investigate with:
#   cat ${UPDATE_STAGE}/update.log
#   systemctl status rport
#   tail /var/log/rport/rport.log
"
  if runs_with_selinux; then
    echo "  Also check your SELinux settings and create a policy for rport."
  fi
}

#---  FUNCTION  -------------------------------------------------------------------------------------------------------
#          NAME:  help
#   DESCRIPTION:  print a help message and exit
#----------------------------------------------------------------------------------------------------------------------
help() {
  cat <<EOF
Usage $0 [OPTION(s)]

Update the current version of RPort to the latest version.

Options:
-h  print this help message
-c  update the rport client, default action
-t  use the latest unstable version (DANGEROUS!)
-u  uninstall the rport client and all configurations and logs
-x  enable script execution in rport.conf
-d  disable script execution in rport.conf
-s  create sudo rules to grant full root access to the rport user
-n  do not change sudo rights (no question asked)
-m  do not install or update tacoscript
-p  No effect; kept for compatibility (packages always come from the downloads site).
-z  Install the rport client tar.gz|deb|rpm from the given URL or local file instead of the downloads site.
    Set PKG_SHA256 to verify its checksum.
-S  Point the client at this server's connect URLs ([server] url): the first as server, the others as
    fallback_servers. Supervised: if the client does not reconnect, the previous rport.conf is restored.

The update is supervised: if the new client does not connect to the server within HEALTH_TIMEOUT
seconds (default 120), the previous binary and config are restored. Result: /var/lib/rport-update/status.json
EOF
  exit 0
}

#
# Read the command line options and map to a function call
#
ACTION=update
PKG_URL=""
ENABLE_TACOSCRIPT=1
ENABLE_SUDO=2
RELEASE=stable
ENABLE_SCRIPTS=undef
ENABLE_FILEREC=0
ENABLE_FILEREC_SUDO=0
NO_REPO=0
while getopts "phcuxdsnmrbtSz:" opt; do
  case "${opt}" in

  h) ACTION=help ;;
  c) ACTION=update ;;
  u) ACTION=uninstall ;;
  x) ENABLE_SCRIPTS=true ;;
  d) ENABLE_SCRIPTS=false ;;
  s) ENABLE_SUDO=1 ;;
  n) ENABLE_SUDO=0 ;;
  t) RELEASE=unstable ;;
  m) ENABLE_TACOSCRIPT=0 ;;
  r) export ENABLE_FILEREC=1 ;;
  b) export ENABLE_FILEREC_SUDO=1 ;;
  p) NO_REPO=1 ;;
  z) PKG_URL="${OPTARG}" ;;
  S) ACTION=switch_server ;;

  \?)
    echo "Option does not exist."
    exit 1
    ;;
  esac # --- end of case ---
done
shift $((OPTIND - 1))
# Packages always come from the downloads site configured on the pairing service;
# -p (no package repository) is kept for compatibility and is always in effect.
NO_REPO=1
$ACTION # Execute the function according to the users decision

# END of templates/linux/update.sh -----------------------------------------------------------------------------------|

