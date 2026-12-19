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
# second, and the list keeps a history of what changed.
sec nvidia-state nvidia-smi --query-gpu=index,uuid,name,utilization.gpu,memory.used,memory.total,temperature.gpu,power.draw,pcie.link.gen.current,pcie.link.width.current,pcie.link.width.max,ecc.errors.uncorrected.volatile.total --format=csv,nounits

# Services that should run and do not.
sec services-failed systemctl list-units --type=service --state=failed --no-pager --no-legend --plain

# Software RAID: which arrays there are, and whether each has all its disks.
sec mdstat cat /proc/mdstat
