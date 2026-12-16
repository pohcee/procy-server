# The SMB server that the tests of this package start with SMB_TEST=docker. What follows the image's name are options of
# smbd, such as --option="server max protocol=SMB2_10".
FROM debian:13-slim
RUN apt-get update -qq && apt-get install -y -qq --no-install-recommends samba samba-common-bin attr >/dev/null
RUN useradd -M other && useradd -M -G other user && useradd -M disabled \
 && for u in user other disabled; do printf 'password\npassword\n' | smbpasswd -a -s $u; done && smbpasswd -d disabled
RUN mkdir -p /data/many /data/sub /private /dfs && chown -R user /data \
 && ln -s 'msdfs:elsewhere\share' /dfs/link && ln -s sub /data/to-sub && ln -s nowhere /data/to-nowhere \
 && mkfifo /data/fifo && mkdir /dfs/folder && chmod 755 /private
COPY smb.conf /etc/samba/smb.conf
ENTRYPOINT ["smbd", "--foreground", "--no-process-group", "--debug-stdout"]
