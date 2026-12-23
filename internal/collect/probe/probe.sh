# dcimsum probe. It reads what a machine is and changes nothing on it: no file is written, no
# setting is changed, no service is touched. It runs under any POSIX sh (dash, bash, busybox ash)
# and prints sections, each a header line and the raw output of one command. The server parses
# them; nothing is parsed here.
#
# The server sends this text on stdin to "sh -s", after a few lines that set:
#   DCIMSUM_NONCE  a random word for this run, in every header
#   DCIMSUM_SUDO   none, nopasswd or password: how sudo works for the account
#   DCIMSUM_PW     the account's password, for DCIMSUM_SUDO=password only
#   DCIMSUM_LIB    the helpers (lib.sh)
#   DCIMSUM_ROOT   the sections that need root (root.sh)
#   DCIMSUM_STATE  the sections that say how the machine is doing now (state.sh)
# Every command reads /dev/null as its input: the rest of this script is on stdin, and a command
# that read stdin would eat it.

N=${DCIMSUM_NONCE:-0}
eval "$DCIMSUM_LIB"

# Who runs this, and whether root is reachable. sudo is asked once here; a refusal makes the
# root sections say noroot instead of failing one by one (each failure is a line in the target's
# auth log, and some sites mail every one to their admins).
uid=$(id -u 2>/dev/null)
ROOT=none
if [ "$uid" = 0 ]; then
	ROOT=root
elif [ "${DCIMSUM_SUDO:-none}" != none ]; then
	ROOT=refused
	if have sudo; then
		if [ "$DCIMSUM_SUDO" = password ] && [ -n "${DCIMSUM_PW:-}" ]; then
			# printf is built into the shell: the password is in no process's arguments.
			# -p '' keeps the prompt out of the output; -v only checks it, and sudo then
			# remembers it for this shell's children.
			printf '%s\n' "$DCIMSUM_PW" | sudo -S -p '' -v >/dev/null 2>&1
		fi
		if sudo -n true </dev/null >/dev/null 2>&1; then
			ROOT=sudo
		fi
	fi
fi
# The password is not needed after this; forget it before anything else runs.
DCIMSUM_PW=
unset DCIMSUM_PW

# The first section says how the probe ran; the server reads the nonce from its header.
hdr probe 0
printf 'version=1\nuid=%s\nuser=%s\nroot=%s\ntimeout=%s\ntime=%s\n' \
	"$uid" "$(id -un 2>/dev/null)" "$ROOT" "$T" "$(date -u +%s 2>/dev/null)"

# Who the machine is. The most useful sections come first: if the time runs out, these made it.
sec hostname cat /proc/sys/kernel/hostname
sec os-release sh -c 'cat /etc/os-release 2>/dev/null || cat /usr/lib/os-release'
sec uname sh -c 'uname -s; uname -r; uname -m; uname -v'
# lscpu -J is util-linux 2.27 and later; older ones only print text.
sec lscpu lscpu -J
case $_r in
0 | absent) ;;
*) sec lscpu-text lscpu ;;
esac
sec cpuinfo cat /proc/cpuinfo
# The firmware's names as the kernel shows them, one file per line as "file:value". The serial
# numbers and the UUID are root's; grep -s skips what it may not read.
sec dmi-id sh -c 'cd /sys/class/dmi/id 2>/dev/null && grep -s -H . bios_date bios_vendor bios_version board_asset_tag board_name board_serial board_vendor board_version chassis_asset_tag chassis_serial chassis_type chassis_vendor chassis_version product_family product_name product_serial product_sku product_uuid product_version sys_vendor'

# The sections that need root, in one root shell when sudo works.
case $ROOT in
root)
	AS_ROOT=1
	eval "$DCIMSUM_ROOT"
	;;
sudo)
	# The root shell reads its script on stdin too, so nothing of it shows in ps.
	printf '%s\n' "N=$N" "AS_ROOT=1" "DCIMSUM_CAREFUL=${DCIMSUM_CAREFUL:-0}" "DCIMSUM_OWN_BMC=${DCIMSUM_OWN_BMC:-0}" "$DCIMSUM_LIB" "$DCIMSUM_ROOT" | sudo -n sh -s
	;;
*)
	AS_ROOT=0
	eval "$DCIMSUM_ROOT"
	# The account's own crontab; as root it is in the spool the root part read.
	sec crontab-user crontab -l
	;;
esac

# Disks. lsblk -J is util-linux 2.27 and later; -P (KEY="value") is older; busybox has neither,
# and /proc/partitions at least gives names and sizes.
# What is on a disk (partitions, LVM, RAID, file systems) comes under it in the first form, and
# with the name of what it is on (PKNAME) in the second.
cols=NAME,KNAME,TYPE,SIZE,MODEL,SERIAL,ROTA,TRAN,WWN,VENDOR,REV,HCTL,FSTYPE,LABEL,MOUNTPOINT
sec lsblk lsblk -J -b -o $cols
case $_r in
0) ;;
absent) sec partitions cat /proc/partitions ;;
*)
	sec lsblk-pairs lsblk -P -b -o $cols,PKNAME
	[ "$_r" = 0 ] || sec partitions cat /proc/partitions
	;;
esac

# Filesystems with sizes. busybox df may lack -T; then the plain form, without types.
if stuck df; then
	hdr df stuck
else
	sec df df -P -T -k
	case $_r in
	0 | absent) ;;
	*) sec df-plain df -P -k ;;
	esac
fi

# Interfaces and addresses. ip -j is iproute2 4.13 and later; -d adds the kind (vlan, bond,
# bridge), the bond's master and the PCI address behind each port.
sec ip-addr ip -j -d addr show
case $_r in
0) sec ip-link ip -j -d link show ;;
absent) ;;
*) sec ip-addr-text ip addr show ;;
esac
# Link speed, duplex, MAC, MTU and state from sysfs, and the links to each port's device and
# driver, all in two commands; this also lists the interfaces where ip is missing.
sec net-sys sh -c 'grep -s -H . /sys/class/net/*/address /sys/class/net/*/mtu /sys/class/net/*/operstate /sys/class/net/*/speed /sys/class/net/*/duplex; ls -ld /sys/class/net/*/device /sys/class/net/*/device/driver /sys/class/net/*/master 2>/dev/null; exit 0'

# PCI devices with their drivers, as records of "Key: value" lines; the one-line form of old
# pciutils when -vmm -k is refused.
sec lspci lspci -D -vmm -nn -k
case $_r in
0 | absent) ;;
*) sec lspci-mm lspci -mm -nn ;;
esac

# How wide and how fast the link of each PCI device is and could be, and what each is plugged into: a card
# that came up with half of its lanes works, at half its speed, and nothing else tells of it.
sec pci-links sh -c 'cd /sys/bus/pci/devices 2>/dev/null || exit 0; grep -s -H . */current_link_width */max_link_width */current_link_speed */max_link_speed; ls -ld ./* 2>/dev/null; exit 0'
# The BMC as the machine itself sees it, over the wires between the two and not over the network.
sec ipmi-sys sh -c 'grep -s -H . /sys/class/ipmi/ipmi*/device/bmc/firmware_revision /sys/class/ipmi/ipmi*/device/bmc/manufacturer_id /sys/class/ipmi/ipmi*/device/bmc/guid; exit 0'

# NVIDIA GPUs. The header line names the columns, so a field an old driver lacks cannot shift
# the others. Only fields that do not change by the minute: the history keeps what changed.
if stuck nvidia-smi; then
	hdr nvidia stuck
else
	sec nvidia nvidia-smi --query-gpu=index,name,uuid,serial,pci.bus_id,memory.total,driver_version,vbios_version,power.limit,persistence_mode,pcie.link.gen.max,pcie.link.width.max --format=csv,nounits
fi
# The CUDA version the driver runs programs of, which no field of the query gives. --version came
# with the 550 drivers and asks no GPU; before them it is in the heading of the plain form.
stuck nvidia-smi || sec cuda nvidia-smi --version
case $_r in
0 | absent) ;;
*) stuck nvidia-smi || sec cuda-smi nvidia-smi ;;
esac
# The CUDA toolkits installed: the version file in the folder of each, and the compiler of a
# distribution's own package.
sec cuda-toolkit sh -c 'for f in /usr/local/cuda*/version.json /usr/local/cuda*/version.txt; do [ -f "$f" ] && [ -r "$f" ] || continue; printf "==> %s <==\n" "$f"; cat "$f"; echo; done; if command -v nvcc >/dev/null 2>&1; then echo "==> nvcc <=="; nvcc --version; fi; exit 0'

# InfiniBand: ibstat when infiniband-diags is installed, otherwise the same from sysfs.
sec ibstat ibstat
case $_r in
0) ;;
*) sec ib-sys sh -c 'grep -s -H . /sys/class/infiniband/*/fw_ver /sys/class/infiniband/*/node_guid /sys/class/infiniband/*/board_id /sys/class/infiniband/*/hca_type /sys/class/infiniband/*/ports/*/state /sys/class/infiniband/*/ports/*/phys_state /sys/class/infiniband/*/ports/*/rate /sys/class/infiniband/*/ports/*/lid /sys/class/infiniband/*/ports/*/sm_lid /sys/class/infiniband/*/ports/*/link_layer /sys/class/infiniband/*/ports/*/gids/0; exit 0' ;;
esac
# The vendor's driver package, where it stands in for the kernel's own.
sec ofed ofed_info -s

# How the machine is doing: the sections the status probe runs by themselves between full runs.
eval "$DCIMSUM_STATE"

# The routes: where the machine sends what is not for its own networks.
sec routes ip route show

# Running services.
sec services systemctl list-units --type=service --state=running --no-pager --no-legend --plain

# The certificates of what answers over TLS on this machine: each well-known TLS port that is
# listened on is asked once, at the address it listens on, and only what it shows everyone is
# printed. A port that does not answer gets two seconds, and all of them six together, so that the
# ones already read are not lost to the section's ten.
if have openssl; then
	sec certs sh -c '
case $1 in *" -t "*) w="timeout -t 2" ;; timeout*) w="timeout 2" ;; *) w= ;; esac
end=$(($(date +%s) + 6))
seen=" "
{ ss -Hltn 2>/dev/null || ss -ltn 2>/dev/null || netstat -ltn 2>/dev/null; } | while read -r _ _ _ l _; do
	p=${l##*:} h=${l%:*}
	case $p in 443 | 465 | 636 | 993 | 995 | 2376 | 2379 | 5001 | 5986 | 6443 | 8006 | 8443 | 9090 | 9443 | 10250) ;; *) continue ;; esac
	h=${h%%%*}
	case $h in "*" | 0.0.0.0 | "[::]" | ::) h=127.0.0.1 n="*" ;; *) n=$h ;; esac
	case $seen in *" $n:$p "*) continue ;; esac
	seen="$seen$n:$p "
	[ "$(date +%s)" -lt "$end" ] || break
	echo "==> $n:$p <=="
	$w openssl s_client -connect "$h:$p" </dev/null 2>/dev/null | sed -n "/BEGIN CERTIFICATE/,/END CERTIFICATE/p"
done
exit 0' sh "$T"
else
	hdr certs absent
fi

# The processes that use the most CPU and the most memory. procps sorts and head keeps the top;
# busybox ps cannot sort, so it lists all and the server sorts. The command line comes last: it
# is the only field that may hold spaces (a process may name itself anything).
if $T ps -eo pid --sort=-pcpu </dev/null >/dev/null 2>&1; then
	sec ps-cpu sh -c 'ps -ww -eo pid,user:32,pcpu,pmem,rss,etimes,args --sort=-pcpu | head -n 16'
	sec ps-mem sh -c 'ps -ww -eo pid,user:32,pcpu,pmem,rss,etimes,args --sort=-rss | head -n 16'
else
	sec ps-busybox ps -o pid,user,rss,time,etime,args
fi

# The kernel's command line, and the security modules.
sec cmdline cat /proc/cmdline
sec security sh -c 'grep -s -H . /sys/fs/selinux/enforce /sys/module/apparmor/parameters/enabled /sys/kernel/security/lsm /etc/selinux/config; exit 0'

# Time keeping: timedatectl show is systemd 239 and later. How far off the clock is comes with the state.
sec timedatectl timedatectl show
case $_r in
0 | absent) ;;
*) sec timedatectl-status timedatectl status ;;
esac

# Last, as it asks the resolver and a broken one makes it wait the full 10 seconds.
sec fqdn hostname -f

# The end: without this line the server knows the output was cut short.
hdr end 0
