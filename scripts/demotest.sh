#!/bin/sh
# Open the demo's site as a visitor does, in a real browser, from a server of files that answers as GitHub Pages does
# (web/demo/serve.mjs): every page with the recorded answers alone and with the server in the browser, a change, the
# consoles, links to pages, and what a demo cannot do (test/ui/demo.mjs). Nothing of this machine is mounted.
#
#   scripts/demo.sh SITE_DIR
#   scripts/demotest.sh SITE_DIR OUT_DIR      the log, and a picture of each failed check, come back to OUT_DIR
#
# BROWSER=firefox or webkit (what Safari is made of) takes that browser in place of Chromium. ONLY=console,change
# runs the parts with one of these in their names.
set -eu
cd "$(dirname "$0")/.."
site=${1:?usage: scripts/demotest.sh SITE_DIR OUT_DIR}
out=${2:?usage: scripts/demotest.sh SITE_DIR OUT_DIR}
[ -e "$site/licenses.txt" ] || { echo "demotest: run scripts/demo.sh $site first" >&2; exit 2; }
mkdir -p "$out"
# The mark of an earlier run into the same folder is not this one's.
rm -f "$out/FAILED"
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
cp -R "$site" "$work/site"
cp -R test/ui/flows "$work/flows"
cp test/ui/demo.mjs web/demo/serve.mjs "$work/"

status=0
tar -c -C "$work" site flows demo.mjs serve.mjs | docker run --rm -i \
  --security-opt no-new-privileges --memory 6g --pids-limit 4096 --ipc=host \
  -v dcimsum-npm-cache:/root/.npm -e DCIMSUM_THROWAWAY=1 -e BROWSER="${BROWSER-}" -e ONLY="${ONLY-}" \
  mcr.microsoft.com/playwright:v1.66.1-noble sh -c '
    set -e
    mkdir /w && cd /w && tar -x
    npm init -y >/dev/null 2>&1 && npm install --no-audit --no-fund playwright@1.66.1 >/dev/null 2>&1
    mkdir -p /w/out
    node demo.mjs 2>&1 | tee /w/out/log.txt >&2 || true
    grep -q "^demo: .* 0 failed" /w/out/log.txt || touch /w/out/FAILED
    tar -c -C /w/out .
  ' | tar -x -C "$out" || status=$?
if [ -e "$out/FAILED" ] || [ "$status" != 0 ]; then
  echo "demotest: FAILED, the log and pictures of the failed checks are in $out" >&2
  exit 1
fi
echo "demotest: passed, the log is in $out/log.txt" >&2
