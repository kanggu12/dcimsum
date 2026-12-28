#!/bin/sh
# Run the flow tests of the web app (test/ui/flows): what a person does on the pages, in a real
# browser against a real server, each area with a fresh data folder. The binary is built with
# the embedded pages in a throwaway Go container, and the tests run in a throwaway Playwright
# container; nothing of this machine is mounted. The log and a picture of each failed check come
# back to OUT_DIR.
#
#   scripts/flows.sh OUT_DIR [areas]     areas: a comma-separated list of parts of file names
#
# NET puts the browser and the server on a Docker network, such as the lab's (dcimsum-lab-mgmt), and
# LAB=1 tells the flows that the lab is there. PART=1/2 runs the first half of the areas, 2/2 the other.
# SLOW=1 (2, 3 ...) has the answers of the API come late and out of order; the waits of some checks are too
# short for that, so what fails there is read before it is believed.
# CPU=4 has Chromium compute four times slower, as a busy machine of the CI does: run new checks with it once.
# BROWSER=firefox or webkit takes that browser in place of Chromium. AGAIN=1 gives an area that failed a second try,
# as the CI does for Firefox.
#
# Run scripts/web.sh build first: the binary embeds whatever is in internal/webui/dist.
set -eu
cd "$(dirname "$0")/.."
out=${1:?usage: scripts/flows.sh OUT_DIR [areas]}
mkdir -p "$out"
# The mark of an earlier run into the same folder is not this one's.
rm -f "$out/FAILED"
[ -e internal/webui/dist/index.html ] || { echo "flows: run scripts/web.sh build first" >&2; exit 2; }
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT

# The binary, and the pretended machines a test can look for (test/pretend), built in a throwaway
# Go container and passed back on stdout.
ALSO=internal/webui/dist scripts/throwaway.sh sh -c \
  'mkdir /tmp/out && CGO_ENABLED=0 go build -trimpath -o /tmp/out/ ./cmd/dcimsum ./test/pretend >&2 && tar -c -C /tmp/out .' | tar -x -C "$work"
cp -R test/ui/flows "$work/flows"
# A photo as a phone writes it, with where and by whom it was taken, which the server's tests have.
cp internal/picture/testdata/photo.jpg "$work/flows/"
cp test/ui/netbox.mjs test/ui/opendcim.mjs test/ui/vault.mjs "$work/"
# What a real openDCIM 26.01 answered, for the openDCIM of the flows (test/ui/opendcim.mjs).
cp internal/importer/testdata/opendcim/answers.json "$work/opendcim-answers.json"
cp internal/importer/testdata/opendcim/refusals.json "$work/opendcim-refusals.json"

status=0
tar -c -C "$work" dcimsum pretend flows netbox.mjs opendcim.mjs vault.mjs opendcim-answers.json opendcim-refusals.json | docker run --rm -i \
  --security-opt no-new-privileges --memory 4g --pids-limit 4096 --ipc=host \
  -v dcimsum-npm-cache:/root/.npm -e DCIMSUM_THROWAWAY=1 -e FLOWS="${2-}" -e LAB="${LAB-}" -e PART="${PART-}" -e SLOW="${SLOW-}" -e CPU="${CPU-}" -e BROWSER="${BROWSER-}" -e AGAIN="${AGAIN-}" \
  ${NET:+--network "$NET"} \
  mcr.microsoft.com/playwright:v1.66.1-noble sh -c '
    set -e
    mkdir /w && cd /w && tar -x
    npm init -y >/dev/null 2>&1 && npm install --no-audit --no-fund playwright@1.66.1 >/dev/null 2>&1
    mkdir -p /w/out
    # The log goes to the terminal as it is written and into the folder that comes back.
    node flows/run.mjs 2>&1 | tee /w/out/log.txt >&2 || true
    grep -q "^flows: .* 0 failed" /w/out/log.txt || touch /w/out/FAILED
    tar -c -C /w/out .
  ' | tar -x -C "$out" || status=$?
if [ -e "$out/FAILED" ] || [ "$status" != 0 ]; then
  echo "flows: FAILED, the log and pictures of the failed checks are in $out" >&2
  exit 1
fi
echo "flows: passed, the log is in $out/log.txt" >&2
