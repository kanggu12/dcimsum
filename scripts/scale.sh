#!/bin/sh
# Measure a server that holds a large installation, in a throwaway container: how long the reads of
# the API take, how large their answers are and what the server's memory comes to (test/scale).
#
#   scripts/scale.sh                          20,000 servers in 800 racks, every read
#   scripts/scale.sh /overview /devices       these reads only
#
# BEFORE=1 reads the graphs of everything first, before the server has added up the hours of its racks.
# DEVICES is how many servers. CPUS and MEMORY size the container (default 4 and 4g). DATA is a
# docker volume that keeps the installation between runs; without it, it goes with the container.
# AS=room, team, both or site reads as somebody who sees one room, what is of one team, the two or every site by itself, and
# not as the admin.
# Every device and rack has twenty custom fields, but for FIELDS=0.
# The container gets a copy of the repository and no folder of this machine, and has no network.
set -eu
cd "$(dirname "$0")/.."
version=$(sed -n 's/^toolchain go//p' go.mod)
git ls-files -co --exclude-standard | while IFS= read -r f; do [ -e "$f" ] && printf '%s\n' "$f"; done |
  tar -c -T - | docker run --rm -i --network none \
  --security-opt no-new-privileges --memory "${MEMORY:-4g}" --memory-swap "${MEMORY:-4g}" --cpus "${CPUS:-4}" --pids-limit 4096 \
  -v dcimsum-go-mod:/go/pkg/mod -v dcimsum-go-cache:/root/.cache ${DATA:+-v "$DATA:/data"} \
  -e DEVICES="${DEVICES:-20000}" -e GOMAXPROCS="${CPUS:-4}" -e N="${N:-15}" -e BEFORE="${BEFORE-}" -e FIELDS="${FIELDS:-1}" -e AS="${AS-}" \
  "golang:$version-bookworm" sh -c '
    set -e
    mkdir -p /src /data && cd /src && tar -x
    GOMAXPROCS= go build -o /tmp/dcimsum ./cmd/dcimsum
    GOMAXPROCS= go build -o /tmp/scale ./test/scale
    start() {
      /tmp/dcimsum serve --data /data/d --listen 127.0.0.1:8740 --no-collect >>/tmp/server.log 2>&1 &
      pid=$!
      for _ in $(seq 1200); do curl -fsS http://127.0.0.1:8740/api/v1/health >/dev/null 2>&1 && return; sleep 0.1; done
      echo "the server did not start:"; tail -5 /tmp/server.log; exit 1
    }
    if [ ! -e /data/filled ]; then
      /tmp/scale make -devices "$DEVICES" >/data/site.json
      start
      /tmp/scale take -data /data/d /data/site.json
      kill "$pid"; wait "$pid"
      /tmp/scale fill -data /data/d /data/site.json
      start
      /tmp/scale use
      kill "$pid"; wait "$pid"
      touch /data/filled
    fi
    # An installation kept from before there were any gets them now.
    if [ "$FIELDS" = 1 ] && [ ! -e /data/fields ]; then
      /tmp/scale fields -data /data/d
      touch /data/fields
    fi
    ls -l /data/d/dcimsum.db | awk "{printf \"the database is %.0f MiB\\n\", \$5/1048576}"
    start
    # What a graph of half a year takes before the hours are added up, and how long that work takes.
    [ -z "${BEFORE-}" ] || /tmp/scale read -pid "$pid" -n 1 "/graph?hours=24" "/graph?hours=4320"
    /tmp/scale rolled -data /data/d
    # What the server does first of all, once a day, is over before anything is measured.
    sleep 5
    /tmp/scale read -pid "$pid" -n "$N" -as "${AS-}" "$@"
    kill "$pid"; wait "$pid"
    grep "level=ERROR\|level=WARN" /tmp/server.log | cut -c1-300 | sort | uniq -c | sort -rn | head -8
  ' sh "$@"
