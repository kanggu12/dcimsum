#!/bin/sh
# Run the sign-in tests against real identity providers: Keycloak with OpenID Connect and with SAML,
# SimpleSAMLphp, OpenLDAP, and an Active Directory made by Samba (internal/api/realsso_test.go and
# realsaml_test.go say what each is asked).
#
#   scripts/ssotest.sh [tests]     tests: a pattern of go test, as TestRealKeycloak
#
# It starts them in containers on a Docker network of their own, runs the tests through
# scripts/throwaway.sh, and removes all it started, also when a step fails. The containers get no
# folder of this machine and no extra rights.
set -eu
cd "$(dirname "$0")/.."
p=dcimsum-ssotest-$$
ad_image=dcimsum-ssotest-ad:local
saml_image=dcimsum-ssotest-simplesaml:local

cleanup() {
  docker rm -f "$p-keycloak" "$p-ldap" "$p-ad" "$p-saml" >/dev/null 2>&1 || true
  docker network rm "$p" >/dev/null 2>&1 || true
}
trap cleanup EXIT
trap 'exit 1' INT TERM

docker build -q -t "$ad_image" internal/sso/testdata/ad >/dev/null
docker build -q -t "$saml_image" internal/sso/testdata/simplesaml >/dev/null
docker network create "$p" >/dev/null
docker run --rm -d --name "$p-keycloak" --network "$p" \
  -e KC_BOOTSTRAP_ADMIN_USERNAME=root -e KC_BOOTSTRAP_ADMIN_PASSWORD=root-pw \
  quay.io/keycloak/keycloak:26.8 start-dev >/dev/null
docker run --rm -d --name "$p-ldap" --network "$p" \
  -e LDAP_DOMAIN=example.com -e LDAP_ADMIN_PASSWORD=admin-pw -e LDAP_TLS=false osixia/openldap:1.5.0 >/dev/null
docker run --rm -d --name "$p-ad" --network "$p" --network-alias dc1.ad.example.com --hostname dc1 "$ad_image" >/dev/null
docker run --rm -d --name "$p-saml" --network "$p" "$saml_image" >/dev/null

# up waits until a container has written what says that it is ready.
up() {
  i=0
  until docker logs "$1" 2>&1 | grep -q "$2"; do
    i=$((i + 1))
    if [ "$i" -gt 180 ]; then
      docker logs "$1" 2>&1 | tail -30 >&2
      echo "$1 did not start" >&2
      exit 1
    fi
    sleep 0.5
  done
}
up "$p-keycloak" 'Listening on:'
up "$p-ldap" 'slapd starting'
up "$p-ad" 'TLS self-signed keys generated OK'
up "$p-saml" 'resuming normal operations'

NET=$p scripts/throwaway.sh env \
  GODEBUG=x509negativeserial=1 DCIMSUM_LAB_KEYCLOAK="$p-keycloak:8080" DCIMSUM_LAB_LDAP="$p-ldap:389" DCIMSUM_LAB_AD=dc1.ad.example.com \
  DCIMSUM_LAB_SIMPLESAML="$p-saml" \
  go test -tags sso -count=1 -v -run "${1:-TestReal}" ./internal/api/
