# dcimsum status probe: the short one, run every few minutes. It reads how the machine is doing
# and nothing of what it is, changes nothing, writes no file, and never asks for root: a sudo
# every few minutes would fill the target's auth log. The same settings and the same form of
# output as the full probe (probe.sh).

N=${DCIMSUM_NONCE:-0}
eval "$DCIMSUM_LIB"

hdr probe 0
printf 'version=1\nscope=status\nuid=%s\nroot=%s\ntimeout=%s\ntime=%s\n' \
	"$(id -u 2>/dev/null)" none "$T" "$(date -u +%s 2>/dev/null)"

eval "$DCIMSUM_STATE"
# Last, as a dead NFS server holds df for the full 10 seconds. busybox df may lack -T.
if stuck df; then
	hdr df stuck
else
	sec df df -P -T -k
	case $_r in
	0 | absent) ;;
	*) sec df-plain df -P -k ;;
	esac
fi

hdr end 0
