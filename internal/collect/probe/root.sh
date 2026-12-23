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

# The address and the MAC of the machine's own BMC, asked over the wires between the two: that is how a BMC
# nobody has recorded is found, and how one recorded for another machine is noticed. Of its log only the last
# entries, and only where nobody else reads it (DCIMSUM_OWN_BMC): each is a question that a slow BMC takes its
# time for, with the kernel waiting. list and not elist, which reads every sensor of the machine first.
if [ "${AS_ROOT:-0}" = 1 ] && [ -e /dev/ipmi0 ]; then
	sec ipmi-lan ipmitool lan print
	if [ "${DCIMSUM_OWN_BMC:-0}" = 1 ] && have ipmitool; then
		# In UTC, as some versions write the time in the zone of the machine and say so, and others do not.
		sec ipmi-sel env TZ=UTC0 ipmitool sel list last 20
	fi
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

# What each InfiniBand port is plugged into, as LLDP tells it for Ethernet. Two questions go out of
# the port to whatever is at the other end of its cable, and no further: a sweep of the fabric from
# each of a thousand machines on it would be a thousand sweeps. The answer names the node, and the
# port of it that the question came in by. A port that is down has nobody to ask.
if [ "${AS_ROOT:-0}" = 1 ]; then
	if have smpquery; then
		sec ib-neighbors sh -c 'for p in /sys/class/infiniband/*/ports/*; do case $(cat "$p/link_layer" 2>/dev/null) in Ethernet) continue ;; esac; case $(cat "$p/state" 2>/dev/null) in ""|0:*|1:*) continue ;; esac; n=${p##*/}; c=${p%/ports/*}; c=${c##*/}; printf "==> %s/%s <==\n" "$c" "$n"; smpquery -C "$c" -P "$n" -t 200 -D nodeinfo "0,$n" && smpquery -C "$c" -P "$n" -t 200 -D nodedesc "0,$n"; done; exit 0'
	else
		hdr ib-neighbors absent
	fi
else
	hdr ib-neighbors noroot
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
	if stuck smartctl; then
		hdr smart stuck
	elif have smartctl; then
		sec smart sh -c 'for d in /sys/block/sd* /sys/block/nvme*n*; do [ -e "$d" ] || continue; n=${d##*/}; printf "==> %s <==\n" "$n"; smartctl -n standby -H -A "/dev/$n"; done; exit 0'
	else
		hdr smart absent
	fi
else
	hdr smart noroot
fi

# Hardware RAID, asked of the maker's own tool where one is installed, in PATH or where its package
# puts it: StorCLI for Broadcom's controllers, PercCLI for the same ones as Dell sells them, SSACLI
# (HPSSACLI before it) for HPE's. nolog keeps the first two from writing a log file.

# megaraid NAME TOOL asks one of the first two, and is false when it has no controller to tell of.
megaraid() {
	sec "$1" "$2" /cALL show all J nolog
	case $_o in
	*'"Response Data"'*) ;;
	*) return 1 ;;
	esac
	_all=$_o
	sec "$1-arrays" "$2" /cALL/vALL show all J nolog
	sec "$1-disks" "$2" /cALL/eALL/sALL show all J nolog
	# How far a rebuild is, only where there is one.
	case $_all in
	*'"Rbld"'*) sec "$1-rebuild" "$2" /cALL/eALL/sALL show rebuild J nolog ;;
	esac
	# Disks wired straight to the controller are in no enclosure, and are asked for without one.
	case $_all in
	*'"EID:Slt" : " :'* | *'"EID:Slt":" :'*) sec "$1-disks-direct" "$2" /cALL/sALL show all J nolog ;;
	esac
	return 0
}
raid=noroot
if [ "${AS_ROOT:-0}" = 1 ]; then
	raid=absent
	told=
	for t in storcli64 storcli /opt/MegaRAID/storcli/storcli64 /opt/MegaRAID/storcli/storcli; do
		have "$t" || continue
		raid=0
		megaraid storcli "$t" && told=1
		break
	done
	# A controller is told of once: by PercCLI only where StorCLI is not there or knows none.
	for t in perccli64 perccli /opt/MegaRAID/perccli/perccli64 /opt/MegaRAID/perccli/perccli; do
		[ -z "$told" ] && have "$t" || continue
		raid=0
		megaraid perccli "$t"
		break
	done
	for t in ssacli hpssacli /opt/smartstorageadmin/ssacli/bin/ssacli /opt/hp/hpssacli/bld/hpssacli; do
		have "$t" || continue
		raid=0
		sec ssacli "$t" ctrl all show config detail
		break
	done
fi
# Whether a tool was looked for and found; what it said is in its own sections.
hdr raid $raid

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
