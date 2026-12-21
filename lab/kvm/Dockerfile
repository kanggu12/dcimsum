# A BMC's graphical console: a screen of its own (Xvfb) with a picture on it, served over plain VNC
# on TCP 5900 with a password (x11vnc), as many BMCs serve their KVM. It is on the internal network,
# so a server on mgmt reaches it only through the jump host.
FROM debian:bookworm-slim
RUN apt-get update \
 && apt-get install -y --no-install-recommends xvfb x11vnc x11-xserver-utils netcat-openbsd \
 && rm -rf /var/lib/apt/lists/*
COPY start.sh /start.sh
EXPOSE 5900
CMD ["/bin/sh", "/start.sh"]
# A VNC server says its version to anyone who connects.
HEALTHCHECK --interval=2s --timeout=3s --retries=30 \
  CMD nc -w 1 127.0.0.1 5900 </dev/null | grep -q RFB
