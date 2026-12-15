#!/bin/sh
rm -f /var/run/xrdp/*.pid
[ -f /etc/xrdp/own-cert.pem ] || openssl req -x509 -newkey rsa:2048 -nodes -days 365 -subj "/CN=xrdp-test" -keyout /etc/xrdp/own-key.pem -out /etc/xrdp/own-cert.pem 2>/dev/null
chmod 644 /etc/xrdp/own-key.pem
sed -i 's#^certificate=.*#certificate=/etc/xrdp/own-cert.pem#; s#^key_file=.*#key_file=/etc/xrdp/own-key.pem#; s#^security_layer=.*#security_layer=tls#' /etc/xrdp/xrdp.ini
/usr/sbin/xrdp-sesman --nodaemon & 
sleep 1
exec /usr/sbin/xrdp --nodaemon
