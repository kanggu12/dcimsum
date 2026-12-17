#!/bin/sh
# Run the SSH tests against real OpenSSH servers: a jump host, and a device only the jump host
# can reach (internal/collect/sshx/lab_test.go says what each holds).
#
#   scripts/sshtest.sh
#
# It builds the image in internal/collect/sshx/testdata/sshd, starts the two containers on
# Docker networks of their own, runs the tests through scripts/throwaway.sh, starts the device
# again with a new host key, runs them a second time, and removes all it started, also when a
# step fails. The containers get no folder of this machine and no extra rights.
set -eu
cd "$(dirname "$0")/.."
p=dcimsum-sshtest-$$
outer=$p-outer
inner=$p-inner
jump=$p-jump
target=$p-target
image=dcimsum-sshtest:local
# A password with a space, a quote and a dollar sign: it must reach sudo as it is.
pass="pa ss'wd \$1"
tmp=$(mktemp -d)

cleanup() {
  docker rm -f "$jump" "$target" >/dev/null 2>&1 || true
  docker network rm "$outer" "$inner" >/dev/null 2>&1 || true
  rm -rf "$tmp"
}
trap cleanup EXIT
trap 'exit 1' INT TERM

# up waits for a container's sshd to listen.
up() {
  i=0
  until docker logs "$1" 2>&1 | grep -q 'Server listening'; do
    i=$((i + 1))
    if [ "$i" -gt 60 ]; then
      docker logs "$1" >&2
      echo "sshd in $1 did not start" >&2
      exit 1
    fi
    sleep 0.5
  done
}

start_target() {
  docker run --rm -d --name "$target" --hostname lab-target --network "$inner" \
    -e ROLE=target -e PASS="$pass" "$image" >/dev/null
  up "$target"
}

# phase runs the tests once; its output is kept in $tmp/phase<n>.
phase() {
  NET=$outer scripts/throwaway.sh env \
    DCIMSUM_LAB_PHASE="$1" DCIMSUM_LAB_JUMP="$jump:22" DCIMSUM_LAB_TARGET="$target" \
    DCIMSUM_LAB_PASS="$pass" DCIMSUM_LAB_KEY="$key" DCIMSUM_LAB_TRUST="${trust-}" \
    go test -tags ssh -count=1 -v -run 'TestLab' ./internal/collect/sshx/ >"$tmp/phase$1" 2>&1 || {
    cat "$tmp/phase$1"
    echo "phase $1 failed" >&2
    exit 1
  }
  grep -E '^ *(=== RUN|--- )|lab_test|^(ok|PASS|FAIL)' "$tmp/phase$1" || true
}

docker build -q -t "$image" internal/collect/sshx/testdata/sshd >/dev/null
docker network create "$outer" >/dev/null
docker network create --internal "$inner" >/dev/null
docker run --rm -d --name "$jump" --hostname lab-jump --network "$outer" -e ROLE=jump -e PASS="$pass" "$image" >/dev/null
docker network connect "$inner" "$jump"
up "$jump"
start_target
key=$(docker exec "$target" cat /home/probe-key/.ssh/id_ed25519)

phase 1
trust=$(sed -n 's/^DCIMSUM_TRUST=//p' "$tmp/phase1")
[ -n "$trust" ] || { echo "phase 1 printed no trusted keys" >&2; exit 1; }

# The same device, started again: a new host key.
docker rm -f "$target" >/dev/null
start_target
phase 2
echo "sshtest: both phases passed"
