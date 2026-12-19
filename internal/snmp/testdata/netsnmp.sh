#!/bin/sh
# Start Net-SNMP's agent on this container's loopback and read it with the tests. Only for a
# container that is gone after: scripts/throwaway.sh sh internal/snmp/testdata/netsnmp.sh
set -eu
[ "${DCIMSUM_THROWAWAY-}" = 1 ] || { echo "run this with scripts/throwaway.sh" >&2; exit 1; }
apt-get update -qq
apt-get install -y -qq --no-install-recommends snmpd >/dev/null
users="md5 sha sha256 sha512 md5-des sha-aes sha256-aes sha512-aes"
{
  echo "agentaddress udp:127.0.0.1:1161"
  echo "rocommunity lab-community 127.0.0.1"
  echo "sysname net-snmp.example"
  echo "syslocation Row B"
  for u in $users; do
    auth=${u%%-*}
    priv=
    level=auth
    case $u in *-*) priv=${u#*-} level=priv ;; esac
    case $auth in sha256) a=SHA-256 ;; sha512) a=SHA-512 ;; *) a=$(echo "$auth" | tr a-z A-Z) ;; esac
    echo "createUser $u $a auth-password $(echo "$priv" | tr a-z A-Z) ${priv:+priv-password}"
    echo "rouser $u $level"
  done
} > /tmp/snmpd.conf
snmpd -f -Lo -C -c /tmp/snmpd.conf > /tmp/snmpd.log 2>&1 &
sleep 2
DCIMSUM_SNMPD=127.0.0.1:1161 DCIMSUM_SNMPD_USERS="$users" go test -count=1 -v -run TestNetSNMP ./internal/snmp || { cat /tmp/snmpd.log; exit 1; }
