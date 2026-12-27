#!/bin/sh
# Install dcimsum on Linux from a GitHub release. Each release carries this script, with the
# release written in here and below, and it installs that release:
#
#   curl -fsSL https://github.com/kanggu12/dcimsum/releases/download/vX.Y.Z/dcimsum-X.Y.Z-linux-installer.sh | sh
#
# It installs the binary only: it starts nothing and registers no service. Its last lines name the
# commands that do: "dcimsum serve" in a terminal, and "dcimsum service install" for systemd.
#
# Settings, all optional:
#   DCIMSUM_VERSION   release to install (default: the release this script came with; this
#                     copy in the repository installs the latest)
#   DCIMSUM_BIN_DIR   where the binary goes (default: /usr/local/bin for root, else
#                     ~/.local/bin)
#   DCIMSUM_NO_PATH   set to 1 to leave the shell's start-up files as they are
#   DCIMSUM_BASE_URL  where releases are downloaded from (mirrors, tests)
set -eu

# The release this script installs. scripts/installer.sh writes it into the copy each release
# carries; empty here, so a run from the repository installs the latest.
release=""

repo=kanggu12/dcimsum
base=${DCIMSUM_BASE_URL:-https://github.com/$repo/releases/download}
# From GitHub, HTTPS only, redirects too, and TLS 1.2 or newer: a downgrade on the way cannot
# hand over another binary with its own checksums. A mirror named in DCIMSUM_BASE_URL is taken
# as given.
secure="--proto =https --proto-redir =https --tlsv1.2"
[ -n "${DCIMSUM_BASE_URL:-}" ] && from="" || from=$secure

say() { printf '%s\n' "$*"; }
# tint gives a command its colour on a terminal, unless somebody asked for none.
[ -t 1 ] && [ -z "${NO_COLOR-}" ] && [ "${TERM-dumb}" != dumb ] && tints=1 || tints=
tint() { if [ -n "$tints" ]; then printf '\033[1;36m%s\033[0m' "$*"; else printf '%s' "$*"; fi; }
fail() {
  printf 'dcimsum install: %s\n' "$*" >&2
  exit 1
}

# quote writes a path so that a shell reads it back as one word, spaces and quotes included,
# for a command printed to be pasted. A plain path stays as it is.
quote() {
  case $1 in
    *[!A-Za-z0-9/._+-]*) printf "'%s'" "$(printf '%s' "$1" | sed "s/'/'\\\\''/g")" ;;
    *) printf '%s' "$1" ;;
  esac
}

# unit is whether systemd runs this machine and has a service of that name.
unit() { [ -d /run/systemd/system ] && [ -e "/etc/systemd/system/$1.service" ]; }

# start_it says how the server is started in a terminal. A machine that has a gateway and no server is
# there for the gateway alone, and a server beside it is not what an update of that is about.
start_it() {
  if unit dcimsum-gateway && ! unit dcimsum; then return 0; fi
  say "start it with: $(tint "$1 serve")"
}

# keep_running says how dcimsum goes on when the terminal closes and starts with the machine: on
# one that systemd runs, "dcimsum service install" does it. With the service there already, the
# same command gives it the new binary, and "dcimsum gateway install" does so for a gateway: each
# goes on with the old one until then.
keep_running() {
  [ -d /run/systemd/system ] || return 0
  # The whole path: sudo does not look in ~/.local/bin, nor on Red Hat's systems in
  # /usr/local/bin. Someone who is root has no need of sudo, unless only the script was.
  cmd=$(quote "$bin_dir/dcimsum")
  [ "$(id -u)" = 0 ] && [ -z "${SUDO_USER:-}" ] || cmd="sudo $cmd"
  if unit dcimsum; then
    say "bring the service up to date with: $(tint "$cmd service install")"
  elif ! unit dcimsum-gateway; then
    say "keep it running with: $(tint "$cmd service install")"
  fi
  if unit dcimsum-gateway; then say "bring the gateway up to date with: $(tint "$cmd gateway install")"; fi
}

# get downloads a file of the release into $tmp. A server that is busy for a moment is asked again, and
# one that does not answer is given up after a minute. The way out may be through a proxy alone: curl
# takes that from HTTPS_PROXY, and sudo passes none of the terminal's variables on to the script.
get() {
  # shellcheck disable=SC2086 # the options are words of their own
  if curl $from -fsSL --connect-timeout 15 --retry 3 "$base/$version/$1" -o "$tmp/$1"; then return 0; fi
  why="could not download $1"
  if [ -n "${SUDO_USER:-}" ] && [ -z "${HTTPS_PROXY:-}${https_proxy:-}" ]; then
    why="$why; sudo does not pass a proxy on: where there is one, end the command with | sudo HTTPS_PROXY=\"\$HTTPS_PROXY\" sh"
  fi
  fail "$why"
}

# add_to_path puts a folder, written as the shell reads it, on the PATH of the terminals opened
# from now on: a line in the start-up file of each shell that may open one. The PATH of the
# terminal the script runs in is not the script's to change. The line
# adds the folder only when it is missing, since one file may read another (Debian's ~/.profile
# reads ~/.bashrc), and goes in once, however often the script runs. It prints the files it
# wrote to.
add_to_path() {
  line="case \":\$PATH:\" in *\":$1:\"*) ;; *) export PATH=\"$1:\$PATH\" ;; esac"
  # ~/.profile is read by every sh-like shell that logs in, and by the desktops of Debian and
  # Ubuntu when they start. bash reads ~/.bash_profile instead when there is one, and only
  # ~/.bashrc in a terminal opened on a desktop. zsh reads none of them; it reads ~/.zshenv every
  # time it starts, and ~/.zprofile last when it logs in, after /etc/zprofile, which on Alpine
  # sets PATH anew.
  files=.profile
  [ ! -e "$HOME/.bash_profile" ] || files="$files .bash_profile"
  case ${SHELL:-} in
    */bash) files="$files .bashrc" ;;
    */zsh) files="$files .zshenv .zprofile" ;;
  esac
  for f in $files; do
    grep -qsxF "$line" "$HOME/$f" && continue
    printf '\n# dcimsum\n%s\n' "$line" >>"$HOME/$f" || continue
    printf ' ~/%s' "$f"
  done
  # fish and csh read none of the files above, and say it their own way. fish reads every file
  # in conf.d of its folder, which is in XDG_CONFIG_HOME where that is set; tcsh reads ~/.tcshrc
  # when there is one, and ~/.cshrc otherwise.
  case ${SHELL:-} in
    */fish)
      f=${XDG_CONFIG_HOME:-$HOME/.config}/fish/conf.d/dcimsum.fish
      line="contains -- \"$1\" \$PATH; or set -gx PATH \"$1\" \$PATH"
      ;;
    */csh | */tcsh)
      f=$HOME/.cshrc
      [ ! -e "$HOME/.tcshrc" ] || f=$HOME/.tcshrc
      line="echo \":\${PATH}:\" | grep -qF \":$1:\" || setenv PATH \"$1:\${PATH}\""
      ;;
    *) return 0 ;;
  esac
  grep -qsxF "$line" "$f" && return 0
  mkdir -p "$(dirname "$f")" 2>/dev/null
  printf '\n# dcimsum\n%s\n' "$line" >>"$f" || return 0
  case $f in
    "$HOME"/*) printf ' ~/%s' "${f#"$HOME"/}" ;;
    *) printf ' %s' "$f" ;;
  esac
}

# path_now is the command that puts a folder on the PATH of the terminal the script runs in,
# in the language of the user's shell.
path_now() {
  # shellcheck disable=SC2016 # $PATH is for the user's shell to expand, not this one
  case ${SHELL:-} in
    */csh | */tcsh) printf 'setenv PATH "%s:${PATH}"' "$1" ;;
    *) printf 'export PATH="%s:$PATH"' "$1" ;;
  esac
}

# Everything that acts is in this function, called on the last line: a download cut short
# defines half a function, which sh refuses to run, instead of running half the steps.
install_dcimsum() {
  # root installs for everyone, as a service would run it; anyone else for themselves. Without
  # HOME (a bare container, a service) there is no ~/.local/bin to fall back on.
  if [ -n "${DCIMSUM_BIN_DIR:-}" ]; then
    bin_dir=$DCIMSUM_BIN_DIR
    # From the root: it goes on the PATH, where a folder named from here would be another one in
    # every folder a terminal is in. A ~ in quotes is still a ~ when it comes here.
    # shellcheck disable=SC2088 # the ~ as it was typed is what is looked for
    case $bin_dir in
      /*) ;;
      "~/"*) bin_dir=$HOME/${bin_dir#"~/"} ;;
      *) bin_dir=$PWD/${bin_dir#./} ;;
    esac
  elif [ "$(id -u)" = 0 ]; then
    bin_dir=/usr/local/bin
  elif [ -n "${HOME:-}" ]; then
    bin_dir=$HOME/.local/bin
  else
    fail "set DCIMSUM_BIN_DIR or HOME"
  fi

  [ "$(uname -s)" = Linux ] || fail "dcimsum runs on Linux, and this is $(uname -s)"
  # The words are those of the release's file names: x64 for what uname -m calls x86_64, arm64
  # for aarch64.
  case "$(uname -m)" in
    x86_64 | amd64) arch=x64 ;;
    aarch64 | arm64) arch=arm64 ;;
    *) fail "no release for $(uname -m); with Go and Node.js, build from source as CONTRIBUTING.md says" ;;
  esac
  command -v curl >/dev/null 2>&1 || fail "curl is needed"
  command -v tar >/dev/null 2>&1 || fail "tar is needed"

  # The release asked for, else the one this script came with, else the latest: where
  # github.com/<repo>/releases/latest redirects.
  version=${DCIMSUM_VERSION:-$release}
  if [ -z "$version" ]; then
    # shellcheck disable=SC2086 # the options are words of their own
    url=$(curl $secure -fsSLI -o /dev/null -w '%{url_effective}' "https://github.com/$repo/releases/latest") ||
      fail "could not find the latest release; on a network that cannot reach GitHub, set DCIMSUM_BASE_URL and DCIMSUM_VERSION"
    # A release redirects to its tag. With none published yet, GitHub lands on the list of
    # releases instead, whose last word is not a version.
    case "$url" in
      */releases/tag/?*) version=${url##*/} ;;
      *) fail "no release published yet; set DCIMSUM_VERSION or build from source" ;;
    esac
  fi
  case "$version" in
    v*) ;;
    *) version=v$version ;;
  esac
  # A version goes into a URL and a file name: anything but a version is refused here.
  case "$version" in
    *[!A-Za-z0-9.+-]*) fail "not a release: $version" ;;
  esac

  # Every file of a release starts with the name and the version, without its v, and the archive
  # holds a folder of the same name: dcimsum-0.1.0-linux-x64.
  name="dcimsum-${version#v}-linux-$arch"
  archive="$name.tar.gz"
  sums="dcimsum-${version#v}-checksums.txt"
  tmp=$(mktemp -d)
  # The new binary is written under this name first, beside the one it replaces.
  new="$bin_dir/.dcimsum.$$"
  # The download goes away however the script ends, and a binary that is not whole. A signal also
  # stops the install there, with the status a shell gives for it.
  trap 'rm -rf "$tmp"; rm -f "$new"' EXIT
  trap 'exit 130' INT
  trap 'exit 143' TERM

  say "downloading $archive"
  get "$archive"
  get "$sums"

  # Refuse a download whose checksum does not match the release's list.
  want=$(grep " $archive\$" "$tmp/$sums" | cut -d' ' -f1)
  [ -n "$want" ] || fail "$archive is not in $sums"
  if command -v sha256sum >/dev/null 2>&1; then
    got=$(sha256sum "$tmp/$archive" | cut -d' ' -f1)
  else
    got=$(shasum -a 256 "$tmp/$archive" | cut -d' ' -f1)
  fi
  [ "$got" = "$want" ] || fail "checksum mismatch for $archive"

  # Only the binary, out of the archive's folder.
  tar -xzf "$tmp/$archive" -C "$tmp" "$name/dcimsum" || fail "$archive holds no $name/dcimsum"
  mkdir -p "$bin_dir" || fail "could not make $bin_dir"
  # mv would put it into a folder of that name, and say nothing.
  [ ! -d "$bin_dir/dcimsum" ] || fail "$bin_dir/dcimsum is a folder; set DCIMSUM_BIN_DIR to install somewhere else"
  # On a full disk this fails, and the dcimsum that is there stays as it was. The rename that
  # follows is within one folder, so the old binary is replaced whole or not at all; a server
  # that runs it goes on with the old one until it is started again.
  install -m 0755 "$tmp/$name/dcimsum" "$new" || fail "could not write to $bin_dir"
  mv -f "$new" "$bin_dir/dcimsum" || fail "could not write $bin_dir/dcimsum"
  say "installed $bin_dir/dcimsum ($("$bin_dir/dcimsum" version))"

  case ":$PATH:" in
    *":$bin_dir:"*)
      start_it dcimsum
      keep_running
      return 0
      ;;
  esac
  # Not on the PATH yet. A user's own folder goes on it in the shells' start-up files; root's
  # /usr/local/bin is on it already. ~/.local/bin is written as $HOME/.local/bin, so that the
  # line holds when the home moves; another folder as it is, unless a character in it would end
  # the quotes it goes in.
  dir=
  if [ "$(id -u)" != 0 ] && [ "${DCIMSUM_NO_PATH:-}" != 1 ] && [ -n "${HOME:-}" ]; then
    # shellcheck disable=SC2016 # $HOME is for the shell that reads the file to expand
    case $bin_dir in
      "$HOME/.local/bin") dir='$HOME/.local/bin' ;;
      *[\"\\\$\`]*) ;;
      *) dir=$bin_dir ;;
    esac
  fi
  wrote=
  [ -z "$dir" ] || wrote=$(add_to_path "$dir")
  if [ -n "$wrote" ]; then
    say "added $bin_dir to the PATH in$wrote, for terminals opened from now on"
    say "in this terminal, first: $(tint "$(path_now "$dir")")"
    start_it dcimsum
  else
    # Quoted, so that a folder with a space in it can be pasted as it is printed.
    start_it "$(quote "$bin_dir/dcimsum")"
  fi
  keep_running
}

install_dcimsum
