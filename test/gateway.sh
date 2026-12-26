#!/bin/sh
# Start a gateway from an image with the commands of docs/gateways.md: the one that starts it, with its
# token, and the one for a newer image, which has neither the token nor the networks in it, as both are in
# the volume. A server of the same image is beside it. All of it is in containers under names of their own,
# which are gone after.
#
#   test/gateway.sh dcimsum:ci
set -eu
cd "$(dirname "$0")/.."
image=${1:?usage: test/gateway.sh IMAGE:TAG}
p=dcimsum-gatewaytest-$$
work=$(mktemp -d)
cleanup() {
  docker rm -f "$p-server" "$p-gateway" >/dev/null 2>&1 || true
  docker volume rm "$p-gateway" >/dev/null 2>&1 || true
  docker network rm "$p" >/dev/null 2>&1 || true
  rm -rf "$work"
}
trap cleanup EXIT
trap 'exit 1' INT TERM
fail() {
  echo "FAIL: $*" >&2
  docker logs --tail 20 "$p-server" >&2 || true
  docker logs --tail 20 "$p-gateway" >&2 || true
  exit 1
}

docker network create "$p" >/dev/null
docker run -d --name "$p-server" --network "$p" "$image" >/dev/null
# The command line in the container keeps its sign-in there.
cli() { docker exec -i "$p-server" /usr/local/bin/dcimsum "$@"; }
n=0
until echo 'correct horse battery' | cli setup --password-stdin --name Gateways >/dev/null 2>"$work/setup"; do
  n=$((n + 1))
  [ "$n" -lt 60 ] || fail "the server is not set up: $(cat "$work/setup")"
  sleep 1
done
echo 'correct horse battery' | cli login http://localhost:8740 --user admin >/dev/null || fail "the sign-in"
cli gateways add "Plant 2" >"$work/added" || fail "a gateway was not added"
token=$(grep -oE 'dcg_[A-Za-z0-9_-]+' "$work/added" | head -n 1)
[ -n "$token" ] || fail "no token in: $(cat "$work/added")"

# from_guide is one of the two commands: the server is this one here, without TLS, and the names are the test's.
from_guide() {
  awk -v want="$1" '/^```sh/ { b = ""; on = 1; next } /^```/ { if (on && b ~ /docker run -d --name dcimsum-gateway/ && ++n == want) printf "%s", b; on = 0 } on { b = b $0 "\n" }' docs/gateways.md |
    sed -e "s/dcimsum-gateway/$p-gateway/g" -e "s/docker run -d /docker run -d --network $p /" -e "s/=TOKEN/=$token/" \
      -e "s|ghcr\.io/kanggu12/dcimsum:[0-9.]*|$image|" -e "s|--server https://dcimsum\.example\.com|--server http://$p-server:8740 --insecure|"
}
# linked waits until the server has the gateway connected, with the networks given.
linked() {
  n=0
  until cli gateways --json | jq -e --arg only "$1" '[.. | objects | select(.name? == "Plant 2" and .linked == true and (.networks | join(",")) == $only)] | length == 1' >/dev/null; do
    n=$((n + 1))
    [ "$n" -lt 60 ] || fail "$2: $(cli gateways --json)"
    sleep 1
  done
}

# gone waits until the server knows that it is not, so that the connection before is not taken for the next.
gone() {
  docker stop "$p-gateway" >/dev/null
  n=0
  while cli gateways --json | jq -e '[.. | objects | select(.name? == "Plant 2" and .linked == true)] | length > 0' >/dev/null; do
    n=$((n + 1))
    [ "$n" -lt 60 ] || fail "still connected: $(cli gateways --json)"
    sleep 1
  done
}

private='10.0.0.0/8,172.16.0.0/12,192.168.0.0/16,fc00::/7'
from_guide 1 >"$work/start"
grep -q "$token" "$work/start" || fail "the guide does not start a gateway: $(cat "$work/start")"
sh -e "$work/start" >/dev/null || fail "the command that starts it"
linked "$private" "not connected"
echo "ok   the command of the guide starts one"

# health waits until Docker says of a container what it should.
health() {
  n=0
  until [ "$(docker inspect -f '{{.State.Health.Status}}' "$1")" = "$2" ]; do
    n=$((n + 1))
    [ "$n" -lt 60 ] || fail "$1 is not $2: $(docker inspect -f '{{json .State.Health}}' "$1")"
    sleep 1
  done
}
health "$p-server" healthy
health "$p-gateway" healthy
# The one asks for the address of its server, and the other says to which it is connected.
docker exec "$p-server" /usr/local/bin/dcimsum status | grep -qx 'The server answers at http://127.0.0.1:8740.' || fail "the status of the server"
docker exec "$p-gateway" /usr/local/bin/dcimsum status | grep -qx "The gateway is connected to http://$p-server:8740." || fail "the status of the gateway"
# With the server away the gateway runs on and says that it is not connected.
docker stop "$p-server" >/dev/null
n=0
while docker exec "$p-gateway" /usr/local/bin/dcimsum status >"$work/status" 2>&1; do
  n=$((n + 1))
  [ "$n" -lt 60 ] || fail "it says that it is connected to a server that is gone"
  sleep 1
done
grep -q 'the gateway is not connected to a server' "$work/status" || fail "the status without a server: $(cat "$work/status")"
docker start "$p-server" >/dev/null
health "$p-server" healthy
linked "$private" "not connected again"
echo "ok   Docker is told how the two are"

# Held to a network, and then from a newer image, by a command that does not say so again.
gone
docker rm "$p-gateway" >/dev/null
sh -ec "$(cat "$work/start") --allow 10.40.0.0/16" >/dev/null || fail "the command with a network"
linked 10.40.0.0/16 "not held to its network"
from_guide 2 >"$work/update"
grep -q "docker rm -f $p-gateway" "$work/update" || fail "the guide does not start one anew: $(cat "$work/update")"
if grep -q "$token" "$work/update"; then fail "the token is in the command for a newer image"; fi
gone
sh -e "$work/update" >/dev/null || fail "the command for a newer image"
linked 10.40.0.0/16 "not connected with what its volume has"
echo "ok   the command for a newer image goes on with the token and the networks of the volume"

# Told to stop, it ends by itself.
gone
[ "$(docker inspect -f '{{.State.ExitCode}}' "$p-gateway")" = 0 ] || fail "it did not end well"
echo "gateway: all passed"
