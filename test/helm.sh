#!/bin/sh
# Run the Helm chart on a cluster the way docs/kubernetes.md says to, with the image given: install it,
# set dcimsum up with the link in the log, replace its pod, start a gateway beside it, let only some connect to it, upgrade it,
# put a backup back, and remove it, and look each time that the data is there. Then its data goes into a database with two servers,
# of which the one that leads is ended. It makes, changes and deletes things, so it takes only a cluster made by
# kind, which CI makes for it with the image already loaded.
#
#   test/helm.sh dcimsum:ci
#
# It fails at the first step that does not go as it should, and shows the pod and its log.
set -eu
cd "$(dirname "$0")/.."
image=${1:?usage: test/helm.sh IMAGE:TAG}
case "$(kubectl config current-context)" in
  kind-*) ;;
  *) echo "test/helm.sh deletes what it makes, so it runs on a cluster made by kind only" >&2; exit 2 ;;
esac

chart=deploy/helm/dcimsum
ns=dcimsum-test
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
k() { kubectl --namespace "$ns" "$@"; }
# Helm says each time that the chart's dashboard is a link, which it is on purpose.
h() { helm --namespace "$ns" "$@" 2>"$work/helm.txt" || { cat "$work/helm.txt" >&2; return 1; }; }
step() { echo "helm: $*" >&2; }
fail() {
  echo "FAIL: $*" >&2
  k get all,pvc >&2 || true
  k describe pods >&2 || true
  k logs statefulset/dcimsum --tail 50 >&2 || true
  exit 1
}

# The strictest rules Kubernetes has for pods: one that asks for more than it may is not made.
kubectl create namespace "$ns"
kubectl label namespace "$ns" pod-security.kubernetes.io/enforce=restricted

cat >"$work/values.yaml" <<VALUES
image:
  repository: ${image%:*}
  tag: ${image##*:}
  # It was loaded into the cluster and is in no registry.
  pullPolicy: Never
secretKey:
  existingSecret: dcimsum-key
persistence:
  size: 1Gi
# A port of the node, so that curl goes the Service's way from outside the cluster.
service:
  type: NodePort
  nodePort: 30740
grafanaDashboard:
  enabled: true
VALUES
node=$(kubectl get nodes -o jsonpath='{.items[0].status.addresses[?(@.type=="InternalIP")].address}')
url=http://$node:30740
jar=$work/cookies
# get and send ask the API through the Service; the port of the node can take a moment to follow the pod.
get() { curl -fsS --retry 30 --retry-delay 1 --retry-all-errors -b "$jar" "$url/api/v1$1"; }
send() { curl -fsS -b "$jar" -c "$jar" -H "X-CSRF-Token: $csrf" -H 'Content-Type: application/json' "$@"; }
# signin takes the session of an answer that sets one, and the token that changes need.
signin() { csrf=$(get /auth/me | jq -r .csrf); }
up() { k rollout status statefulset/dcimsum --timeout 5m >&2 || fail "the pod is not ready"; }
name() { get /info | jq -r .name; }
login() {
  csrf=
  send --retry 30 --retry-delay 1 --retry-all-errors -d '{"username":"admin","password":"correct horse battery"}' "$url/api/v1/auth/login" >/dev/null ||
    fail "signing in after the restore"
  signin
}
sites() { get /sites | jq -r '[.. | .name? // empty] | sort | join(",")'; }

# back_up makes a backup in the pod given, whose name is then in $backup.
back_up() {
  backup=$(k exec "$1" -- /usr/local/bin/dcimsum backup 2>/dev/null | sed -n 's|^/data/backups/||p')
  [ -n "$backup" ] || fail "no backup was made"
}
# manifests writes the pod of docs/kubernetes.md that restores, with that backup and this image in it, and
# the same pod as one that copies files.
manifests() {
  awk '/^```yaml/ { b = ""; on = 1; next } /^```/ { if (on && b ~ /name: dcimsum-restore/) printf "%s", b; on = 0 } on { b = b $0 "\n" }' \
    docs/kubernetes.md | sed -e "s|dcimsum-auto-[0-9-]*\.db|$backup|" -e "s|ghcr\.io/kanggu12/dcimsum:X\.Y\.Z|$image|" >"$work/restore.yaml"
  sed -e 's|image: .*|image: busybox|' -e 's|args: .*|command: [sleep, "3600"]|' "$work/restore.yaml" >"$work/copy.yaml"
}
gone() { k wait --for=delete pod -l app.kubernetes.io/instance=dcimsum --timeout=2m || fail "the server does not end"; }
restore() {
  k apply -f "$work/restore.yaml"
  k wait --for=jsonpath='{.status.phase}'=Succeeded pod/dcimsum-restore --timeout=3m || { k logs dcimsum-restore >&2; fail "the restore did not end well"; }
  k logs dcimsum-restore
  if k logs dcimsum-restore | grep -q 'another secret key'; then fail "the restore did not get the key"; fi
  k delete pod dcimsum-restore
}

step "install"
k create secret generic dcimsum-key --from-literal=secret-key="$(openssl rand -base64 32)"
h install dcimsum "$chart" --values "$work/values.yaml"
up
# Not /api/v1/health: it also fails on a nearly full volume, which no restart would mend.
probes=$(k get statefulset/dcimsum -o jsonpath='{.spec.template.spec.containers[0].startupProbe.httpGet.path} {.spec.template.spec.containers[0].livenessProbe.httpGet.path} {.spec.template.spec.containers[0].readinessProbe.httpGet.path}')
[ "$probes" = "/api/v1/info /api/v1/info /api/v1/info" ] || fail "the probes ask $probes"
get /health | jq . || fail "no health through the Service"

step "setup with the link in the log"
code=$(k logs statefulset/dcimsum | sed -n 's|.*/setup?code=||p')
[ -n "$code" ] || fail "the log has no setup link"
csrf=
send -d "{\"code\":\"$code\",\"username\":\"admin\",\"password\":\"correct horse battery\"}" "$url/api/v1/setup/admin" >/dev/null || fail "making the first admin"
signin
send -X PUT -d '{"name":"Kind","timezone":"UTC"}' "$url/api/v1/setup/install" >/dev/null || fail "naming the installation"
send -d '{"start":"empty"}' "$url/api/v1/setup/finish" >/dev/null || fail "ending the setup"
send -d '{"name":"Before"}' "$url/api/v1/sites" >/dev/null || fail "making a site"

step "a deleted pod comes back with its data"
k delete pod dcimsum-0
up
[ "$(name)" = Kind ] || fail "the installation lost its name"
[ "$(sites)" = Before ] || fail "the sites are $(sites)"
if k logs dcimsum-0 | grep -q '/setup?code='; then fail "an installation that is set up prints a setup link"; fi

step "a gateway in the cluster, by the chart"
gateway=$(send -d '{"name":"Plant 2"}' "$url/api/v1/gateways" | jq -r .id) || fail "adding a gateway"
send -d '{}' "$url/api/v1/gateways/$gateway/token" | jq -r .token >"$work/gateway.token" || fail "the token of the gateway"
k create secret generic dcimsum-gateway --from-file=token="$work/gateway.token"
# The server is this one, and without TLS here.
h install dcimsum-gateway "$chart" --set "image.repository=${image%:*},image.tag=${image##*:},image.pullPolicy=Never" \
  --set gateway.enabled=true,gateway.server=http://dcimsum:8740,gateway.insecure=true --set 'gateway.allow={10.40.0.0/16}' \
  --set gateway.token.existingSecret=dcimsum-gateway,networkPolicy.enabled=true
# programs are the names of those that are connected as the gateway.
programs() { get "/gateways" | jq -r --argjson id "$gateway" '[.items[] | select(.id == $id and .linked) | .programs[].host] | join(",")'; }
connected() {
  n=0
  until [ "$(programs)" = dcimsum-gateway-0 ]; do
    n=$((n + 1))
    [ "$n" -lt 60 ] || { k describe pod dcimsum-gateway-0 >&2; k logs dcimsum-gateway-0 >&2; fail "connected as the gateway: $(programs)"; }
    sleep 2
  done
}
connected
# A pod that is ready is one that is connected.
k rollout status statefulset/dcimsum-gateway --timeout 2m >&2 || fail "the gateway is connected and its pod is not ready"
k logs statefulset/dcimsum-gateway | grep -q 'goes to 10\.40\.0\.0/16' || fail "the gateway goes to other networks: $(k logs statefulset/dcimsum-gateway)"
[ -z "$(k get service dcimsum-gateway --ignore-not-found -o name)" ] || fail "a gateway has a Service"
# Another pod in its place is the same one for the page: a name that changes would be another program each time.
k delete pod dcimsum-gateway-0
k rollout status statefulset/dcimsum-gateway --timeout 2m >&2 || fail "the gateway does not come back"
connected
h uninstall dcimsum-gateway
k wait --for=delete pod/dcimsum-gateway-0 --timeout=2m

step "a gateway without the chart, as docs/kubernetes.md has it"
# Its manifest as it is there, but for the image and the server.
awk '/^```yaml/ { b = ""; on = 1; next } /^```/ { if (on && b ~ /name: dcimsum-gateway/ && b ~ /kind: StatefulSet/) printf "%s", b; on = 0 } on { b = b $0 "\n" }' docs/kubernetes.md |
  sed -e "s|ghcr\.io/kanggu12/dcimsum:X\.Y\.Z|$image|" -e 's|^\( *\)- --server=https://dcim\.example\.com$|\1- --server=http://dcimsum:8740\n\1- --insecure|' >"$work/gateway.yaml"
grep -q -- --insecure "$work/gateway.yaml" || fail "docs/kubernetes.md has no gateway"
k apply -f "$work/gateway.yaml"
k rollout status statefulset/dcimsum-gateway --timeout 2m >&2 || fail "the gateway of docs/kubernetes.md is not ready"
connected
k delete -f "$work/gateway.yaml"
k delete secret dcimsum-gateway
version=$(get /gateways | jq --argjson id "$gateway" '.items[] | select(.id == $id) | .version')
send -X DELETE -H "If-Match: \"$version\"" "$url/api/v1/gateways/$gateway" >/dev/null || fail "deleting the gateway"

step "a NetworkPolicy that lets one pod come to it and no other"
h upgrade dcimsum "$chart" --values "$work/values.yaml" --set 'networkPolicy.enabled=true,networkPolicy.from[0].podSelector.matchLabels.who=friend'
up
# asks NAME PHASE WAS: a pod with that label asks the server, and ends in the phase given: Succeeded when it was
# answered. WAS is what is wrong when it does not.
asks() {
  k run "$1" --image=busybox --labels="who=$1" --restart=Never --overrides='{"spec":{"securityContext":{"runAsNonRoot":true,"runAsUser":65532,"seccompProfile":{"type":"RuntimeDefault"}},"containers":[{"name":"ask","image":"busybox","command":["sh","-c","for i in 1 2 3 4 5; do wget -q -T 3 -O /dev/null http://dcimsum:8740/api/v1/info && exit 0; sleep 1; done; exit 1"],"securityContext":{"allowPrivilegeEscalation":false,"capabilities":{"drop":["ALL"]}}}]}}' >&2
  k wait --for=jsonpath="{.status.phase}=$2" "pod/$1" --timeout=2m || fail "$1 was $3"
  k delete pod "$1"
}
asks friend Succeeded "not let in"
asks stranger Failed "let in"

step "an upgrade with a mistyped setting, and the one that corrects it"
h upgrade dcimsum "$chart" --values "$work/values.yaml" --set 'extraEnv[0].name=DCIMSUM_NO_SUCH_SETTING' --set-string 'extraEnv[0].value=1'
n=0
until k logs dcimsum-0 2>/dev/null | grep -q DCIMSUM_NO_SUCH_SETTING; do
  n=$((n + 1))
  [ "$n" -lt 60 ] || fail "the server took a setting that there is not"
  sleep 2
done
h upgrade dcimsum "$chart" --values "$work/values.yaml"
up
[ "$(name)" = Kind ] || fail "the installation lost its name in an upgrade"

step "a larger volume asked for, as docs/kubernetes.md says"
k delete statefulset dcimsum --cascade=orphan
h upgrade dcimsum "$chart" --values "$work/values.yaml" --set persistence.size=2Gi
up
[ "$(sites)" = Before ] || fail "the sites are $(sites)"

step "a backup, taken out, deleted, copied in and put back"
back_up dcimsum-0
get "/backups/$backup" >"$work/$backup"
send -X DELETE "$url/api/v1/backups/$backup" >/dev/null || fail "deleting the backup"
send -d '{"name":"After"}' "$url/api/v1/sites" >/dev/null || fail "making a second site"
[ "$(sites)" = After,Before ] || fail "the sites are $(sites)"
manifests
k scale statefulset/dcimsum --replicas=0
gone
k apply -f "$work/copy.yaml"
k wait --for=condition=Ready pod/dcimsum-restore --timeout=3m || fail "the pod that copies does not run"
k cp "$work/$backup" "dcimsum-restore:/data/backups/"
k delete pod dcimsum-restore --grace-period=1
restore
k scale statefulset/dcimsum --replicas=1
up
login
[ "$(sites)" = Before ] || fail "after the restore the sites are $(sites)"

step "a removal leaves the volume, and an install finds it again"
h uninstall dcimsum
k wait --for=delete pod/dcimsum-0 --timeout=2m
k get pvc data-dcimsum-0
h install dcimsum "$chart" --values "$work/values.yaml"
up
[ "$(sites)" = Before ] || fail "after the second install the sites are $(sites)"

step "the data moves to a database, for two servers"
k apply -f - <<DATABASE
apiVersion: v1
kind: Pod
metadata:
  name: database
  labels: {app: database}
spec:
  securityContext: {runAsNonRoot: true, runAsUser: 70, runAsGroup: 70, fsGroup: 70, seccompProfile: {type: RuntimeDefault}}
  containers:
    - name: postgres
      image: postgres:18-alpine
      env:
        - {name: POSTGRES_USER, value: dcimsum}
        - {name: POSTGRES_PASSWORD, value: a password}
        - {name: PGDATA, value: /data/db}
      readinessProbe:
        exec: {command: [pg_isready, -h, 127.0.0.1, -U, dcimsum]}
        periodSeconds: 2
      securityContext: {allowPrivilegeEscalation: false, capabilities: {drop: [ALL]}}
      volumeMounts:
        - {name: data, mountPath: /data}
        - {name: run, mountPath: /var/run/postgresql}
  volumes:
    - {name: data, emptyDir: {}}
    - {name: run, emptyDir: {}}
---
apiVersion: v1
kind: Service
metadata:
  name: database
spec:
  selector: {app: database}
  ports: [{port: 5432}]
DATABASE
k wait --for=condition=Ready pod/database --timeout=3m || fail "the database does not run"
k create secret generic dcimsum-database --from-literal=database-url='postgres://dcimsum:a%20password@database/dcimsum?sslmode=disable'
back_up dcimsum-0
two="--set replicas=2 --set database.existingSecret=dcimsum-database"
# shellcheck disable=SC2086 # several words
h upgrade dcimsum "$chart" --values "$work/values.yaml" $two
up
# leader is the pod whose server leads, once there is one, other than the one given.
leader() {
  n=0
  while :; do
    pod=$(get /servers | jq -r '[.items[] | select(.leads)][0].name // empty')
    case $pod in dcimsum-[01]) if [ "$pod" != "${1-}" ]; then echo "$pod"; return; fi ;; esac
    n=$((n + 1))
    [ "$n" -lt 60 ] || return 1
    sleep 1
  done
}
# On an empty database each of them prints the same link, whichever the Service leads to.
one=$(k logs dcimsum-0 | sed -n 's|.*/setup?code=||p') two_=$(k logs dcimsum-1 | sed -n 's|.*/setup?code=||p')
if [ -z "$one" ] || [ "$one" != "$two_" ]; then fail "the setup codes are '$one' and '$two_'"; fi
manifests
k scale statefulset/dcimsum --replicas=0
gone
restore
k scale statefulset/dcimsum --replicas=2
up
login
first=$(leader) || fail "no pod leads after the restore"
[ "$(get /servers | jq '[.items[] | select(.alive)] | length')" = 2 ] || fail "the servers do not know each other: $(get /servers)"
[ "$(name)" = Kind ] || fail "the installation lost its name on the way to the database"
[ "$(sites)" = Before ] || fail "in the database the sites are $(sites)"

step "what one of them stores the other has, and what only the leader does goes through both"
# Straight to each pod, past the Service.
each() { kubectl get --raw "/api/v1/namespaces/$ns/pods/$1:8740/proxy/api/v1$2"; }
send -d '{"name":"Together"}' "$url/api/v1/sites" >/dev/null || fail "making a site"
for pod in dcimsum-0 dcimsum-1; do each "$pod" /health | jq -e '.status == "ok"' >/dev/null || fail "$pod is not at work"; done
for _ in 1 2 3 4 5 6; do get /backups | jq -e '.items | length > 0' >/dev/null || fail "the backups of the leader"; done
get /sites | jq -r '.items[] | select(.name == "Together") | .id' >"$work/site"

step "the one that leads is gone, and the other goes on"
# Without the StatefulSet, which would have the pod back within a second: as when its node is gone.
k delete statefulset dcimsum --cascade=orphan
k delete pod "$first" --grace-period=0 --force
send --retry 30 --retry-delay 1 --retry-all-errors -d '{"name":"Alone"}' "$url/api/v1/sites" >/dev/null || fail "nothing can be stored with $first gone"
second=$(leader "$first") || fail "nobody leads after $first"
[ "$second" != "$first" ] || fail "$first still leads"
[ "$(name)" = Kind ] || fail "the installation lost its name"
[ "$(sites)" = Alone,Before,Together ] || fail "after that the sites are $(sites)"

step "an upgrade of both"
# shellcheck disable=SC2086
h upgrade dcimsum "$chart" --values "$work/values.yaml" $two --set podAnnotations.example=second
up
leader >/dev/null || fail "after the upgrade no pod leads"
[ "$(sites)" = Alone,Before,Together ] || fail "after the upgrade the sites are $(sites)"
echo "helm: all steps passed"
