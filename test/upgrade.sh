#!/bin/sh
# Upgrade a database that a release made: the release is set up with the example data center and
# collects from its machines, then this build migrates the database and serves it, and every row
# the release left is held against what is there after (TestUpgradeFromRelease). The release's
# source is a folder that git ignores, given to the container by ALSO. Run in a throwaway
# container only:
#
#   mkdir -p scratch/v0.2.1 && git archive v0.2.1 | tar -x -C scratch/v0.2.1
#   ALSO=scratch/v0.2.1 scripts/throwaway.sh sh test/upgrade.sh scratch/v0.2.1
#   ALSO=scratch/v0.2.1 scripts/dbtest.sh mysql:8.0.21 sh test/upgrade.sh scratch/v0.2.1
set -eu
[ "${DCIMSUM_THROWAWAY:-}" = 1 ] || { echo "upgrade.sh runs in a throwaway container: scripts/throwaway.sh sh test/upgrade.sh FOLDER" >&2; exit 2; }
release=${1:?usage: test/upgrade.sh FOLDER, the source of the release}
# Each is its own module: the release is built with the modules it was released with.
(cd "$release" && go build -o /tmp/release ./cmd/dcimsum)
go build -o /tmp/dcimsum ./cmd/dcimsum
DCIMSUM_RELEASE_BINARY=/tmp/release DCIMSUM_BINARY=/tmp/dcimsum exec go test -count=1 -timeout 10m -run '^TestUpgradeFromRelease$' -v ./internal/store
