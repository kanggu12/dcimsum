#!/bin/sh
# Open, comment on, move and read tickets in a real Jira Data Center (internal/alerts/realjira_test.go says what). It
# and its database run in containers on a network of their own, which go when the test is done. It needs 4 GB of memory
# and four minutes.
#
#   JIRA_LICENSE=... scripts/jiratest.sh
#
# The license is one of those that Atlassian gives out for tests ("Timebomb licenses for testing server apps", the one of
# 3 hours for a Jira Software Data Center), in one line.
set -eu
cd "$(dirname "$0")/.."
: "${JIRA_LICENSE:?a license for a test of a Jira Software Data Center}"
p=dcimsum-jiratest-$$
cleanup() {
  docker rm -f "$p-jira" "$p-postgres" >/dev/null 2>&1 || true
  docker network rm "$p" >/dev/null 2>&1 || true
}
trap cleanup EXIT
trap 'exit 1' INT TERM
docker network create "$p" >/dev/null
docker run --rm -d --name "$p-postgres" --network "$p" --security-opt no-new-privileges --tmpfs /var/lib/postgresql/data -e POSTGRES_USER=jira -e POSTGRES_PASSWORD=jira -e POSTGRES_DB=jira \
  -e POSTGRES_INITDB_ARGS="--encoding=UNICODE --lc-collate=C --lc-ctype=C" postgres:16-alpine >/dev/null
i=0
until docker exec "$p-postgres" pg_isready -h 127.0.0.1 -U jira >/dev/null 2>&1; do
  i=$((i + 1))
  [ "$i" -lt 60 ] || { echo "PostgreSQL did not start" >&2; exit 1; }
  sleep 1
done
docker run --rm -d --name "$p-jira" --network "$p" --security-opt no-new-privileges --memory 4g -e JVM_MAXIMUM_MEMORY=2g -e ATL_JDBC_URL="jdbc:postgresql://$p-postgres:5432/jira" -e ATL_JDBC_USER=jira \
  -e ATL_JDBC_PASSWORD=jira -e ATL_DB_DRIVER=org.postgresql.Driver -e ATL_DB_TYPE=postgres72 "${JIRA_IMAGE:-atlassian/jira-software:10.3}" >/dev/null
NET=$p scripts/throwaway.sh env DCIMSUM_LAB_JIRA="http://$p-jira:8080" DCIMSUM_LAB_JIRA_LICENSE="$JIRA_LICENSE" \
  go test -tags jira -count=1 -v -run TestRealJira ./internal/alerts
