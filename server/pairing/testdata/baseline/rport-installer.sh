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

## BEGINNING of rendered template templates/linux/installer_vars.sh
#
# Dynamically inserted variables
#
FINGERPRINT="@@FINGERPRINT@@"
CONNECT_URL="@@CONNECT@@"
CLIENT_ID="@@CLIENTID@@"
PASSWORD="@@PASSWORD@@"

#
# Global static installer vars
#
TMP_FOLDER=/tmp/rport-install
FORCE=1
USE_ALTERNATIVE_MACHINEID=0
LOG_DIR=/var/log/rport
LOG_FILE=${LOG_DIR}/rport.log
# Time for failed downloads and their pauses: somebody waits for the installer (see download in functions.sh)
DOWNLOAD_RETRY_SECS=45
## END of rendered template templates/linux/installer_vars.sh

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


# BEGINNING of templates/linux/install.sh ----------------------------------------------------------------------------|

set -e
#---  FUNCTION  -------------------------------------------------------------------------------------------------------
#          NAME:  prepare
#   DESCRIPTION:  Create a temporary folder and prepare the system to execute the installation
#----------------------------------------------------------------------------------------------------------------------
prepare() {
  test -e "${TMP_FOLDER}" && rm -rf "${TMP_FOLDER}"
  mkdir "${TMP_FOLDER}"
  cd "${TMP_FOLDER}"
}

#---  FUNCTION  -------------------------------------------------------------------------------------------------------
#          NAME:  cleanup
#   DESCRIPTION:  Remove the temporary folder and cleanup any leftovers after script has ended
#----------------------------------------------------------------------------------------------------------------------
clean_up() {
  cd /tmp
  rm -rf "${TMP_FOLDER}"
}

#---  FUNCTION  -------------------------------------------------------------------------------------------------------
#          NAME:  test_connection
#   DESCRIPTION:  Check if the RPort server is reachable or abort.
#----------------------------------------------------------------------------------------------------------------------
test_connection() {
  if ! is_available curl; then
    echo "No curl found; skipping the connection test."
    return 0
  fi
  conn_try=1
  while :; do
    # "Connected to" became "Established connection to" in recent versions of curl
    if CONN_TEST=$(curl -vIs -m5 "${CONNECT_URL}" 2>&1) ||
      echo "${CONN_TEST}" | grep -qE "Connected to|Established connection to"; then
      confirm "${CONNECT_URL} is reachable. All good."
      return 0
    fi
    [ "$conn_try" -ge 4 ] && break
    echo "No connection to ${CONNECT_URL} yet; trying again." >&2
    sleep $((conn_try + $(random_number) % 2))
    conn_try=$((conn_try + 1))
  done
  echo "$CONN_TEST"
  echo ""
  echo "Testing the connection to the RPort server on ${CONNECT_URL} failed."
  echo "* Check your internet connection and firewall rules."
  echo "* Check if a transparent HTTP proxy is sniffing and blocking connections."
  echo "* Check if a virus scanner is inspecting HTTP connections."
  abort "FATAL: No connection to the RPort server."
}

#---  FUNCTION  -------------------------------------------------------------------------------------------------------
#          NAME:  download_and_extract
#   DESCRIPTION:  Download the client package from the downloads site configured on the pairing
#                 service (RPORT_DOWNLOAD_BASE), verify its checksum and unpack to the temp folder
#----------------------------------------------------------------------------------------------------------------------
download_and_extract() {
  cd "${TMP_FOLDER}"
  require_download_base
  DL_FILE="rport_linux_${ARCH}.tar.gz"
  DL_URL="${RPORT_DOWNLOAD_BASE}/rport/${RELEASE}/${DL_FILE}"
  # Download the tar.gz package
  download "${DL_URL}" rport.tar.gz || abort "Download of ${DL_URL} failed: ${DOWNLOAD_ERROR}."
  verify_rport_download rport.tar.gz "${DL_FILE}"
  # Unpack
  tar xzf rport.tar.gz
}

#---  FUNCTION  -------------------------------------------------------------------------------------------------------
#          NAME:  download_and_extract_from_url
#   DESCRIPTION:  Download the package from any URL and unpack to the temp folder
#----------------------------------------------------------------------------------------------------------------------
download_and_extract_from_url() {
    cd "${TMP_FOLDER}"
    ARCH=$(uname -m)
    DL_AUTH=""
    DL="rport.tar.gz"
    # Use a specific version
    if echo "$PKG_URL" | grep -q -E "^https?:\/\/.*\_linux_${ARCH}.tar.gz"; then
        DOWNLOAD_URL="$PKG_URL"
    else
        echo "PKG_URL does not match 'http(s)://... _linux_${ARCH}.tar.gz'"
        abort "Invalid download URL."
    fi
    if [ -n "$RPORT_INSTALLER_DL_USERNAME" ] && [ -n "$RPORT_INSTALLER_DL_PASSWORD" ]; then
        DL_AUTH="${RPORT_INSTALLER_DL_USERNAME}:${RPORT_INSTALLER_DL_PASSWORD}"
        confirm "Download will use HTTP basic authentication"
    fi
    echo "Downloading from ${DOWNLOAD_URL}"
    [ -e "${DL}" ] && rm -f "${DL}"
    download "${DOWNLOAD_URL}" "${DL}" "${DL_AUTH}" || abort "Download of ${DOWNLOAD_URL} failed: ${DOWNLOAD_ERROR}."
    echo "Verifying download"
    FILES_IN_TAR=$(tar tzf "${DL}")
    confirm "Package contains $(echo "$FILES_IN_TAR" | wc -w) files"
    tar xzf "${DL}" rport
    tar xzf "${DL}" rport.example.conf
    rm -f "${DL}"
}
#---  FUNCTION  -------------------------------------------------------------------------------------------------------
#          NAME:  install_bin
#   DESCRIPTION:  Install a binary located in the temp folder to /usr/local/bin
#    PARAMETERS:  binary name relative to the temp folder
#----------------------------------------------------------------------------------------------------------------------
install_bin() {
  EXEC_BIN=/usr/local/bin/${1}
  if [ -e "$EXEC_BIN" ]; then
    if [ "$FORCE" -eq 0 ]; then
      abort "${EXEC_BIN} already exists. Use -f to overwrite."
    fi
  fi
  mv "${TMP_FOLDER}/${1}" "${EXEC_BIN}"
  confirm "${1} installed to ${EXEC_BIN}"
  TARGET_VERSION=$(${EXEC_BIN} --version | awk '{print $2}')
  confirm "RPort $TARGET_VERSION installed to $EXEC_BIN"
}

#---  FUNCTION  -------------------------------------------------------------------------------------------------------
#          NAME:  install_config
#   DESCRIPTION:  Install an example config located in the temp folder to /etc/rport
#    PARAMETERS:  config name relative to the temp folder without suffix .example.conf
#----------------------------------------------------------------------------------------------------------------------
install_config() {
    test -e "$CONF_DIR" || mkdir "$CONF_DIR"
    CONFIG_FILE=${CONF_DIR}/${1}.conf
    if [ -e "${CONFIG_FILE}" ]; then
        true
    elif [ -e "${TMP_FOLDER}/rport.example.conf" ]; then
        mv "${TMP_FOLDER}/rport.example.conf" "${CONFIG_FILE}"
    else
        throw_hint "If you have used the RPort RPM or DEB package previously, remove it first using the package manager."
        throw_fatal "No rport.conf file found."
    fi
    confirm "${CONFIG_FILE} created."
}

#---  FUNCTION  -------------------------------------------------------------------------------------------------------
#          NAME:  create_user
#   DESCRIPTION:  Create a system user "rport"
#----------------------------------------------------------------------------------------------------------------------
create_user() {
  confirm "RPort will run as user ${USER}"
  if id "${USER}" >/dev/null 2>&1; then
    confirm "User ${USER} already exist."
  else
    if is_available useradd; then
      useradd -r -d /var/lib/rport -m -s /bin/false -U -c "System user for rport client" $USER
    elif is_available adduser; then
      addgroup rport
      adduser -h /var/lib/rport -s /bin/false -G rport -S -D $USER
    else
      abort "No command found to add a user"
    fi
  fi
#  test -e "$LOG_DIR" || mkdir -p "$LOG_DIR"
#  test -e /var/lib/rport/scripts || mkdir -p /var/lib/rport/scripts
#  chown "${USER}":root "$LOG_DIR"
#  chown "${USER}":root /var/lib/rport/scripts
#  chmod 0700 /var/lib/rport/scripts
#  chown "${USER}":root "$CONFIG_FILE"
#  chmod 0640 "$CONFIG_FILE"
#  chown root:root /usr/local/bin/rport
#  chmod 0755 /usr/local/bin/rport
}

set_file_and_dir_owner() {
    test -e "$LOG_DIR" || mkdir -p "$LOG_DIR"
    test -e /var/lib/rport/scripts || mkdir -p /var/lib/rport/scripts
    chown "${USER}":root "$LOG_DIR"
    chown "${USER}":root /var/lib/rport/scripts
    chmod 0700 /var/lib/rport/scripts
    chown "${USER}":root "$CONFIG_FILE"
    chmod 0640 "$CONFIG_FILE"
    if [ -e /usr/local/bin/rport ]; then
        chown root:root /usr/local/bin/rport
        chmod 0755 /usr/local/bin/rport
    fi
}

#---  FUNCTION  -------------------------------------------------------------------------------------------------------
#          NAME:  create_systemd_service
#   DESCRIPTION:  Install a systemd service file
#----------------------------------------------------------------------------------------------------------------------
create_systemd_service() {
    if [ -e /lib/systemd/system/rport.service ]; then
        echo "Systemd service already present."
    else
        echo "Installing systemd service for rport"
        test -e /etc/systemd/system/rport.service && rm -f /etc/systemd/system/rport.service
        /usr/local/bin/rport --service install --service-user "${USER}" --config /etc/rport/rport.conf
    fi
    start_rport
}

#---  FUNCTION  -------------------------------------------------------------------------------------------------------
#          NAME:  create_openrc_service
#   DESCRIPTION:  Install a oprnrc service file
#----------------------------------------------------------------------------------------------------------------------
create_openrc_service() {
  echo "Installing openrc service for rport"
  cat <<EOF >/etc/init.d/rport
#!/sbin/openrc-run
command="/usr/local/bin/rport"
command_args="-c /etc/rport/rport.conf"
command_user="${USER}"
command_background=true
pidfile=/var/run/rport.pid
EOF
  chmod 0755 /etc/init.d/rport
  rc-service rport start
  rc-update add rport default
}

#---  FUNCTION  -------------------------------------------------------------------------------------------------------
#          NAME:  prepare_server_cofnig
#   DESCRIPTION:  Make changes to the example config to give the user a better starting point
#----------------------------------------------------------------------------------------------------------------------
prepare_config() {
  echo "Preparing $CONFIG_FILE"
  sed -i "s|#*server = .*|server = \"${CONNECT_URL}\"|g" "$CONFIG_FILE"
  sed -i "s/#*auth = .*/auth = \"${CLIENT_ID}:${PASSWORD}\"/g" "$CONFIG_FILE"
  sed -i "s/#*fingerprint = .*/fingerprint = \"${FINGERPRINT}\"/g" "$CONFIG_FILE"
  sed -i "s/#*log_file = .*C.*Program Files.*/""/g" "$CONFIG_FILE"
  sed -i "s/#*log_file = /log_file = /g" "$CONFIG_FILE"
  sed -i "s|#updates_interval = '4h'|updates_interval = '4h'|g" "$CONFIG_FILE"
  if [ "$ENABLE_COMMANDS" -eq 1 ]; then
    sed -i "s/#allow = .*/allow = ['.*']/g" "$CONFIG_FILE"
    sed -i "s/#deny = .*/deny = []/g" "$CONFIG_FILE"
    sed -i '/^\[remote-scripts\]/a \ \ enabled = true' "$CONFIG_FILE"
    sed -i "s|# script_dir = '/var/lib/rport/scripts'|script_dir = '/var/lib/rport/scripts'|g" "$CONFIG_FILE"
  else
    sed -i '/^\[remote-commands\]/a \ \ enabled = false' "$CONFIG_FILE"
  fi

  # Set the hostname.
  if grep -Eq "\s+use_hostname = true" "$CONFIG_FILE"; then
    # For versions >= 0.5.9
    # Just insert an example.
    sed -i "s/#name = .*/#name = \"$(get_hostname)\"/g" "$CONFIG_FILE"
  else
    # Older versions
    # Insert a hardcoded name
    sed -i "s/#*name = .*/name = \"$(get_hostname)\"/g" "$CONFIG_FILE"
  fi

  # Set the machine_id
  if [ -n "$MACHINE_ID" ]; then
    #User wants a hard-coded client id
    sed -i "s/.*use_system_id = .*/  use_system_id = false/g" "$CONFIG_FILE"
    sed -i "s/#id = .*/id = \"$MACHINE_ID\"/g" "$CONFIG_FILE"
    echo "Using a random hard-coded client id not based on /etc/machine-id"
  else
    if grep -Eq "\s+use_system_id = true" "$CONFIG_FILE" && [ -e /etc/machine-id ]; then
      # Versions >= 0.5.9 read it dynamically, nothing to do here
      echo "Using /etc/machine-id as rport client id"
    else
      # Older versions need a hard-coded id in the rport.conf, preferably based on /etc/machine-id
      sed -i "s/#id = .*/id = \"$(machine_id)\"/g" "$CONFIG_FILE"
    fi
  fi

  # Activate client attributes
    if get_geodata; then
        LABELS="\"city\":\"${CITY}\", \"country\":\"${COUNTRY}\""
    fi
    if [ -n "$XTAG" ]; then
        XTAG="\"$XTAG\""
    fi
    CLIENT_ATTRIBUTES="/var/lib/rport/client_attributes.json"
    if [ -e /var/lib/rport ]; then
        true
    else
        mkdir /var/lib/rport
        chown "${USER}":root /var/lib/rport
    fi
    cat <<EOF >$CLIENT_ATTRIBUTES
{
  "tags": [${TAGS}],
  "labels": { ${LABELS} }
}
EOF
    sed -i "s|#attributes_file_path = \"/var/.*|attributes_file_path = \"${CLIENT_ATTRIBUTES}\"|g" "$CONFIG_FILE"
    chown "${USER}" "${CLIENT_ATTRIBUTES}"
}

#---  FUNCTION  -------------------------------------------------------------------------------------------------------
#          NAME:  get_hostname
#   DESCRIPTION:  Try to get the hostname from various sources
#----------------------------------------------------------------------------------------------------------------------
get_hostname() {
  hostname -f 2>/dev/null && return 0
  hostname 2>/dev/null && return 0
  cat /etc/hostname 2>/dev/null && return 0
  LANG=en hostnamectl | grep hostname | grep -v 'n/a' | cut -d':' -f2 | tr -d ' '
}

#---  FUNCTION  -------------------------------------------------------------------------------------------------------
#          NAME:  machine_id
#   DESCRIPTION:  Try to get a unique machine id form different locations.
#                 Generate one based on the hostname as a fallback.
#----------------------------------------------------------------------------------------------------------------------
machine_id() {
  if [ -e /etc/machine-id ]; then
    cat /etc/machine-id
    return 0
  fi

  if [ -e /var/lib/dbus/machine-id ]; then
    cat /var/lib/dbus/machine-id
    return 0
  fi

  alt_machine_id
}

alt_machine_id() {
  ip a | grep ether | md5sum | awk '{print $1}'
}

#---  FUNCTION  -------------------------------------------------------------------------------------------------------
#          NAME:  install_client
#   DESCRIPTION:  Execute all needed steps to install the rport client
#----------------------------------------------------------------------------------------------------------------------
install_client() {
  echo "Installing rport client"
  print_distro
  if runs_with_selinux && [ "$SELINUX_FORCE" -ne 1 ]; then
    echo ""
    echo "Your system has SELinux enabled. This installer will not create the needed policies."
    echo "Rport will not connect with out the right policies."
    echo "Excute '$0 ${RAW_ARGS} -l' to skip this warning and install anyways. You must create the polcies later."
    exit 1
  fi
  test_connection
  if [ -n "$PKG_URL" ]; then
          if is_debian; then
              install_from_deb_download
          elif is_rhel; then
              install_from_rpm_download
          else
              download_and_extract_from_url
              install_bin rport
          fi
      else
          download_and_extract
          install_bin rport
  fi
#  install_bin rport
  create_user
  install_config rport
  prepare_config
  enable_lan_monitoring
  detect_interpreters
  set_file_and_dir_owner
  if is_available openrc; then
    create_openrc_service
  else
    create_systemd_service
  fi
  create_sudoers_updates
  [ "$ENABLE_SUDO" -eq 1 ] && create_sudoers_all
  [ "$INSTALL_TACO" -eq 1 ] && install_tacoscript
  verify_and_terminate
}

#---  FUNCTION  -------------------------------------------------------------------------------------------------------
#          NAME:  verify_and_terminate
#   DESCRIPTION:  Verify the installation has succeeded
#----------------------------------------------------------------------------------------------------------------------
verify_and_terminate() {
  sleep 1
  if pgrep rport >/dev/null 2>&1; then
    if check_log; then
      finish
      return 0
    elif [ $? -eq 1 ] && [ "$USE_ALTERNATIVE_MACHINEID" -ne 1 ]; then
      USE_ALTERNATIVE_MACHINEID=1
      use_alternative_machineid
      verify_and_terminate
      return 0
    fi
  fi
  fail
}

use_alternative_machineid() {
  # If the /etc/machine-id is already used, use an alternative unique id
  stop_rport
  rm -f "$LOG_FILE"
  echo "Creating a unique id based on the mac addresses of the network cards."
  sed -i "s/^id = .*/id = \"$(alt_machine_id)\"/g" "$CONFIG_FILE"
  start_rport
}

#---  FUNCTION  -------------------------------------------------------------------------------------------------------
#          NAME:  get_geodata
#   DESCRIPTION:  Retrieve the Country and the city of the currently used public IP address
#----------------------------------------------------------------------------------------------------------------------
get_geodata() {
  GEODATA=""
  GEOSERVICE_URL="http://ip-api.com/line/?fields=status,country,city"
  if is_available curl; then
    GEODATA=$(curl -m2 -Ss "${GEOSERVICE_URL}" 2>/dev/null)
  else
    GEODATA=$(wget --timeout=2 -O - -q "${GEOSERVICE_URL}" 2>/dev/null)
  fi
  if echo "$GEODATA" | grep -q "^success"; then
    CITY="$(echo "$GEODATA" | head -n3 | tail -n1)"
    COUNTRY="$(echo "$GEODATA" | head -n2 | tail -n1)"
    GEODATA="1"
    return 0
  else
    return 1
  fi
}

#---  FUNCTION  -------------------------------------------------------------------------------------------------------
#          NAME:  check_log
#   DESCRIPTION:  Check the log file for proper operation or common errors
#----------------------------------------------------------------------------------------------------------------------
check_log() {
  if [ -e "$LOG_FILE" ]; then
    true
  else
    echo 2>&1 "[!] Logfile $LOG_FILE does not exist."
    echo 2>&1 "[!] RPOrt very likely failed to start."
    return 4
  fi
  if grep -q "client id .* is already in use" "$LOG_FILE"; then
    echo ""
    echo 2>&1 "[!] Configuration error: client id is already in use."
    echo 2>&1 "[!] Likely you have systems with an duplicated machine-id in your network."
    echo ""
    return 1
  elif grep -q "Connection error: websocket: bad handshake" "$LOG_FILE"; then
    echo ""
    echo 2>&1 "[!] Connection error: websocket: bad handshake"
    echo "Check if transparent proxies are interfering outgoing http connections."
    return 2
  elif tac "$LOG_FILE" | grep error; then
    return 3
  fi

  return 0
}

#---  FUNCTION  -------------------------------------------------------------------------------------------------------
#          NAME:  help
#   DESCRIPTION:  print a help message and exit
#----------------------------------------------------------------------------------------------------------------------
help() {
  cat <<EOF
Usage $0 [OPTION(s)]

Options:
-h  Print this help message.
-f  Force  overwriting existing files and configurations.
-t  Use the latest unstable version (DANGEROUS!).
-u  Uninstall the rport client and all configurations and logs.
-x  Enable unrestricted command execution in rport.conf.
-s  Create sudo rules to grant full root access to the rport user.
-r  Enable file reception. (sending files from server to client)
-b  Create sudo rule for file reception to give full filesystem write access. Requires -r.
-a  <USER> Use a different user account than 'rport'. Will be created if not present.
-i  Install Tacoscript along with the RPort client.
-l  Install with SELinux enabled.
-g <TAG> Add an extra tag to the client.
-d Do not use /etc/machine-id to identify this machine. A random UUID will be used instead.
-p  No effect; kept for compatibility (packages always come from the downloads site).
-z  Download the rport client tar.gz from the given URL instead of the downloads site. See environment variables.

Environment variables:
  If RPORT_INSTALLER_DL_USERNAME and RPORT_INSTALLER_DL_PASSWORD are set, downloads of custom packages triggered with
  '-z' are initiated with HTTP basic authentication.

EOF
  exit 0
}

#---  FUNCTION  -------------------------------------------------------------------------------------------------------
#          NAME:  finish
#   DESCRIPTION:  print some information
#----------------------------------------------------------------------------------------------------------------------
finish() {
  echo "
#
#  Installation of rport finished.
#
#  This client is now connected to $SERVER
#
#  Look at $CONFIG_FILE and explore all options.
#  Logs are written to /var/log/rport/rport.log.
#

Thanks for using
   ____                   _____  _____           _
  / __ \                 |  __ \|  __ \         | |
 | |  | |_ __   ___ _ __ | |__) | |__) |__  _ __| |_
 | |  | | '_ \ / _ \ '_ \|  _  /|  ___/ _ \| '__| __|
 | |__| | |_) |  __/ | | | | \ \| |  | (_) | |  | |_
  \____/| .__/ \___|_| |_|_|  \_\_|   \___/|_|   \__|
        | |
        |_|

"
}

fail() {
  echo "
#
# -------------!!   ERROR  !!-------------
#
# Installation of openrport finished with errors.
#

Try the following to investigate:
1) systemctl rport status

2) tail /var/log/rport/rport.log

"
  if runs_with_selinux; then
    echo "
3) Check your SELinux settings and create a policy for rport."
  fi
}

#----------------------------------------------------------------------------------------------------------------------
#                                               END OF FUNCTION DECLARATION
#----------------------------------------------------------------------------------------------------------------------

#
# Check for prerequisites
#
check_prerequisites

MANDATORY="SERVER FINGERPRINT CLIENT_ID PASSWORD"
for VAR in $MANDATORY; do
  if eval "[ -z $${VAR} ]"; then
    abort "Variable \$${VAR} not set."
  fi
done

#
# Read the command line options and map to a function call
#
RAW_ARGS=$*
ACTION=install_client
ENABLE_COMMANDS=0
ENABLE_SUDO=0
RELEASE=stable
INSTALL_TACO=0
SELINUX_FORCE=0
ENABLE_FILEREC=0
ENABLE_FILEREC_SUDO=0
XTAG=""
NO_REPO=0
while getopts 'phvfcsuxstildrba:g:z:' opt; do
  case "${opt}" in

  h)
    help
    exit 0
    ;;
  f) FORCE=1 ;;
  v)
    echo "$0 -- Version $VERSION"
    exit 0
    ;;
  c) ACTION=install_client ;;
  u) ACTION=uninstall ;;
  x) ENABLE_COMMANDS=1 ;;
  s) ENABLE_SUDO=1 ;;
  t) RELEASE=unstable ;;
  i) INSTALL_TACO=1 ;;
  l) SELINUX_FORCE=1 ;;
  r) ENABLE_FILEREC=1 ;;
  b) ENABLE_FILEREC_SUDO=1 ;;
  a) USER=${OPTARG} ;;
  g) XTAG=${OPTARG} ;;
  z) export PKG_URL="${OPTARG}" ;;
  d) MACHINE_ID=$(gen_uuid) ;;
  p) NO_REPO=1 ;;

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
prepare  # Prepare the system
$ACTION  # Execute the function according to the users decision
clean_up # Clean up the system

# END of templates/linux/install.sh ----------------------------------------------------------------------------------|

