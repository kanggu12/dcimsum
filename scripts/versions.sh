#!/bin/sh
# Look that all that names the release names the same one: the newest section of CHANGELOG.md, the
# README, the guides whose commands fetch it, the lab's guide, the badge and the Helm chart. `make
# badges` writes it into the others.
#
#   scripts/versions.sh             CI, with every change
#   scripts/versions.sh vX.Y.Z      and it is that release, with the day of it: what the release
#                                   workflow asks of a tag before anything else, as a tag is not moved
#                                   and what is wrong with it costs its number
set -eu
cd "$(dirname "$0")/.."
wrong=0
bad() {
  echo "versions: $*" >&2
  wrong=1
}

version=$(sed -n 's/^## \[\([0-9][^]]*\)\].*/\1/p' CHANGELOG.md | head -n 1)
[ -n "$version" ] || { bad "CHANGELOG.md names no release"; exit 1; }

if [ $# -gt 0 ]; then
  # Nothing with a suffix: the chart and the demo are of releases alone, and a tag that is one for the
  # files and none for them would be published by half.
  echo "$1" | grep -qxE 'v[0-9]+\.[0-9]+\.[0-9]+' || bad "$1 is not the tag of a release, which is like v1.2.3"
  [ "$1" = "v$version" ] || bad "the tag is $1, and the newest section of CHANGELOG.md is $version"
  grep -qxE "## \[$version\] - [0-9]{4}-[0-9]{2}-[0-9]{2}" CHANGELOG.md || bad "the section of $version in CHANGELOG.md has no day: ## [$version] - YYYY-MM-DD"
fi

# Each place, as `make badges` writes it: what is not of this release is shown with its line.
number='[0-9]+\.[0-9]+\.[0-9]+'
others() {
  file=$1
  shift
  found=0
  for pattern; do
    # The first %s is the number, here any and then this one.
    # shellcheck disable=SC2059 # the pattern has its place for the number
    any=$(printf "$pattern" "$number") this=$(printf "$pattern" "$(echo "$version" | sed 's/\./\\./g')")
    lines=$(grep -noE -e "$any" "$file" || true)
    [ -z "$lines" ] || found=1
    lines=$(echo "$lines" | grep -vE -e ":$this\$" || true)
    [ -z "$lines" ] || bad "$file is of another release than $version: $lines"
  done
  # A pattern that finds nothing any more would look at nothing without a word.
  [ "$found" = 1 ] || bad "$file names no release"
}
for guide in README.md docs/gateways.md lab/README.md; do
  others "$guide" 'dcimsum/releases/download/v%s/' 'dcimsum-%s-' 'ghcr\.io/kanggu12/dcimsum:%s' 'charts/dcimsum --version %s' 'alt="Release v%s"'
done
# shellcheck disable=SC2016 # Markdown, and nothing to expand
others docs/install.md 'is the release, such as `%s`'
others docs/assets/badges/release.svg 'release: v%s'
others deploy/helm/dcimsum/Chart.yaml 'version: %s' 'appVersion: "%s"'
# By itself, so that it is missed when it is not there: the numbers above would do for it.
others deploy/helm/dcimsum/Chart.yaml 'image: ghcr\.io/kanggu12/dcimsum:%s'
[ "$wrong" = 0 ] || { echo "versions: make badges writes the newest release of CHANGELOG.md into the others" >&2; exit 1; }
echo "versions: $version everywhere"
