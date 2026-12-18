#!/bin/sh
# The first run, end to end: test/e2e/firstrun.mjs in a real browser, against the lab's jump host
# and pretend BMCs (lab/README.md). It builds the binary with the embedded pages, starts the lab
# if it is not running, runs the walk in a throwaway container on the lab's management network,
# and brings the pictures and the server's logs back to OUT_DIR. A lab it started, it stops.
#
#   scripts/e2e.sh OUT_DIR
#
# Run scripts/web.sh build first: the binary embeds whatever is in internal/webui/dist.
set -eu
cd "$(dirname "$0")/.."
out=${1:?usage: scripts/e2e.sh OUT_DIR}
mkdir -p "$out"
# The mark of an earlier run into the same folder is not this one's.
rm -f "$out/FAILED"
[ -e internal/webui/dist/index.html ] || { echo "e2e: run scripts/web.sh build first" >&2; exit 2; }
work=$(mktemp -d)
started=
cleanup() {
  rm -rf "$work"
  # Whoever starts the lab stops it; a lab that was already up stays up.
  if [ -n "$started" ]; then scripts/lab.sh down >/dev/null 2>&1 || true; fi
}
trap cleanup EXIT
trap 'exit 1' INT TERM

if ! docker ps --format '{{.Names}}' | grep -q '^dcimsum-lab-jump-1$'; then
  echo "e2e: starting the lab" >&2
  started=1
  scripts/lab.sh up >&2
fi

# The binary, built in a throwaway Go container and passed back on stdout.
ALSO=internal/webui/dist scripts/throwaway.sh sh -c \
  'CGO_ENABLED=0 go build -trimpath -o /tmp/dcimsum ./cmd/dcimsum >&2 && cat /tmp/dcimsum' > "$work/dcimsum"
chmod +x "$work/dcimsum"
cp test/e2e/firstrun.mjs "$work/"

status=0
tar -c -C "$work" dcimsum firstrun.mjs | docker run --rm -i \
  --security-opt no-new-privileges --memory 4g --pids-limit 4096 --ipc=host \
  --network dcimsum-lab-mgmt \
  -v dcimsum-npm-cache:/root/.npm -e DCIMSUM_THROWAWAY=1 \
  mcr.microsoft.com/playwright:v1.60.0-noble sh -c '
    set -e
    mkdir /w && cd /w && tar -x
    npm init -y >/dev/null 2>&1 && npm install --no-audit --no-fund playwright@1.60.0 >/dev/null 2>&1
    mkdir -p /w/out
    node firstrun.mjs >&2 || touch /w/out/FAILED
    tar -c -C /w/out .
  ' | tar -x -C "$out" || status=$?
if [ -e "$out/FAILED" ] || [ "$status" != 0 ]; then
  echo "e2e: FAILED, pictures and server logs in $out" >&2
  exit 1
fi
echo "e2e: passed, pictures and server logs in $out" >&2
