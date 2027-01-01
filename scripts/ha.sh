#!/bin/bash
# Three servers of dcimsum on a database of three servers, some of which end while people work: how
# long anything is in the way, and that nothing which was confirmed is lost (test/ha). Everything runs
# in containers that go when it ends, on a network of their own without a way out.
#
#   scripts/ha.sh postgres    PostgreSQL with two synchronous standbys; the script promotes one, as an operator does
#   scripts/ha.sh mysql       MySQL with Group Replication
#   scripts/ha.sh mariadb     MariaDB with Galera, where each server takes writes
#   scripts/ha.sh percona     Percona XtraDB Cluster, which is Galera too
#
# IMAGE is another release of the database. LONG=1 leaves more time between the steps, and CPUS=0-3 keeps
# all of it on those processors, as on a small machine.
set -euo pipefail
# Read to its end before any of it runs: it takes some minutes, in which the file may be changed.
{
cd "$(dirname "$0")/.."
kind=${1:?usage: scripts/ha.sh postgres|mysql|mariadb|percona}
case $kind in
  postgres) image=${IMAGE:-postgres:18-alpine} scheme=postgres ;;
  mysql) image=${IMAGE:-mysql:8.4} scheme=mysql ;;
  mariadb) image=${IMAGE:-mariadb:11.8} scheme=mariadb ;;
  percona) image=${IMAGE:-percona/percona-xtradb-cluster:8.4} scheme=mysql ;;
  *) echo "ha.sh: no $kind" >&2; exit 2 ;;
esac
id=dcimsum-ha-$$
few=(${CPUS:+--cpuset-cpus "$CPUS"})
net=$id
work=$(mktemp -d)
said() { printf '%s %s\n' "$(date +%T)" "$*" >&2; }
# shellcheck disable=SC2317,SC2329 # the trap below calls it
finish() {
  code=$?
  if [ "$code" != 0 ]; then
    for n in s1 s2 s3; do echo "--- the end of $n's log" >&2; docker logs --tail 25 "$id-$n" >&2 2>&1 || true; done
    for n in db1 db2 db3; do echo "--- the end of $n's log" >&2; docker logs --tail 80 "$id-$n" >&2 2>&1 || true; done
    # What went wrong can stand long before the end.
    for n in db1 db2 db3; do echo "--- the first errors of $n" >&2; docker logs "$id-$n" 2>&1 | grep '\[ERROR\]' | head -8 >&2 || true; done
  fi
  docker rm -fv "$id"-{s1,s2,s3,db1,db2,db3,client} >/dev/null 2>&1 || true
  docker network rm "$net" "$net-peers" >/dev/null 2>&1 || true
  rm -rf "${work:?}"
}
trap finish EXIT

said "building"
version=$(sed -n 's/^toolchain go//p' go.mod)
git ls-files -co --exclude-standard | while IFS= read -r f; do [ -e "$f" ] && printf '%s\n' "$f"; done |
  tar -c -T - | docker run --rm -i "${few[@]}" --security-opt no-new-privileges --memory 6g \
  -v dcimsum-go-mod:/go/pkg/mod -v dcimsum-go-cache:/root/.cache "golang:$version-bookworm" sh -c '
    set -e
    mkdir /src /out && cd /src && tar -x
    CGO_ENABLED=0 go build -o /out/dcimsum ./cmd/dcimsum
    CGO_ENABLED=0 go build -o /out/ha ./test/ha
    tar -c -C /out .' | tar -x -C "$work"
docker network create --internal "$net" >/dev/null
# The database's servers talk to each other on one more, as db1p to db3p: one of them can then lose the
# others and still answer dcimsum.
docker network create --internal "$net-peers" >/dev/null

# db N starts the database's server N; make has them keep one database.
sql() { # sql N STATEMENT
  case $kind in
    postgres) docker exec "$id-db$1" psql -qAt -U postgres -c "$2" ;;
    mysql) docker exec "$id-db$1" mysql -uroot -ptest -Nse "$2" 2>/dev/null ;;
    # Over the network, which the temporary server of the image's first start does not answer on.
    percona) docker exec "$id-db$1" mysql -h127.0.0.1 -uroot -ptest -Nse "$2" 2>/dev/null ;;
    mariadb) docker exec "$id-db$1" mariadb -uroot -ptest -Nse "$2" ;;
  esac
}
ready() { # ready N [STATEMENT ANSWER]
  # One that comes back first takes in all that was stored while it was away.
  for _ in $(seq 900); do
    if [ "$(sql "$1" "${2:-SELECT 1}" 2>/dev/null)" = "${3:-1}" ]; then return; fi
    sleep 0.5
  done
  echo "ha.sh: the database's server $1 does not come up" >&2
  return 1
}
# takes_part N waits until the node N of a Galera takes part in it.
takes_part() {
  local left="Could not insert streaming applier"
  for _ in $(seq 900); do
    if [ "$(sql "$1" "SHOW STATUS LIKE 'wsrep_ready'" 2>/dev/null)" = "wsrep_ready	ON" ]; then return; fi
    # Percona's leaves again, about once in twenty times, where a change that was under way is in the copy it was given and
    # comes once more after it (docs/running.md). It joins when it is started again, which is done here once.
    if [ "$kind" = percona ] && [ -n "$left" ] && [[ $(docker logs "$id-db$1" 2>&1) == *"$left"* ]]; then
      left=""
      said "db$1 left as it came back, and is started again"
      docker restart -t 20 "$id-db$1" >/dev/null
    fi
    sleep 0.5
  done
  echo "ha.sh: the database's server $1 does not take part" >&2
  return 1
}
box=(docker run -d "${few[@]}" --security-opt no-new-privileges --memory 2g --tmpfs /tmp)
group=8a94f357-aab4-11df-86ab-c80aa9429562

db() {
  local n=$1 how=${2:-}
  local run=("${box[@]}" --name "$id-db$n" --hostname "db$n" --network "name=$net,alias=db$n" --network "name=$net-peers,alias=db${n}p")
  case $kind in
    postgres)
      if [ "$how" = first ]; then
        # shellcheck disable=SC2016 # the container's shell reads it
        printf '%s\n' '#!/bin/sh' 'echo "host replication all all trust" >>"$PGDATA/pg_hba.conf"' >"$work/hba.sh"
        docker create "${few[@]}" --name "$id-db$n" --security-opt no-new-privileges --network "$net" --hostname "db$n" --network-alias "db$n" --memory 2g \
          -e POSTGRES_HOST_AUTH_METHOD=trust "$image" postgres -c max_connections=200 -c wal_keep_size=512MB -c cluster_name="db$n" >/dev/null
        docker cp "$work/hba.sh" "$id-db$n:/docker-entrypoint-initdb.d/hba.sh" >/dev/null
        docker start "$id-db$n" >/dev/null
      else
        # A copy of the one that takes writes now, which it then follows.
        "${run[@]}" --user postgres --entrypoint sh "$image" -c "
          export PGDATA=/tmp/data; mkdir -m 700 \$PGDATA
          until pg_basebackup -h $how -U postgres -D \$PGDATA -R -X stream -c fast; do rm -rf \$PGDATA/*; sleep 1; done
          exec postgres -c max_connections=200 -c wal_keep_size=512MB -c cluster_name=db$n -c listen_addresses='*'" >/dev/null
      fi ;;
    mysql)
      "${run[@]}" -e MYSQL_ROOT_PASSWORD=test "$image" --server-id="$n" --gtid-mode=ON --enforce-gtid-consistency=ON --max-connections=300 \
        --plugin-load-add=group_replication.so --plugin-load-add=mysql_clone.so --loose-group-replication-clone-threshold=1000 --loose-group-replication-group-name="$group" --loose-group-replication-start-on-boot=OFF \
        --loose-group-replication-local-address="db${n}p:33061" --loose-group-replication-group-seeds=db1p:33061,db2p:33061,db3p:33061 \
        --loose-group-replication-recovery-get-public-key=ON --loose-group-replication-ip-allowlist=0.0.0.0/0 --loose-group-replication-unreachable-majority-timeout=5 --report-host="db$n" >/dev/null ;;
    mariadb)
      local more=()
      [ "$how" = first ] && more=(--wsrep-new-cluster)
      # A new node is given its copy by mariabackup. With rsync the node that gives it first locks every table, which it does
      # not get while changes keep coming: it gives up, and the new one ends itself.
      # The disk is not waited for at each change, or the new one takes in the changes it missed no faster than others come.
      # What a server confirmed is in the other two as well, and a container that is killed loses nothing it has written.
      "${run[@]}" -e MARIADB_ROOT_PASSWORD=test "$image" --wsrep-on=ON --wsrep-provider=/usr/lib/galera/libgalera_smm.so \
        --wsrep-cluster-address=gcomm://db1p,db2p,db3p --wsrep-node-address="db${n}p" --wsrep-node-name="db$n" --wsrep-sst-method=mariabackup \
        --binlog-format=ROW --innodb-autoinc-lock-mode=2 --innodb-flush-log-at-trx-commit=2 --max-connections=300 "${more[@]}" >/dev/null ;;
    percona)
      local join=()
      [ "$how" = first ] || join=(-e "CLUSTER_JOIN=db1p,db2p,db3p")
      # In the file, as the program that copies the data to a new node reads only that.
      "${run[@]}" -e MYSQL_ROOT_PASSWORD=test -e CLUSTER_NAME=dcimsum "${join[@]}" --entrypoint sh "$image" -c "
        printf '[mysqld]\npxc-encrypt-cluster-traffic=OFF\nmax-connections=300\n[sst]\nencrypt=0\n' >>/etc/mysql/node.cnf
        exec /entrypoint.sh mysqld --wsrep-node-address=db${n}p" >/dev/null ;;
  esac
}
# joined N waits until MySQL's server N, which was told to, takes part in the group. One that lacks much is given a copy of
# all the data by another (the clone plugin), or it did again every change there ever was while more came. It ends itself
# after that, as nothing in the container starts it again.
joined() {
  for _ in $(seq 240); do
    if [ "$(docker inspect -f '{{.State.Running}}' "$id-db$1")" = false ]; then
      docker start "$id-db$1" >/dev/null
      ready "$1" "SELECT @@port" 3306
      sql "$1" "START GROUP_REPLICATION"
      break
    fi
    [ "$(sql "$1" "$state")" = ONLINE ] && break
    sleep 1
  done
  ready "$1" "$state" ONLINE
}
state="SELECT member_state FROM performance_schema.replication_group_members WHERE member_id=@@server_uuid"
join_group() { # MySQL: server N becomes one of the group
  sql "$1" "SET SQL_LOG_BIN=0; CREATE USER IF NOT EXISTS repl@'%' IDENTIFIED BY 'repl'; GRANT REPLICATION SLAVE, CONNECTION_ADMIN, BACKUP_ADMIN, GROUP_REPLICATION_STREAM ON *.* TO repl@'%'; SET SQL_LOG_BIN=1; CHANGE REPLICATION SOURCE TO SOURCE_USER='repl', SOURCE_PASSWORD='repl' FOR CHANNEL 'group_replication_recovery'; RESET BINARY LOGS AND GTIDS"
  if [ "${2:-}" = first ]; then
    sql "$1" "SET GLOBAL group_replication_bootstrap_group=ON; START GROUP_REPLICATION; SET GLOBAL group_replication_bootstrap_group=OFF"
  else
    sql "$1" "START GROUP_REPLICATION" || true
    joined "$1"
    return
  fi
  ready "$1" "$state" ONLINE
}

said "a $kind of three servers ($image)"
case $kind in
  postgres)
    db 1 first; ready 1
    # The temporary server of the image's first start answers too, and ends once more.
    sleep 3; ready 1
    db 2 db1; db 3 db1; ready 2; ready 3
    sql 1 "ALTER SYSTEM SET synchronous_standby_names = 'ANY 1 (db1, db2, db3)'"; sql 1 "SELECT pg_reload_conf()" >/dev/null
    ready 1 "SELECT count(*) FROM pg_stat_replication WHERE sync_state = 'quorum'" 2 ;;
  mysql)
    for n in 1 2 3; do db $n; done
    for n in 1 2 3; do ready $n "SELECT @@port" 3306; done
    sleep 2
    join_group 1 first; join_group 2; join_group 3 ;;
  mariadb | percona)
    db 1 first; takes_part 1
    db 2; takes_part 2
    db 3; takes_part 3 ;;
esac
# As docs/running.md makes them: dcimsum has no other rights than those on its own database.
if [ "$kind" = postgres ]; then
  sql 1 "CREATE ROLE dcimsum LOGIN PASSWORD 'test'"
  sql 1 "CREATE DATABASE dcim OWNER dcimsum ENCODING 'UTF8' TEMPLATE template0"
else
  sql 1 "CREATE DATABASE dcim; CREATE USER dcimsum IDENTIFIED BY 'test'; GRANT ALL ON dcim.* TO dcimsum"
  [ "$kind" != mysql ] || sql 1 "GRANT SELECT ON performance_schema.replication_group_members TO dcimsum"
fi

says() { # says NAME WORDS waits until a container has written them
  # The tables alone take a minute and a half where the disk has much else to do.
  for _ in $(seq 480); do
    if [[ $(docker logs "$id-$1" 2>&1) == *"$2"* ]]; then return; fi
    sleep 0.5
  done
  docker logs "$id-$1" >&2
  return 1
}
serve() { # serve N starts dcimsum's server N
  docker create "${few[@]}" --name "$id-s$1" --hostname "s$1" --network "$net" --network-alias "s$1" --security-opt no-new-privileges --memory 1g \
    -e DCIMSUM_DATABASE_URL="$scheme://dcimsum:test@db1,db2,db3/dcim" -e DCIMSUM_SECRET_KEY=AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA= \
    debian:bookworm-slim /dcimsum serve --data /data >/dev/null
  docker cp "$work/dcimsum" "$id-s$1:/dcimsum" >/dev/null
  docker start "$id-s$1" >/dev/null
}
said "three servers of dcimsum"
for n in 1 2 3; do serve $n; done
for _ in $(seq 480); do
  code=$(docker logs "$id-s1" 2>&1 | sed -n 's|.*/setup?code=||p' | head -1)
  [ -n "$code" ] && break
  sleep 0.5
done
docker create "${few[@]}" --name "$id-client" --network "$net" --security-opt no-new-privileges debian:bookworm-slim /ha run -servers http://s1:8740,http://s2:8740,http://s3:8740 -code "$code" >/dev/null
docker cp "$work/ha" "$id-client:/ha" >/dev/null
for n in 2 3; do
  says "s$n" "dcimsum started"
done
docker start "$id-client" >/dev/null
says client ready

ha() { docker exec "$id-client" /ha "$@"; }
rest() { sleep $(($1 * (${LONG:-0} + 1))); }
leader() { ha leader; }
# Who takes writes in the database, of those that run.
primary() {
  for n in 1 2 3; do
    case $kind in
      postgres) [ "$(sql $n "SELECT pg_is_in_recovery()" 2>/dev/null)" = f ] && { echo $n; return; } ;;
      mysql) [ "$(sql $n "SELECT @@global.super_read_only" 2>/dev/null)" = 0 ] && { echo $n; return; } ;;
      mariadb | percona) [ "$(sql $n "SELECT 1" 2>/dev/null)" = 1 ] && { echo $n; return; } ;;
    esac
  done
}
# One that was cut off takes part again: by itself in a Galera, and when it is told to in a group.
back() {
  if [ "$kind" = mysql ]; then
    sleep 3
    sql "$1" "STOP GROUP_REPLICATION; START GROUP_REPLICATION" || true
    joined "$1"
  else
    takes_part "$1"
  fi
  rest 10
}
rest 30

n=$(leader); ha mark "the leader ($n) is stopped"
docker stop -t 30 "$id-$n" >/dev/null; rest 20; docker start "$id-$n" >/dev/null; rest 10

n=$(leader); ha mark "the leader ($n) is killed"
docker kill "$id-$n" >/dev/null; rest 30; docker start "$id-$n" >/dev/null; rest 10

n=$(leader); ha mark "the leader ($n) stands still for 30 seconds and goes on"
docker pause "$id-$n" >/dev/null; rest 30; docker unpause "$id-$n" >/dev/null; rest 15

n=$(leader); ha mark "the leader ($n) is cut off from the network and comes back"
docker network disconnect "$net" "$id-$n"; rest 30; docker network connect --alias "$n" "$net" "$id-$n"; rest 15

n=$(leader); for o in s1 s2 s3; do [ "$o" = "$n" ] || other=$o; done
ha mark "another server ($other) is killed"
docker kill "$id-$other" >/dev/null; rest 15; docker start "$id-$other" >/dev/null; rest 10

if [ "$kind" = postgres ]; then
  n=$(leader); ha mark "the database stands still for 15 seconds"
  docker pause "$id-db1" "$id-db2" "$id-db3" >/dev/null; sleep 15; docker unpause "$id-db1" "$id-db2" "$id-db3" >/dev/null; rest 15
  # Nobody could say meanwhile that they are there, which is no reason to change anything.
  [ "$(leader)" = "$n" ] || { echo "ha.sh: $n led before and $(leader) leads after" >&2; exit 1; }
fi

d=$(primary); ha mark "the database's server that takes writes (db$d) is killed"
docker kill "$id-db$d" >/dev/null
if [ "$kind" = postgres ]; then
  # What an operator such as CloudNativePG or Patroni does: the standby that has more becomes the one
  # that takes writes, and the other follows it.
  sleep 5
  a=$((d % 3 + 1)) b=$(((d + 1) % 3 + 1))
  if [ "$(sql $b "SELECT pg_last_wal_receive_lsn() > '$(sql $a "SELECT pg_last_wal_receive_lsn()")'")" = t ]; then t=$a; a=$b; b=$t; fi
  sql $a "SELECT pg_promote()" >/dev/null
  sql $b "ALTER SYSTEM SET primary_conninfo = 'host=db$a user=postgres application_name=db$b'"; sql $b "SELECT pg_reload_conf()" >/dev/null
  sql $a "ALTER SYSTEM SET synchronous_standby_names = 'ANY 1 (db1, db2, db3)'"; sql $a "SELECT pg_reload_conf()" >/dev/null
  said "db$a takes writes now, and db$b follows it"
fi
rest 40
docker rm -fv "$id-db$d" >/dev/null
case $kind in
  postgres) db "$d" "db$a"; ready "$d" ;;
  mysql) db "$d"; ready "$d" "SELECT @@port" 3306; sleep 2; join_group "$d" ;;
  mariadb | percona) db "$d"; takes_part "$d" ;;
esac
rest 10

if [ "$kind" != postgres ]; then
  d=$(primary); ha mark "the database's server that takes writes (db$d) is cut off from the others and comes back"
  docker network disconnect "$net" "$id-db$d"; docker network disconnect "$net-peers" "$id-db$d"; rest 40
  docker network connect --alias "db$d" "$net" "$id-db$d"; docker network connect --alias "db${d}p" "$net-peers" "$id-db$d"
  back "$d"

  d=$(primary); ha mark "the database's server that takes writes (db$d) loses the other two, and still answers dcimsum"
  docker network disconnect "$net-peers" "$id-db$d"; rest 40; docker network connect --alias "db${d}p" "$net-peers" "$id-db$d"
  back "$d"
fi

ha mark "all servers of dcimsum are started again, one after the other"
for n in s1 s2 s3; do docker restart -t 30 "$id-$n" >/dev/null; rest 10; done
ha end
said "passed"
exit
}
