#!/bin/sh
# Make a build a systemd service of this machine with "dcimsum service install", use it as people
# would, and take it off again. It makes a user, writes to /etc, /usr/local/bin, /var/lib and /srv and
# starts and stops a service, all of it for real and on the machine it runs on. A container has no
# systemd, so this is for a CI runner, which is a machine of its own and gone after:
#
#   CGO_ENABLED=0 go build -o dcimsum ./cmd/dcimsum
#   CI=true sh test/service.sh ./dcimsum
#
# It asks the API with curl and jq.
set -eu
[ "${CI:-}" = true ] ||
  { echo "service.sh changes the machine it runs on: it is for a CI runner (CI=true)" >&2; exit 2; }
bin=$(realpath "${1:?usage: CI=true sh test/service.sh FILE}")
unit=/etc/systemd/system/dcimsum.service
gateway=/etc/systemd/system/dcimsum-gateway.service
installed=/usr/local/bin/dcimsum
data=/var/lib/dcimsum
# A dcimsum that is here is someone's: at the end this removes the data, the user and the program.
for p in "$unit" "$gateway" "$installed" "$data" "$data-gateway"; do
  [ ! -e "$p" ] || { echo "service.sh: there is a dcimsum here already: $p" >&2; exit 2; }
done

work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
root() { if [ "$(id -u)" = 0 ]; then "$@"; else sudo -n "$@"; fi; }
fail() {
  echo "FAIL: $*" >&2
  [ ! -s "$work/out" ] || { echo "--- the last output" >&2; cat "$work/out" >&2; }
  echo "--- the journal" >&2
  root journalctl -u dcimsum -u dcimsum-gateway --no-pager -n 40 >&2 || true
  exit 1
}
# service runs "dcimsum service" as root with its output kept, and shows it.
service() {
  if root "$@" >"$work/out" 2>&1; then status=0; else status=$?; fi
  cat "$work/out"
  return "$status"
}
says() { grep -qF -- "$1" "$work/out"; }
# up waits for the server on a port, which takes a moment after a start by systemd's own hand.
up() {
  for _ in $(seq 100); do
    curl -fsS "http://127.0.0.1:$1/api/v1/health" >/dev/null 2>&1 && return 0
    sleep 0.2
  done
  return 1
}
info() { curl -fsS "http://127.0.0.1:$1/api/v1/info"; }
pid() { systemctl show "${1:-dcimsum}" -p MainPID | sed 's/^MainPID=//'; }
of() { root stat -c '%a %U' "$1"; }

# 1. Someone who is not root is given the command that works, with the program's whole path: sudo
# does not look in the folder the install script puts it in.
if [ "$(id -u)" != 0 ]; then
  if "$bin" service install --listen :8740 >"$work/out" 2>&1; then fail "the service was installed without root"; fi
  says "sudo $bin service install --listen :8740" || fail "the refusal does not name the command"
  [ ! -e "$unit" ] || fail "the refused install wrote the unit"
  echo "ok   names the command for root"
fi

# 2. One command from the program alone to a server that answers.
service "$bin" service install || fail "the install"
systemctl is-active --quiet dcimsum || fail "the service does not run"
systemctl is-enabled --quiet dcimsum || fail "the service does not start with the machine"
# The install waited for it: no waiting here.
curl -fsS http://127.0.0.1:8740/api/v1/health >/dev/null || fail "the install ended before the server answered"
[ "$(awk '/^Uid:/ { print $3 }' "/proc/$(pid)/status")" = "$(id -u dcimsum)" ] || fail "the server runs as another user than dcimsum"
[ "$(of "$data")" = "700 dcimsum" ] || fail "$data is $(of "$data")"
[ "$(of "$installed")" = "755 root" ] || fail "$installed is $(of "$installed")"
[ "$(of "$unit")" = "644 root" ] || fail "$unit is $(of "$unit")"
[ "$(getent passwd dcimsum | cut -d: -f6)" = "$data" ] || fail "the user's home is $(getent passwd dcimsum)"
systemd-analyze verify "$unit" || fail "systemd has something to say about the unit"
echo "ok   installs, starts and runs as a user of its own"

# 3. It prints the link that sets the server up, and the server itself does in the journal: also
# with the machine's own address, for which the unit lets it ask the kernel.
code=$(root cat "$data/setup-code")
says "http://localhost:8740/setup?code=$code" || fail "the install did not print the setup link"
for _ in $(seq 25); do
  root journalctl -u dcimsum --no-pager -o cat >"$work/journal"
  if grep -qF "http://localhost:8740/setup?code=$code" "$work/journal"; then break; fi
  # What a service prints takes the journal a moment.
  sleep 0.2
done
grep -qF "http://localhost:8740/setup?code=$code" "$work/journal" || fail "the journal has no setup link"
if [ ! -e /.dockerenv ]; then
  for f in "$work/out" "$work/journal"; do
    [ "$(grep -cF "/setup?code=$code" "$f")" -ge 2 ] || fail "no link for another machine in $f"
  done
fi
echo "ok   prints the setup link"

# 4. The first run from a terminal, as a script does it, with the code from the data folder.
printf 'correct horse battery\n' >"$work/password"
service "$installed" setup --password-stdin --name "Server room" --timezone Asia/Seoul <"$work/password" || fail "the setup"
info 8740 | grep -qF '"name":"Server room"' || fail "the setup did not name the installation: $(info 8740)"
info 8740 | grep -qF '"setup_done":true' || fail "the setup is not done: $(info 8740)"
[ -z "$(root find "$data" -name setup-code)" ] || fail "the setup code is still there"
if service "$installed" setup --password-stdin <"$work/password"; then fail "it was set up twice"; fi
says "is set up already" || fail "the second setup does not say that it is done"
echo "ok   sets the server up without a browser"

# 5. Run again with a flag, it moves the server and keeps the data. The program it runs is the one
# it installed before.
service "$installed" service install --listen :8741 || fail "the second install"
says "Restarted the service." || fail "the second install does not say that it restarted the service"
if says "/setup?code="; then fail "a server that is set up got a setup link"; fi
says "http://localhost:8741" || fail "the second install does not say where the server is now"
info 8741 | grep -qF '"name":"Server room"' || fail "the data is gone: $(info 8741)"
if curl -fsS http://127.0.0.1:8740/api/v1/health >/dev/null 2>&1; then fail "a server still answers on the first port"; fi
# Once more without it: the setting stays.
service "$bin" service install || fail "the third install"
info 8741 >/dev/null || fail "the setting did not outlast an install without it"
echo "ok   a second install takes a setting, keeps it and keeps the data"

# 6. A restart keeps the data, and a server that is killed comes back by itself.
root systemctl restart dcimsum
up 8741 || fail "the server did not come back after a restart"
info 8741 | grep -qF '"name":"Server room"' || fail "a restart lost the data: $(info 8741)"
was=$(pid)
root systemctl kill -s KILL dcimsum
for _ in $(seq 100); do
  now=$(pid)
  [ "$now" = "$was" ] || [ "$now" = 0 ] || break
  sleep 0.2
done
[ "$(pid)" != "$was" ] || fail "the server was not killed"
up 8741 || fail "systemd did not start a killed server again"
info 8741 | grep -qF '"name":"Server room"' || fail "a kill lost the data: $(info 8741)"
echo "ok   a restart and a kill keep the data"

# 7. A port of root's, without the rest of root's rights: 0x400 is CAP_NET_BIND_SERVICE alone. What
# the unit takes from the server is taken: no new rights (1), and only some calls (2).
service "$installed" service install --listen :80 || fail "the install on port 80"
info 80 | grep -qF '"name":"Server room"' || fail "port 80: $(info 80)"
rights=$(grep -E '^(CapEff|NoNewPrivs|Seccomp):' "/proc/$(pid)/status" | tr -s '\t\n' ' ')
[ "$rights" = "CapEff: 0000000000000400 NoNewPrivs: 1 Seccomp: 2 " ] || fail "the server's rights are $rights"
echo "ok   serves on port 80 as its own user"

# 8. Data in a folder elsewhere, with characters in its name that mean something to systemd: a new
# server, until the setting is taken back and the first one's data is there again.
odd='/srv/dcimsum 50% "full"'
service "$installed" service install --listen "" --data "$odd" || fail "the install with another data folder"
[ "$(of "$odd")" = "700 dcimsum" ] || fail "$odd is $(of "$odd")"
says "/setup?code=$(root cat "$odd/setup-code")" || fail "the new data folder's setup link was not printed"
service "$installed" service install --data "" || fail "the install back to the first data folder"
info 8740 | grep -qF '"name":"Server room"' || fail "the first data folder: $(info 8740)"
root rm -rf "$odd"
echo "ok   keeps its data in a folder of any name"

# 9. A server that cannot start is told with its own words, and one that can is started again.
root mkdir /srv/dcimsum-not-its-own
root touch /srv/dcimsum-not-its-own/file
if service "$installed" service install --data /srv/dcimsum-not-its-own; then fail "a server that cannot write was said to run"; fi
says "dcimsum cannot write in its data folder /srv/dcimsum-not-its-own" || fail "the journal's reason was not shown"
service "$installed" service install --data "" || fail "the install after a failed one"
root rm -rf /srv/dcimsum-not-its-own
echo "ok   shows why a server does not start"

# 10. The key of the stored secrets out of a file of root's, as docs/install.md has it, beside a
# setting made with "systemctl edit", a drop-in that an install leaves alone.
root install -D -m 0600 "$data/secret.key" /etc/dcimsum/secret-key
root mkdir -p "$unit.d"
printf '[Service]\nEnvironment=DCIMSUM_PUBLIC_URL=https://dcim.example.com\n' >"$work/override.conf"
root install -m 0644 "$work/override.conf" "$unit.d/override.conf"
# With the key elsewhere the file beside the database is not needed.
root mv "$data/secret.key" "$work/secret.key"
service "$installed" service install --secret-key-file /etc/dcimsum/secret-key || fail "the install with the key in a file"
[ "$(root stat -c '%a %U %G' /etc/dcimsum/secret-key)" = "640 root dcimsum" ] || fail "the key's file is $(root stat -c '%a %U %G' /etc/dcimsum/secret-key)"
says "https://dcim.example.com" || fail "the install does not name the address the drop-in gives"
[ -z "$(root find "$data" -name secret.key)" ] || fail "the server made a key beside the one it was given"
root mv "$work/secret.key" "$data/secret.key"
root rm "$unit.d/override.conf"
service "$installed" service install --secret-key-file "" || fail "the install with the key back in its place"
echo "ok   takes the key from a file of root's"

# 11. The data into a PostgreSQL and back into the file, as docs/running.md has it, each time with
# the place it came from out of the way.
if command -v docker >/dev/null 2>&1; then
  root docker run -d --rm --name dcimsum-service-db -p 127.0.0.1:55432:5432 -e POSTGRES_USER=dcimsum -e POSTGRES_PASSWORD=pw postgres:18-alpine >/dev/null
  for _ in $(seq 100); do root docker exec dcimsum-service-db pg_isready -q -h 127.0.0.1 -U dcimsum && break; sleep 0.5; done
  echo 'postgres://dcimsum:pw@127.0.0.1:55432/dcimsum' | root install -D -m 0640 -g dcimsum /dev/stdin /etc/dcimsum/database-url
  own() { root runuser -u dcimsum -- "$installed" "$@" --data "$data"; }
  root systemctl stop dcimsum
  # As it is typed, by the name alone and from a folder that the service's user cannot look into.
  backup=$(own backup) || fail "the backup of the file"
  (cd "$work" && own restore "$(basename "$backup")" --database-url-file /etc/dcimsum/database-url) || fail "the restore into PostgreSQL"
  root mv "$data/dcimsum.db" "$work/dcimsum.db"
  service "$installed" service install --database-url-file /etc/dcimsum/database-url || fail "the install with a database"
  info 8740 | grep -qF '"name":"Server room"' || fail "the data did not come along: $(info 8740)"
  [ -z "$(root find "$data" -name dcimsum.db)" ] || fail "the server made a file beside its database"
  root systemctl stop dcimsum
  backup=$(own backup --database-url-file /etc/dcimsum/database-url) || fail "the backup of PostgreSQL"
  own restore "$backup" --to-file || fail "the restore into the file"
  root docker rm -f dcimsum-service-db >/dev/null
  service "$installed" service install --database-url-file "" || fail "the install with the file again"
  info 8740 | grep -qF '"name":"Server room"' || fail "the data did not come back: $(info 8740)"
  echo "ok   moves to a database on a server and back"
else
  echo "skip the move to a database on a server: there is no docker here"
fi
root rm -rf /etc/dcimsum

# 12. A gateway beside it, as docs/gateways.md has it: a service of its own, which connects to the server.
# The command line keeps its sign-in in the home folder, here one that goes again.
cli() { HOME="$work" XDG_CONFIG_HOME="$work" "$installed" "$@"; }
cli login http://127.0.0.1:8740 --user admin <"$work/password" >/dev/null || fail "the sign-in of the command line"
cli gateways add "Plant 2" >"$work/added" || fail "a gateway was not added"
grep -oE 'dcg_[A-Za-z0-9_-]+' "$work/added" | head -n 1 >"$work/gateway.token"
[ -s "$work/gateway.token" ] || fail "no token in: $(cat "$work/added")"
# linked is whether the server has the gateway connected, which it knows a moment after it was gone.
linked() {
  for _ in $(seq 100); do
    [ "$(cli gateways --json | jq '[.. | objects | select(.name? == "Plant 2" and .linked == true)] | length')" = 0 ] || return 0
    sleep 0.2
  done
  return 1
}
service "$installed" gateway install --server http://127.0.0.1:8740 --insecure --token-file "$work/gateway.token" --allow 10.20.0.0/16 || fail "the install of a gateway"
says "It is connected." || fail "the gateway is not connected"
linked || fail "the server does not know of the gateway"
systemctl is-enabled --quiet dcimsum-gateway || fail "the gateway does not start with the machine"
systemd-analyze verify "$gateway" || fail "systemd has something to say about the gateway's unit"
[ "$(awk '/^Uid:/ { print $3 }' "/proc/$(pid dcimsum-gateway)/status")" = "$(id -u dcimsum-gateway)" ] || fail "the gateway runs as another user than its own"
rights=$(grep -E '^(CapEff|NoNewPrivs|Seccomp):' "/proc/$(pid dcimsum-gateway)/status" | tr -s '\t\n' ' ')
[ "$rights" = "CapEff: 0000000000000000 NoNewPrivs: 1 Seccomp: 2 " ] || fail "the gateway's rights are $rights"
[ "$(of "$data-gateway/token")" = "600 dcimsum-gateway" ] || fail "the token is $(of "$data-gateway/token")"
if root grep -rqF "$(cut -c 5-14 "$work/gateway.token")" /etc/systemd/system "$work/out"; then fail "the token is in a unit or in what was printed"; fi
# Killed it comes back, and after an update of the program the command needs no option.
was=$(pid dcimsum-gateway)
root systemctl kill -s KILL dcimsum-gateway
for _ in $(seq 100); do
  now=$(pid dcimsum-gateway)
  [ "$now" = "$was" ] || [ "$now" = 0 ] || break
  sleep 0.2
done
[ "$(pid dcimsum-gateway)" != "$was" ] || fail "the gateway was not killed"
linked || fail "a killed gateway did not connect again"
service "$installed" gateway install || fail "the install of a gateway that is there"
says "It is connected." || fail "the gateway is not connected after that"
grep -qF "10.20.0.0/16" "$gateway.d/settings.conf" || fail "it does not keep its networks: $(cat "$gateway.d/settings.conf")"
service "$installed" gateway remove || fail "the removal of the gateway"
if systemctl cat dcimsum-gateway >/dev/null 2>&1; then fail "systemd still knows the gateway"; fi
[ -z "$(root find "$data-gateway" -name token)" ] || fail "the token is still there"
if says "$installed"; then fail "the removal of the gateway would take the server's program: $(cat "$work/out")"; fi
info 8740 >/dev/null || fail "the removal of the gateway ended the server"
sed -n 's/^  .*  \(sudo .*\)$/\1/p' "$work/out" >"$work/rest"
sh -e "$work/rest" || fail "a command that the removal of the gateway printed"
[ ! -e "$data-gateway" ] || fail "$data-gateway is still there"
if getent passwd dcimsum-gateway; then fail "the gateway's user is still there"; fi
echo "ok   runs a gateway as a service beside it, and takes it off"

# 13. Removed, the service is gone, and the data, the user and the program are not.
service "$installed" service remove || fail "the removal"
if systemctl is-active --quiet dcimsum; then fail "the service still runs"; fi
if systemctl cat dcimsum >/dev/null 2>&1; then fail "systemd still knows the service"; fi
for p in "$unit" "$unit.d"; do [ ! -e "$p" ] || fail "$p is still there"; done
root test -s "$data/dcimsum.db" || fail "the data is gone"
getent passwd dcimsum >/dev/null || fail "the user is gone"
[ -x "$installed" ] || fail "the program is gone"
cp "$work/out" "$work/removed"
service "$installed" service remove || fail "a second removal"
says "There is no dcimsum service here." || fail "the second removal does not say that there is none"
# And back: the data is taken up again.
service "$installed" service install || fail "the install after a removal"
info 8740 | grep -qF '"name":"Server room"' || fail "the data was not taken up again: $(info 8740)"
echo "ok   removes the service and keeps the data"

# 14. What the removal printed for the rest works as it is pasted, and leaves nothing.
service "$installed" service remove || fail "the last removal"
sed -n 's/^  the [a-z]*  *\(sudo .*\)$/\1/p' "$work/removed" >"$work/rest"
[ "$(wc -l <"$work/rest")" = 3 ] || fail "the removal names no three commands: $(cat "$work/removed")"
sh -e "$work/rest" || fail "a command the removal printed"
for p in "$data" "$installed"; do [ ! -e "$p" ] || fail "$p is still there"; done
if getent passwd dcimsum; then fail "the user is still there"; fi
echo "ok   names what removes the rest"
echo "service: all passed"
