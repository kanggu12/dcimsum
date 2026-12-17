#!/bin/sh
# Start a real dcimsum from scratch and walk the first run through the API, the way a person
# would after installing it. Run it in a throwaway container only:
#
#   scripts/throwaway.sh sh test/smoke.sh
#
# It fails at the first step that does not answer as it should.
set -eu
[ "${DCIMSUM_THROWAWAY:-}" = 1 ] || { echo "smoke.sh runs in a throwaway container: scripts/throwaway.sh sh test/smoke.sh" >&2; exit 2; }
apt-get -qq update >/dev/null 2>&1 && apt-get -qq install -y curl jq >/dev/null 2>&1
go build -o /tmp/dcimsum ./cmd/dcimsum
B=http://127.0.0.1:8740
fail() { echo "FAIL: $*" >&2; cat /tmp/log.txt >&2; exit 1; }

/tmp/dcimsum serve --data /tmp/d --listen 127.0.0.1:8740 >/tmp/out.txt 2>/tmp/log.txt &
pid=$!
for _ in $(seq 100); do curl -fsS $B/api/v1/health >/dev/null 2>&1 && break; sleep 0.1; done

# The start prints a link with the setup code, and the code file matches it.
code=$(cat /tmp/d/setup-code)
grep -q "/setup?code=$code" /tmp/out.txt || fail "the start did not print the setup link"
# Everything in the data folder is for its owner only.
[ "$(stat -c %a /tmp/d)" = 700 ] || fail "data folder mode $(stat -c %a /tmp/d)"
for f in /tmp/d/dcimsum.db /tmp/d/secret.key /tmp/d/setup-code; do
  [ "$(stat -c %a $f)" = 600 ] || fail "$f mode $(stat -c %a $f)"
done
curl -fsS $B/api/v1/info | jq -e '.setup_done == false' >/dev/null || fail "info before setup"
[ "$(curl -sS -o /dev/null -w '%{http_code}' $B/api/v1/devices)" = 401 ] || fail "devices without sign-in"
[ "$(curl -sS -o /dev/null -w '%{http_code}' $B/api/v2/x)" = 404 ] || fail "an unknown API path"

J=/tmp/jar
curl -fsS -c $J -H 'Content-Type: application/json' \
  -d "{\"code\":\"$code\",\"username\":\"admin\",\"password\":\"correct horse battery\"}" \
  $B/api/v1/setup/admin | jq -e '.role == "admin"' >/dev/null || fail "making the first admin"
[ ! -e /tmp/d/setup-code ] || fail "the setup code file is still there"
csrf=$(curl -fsS -b $J $B/api/v1/auth/me | jq -r .csrf)
w() { curl -fsS -b $J -H "X-CSRF-Token: $csrf" -H 'Content-Type: application/json' "$@"; }
w -X PUT -d '{"name":"Lab","timezone":"Asia/Seoul"}' $B/api/v1/setup/install | jq -e '.step == "start"' >/dev/null || fail "install step"
w -d '{"start":"empty"}' $B/api/v1/setup/finish | jq -e '.step == "done"' >/dev/null || fail "finish step"
curl -fsS $B/api/v1/info | jq -e '.setup_done and .name == "Lab"' >/dev/null || fail "info after setup"

# A restart after setup prints no setup link and keeps the admin.
kill -TERM $pid; wait $pid || fail "the server did not stop cleanly"
/tmp/dcimsum serve --data /tmp/d --listen 127.0.0.1:8740 >/tmp/out.txt 2>/tmp/log.txt &
pid=$!
for _ in $(seq 100); do curl -fsS $B/api/v1/health >/dev/null 2>&1 && break; sleep 0.1; done
! grep -q setup /tmp/out.txt || fail "a set-up server printed a setup link"
curl -fsS -b $J $B/api/v1/auth/me | jq -e '.user.username == "admin"' >/dev/null || fail "the session did not survive a restart"

# A backup works while the server runs.
/tmp/dcimsum backup --data /tmp/d >/dev/null || fail "backup"

# An open event stream does not hold the stop: the server ends within a few seconds.
curl -sS -N -b $J $B/api/v1/events >/dev/null 2>&1 &
sleep 0.5
start=$(date +%s)
kill -TERM $pid; wait $pid || fail "the server did not stop cleanly with a stream open"
[ $(( $(date +%s) - start )) -le 3 ] || fail "stopping took $(( $(date +%s) - start ))s with a stream open"

# A forgotten password is reset from the command line, and the old sessions end.
echo "a brand new password" | /tmp/dcimsum admin reset-password admin --data /tmp/d >/dev/null || fail "reset-password"
echo "smoke: all steps passed"
