#!/bin/sh
# Set up the accounts of the SSH tests and run sshd. ROLE is jump or target; PASS is every
# account's password.
#
#   jump          jump: signs in, forwards TCP onward
#   target        probe-none: no sudo
#                 probe-nopw: sudo without a password
#                 probe-pw:   sudo with its password
#                 probe-key:  signs in with a key made here, in /home/probe-key/.ssh/id_ed25519
set -eu
ssh-keygen -A >/dev/null
user() {
  useradd -m -s /bin/sh "$1"
  # chpasswd reads the password on stdin: it never shows in ps or in the container's log.
  printf '%s:%s\n' "$1" "$PASS" | chpasswd
}
case "$ROLE" in
jump)
  user jump
  ;;
target)
  for u in probe-none probe-nopw probe-pw probe-key; do user "$u"; done
  echo 'probe-nopw ALL=(ALL) NOPASSWD: ALL' >/etc/sudoers.d/probe-nopw
  echo 'probe-pw ALL=(ALL) ALL' >/etc/sudoers.d/probe-pw
  chmod 0440 /etc/sudoers.d/probe-nopw /etc/sudoers.d/probe-pw
  install -d -m 0700 -o probe-key -g probe-key /home/probe-key/.ssh
  ssh-keygen -q -t ed25519 -N '' -C probe-key -f /home/probe-key/.ssh/id_ed25519
  cp /home/probe-key/.ssh/id_ed25519.pub /home/probe-key/.ssh/authorized_keys
  chown probe-key:probe-key /home/probe-key/.ssh/authorized_keys
  ;;
esac
unset PASS
exec /usr/sbin/sshd -D -e
