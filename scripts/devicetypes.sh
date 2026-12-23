#!/bin/sh
# Make internal/catalog/models.gz, the list of device models in the binary, of the NetBox community's
# device type library as it was at one commit. To take in what was added since, put a newer commit here
# and run it again; the tests of internal/catalog say what changed of the models they name.
#
#   scripts/devicetypes.sh
#
# It works in a throwaway container, and gets the definitions alone: the pictures of the library are ten
# times as large and are not used.
set -eu
cd "$(dirname "$0")/.."
commit=47d7c7a68912e1e0fc7873693a1e577d6dc30e7c
out=$(mktemp)
trap 'rm -f "$out"' EXIT
# shellcheck disable=SC2016 # the variables are the container's
scripts/throwaway.sh sh -c '
  set -e
  git init -q /tmp/library && cd /tmp/library
  git remote add origin https://github.com/netbox-community/devicetype-library
  git fetch -q --depth 1 --filter=blob:none origin "$1"
  git sparse-checkout set --no-cone /device-types/
  git checkout -q FETCH_HEAD
  cd /src/scripts/devicetypes
  go run . /tmp/library "$1" "$(git -C /tmp/library log -1 --format=%cs)"
' sh "$commit" > "$out"
[ -s "$out" ] || { echo "devicetypes: nothing came back" >&2; exit 1; }
cp "$out" internal/catalog/models.gz
echo "internal/catalog/models.gz written, $(wc -c < internal/catalog/models.gz) bytes" >&2
