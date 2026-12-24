# The sections that say how the machine is doing now: how busy it is, how full, how hot, and what
# is broken. The full probe runs them once every few hours with everything else, and the status
# probe runs them every few minutes by themselves, so they stay cheap and need no root.

# What the kernel says of itself in small files of /proc and /sys, all read by two commands: one command for
# each file was half of what this costs the machine. What is in which file the server knows.
#
# They are the uptime and the id of this start of the machine, the load, the memory, software RAID, how long something waited for a processor, memory
# or a disk, the temperatures of the processors, what the machine draws where its firmware tells the kernel,
# and what the hardware counted itself, which is also what a BMC writes in its log: errors of each memory
# module and how often each processor was slowed down for its heat. A machine without such counters has no
# such files.
#
# Of the sensors only those are read that are used, by the name of what they are of: reading the temperature of an
# NVMe disk sends it a command, and that of a network card its firmware. What the machine draws is worked out by
# its firmware, which some answer with errors in the kernel's log, so a short read leaves it out where nobody
# needs it (DCIMSUM_WATTS).
#
# Then the counters of the network and the disks. A counter says nothing by itself: the server takes the
# difference from the reading before this one. Where it has none (DCIMSUM_TWICE) they are read again a second
# later.
_p=/proc _s=/sys/devices/system _h=
for _d in /sys/class/hwmon/hwmon*; do
	_n=
	read -r _n 2>/dev/null <"$_d/name"
	case $_n in
	coretemp | k10temp | zenpower | cpu_thermal) _h="$_h $_d/name $_d/temp*_input" ;;
	power_meter) [ "${DCIMSUM_WATTS:-1}" != 1 ] || _h="$_h $_d/name $_d/power1_average $_d/device/power1_average" ;;
	esac
done
sec files grep -s -H "" $_p/uptime $_p/sys/kernel/random/boot_id $_p/loadavg $_p/meminfo $_p/mdstat $_p/pressure/cpu $_p/pressure/memory $_p/pressure/io \
	$_h \
	$_s/edac/mc/mc*/ce_count $_s/edac/mc/mc*/ue_count $_s/edac/mc/mc*/*/dimm_label $_s/edac/mc/mc*/*/dimm_ce_count $_s/edac/mc/mc*/*/dimm_ue_count \
	$_s/cpu/cpu[0-9]*/thermal_throttle/package_throttle_count $_s/cpu/cpu[0-9]*/topology/physical_package_id \
	$_p/net/dev $_p/diskstats
# Of these files only the lines that say something: the first of the processors' time, how many processes were
# killed because the memory was all taken, and the PCI devices whose link had an error.
sec lines grep -s -H -E "^(cpu |oom_kill |TOTAL_ERR_[A-Z]+ [1-9])" $_p/stat $_p/vmstat /sys/bus/pci/devices/*/aer_dev_*
if [ "${DCIMSUM_TWICE:-1}" = 1 ]; then
	sleep 1
	sec files-again grep -s -H "" $_p/uptime $_p/pressure/cpu $_p/pressure/memory $_p/pressure/io $_p/net/dev $_p/diskstats
	sec lines-again grep -s -H -E "^(cpu |oom_kill )" $_p/stat $_p/vmstat
fi

# What each NVIDIA GPU is doing. Apart from the list of the GPUs: these fields move by the
# second, and the list keeps a history of what changed. What holds the clocks down has two names, the
# older of which new drivers take as well; nvidia-smi answers nothing at all when it is asked for a
# field it does not know, so a refusal is asked again by the other name, and then without it.
if stuck nvidia-smi; then
	hdr nvidia-state stuck
elif have nvidia-smi; then
	sec nvidia-state sh -c 'q=index,uuid,name,utilization.gpu,memory.used,memory.total,temperature.gpu,power.draw,pcie.link.gen.current,pcie.link.width.current,pcie.link.width.max,ecc.errors.uncorrected.volatile.total,power.limit; for w in throttle event; do o=$(nvidia-smi --query-gpu=$q,clocks.current.sm,clocks.max.sm,clocks_${w}_reasons.active --format=csv,nounits); r=$?; case $o in *"not a valid field"*) ;; *) printf "%s\n" "$o"; exit $r ;; esac; done; exec nvidia-smi --query-gpu=$q --format=csv,nounits'
else
	sec nvidia-state nvidia-smi
fi

# Services that should run and do not.
sec services-failed systemctl list-units --type=service --state=failed --no-pager --no-legend --plain

# How far off the clock is, where chrony keeps it: munge and Kerberos refuse a machine that is minutes off, and
# between two full reads nobody would know. Not timedatectl, which starts a service each time.
sec chrony chronyc -n tracking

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
