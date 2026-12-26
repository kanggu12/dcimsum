# The dcimsum chart

[dcimsum](https://github.com/kanggu12/dcimsum) is a console for server rooms: where every device stands, what it
really is, and how it is doing. This chart runs it on Kubernetes 1.25 or newer, with Helm 3.14 or newer or Helm 4.

```sh
helm install dcimsum oci://ghcr.io/kanggu12/charts/dcimsum --version X.Y.Z
kubectl logs statefulset/dcimsum
```

The log has the link that sets dcimsum up. Without an Ingress, `kubectl port-forward service/dcimsum 8740:8740` makes
the link work from your machine as it is printed.

[Installing dcimsum](https://github.com/kanggu12/dcimsum/blob/main/docs/kubernetes.md) goes on from here: the
Ingress or the Gateway, the key for the stored passwords, Prometheus, updates, backups and removal.

## One server or several

By default the chart runs one server, with its data in SQLite, a file on one volume that one server has open. When the
pod ends, Kubernetes starts it again on the same volume, and dcimsum does not answer until it has.

With the data in PostgreSQL, MySQL or MariaDB there can be more. All of them work at once, and the others go on when one
is gone:

```yaml
replicas: 3
database:
  existingSecret: dcimsum-database
secretKey:
  existingSecret: dcimsum-key
```

[The guide](https://github.com/kanggu12/dcimsum/blob/main/docs/kubernetes.md#one-server-or-several) makes the two
Secrets. With the [CloudNativePG](https://cloudnative-pg.io) operator the chart has the database made too, and needs no
address:

```yaml
replicas: 3
database:
  cloudnativepg:
    enabled: true
secretKey:
  existingSecret: dcimsum-key
```

## A gateway

A [gateway](https://github.com/kanggu12/dcimsum/blob/main/docs/gateways.md) lets a dcimsum elsewhere reach the devices of
the network that this cluster is in. It connects out to the server, and nothing connects to it. Add it under **Access**,
**Gateways** there, and put its token into the file `gateway.token`:

```sh
kubectl create secret generic dcimsum-gateway --from-file=token=gateway.token
helm install dcimsum-gateway oci://ghcr.io/kanggu12/charts/dcimsum --version X.Y.Z --set gateway.enabled=true \
  --set gateway.server=https://dcim.example.com --set 'gateway.allow={10.40.0.0/16}' \
  --set gateway.token.existingSecret=dcimsum-gateway
```

The release is the gateway alone, without a server, a Service or a database, and refuses the values that are for those.
[A gateway in a cluster](https://github.com/kanggu12/dcimsum/blob/main/docs/kubernetes.md#a-gateway-in-a-cluster) goes on
from here.

## Who may connect

`networkPolicy.enabled` lets others come to port 8740 of the pods and to nothing else, in a cluster whose network keeps
such policies. `networkPolicy.from` says who, and has to name the Ingress controller or the Gateway in front:

```yaml
networkPolicy:
  enabled: true
  from:
    - namespaceSelector:
        matchLabels:
          kubernetes.io/metadata.name: ingress-nginx
```

With the ServiceMonitor, `from` has to name the namespace of Prometheus as well.

## Values

| Value | Default | What it sets |
|:---|:---|:---|
| `replicas` | `1` | How many servers. More than one takes a database below and a `secretKey`. |
| `image.repository` | `ghcr.io/kanggu12/dcimsum` | The image. |
| `image.tag` | | The release; empty is the one the chart came with. |
| `image.digest` | | `sha256:...` of the image, which wins over the tag. |
| `image.pullPolicy` | `IfNotPresent` | When the image is pulled. |
| `imagePullSecrets` | `[]` | For a registry that asks for a sign-in. |
| `nameOverride` | | In place of `dcimsum` in the names and labels. |
| `fullnameOverride` | | The whole name of everything the chart makes. |
| `publicUrl` | | The address people open. Empty is the first host of the Ingress. An HTTPRoute takes its name from here. A path, as in `https://example.com/dcim`, is that of the Ingress and the HTTPRoute too. |
| `trustedProxies` | `[]` | Addresses or networks of the proxies in front, such as those of the Ingress controller's pods or the Gateway's. |
| `timeZone` | | The time zone of the times in the log; UTC when empty. |
| `secretKey.existingSecret` | | A Secret with the key that stored passwords are sealed with. |
| `secretKey.key` | `secret-key` | The key in that Secret. |
| `secretKey.value` | | The key itself, for which the chart makes a Secret. With neither, dcimsum makes a key and keeps it in the volume. |
| `database.existingSecret` | | A Secret with the address of a PostgreSQL, MySQL or MariaDB database, such as `postgres://dcimsum:PASSWORD@db.example.com/dcimsum`. |
| `database.key` | `database-url` | The key in that Secret. |
| `database.value` | | The address itself, for which the chart makes a Secret. With neither, and no database made as below, the data is in SQLite in the volume. |
| `database.cloudnativepg.enabled` | `false` | Have the CloudNativePG operator make a PostgreSQL for dcimsum. `helm uninstall` leaves it. |
| `database.cloudnativepg.instances` | `2` | How many instances it has, of which one takes over when the first is gone. |
| `database.cloudnativepg.storage.size` | `10Gi` | The size of the volume of each. |
| `database.cloudnativepg.storage.storageClass` | | Empty is the cluster's default. |
| `database.cloudnativepg.spec` | `{}` | Anything else of the operator's Cluster, such as `imageName`, `resources` or `backup`. |
| `extraEnv` | `[]` | More variables, as in a pod: every [setting](https://github.com/kanggu12/dcimsum/blob/main/docs/running.md#settings) has one. |
| `extraArgs` | `[]` | More flags of `dcimsum serve`, or of `dcimsum gateway`. |
| `extraVolumes` | `[]` | More volumes of the pod. |
| `extraVolumeMounts` | `[]` | Where they are in the container. |
| `persistence.enabled` | `true` | Off, the data goes with the pod. |
| `persistence.existingClaim` | | A volume claim that is there already. |
| `persistence.size` | `10Gi` | The size of the volume. |
| `persistence.storageClass` | | Empty is the cluster's default, `-` none. |
| `persistence.accessModes` | `[ReadWriteOnce]` | How the volume is mounted. |
| `persistence.annotations` | `{}` | Annotations of the claim. |
| `service.type` | `ClusterIP` | `ClusterIP`, `NodePort` or `LoadBalancer`. |
| `service.port` | `8740` | The port of the Service. |
| `service.nodePort` | | The port on the nodes; Kubernetes chooses one when it is empty. |
| `service.annotations` | `{}` | Annotations of the Service. |
| `ingress.enabled` | `false` | Make an Ingress. |
| `ingress.className` | | The class of the controller. |
| `ingress.annotations` | `{}` | Annotations for the controller. |
| `ingress.hosts` | `[]` | The names it answers to. |
| `ingress.tls` | `[]` | The certificates, as in an Ingress. |
| `httpRoute.enabled` | `false` | Make an HTTPRoute of the Gateway API, which needs `publicUrl`. |
| `httpRoute.parentRefs` | `[]` | The Gateway, as in an HTTPRoute: `name`, and `namespace` and `sectionName` where they are needed. |
| `httpRoute.hostnames` | `[]` | All the names it answers to, when that of `publicUrl` is not the only one. |
| `httpRoute.annotations` | `{}` | Annotations of the route. |
| `httpRoute.requestTimeout` | `0s` | How long the Gateway lets a request take. `0s` is without end, for the events an open page listens to; empty leaves it to the Gateway. |
| `networkPolicy.enabled` | `false` | Make a NetworkPolicy that lets others come to port 8740 of the pods alone, and to a gateway not at all. Where the pods go stays open. |
| `networkPolicy.from` | `[]` | Who may come there, as in a NetworkPolicy; empty is everyone. |
| `serviceMonitor.enabled` | `false` | Make a ServiceMonitor for the Prometheus Operator. |
| `serviceMonitor.tokenSecret.name` | | The Secret with an API token of the role viewer. |
| `serviceMonitor.tokenSecret.key` | `token` | The key in that Secret. |
| `serviceMonitor.interval` | `1m` | How often Prometheus asks. |
| `serviceMonitor.scrapeTimeout` | | How long it waits. |
| `serviceMonitor.labels` | `{}` | Labels the operator picks its monitors by. |
| `serviceMonitor.relabelings` | `[]` | Changes of the target's labels. |
| `serviceMonitor.metricRelabelings` | `[]` | Changes of the metrics' labels. |
| `prometheusRule.enabled` | `false` | Alert when dcimsum is silent, reads nothing or cannot send its alerts, and when a rack draws more than its limit. |
| `prometheusRule.noReadingSeconds` | `3600` | How long no device may have been read before it alerts. |
| `prometheusRule.labels` | `{}` | Labels the operator picks its rules by. |
| `grafanaDashboard.enabled` | `false` | Make a ConfigMap with the Grafana dashboard. |
| `grafanaDashboard.labels` | `grafana_dashboard: "1"` | The label that Grafana's sidecar looks for. |
| `grafanaDashboard.annotations` | `{}` | Such as `grafana_folder`. |
| `gateway.enabled` | `false` | Run a gateway in place of the server, as above. |
| `gateway.server` | | The address that people open dcimsum at. Of several, with commas between, the next is tried when one does not answer. |
| `gateway.insecure` | `false` | Take a server at `http://`. |
| `gateway.allow` | `[]` | The networks it goes to, and no others. Empty is every private one, among them the pods and the Services of the cluster. |
| `gateway.token.existingSecret` | | A Secret with the token that dcimsum made for the gateway. |
| `gateway.token.key` | `token` | The key in that Secret. |
| `gateway.token.value` | | The token itself, for which the chart makes a Secret. |
| `gateway.ca.existingConfigMap` | | A ConfigMap with the certificate of the authority that signed the server's, where that is a private one. |
| `gateway.ca.key` | `ca.crt` | The key in that ConfigMap. |
| `gateway.persistence.enabled` | `false` | Keep what it reads while the line is cut on a volume, where it outlives the pod. |
| `gateway.persistence.size` | `1Gi` | The size of the volume. |
| `gateway.persistence.storageClass` | | Empty is the cluster's default, `-` none. |
| `serviceAccount.create` | `true` | Make a service account. It gets no token: dcimsum asks Kubernetes for nothing about itself. |
| `serviceAccount.name` | | Its name. |
| `serviceAccount.annotations` | `{}` | Annotations of it. |
| `resources` | 50m and 128Mi requested | The processor and memory of the pod. |
| `podAnnotations` | `{}` | Annotations of the pod. |
| `podLabels` | `{}` | Labels of the pod. |
| `nodeSelector` | `{}` | The nodes it may run on, such as those that reach the management network. |
| `tolerations` | `[]` | The taints it may run in spite of. |
| `affinity` | `{}` | Where it runs rather than elsewhere. Empty, several replicas go to nodes of their own where they can. |
| `podSecurityContext` | user, group and volume group 65532, the runtime's seccomp profile | The rights of the pod. |
| `securityContext` | no capabilities, a read-only file system | The rights of the container. |

A value that the chart does not know is refused.
