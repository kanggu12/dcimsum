# The sections that need root or show more as root. The probe runs this part once, as root, in a
# shell started with one sudo: sudo remembers a password per parent process, and one shell for
# all of them is one entry in the target's auth log instead of one per command. Without root it
# runs as the signed-in user (AS_ROOT=0): the sections that cannot work at all say noroot, the
# rest show what a user may see.

if [ "${AS_ROOT:-0}" = 1 ]; then
	# One dmidecode for every type the pages show: each call reads the whole table again.
	sec dmidecode dmidecode -t bios -t system -t baseboard -t chassis -t processor -t memory
else
	hdr dmidecode noroot
fi

# lldpd's socket is only open to root and the _lldpd group on most systems. json0 keeps one
# shape: plain json turns a list of one into an object, and a page with one neighbor would read
# differently from a page with two. lldpd before 0.9 only has json.
sec lldp lldpcli -f json0 show neighbors details
case $_r in
0 | absent | noroot) ;;
*) sec lldp-json lldpcli -f json show neighbors details ;;
esac

# The subnet manager that runs the InfiniBand fabric, asked over the first port: it needs the
# adapter's management device, which only root may open.
if [ "${AS_ROOT:-0}" = 1 ]; then
	sec sminfo sminfo
else
	hdr sminfo noroot
fi

# Listening sockets with their processes: only root sees the processes of other users. ss -H
# (no header) is newer than some ss; netstat is what busybox has.
sec ports ss -H -tulnp
case $_r in
0) ;;
absent) sec ports-netstat netstat -tulnp ;;
*) sec ports-old ss -tulnp ;;
esac

# The system crontabs and every user's, each file under a line naming it. The spool folders are
# only readable by root; as a user, the loop shows what it can read.
sec cron sh -c 'for f in /etc/crontab /etc/cron.d/* /var/spool/cron/* /var/spool/cron/crontabs/* /var/spool/cron/tabs/*; do if [ -f "$f" ] && [ -r "$f" ]; then printf "==> %s <==\n" "$f"; cat "$f"; echo; fi; done'

# What each disk says of its own health. -n standby leaves a sleeping disk asleep. smartctl's exit
# code is a set of flags, not a failure, and the loop's is always 0.
if [ "${AS_ROOT:-0}" = 1 ]; then
	if have smartctl; then
		sec smart sh -c 'for d in /sys/block/sd* /sys/block/nvme*n*; do [ -e "$d" ] || continue; n=${d##*/}; printf "==> %s <==\n" "$n"; smartctl -n standby -H -A "/dev/$n"; done; exit 0'
	else
		hdr smart absent
	fi
else
	hdr smart noroot
fi

# Errors the kernel logged since the machine started, the newest 50.
if have journalctl; then
	sec kernel-errors journalctl -k -b -p err -n 50 -q --no-pager -o short-iso
else
	sec kernel-errors-dmesg dmesg -l emerg,alert,crit,err
fi

# Containers that run, under whichever tools are there. A tab between the fields: a name holds
# none.
if have docker || have podman; then
	sec containers sh -c 'for t in docker podman; do command -v $t >/dev/null 2>&1 || continue; printf "==> %s <==\n" $t; $t ps --no-trunc --format "{{.Names}}\t{{.Image}}\t{{.Status}}\t{{.Ports}}"; done'
else
	hdr containers absent
fi
# Kubernetes nodes run theirs under containerd or CRI-O.
sec containers-cri crictl ps -o json

# Settings worth noticing a change in, each file under a line naming it, and the firewall's rules.
# The server hides what looks like a password before it keeps them.
sec config sh -c 'for f in /etc/ssh/sshd_config /etc/ssh/sshd_config.d/*.conf /etc/fstab /etc/exports /etc/hosts /etc/resolv.conf /etc/nsswitch.conf /etc/chrony.conf /etc/chrony/chrony.conf /etc/sysctl.conf /etc/sysctl.d/*.conf /etc/default/grub; do if [ -f "$f" ] && [ -r "$f" ]; then printf "==> %s <==\n" "$f"; cat "$f"; echo; fi; done; exit 0'
if [ "${AS_ROOT:-0}" = 1 ]; then
	if have nft; then
		sec firewall-nft nft list ruleset
	else
		sec firewall-iptables iptables-save
	fi
fi
