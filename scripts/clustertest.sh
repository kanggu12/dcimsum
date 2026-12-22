#!/bin/sh
# Read real clusters with the readers of internal/clusters: a Slurm, a Prometheus with an alert that
# fires and the Alertmanager it tells, and a Kubernetes with the rights that docs/connections.md gives the
# token.
#
#   scripts/clustertest.sh                     all three
#   scripts/clustertest.sh slurm prometheus    these
#
# The Kubernetes is made by kind, which has to be on this machine with kubectl, under a name of its
# own and with a kubeconfig of its own. All that is started is removed after, also when a step fails.
# The tests themselves run through scripts/throwaway.sh. KEEP is a folder to write what the clusters
# answered to, for the recordings in internal/clusters/testdata.
set -eu
cd "$(dirname "$0")/.."
[ $# -gt 0 ] || set -- slurm prometheus kubernetes
p=dcimsum-clustertest-$$
tmp=$(mktemp -d)
made=
cleanup() {
  docker rm -f "$p-slurm" "$p-prometheus" "$p-alertmanager" >/dev/null 2>&1 || true
  [ -z "$made" ] || kind delete cluster --name "$p" --kubeconfig "$tmp/kubeconfig" >/dev/null 2>&1 || true
  docker network rm "$p" >/dev/null 2>&1 || true
  rm -rf "$tmp"
}
trap cleanup EXIT
trap 'exit 1' INT TERM
step() { echo "clustertest: $*" >&2; }
# live runs one of the tests on a network, with the names of what it reads in the environment.
live() {
  name=$1 net=$2
  shift 2
  NET=$net scripts/throwaway.sh env "$@" go test -tags lab -count=1 -v -run "^$name\$" ./internal/clusters >"$tmp/out" 2>&1 ||
    { cat "$tmp/out"; echo "clustertest: $name failed" >&2; exit 1; }
  grep -E '^ *(--- |ok)|lab_test' "$tmp/out" || true
}
# until_true waits for a command to work.
until_true() {
  i=0
  until "$@" >/dev/null 2>&1; do
    i=$((i + 1))
    [ "$i" -lt 90 ] || { echo "clustertest: waited 90 s for: $*" >&2; exit 1; }
    sleep 1
  done
}

slurm() {
  step "a Slurm of four nodes"
  docker build -q -t dcimsum-lab-slurm lab/slurm >/dev/null
  docker run -d --name "$p-slurm" --hostname slurm --network "$p" dcimsum-lab-slurm >/dev/null
  # Called by until_true, which shellcheck does not follow.
  # shellcheck disable=SC2317,SC2329
  healthy() { [ "$(docker inspect -f '{{.State.Health.Status}}' "$p-slurm")" = healthy ] && docker logs "$p-slurm" 2>&1 | grep -q 'Server listening'; }
  until_true healthy
  live TestLabSlurm "$p" DCIMSUM_LAB_SLURM="$p-slurm"
  step "a Slurm node taken out of work and put back"
  live TestLabSlurmDrain "$p" DCIMSUM_LAB_SLURM="$p-slurm"
}

prometheus() {
  step "a Prometheus with an alert that fires, and an Alertmanager"
  # The files go in with the containers' own command: nothing of this machine is mounted.
  docker run -d --name "$p-alertmanager" --network "$p" prom/alertmanager:v0.28.0 >/dev/null
  # shellcheck disable=SC2016 # $labels is for Prometheus to fill in.
  docker run -d --name "$p-prometheus" --network "$p" --entrypoint sh prom/prometheus:v3.1.0 -c '
cat >/tmp/prometheus.yml <<YAML
global: {scrape_interval: 1s, evaluation_interval: 1s}
rule_files: [/tmp/rules.yml]
alerting: {alertmanagers: [{static_configs: [{targets: ["'"$p-alertmanager"':9093"]}]}]}
scrape_configs:
  - job_name: node
    static_configs: [{targets: ["cn001.example.net:9100", "198.51.100.12:9100"]}]
  - job_name: prometheus
    static_configs: [{targets: ["localhost:9090"]}]
YAML
cat >/tmp/rules.yml <<"YAML"
groups:
  - name: machines
    rules:
      - alert: HostDown
        expr: up{job="node"} == 0
        for: 2s
        labels: {severity: page}
        annotations: {summary: "{{ $labels.instance }} does not answer"}
      - alert: Watchdog
        expr: vector(1)
        labels: {severity: none}
      - alert: NotYet
        expr: up{job="node"} == 0
        for: 1h
YAML
cat >/tmp/web.yml <<"YAML"
basic_auth_users:
  # The password is lab-prometheus.
  reader: $2b$10$ILt7lIs/vDV4cnAgXff.ruXzLKKWzsXW9UMyRhxlVQGTmMm2329Fu
YAML
exec prometheus --config.file=/tmp/prometheus.yml --storage.tsdb.path=/tmp/data --web.config.file=/tmp/web.yml' >/dev/null
  live TestLabPrometheus "$p" DCIMSUM_LAB_PROMETHEUS="http://$p-prometheus:9090" DCIMSUM_LAB_ALERTMANAGER="http://$p-alertmanager:9093"
}

# drain_it takes the second worker out of work and puts it back, with the rights of the docs for it: a
# pod that no controller manages stops it until it is gone, and a disruption budget holds one of two
# pods of a Deployment until it is gone. What it makes is gone after, and the worker takes pods again.
drain_it() {
  step "a Kubernetes node taken out of work and put back"
  w="$p-worker2"
  on_worker='"spec":{"nodeSelector":{"kubernetes.io/hostname":"'"$w"'"},"terminationGracePeriodSeconds":1}'
  kubectl run alone --image=registry.k8s.io/pause:3.10 --overrides='{"apiVersion":"v1",'"$on_worker"'}' >/dev/null
  kubectl create deployment web --image=registry.k8s.io/pause:3.10 --replicas=2 >/dev/null
  kubectl patch deployment web -p '{"spec":{"template":{'"$on_worker"'}}}' >/dev/null
  kubectl create poddisruptionbudget web --selector=app=web --min-available=1 >/dev/null
  kubectl rollout status deployment/web --timeout=120s >/dev/null
  kubectl wait --for=condition=Ready pod/alone --timeout=120s >/dev/null
  drain_phase() {
    live TestLabKubernetesDrain kind DCIMSUM_LAB_KUBERNETES="https://$p-control-plane:6443" DCIMSUM_LAB_CA="$(secret 'ca\.crt')" \
      DCIMSUM_LAB_TOKEN="$(secret token | base64 -d)" DCIMSUM_LAB_PREFIX="$p" DCIMSUM_LAB_DRAIN="$1"
  }
  drain_phase 0
  awk '/^# dcimsum-drainer.yaml$/ { on = 1 } /^```$/ { on = 0 } on' docs/connections.md | kubectl apply -f - >/dev/null
  drain_phase 1
  kubectl delete pod alone --wait=true >/dev/null
  drain_phase 2
  kubectl delete poddisruptionbudget web >/dev/null
  drain_phase 3
  kubectl delete deployment web --wait=true >/dev/null
}

kubernetes() {
  step "a Kubernetes of three nodes, by kind"
  made=1
  printf 'kind: Cluster\napiVersion: kind.x-k8s.io/v1alpha4\nnodes: [{role: control-plane}, {role: worker}, {role: worker}]\n' >"$tmp/kind.yaml"
  export KUBECONFIG="$tmp/kubeconfig"
  kind create cluster --name "$p" --config "$tmp/kind.yaml" --wait 120s -q
  # kind waits for the control plane alone; a busy machine has the workers ready some seconds later.
  kubectl wait --for=condition=Ready nodes --all --timeout=180s >/dev/null
  # The rights of the docs, as they are there.
  awk '/^# dcimsum-reader.yaml$/ { on = 1 } /^```$/ { on = 0 } on' docs/connections.md | kubectl apply -f - >/dev/null
  secret() { kubectl -n kube-system get secret dcimsum-reader -o jsonpath="{.data.$1}"; }
  # shellcheck disable=SC2317,SC2329
  token_there() { [ -n "$(secret token)" ]; }
  until_true token_there
  kubectl cordon "$p-worker" >/dev/null
  kubectl taint node "$p-worker" example.net/gpu=broken:NoExecute >/dev/null
  # A token that may do nothing, for the refusal.
  nothing=$(kubectl -n default create token default)
  read_it() {
    live TestLabKubernetes kind DCIMSUM_LAB_KUBERNETES="https://$p-control-plane:6443" DCIMSUM_LAB_CA="$(secret 'ca\.crt')" \
      DCIMSUM_LAB_TOKEN="$(secret token | base64 -d)" DCIMSUM_LAB_NO_RIGHTS="$nothing" DCIMSUM_LAB_PREFIX="$p" DCIMSUM_LAB_PHASE="$1"
  }
  read_it 1
  drain_it
  step "the kubelet of a worker stops"
  docker exec "$p-worker2" systemctl stop kubelet
  kubectl wait --for=condition=Ready=Unknown "node/$p-worker2" --timeout=120s >/dev/null
  read_it 2
  if [ -n "${KEEP-}" ]; then
    t=$(secret token | base64 -d)
    s=$(kubectl config view --minify -o jsonpath='{.clusters[0].cluster.server}')
    curl -fsSk -H "Authorization: Bearer $t" "$s/api/v1/nodes?limit=250" >"$KEEP/nodes.json"
    curl -fsSk -H "Authorization: Bearer $t" "$s/version" >"$KEEP/version.json"
    curl -fsSk -H "Authorization: Bearer $t" -H 'Accept: application/json;as=Table;v=v1;g=meta.k8s.io' "$s/api/v1/pods?limit=2000&includeObject=None" >"$KEEP/pods.json"
    curl -sSk "$s/api/v1/nodes" >"$KEEP/unauthorized.json"
    curl -sSk -H "Authorization: Bearer $nothing" "$s/api/v1/nodes" >"$KEEP/forbidden.json"
  fi
}

docker network create "$p" >/dev/null
for part; do
  case "$part" in
    slurm | prometheus | kubernetes) "$part" ;;
    *) echo "usage: scripts/clustertest.sh [slurm] [prometheus] [kubernetes]" >&2; exit 2 ;;
  esac
done
step "passed"
