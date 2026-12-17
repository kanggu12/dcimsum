#!/bin/sh
# Write api/openapi.json, the API description the web client is generated from, from what the
# server declares. A test fails when the two differ.
set -eu
cd "$(dirname "$0")/.."
tmp=$(mktemp)
trap 'rm -f "$tmp"' EXIT
scripts/throwaway.sh go run ./cmd/dcimsum openapi > "$tmp"
# Refuse to write something that is not the description (a build error printed instead).
head -c 20 "$tmp" | grep -q '^{' || { echo "gen-api: the output is not JSON" >&2; cat "$tmp" >&2; exit 1; }
mkdir -p api
mv "$tmp" api/openapi.json
trap - EXIT
echo "api/openapi.json written"
