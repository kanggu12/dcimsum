#!/bin/sh
# Print the notes of a release: its section of CHANGELOG.md, without the heading. A release's page
# shows each line break of its text, so a paragraph or an item is put on one line.
#
#   scripts/notes.sh vX.Y.Z
set -eu
cd "$(dirname "$0")/.."
version=${1:?usage: scripts/notes.sh vX.Y.Z}
version=${version#v}
# Up to the next "## " heading.
notes=$(awk -v tag="$version" '
  $0 ~ "^## \\[" tag "\\]( |$)" { found = 1; next }
  found && /^## / { exit }
  !found { next }
  /^$/ || /^#/ || /^ *- / { if (text != "") print text; text = $0; if (/^$/ || /^#/) { print; text = "" }; next }
  { sub(/^ +/, ""); text = text == "" ? $0 : text " " $0 }
  END { if (text != "") print text }
' CHANGELOG.md)
[ -n "$notes" ] || { echo "notes: CHANGELOG.md has nothing of $version" >&2; exit 1; }
printf '%s\n' "$notes"
