#!/bin/sh
# Run npm work for the web app in a throwaway Node container, and copy back only what it makes:
# package.json and package-lock.json, the API types generated from api/openapi.json, and the
# built pages (into internal/webui/dist, which the Go binary embeds).
#
#   scripts/web.sh build              install, generate the API types, type-check and build
#   scripts/web.sh check              the same without keeping the build
#   scripts/web.sh npm install foo    any command, run in web/ after npm ci
#
# The folder is copied in, never mounted, so nothing that runs in the container (package
# scripts included) can change files here other than the ones copied back.
set -eu
cd "$(dirname "$0")/.."
image=node:24-bookworm-slim
out=$(mktemp -d)
trap 'rm -rf "$out"' EXIT

case "${1-}" in
build) set -- sh -c 'npm run gen && npm run typecheck && npm run build' ;;
check) set -- sh -c 'npm run gen && npm run typecheck && npm run lint && npm test' ;;
"") echo "usage: scripts/web.sh build|check|<command...>" >&2; exit 2 ;;
esac

git ls-files -co --exclude-standard web api | tar -c -T - | docker run --rm -i \
  --security-opt no-new-privileges --memory 6g --pids-limit 4096 \
  -v dcimsum-npm-cache:/root/.npm \
  -e DCIMSUM_THROWAWAY=1 \
  "$image" sh -c '
    set -e
    mkdir /src && cd /src && tar -x
    cd web
    if [ -f package-lock.json ]; then npm ci --no-audit --no-fund >&2; else npm install --no-audit --no-fund >&2; fi
    "$@" >&2
    # Only these come back; anything else the container made stays in it.
    cd /src
    set --
    for f in web/package.json web/package-lock.json web/src/api/schema.d.ts web/dist; do [ -e "$f" ] && set -- "$@" "$f"; done
    tar -c "$@"
  ' sh "$@" | tar -x -C "$out"

cp "$out/web/package.json" web/package.json
[ -f "$out/web/package-lock.json" ] && cp "$out/web/package-lock.json" web/package-lock.json
[ -f "$out/web/src/api/schema.d.ts" ] && mkdir -p web/src/api && cp "$out/web/src/api/schema.d.ts" web/src/api/schema.d.ts
if [ -d "$out/web/dist" ] && [ "${1-}" = sh ] && [ "${3-}" = 'npm run gen && npm run typecheck && npm run build' ]; then
  # Replace the embedded build, keeping the placeholder that lets Go build without one.
  find "${PWD:?}/internal/webui/dist" -mindepth 1 ! -name .gitkeep -exec rm -rf {} +
  cp -R "$out/web/dist/." internal/webui/dist/
  echo "web: built into internal/webui/dist" >&2
fi
