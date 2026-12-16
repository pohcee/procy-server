#
# Dynamically inserted variables
#
FINGERPRINT="{{ .Fingerprint}}"
CONNECT_URL="{{ .ConnectURL}}"
CLIENT_ID="{{ .ClientID}}"
PASSWORD="{{ .Password}}"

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