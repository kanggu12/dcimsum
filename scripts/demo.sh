#!/bin/sh
# Build the demo's site, which GitHub Pages serves at https://kanggu12.github.io/dcimsum/: the pages of the app with
# the server itself in the browser, compiled to WebAssembly, and the example data center in it.
#
#   scripts/demo.sh OUT_DIR      the site, in a folder that is made anew
#
# VERSION is what the pages say they are (v0.9.0), and BASE the path the site is under (/dcimsum). Everything is built
# in throwaway containers from a copy of the source, and only the site comes back. web/demo has the parts.
set -eu
cd "$(dirname "$0")/.."
out=${1:?usage: scripts/demo.sh OUT_DIR}
# What is in the folder goes, so it has to be new, empty or an earlier site.
if [ -e "$out" ] && [ -n "$(ls -A "$out")" ] && [ ! -e "$out/licenses.txt" ]; then
  echo "demo: $out has something else in it" >&2
  exit 2
fi
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT

# The server, and the database that it begins with, which the same program makes on this machine. xz packs them a third
# smaller than gzip does; the image has it as a part of Python.
# shellcheck disable=SC2016 # The container's shell is to expand what is in the quotes.
scripts/throwaway.sh sh -c '
  set -e
  mkdir /tmp/out
  GOOS=js GOARCH=wasm go build -trimpath -ldflags "-s -w -X github.com/kanggu12/dcimsum/internal/version.Version=$0" -o /tmp/server.wasm ./cmd/dcimsum-demo >&2
  go run ./cmd/dcimsum-demo /tmp/example.db >&2
  for f in server.wasm example.db; do
    python3 -c "import lzma, sys; sys.stdout.buffer.write(lzma.compress(sys.stdin.buffer.read(), preset=9 | lzma.PRESET_EXTREME))" </tmp/$f >/tmp/out/$f.xz
  done
  cp "$(go env GOROOT)/lib/wasm/wasm_exec.js" /tmp/out/
  tar -c -C /tmp/out .' "${VERSION-}" | tar -x -C "$work"
for f in server.wasm.xz example.db.xz wasm_exec.js; do
  [ -s "$work/$f" ] || { echo "demo: the server was not built" >&2; exit 1; }
done

# The pages, and the answers of the server to them, recorded in a browser.
mkdir "$work/src" "$work/site"
git ls-files -co --exclude-standard web api internal/webui/webui.go docs/THIRD_PARTY_NOTICES.md docs/assets/card.png | tar -c -T - | tar -x -C "$work/src"
mkdir "$work/src/server"
mv "$work/server.wasm.xz" "$work/example.db.xz" "$work/wasm_exec.js" "$work/src/server/"
tar -c -C "$work/src" . | docker run --rm -i \
  --security-opt no-new-privileges --memory 8g --pids-limit 4096 --ipc=host \
  -v dcimsum-npm-cache:/root/.npm -e DCIMSUM_THROWAWAY=1 -e BASE="${BASE-/dcimsum}" \
  mcr.microsoft.com/playwright:v1.66.1-noble sh -c '
    set -e
    mkdir /src && cd /src && tar -x
    cd web
    { npm ci --no-audit --no-fund && npm install --no-save --no-audit --no-fund playwright@1.66.1; } >&2
    { npm run gen && npm run build; } >/tmp/build.log 2>&1 || { cat /tmp/build.log >&2; exit 1; }
    node demo/site.mjs /src/server /src/site >&2
    tar -c -C /src/site .
  ' | tar -x -C "$work/site"
[ -s "$work/site/index.html" ] || { echo "demo: the site was not built" >&2; exit 1; }
mkdir -p "$out"
find "${out:?}" -mindepth 1 -maxdepth 1 -exec rm -rf {} +
cp -R "$work/site/." "$out/"
echo "demo: $(du -sh "$out" | cut -f1) in $out" >&2
