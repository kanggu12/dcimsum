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
# those widths; THEMES=dark only that theme; LOCALES=ko only that language; BROWSER=firefox or webkit that browser, not Chromium. SELFTEST=only runs the test of the checks and stops.
#
# Each picture is also measured (test/ui/measure.mjs, after a test of the checks on
# test/ui/defects.html), and the findings come back in measure.json. The run fails on a finding
# that ALLOW in test/ui/shots.mjs does not name with its reason.
#
# Run scripts/web.sh build first: the binary embeds whatever is in internal/webui/dist.
set -eu
cd "$(dirname "$0")/.."
out=${1:?usage: scripts/shots.sh OUT_DIR [filter]}
mkdir -p "$out"
# Each page that starts a server of its own takes a port of its own: a second one on the same port
# would find the first page's server and fail far from the cause.
dup=$(grep -ho '"--listen", "127\.0\.0\.1:[0-9]*"' test/ui/pages/*.mjs | sort | uniq -d)
if [ -n "$dup" ]; then
  echo "shots: two pages listen on one port: $dup" >&2
  exit 1
fi
# The mark of an earlier run into the same folder is not this one's.
rm -f "$out/FAILED"
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT

# The binary, built in a throwaway Go container and passed back on stdout.
ALSO=internal/webui/dist scripts/throwaway.sh sh -c \
  'CGO_ENABLED=0 go build -trimpath -ldflags "-X github.com/kanggu12/dcimsum/internal/version.Version=v0.11.1" -o /tmp/dcimsum ./cmd/dcimsum >&2 && cat /tmp/dcimsum' > "$work/dcimsum"
chmod +x "$work/dcimsum"
cp test/ui/shots.mjs test/ui/measure.mjs test/ui/defects.html test/ui/netbox.mjs test/ui/opendcim.mjs test/ui/vault.mjs "$work/"
# What a real openDCIM 26.01 answered, for the openDCIM of the pictures (test/ui/opendcim.mjs).
cp internal/importer/testdata/opendcim/answers.json "$work/opendcim-answers.json"
cp internal/importer/testdata/opendcim/refusals.json "$work/opendcim-refusals.json"
cp -R test/ui/pages "$work/pages"

tar -c -C "$work" dcimsum shots.mjs measure.mjs defects.html netbox.mjs opendcim.mjs vault.mjs opendcim-answers.json opendcim-refusals.json pages | docker run --rm -i \
  --security-opt no-new-privileges --memory 4g --pids-limit 4096 --ipc=host \
  -v dcimsum-npm-cache:/root/.npm -e DCIMSUM_THROWAWAY=1 -e FILTER="${2-}" -e AREAS="${AREAS-}" -e WIDTHS="${WIDTHS-}" -e THEMES="${THEMES-}" -e LOCALES="${LOCALES-}" -e SELFTEST="${SELFTEST-}" -e BROWSER="${BROWSER-}" \
  mcr.microsoft.com/playwright:v1.66.1-noble sh -c '
    set -e
    mkdir /w && cd /w && tar -x
    npm init -y >/dev/null 2>&1 && npm install --no-audit --no-fund playwright@1.66.1 >&2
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
