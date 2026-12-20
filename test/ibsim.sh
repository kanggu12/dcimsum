#!/bin/sh
# Run the probe's question about InfiniBand neighbors against a fabric that is not there: ibsim, the
# simulator the tools' own developers use, stands in for the switches, and smpquery is the real one
# of Debian's infiniband-diags, talking to it through a library of the simulator.
#
#   test/ibsim.sh            print what the probe gives
#   test/ibsim.sh save       and keep it as the parser's test data
#
# It runs in a container that is gone after. The simulator gives a machine one adapter, always called
# ibsim0, so each adapter of the test's machine is asked by itself and gets its own name here.
set -eu
cd "$(dirname "$0")/.."
to=internal/collect/parse/testdata/sections/ib-neighbors.txt
probe=$(go run ./internal/collect/probe/testdata/printscript.go)

# A switch that names itself, one without a name of its own, a leaf of a director, and two machines
# wired to each other.
fabric='switchguid=0x200000
Switch 8 "S-0000000000200000" # "MF0;ib-sw1:MQM8700/U1" base port 0 lid 1 lmc 0
[1] "H-0000000000100000"[1]

switchguid=0x210000
Switch 8 "S-0000000000210000" # "Quantum Mellanox Technologies" base port 0 lid 2 lmc 0
[5] "H-0000000000110000"[1]

switchguid=0x220000
Switch 8 "S-0000000000220000" # "MF0;ib-core:CS8500/L04/U1" base port 0 lid 3 lmc 0
[7] "H-0000000000120000"[1]

caguid=0x100000
Ca 1 "H-0000000000100000" # "gpu01 mlx5_0"
[1] "S-0000000000200000"[1]

caguid=0x110000
Ca 1 "H-0000000000110000" # "gpu01 mlx5_1"
[1] "S-0000000000210000"[5]

caguid=0x120000
Ca 1 "H-0000000000120000" # "gpu01 mlx5_2"
[1] "S-0000000000220000"[7]

caguid=0x130000
Ca 1 "H-0000000000130000" # "gpu01 mlx5_3"
[1] "H-0000000000140000"[1]

caguid=0x140000
Ca 1 "H-0000000000140000" # "gpu02 mlx5_0"
[1] "H-0000000000130000"[1]
'

out=$(docker run --rm -i --security-opt no-new-privileges -e PROBE="$probe" -e FABRIC="$fabric" debian:13 sh -c '
  apt-get update -q >/dev/null 2>&1 && apt-get install -qy --no-install-recommends ibsim-utils infiniband-diags libumad2sim0 >/dev/null 2>&1
  dpkg-query -W -f "\${Package} \${Version}\n" ibsim-utils infiniband-diags >&2
  printf %s "$FABRIC" > /fabric
  (tail -f /dev/null | ibsim -s /fabric >/dev/null 2>&1) &
  sleep 1
  for n in 0 1 2 3; do
    printf "%s\n" "$PROBE" | SIM_HOST="gpu01 mlx5_$n" ibsim-run sh -s 2>/dev/null |
      sed -n "/^@@dcimsum ib-neighbors /,/^@@dcimsum /p" | grep -v "^@@\|sim_connect: attached" | sed "s/ibsim0/mlx5_$n/"
  done')
printf '%s\n' "$out"
case ${1-} in
save) printf '%s\n' "$out" >"$to" ;;
esac
