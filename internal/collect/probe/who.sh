# dcimsum "who are you" probe: the few sections that tell which machine this is, for a look around
# the network. It changes nothing, writes no file, and takes a second where the full probe takes
# twenty. The same settings and the same form of output as the full probe (probe.sh).

N=${DCIMSUM_NONCE:-0}
eval "$DCIMSUM_LIB"

# The firmware's names; the serial number and the UUID are root's to read.
WHO='cd /sys/class/dmi/id 2>/dev/null && grep -s -H . product_name product_serial product_uuid product_version sys_vendor'

# Root as the full probe gets it: asked for once, and given up on when refused.
uid=$(id -u 2>/dev/null)
ROOT=none
if [ "$uid" = 0 ]; then
	ROOT=root
elif [ "${DCIMSUM_SUDO:-none}" != none ]; then
	ROOT=refused
	if have sudo; then
		if [ "$DCIMSUM_SUDO" = password ] && [ -n "${DCIMSUM_PW:-}" ]; then
			# Built into the shell, so the password is in no process's arguments.
			printf '%s\n' "$DCIMSUM_PW" | sudo -S -p '' -v >/dev/null 2>&1
		fi
		if sudo -n true </dev/null >/dev/null 2>&1; then
			ROOT=sudo
		fi
	fi
fi
DCIMSUM_PW=
unset DCIMSUM_PW

hdr probe 0
printf 'version=1\nscope=who\nuid=%s\nuser=%s\nroot=%s\ntimeout=%s\ntime=%s\n' \
	"$uid" "$(id -un 2>/dev/null)" "$ROOT" "$T" "$(date -u +%s 2>/dev/null)"

sec hostname cat /proc/sys/kernel/hostname
sec os-release sh -c 'cat /etc/os-release 2>/dev/null || cat /usr/lib/os-release'
if [ "$ROOT" = sudo ]; then
	# Started by this very shell: sudo remembers a password for the children of one process.
	printf '%s\n' "N=$N" "$DCIMSUM_LIB" "sec dmi-id sh -c '$WHO'" | sudo -n sh -s
else
	sec dmi-id sh -c "$WHO"
fi
sec ip-addr ip -j -d addr show
case $_r in
0 | absent) ;;
*) sec ip-addr-text ip addr show ;;
esac
sec net-sys sh -c 'grep -s -H . /sys/class/net/*/address; ls -ld /sys/class/net/*/device /sys/class/net/*/master 2>/dev/null; exit 0'

hdr end 0
