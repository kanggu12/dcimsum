# Helpers of the probe. The probe runs them as the signed-in user, and again in the shell it
# starts as root through sudo, so they set up everything they need themselves.

# Tools print their messages in English and their numbers with a dot, whatever the account's
# language is: the parsers read one form.
LC_ALL=C
export LC_ALL
# Accounts that are not root often lack the sbin folders, where dmidecode and lspci live.
PATH=$PATH:/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin
export PATH
# One section prints at most 1 MiB; the whole output is cut at 8 MiB on the other end.
CAP=1048576
# A newline, for the patterns below.
NL='
'

# T goes in front of every command: one that hangs (df on a dead NFS mount, hostname -f on a
# broken resolver) is stopped after 10 seconds instead of eating the time of every section after
# it. GNU timeout takes -k (kill if TERM is ignored), busybox takes a plain number or, before
# 1.30, -t. A system without any timeout runs the commands as they are.
T=
if command -v timeout >/dev/null 2>&1; then
	for t in 'timeout -k 2 10' 'timeout 10' 'timeout -t 10'; do
		if $t true </dev/null >/dev/null 2>&1; then
			T=$t
			break
		fi
	done
fi

# The commands that an earlier run started and that the kernel has not let go of: df on a dead NFS server, a
# tool of a driver that hangs. No signal ends such a process, and one more of them every few minutes would
# pile up on a machine that is in trouble already. The server asks for it (DCIMSUM_CAREFUL) when the run before
# did not end: they are looked for once, among this account's processes that wait in the kernel for half a
# minute already.
STUCK=' '
if [ "${DCIMSUM_CAREFUL:-0}" = 1 ]; then
	STUCK=" $(ps -U "$(id -u)" -o state=,etimes=,comm= 2>/dev/null | while read -r _a _b _c; do [ "$_a" = D ] && [ "$_b" -ge 30 ] && printf '%s ' "$_c"; done)"
fi

# stuck tells whether such a process of a command is there.
stuck() {
	case $STUCK in *" $1 "*) return 0 ;; esac
	return 1
}

# have tells whether a command is installed.
have() {
	command -v "$1" >/dev/null 2>&1
}

# present tells whether a command is in PATH even though this account may not run it (Debian
# ships lldpcli to root and the _lldpd group only): such a section says noroot, not absent.
present() {
	_ifs=$IFS
	IFS=:
	for _d in $PATH; do
		if [ -e "$_d/$1" ]; then
			IFS=$_ifs
			return 0
		fi
	done
	IFS=$_ifs
	return 1
}

# hdr prints the line that starts a section: its name, how its command ended, and the run's
# nonce, so that a line in some file that looks like a header cannot start a section of its own.
hdr() {
	printf '@@dcimsum %s %s %s@@\n' "$1" "$2" "$N"
}

# sec runs a command as a section: the header with the exit code, then what the command printed,
# as it printed it. Nothing is parsed here; the earlier tool cut output apart with awk and sed on
# the target and broke whenever a tool changed its format.
#
# The output is held in a variable because the header comes first and carries the exit code. No
# file is written on the target. head -c keeps the variable at most 1 MiB; a command that prints
# more is stopped by the closed pipe. The exit code travels behind the output as a last line,
# because a pipeline only gives the code of its last command.
sec() {
	_n=$1
	shift
	if ! have "$1"; then
		_r=absent
		if present "$1"; then
			_r=noroot
		fi
		hdr "$_n" $_r
		return 0
	fi
	_o=$({
		$T "$@" </dev/null 2>&1
		printf '\n@@rc %s' "$?"
	} | head -c $CAP)
	_r=${_o##*"$NL"@@rc }
	if [ "$_r" = "$_o" ]; then
		# The last line did not make it: the output was cut at 1 MiB.
		_r=cut
	else
		_o=${_o%"$NL"@@rc *}
		# One line break less: the one printf adds below takes its place.
		_o=${_o%"$NL"}
		case $_r in
		'' | *[!0-9]*) _r=cut ;;
		esac
	fi
	hdr "$_n" "$_r"
	if [ -n "$_o" ]; then
		printf '%s\n' "$_o"
	fi
	return 0
}

# disks reads how full the file systems are. A file server that is gone holds df for its whole time: then those
# of the machine itself are read without the others, and each of the others is asked by itself, all at once,
# which of them it is that does not answer. busybox df may lack -T; then the plain form, without types.
disks() {
	if stuck df; then
		hdr df stuck
		return 0
	fi
	sec df df -P -T -k
	case $_r in
	0 | absent) return 0 ;;
	124 | 137 | 143) ;;
	*)
		sec df-plain df -P -k
		case $_r in 124 | 137 | 143) ;; *) return 0 ;; esac
		;;
	esac
	sec df-local df -l -P -T -k
	sec mounts-hung sh -c 'n=0; while read -r d m t r; do case $t in nfs | nfs4 | cifs | smb3 | smbfs | lustre | gpfs | mmfs | beegfs | ceph | glusterfs | wekafs | panfs | pvfs2 | orangefs | 9p | fuse.*) n=$((n+1)); [ $n -le 16 ] || break; { $1 stat -f "$m" >/dev/null 2>&1; case $? in 124 | 137 | 143) printf "%s %s %s\n" "$t" "$d" "$m" ;; esac; } & ;; esac; done </proc/self/mounts; wait' sh "${T% 10} 3"
	return 0
}
