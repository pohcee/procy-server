# A Linux desktop behind xrdp (TLS, no NLA): user desk, password Desk-Pass-1.
FROM debian:trixie-slim
RUN apt-get update && apt-get install -y --no-install-recommends xrdp xorgxrdp openbox xterm dbus-x11 x11-xserver-utils procps openssl fonts-dejavu-core && apt-get clean
RUN useradd -m -s /bin/bash desk && echo 'desk:Desk-Pass-1' | chpasswd
RUN printf '#!/bin/sh\nxsetroot -solid "#24506b"\nxterm -geometry 100x30+40+40 &\nexec openbox\n' > /etc/xrdp/startwm.sh && chmod +x /etc/xrdp/startwm.sh
COPY run.sh /run.sh
CMD ["/run.sh"]
