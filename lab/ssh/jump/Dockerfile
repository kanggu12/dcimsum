# A jump host: an SSH server on both lab networks that lets its one account open TCP connections
# onward, as the hosts that reach a separate BMC network do. Nothing else runs on it.
FROM alpine:3.22
RUN apk add --no-cache openssh-server \
 && ssh-keygen -A \
 && adduser -D -s /bin/sh jump \
 && echo 'jump:Lab-Jump-Pass1' | chpasswd
COPY sshd_config /etc/ssh/sshd_config
EXPOSE 22
CMD ["/usr/sbin/sshd", "-D", "-e"]
# sshd sends its version line to anyone who connects.
HEALTHCHECK --interval=2s --timeout=3s --retries=30 \
  CMD echo | nc -w 1 127.0.0.1 22 | grep -q SSH-2.0
