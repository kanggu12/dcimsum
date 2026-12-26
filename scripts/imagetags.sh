#!/bin/sh
# Have the tags of the image that move lead to a release that is out: X.Y where that is the newest fix
# of its minor release, and latest where it is the newest of all. A fix of an older release, made after
# a newer one is out, is not what people get who name no version: its server does not open a database
# that the newer one has brought up to date.
#
#   scripts/imagetags.sh vX.Y.Z                               name the tags that are to lead to it
#   scripts/imagetags.sh vX.Y.Z ghcr.io/kanggu12/dcimsum      have them do so
#
# It goes by the tags of the repository, and changes nothing where they lead there already. The image of a release is a
# list of the two for the processors, and a copy of such a list has the same digest.
set -eu
cd "$(dirname "$0")/.."
release=${1:?usage: scripts/imagetags.sh vX.Y.Z [IMAGE]}
image=${2:-}
version=${release#v}
minor=${version%.*}

# newest is the highest release of a pattern, by its numbers. One with a suffix is none.
newest() { git tag --list "$1" | grep -E '^v[0-9]+\.[0-9]+\.[0-9]+$' | sort -V | tail -n 1; }
# digest is what a tag leads to, and nothing for one that is not there.
digest() { docker buildx imagetools inspect "$1" --format '{{.Manifest.Digest}}' 2>/dev/null || true; }

for tag in "$minor" latest; do
  case $tag in
    latest) among='v*' ;;
    *) among="v$tag.*" ;;
  esac
  [ "$(newest "$among")" = "$release" ] || continue
  echo "$tag"
  [ -n "$image" ] || continue
  want=$(digest "$image:$version")
  [ -n "$want" ] || { echo "imagetags: there is no $image:$version" >&2; exit 1; }
  if [ "$(digest "$image:$tag")" != "$want" ]; then
    docker buildx imagetools create --tag "$image:$tag" "$image:$version" >&2
    [ "$(digest "$image:$tag")" = "$want" ] || { echo "imagetags: $image:$tag leads elsewhere" >&2; exit 1; }
  fi
done
