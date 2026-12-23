# The sections that say how the machine is doing now: how busy it is, how full, how hot, and what
# is broken. The full probe runs them once every few hours with everything else, and the status
# probe runs them every few minutes by themselves, so they stay cheap and need no root.

# Counters of the processors, the network and the disks, read twice a second apart. A counter
# says nothing by itself: the server takes the difference from the reading before this one, and
# from this second when there was none. Each part starts with a line naming it.
sec rates sh -c 'r() { echo "@uptime"; cat /proc/uptime; echo "@cpu"; head -n 1 /proc/stat; echo "@net"; cat /proc/net/dev; echo "@disk"; cat /proc/diskstats 2>/dev/null; }; r; sleep 1; echo "@again"; r'

# The processor's own temperature, for machines whose BMC does not say: the name of each chip the
# kernel has a driver for, and what it reads, in thousandths of a degree.
sec hwmon sh -c 'for d in /sys/class/hwmon/hwmon*; do [ -r "$d/name" ] || continue; read -r n < "$d/name"; case $n in coretemp|k10temp|zenpower|cpu_thermal) ;; *) continue ;; esac; for t in "$d"/temp*_input; do [ -r "$t" ] && read -r v < "$t" 2>/dev/null && echo "$n $v"; done; done; exit 0'

# What each NVIDIA GPU is doing. Apart from the list of the GPUs: these fields move by the
# second, and the list keeps a history of what changed. What holds the clocks down has two names, the
# older of which new drivers take as well; nvidia-smi answers nothing at all when it is asked for a
# field it does not know, so a refusal is asked again by the other name, and then without it.
if have nvidia-smi; then
	sec nvidia-state sh -c 'q=index,uuid,name,utilization.gpu,memory.used,memory.total,temperature.gpu,power.draw,pcie.link.gen.current,pcie.link.width.current,pcie.link.width.max,ecc.errors.uncorrected.volatile.total,power.limit; for w in throttle event; do o=$(nvidia-smi --query-gpu=$q,clocks.current.sm,clocks.max.sm,clocks_${w}_reasons.active --format=csv,nounits); r=$?; case $o in *"not a valid field"*) ;; *) printf "%s\n" "$o"; exit $r ;; esac; done; exec nvidia-smi --query-gpu=$q --format=csv,nounits'
else
	sec nvidia-state nvidia-smi
fi

# Services that should run and do not.
sec services-failed systemctl list-units --type=service --state=failed --no-pager --no-legend --plain

# How far off the clock is, where chrony keeps it: munge and Kerberos refuse a machine that is minutes off, and
# between two full reads nobody would know. Not timedatectl, which starts a service each time.
sec chrony chronyc -n tracking

# Software RAID: which arrays there are, and whether each has all its disks.
sec mdstat cat /proc/mdstat

# Who is signed in: people look before they restart a machine. logind knows every session, also the
# ones without a terminal, and systems of today no longer keep the list that who reads. The session
# this runs in is left out (the number the kernel has for it is logind's), and so is one that ended
# and left something running. The numbers are asked for first, as show-session without one shows
# logind itself.
_r=absent
if have loginctl; then
	sec sessions sh -c 'l=$(loginctl list-sessions --no-legend --no-pager) || exit 1; own=$(cat /proc/self/sessionid 2>/dev/null); ids=; n=0; for id in $(printf "%s\n" "$l" | while read -r id rest; do echo "$id"; done); do [ "$id" = "$own" ] || [ "$id" = "$XDG_SESSION_ID" ] || [ $n -ge 200 ] || { ids="$ids $id"; n=$((n+1)); }; done; [ -z "$ids" ] || TZ=UTC loginctl show-session $ids --no-pager -p Id -p Name -p Timestamp -p TTY -p Display -p RemoteHost -p Service -p Class -p State; exit 0'
fi
# In UTC, as the times come without their zone.
if [ "$_r" != 0 ]; then
	if have who; then
		sec who env TZ=UTC0 who
	else
		hdr who absent
	fi
fi
