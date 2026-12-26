#!/bin/sh
# Check the Helm chart (deploy/helm/dcimsum): lint it, render it with each file of values in its ci
# folder and with none, and hold what comes out against the schemas of Kubernetes, of the Gateway API
# and of the Prometheus and CloudNativePG operators. Then look that the values it must refuse are refused, and that the packed
# chart has the dashboard itself in it. Helm and kubeconform run in throwaway containers, which get
# a copy of the deploy folder; no cluster is asked for anything.
#
#   scripts/chart.sh
#
# The oldest Helm the chart is for, and the newest of each major version. The oldest Kubernetes it
# is for, and a new one.
set -eu
cd "$(dirname "$0")/.."
helms="3.14.4 3.22.2 4.3.3"
kubernetes="1.25.0 1.34.0"
# The other schemas, by the commit that was looked at.
crds=3b743852b824013b4c6f16fbe7668882adb3e9af
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT

for helm in $helms; do
  echo "chart: Helm $helm" >&2
  mkdir "$work/$helm"
  git ls-files -co --exclude-standard deploy | tar -c -T - | docker run --rm -i --network none \
    --security-opt no-new-privileges --entrypoint sh "alpine/helm:$helm" -c '
      set -eu
      mkdir /src /out && cd /src && tar -x
      chart=deploy/helm/dcimsum oldest='"${kubernetes%% *}"'
      # Every run says that the dashboard is a link, which it is on purpose.
      quiet() { "$@" 2>/tmp/err || { cat /tmp/err >&2; return 1; }; }
      for values in "" "$chart"/ci/*.yaml; do
        name=$(basename "${values:-defaults}" .yaml)
        quiet helm lint --strict "$chart" ${values:+--values "$values"} >/tmp/lint || { cat /tmp/lint >&2; exit 1; }
        quiet helm template dcimsum "$chart" --namespace dcim --kube-version "$oldest" ${values:+--values "$values"} >"/out/$name.yaml"
      done
      # refused WORDS OPTIONS...: the chart does not render with the options, and says WORDS.
      refused() {
        words=$1
        shift
        if helm template dcimsum "$chart" "$@" >/dev/null 2>/tmp/err; then echo "taken, and should not be: $*" >&2; exit 1; fi
        grep -q "$words" /tmp/err || { echo "refused in other words: $*" >&2; cat /tmp/err >&2; exit 1; }
      }
      # What helm upgrade --reuse-values has of a release before there were gateways and policies.
      helm template dcimsum "$chart" --namespace dcim --kube-version "$oldest" --set gateway=null,networkPolicy=null >/tmp/reused 2>/tmp/err || { cat /tmp/err >&2; exit 1; }
      cmp /out/defaults.yaml /tmp/reused || { echo "the values of an older release make another one" >&2; exit 1; }
      refused replicaCount --set replicaCount=2
      refused publicUrl --set "publicUrl=https://example.com/dcim?x=1"
      # A path of the address is the only one that is led to dcimsum, and / when there is none.
      for url in https://example.com/dcim/=/dcim https://dcim.example.com=/; do
        helm template dcimsum "$chart" --set "publicUrl=${url%=*},ingress.enabled=true,ingress.hosts[0]=example.com,httpRoute.enabled=true,httpRoute.parentRefs[0].name=gateway" >/tmp/paths 2>/dev/null
        [ "$(grep -cE "^ +(- path|value): ${url##*=}\$" /tmp/paths)" = 2 ] || { echo "not led by its path: $url" >&2; grep -nE "path|value" /tmp/paths >&2; exit 1; }
      done
      refused "ingress.hosts" --set ingress.enabled=true
      refused "tokenSecret.name" --set serviceMonitor.enabled=true
      refused "needs serviceMonitor.enabled" --set prometheusRule.enabled=true
      refused "32 bytes of base64" --set secretKey.value=c2hvcnQ=
      database="--set database.existingSecret=d"
      refused "name a database" --set replicas=2
      # shellcheck disable=SC2086
      refused "a key of its own" --set replicas=2 $database
      # shellcheck disable=SC2086
      refused "the volume of one" --set replicas=2 $database --set secretKey.existingSecret=k,persistence.existingClaim=c
      # shellcheck disable=SC2086
      refused "would go with the pod" $database --set persistence.enabled=false
      refused "database.value" --set database.value=db.example.com
      made="--set database.cloudnativepg.enabled=true"
      # shellcheck disable=SC2086
      refused "use one of them" $made $database
      # shellcheck disable=SC2086
      refused "a key of its own" $made --set replicas=2
      # A gateway is the program alone, as the manifest of docs/kubernetes.md has it, and refuses what is for a server.
      token=dcg_0000000000_0000000000000000000000000000000000000000000
      gateway="--set gateway.enabled=true,gateway.server=https://dcim.example.com,gateway.token.existingSecret=t"
      # shellcheck disable=SC2086
      helm template dcimsum-gateway "$chart" $gateway 2>/dev/null >/tmp/gateway
      [ "$(sed -n "s/^kind: //p" /tmp/gateway | sort | tr "\n" " ")" = "ServiceAccount StatefulSet " ] || { echo "a gateway comes with: $(grep "^kind" /tmp/gateway)" >&2; exit 1; }
      [ "$(grep -A8 "^          args:" /tmp/gateway | tr -d " \n")" = "args:-gateway-\"--server=https://dcim.example.com\"env:-name:DCIMSUM_GATEWAY_TOKENvalueFrom:secretKeyRef:name:tkey:token" ] ||
        { echo "a gateway is started otherwise" >&2; cat /tmp/gateway >&2; exit 1; }
      grep -A2 "^        - name: data" /tmp/gateway | grep -q "emptyDir: {}"
      # It is asked whether it is connected, and is not started again when it is not.
      grep -q "command: \[/usr/local/bin/dcimsum, status\]" /tmp/gateway
      if grep -qE "(liveness|startup)Probe:|containerPort" /tmp/gateway; then echo "a gateway has the probes of a server" >&2; exit 1; fi
      for one in publicUrl=https://dcim.example.com "trustedProxies={10.0.0.1}" secretKey.existingSecret=k secretKey.value=k database.existingSecret=d \
        database.value=postgres://db/dcimsum database.cloudnativepg.enabled=true service.type=NodePort ingress.enabled=true httpRoute.enabled=true \
        serviceMonitor.enabled=true prometheusRule.enabled=true grafanaDashboard.enabled=true "networkPolicy.from[0].ipBlock.cidr=10.0.0.0/8"; do
        name=${one%%=*}
        # shellcheck disable=SC2086
        refused "and ${name%%\[*} is for the server" $gateway --set "$one"
      done
      # shellcheck disable=SC2086
      refused "in gateway.persistence" $gateway --set persistence.size=20Gi
      # shellcheck disable=SC2086
      refused "at http://" $gateway --set gateway.server=http://dcim.example.com
      # shellcheck disable=SC2086
      refused "more than 8" $gateway --set replicas=9
      # shellcheck disable=SC2086
      refused "gateway.allow" $gateway --set "gateway.allow={plant}"
      refused "in gateway.server" --set gateway.enabled=true
      refused "the token that dcimsum made" --set gateway.enabled=true,gateway.server=https://dcim.example.com
      refused "not the whole token" --set gateway.enabled=true,gateway.server=https://dcim.example.com,gateway.token.value=${token%0}
      # A token with a letter missing may be one that is in use, and is not repeated.
      if grep -q "${token%0}" /tmp/err; then echo "a token is in what helm says" >&2; exit 1; fi
      refused "gateway.enabled is false" --set gateway.server=https://dcim.example.com
      # The token of a file, with the end of its line, is the token.
      echo "$token" >/tmp/token
      helm template dcimsum-gateway "$chart" --set gateway.enabled=true,gateway.server=https://dcim.example.com --set-file gateway.token.value=/tmp/token 2>/dev/null | grep -qx "  token: \"$token\""
      # Gateways that are not connected do not keep a node from being emptied, where Kubernetes knows how to say so.
      # shellcheck disable=SC2086
      helm template dcimsum-gateway "$chart" $gateway --set replicas=2 --kube-version 1.27.0 2>/dev/null | grep -q "^  unhealthyPodEvictionPolicy: AlwaysAllow"
      # Another token in the values is another pod.
      for t in "$token" "${token%0}1"; do
        helm template dcimsum-gateway "$chart" --set "gateway.enabled=true,gateway.server=https://dcim.example.com,gateway.token.value=$t" 2>/dev/null | grep checksum/token
      done >/tmp/sums
      [ "$(sort -u /tmp/sums | wc -l)" = 2 ]
      refused "httpRoute.parentRefs" --set httpRoute.enabled=true
      refused "needs publicUrl" --set "httpRoute.enabled=true,httpRoute.parentRefs[0].name=gateway"
      # shellcheck disable=SC2086
      refused "names itself" $made --set database.cloudnativepg.spec.bootstrap.initdb.secret.name=mine
      # One that begins otherwise than with an empty database has no initdb, and the same names.
      # shellcheck disable=SC2086
      helm template dcimsum "$chart" $made --set database.cloudnativepg.spec.bootstrap.recovery.source=old,database.cloudnativepg.spec.bootstrap.recovery.owner=me >/tmp/cluster 2>/dev/null
      if grep -q initdb /tmp/cluster; then exit 1; fi
      grep -A3 "^    recovery:" /tmp/cluster | tr -d " \n" | grep -q "^recovery:database:dcimsumowner:mesource:old$"
      # shellcheck disable=SC2086
      helm template dcimsum "$chart" $made --set database.cloudnativepg.spec=null >/dev/null 2>&1
      # The operator takes no name that is longer than 50 letters.
      long=$(printf "%050d" 0 | tr 0 a)
      # shellcheck disable=SC2086
      name=$(helm template "$long" "$chart" $made | sed -n "/^kind: Cluster/,/^  labels/s/^  name: //p")
      [ "${#name}" -le 50 ] && [ "${name%-db}" != "$name" ]
      # The packed chart stands alone: the file and not a link to one, and nothing of the checks.
      quiet helm package "$chart" --version 9.8.7 --app-version 9.8.7 --destination /tmp >/dev/null
      mkdir /tmp/packed && tar -xzf /tmp/dcimsum-9.8.7.tgz -C /tmp/packed
      cmp deploy/grafana/dcimsum.json /tmp/packed/dcimsum/files/dcimsum.json
      [ ! -L /tmp/packed/dcimsum/files/dcimsum.json ] && [ ! -e /tmp/packed/dcimsum/ci ]
      helm template dcimsum /tmp/dcimsum-9.8.7.tgz | grep -q "image: ghcr.io/kanggu12/dcimsum:9.8.7"
      tar -c -C /out .
    ' | tar -x -C "$work/$helm"
done

# All of them make the same of it, but for the empty lines between the parts.
for helm in $helms; do diff -rB "$work/${helms%% *}" "$work/$helm"; done

# The server is one unless more are asked for, and none of them gets a token for Kubernetes. The
# probes do not ask the address that fails on a nearly full volume, and the one that has the pod
# started again does not ask for a database elsewhere.
for f in "$work/${helms%% *}"/*.yaml; do
  replicas=1 asked=3
  case $(basename "$f") in
    several.yaml) replicas=3 asked=2 ;;
    operators.yaml) replicas=2 asked=2 ;;
    elsewhere.yaml) asked=2 ;;
    gateway.yaml) replicas=2 asked=0 ;;
  esac
  [ "$(grep -c "^  replicas: $replicas\$" "$f")" = 1 ]
  [ "$(grep -c 'path: /api/v1/info$' "$f")" = "$asked" ]
  [ "$(grep -c 'automountServiceAccountToken: true' "$f")" = 0 ]
  if grep -q 'path: /api/v1/health' "$f"; then echo "chart: a probe asks /api/v1/health in $f" >&2; exit 1; fi
done
# Servers that a NetworkPolicy keeps others from come to each other all the same.
sed -n '/^kind: NetworkPolicy/,/^---/p' "$work/${helms%% *}/several.yaml" | grep -A3 '^        - podSelector:' | grep -q 'app.kubernetes.io/instance: dcimsum'

for version in $kubernetes; do
  echo "chart: Kubernetes $version" >&2
  for f in "$work/${helms%% *}"/*.yaml; do
    # The schemas are fetched each time. One that does not come is asked for again; what is said of the file itself is not.
    for left in 3 2 1 0; do
      docker run --rm -i --security-opt no-new-privileges ghcr.io/yannh/kubeconform:v0.8.0 \
        -strict -summary -kubernetes-version "$version" -schema-location default \
        -schema-location "https://raw.githubusercontent.com/datreeio/CRDs-catalog/$crds/{{.Group}}/{{.ResourceKind}}_{{.ResourceAPIVersion}}.json" \
        <"$f" >"$work/said" 2>&1 && break
      cat "$work/said" >&2
      if [ "$left" = 0 ] || ! grep -q "failed downloading schema" "$work/said"; then exit 1; fi
      sleep 5
    done
    cat "$work/said"
  done
done
echo "chart: passed" >&2
