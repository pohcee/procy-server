# A desktop that insists on NLA, from FreeRDP: user admin, domain CORP, password Nla-Pass-1. No Windows, but the same
# sign-in protocol (CredSSP with NTLM).
FROM debian:trixie-slim
RUN apt-get update && apt-get install -y --no-install-recommends freerdp3-shadow-x11 winpr3-utils xvfb openbox xterm x11-apps x11-xserver-utils openssl procps fonts-dejavu-core && apt-get clean
COPY run.sh /run.sh
CMD ["/run.sh"]
