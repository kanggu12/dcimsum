#!/bin/sh
# Put a server under load and through failures in a throwaway container sized as a small machine,
# and print what was measured (test/load). The container gets a copy of the repository and no
# folder of this machine; the server's data is on a small tmpfs in the container, so that it can
# be filled, and goes with the container.
#
#   scripts/load.sh                  every scenario
#   scripts/load.sh logins events    these only
#
# Scenarios: logins events writes body slow, full (the disk fills up and is freed again) and
# crash (the server is killed in the middle of writes and started again). MEMORY and CPUS size
# the container (default 1g and 2); N sets how many at once in every scenario, in place of each
# one's own number. The exit code is not 0 when a scenario failed or the server died.
set -eu
cd "$(dirname "$0")/.."
version=$(sed -n 's/^toolchain go//p' go.mod)
git ls-files -co --exclude-standard | while IFS= read -r f; do [ -e "$f" ] && printf '%s\n' "$f"; done |
  tar -c -T - | docker run --rm -i \
  --security-opt no-new-privileges --memory "${MEMORY:-1g}" --memory-swap "${MEMORY:-1g}" --cpus "${CPUS:-2}" \
  --pids-limit 8192 --ulimit nofile=65536:65536 --tmpfs /data:size=256m \
  -v dcimsum-go-mod:/go/pkg/mod -v dcimsum-go-cache:/root/.cache -e N="${N:-0}" \
  "golang:$version-bookworm" sh -c '
    set -e
    mkdir /src && cd /src && tar -x
    go build -o /tmp/dcimsum ./cmd/dcimsum
    go build -o /tmp/load ./test/load
    start() {
      /tmp/dcimsum serve --data /data/d --listen 127.0.0.1:8740 --no-collect >>/tmp/server.log 2>&1 &
      pid=$!
      for _ in $(seq 100); do [ -e /data/d/dcimsum.db ] && break; sleep 0.1; done
    }
    start
    [ $# -gt 0 ] || set -- logins events writes body slow full crash
    set +e
    failed=0
    for s in "$@"; do
      /tmp/load -url http://127.0.0.1:8740 -data /data/d -pid "$pid" -n "$N" "$s" || failed=1
      if [ "$s" = crash ]; then
        wait "$pid" 2>/dev/null
        start
        /tmp/load -url http://127.0.0.1:8740 -data /data/d -pid "$pid" aftercrash || failed=1
      fi
      if ! kill -0 "$pid" 2>/dev/null; then
        echo "the server is not running; its log ends with:"
        tail -5 /tmp/server.log
        exit 1
      fi
    done
    echo "server log: $(grep -c "level=ERROR" /tmp/server.log) errors, $(grep -c "level=WARN" /tmp/server.log) warnings"
    grep "level=ERROR\|level=WARN" /tmp/server.log | cut -c1-300 | sort | uniq -c | sort -rn | head -8
    kill "$pid"; wait "$pid"
    exit $failed
  ' sh "$@"
