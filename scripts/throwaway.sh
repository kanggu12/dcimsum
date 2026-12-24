#!/bin/sh
# Run a command on a copy of this repository, in a container that is gone after. Every Go test
# and every run of the server goes through here: the server writes in its data folder and the
# tests delete what they make, and a fault in either then reaches the copy and nothing else.
#
#   scripts/throwaway.sh                          the Go tests
#   scripts/throwaway.sh go test ./internal/...   any other command
#
# The container gets no folder of this machine, not even to read, and no more rights than Docker
# gives by itself. Files that git ignores stay behind, but for the folders named in ALSO. NET is a
# Docker network to join (the lab's, for the tests that collect from it). IMAGE is another image
# with Go in it. DCIMSUM_TEST_DATABASE_URL is the database server to test on (scripts/dbtest.sh).
# What Go fetched stays in the volumes dcimsum-go-mod and dcimsum-go-cache.
set -eu
cd "$(dirname "$0")/.."
[ $# -gt 0 ] || set -- go test -race -gcflags=modernc.org/sqlite/lib=-race=false -gcflags=modernc.org/libc=-race=false -gcflags=modernc.org/memory=-race=false -timeout 60m -count=1 ./...
version=$(sed -n 's/^toolchain go//p' go.mod)
files=$(mktemp)
trap 'rm -f "$files"' EXIT
# The files as they are now, also those not yet added. What was deleted and not yet committed is
# left out.
{
  git ls-files -co --exclude-standard
  for d in ${ALSO-}; do find "$d" -type f; done
} | while IFS= read -r f; do if [ -e "$f" ] || [ -L "$f" ]; then printf '%s\n' "$f"; fi; done > "$files"
tar -c -T "$files" | docker run --rm -i \
  --security-opt no-new-privileges --memory 8g --pids-limit 4096 \
  ${NET:+--network "$NET"} \
  -v dcimsum-go-mod:/go/pkg/mod -v dcimsum-go-cache:/root/.cache -e DCIMSUM_THROWAWAY=1 \
  ${DCIMSUM_TEST_DATABASE_URL:+-e "DCIMSUM_TEST_DATABASE_URL=$DCIMSUM_TEST_DATABASE_URL"} \
  "${IMAGE:-golang:$version-bookworm}" \
  sh -c 'mkdir /src && cd /src && tar -x && git init -q . && exec "$@"' sh "$@"
