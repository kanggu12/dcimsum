#!/bin/sh
# Run the Go tests built for Windows under Wine, in a throwaway container, for a check of the
# Windows side on a machine that is not Windows. CI runs them on a real Windows as well.
#
#   scripts/wintest.sh                    every package with tests
#   scripts/wintest.sh ./internal/vault   only these packages
#
# Each package's tests are built with GOOS=windows go test -c and run with Wine in the
# package's folder, where they find their testdata. The container is the one of
# scripts/throwaway.sh with Wine added: it gets a copy of the repository and no folder of this
# machine. WINE_IMAGE names the image it builds (default dcimsum-wintest:local).
#
# Wine 10 or newer: Go 1.24 and later need bcryptprimitives.dll, which Wine 8 lacks, so the
# image starts from Go's Debian 13 image.
set -eu
cd "$(dirname "$0")/.."
version=$(sed -n 's/^toolchain go//p' go.mod)
image=${WINE_IMAGE:-dcimsum-wintest:local}
# Built from stdin with no build context: nothing of this folder goes into the image.
printf 'FROM golang:%s-trixie\nRUN apt-get update && apt-get install -y --no-install-recommends wine wine64 && rm -rf /var/lib/apt/lists/*\n' "$version" |
  docker build -q -t "$image" - >/dev/null
# The script is expanded in the container, not here.
# shellcheck disable=SC2016
IMAGE=$image scripts/throwaway.sh sh -c '
  # Wine prints much about what it emulates; the tests have their own output. Without a UTF-8
  # locale Wine cannot name a file in anything but ASCII, which Windows can.
  export WINEDEBUG=-all WINEPREFIX=/tmp/wine LANG=C.UTF-8
  # The first start makes the Wine prefix; done once here, it does not count against a test.
  wineboot -i >/dev/null 2>&1 || true
  mkdir /tmp/t
  [ $# -gt 0 ] || set -- ./...
  failed=""
  for p in $(GOOS=windows go list -f "{{if or .TestGoFiles .XTestGoFiles}}{{.ImportPath}}{{end}}" "$@"); do
    exe=/tmp/t/$(echo "$p" | tr / _).exe
    if ! GOOS=windows go test -c -o "$exe" "$p"; then
      failed="$failed $p"
      continue
    fi
    dir=$(GOOS=windows go list -f "{{.Dir}}" "$p")
    # In the package folder, as go test runs a test binary.
    if (cd "$dir" && timeout 900 wine "$exe" -test.count=1 >/tmp/t/out 2>&1); then
      echo "ok   $p"
    else
      echo "FAIL $p"
      cat /tmp/t/out
      failed="$failed $p"
    fi
  done
  [ -z "$failed" ] || { echo "wintest: failed:$failed" >&2; exit 1; }
  echo "wintest: all passed under $(wine --version)"
' sh "$@"
