# dcimsum on Kubernetes

The Helm chart runs dcimsum on Kubernetes 1.25 or newer, with Helm 3.14 or newer or Helm 4:

```sh
helm install dcimsum oci://ghcr.io/kanggu12/charts/dcimsum --version X.Y.Z
kubectl rollout status statefulset/dcimsum
kubectl logs statefulset/dcimsum
```

The log has the link that sets dcimsum up. `kubectl port-forward service/dcimsum 8740:8740` makes it work from your
machine as it is printed, when there is no Ingress.

- [One server or several](#one-server-or-several)
- [The values that matter](#the-values-that-matter)
- [Metrics](#metrics)
- [Update](#update)
- [Backup and restore in a cluster](#backup-and-restore-in-a-cluster)
- [From the volume to a database in a cluster](#from-the-volume-to-a-database-in-a-cluster)
- [Removal](#removal)
- [A gateway in a cluster](#a-gateway-in-a-cluster)
- [Without the chart](#without-the-chart)

## One server or several

Without a database of its own, dcimsum runs as one copy: the data is a file on one volume that one server has open. When
the pod ends or its node fails, Kubernetes starts it again, on another node if need be and on the same volume, and
dcimsum does not answer until it has. Two things decide how long that takes. The volume has to be one that other nodes
can attach. And a node that has only stopped answering may still run the pod, so Kubernetes starts no other until the
node is back, or until someone says that it is off, with `kubectl delete node NODE` or `kubectl taint node NODE
node.kubernetes.io/out-of-service=nodeshutdown:NoExecute`.

With the data in [PostgreSQL, MySQL or MariaDB](running.md#the-database) there can be [several
servers](running.md#several-servers), which all work at once, on nodes of their own where there are enough:

```yaml
# values.yaml
replicas: 3
database:
  existingSecret: dcimsum-database
secretKey:
  existingSecret: dcimsum-key
```

```sh
kubectl create secret generic dcimsum-database --from-literal=database-url='postgres://dcimsum:PASSWORD@db.example.com/dcimsum'
kubectl create secret generic dcimsum-key --from-literal=secret-key="$(openssl rand -base64 32)"
```

With the [CloudNativePG](https://cloudnative-pg.io) operator in the cluster, the chart has the database made as well, as
a PostgreSQL of three instances, of which another takes over when the first is gone, with every change on two of them
before it is confirmed:

```yaml
# values.yaml
replicas: 3
database:
  cloudnativepg:
    enabled: true
    instances: 3
    storage:
      size: 20Gi
secretKey:
  existingSecret: dcimsum-key
```

`database.cloudnativepg.spec` takes the rest of the operator's `Cluster`, such as `backup`, `resources` or `imageName`.
For a cluster of the operator that you have already, name its Secret instead: `existingSecret: CLUSTER-app` and
`key: uri`.

The Service leads to all pods that are ready. The Settings page shows them and which one leads, and so does
`dcimsum servers` on a machine that is [signed in](sign-in.md). The pods talk to each other at port 8740, which a
NetworkPolicy of yours has to let through; that of the chart does.

## The values that matter

```yaml
# values.yaml
secretKey:
  existingSecret: dcimsum-key
persistence:
  size: 20Gi
ingress:
  enabled: true
  className: traefik
  hosts: [dcim.example.com]
  tls:
    - secretName: dcim-example-com-tls
      hosts: [dcim.example.com]
# The network the pods of the Ingress controller are in.
trustedProxies: [10.244.0.0/16]
```

```sh
kubectl create secret generic dcimsum-key --from-literal=secret-key="$(openssl rand -base64 32)"
helm install dcimsum oci://ghcr.io/kanggu12/charts/dcimsum --version X.Y.Z -f values.yaml
```

- **The key for the stored passwords.** Without `secretKey`, dcimsum makes a key and keeps it in the volume, beside the
  database. In a Secret it is apart from the volume and from its backups. Decide before the first start: later the
  Secret has to hold the key that is in use. Keep a copy of it, since no backup has it.
- **The Ingress.** The address that people open is taken from the first host; `publicUrl` sets another, also for a
  route of your own that leads to the Service. dcimsum takes files of up to 64 MiB, and a controller may allow less:
  with ingress-nginx, `nginx.ingress.kubernetes.io/proxy-body-size: 64m` goes in `ingress.annotations`.
- **The way to the devices.** dcimsum reaches them from its pod. `nodeSelector` keeps it on the nodes that have a way
  to the management network, and the devices see the node's address.
- **The Gateway API**, in place of an Ingress: `httpRoute.enabled` makes a route of the Gateway named in
  `httpRoute.parentRefs`, for the name in `publicUrl`. The certificate is in the Gateway. It is made for Gateway API 1.2
  and newer; an older one does not know the timeout in the route, which `httpRoute.requestTimeout: ""` leaves out.
- **The database.** `database.existingSecret` names a Secret with the address under the key `database-url`, and
  `database.cloudnativepg` has one made. The volume then has the backups.
- **Who may connect.** `networkPolicy.enabled` lets others come to port 8740 of the pods alone, and `networkPolicy.from`
  only those that it names: the Ingress controller or the Gateway, and Prometheus when it reads the metrics. Where the
  pods go stays open, as the devices are in networks of their own.
- **Any other setting** goes in `extraEnv`, as `DCIMSUM_LOG_FORMAT`, `HTTPS_PROXY` or `SSL_CERT_FILE`.

[The chart's README](../deploy/helm/dcimsum/README.md) lists every value. The probes ask `/api/v1/info`, which answers
as long as the server works. While a database elsewhere is away the pod is not ready, and it is not started
again: the server goes on when the database is back. A monitor outside the cluster asks `/api/v1/health` instead. With
the data in the volume, that also answers 503 when the volume is nearly full, with less than 32 MiB left, which no
restart would mend.

## Metrics

With the Prometheus Operator, make an API token with the role viewer on the Account page, put it in a Secret and turn
on what you use:

```sh
kubectl create secret generic dcimsum-metrics --from-literal=token=dcs_...
```

```yaml
serviceMonitor:
  enabled: true
  tokenSecret:
    name: dcimsum-metrics
  # The label your operator picks its monitors by.
  labels:
    release: kube-prometheus-stack
prometheusRule:
  enabled: true
  labels:
    release: kube-prometheus-stack
grafanaDashboard:
  enabled: true
```

The rules alert when dcimsum gives no metrics, when it reads no device any more, when its own alerts do not get
through, and when a rack draws more than its power limit. The dashboard is a ConfigMap that Grafana's sidecar loads.

## Update

```sh
kubectl exec dcimsum-0 -- /usr/local/bin/dcimsum backup
helm upgrade dcimsum oci://ghcr.io/kanggu12/charts/dcimsum --version X.Y.Z -f values.yaml
```

The new version brings the database up to date when it starts, and an older one does not open it after that. To go
back, `helm rollback` alone is not enough: put the backup back as well, as below.

Kubernetes does not let an upgrade change the size of the volume. With a storage class that can grow its volumes, the
claim is changed, the StatefulSet removed without its pod, and the upgrade makes it again:

```sh
kubectl patch pvc data-dcimsum-0 --patch '{"spec":{"resources":{"requests":{"storage":"40Gi"}}}}'
kubectl delete statefulset dcimsum --cascade=orphan
helm upgrade dcimsum oci://ghcr.io/kanggu12/charts/dcimsum --version X.Y.Z -f values.yaml --set persistence.size=40Gi
```

## Backup and restore in a cluster

The daily backups are in the volume, so copy them out of it, through the API. The token is one of an admin:

```sh
curl -fsS -H "Authorization: Bearer $DCIMSUM_TOKEN" https://dcim.example.com/api/v1/backups
curl -fsS -H "Authorization: Bearer $DCIMSUM_TOKEN" -O https://dcim.example.com/api/v1/backups/dcimsum-auto-20261218-180000.db
```

To put one back, stop the server and let a pod do it that has the same volume:

```yaml
# restore.yaml
apiVersion: v1
kind: Pod
metadata:
  name: dcimsum-restore
spec:
  restartPolicy: Never
  enableServiceLinks: false
  automountServiceAccountToken: false
  securityContext:
    runAsNonRoot: true
    runAsUser: 65532
    runAsGroup: 65532
    fsGroup: 65532
    seccompProfile:
      type: RuntimeDefault
  containers:
    - name: restore
      image: ghcr.io/kanggu12/dcimsum:X.Y.Z
      args: [restore, dcimsum-auto-20261218-180000.db]
      env:
        # The key in the Secret of your values, if there is one: restore says whether it opens the passwords.
        - name: DCIMSUM_SECRET_KEY
          valueFrom:
            secretKeyRef:
              name: dcimsum-key
              key: secret-key
              optional: true
        # And the Secret with the database's address: of CloudNativePG, dcimsum-db-app and its key uri.
        - name: DCIMSUM_DATABASE_URL
          valueFrom:
            secretKeyRef:
              name: dcimsum-database
              key: database-url
              optional: true
      securityContext:
        allowPrivilegeEscalation: false
        capabilities:
          drop: [ALL]
      volumeMounts:
        - name: data
          mountPath: /data
  volumes:
    - name: data
      persistentVolumeClaim:
        claimName: data-dcimsum-0
```

```sh
kubectl scale statefulset/dcimsum --replicas=0
kubectl wait --for=delete pod -l app.kubernetes.io/instance=dcimsum --timeout=2m
kubectl apply -f restore.yaml
kubectl wait --for=jsonpath='{.status.phase}'=Succeeded pod/dcimsum-restore --timeout=5m
kubectl logs dcimsum-restore
kubectl delete pod dcimsum-restore
kubectl scale statefulset/dcimsum --replicas=1
```

With several replicas, each volume has the backups that were made while its server led, and `--replicas` at the end is
their number. A copy that is not in the volume is put there first, with the server stopped. dcimsum's own image has no
`tar`, which `kubectl cp` needs, so the same pod does it with `image: busybox` and `command: [sleep, "3600"]` in place
of `args`: `kubectl cp dcimsum-auto-20261218-180000.db dcimsum-restore:/data/backups/`, and then the pod is deleted.
[Backup and restore](running.md#backup-and-restore) says what `restore` does and what it leaves alone.

## From the volume to a database in a cluster

An installation that has its data in the volume moves to a database with a backup. Make one, and keep the name it
prints:

```sh
kubectl exec dcimsum-0 -- /usr/local/bin/dcimsum backup
```

Several replicas need the key that is in use in a Secret. When your values name none, it is in the volume: with the
server stopped, the pod above with `busybox` shows it with `kubectl exec dcimsum-restore -- cat /data/secret.key`, and
`kubectl create secret generic dcimsum-key --from-literal=secret-key=KEY` takes it.

Then upgrade with the database in your values. The server starts on the empty database and asks to be set up, which is
left alone: put the backup back as above, and everything is there again. The file in the volume is not used any more.

## Removal

```sh
helm uninstall dcimsum
kubectl delete pvc -l app.kubernetes.io/instance=dcimsum
```

The first command leaves the volumes and the Secrets you made, and an install of the same name finds the data again.
The second deletes the data, or the backups when the data is in a database. One that CloudNativePG made stays as well,
until `kubectl delete cluster dcimsum-db`. Helm 3 installs beside it without a change to it, so other values for
`database.cloudnativepg` go in with `kubectl edit cluster dcimsum-db` then.

## A gateway in a cluster

Where what there is in another network is a cluster, the [gateway](gateways.md) of that network runs in it. Add it under
**Access**, **Gateways**, and put its token into a file, `gateway.token`. The chart starts it, with the address of dcimsum
and the networks of the devices:

```sh
kubectl create secret generic dcimsum-gateway --from-file=token=gateway.token
helm install dcimsum-gateway oci://ghcr.io/kanggu12/charts/dcimsum --version X.Y.Z --set gateway.enabled=true \
  --set gateway.server=https://dcim.example.com --set 'gateway.allow={10.40.0.0/16}' \
  --set gateway.token.existingSecret=dcimsum-gateway
kubectl rollout status statefulset/dcimsum-gateway
```

The pod is ready once the gateway is connected. `kubectl logs statefulset/dcimsum-gateway` says which networks it goes to,
or [why there is no connection](gateways.md#when-it-does-not-connect). The release is the gateway alone: it connects out,
nothing connects to it, and so there is no Service. With more of it in a file:

```yaml
# gateway.yaml
replicas: 2
gateway:
  enabled: true
  server: https://dcim.example.com
  allow: [10.40.0.0/16]
  token:
    existingSecret: dcimsum-gateway
  ca:
    existingConfigMap: company-ca
nodeSelector:
  example.com/management-network: "true"
```

- **The networks.** Without `gateway.allow` it goes to every private one, and the pods and the Services of the cluster are
  in those.
- **Two of them.** With `replicas: 2`, [one goes on](gateways.md#two-for-one-place) when the other is gone. Each pod has the
  same name each time, by which the gateway's page knows it.
- **The way to the devices.** `nodeSelector` keeps it on the nodes that have one, and the devices see the node's address.
- **While the line is cut**, what it reads is in `/data`. That outlives a restart of the container, and with
  `gateway.persistence.enabled` a new pod as well, as after an update or on another node. For one that is there already,
  `kubectl delete statefulset dcimsum-gateway --cascade=orphan` goes before the upgrade that sets it: Kubernetes adds no
  volume to a StatefulSet.
- **A CA of the company** goes in a ConfigMap: `kubectl create configmap company-ca --from-file=ca.crt=company-ca.pem`. A
  proxy on the way out goes in `extraEnv`, as `HTTPS_PROXY`.
- **Another token** is read at the start: `kubectl rollout restart statefulset/dcimsum-gateway` after a change of the
  Secret.

The probe runs `dcimsum status` in the pod, which says whether it is connected. One that is not is an issue of dcimsum too,
and is not started again for that: it goes on with what it reads.

For a new release, after the server has it:

```sh
helm upgrade dcimsum-gateway oci://ghcr.io/kanggu12/charts/dcimsum --version X.Y.Z --reset-then-reuse-values
```

## Without the chart

Two things in a manifest of your own that are easy to miss. The pod needs `enableServiceLinks: false`: for a Service
named dcimsum, Kubernetes sets variables such as `DCIMSUM_PORT` in every pod, and dcimsum does not start with a
`DCIMSUM_` variable it does not know. And with a read-only root file system it needs an `emptyDir` at `/tmp`.

A gateway is one StatefulSet, with the Secret from above:

```yaml
# gateway.yaml
apiVersion: apps/v1
kind: StatefulSet
metadata:
  name: dcimsum-gateway
spec:
  serviceName: dcimsum-gateway
  replicas: 1
  selector:
    matchLabels:
      app: dcimsum-gateway
  template:
    metadata:
      labels:
        app: dcimsum-gateway
    spec:
      enableServiceLinks: false
      automountServiceAccountToken: false
      securityContext:
        runAsNonRoot: true
        runAsUser: 65532
        runAsGroup: 65532
        fsGroup: 65532
        seccompProfile:
          type: RuntimeDefault
      containers:
        - name: gateway
          image: ghcr.io/kanggu12/dcimsum:X.Y.Z
          args:
            - gateway
            - --server=https://dcim.example.com
            # The networks of the devices. Without this it goes to every private one, and the pods and the
            # Services of the cluster are in those.
            - --allow=10.40.0.0/16
          env:
            - name: DCIMSUM_GATEWAY_TOKEN
              valueFrom:
                secretKeyRef:
                  name: dcimsum-gateway
                  key: token
          readinessProbe:
            exec:
              command: [/usr/local/bin/dcimsum, status]
            initialDelaySeconds: 2
            periodSeconds: 30
            timeoutSeconds: 10
          securityContext:
            allowPrivilegeEscalation: false
            readOnlyRootFilesystem: true
            capabilities:
              drop: [ALL]
          volumeMounts:
            - name: data
              mountPath: /data
      volumes:
        - name: data
          emptyDir: {}
```

`kubectl set image statefulset/dcimsum-gateway gateway=ghcr.io/kanggu12/dcimsum:X.Y.Z` gives it a new release.
