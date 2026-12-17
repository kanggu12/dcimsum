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
