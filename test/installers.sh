#!/bin/sh
# Install a release build with the installer it carries, as people would, from a folder laid out
# as a release is: the archives and the checksums under the release's name. It installs into
# this machine's own folders, so it runs only in a throwaway container or on a CI runner:
#
#   make snapshot
#   ALSO="dist build/installers" scripts/throwaway.sh sh test/installers.sh dist build/installers
#
# SMALL names a folder on a small filesystem of its own (48 MB), for the check that a full disk
# leaves the binary that is there as it was; without it that check is left out.
set -eu
[ "${DCIMSUM_THROWAWAY:-}" = 1 ] || [ "${GITHUB_ACTIONS:-}" = true ] ||
  { echo "installers.sh installs into this machine's folders: run it in a throwaway container" >&2; exit 2; }
dist=$(cd "${1:-dist}" && pwd)
inst=$(cd "${2:-build/installers}" && pwd)
fail() { echo "FAIL: $*" >&2; exit 1; }

# The release the installer came with, written in by scripts/installers.sh.
v=$(sed -n 's/^release="\(.*\)"$/\1/p' "$inst/linux-installer.sh")
[ -n "$v" ] || fail "the installer names no release"
plain=${v#v}
# The words of the archives' names for this machine: the installer picks the same.
case "$(uname -s)" in
  Linux) os=linux ;;
  Darwin) os=macos ;;
  *) fail "no release for $(uname -s)" ;;
esac
case "$(uname -m)" in
  x86_64) arch=x64 ;;
  aarch64 | arm64) arch=arm64 ;;
  *) fail "no release for $(uname -m)" ;;
esac
work=$(mktemp -d)
trap 'kill "${pid:-}" 2>/dev/null || true; rm -rf "$work"' EXIT

# The release as GitHub serves it: the files' names have the version without its v, the address
# with it.
mkdir -p "$work/rel/$v"
cp "$dist"/dcimsum-"$plain"-*.tar.gz "$dist"/dcimsum-"$plain"-*.zip "$dist/dcimsum-$plain-checksums.txt" "$work/rel/$v/"
base="file://$work/rel"
# The checksums list the installers under the names they are published as, and the macOS one
# is the Linux one.
for s in linux-installer.sh macos-installer.sh windows-installer.ps1; do
  grep -q " dcimsum-$plain-$s\$" "$dist/dcimsum-$plain-checksums.txt" || fail "the checksums have no $s"
done
cmp -s "$inst/linux-installer.sh" "$inst/macos-installer.sh" || fail "the macOS installer is not the Linux one"

# 1. With nothing set it installs the release it came with, into root's or the user's folder.
DCIMSUM_BASE_URL=$base sh "$inst/linux-installer.sh" >"$work/out" 2>&1 || { cat "$work/out"; fail "the install"; }
if [ "$(id -u)" = 0 ]; then def=/usr/local/bin; else def=$HOME/.local/bin; fi
"$def/dcimsum" version | grep -qx "dcimsum $v" || fail "$def/dcimsum is not $v"
grep -q "installed $def/dcimsum (dcimsum $v)" "$work/out" || fail "the install did not say what it installed: $(cat "$work/out")"
echo "ok   installs $v into $def"

# 2. It replaces a binary that runs: the server goes on with the old file until it is started
# again, and the new one is in place.
bin=$work/bin
DCIMSUM_BASE_URL=$base DCIMSUM_BIN_DIR=$bin sh "$inst/linux-installer.sh" >/dev/null
"$bin/dcimsum" serve --data "$work/data" --listen 127.0.0.1:0 >/dev/null 2>&1 &
pid=$!
sleep 1
kill -0 "$pid" || fail "the server did not start"
DCIMSUM_BASE_URL=$base DCIMSUM_BIN_DIR=$bin sh "$inst/linux-installer.sh" >"$work/out" 2>&1 || { cat "$work/out"; fail "the install over a running server"; }
kill -0 "$pid" || fail "the install stopped the running server"
kill "$pid"
wait "$pid" || true
pid=
left=$(cd "$bin" && find . -mindepth 1 | tr '\n' ' ')
[ "$left" = "./dcimsum " ] || fail "the install left files beside the binary: $left"
echo "ok   replaces a binary that runs"

# 3. A download that does not match the checksums is refused, and the binary there stays.
cp -R "$work/rel" "$work/bad"
printf 'x' >>"$work/bad/$v/dcimsum-$plain-$os-$arch.tar.gz"
cp "$bin/dcimsum" "$work/before"
if DCIMSUM_BASE_URL="file://$work/bad" DCIMSUM_BIN_DIR=$bin sh "$inst/linux-installer.sh" >"$work/out" 2>&1; then
  fail "a download with a wrong checksum was installed"
fi
grep -q "checksum mismatch for dcimsum-$plain-$os-$arch.tar.gz" "$work/out" || fail "the refusal did not say why: $(cat "$work/out")"
cmp -s "$bin/dcimsum" "$work/before" || fail "the refused install changed the binary"
echo "ok   refuses a wrong checksum"

# 4. A release that is not there fails, with its name.
if DCIMSUM_BASE_URL=$base DCIMSUM_BIN_DIR=$bin DCIMSUM_VERSION=0.0.1 sh "$inst/linux-installer.sh" >"$work/out" 2>&1; then
  fail "a release that is not there was installed"
fi
grep -q "could not download dcimsum-0.0.1-$os-$arch.tar.gz" "$work/out" || fail "the failure did not name the file: $(cat "$work/out")"
echo "ok   names a release that is not there"

# 5. On a full disk the install fails, and the binary there stays whole, with nothing beside it.
if [ -n "${SMALL:-}" ]; then
  cp "$bin/dcimsum" "$SMALL/dcimsum"
  dd if=/dev/zero of="$SMALL/fill" bs=1048576 count=100 2>/dev/null || true
  if DCIMSUM_BASE_URL=$base DCIMSUM_BIN_DIR=$SMALL sh "$inst/linux-installer.sh" >"$work/out" 2>&1; then
    fail "the install on a full disk said it worked"
  fi
  cmp -s "$SMALL/dcimsum" "$work/before" || fail "the failed install changed the binary"
  "$SMALL/dcimsum" version | grep -qx "dcimsum $v" || fail "the binary on the full disk does not run"
  left=$(cd "$SMALL" && find . -mindepth 1 | sort | tr '\n' ' ')
  [ "$left" = "./dcimsum ./fill " ] || fail "the failed install left files: $left"
  rm -f "$SMALL/fill" "$SMALL/dcimsum"
  echo "ok   a full disk leaves the binary there"
else
  echo "skip a full disk (SMALL is not set)"
fi

# 6. Each system and machine gets its own archive. uname, sysctl and curl are stand-ins here:
# curl fails at the first download, whose name the message gives.
mkdir "$work/fake"
cat >"$work/fake/uname" <<'EOF'
#!/bin/sh
case "$1" in -s) echo "$FAKE_OS" ;; -m) echo "$FAKE_MACHINE" ;; esac
EOF
cat >"$work/fake/sysctl" <<'EOF'
#!/bin/sh
echo "$FAKE_ARM64"
EOF
printf '#!/bin/sh\nexit 22\n' >"$work/fake/curl"
chmod +x "$work/fake/uname" "$work/fake/sysctl" "$work/fake/curl"
for c in "Linux x86_64 0 linux-x64" "Linux aarch64 0 linux-arm64" "Darwin x86_64 0 macos-x64" "Darwin arm64 1 macos-arm64" \
  "Darwin x86_64 1 macos-arm64"; do
  # shellcheck disable=SC2086 # the words of a case
  set -- $c
  PATH="$work/fake:$PATH" FAKE_OS=$1 FAKE_MACHINE=$2 FAKE_ARM64=$3 DCIMSUM_BASE_URL=$base DCIMSUM_BIN_DIR="$work/none" \
    sh "$inst/linux-installer.sh" >"$work/out" 2>&1 || true
  grep -q "could not download dcimsum-$plain-$4.tar.gz" "$work/out" || fail "$1 $2 (arm64 $3) did not ask for $4: $(cat "$work/out")"
done
[ ! -e "$work/none" ] || fail "a failed download made the folder to install into"
PATH="$work/fake:$PATH" FAKE_OS=FreeBSD FAKE_MACHINE=amd64 sh "$inst/linux-installer.sh" >"$work/out" 2>&1 && fail "FreeBSD was taken"
grep -q "no release for FreeBSD" "$work/out" || fail "FreeBSD: $(cat "$work/out")"
echo "ok   picks the archive of each system and machine, arm64 under Rosetta too"

# 7. A download cut short runs nothing: cut anywhere before its last line, the script starts no
# download and makes no folder. Before, a cut after the first steps ran those steps.
size=$(wc -c <"$inst/linux-installer.sh")
last=$((size - $(tail -n 1 "$inst/linux-installer.sh" | wc -c)))
n=100
while [ "$n" -le "$last" ]; do
  head -c "$n" "$inst/linux-installer.sh" | DCIMSUM_BASE_URL=$base DCIMSUM_BIN_DIR="$work/cut" sh >"$work/out" 2>&1 || true
  if grep -q downloading "$work/out" || [ -e "$work/cut" ]; then
    fail "the script cut at byte $n of $size ran: $(cat "$work/out")"
  fi
  # Every 89 bytes, and the last byte before the line that runs it.
  if [ "$n" -lt "$last" ] && [ $((n + 89)) -gt "$last" ]; then n=$last; else n=$((n + 89)); fi
done
echo "ok   a script cut short runs nothing"

echo "installers: all passed for $v"
