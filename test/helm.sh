#!/bin/sh
# Run the Helm chart on a cluster the way docs/install.md says to, with the image given: install it,
# set dcimsum up with the link in the log, replace its pod, upgrade it, put a backup back, and remove
# it, and look each time that the data is there. It makes, changes and deletes things, so it takes
# only a cluster made by kind, which CI makes for it with the image already loaded.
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
sites() { get /sites | jq -r '[.. | .name? // empty] | sort | join(",")'; }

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

step "a larger volume asked for, as docs/install.md says"
k delete statefulset dcimsum --cascade=orphan
h upgrade dcimsum "$chart" --values "$work/values.yaml" --set persistence.size=2Gi
up
[ "$(sites)" = Before ] || fail "the sites are $(sites)"

step "a backup, taken out, deleted, copied in and put back"
backup=$(k exec dcimsum-0 -- /usr/local/bin/dcimsum backup 2>/dev/null | sed -n 's|^/data/backups/||p')
[ -n "$backup" ] || fail "no backup was made"
get "/backups/$backup" >"$work/$backup"
send -X DELETE "$url/api/v1/backups/$backup" >/dev/null || fail "deleting the backup"
send -d '{"name":"After"}' "$url/api/v1/sites" >/dev/null || fail "making a second site"
[ "$(sites)" = After,Before ] || fail "the sites are $(sites)"
# The pod of docs/install.md, with this backup and this image in it.
awk '/^```yaml/ { b = ""; on = 1; next } /^```/ { if (on && b ~ /name: dcimsum-restore/) printf "%s", b; on = 0 } on { b = b $0 "\n" }' \
  docs/install.md | sed -e "s|dcimsum-auto-[0-9-]*\.db|$backup|" -e "s|ghcr\.io/kanggu12/dcimsum:X\.Y\.Z|$image|" >"$work/restore.yaml"
sed -e 's|image: .*|image: busybox|' -e 's|args: .*|command: [sleep, "3600"]|' "$work/restore.yaml" >"$work/copy.yaml"
k scale statefulset/dcimsum --replicas=0
k wait --for=delete pod/dcimsum-0 --timeout=2m
k apply -f "$work/copy.yaml"
k wait --for=condition=Ready pod/dcimsum-restore --timeout=3m || fail "the pod that copies does not run"
k cp "$work/$backup" "dcimsum-restore:/data/backups/"
k delete pod dcimsum-restore --grace-period=1
k apply -f "$work/restore.yaml"
k wait --for=jsonpath='{.status.phase}'=Succeeded pod/dcimsum-restore --timeout=3m || { k logs dcimsum-restore >&2; fail "the restore did not end well"; }
k logs dcimsum-restore
if k logs dcimsum-restore | grep -q 'another secret key'; then fail "the restore did not get the key"; fi
k delete pod dcimsum-restore
k scale statefulset/dcimsum --replicas=1
up
csrf=
send --retry 30 --retry-delay 1 --retry-all-errors -d '{"username":"admin","password":"correct horse battery"}' "$url/api/v1/auth/login" >/dev/null ||
  fail "signing in after the restore"
signin
[ "$(sites)" = Before ] || fail "after the restore the sites are $(sites)"

step "a removal leaves the volume, and an install finds it again"
h uninstall dcimsum
k wait --for=delete pod/dcimsum-0 --timeout=2m
k get pvc data-dcimsum-0
h install dcimsum "$chart" --values "$work/values.yaml"
up
[ "$(sites)" = Before ] || fail "after the second install the sites are $(sites)"
echo "helm: all steps passed"
