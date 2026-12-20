#!/bin/sh
# Start the pretend IPMI BMC. The state folder is a tmpfs (see the compose file), so each start
# begins with the SDRs and the event log below and nothing left over from the last run.
set -eu
dir=/run/ipmi-sim/ipmi_sim/lab-ipmi
mkdir -p "$dir"
# ipmi_sim reads its SDR repository from the state folder, not from the command file.
cp /etc/ipmi-lab/sdr.20.main "$dir/sdr.20.main"
# The event log, in ipmi_sim's own file format: "name:i:number" and "name:d:bytes" lines, bytes
# written as \xx. time_offset makes the log's clock read the real time: ipmi_sim adds it to the
# monotonic clock, which counts from boot like /proc/uptime.
up=$(cut -d. -f1 /proc/uptime)
{
  echo "time_offset:i:$(($(date +%s) - up))"
  id=0
  grep -v -e '^#' -e '^$' /etc/ipmi-lab/lab.sel | while read -r line; do
    id=$((id + 1))
    # The record id, least significant byte first, then the 14 bytes of the line.
    printf '%d:d:\\%02x\\%02x' "$id" $((id % 256)) $((id / 256))
    for b in $line; do printf '\\%s' "$b"; done
    echo
  done
} > "$dir/sel.20"
# The machine's serial port: a terminal with the program serial on it, begun again when it ends.
socat TCP-LISTEN:9002,bind=127.0.0.1,reuseaddr,fork EXEC:/etc/ipmi-lab/serial,pty,setsid,ctty,stderr,echo=1,icanon=1 &
# -n: no console on standard input, which a container does not have.
exec ipmi_sim -n -c /etc/ipmi-lab/lan.conf -f /etc/ipmi-lab/lab.emu -s /run/ipmi-sim
