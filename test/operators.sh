#!/bin/sh
# Run the Helm chart beside the two things it can make objects for: the CloudNativePG operator, which
# makes the database, and the Gateway API, here with Envoy Gateway. People come through the Gateway,
# the database's first instance is taken away, and a removal leaves the data. Like test/helm.sh it
# takes only a cluster made by kind, with the image given already loaded.
#
#   test/operators.sh dcimsum:ci
#
# It fails at the first step that does not go as it should, and shows what there is.
set -eu
cd "$(dirname "$0")/.."
image=${1:?usage: test/operators.sh IMAGE:TAG}
case "$(kubectl config current-context)" in
  kind-*) ;;
  *) echo "test/operators.sh deletes what it makes, so it runs on a cluster made by kind only" >&2; exit 2 ;;
esac
cnpg=1.31.0
envoy=1.10.1

chart=deploy/helm/dcimsum
ns=dcimsum-operators
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
k() { kubectl --namespace "$ns" "$@"; }
# Helm says each time that the chart's dashboard is a link, which it is on purpose.
h() { helm --namespace "$ns" "$@" 2>"$work/helm.txt" || { cat "$work/helm.txt" >&2; return 1; }; }
step() { echo "operators: $*" >&2; }
fail() {
  echo "FAIL: $*" >&2
  k get all,pvc,cluster,gateway,httproute >&2 || true
  k describe pods,cluster,gateway,httproute >&2 || true
  k logs -l app.kubernetes.io/name=dcimsum --prefix --tail 50 >&2 || true
  exit 1
}

step "the two operators"
kubectl apply --server-side -f "https://github.com/cloudnative-pg/cloudnative-pg/releases/download/v$cnpg/cnpg-$cnpg.yaml" >/dev/null
helm install eg oci://docker.io/envoyproxy/gateway-helm --version "v$envoy" --namespace envoy-gateway-system --create-namespace >/dev/null
kubectl --namespace cnpg-system rollout status deployment --timeout 5m
kubectl --namespace envoy-gateway-system rollout status deployment --timeout 5m

kubectl create namespace "$ns"
kubectl label namespace "$ns" pod-security.kubernetes.io/enforce=restricted
k apply -f - <<GATEWAY
apiVersion: gateway.networking.k8s.io/v1
kind: GatewayClass
metadata:
  name: envoy
spec:
  controllerName: gateway.envoyproxy.io/gatewayclass-controller
---
apiVersion: gateway.networking.k8s.io/v1
kind: Gateway
metadata:
  name: gateway
spec:
  gatewayClassName: envoy
  listeners:
    - name: http
      protocol: HTTP
      port: 80
GATEWAY
# The Service of the Gateway gets no address of its own in kind, so curl goes by the port of the node.
port=
n=0
until [ -n "$port" ]; do
  n=$((n + 1))
  [ "$n" -lt 90 ] || fail "the Gateway has no Service"
  sleep 2
  port=$(kubectl get service --all-namespaces -l gateway.envoyproxy.io/owning-gateway-name=gateway -o jsonpath='{.items[0].spec.ports[0].nodePort}' 2>/dev/null || true)
done
node=$(kubectl get nodes -o jsonpath='{.items[0].status.addresses[?(@.type=="InternalIP")].address}')
url=http://dcim.example.com:$port

cat >"$work/values.yaml" <<VALUES
replicas: 2
image:
  repository: ${image%:*}
  tag: ${image##*:}
  # It was loaded into the cluster and is in no registry.
  pullPolicy: Never
publicUrl: $url
secretKey:
  existingSecret: dcimsum-key
persistence:
  size: 1Gi
database:
  cloudnativepg:
    enabled: true
    # A change is on two of them before it is confirmed.
    instances: 3
    storage:
      size: 1Gi
httpRoute:
  enabled: true
  parentRefs:
    - name: gateway
VALUES
jar=$work/cookies
ask() { curl -fsS --resolve "dcim.example.com:$port:$node" -b "$jar" "$@"; }
get() { ask --retry 60 --retry-delay 1 --retry-all-errors "$url/api/v1$1"; }
send() { ask -c "$jar" -H "X-CSRF-Token: $csrf" -H 'Content-Type: application/json' "$@"; }
signin() { csrf=$(get /auth/me | jq -r .csrf); }
up() { k rollout status statefulset/dcimsum --timeout 10m >&2 || fail "the pods are not ready"; }
sites() { get /sites | jq -r '[.. | .name? // empty] | sort | join(",")'; }
healthy() { k wait --for=condition=Ready cluster/dcimsum-db --timeout 10m >&2 || fail "the database is not ready"; }
first_instance() { k get cluster dcimsum-db -o jsonpath='{.status.currentPrimary}'; }

step "install, with the database made at the same time"
k create secret generic dcimsum-key --from-literal=secret-key="$(openssl rand -base64 32)"
h install dcimsum "$chart" --values "$work/values.yaml"
healthy
up

step "setup through the Gateway"
get /info | jq . || fail "nothing answers through the Gateway"
link=$(k logs dcimsum-0 | grep -o "$url/setup?code=[^ ]*" | tail -1)
[ -n "$link" ] || fail "the log has no setup link at $url"
csrf=
send -d "{\"code\":\"${link##*=}\",\"username\":\"admin\",\"password\":\"correct horse battery\"}" "$url/api/v1/setup/admin" >/dev/null || fail "making the first admin"
signin
send -X PUT -d '{"name":"Operators","timezone":"UTC"}' "$url/api/v1/setup/install" >/dev/null || fail "naming the installation"
send -d '{"start":"empty"}' "$url/api/v1/setup/finish" >/dev/null || fail "ending the setup"
send -d '{"name":"Before"}' "$url/api/v1/sites" >/dev/null || fail "making a site"
[ "$(sites)" = Before ] || fail "the sites are $(sites)"

step "the events of an open page are not cut off"
status=0
ask -N --max-time 25 "$url/api/v1/events" >"$work/events.txt" || status=$?
# 28 is curl's own end, after the 25 seconds.
[ "$status" = 28 ] || { cat "$work/events.txt" >&2; fail "the Gateway ended the events, and curl with $status"; }

step "the database's first instance is gone, and dcimsum goes on with the next"
healthy
first=$(first_instance)
k delete pod "$first" --grace-period=0 --force
n=0
while second=$(first_instance) && { [ "$second" = "$first" ] || [ "$(k get cluster dcimsum-db -o jsonpath='{.status.targetPrimary}')" != "$second" ]; }; do
  n=$((n + 1))
  [ "$n" -lt 120 ] || fail "no other instance took over from $first"
  sleep 1
done
n=0
until send -d '{"name":"After"}' "$url/api/v1/sites" >/dev/null 2>&1; do
  n=$((n + 1))
  [ "$n" -lt 120 ] || fail "nothing can be written after the change from $first to $second"
  sleep 1
done
[ "$(sites)" = After,Before ] || fail "the sites are $(sites)"
healthy
up

step "a removal leaves the database, and an install finds it again"
h uninstall dcimsum
k wait --for=delete pod -l app.kubernetes.io/instance=dcimsum --timeout=2m
k get cluster dcimsum-db
h install dcimsum "$chart" --values "$work/values.yaml"
up
[ "$(sites)" = After,Before ] || fail "after the second install the sites are $(sites)"
echo "operators: all steps passed"
