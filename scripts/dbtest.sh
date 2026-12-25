#!/bin/sh
# Run Go tests with the data in a database on a server: every store that a test makes is a database
# of its own there. The server and the tests run in throwaway containers on a network of their own,
# and go when the tests are done.
#
#   scripts/dbtest.sh postgres:18-alpine                             every Go test
#   scripts/dbtest.sh mysql:8.4 go test ./internal/store             some of them
#   scripts/dbtest.sh mariadb:10.11
#
# FLAGS are more options of the server, as FLAGS=--sql-generate-invisible-primary-key=ON. PART=api runs the tests
# of internal/api, which take longest, and PART=others those of every other package: both together are all.
#
# The oldest and the newest release of each that CI runs are in .github/workflows/ci.yml.
set -eu
cd "$(dirname "$0")/.."
image=${1:?usage: scripts/dbtest.sh IMAGE [COMMAND...]}
shift
# Making a database with every table takes a server a moment, and the tests make many hundred.
if [ $# = 0 ]; then
  case ${PART-} in
    "") set -- go test -count=1 -timeout 75m ./... ;;
    api) set -- go test -count=1 -timeout 75m ./internal/api ;;
    others)
      # The list is made where the tests run, as Go is there, and one that cannot be made ends it.
      # shellcheck disable=SC2016 # for the shell in the container to expand
      set -- sh -ec 'all=$(go list ./...); go test -count=1 -timeout 75m $(echo "$all" | grep -vx "$0")' github.com/kanggu12/dcimsum/internal/api
      ;;
    *) echo "scripts/dbtest.sh: PART is api or others, not $PART" >&2; exit 2 ;;
  esac
fi
name=dcimsum-dbtest-$$
# The data is in memory and need not outlive a power cut.
case $image in
  *postgres*)
    folder=/var/lib/postgresql
    # Until 18 the image had its volume one folder further down.
    case $image in *:1[0-7]*) folder=$folder/data ;; esac
    url=postgres://postgres:test@$name:5432/postgres
    set -- "$folder" POSTGRES_PASSWORD "$@"
    flags="-c fsync=off -c max_connections=800"
    ready="pg_isready -h 127.0.0.1 -U postgres"
    ;;
  *mariadb*)
    url=mariadb://root:test@$name:3306/
    set -- /var/lib/mysql MARIADB_ROOT_PASSWORD "$@"
    flags="--innodb-flush-log-at-trx-commit=0 --max-connections=800"
    ready="mariadb-admin -h 127.0.0.1 --protocol=tcp -uroot -ptest ping"
    ;;
  *mysql*)
    url=mysql://root:test@$name:3306/
    set -- /var/lib/mysql MYSQL_ROOT_PASSWORD "$@"
    flags="--skip-log-bin --innodb-flush-log-at-trx-commit=0 --max-connections=800"
    ready="mysqladmin -h 127.0.0.1 --protocol=tcp -uroot -ptest ping"
    ;;
  *) echo "scripts/dbtest.sh knows the images postgres, mysql and mariadb, not $image" >&2; exit 2 ;;
esac
folder=$1 secret=$2
shift 2
docker network create "$name" >/dev/null
trap 'docker rm -f "$name" >/dev/null 2>&1; docker network rm "$name" >/dev/null 2>&1' EXIT
trap 'exit 1' INT TERM
# shellcheck disable=SC2086 # the flags are several words
docker run --rm -d --name "$name" --network "$name" --security-opt no-new-privileges --tmpfs "$folder" -e "$secret=test" "$image" $flags ${FLAGS:-} >/dev/null
n=0
# shellcheck disable=SC2086
until docker exec "$name" $ready >/dev/null 2>&1 && sleep 1 && docker exec "$name" $ready >/dev/null 2>&1; do
  n=$((n + 1))
  [ "$n" -lt 120 ] || { docker logs --tail 30 "$name" >&2; echo "$image did not start" >&2; exit 1; }
  sleep 1
done
NET=$name DCIMSUM_TEST_DATABASE_URL=$url scripts/throwaway.sh "$@"
