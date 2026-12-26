#!/bin/sh
# Write the README's badges into docs/assets/badges/, and put the newest release into the commands of
# the README and of the guides (docs/install.md says X.Y.Z) and into the Helm chart. CI looks that none
# was left out (scripts/versions.sh). GitHub shows an
# image from another site through a proxy that gives up after a few seconds, and shields.io
# often takes longer, so a badge linked from there can show as a broken image; a file in the
# repository has no such wait. Run it once a release's section is in CHANGELOG.md:
#
#   make badges
set -eu

root=$(cd "$(dirname "$0")/.." && pwd)
cd "$root"
dir=docs/assets/badges
mkdir -p "$dir"

# The newest release is the first "## [x.y.z]" heading: "## [Unreleased]" has no digit after
# its bracket.
version=$(awk '/^## \[[0-9]/ { gsub(/[][]/, "", $2); print $2; exit }' CHANGELOG.md)
[ -n "$version" ] || { echo "CHANGELOG.md names no release" >&2; exit 1; }

# badge NAME SPEC writes shields.io's static badge SPEC (label-message-colour, spaces as %20)
# to NAME.svg, whole or not at all.
badge() {
  tmp="$dir/$1.svg.tmp"
  curl -fsS --retry 3 --max-time 30 -o "$tmp" "https://img.shields.io/badge/$2.svg"
  # An error page in place of a badge must not replace the one there is.
  grep -q '<svg' "$tmp" || { echo "shields.io sent no SVG for $1" >&2; rm -f "$tmp"; exit 1; }
  mv "$tmp" "$dir/$1.svg"
}

# The release in the blue of the logo's lid, the rest grey.
badge release "release-v$version-2a7aa4"
badge license "license-MIT-555"
badge runs-on "runs%20on-Linux-555"

# edit_file runs sed on a file and puts the result in its place. Not sed -i, whose options differ
# between the seds of GNU and of others.
edit_file() {
  f=$1
  shift
  sed "$@" "$f" >"$f.tmp"
  mv "$f.tmp" "$f"
}

# The README's alt text says the same, for a reader without images.
edit_file README.md -e "s/alt=\"Release v[0-9][0-9.]*\"/alt=\"Release v$version\"/"

# Each release's installer installs that release, so a command naming an older one would install the
# older one, and one that brings a gateway up to date would take it back. The address has the v and
# the files' names and the image tag do not. The lab's guide starts the image of a release too.
for guide in README.md docs/gateways.md lab/README.md; do
  edit_file "$guide" -E \
    -e "s|dcimsum/releases/download/v[0-9]+\.[0-9]+\.[0-9]+/|dcimsum/releases/download/v$version/|g" \
    -e "s|dcimsum-[0-9]+\.[0-9]+\.[0-9]+-|dcimsum-$version-|g" \
    -e "s|ghcr\.io/kanggu12/dcimsum:[0-9]+\.[0-9]+\.[0-9]+|ghcr.io/kanggu12/dcimsum:$version|g" \
    -e "s|(charts/dcimsum --version )[0-9]+\.[0-9]+\.[0-9]+|\1$version|g"
done
# docs/install.md writes X.Y.Z and says once what that is.
edit_file docs/install.md -E -e "s|(is the release, such as \`)[0-9.]+|\1$version|"
# The chart's own number and the release it runs, for an install from the repository; the release
# workflow packs the published chart with the number of its tag. The image that Artifact Hub shows is
# packed as it is here.
edit_file deploy/helm/dcimsum/Chart.yaml -E -e "s|^version: .*|version: $version|" -e "s|^appVersion: .*|appVersion: \"$version\"|" \
  -e "s|(image: ghcr\.io/kanggu12/dcimsum:)[0-9.]+|\1$version|"
echo "wrote $dir: release v$version; the commands of the guides and the chart name v$version"
