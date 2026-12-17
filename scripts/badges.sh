#!/bin/sh
# Write the README's badges into docs/assets/badges/, and put the newest release into the
# README's install commands (docs/install.md says X.Y.Z). GitHub shows an image from another site
# through a proxy that gives up after a few seconds, and shields.io often takes longer, so a
# badge linked from there can show as a broken image; a file in the repository has no such
# wait. Run it once a release's section is in CHANGELOG.md:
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

# The release in the green of a device that is fine, as the lights of the logo; the rest grey.
badge release "release-v$version-20a04e"
badge license "license-MIT-555"
badge runs-on "runs%20on-Linux%2C%20macOS%20and%20Windows-555"

# edit_readme runs sed on the README and puts the result in its place. Not sed -i: the sed of
# macOS takes the word after -i as the ending of a backup file, so "-i -E" made a README.md-E
# and read the expressions without -E, and nothing was replaced.
edit_readme() {
  edit_file README.md "$@"
}
edit_file() {
  f=$1
  shift
  sed "$@" "$f" >"$f.tmp"
  mv "$f.tmp" "$f"
}

# The README's alt text says the same, for a reader without images.
edit_readme -e "s/alt=\"Release v[0-9][0-9.]*\"/alt=\"Release v$version\"/"

# Each release's installer installs that release, so a command naming an older one would
# install the older one. The address has the v and the files' names and the image tag do not.
edit_readme -E \
  -e "s|dcimsum/releases/download/v[0-9]+\.[0-9]+\.[0-9]+/|dcimsum/releases/download/v$version/|g" \
  -e "s|dcimsum-[0-9]+\.[0-9]+\.[0-9]+-|dcimsum-$version-|g" \
  -e "s|ghcr\.io/kanggu12/dcimsum:[0-9]+\.[0-9]+\.[0-9]+|ghcr.io/kanggu12/dcimsum:$version|g"
# The lab's guide starts the image of a release too.
edit_file lab/README.md -E -e "s|ghcr\.io/kanggu12/dcimsum:[0-9]+\.[0-9]+\.[0-9]+|ghcr.io/kanggu12/dcimsum:$version|g"
echo "wrote $dir: release v$version; the README's install commands name v$version"
