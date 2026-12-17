#!/bin/sh
# Start, stop or list the lab: pretend equipment for the tests and the demo.
#
#   scripts/lab.sh up       build and start it
#   scripts/lab.sh down     stop it and delete its containers and volumes
#   scripts/lab.sh ps       list what runs
#
# The lab's containers only ever run here, on Docker networks of their own.
set -eu
cd "$(dirname "$0")/../lab"
nets="dcimsum-lab-mgmt dcimsum-lab-internal"
case "${1-}" in
up)
  docker network inspect dcimsum-lab-mgmt >/dev/null 2>&1 || docker network create dcimsum-lab-mgmt >/dev/null
  # The internal network has no way out of Docker: what is only on it reaches nothing beyond
  # the lab, and a server on mgmt reaches it only through the jump host. This machine still
  # reaches it, as it reaches every Docker network. One an older lab.sh made without
  # --internal is made again; with containers on it, docker says so and the lab stays down.
  if [ "$(docker network inspect -f '{{.Internal}}' dcimsum-lab-internal 2>/dev/null || true)" = false ]; then
    docker network rm dcimsum-lab-internal >/dev/null
  fi
  docker network inspect dcimsum-lab-internal >/dev/null 2>&1 || docker network create --internal dcimsum-lab-internal >/dev/null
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
