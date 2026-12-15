#!/bin/sh
rm -f /tmp/.X7-lock
Xvfb :7 -screen 0 1280x800x24 & sleep 1
export DISPLAY=:7
xsetroot -solid "#5a3d7a"; xterm -geometry 90x25+60+60 -e sh -c 'echo NLA DESKTOP; exec sh' & openbox &
HASH=$(winpr-hash3 -u admin -d CORP -p Nla-Pass-1 -f default | tail -1)
printf 'admin:CORP::%s:::\n' "$HASH" > /sam
exec freerdp-shadow-cli3 /port:3389 /sec:nla /sam-file:/sam +may-interact /log-level:INFO
