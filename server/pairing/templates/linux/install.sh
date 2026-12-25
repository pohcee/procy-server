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
#   DESCRIPTION:  Check if the Procy server is reachable or abort.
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
  echo "Testing the connection to the Procy server on ${CONNECT_URL} failed."
  echo "* Check your internet connection and firewall rules."
  echo "* Check if a transparent HTTP proxy is sniffing and blocking connections."
  echo "* Check if a virus scanner is inspecting HTTP connections."
  abort "FATAL: No connection to the Procy server."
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
    if echo "$FILES_IN_TAR" | grep -qx procy; then
        tar xzf "${DL}" procy
    fi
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
  confirm "Procy client $TARGET_VERSION installed to $EXEC_BIN"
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
        throw_hint "If you have used the RPM or DEB package previously, remove it first using the package manager."
        throw_fatal "No rport.conf file found."
    fi
    confirm "${CONFIG_FILE} created."
}

#---  FUNCTION  -------------------------------------------------------------------------------------------------------
#          NAME:  setup_procy
#   DESCRIPTION:  Put procy beside the client and write procy.json. A deb or rpm brings /usr/bin/procy itself.
#----------------------------------------------------------------------------------------------------------------------
setup_procy() {
  if [ "${PROCY_KIND:-}" = package ]; then
    if [ -f "$PROCY_PKG" ] && rport_owns "$PROCY_PKG"; then
      write_procy_json package "$PROCY_PKG" "$(file_sha256 "$PROCY_PKG")"
    else
      write_procy_json package "" ""
    fi
    return 0
  fi
  install_procy "${TMP_FOLDER}/procy"
  write_procy_json install "$PROCY_RECORD_BIN" "$PROCY_RECORD_SHA"
}

#---  FUNCTION  -------------------------------------------------------------------------------------------------------
#          NAME:  create_user
#   DESCRIPTION:  Create a system user "rport"
#----------------------------------------------------------------------------------------------------------------------
create_user() {
  confirm "Procy client will run as user ${USER}"
  if id "${USER}" >/dev/null 2>&1; then
    confirm "User ${USER} already exist."
  else
    if is_available useradd; then
      useradd -r -d /var/lib/rport -m -s /bin/false -U -c "System user for Procy client" $USER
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
        echo "Installing the systemd service of the Procy client"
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
  echo "Installing the openrc service of the Procy client"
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
  sed -i "s|^\( *\)#*server = .*|\1server = \"${CONNECT_URL}\"|" "$CONFIG_FILE"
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
      echo "Using /etc/machine-id as Procy client id"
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
#   DESCRIPTION:  Execute all needed steps to install the Procy client
#----------------------------------------------------------------------------------------------------------------------
install_client() {
  echo "Installing Procy client"
  print_distro
  if runs_with_selinux && [ "$SELINUX_FORCE" -ne 1 ]; then
    echo ""
    echo "Your system has SELinux enabled. This installer will not create the needed policies."
    echo "Procy client will not connect with out the right policies."
    echo "Excute '$0 ${RAW_ARGS} -l' to skip this warning and install anyways. You must create the polcies later."
    exit 1
  fi
  test_connection
  # The config of an earlier install is kept as it is (not the example a package brings with it now).
  CONFIG_EXISTED=0
  [ -e "${CONF_DIR}/rport.conf" ] && CONFIG_EXISTED=1
  if [ -n "$PKG_URL" ]; then
          if is_debian; then
              install_from_deb_download
              PROCY_KIND=package
          elif is_rhel; then
              install_from_rpm_download
              PROCY_KIND=package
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
  if [ "$CONFIG_EXISTED" -eq 1 ]; then
    # Editing it again would add its keys twice, and the client would no longer start.
    throw_info "${CONFIG_FILE} exists and is kept, with its credentials. To pair this device again, uninstall first (-u)."
  else
    prepare_config
  fi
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
  # after the client runs: procy must not get in its way (for example on a full disk)
  setup_procy || throw_warning "Setting up procy failed. The Procy client is installed."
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
    echo 2>&1 "[!] The Procy client very likely failed to start."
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
-u  Uninstall the Procy client and all configurations and logs.
-x  Enable unrestricted command execution in rport.conf.
-s  Create sudo rules to grant full root access to the rport user.
-r  Enable file reception. (sending files from server to client)
-b  Create sudo rule for file reception to give full filesystem write access. Requires -r.
-a  <USER> Use a different user account than 'rport'. Will be created if not present.
-i  Install Tacoscript along with the Procy client.
-l  Install with SELinux enabled.
-g <TAG> Add an extra tag to the client.
-d Do not use /etc/machine-id to identify this machine. A random UUID will be used instead.
-p  No effect; kept for compatibility (packages always come from the downloads site).
-z  Download the Procy client tar.gz from the given URL instead of the downloads site. See environment variables.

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
#  Installation of the Procy client finished.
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
# Installation of the Procy client finished with errors.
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
