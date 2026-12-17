#!/bin/sh
# Start, stop or list the lab: pretend equipment for the tests and the demo.
#
#   scripts/lab.sh up       build and start it
#   scripts/lab.sh down     stop it and delete its containers and volumes
#   scripts/lab.sh ps       list what runs
#
# The lab's containers only ever run here, on Docker networks of their own; nothing in them
# reaches out of the lab.
set -eu
cd "$(dirname "$0")/../lab"
nets="dcimsum-lab-mgmt dcimsum-lab-internal"
case "${1-}" in
up)
  for n in $nets; do docker network inspect "$n" >/dev/null 2>&1 || docker network create "$n" >/dev/null; done
  docker compose up -d --build --wait
  ;;
down)
  docker compose down -v --remove-orphans
  for n in $nets; do docker network rm "$n" >/dev/null 2>&1 || true; done
  ;;
ps)
  docker compose ps
  ;;
*)
  echo "usage: scripts/lab.sh up|down|ps" >&2
  exit 2
  ;;
esac
