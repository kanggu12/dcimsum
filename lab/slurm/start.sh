#!/bin/sh
# Start the cluster and serve SSH in front of it. The container is gone with any of them.
set -eu
runuser -u munge -- /usr/sbin/munged
slurmctld
for n in lab1 lab2; do
  mkdir -p "/var/spool/slurmd/$n"
  slurmd -N "$n"
done
# One that works is drained for a reason that has an equals sign and brackets in it, and so is one that
# does not exist.
i=0
until scontrol show node lab2 | grep -q 'State=IDLE'; do
  i=$((i + 1))
  [ "$i" -lt 60 ] || { cat /var/log/slurm*.log; exit 1; }
  sleep 1
done
scontrol update nodename=lab2 state=drain reason='disk sdb: SMART status=FAILED [see ticket 12]'
scontrol update nodename=lab4 state=down reason='no power'
exec /usr/sbin/sshd -D -e
