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
