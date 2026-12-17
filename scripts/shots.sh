#!/bin/sh
# Take screenshots of the web app as a person meets it: build the binary with the embedded
# pages, start it with an empty data folder in a throwaway container, walk through the first
# run in a real browser, fill in some data through the API, and photograph the pages at the
# widths, themes and languages asked for. Nothing of this machine is mounted; the pictures come
# back as a tar on stdout.
#
#   scripts/shots.sh OUT_DIR [filter]     filter is a substring of the shot names to keep
#
# AREAS=plan,rack takes only the pages of those files in test/ui/pages; WIDTHS=360,1280 only
# those widths.
#
# Run scripts/web.sh build first: the binary embeds whatever is in internal/webui/dist.
set -eu
cd "$(dirname "$0")/.."
out=${1:?usage: scripts/shots.sh OUT_DIR [filter]}
mkdir -p "$out"
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT

# The binary, built in a throwaway Go container and passed back on stdout.
ALSO=internal/webui/dist scripts/throwaway.sh sh -c \
  'CGO_ENABLED=0 go build -trimpath -o /tmp/dcimsum ./cmd/dcimsum >&2 && cat /tmp/dcimsum' > "$work/dcimsum"
chmod +x "$work/dcimsum"
cp test/ui/shots.mjs "$work/"
cp -R test/ui/pages "$work/pages"

tar -c -C "$work" dcimsum shots.mjs pages | docker run --rm -i \
  --security-opt no-new-privileges --memory 4g --pids-limit 4096 --ipc=host \
  -v dcimsum-npm-cache:/root/.npm -e DCIMSUM_THROWAWAY=1 -e FILTER="${2-}" -e AREAS="${AREAS-}" -e WIDTHS="${WIDTHS-}" \
  mcr.microsoft.com/playwright:v1.60.0-noble sh -c '
    set -e
    mkdir /w && cd /w && tar -x
    npm init -y >/dev/null 2>&1 && npm install --no-audit --no-fund playwright@1.60.0 >&2
    # No collection: the pictures show what the pages planted, and a scheduled run that cannot
    # reach the made-up devices would change it halfway through.
    ./dcimsum serve --data /w/data --listen 127.0.0.1:8740 --log-level warn --no-collect >/w/server.log 2>&1 &
    # On a failure the pictures taken so far still come back, with a FAILED mark beside them,
    # so that the page the walk stopped on can be looked at.
    mkdir -p /w/shots
    node shots.mjs >&2 || { cat /w/server.log >&2; touch /w/shots/FAILED; }
    tar -c -C /w/shots .
  ' | tar -x -C "$out"
if [ -e "$out/FAILED" ]; then
  echo "shots: FAILED after $(($(find "$out" -mindepth 1 -maxdepth 1 | wc -l) - 1)) pictures in $out" >&2
  exit 1
fi
echo "shots: $(find "$out" -mindepth 1 -maxdepth 1 | wc -l) pictures in $out" >&2
