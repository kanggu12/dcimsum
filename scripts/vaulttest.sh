#!/bin/sh
# Read secrets from a real HashiCorp Vault and a real OpenBao (internal/secretstore/real_test.go says what
# each is asked). Both run in containers on a network of their own, which go when the tests are done.
#
#   scripts/vaulttest.sh
set -eu
cd "$(dirname "$0")/.."
p=dcimsum-vaulttest-$$
cleanup() {
  docker rm -f "$p-vault" "$p-bao" >/dev/null 2>&1 || true
  docker network rm "$p" >/dev/null 2>&1 || true
}
trap cleanup EXIT
trap 'exit 1' INT TERM
docker network create "$p" >/dev/null
docker run --rm -d --name "$p-vault" --network "$p" --cap-drop ALL --user 100:1000 -e SKIP_SETCAP=1 -e SKIP_CHOWN=1 "${VAULT_IMAGE:-hashicorp/vault:1.21}" \
  server -dev -dev-root-token-id=root -dev-listen-address=0.0.0.0:8200 >/dev/null
docker run --rm -d --name "$p-bao" --network "$p" --cap-drop ALL --user 100:1000 -e SKIP_SETCAP=1 -e SKIP_CHOWN=1 "${BAO_IMAGE:-openbao/openbao:2.4}" \
  server -dev -dev-root-token-id=root -dev-listen-address=0.0.0.0:8200 >/dev/null
for n in vault bao; do
  i=0
  until docker logs "$p-$n" 2>&1 | grep -q 'Root Token: root'; do
    i=$((i + 1))
    [ "$i" -lt 60 ] || { docker logs "$p-$n" 2>&1 | tail -20 >&2; echo "$n did not start" >&2; exit 1; }
    sleep 0.5
  done
done
NET=$p scripts/throwaway.sh env DCIMSUM_LAB_VAULT="http://$p-vault:8200 http://$p-bao:8200" \
  go test -tags vault -count=1 -v -run TestReal ./internal/secretstore
