#!/bin/sh
# Install a release build with the installer it carries, as people would, from a folder laid out
# as a release is: the archives and the checksums under the release's name. It installs into
# this machine's own folders, so it runs only in a throwaway container or on a CI runner:
#
#   make snapshot
#   ALSO="dist build/installer" scripts/throwaway.sh sh test/installer.sh dist build/installer
#
# SMALL names a folder on a small filesystem of its own (64 MB: the binary has to fit), for the
# check that a full disk leaves the binary that is there as it was; without it that check is left
# out.
set -eu
[ "${DCIMSUM_THROWAWAY:-}" = 1 ] || [ "${GITHUB_ACTIONS:-}" = true ] ||
  { echo "installer.sh installs into this machine's folders: run it in a throwaway container" >&2; exit 2; }
dist=$(cd "${1:-dist}" && pwd)
inst=$(cd "${2:-build/installer}" && pwd)
fail() { echo "FAIL: $*" >&2; exit 1; }

# The release the installer came with, written in by scripts/installer.sh.
v=$(sed -n 's/^release="\(.*\)"$/\1/p' "$inst/linux-installer.sh")
[ -n "$v" ] || fail "the installer names no release"
plain=${v#v}
# The word of the archives' names for this machine: the installer picks the same.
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
cp "$dist"/dcimsum-"$plain"-*.tar.gz "$dist/dcimsum-$plain-checksums.txt" "$work/rel/$v/"
base="file://$work/rel"
# The checksums list the installer under the name it is published as.
grep -q " dcimsum-$plain-linux-installer.sh\$" "$dist/dcimsum-$plain-checksums.txt" || fail "the checksums have no installer"
# A release holds the two archives and nothing for another system.
archives=$(cd "$work/rel/$v" && for f in *.tar.gz; do printf '%s ' "$f"; done)
[ "$archives" = "dcimsum-$plain-linux-arm64.tar.gz dcimsum-$plain-linux-x64.tar.gz " ] || fail "the release holds: $archives"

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
printf 'x' >>"$work/bad/$v/dcimsum-$plain-linux-$arch.tar.gz"
cp "$bin/dcimsum" "$work/before"
if DCIMSUM_BASE_URL="file://$work/bad" DCIMSUM_BIN_DIR=$bin sh "$inst/linux-installer.sh" >"$work/out" 2>&1; then
  fail "a download with a wrong checksum was installed"
fi
grep -q "checksum mismatch for dcimsum-$plain-linux-$arch.tar.gz" "$work/out" || fail "the refusal did not say why: $(cat "$work/out")"
cmp -s "$bin/dcimsum" "$work/before" || fail "the refused install changed the binary"
echo "ok   refuses a wrong checksum"

# 4. A release that is not there fails, with its name.
if DCIMSUM_BASE_URL=$base DCIMSUM_BIN_DIR=$bin DCIMSUM_VERSION=0.0.1 sh "$inst/linux-installer.sh" >"$work/out" 2>&1; then
  fail "a release that is not there was installed"
fi
grep -q "could not download dcimsum-0.0.1-linux-$arch.tar.gz" "$work/out" || fail "the failure did not name the file: $(cat "$work/out")"
echo "ok   names a release that is not there"

# Under sudo the terminal's proxy is not there, and a download that fails says how to pass it on. It is
# not said where the script has one, or runs without sudo.
# shellcheck disable=SC2016 # printed for the terminal to expand
hint='| sudo HTTPS_PROXY="$HTTPS_PROXY" sh'
nothing() {
  if env "$@" DCIMSUM_BASE_URL="$base" DCIMSUM_BIN_DIR="$bin" DCIMSUM_VERSION=0.0.1 sh "$inst/linux-installer.sh" >"$work/out" 2>&1; then
    fail "a release that is not there was installed"
  fi
}
nothing -u HTTPS_PROXY -u https_proxy SUDO_USER=someone
grep -qF "$hint" "$work/out" || fail "nothing of the proxy under sudo: $(cat "$work/out")"
for with in "SUDO_USER=someone HTTPS_PROXY=http://127.0.0.1:1" "-u SUDO_USER"; do
  # shellcheck disable=SC2086 # several words
  nothing $with
  if grep -qF "$hint" "$work/out"; then fail "the proxy is named with $with: $(cat "$work/out")"; fi
done
echo "ok   says how a proxy gets past sudo"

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

# 6. Each processor gets its own archive, and a system other than Linux is refused before
# anything is downloaded. uname and curl are stand-ins here: curl fails at the first download,
# whose name the message gives.
mkdir "$work/fake"
cat >"$work/fake/uname" <<'EOF'
#!/bin/sh
case "$1" in -s) echo "$FAKE_OS" ;; -m) echo "$FAKE_MACHINE" ;; esac
EOF
printf '#!/bin/sh\nexit 22\n' >"$work/fake/curl"
chmod +x "$work/fake/uname" "$work/fake/curl"
for c in "x86_64 x64" "amd64 x64" "aarch64 arm64" "arm64 arm64"; do
  PATH="$work/fake:$PATH" FAKE_OS=Linux FAKE_MACHINE=${c% *} DCIMSUM_BASE_URL=$base DCIMSUM_BIN_DIR="$work/none" \
    sh "$inst/linux-installer.sh" >"$work/out" 2>&1 || true
  grep -q "could not download dcimsum-$plain-linux-${c#* }.tar.gz" "$work/out" || fail "${c% *} did not ask for ${c#* }: $(cat "$work/out")"
done
[ ! -e "$work/none" ] || fail "a failed download made the folder to install into"
for os in Darwin FreeBSD; do
  PATH="$work/fake:$PATH" FAKE_OS=$os FAKE_MACHINE=amd64 sh "$inst/linux-installer.sh" >"$work/out" 2>&1 && fail "$os was taken"
  grep -q "dcimsum runs on Linux, and this is $os" "$work/out" || fail "$os: $(cat "$work/out")"
done
PATH="$work/fake:$PATH" FAKE_OS=Linux FAKE_MACHINE=riscv64 sh "$inst/linux-installer.sh" >"$work/out" 2>&1 && fail "riscv64 was taken"
grep -q "no release for riscv64" "$work/out" || fail "riscv64: $(cat "$work/out")"
echo "ok   picks the archive of each processor, and refuses other systems"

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

# 8. The start command the script prints is pasted as it is, also for a folder with a space.
DCIMSUM_BASE_URL=$base DCIMSUM_BIN_DIR="$work/my bin" DCIMSUM_NO_PATH=1 sh "$inst/linux-installer.sh" >"$work/out" 2>&1 ||
  { cat "$work/out"; fail "the install into a folder with a space"; }
cmd=$(sed -n 's/^start it with: \(.*\) serve$/\1 version/p' "$work/out")
[ -n "$cmd" ] || fail "no start command: $(cat "$work/out")"
eval "$cmd" | grep -qx "dcimsum $v" || fail "the printed command does not run: $cmd"
echo "ok   prints a start command that pastes as it is"

# A folder named from where one is goes on the PATH from the root: as it was typed, it was another
# folder in every folder a terminal is in.
mkdir "$work/from"
(cd "$work/from" && DCIMSUM_BASE_URL=$base DCIMSUM_BIN_DIR=./here DCIMSUM_NO_PATH=1 sh "$inst/linux-installer.sh") >"$work/out" 2>&1 ||
  { cat "$work/out"; fail "the install into a folder named from here"; }
grep -qF "start it with: $work/from/here/dcimsum serve" "$work/out" || fail "not named from the root: $(cat "$work/out")"
echo "ok   a folder named from here is named from the root"

# The last line names the command that makes it a service, where systemd runs the machine and only
# there, and it pastes as it is too. A container has no systemd: its folder is made for this and
# goes again, as root there, so that both answers are seen.
last_line() {
  DCIMSUM_BASE_URL=$base DCIMSUM_BIN_DIR="$work/my bin" DCIMSUM_NO_PATH=1 SUDO_USER=$1 sh "$inst/linux-installer.sh" >"$work/out" 2>&1 ||
    { cat "$work/out"; fail "the install"; }
  tail -n 1 "$work/out"
}
for_service="'$work/my bin/dcimsum' service install"
if [ ! -d /run/systemd/system ]; then
  got=$(last_line "")
  [ "$got" = "start it with: '$work/my bin/dcimsum' serve" ] || fail "without systemd the last line is: $got"
  [ "$(id -u)" != 0 ] || { mkdir -p /run/systemd/system; made=1; }
fi
if [ -d /run/systemd/system ]; then
  # Only the script ran as root, or nothing did: the person at the terminal needs sudo.
  got=$(last_line someone)
  [ "$got" = "keep it running with: sudo $for_service" ] || fail "with systemd the last line is: $got"
  if [ "$(id -u)" = 0 ]; then
    got=$(last_line "")
    [ "$got" = "keep it running with: $for_service" ] || fail "for root the last line is: $got"
  fi
  if [ "${made:-}" = 1 ]; then
    mkdir -p /etc/systemd/system
    : >/etc/systemd/system/dcimsum.service
    got=$(last_line "")
    [ "$got" = "bring the service up to date with: $for_service" ] || fail "with a service the last line is: $got"
    # A gateway beside it goes on with the old binary too, and has a command of its own.
    for_gateway="'$work/my bin/dcimsum' gateway install"
    : >/etc/systemd/system/dcimsum-gateway.service
    got=$(last_line "")
    [ "$got" = "bring the gateway up to date with: $for_gateway" ] || fail "with a gateway the last line is: $got"
    grep -qF "bring the service up to date with: $for_service" "$work/out" || fail "with both only one is named: $(cat "$work/out")"
    # On a machine that is there for its gateway nobody is told to start a server.
    rm /etc/systemd/system/dcimsum.service
    got=$(last_line "")
    [ "$got" = "bring the gateway up to date with: $for_gateway" ] || fail "with a gateway alone the last line is: $got"
    if grep -qE "serve|service install" "$work/out"; then fail "with a gateway alone a server is offered: $(cat "$work/out")"; fi
    rm /etc/systemd/system/dcimsum-gateway.service
    rmdir /run/systemd/system
  fi
  echo "ok   names the command that makes it a service"
else
  echo "skip the command that makes it a service (no systemd, and not root)"
fi

# 9. The README's quick start, as a new user pastes it into the shell they log in with: the
# lines of its first block, with the release's address pointed at the files here. Debian puts
# ~/.local/bin on the PATH only when it is there at login, Alpine never, and "dcimsum serve"
# was not found. Then a new terminal, logged in or opened on a desktop, finds dcimsum too. It
# needs a user of its own: as root in a container, or with sudo on a CI runner.
as_root() { if [ "$(id -u)" = 0 ]; then "$@"; else sudo -n "$@"; fi; }
quick_start() {
  user=$1
  shell=$2
  if command -v useradd >/dev/null 2>&1; then
    as_root useradd -m -s "$shell" "$user"
  else
    as_root adduser -D -s "$shell" "$user"
  fi
  q=$work/$user
  mkdir "$q"
  # The release stands in for GitHub; the server listens where nothing else does.
  cp "$inst/linux-installer.sh" "$q/"
  {
    echo "export DCIMSUM_BASE_URL=$base DCIMSUM_LISTEN=127.0.0.1:0"
    # The first code block of the quick start.
    awk '/^## Quick start$/ { l = 1; next } l && /^```/ { if (b) exit; b = 1; next } b' "$readme" |
      sed "s|https://github.com/kanggu12/dcimsum/releases/download/[^ ]*-linux-installer.sh|file://$q/linux-installer.sh|"
  } >"$q/lines"
  grep -q "^curl -fsSL file://$q/linux-installer.sh | sh\$" "$q/lines" || fail "the README has no install line: $(cat "$q/lines")"
  grep -qx 'dcimsum serve' "$q/lines" || fail "the README's first block does not start the server: $(cat "$q/lines")"
  chmod -R a+rX "$work"
  # Red Hat's systems put ~/.local/bin on every user's PATH: the script then has nothing to add.
  # shellcheck disable=SC2016 # expanded by the user's shell
  had=$(as_root su -l "$user" -c 'case ":$PATH:" in *":$HOME/.local/bin:"*) echo yes ;; esac') || true
  # Some systems give a new user a ~/.bash_profile, which gets the line as well.
  # shellcheck disable=SC2016 # expanded by the user's shell
  more=$(as_root su -l "$user" -c '[ ! -e ~/.bash_profile ] || echo yes') || true
  as_root su -l "$user" <"$q/lines" >"$q/out" 2>&1 &
  qpid=$!
  for _ in $(seq 150); do
    grep -q '/setup?code=' "$q/out" && break
    kill -0 "$qpid" 2>/dev/null || break
    sleep 0.1
  done
  # The server runs until it is stopped: every process of the user, found by its owner.
  uid=$(id -u "$user")
  for p in /proc/[0-9]*; do
    [ "$(stat -c %u "$p" 2>/dev/null)" != "$uid" ] || as_root kill "${p#/proc/}" 2>/dev/null || true
  done
  wait "$qpid" || true
  grep -q '/setup?code=' "$q/out" || fail "the quick start as $user ($shell) did not start dcimsum: $(cat "$q/out")"
  # A new terminal. One logged in reads ~/.profile, or ~/.zshenv and ~/.zprofile for zsh (where
  # Alpine's /etc/zsh/zprofile sets PATH anew in between); one opened on a desktop, which has
  # the PATH the desktop started with, reads ~/.bashrc or ~/.zshenv.
  found=$(as_root su -l "$user" -c 'command -v dcimsum' 2>&1) || true
  case $found in */.local/bin/dcimsum) ;; *) fail "a new login of $user ($shell) does not find dcimsum: $found" ;; esac
  case $had$shell in
    # Where logging in gives every user the folder, the desktop's own PATH has it.
    yes*) ;;
    */bash | */zsh)
      # shellcheck disable=SC2016 # expanded by the user's shell
      found=$(as_root su -l "$user" -c 'env -i HOME="$HOME" PATH=/usr/local/bin:/usr/bin:/bin "$SHELL" -i -c "command -v dcimsum" </dev/null 2>/dev/null') || true
      case $found in */.local/bin/dcimsum) ;; *) fail "a terminal $user ($shell) opens on a desktop does not find dcimsum: $found" ;; esac
      ;;
  esac
  # Run again, the script adds no second line.
  as_root su -l "$user" -c "DCIMSUM_BASE_URL=$base sh $q/linux-installer.sh" >"$q/out" 2>&1 || fail "the second install as $user: $(cat "$q/out")"
  # shellcheck disable=SC2016 # expanded by the user's shell
  lines=$(as_root su -l "$user" -c 'cat ~/.profile ~/.bash_profile ~/.bashrc ~/.zshenv ~/.zprofile 2>/dev/null | grep -c "^# dcimsum\$"') || true
  case $shell in */bash) want=2 ;; */zsh) want=3 ;; *) want=1 ;; esac
  [ -z "$more" ] || want=$((want + 1))
  [ "$had" != yes ] || want=0
  [ "$lines" = "$want" ] || fail "after a second install $user ($shell) has $lines PATH lines, not $want"
  echo "ok   the README's quick start as a new user with $shell, and a new terminal after"
}
# fish and csh read none of the sh files: the script writes their own, and says the command
# for the terminal open now in their words. The README's export line is for sh-like shells.
other_shell() {
  user=$1
  shell=$2
  if command -v useradd >/dev/null 2>&1; then
    as_root useradd -m -s "$shell" "$user"
  else
    as_root adduser -D -s "$shell" "$user"
  fi
  q=$work/$user
  mkdir "$q"
  # The user cannot read root's folders: the script goes where the user can. env sets the
  # variable, since csh has no VAR=value before a command.
  cp "$inst/linux-installer.sh" "$q/"
  chmod -R a+rX "$work"
  as_root su -l "$user" -c "env DCIMSUM_BASE_URL=$base sh $q/linux-installer.sh" >"$q/out" 2>&1 || fail "the install as $user ($shell): $(cat "$q/out")"
  case $shell in
    */fish) now='export PATH=' conf=.config/fish/conf.d/dcimsum.fish find='command -v dcimsum' ;;
    *) now='setenv PATH ' conf=.cshrc find='which dcimsum' ;;
  esac
  grep -q "^in this terminal, first: $now" "$q/out" || fail "the install as $user ($shell) does not say how to use it now: $(cat "$q/out")"
  found=$(as_root su -l "$user" -c "$find" 2>&1) || true
  case $found in */.local/bin/dcimsum) ;; *) fail "a new login of $user ($shell) does not find dcimsum: $found" ;; esac
  as_root su -l "$user" -c "env DCIMSUM_BASE_URL=$base sh $q/linux-installer.sh" >"$q/out" 2>&1 || fail "the second install as $user: $(cat "$q/out")"
  lines=$(as_root grep -c '^# dcimsum$' "$(eval echo "~$user")/$conf") || true
  [ "$lines" = 1 ] || fail "after a second install $user ($shell) has $lines PATH lines in ~/$conf, not 1"
  case $shell in
    */fish)
      # Who keeps the settings in another folder has fish read its files there. The PATH is as it
      # was before the first install.
      as_root su -l "$user" -c "env PATH=/usr/bin:/bin XDG_CONFIG_HOME=$(eval echo "~$user")/kept DCIMSUM_BASE_URL=$base sh $q/linux-installer.sh" >"$q/out" 2>&1 || fail "the install as $user with XDG_CONFIG_HOME: $(cat "$q/out")"
      grep -q '^added .* in ~/kept/fish/conf.d/dcimsum.fish,' "$q/out" || fail "the install as $user with XDG_CONFIG_HOME does not write there: $(cat "$q/out")"
      # shellcheck disable=SC2016 # expanded by the user's shell
      found=$(as_root su -l "$user" -c 'env PATH=/usr/bin:/bin XDG_CONFIG_HOME="$HOME/kept" "$SHELL" -l -c "command -v dcimsum"' 2>&1) || true
      case $found in */.local/bin/dcimsum) ;; *) fail "fish with XDG_CONFIG_HOME does not find dcimsum: $found" ;; esac
      ;;
  esac
  echo "ok   a new terminal of a user with $shell finds dcimsum"
}
readme=$(cd "$(dirname "$0")/.." && pwd)/README.md
# The dcimsum the first install put in /usr/local/bin, when it ran as root, goes: the user's
# shell would find it there, and only the one the quick start installs counts.
[ "$def" != /usr/local/bin ] || rm -f /usr/local/bin/dcimsum
if ! { [ "$(id -u)" = 0 ] || sudo -n true 2>/dev/null; }; then
  echo "skip the README's quick start as a new user (as root or with sudo)"
else
  # The shell a new user gets: bash where useradd is (Debian, Ubuntu), BusyBox sh on Alpine;
  # and zsh where it is installed.
  if command -v useradd >/dev/null 2>&1; then quick_start dcimsum-qs-bash /bin/bash; else quick_start dcimsum-qs-sh /bin/sh; fi
  zsh=$(command -v zsh || true)
  if [ -n "$zsh" ]; then quick_start dcimsum-qs-zsh "$zsh"; else echo "skip the quick start with zsh (not installed)"; fi
  for s in fish tcsh; do
    p=$(command -v "$s" || true)
    if [ -n "$p" ]; then other_shell "dcimsum-qs-$s" "$p"; else echo "skip a new terminal with $s (not installed)"; fi
  done
fi
echo "installer: all passed for $v"
