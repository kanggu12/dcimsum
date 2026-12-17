# A plain OpenSSH server with sudo, for the SSH tests (scripts/sshtest.sh builds and runs it).
# Host keys are made when a container starts, so that a new container is a new key.
FROM debian:12
RUN apt-get update \
 && DEBIAN_FRONTEND=noninteractive apt-get install -y --no-install-recommends \
      openssh-server sudo util-linux iproute2 procps dmidecode \
 && rm -rf /var/lib/apt/lists/* \
 && rm -f /etc/ssh/ssh_host_* \
 && mkdir -p /run/sshd
COPY entry.sh /entry.sh
CMD ["sh", "/entry.sh"]
