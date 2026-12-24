#!/bin/sh
# Send alerts to a real ntfy and a real Mattermost (internal/alerts/real_test.go says what each is sent and what is
# read back). They run in containers on a network of their own, which go when the tests are done.
#
#   scripts/messengertest.sh
set -eu
cd "$(dirname "$0")/.."
p=dcimsum-messengertest-$$
cleanup() {
  docker rm -f "$p-ntfy" "$p-mattermost" "$p-postgres" >/dev/null 2>&1 || true
  docker network rm "$p" >/dev/null 2>&1 || true
}
trap cleanup EXIT
trap 'exit 1' INT TERM
docker network create "$p" >/dev/null
# Closed to whoever has no token, so that a wrong one is refused.
docker run --rm -d --name "$p-ntfy" --network "$p" --security-opt no-new-privileges -e NTFY_AUTH_FILE=/tmp/user.db -e NTFY_CACHE_FILE=/tmp/cache.db -e NTFY_AUTH_DEFAULT_ACCESS=deny-all \
  -e NTFY_BASE_URL="http://$p-ntfy" "${NTFY_IMAGE:-binwiederhier/ntfy:latest}" serve >/dev/null
docker run --rm -d --name "$p-postgres" --network "$p" --security-opt no-new-privileges --tmpfs /var/lib/postgresql -e POSTGRES_USER=mm -e POSTGRES_PASSWORD=mm -e POSTGRES_DB=mm "${POSTGRES_IMAGE:-postgres:18-alpine}" >/dev/null
db="postgres://mm:mm@$p-postgres:5432/mm?sslmode=disable"
i=0
until docker exec "$p-postgres" pg_isready -h 127.0.0.1 -U mm >/dev/null 2>&1; do
  i=$((i + 1))
  [ "$i" -lt 60 ] || { echo "PostgreSQL did not start" >&2; exit 1; }
  sleep 1
done
docker run --rm -d --name "$p-mattermost" --network "$p" --security-opt no-new-privileges -e MM_SQLSETTINGS_DRIVERNAME=postgres -e MM_SQLSETTINGS_DATASOURCE="$db" -e MM_TEAMSETTINGS_ENABLEOPENSERVER=true \
  -e MM_SERVICESETTINGS_SITEURL="http://$p-mattermost:8065" -e MM_LOGSETTINGS_ENABLEDIAGNOSTICS=false -e MM_SERVICESETTINGS_ENABLESECURITYFIXALERT=false "${MATTERMOST_IMAGE:-mattermost/mattermost-team-edition:latest}" >/dev/null
i=0
until docker exec "$p-ntfy" ntfy user list >/dev/null 2>&1; do
  i=$((i + 1))
  [ "$i" -lt 60 ] || { docker logs "$p-ntfy" 2>&1 | tail -20 >&2; echo "ntfy did not start" >&2; exit 1; }
  sleep 1
done
docker exec -e NTFY_PASSWORD=made-up-password "$p-ntfy" ntfy user add --role=admin ops >/dev/null 2>&1
token=$(docker exec "$p-ntfy" ntfy token add ops 2>&1 | grep -o 'tk_[a-z0-9]*' | head -1)
[ -n "$token" ] || { echo "ntfy gave no token" >&2; exit 1; }
NET=$p scripts/throwaway.sh env DCIMSUM_LAB_NTFY="http://$p-ntfy" DCIMSUM_LAB_NTFY_TOKEN="$token" DCIMSUM_LAB_MATTERMOST="http://$p-mattermost:8065" \
  go test -tags messenger -count=1 -v -run TestReal ./internal/alerts
echo "ntfy $(docker exec "$p-ntfy" ntfy --help 2>&1 | grep -o 'ntfy [0-9][0-9.]*' | head -1 | cut -d' ' -f2), Mattermost $(docker exec "$p-mattermost" /mattermost/bin/mattermost version 2>/dev/null | sed -n 's/^Version: //p')"
