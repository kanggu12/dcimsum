# Installing dcimsum

dcimsum is one binary with its database and web pages built in. It runs on Linux, on x64 and arm64, and as a container
image. Each release on GitHub carries an archive for each processor, an install script and a checksums file; the image
is `ghcr.io/kanggu12/dcimsum`. The data can also be in PostgreSQL, MySQL or MariaDB, and then a second server can
stand by.

- [With the install script](#with-the-install-script)
- [From an archive](#from-an-archive)
- [Container](#container)
- [Docker Compose](#docker-compose)
- [The image from the source](#the-image-from-the-source)
- [Kubernetes](#kubernetes)
- [As a systemd service](#as-a-systemd-service)
- [The first start](#the-first-start)
- [Setting it up](#setting-it-up)
- [Settings](#settings)
- [The database](#the-database)
- [A server that stands by](#a-server-that-stands-by)
- [Alerts](#alerts)
- [Clusters](#clusters)
- [Following a NetBox](#following-a-netbox)
- [Importing from openDCIM](#importing-from-opendcim)
- [Prometheus](#prometheus)
- [Graphical consoles](#graphical-consoles)
- [Switching PDU outlets](#switching-pdu-outlets)
- [MCP clients](#mcp-clients)
- [Behind a reverse proxy](#behind-a-reverse-proxy)
- [HTTPS without a proxy](#https-without-a-proxy)
- [Backup and restore](#backup-and-restore)
- [Upgrade](#upgrade)
- [Start over](#start-over)
- [Uninstall](#uninstall)

In the commands below, `X.Y.Z` is the release, such as `0.1.0`.

## With the install script

```sh
curl -fsSL https://github.com/kanggu12/dcimsum/releases/download/vX.Y.Z/dcimsum-X.Y.Z-linux-installer.sh | sh
```

The script downloads the archive for the processor, checks it against the release's checksums, and puts the binary in
`~/.local/bin`, or in `/usr/local/bin` when run as root. It replaces a dcimsum that is there only once the new one is
downloaded and checked, and leaves it as it was when the disk is full. It starts nothing: its last lines name the
commands that do. When the folder is not on the PATH, the script adds it for terminals opened from now on, in the
start-up files of the user's shell: `~/.profile` (and `~/.bash_profile` when there is one), with `~/.bashrc` for bash,
`~/.zshenv` and `~/.zprofile` for zsh, `~/.config/fish/conf.d/dcimsum.fish` for fish (in `$XDG_CONFIG_HOME` where that
is set), `~/.cshrc` or `~/.tcshrc` for csh. Each line starts with a `# dcimsum` line above it. In the terminal it ran in,
`export PATH="$HOME/.local/bin:$PATH"` does it (for csh the script prints it with setenv).

| Variable | What it sets |
|:---|:---|
| `DCIMSUM_VERSION` | The release to install, instead of the one the script came with. |
| `DCIMSUM_BIN_DIR` | The folder for the binary. |
| `DCIMSUM_NO_PATH` | `1` leaves the shells' start-up files as they are. |
| `DCIMSUM_BASE_URL` | Where to download from instead of GitHub: a mirror laid out as GitHub's releases are, `BASE/vX.Y.Z/dcimsum-X.Y.Z-linux-x64.tar.gz`. |

```sh
curl -fsSL https://github.com/kanggu12/dcimsum/releases/download/vX.Y.Z/dcimsum-X.Y.Z-linux-installer.sh | DCIMSUM_BIN_DIR=/opt/dcimsum/bin sh
```

Then start it with `dcimsum serve` to try it, and open the link it prints ([the first start](#the-first-start)). To keep
it running, make it [a systemd service](#as-a-systemd-service).

## From an archive

Download the archive and the checksums file from the release, check one against the other, and put the binary where
you like:

```sh
sha256sum --check --ignore-missing dcimsum-X.Y.Z-checksums.txt
tar -xzf dcimsum-X.Y.Z-linux-x64.tar.gz
sudo install -m 0755 dcimsum-X.Y.Z-linux-x64/dcimsum /usr/local/bin/dcimsum
dcimsum version
```

The archive also holds the license, the third-party notices, the changelog and `dcimsum.service` for systemd. A signed
record says which commit and workflow built each file of a release, and the GitHub CLI checks a download against it:
`gh attestation verify dcimsum-X.Y.Z-linux-x64.tar.gz --repo kanggu12/dcimsum`.

## Container

```sh
docker run -d --name dcimsum -p 8740:8740 -v dcimsum-data:/data --restart unless-stopped ghcr.io/kanggu12/dcimsum:X.Y.Z
docker logs dcimsum
```

The image is for x64 and arm64. The server runs as user 65532, not root, with its data in the volume at `/data`; a new
volume gets that owner and mode 0700 from the image. A folder of the host used in its place is given to that user
first, with `sudo chown 65532:65532 FOLDER`. `latest` is the newest release. The settings below go in as
`-e DCIMSUM_...` variables. With `--read-only` the container also needs `--tmpfs /tmp`, for the temporary files of the
database.

The commands of the binary run in the container too, on a stopped server's volume as well:

```sh
docker run --rm -v dcimsum-data:/data --entrypoint /usr/local/bin/dcimsum ghcr.io/kanggu12/dcimsum:X.Y.Z backup --data /data
```

The image has a signed record as the archives do:
`gh attestation verify oci://ghcr.io/kanggu12/dcimsum:X.Y.Z --repo kanggu12/dcimsum`.

## Docker Compose

[compose.yaml](../compose.yaml) runs the image with its data in a volume, a read-only file system and no capabilities.
The file alone is enough:

```sh
curl -fsSLO https://raw.githubusercontent.com/kanggu12/dcimsum/vX.Y.Z/compose.yaml
docker compose up -d
docker compose logs dcimsum
```

What it passes on to dcimsum it takes from the shell or from a file named `.env` beside it:

```sh
DCIMSUM_VERSION=X.Y.Z
DCIMSUM_PUBLIC_URL=https://dcim.example.com
DCIMSUM_TRUSTED_PROXIES=192.0.2.10
```

`DCIMSUM_VERSION` is the release, `latest` when it is not set, `DCIMSUM_SECRET_KEY` the key for the stored passwords
and `DCIMSUM_DATABASE_URL` a [database](#the-database) of your own. Any other [setting](#settings) goes under
`environment` in the file. For a new release, change `DCIMSUM_VERSION` and run `docker compose pull` and
`docker compose up -d`. To put a backup back:

```sh
docker compose stop
docker compose run --rm dcimsum restore dcimsum-auto-20261218-180000.db
docker compose start
```

`docker compose down` removes the container and leaves the volume; with `--volumes` the data goes too.

[deploy/compose/postgres.yaml](../deploy/compose/postgres.yaml) runs dcimsum with a PostgreSQL beside it. It takes two
passwords from `.env`, and the key is one of them, so keep a copy of that file:

```sh
curl -fsSLO https://raw.githubusercontent.com/kanggu12/dcimsum/vX.Y.Z/deploy/compose/postgres.yaml
echo "DATABASE_PASSWORD=$(openssl rand -hex 24)" >> .env
echo "DCIMSUM_SECRET_KEY=$(openssl rand -base64 32)" >> .env
docker compose -f postgres.yaml up -d
docker compose -f postgres.yaml logs dcimsum
```

## The image from the source

The [Dockerfile](../Dockerfile) at the top of the repository builds the pages, the binary and the image. Docker is all
it needs:

```sh
git clone --branch vX.Y.Z --depth 1 https://github.com/kanggu12/dcimsum
cd dcimsum
docker build -t dcimsum --build-arg VERSION=vX.Y.Z .
```

`docker compose up -d --build` in the same folder builds it and starts it. For a registry of your own, with both
processors in one image:

```sh
docker buildx build --platform linux/amd64,linux/arm64 -t registry.example.com/dcimsum:X.Y.Z --build-arg VERSION=vX.Y.Z --push .
```

## Kubernetes

The Helm chart runs dcimsum on Kubernetes 1.25 or newer, with Helm 3.14 or newer or Helm 4:

```sh
helm install dcimsum oci://ghcr.io/kanggu12/charts/dcimsum --version X.Y.Z
kubectl rollout status statefulset/dcimsum
kubectl logs statefulset/dcimsum
```

The log has the link that sets dcimsum up. `kubectl port-forward service/dcimsum 8740:8740` makes it work from your
machine as it is printed, when there is no Ingress.

### One server or several

Without a database of its own, dcimsum runs as one copy: the data is a file on one volume that one server has open.
When the pod ends or its node fails, Kubernetes starts it again, on another node if need be and on the same volume, and
dcimsum does not answer until it has. Two things decide how long that takes. The volume has to be one that other nodes
can attach. And a node that has only stopped answering may still run the pod, so Kubernetes starts no other until the
node is back, or until someone says that it is off, with `kubectl delete node NODE` or
`kubectl taint node NODE node.kubernetes.io/out-of-service=nodeshutdown:NoExecute`.

With the data in [PostgreSQL, MySQL or MariaDB](#the-database) there can be more than one server. One is at work and the
others [stand by](#a-server-that-stands-by), on nodes of their own where there are enough:

```yaml
# values.yaml
replicas: 2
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
a PostgreSQL of two instances, of which one takes over when the first is gone:

```yaml
# values.yaml
replicas: 2
database:
  cloudnativepg:
    enabled: true
    storage:
      size: 20Gi
secretKey:
  existingSecret: dcimsum-key
```

`database.cloudnativepg.spec` takes the rest of the operator's `Cluster`, such as `backup`, `resources` or `imageName`.
For a cluster of the operator that you have already, name its Secret instead: `existingSecret: CLUSTER-app` and
`key: uri`.

The server at work gives its own pod the label `dcimsum-at-work=true`, which the Service selects by, so the chart makes
a role that lets the pods change their own labels. All pods count as ready. `kubectl get pods -L dcimsum-at-work` shows
which one is at work, and `kubectl logs -l dcimsum-at-work=true --tail=-1` has the link of the first start.

### The values that matter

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
- **Any other setting** goes in `extraEnv`, as `DCIMSUM_LOG_FORMAT`, `HTTPS_PROXY` or `SSL_CERT_FILE`.

[The chart's README](../deploy/helm/dcimsum/README.md) lists every value. The probes ask `/api/v1/info`, which answers as
long as the server works or stands by. While a database elsewhere is away the pod is not ready, and it is not started
again: the server goes on when the database is back. A monitor outside the cluster asks `/api/v1/health` instead. With
the data in the volume, that also answers 503 when the volume is nearly full, with less than 32 MiB left, which no
restart would mend.

### Metrics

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

### Update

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

### Backup and restore in a cluster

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

With several replicas, each volume has the backups that its own server made, and `--replicas` at the end is their number.
A copy that is not in the volume is put there first, with the server stopped. dcimsum's own image has no `tar`, which
`kubectl cp` needs, so the same pod does it with `image: busybox` and `command: [sleep, "3600"]` in place of `args`:
`kubectl cp dcimsum-auto-20261218-180000.db dcimsum-restore:/data/backups/`, and then the pod is deleted.
[Backup and restore](#backup-and-restore) says what `restore` does and what it leaves alone.

### From the volume to a database in a cluster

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

### Removal

```sh
helm uninstall dcimsum
kubectl delete pvc -l app.kubernetes.io/instance=dcimsum
```

The first command leaves the volumes and the Secrets you made, and an install of the same name finds the data again.
The second deletes the data, or the backups when the data is in a database. One that CloudNativePG made stays as well,
until `kubectl delete cluster dcimsum-db`. Helm 3 installs beside it without a change to it, so other values for
`database.cloudnativepg` go in with `kubectl edit cluster dcimsum-db` then.

### Without the chart

Two things in a manifest of your own that are easy to miss. The pod needs `enableServiceLinks: false`: for a Service
named dcimsum, Kubernetes sets variables such as `DCIMSUM_PORT` in every pod, and dcimsum does not start with a
`DCIMSUM_` variable it does not know. And with a read-only root file system it needs an `emptyDir` at `/tmp`.

## As a systemd service

```sh
sudo ~/.local/bin/dcimsum service install
```

This makes dcimsum a service that starts with the machine, from the binary the install script or the archive gave you,
wherever it is. It copies the binary to `/usr/local/bin/dcimsum`, makes the system user `dcimsum`, writes
`/etc/systemd/system/dcimsum.service`, starts the service, waits until it answers and prints the link that sets it up.
The data is in `/var/lib/dcimsum`, closed to everyone but that user and root.

Its flags are the [settings](#settings), the same as those of `dcimsum serve`:

```sh
sudo /usr/local/bin/dcimsum service install --listen 127.0.0.1:8740 --public-url https://dcim.example.com --trusted-proxies 127.0.0.1
```

They are kept in a drop-in, `/etc/systemd/system/dcimsum.service.d/settings.conf`. Run again, the command brings the
service up to date: with a new binary after an [upgrade](#upgrade), and with the flags given this time. A setting not
named stays as it is, and one given empty, as in `--public-url ""`, goes back to its default. What a setting needs of
systemd is written with it:

- A port below 1024, such as `--listen :443`, gets the service the right to it, `CAP_NET_BIND_SERVICE`, and no other
  right of root's.
- A folder in `--data` is made for the user `dcimsum` when it is missing or empty, and the service may write there. One
  that has something in it keeps its owner.
- The files of `--tls-cert` and `--tls-key` are read by the user `dcimsum`, which the first install makes:
  `sudo install -D -m 0640 -g dcimsum key.pem /etc/dcimsum/key.pem` puts a key where that user can.
- The files of `--database-url-file` and `--secret-key-file` may be readable by root alone: the install lets that user's
  group read them.

A unit of that name that someone else wrote, or changed, is kept beside the new one as `dcimsum.service.old`. Anything
else for systemd, such as `MemoryMax=1G` or `Environment=HTTPS_PROXY=http://proxy.example.com:3128`, goes in a drop-in
of your own, which `sudo systemctl edit dcimsum` opens and an install leaves alone.

The commands that work on the data folder run as the user `dcimsum`, so that the files they make stay its own. The
binary goes by its whole path, since sudo on Red Hat systems does not look in `/usr/local/bin`:

```sh
sudo -u dcimsum /usr/local/bin/dcimsum backup --data /var/lib/dcimsum
sudo -u dcimsum /usr/local/bin/dcimsum admin reset-password admin --data /var/lib/dcimsum
```

### The service by hand

With the binary and the unit of an [archive](#from-an-archive):

```sh
cd dcimsum-X.Y.Z-linux-x64
sudo install -m 0755 dcimsum /usr/local/bin/dcimsum
sudo useradd --system --user-group --home-dir /var/lib/dcimsum --shell /usr/sbin/nologin dcimsum
sudo install -m 0644 dcimsum.service /etc/systemd/system/dcimsum.service
sudo systemctl daemon-reload
sudo systemctl enable --now dcimsum
sudo journalctl -u dcimsum
```

The settings then go in the drop-in of `sudo systemctl edit dcimsum` as variables, such as
`Environment=DCIMSUM_PUBLIC_URL=https://dcim.example.com`.

### The key apart from the data

The key that the stored credentials are encrypted with is `secret.key` in the data folder. To keep it apart from the
data, put it in a file of its own and name that:

```sh
sudo install -D -m 0600 /var/lib/dcimsum/secret.key /etc/dcimsum/secret-key
sudo /usr/local/bin/dcimsum service install --secret-key-file /etc/dcimsum/secret-key
```

Once the server runs with it, `secret.key` can leave the data folder. A new key for a new installation is
`openssl rand -base64 32`.

## The first start

An empty data folder starts the setup. The server makes a setup code, keeps it in `setup-code` in the data folder, and
prints a link with it:

```text
Set up dcimsum by opening:

    http://localhost:8740/setup?code=k7m2-x9qd-4hrt-0bvn-c3ws

or, in a browser on another machine:

    http://192.0.2.10:8740/setup?code=k7m2-x9qd-4hrt-0bvn-c3ws

The code is also in /var/lib/dcimsum/setup-code. Without a browser, this sets it up in a terminal:

    dcimsum setup
```

The links for another machine have the addresses of the server's own, up to three, when it listens on all of them. In
a container there are none: from outside, open the link with the host's address in place of `localhost`. With
`--public-url` set, the one link has that address.

Where the data is kept when `--data` is not given:

| Run | Folder |
|:---|:---|
| As root | `/var/lib/dcimsum` |
| As a user | `$XDG_DATA_HOME/dcimsum`, by default `~/.local/share/dcimsum` |
| In the container image | `/data` |

The folder holds the database `dcimsum.db`, the key `secret.key` that the stored credentials are encrypted with, and
`backups/`. A folder the server makes is for the account it runs as, mode 0700; a folder that is already there keeps the
permissions it has. A forgotten password is set again with `dcimsum admin reset-password USER --data FOLDER`, with the
server running or not.

One server uses a data folder at a time, and one that [stands by](#a-server-that-stands-by) has a folder of its own. A
second one started on the same folder waits half a minute for the first to stop, so that a restart works, and then ends
with a message.

## Setting it up

Setup makes the first admin and gives the installation a name and a time zone. Only someone with the setup code can do
it.

**In a browser**, the link opens the setup with the code filled in. The code can also be typed by hand, from a console
with no clipboard: it has no letters that look alike, and case, dashes and spaces do not count. After the admin, the name
and the time zone, it asks how to begin: with a new server room, for which it takes the size and the number of racks and
draws them; with a list or another tool's record to import; or with the example data center, which can be deleted at any
time. Then it takes the accounts with which dcimsum reads the servers and the BMCs. The room and the accounts can be
skipped and made later.

**In a terminal** on the server's machine, `dcimsum setup` asks the same questions, and shows no password. It finds the
code in the data folder; that of the service takes root:

```sh
sudo /usr/local/bin/dcimsum setup
```

For a container it is `docker exec -it dcimsum /usr/local/bin/dcimsum setup`. `--server` names a server elsewhere or on
another port, and `--code` the code it printed.

**In a script**, the password comes from standard input and the rest from flags, and nothing is asked:

```sh
printf '%s\n' "$PASSWORD" | sudo /usr/local/bin/dcimsum setup --password-stdin --name "Server room" --timezone Asia/Seoul --admin admin
```

Once the admin is made, the code file is gone and a restart prints no link. A setup that stopped after that goes on
from there, in the browser or with `dcimsum setup` again, signed in as that admin. One that is done says so and changes
nothing.

## Settings

Each setting is a flag of `dcimsum serve` and of `dcimsum service install`, or the environment variable of the same
name. A flag wins over the variable. A variable or flag that dcimsum does not know stops the start with a message.

| Flag | Variable | Default | What it sets |
|:---|:---|:---|:---|
| `--data` | `DCIMSUM_DATA` | see [above](#the-first-start) | The folder for the database, the key and backups. |
| `--database-url-file` | `DCIMSUM_DATABASE_URL_FILE` | | A file with the address of a [database](#the-database) to use instead of the one in the data folder. |
| | `DCIMSUM_DATABASE_URL` | | That address itself. |
| `--secret-key-file` | `DCIMSUM_SECRET_KEY_FILE` | | A file with the credentials' key, 32 bytes in base64, instead of `secret.key` in the data folder. |
| | `DCIMSUM_SECRET_KEY` | | That key itself. |
| `--listen` | `DCIMSUM_LISTEN` | `:8740` | The address to serve on; `127.0.0.1:8740` for this machine only. |
| `--public-url` | `DCIMSUM_PUBLIC_URL` | | The address people open, such as `https://dcim.example.com` or, [under a path](#under-a-path), `https://example.com/dcim`, for links. When it is https, or dcimsum serves TLS itself, the sign-in cookie goes over https only. |
| `--trusted-proxies` | `DCIMSUM_TRUSTED_PROXIES` | | Addresses or networks of reverse proxies, comma-separated, whose `X-Forwarded-For` names the client. |
| `--tls-cert`, `--tls-key` | `DCIMSUM_TLS_CERT`, `DCIMSUM_TLS_KEY` | | A certificate and its key, to serve https itself. |
| `--log-format` | `DCIMSUM_LOG_FORMAT` | `text` | `text` or `json`. |
| `--log-level` | `DCIMSUM_LOG_LEVEL` | `info` | `debug`, `info`, `warn` or `error`. |
| `--no-collect` | `DCIMSUM_NO_COLLECT` | `false` | Collect from no device, read no cluster, read no NetBox by itself and send no alerts but tests, for a copy of a database. |
| `--allow-this-host` | `DCIMSUM_ALLOW_THIS_HOST` | `false` | Let alerts go to services on this machine's own loopback addresses, and an identity provider, a NetBox, an openDCIM or a cluster be there. |

What the server keeps, and for how long, is set on its Settings page or through `PUT /api/v1/settings`. By default it
deletes the history of collected values after 365 days, the record of collection runs after 90 (but for the last run
of each device over SSH, its BMC and SNMP), the log of alerts after 90 and the audit log after 730. Of the daily
backups it keeps the last 7; a backup made by hand stays in `backups/` until someone deletes it.

## The database

By default the data is in `dcimsum.db`, an SQLite file in the data folder: there is nothing to install beside dcimsum.
It can be on a database server instead, for one that you run and back up already, or for
[a server that stands by](#a-server-that-stands-by):

| Database | From | Address |
|:---|:---|:---|
| PostgreSQL | 14 | `postgres://dcimsum:PASSWORD@db.example.com/dcimsum` |
| MySQL | 8.0.21 | `mysql://dcimsum:PASSWORD@db.example.com/dcimsum` |
| MariaDB | 10.11 | `mariadb://dcimsum:PASSWORD@db.example.com/dcimsum` |

dcimsum takes an empty database and a user that owns it, and makes its tables at the first start. In PostgreSQL:

```sql
CREATE ROLE dcimsum LOGIN PASSWORD 'PASSWORD';
CREATE DATABASE dcimsum OWNER dcimsum ENCODING 'UTF8' TEMPLATE template0;
```

In MySQL and MariaDB:

```sql
CREATE DATABASE dcimsum;
CREATE USER dcimsum IDENTIFIED BY 'PASSWORD';
GRANT ALL ON dcimsum.* TO dcimsum;
```

The address has the password in it, so it goes in a file that others cannot read. The first line takes it from the
terminal: paste the address, then press Enter and Ctrl+D.

```sh
sudo install -D -m 0600 /dev/stdin /etc/dcimsum/database-url
sudo /usr/local/bin/dcimsum service install --database-url-file /etc/dcimsum/database-url
```

A container takes the address as `DCIMSUM_DATABASE_URL`. In a password, every character but letters, digits and `-._~`
is written with its number: `%40` for `@`, `%2F` for `/`, `%3A` for `:`, `%3F` for `?`, `%23` for `#` and `%25` for `%`.

The connection to PostgreSQL is encrypted when the server offers it. `?sslmode=verify-full` at the end of the address
asks for a certificate that fits the name, and `&sslrootcert=/etc/dcimsum/db-ca.pem` after that for one of your own
authority. With MySQL and MariaDB it is encrypted with `?tls=true`, or `?tls-ca=/etc/dcimsum/db-ca.pem` for your own
authority, and not otherwise. `?socket=/run/mysqld/mysqld.sock` is a server on the same machine.

dcimsum holds a lock on one connection for as long as it runs. A pooler between the two, such as PgBouncer, has to give
each client a connection of its own, as in its mode `session`.

The data folder stays: it has the key, unless that is elsewhere, and the [backups](#backup-and-restore). The commands that
work on the data, `backup`, `restore` and `admin`, take `--database-url-file` and `--secret-key-file` as the server does.

### Moving to another database

A backup is an SQLite file whichever database it is made of, and goes back into any of them. A server that is given the
address of an empty database starts with nothing in it, so the backup comes first. From the file in the data folder to
a server, with the address taken from the terminal as above:

```sh
sudo install -D -m 0640 -g dcimsum /dev/stdin /etc/dcimsum/database-url
sudo systemctl stop dcimsum
sudo -u dcimsum /usr/local/bin/dcimsum backup --data /var/lib/dcimsum
sudo -u dcimsum /usr/local/bin/dcimsum restore dcimsum-20261218-091500.db --data /var/lib/dcimsum --database-url-file /etc/dcimsum/database-url
sudo /usr/local/bin/dcimsum service install --database-url-file /etc/dcimsum/database-url
```

`backup` prints the name of the file that `restore` takes. A record of 20,000 devices takes about two minutes. The way
back is `backup` with `--database-url-file`, `restore` with `--to-file`, and `service install --database-url-file ""`.

With Docker Compose, from [`compose.yaml`](#docker-compose) to `postgres.yaml` in the same folder, the key that is in
use goes into `.env` as well:

```sh
docker compose exec dcimsum /usr/local/bin/dcimsum backup
docker compose cp dcimsum:/data/secret.key .
docker compose down
echo "DATABASE_PASSWORD=$(openssl rand -hex 24)" >> .env
echo "DCIMSUM_SECRET_KEY=$(cat secret.key)" >> .env
docker compose -f postgres.yaml run --rm dcimsum restore dcimsum-20261218-091500.db
docker compose -f postgres.yaml up -d
```

For Kubernetes the steps are in [From the volume to a database in a cluster](#from-the-volume-to-a-database-in-a-cluster).

## A server that stands by

Two servers or more can have the same database. One is at work: it answers people and programs, reads the devices and
sends the alerts. The others stand by. When the one at work ends, another takes over within a few seconds, and within
about a minute when its machine or its network is gone without a word. Everyone stays signed in. This takes:

- a [database on a server](#the-database) that all of them reach. Keeping that one available is up to the database, with
  a replica or as a managed service.
- the same key for the stored passwords on each of them.
- a load balancer or a proxy in front, which leads to the one at work.

Once the first server runs with the database, copy its key and the address to the other machine, and install dcimsum
there with both:

```sh
sudo install -D -m 0600 secret.key /etc/dcimsum/secret-key
sudo install -D -m 0600 database-url /etc/dcimsum/database-url
sudo ~/.local/bin/dcimsum service install --database-url-file /etc/dcimsum/database-url --secret-key-file /etc/dcimsum/secret-key --public-url https://dcim.example.com
```

It says that it stands by. A key that does not open the stored passwords is refused then, and not on the day the server
is needed. The load balancer asks each server for `/api/v1/health`, which answers 200 at the one at work and 503 at the
others. With HAProxy, whose address goes in [`--trusted-proxies`](#behind-a-reverse-proxy):

```haproxy
defaults
    mode http
    timeout connect 5s
    timeout client 1m
    timeout server 1m

frontend people
    bind :443 ssl crt /etc/ssl/dcim.example.com.pem
    option forwardfor
    default_backend servers

backend servers
    option httpchk GET /api/v1/health
    default-server check inter 2s fall 2 rise 1
    server one 192.0.2.11:8740
    server two 192.0.2.12:8740
```

`/api/v1/info?standby=ok` answers 200 at a server that stands by as well, for a monitor that wants to know that it is
alive. A server whose database was taken over by another ends, and the service starts it again to stand by.

For an [upgrade](#upgrade), bring the server that stands by up to date first, and then the one at work: the other takes
over while it starts again. Backups are in the data folder of the server that made them.

[Kubernetes](#one-server-or-several) does all of this with `replicas: 2`.

## Alerts

An admin adds channels on the Alerts page: a webhook, Slack, Microsoft Teams or mail. Each channel has its own level,
kinds of issue and server rooms, and tells of an issue once it has lasted as long as the channel says. Devices that
fail together, as when a rack loses its power, come as one message. A message that does not get through is sent again
with growing gaps for a day, also after a restart of the server. A maintenance window, `dcimsum quiet` on the
command line, stops the alerts of a device, a rack, a room or everything while someone works on it.

Maintenance windows, and the work orders that have a time and are not called off, also show in a calendar program.
Everyone makes an address of their own, in the sheet that "Maintenance window" opens on the Issues page or with
`dcimsum quiet calendar --new`, and adds it to the program as a subscription. The address has a long random key in it
and opens the maintenance windows and those work orders and nothing else, without a sign-in; a work order shows there
with its title, notes and racks. It is shown once and kept as a hash. It ends when it is replaced or turned off, when
the password changes, and with the account. The program has to reach the server: a calendar service on the internet
reads nothing from a server inside a network. The address begins with `--public-url`, or without one with the address
that the page was opened at. The key is left out of dcimsum's own log; a proxy in front of it has a log of its own.

- Slack: the address of an incoming webhook. Mattermost and Rocket.Chat take the same messages.
- Teams: the address that the Workflows app gives for "Post to a channel when a webhook request is received".
- Mail: a mail server with STARTTLS or TLS; a password is never sent without one of them.
- Webhook: a POST with JSON, which has the issues as fields and as `title` and `text`.

Addresses on private networks are allowed. Loopback addresses, which are services on the server's own machine, are
refused unless it was started with `--allow-this-host`, since a service that listens there trusts whoever reaches
it. Link-local addresses, where clouds hand out credentials, are always refused, and redirects are not followed. A
proxy is taken from `HTTPS_PROXY`, and a private certificate authority from `SSL_CERT_FILE`.

Every request of a webhook carries an `Idempotency-Key`, which stays the same when a message is sent again because
nobody knows whether it arrived: a receiver that has seen the key has the message already. With a signing secret it
also carries `X-Dcimsum-Timestamp` and `X-Dcimsum-Signature`, which is `sha256=` and the HMAC-SHA256 of the timestamp, a
full stop and the body as it came:

```python
import hashlib, hmac

def is_from_dcimsum(secret: str, headers, body: bytes) -> bool:
    signed = headers["X-Dcimsum-Timestamp"].encode() + b"." + body
    want = "sha256=" + hmac.new(secret.encode(), signed, hashlib.sha256).hexdigest()
    return hmac.compare_digest(want, headers["X-Dcimsum-Signature"])
```

## Clusters

A Kubernetes, a Slurm or a Prometheus says how its nodes are, and dcimsum puts that beside the devices that the nodes
are. An admin adds one on the Clusters page or with `dcimsum clusters add`. It is read every minute, and reading
changes nothing in it. A node is found to be a device by its name, its hostname or its address; the page lists those that are
none of them, for someone to say which device each is. A node that is down, and an alert that fires, is an issue of its
device and is told like any other; that can be turned off for each cluster. A node that someone cordoned or drained
shows as such and is no issue.

### A Kubernetes

The address is that of the API server, such as `https://203.0.113.10:6443`, with the certificate of its authority and
a token. The token needs to read nodes, and pods for their number on each node:

```yaml
# dcimsum-reader.yaml
apiVersion: v1
kind: ServiceAccount
metadata:
  name: dcimsum-reader
  namespace: kube-system
---
apiVersion: rbac.authorization.k8s.io/v1
kind: ClusterRole
metadata:
  name: dcimsum-reader
rules:
  - apiGroups: [""]
    resources: [nodes, pods]
    verbs: [get, list]
---
apiVersion: rbac.authorization.k8s.io/v1
kind: ClusterRoleBinding
metadata:
  name: dcimsum-reader
roleRef:
  apiGroup: rbac.authorization.k8s.io
  kind: ClusterRole
  name: dcimsum-reader
subjects:
  - kind: ServiceAccount
    name: dcimsum-reader
    namespace: kube-system
---
# A token that lasts until this Secret is deleted.
apiVersion: v1
kind: Secret
type: kubernetes.io/service-account-token
metadata:
  name: dcimsum-reader
  namespace: kube-system
  annotations:
    kubernetes.io/service-account.name: dcimsum-reader
```

```sh
kubectl apply -f dcimsum-reader.yaml
kubectl config view --minify -o jsonpath='{.clusters[0].cluster.server}'
kubectl -n kube-system get secret dcimsum-reader -o jsonpath='{.data.ca\.crt}' | base64 -d > ca.crt
kubectl -n kube-system get secret dcimsum-reader -o jsonpath='{.data.token}' | base64 -d > token
dcimsum clusters add gpu --kind kubernetes --address https://203.0.113.10:6443 --ca-file ca.crt --secret-file token
```

### A Slurm

A Slurm is asked with `scontrol show nodes` on one of its machines, such as a login node, over SSH. The machine is a
device on record, and is reached with the credential and the jump hosts that collection uses for it. For reading, its
account needs no rights in Slurm, and what is run does not use sudo.

```sh
dcimsum clusters add hpc --kind slurm --device login01
```

### A Prometheus

The address is that of a Prometheus, or of an Alertmanager, which leaves out what is silenced there. An alert that
fires is put on the device that its label `instance` names, with or without a port; other labels, such as `node`, can be
given instead. Basic auth, a bearer token and the certificate of a private authority are optional. An alert with the
severity `critical`, `page`, `fatal` or the like is a critical issue, `info` and `none` are no issue, and the rest,
`error` among them, are warnings.

```sh
dcimsum clusters add alerts --kind prometheus --address https://prometheus.example.com
```

Addresses on private networks are allowed, and loopback addresses with `--allow-this-host`. A redirect is not followed,
so the address is the one that answers.

### Before a device is switched off

The power dialog shows what the clusters said last of each device it switches off or restarts: the node, its state, the
jobs or pods on it, and when the cluster said so. A Kubernetes or a Slurm whose setting "Take nodes out of work before
their devices are turned off" is on (`--drain yes`, off unless it is turned on) lets an order take the node out of work
first. The power dialog has that chosen; `dcimsum power` asks for it with `--drain`, and the API and MCP with `drain`.
The time to wait for the node to empty is 60 minutes, unless the order gives another with `--drain-wait MIN` or
`drain_wait_min`. A Slurm node is drained with a reason such as `dcimsum: shutdown by alice`; a Kubernetes node is
cordoned with the annotation `dcimsum/cordoned-by` and its pods are evicted as `kubectl drain` evicts them: those of
DaemonSets and the mirrors of static pods stay, and the Eviction API keeps to the pods' disruption budgets. A pod that
no controller manages is not evicted, and the order fails with its name. The device is switched once its node runs
nothing more; a node that still runs work when the time to wait is up fails the order with `not_empty`, and the dialog
asks again. A cluster that refuses the token or the account while dcimsum waits, as one that may cordon and not evict
does, fails it at once, without waiting out the time. An order that ends without switching anything, so also one stopped
by hand, puts back at once the nodes it took out, and its steps and its detail say so; only a server that stops
meanwhile leaves them out. An order that turns the device on again puts back what dcimsum took out when it asks for
that: the power dialog has it chosen, `dcimsum power` asks with `--put-back`, and the API and MCP with `put_back`. It
resumes the Slurm node or uncordons the Kubernetes node, once the node answers its cluster. After an order that started
the machine, only an answer of the machine that started counts, as a cluster goes on showing a node that went away for
minutes: dcimsum waits until the node's boot time in Slurm or its boot id in Kubernetes is new, or until the cluster was
seen to lose the node. A node that was not seen to start again within 20 minutes stays out of work, and its step says
so. A node that someone else drained or cordoned stays as it is. The device's page, `dcimsum power put-back NAME` and
MCP's `put_back_nodes` put the nodes back on their own.

`kubectl uncordon` leaves annotations on the node, so dcimsum ties its mark to the one cordon it made: beside
`dcimsum/cordoned-by` it writes `dcimsum/cordoned-at` with the time by the API server's clock, and a cordon is its own
only while the taint `node.kubernetes.io/unschedulable` that Kubernetes adds to a cordoned node was added within two
minutes of that time. A cordon without that taint is left to whoever made it. Once dcimsum sees a node with its mark
take pods again, in a reading or while it waits for the node to empty, it takes the mark off.

Every step is in the order's record and in the audit log as `device.power_drain`, `device.power_wait` and
`device.power_put_back`.

The token of a Kubernetes needs these rights besides those for reading:

```yaml
# dcimsum-drainer.yaml
apiVersion: rbac.authorization.k8s.io/v1
kind: ClusterRole
metadata:
  name: dcimsum-drainer
rules:
  - apiGroups: [""]
    resources: [nodes]
    verbs: [patch]
  - apiGroups: [""]
    resources: [pods/eviction]
    verbs: [create]
---
apiVersion: rbac.authorization.k8s.io/v1
kind: ClusterRoleBinding
metadata:
  name: dcimsum-drainer
roleRef:
  apiGroup: rbac.authorization.k8s.io
  kind: ClusterRole
  name: dcimsum-drainer
subjects:
  - kind: ServiceAccount
    name: dcimsum-reader
    namespace: kube-system
```

```sh
kubectl apply -f dcimsum-drainer.yaml
dcimsum clusters set gpu --drain yes
```

In a Slurm, `scontrol update` is run on the same machine with the same account, which then has to be root, the
`SlurmUser`, or a user with the admin level `operator` in the accounting database
(`sacctmgr modify user NAME set adminlevel=operator`). The jobs on each node are counted with `squeue`, which needs
no rights.

```sh
dcimsum clusters set hpc --drain yes
```

## Following a NetBox

A NetBox can be imported once, or followed: read every hour, every day or every week, or only when someone asks. An
admin adds one on the Import and export page, or here:

```sh
dcimsum netbox add main --address https://netbox.example.net --token-file token --every 24h --dry-run
dcimsum netbox add main --address https://netbox.example.net --token-file token --every 24h
```

`--dry-run` reads the NetBox and says what would come in, and stores nothing. The token is of a NetBox user who can read
DCIM and IPAM; nothing is changed in the NetBox. Versions 4 of NetBox are read. Sites, locations, racks, roles, devices,
cables, networks and reserved addresses come in, and each is known by its number in NetBox from then on, so that one
renamed there is renamed here.

What a run does with a value that is different on the two sides is a setting:

| Values changed in dcimsum | `--differences` | What a run does |
|:---|:---|:---|
| Keep | `keep` | A value that came from NetBox follows it. One that someone changed here since stays, and the run names it. |
| Replace with the value of NetBox | `netbox` | Every value that NetBox has becomes NetBox's, and what was deleted here comes back. A value entered here stays where NetBox has none. |
| Change nothing, only add new items | `add` | What is new comes in, and nothing that is there changes. |

A run never deletes anything. What is in NetBox no more is named with the day it was missed first, and someone here
decides. What cannot come in, such as a device without a name, is named with the reason and left out; with `--partly no`
a run with any such thing stores nothing.

Collection sends passwords to the addresses of devices, and whoever may write to the NetBox chooses them. A device whose
address came from there therefore waits until an admin confirms it, on its page or for many at once in the list of
devices. `--trust-addresses yes` confirms the addresses of that NetBox once and for all.

Each run is a job, and an entry in the audit log when it changed something. `dcimsum netbox report main` says what the
last one did, thing by thing, and `dcimsum netbox preview main` what the next one would do. A NetBox that cannot be read
is tried again after an hour and counted on the overview.

## Importing from openDCIM

The data centers, cabinets, devices and connections of an openDCIM 26.01 come in through its API. An admin stores the
openDCIM on the Import and export page, or here:

```sh
dcimsum opendcim add north --address https://dcim.example.net --user dcimsum --secret-file password
dcimsum opendcim try north
dcimsum opendcim preview north
dcimsum opendcim import north
```

The account is an openDCIM user with Read/Report Access (Global), set in openDCIM's User Administration; nothing is
changed in openDCIM. How it signs in depends on how openDCIM signs people in:

| openDCIM's Authentication | `--sign-in` | The secret |
|:---|:---|:---|
| Apache, the default: the web server in front of openDCIM asks for a user name and password | `basic` | The password the web server takes for that user |
| LDAP, AD, Saml or OIDC: openDCIM signs people in itself | `key` | The user's API Key, shown on the user's page in User Administration after Generate New Key |

`--ca-file` gives the certificate of the authority that signed openDCIM's, or that certificate itself, and
`--insecure yes` reads an openDCIM whose certificate cannot be checked, such as a self-signed one. The password or key
is sealed when it is stored and goes only to the address, user, way of signing in, certificate authority and check of
the certificate it was given for: with another one it has to be given again. `--weights kg` is for an openDCIM whose
Measurement Units are Metric; with English, the default, weights are in pounds.

A data center becomes a site and each of its zones a room. A cabinet stands in its zone's room, where the data center's
drawing has it, turned as its front faces there, when every cabinet of the room is on the drawing; otherwise the racks
of the room stand in rows. Devices keep their units, also in a cabinet numbered from the top, devices in a chassis take
its bays, and a PDU gets its volts and phases from the breaker it is on. Power panels hang in the room the drawing or
their PDUs put them in, a top panel that feeds others is their power source, and a PDU's breaker is a circuit of its
panel with the PDU on it, named by its poles as openDCIM names it. A device's warranty end and warranty company come in;
the days it was made and installed are left out, as dcimsum keeps the day a device was bought, and a note for each of
the two says how many devices had it. A patch panel's ports are pairs, F1 to Fn and R1 to Rn, and connections between
ports and power connections become cables. What dcimsum keeps no record of is named in a note. Things are matched by
name, and an openDCIM object that cannot come in, such as a second device with a name that is taken, is named with the
reason; with any such object nothing is stored, unless `--skip-problems` leaves those out. `--update` also changes what
is here to what openDCIM has, and `--create-missing` makes the sites, rooms, racks and roles that things name and that
neither openDCIM nor dcimsum has. Every import is in the audit log under the openDCIM's name.

## Prometheus

`/metrics` has the health, the open issues and the last readings of every device, the height, the units in use, the
power limit, the weight and the weight limit of every rack, the state of the clusters and their nodes, and the state of
the server itself, in Prometheus' text format. It takes an API token with
the role viewer, made on the Account page:

```yaml
scrape_configs:
  - job_name: dcimsum
    scheme: https
    scrape_interval: 1m
    authorization:
      credentials_file: /etc/prometheus/dcimsum-token
    static_configs:
      - targets: [dcim.example.com]
```

A reading is left out once the device did not answer the last time or the reading is a day old, so a graph ends where
the machine stopped answering. `dcimsum_device_info` names the site, the room, the rack and the kind of each device,
and the metrics of a rack have the same three names:

```promql
# The power of each rack, in kilowatts.
sum by (site, room, rack) (dcimsum_device_power_watts * on (device) group_left (site, room, rack) dcimsum_device_info) / 1000

# The same as a share of the power the rack may draw.
sum by (site, room, rack) (dcimsum_device_power_watts * on (device) group_left (site, room, rack) dcimsum_device_info)
  / on (site, room, rack) dcimsum_rack_power_limit_watts

# The units of each rack that are free.
dcimsum_rack_units - dcimsum_rack_units_used

# What each rack can still carry, in kilograms, where the weight of all its devices is recorded.
(dcimsum_rack_weight_limit_kilograms - dcimsum_rack_weight_kilograms)
  and on (site, room, rack) dcimsum_rack_devices_without_weight == 0
```

[deploy/grafana/dcimsum.json](../deploy/grafana/dcimsum.json) is a Grafana dashboard of them: the state of the devices,
the power and the space of each rack, temperatures, GPUs and collection. Import it under Dashboards, New, Import.

## Graphical consoles

A device's graphical console is the KVM of its BMC. The dcimsum server connects to it, through the BMC's access path
when it has one, signs in, and passes the screen on to the page; the browser never reaches the BMC. It speaks two ways:

- VNC, on TCP port 5900 of the BMC address unless an admin gives another port. It signs in with the password of the
  device's BMC credential, or with a VNC password typed when it is opened, which is used once and not kept. VNC keeps
  the first eight characters of a password.
- OpenBMC's KVM, a WebSocket at `/kvm/0` of the BMC's HTTPS server on the port of the BMC address, signed in to with
  the device's BMC credential. The certificate is checked as for Redfish. Another port is taken only where dcimsum
  trusts that port's certificate already, as the account goes with the request.

The setting `console.role` says who may open one, as for the other consoles. One ends when its page closes, after
`console.idle_min` minutes without a key or a move of the pointer, and when its opener's role no longer allows consoles.
A person has at most 4 open, the server 32. Where a BMC's Redfish says that it has a graphical console, the device page
also links to the BMC's own console page.

## Switching PDU outlets

A device without a BMC is turned on, off and off and on again by switching the PDU outlets its power cables go to.
A device with a BMC can be switched that way too, chosen in the power dialog, with `--outlets` of `dcimsum power`,
or `via` of the API and of MCP's `set_power`. A PDU's page switches one of its outlets, as does `--outlet N` with the
PDU named. The orders take the same role, confirmation and audit entries as those given to a BMC, and the
nodes of a device can be taken out of work before them in the same way. Once the nodes are empty the power cables are
read again, and when they go to other outlets than before the wait, nothing is switched. One outlet of a PDU is
switched without that: the order is the PDU's, which is a node of no cluster, so drain and put back are refused with
it, and a device is drained by ordering the device itself through its outlets.

The outlets switched are those at the PDU end of the device's power cables, so the cables have to be on record and
the PDU has to be collected over SNMP. An outlet takes one cable however it is written (7, Outlet 7 and outlet-07 are
one), a device does not become a PDU while two of its cables are in one outlet, and an order is refused while another
device's cable is on record in one of the outlets it would switch. The PDU switches with a credential of its own, given
on its page or by a rule on the Access page under the purpose `snmp_write`: an SNMP v2c community the PDU writes with,
or an SNMP v3 user it lets write. The credential for reading (`snmp`) is not used to write.

| PDU | Order (SET) | State read back |
| --- | --- | --- |
| APC, rPDU2 (PowerNet-MIB) | `rPDU2OutletSwitchedControlCommand`, 1.3.6.1.4.1.318.1.1.26.9.2.4.1.5: 1 on, 2 off, 3 reboot | `rPDU2OutletSwitchedStatusState`, 1.3.6.1.4.1.318.1.1.26.9.2.3.1.5: 1 off, 2 on |
| APC, older rPDU (PowerNet-MIB) | `rPDUOutletControlOutletCommand`, 1.3.6.1.4.1.318.1.1.12.3.3.1.1.4: 1 on, 2 off, 3 reboot | `rPDUOutletStatusOutletState`, 1.3.6.1.4.1.318.1.1.12.3.5.1.1.4: 1 on, 2 off |
| Raritan (PDU2-MIB) | `switchingOperation`, 1.3.6.1.4.1.13742.6.4.1.2.1.2: 0 off, 1 on, 2 cycle | `outletSwitchingState`, 1.3.6.1.4.1.13742.6.4.1.2.1.3: 7 on, 8 off |

Off and on again is the PDU's own reboot of the outlet, which waits the time set on the PDU (APC
`rPDU2OutletSwitchedConfigRebootDuration` or `rPDUOutletConfigRebootDuration`, Raritan
`outletPowerCyclingPowerOffPeriod`). Each outlet is read back after the order, until it is in the state asked for or the
wait for it is over, and the order is done when every outlet is. A device on outlets of several PDUs has all of them
switched at once. Every PDU is reached with its `snmp_write` credential and its outlets are read first, and before the
nodes are taken out of work when the order does that: a PDU that does not answer, refuses the credential, switches no
outlets or lacks one of the device's stops the order before anything is switched. A PDU that refuses the order itself
after another took it leaves the device switched on one side only. An off or an off and on then switches back on what
went off, and an order whose outlets could not all be put back ends as `half_switched` with the outlets left switched in
its detail. A PDU takes one order at a time.

## MCP clients

Agents and editors that speak the Model Context Protocol find dcimsum's tools at `/mcp`, or start `dcimsum mcp`.
[dcimsum as an MCP server](mcp.md) has both, with the form several clients take them in.

## Behind a reverse proxy

The proxy passes everything to dcimsum, and the event stream at `/api/v1/events`, which stays open while a page is,
goes through as it comes. A console is a WebSocket, which nginx passes on only when it is told to. With nginx:

```nginx
map $http_upgrade $connection_upgrade {
    default upgrade;
    ""      "";
}
server {
    listen 443 ssl;
    server_name dcim.example.com;
    ssl_certificate /etc/ssl/dcim.example.com.pem;
    ssl_certificate_key /etc/ssl/dcim.example.com.key;
    # A dcimsum file to import may be up to 64 MiB.
    client_max_body_size 64m;
    location / {
        proxy_pass http://127.0.0.1:8740;
        proxy_http_version 1.1;
        proxy_set_header Host $host;
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
        proxy_set_header X-Forwarded-Proto $scheme;
        # Consoles.
        proxy_set_header Upgrade $http_upgrade;
        proxy_set_header Connection $connection_upgrade;
        # The event stream stays open and each event goes on as it comes.
        proxy_buffering off;
    }
}
```

With Caddy, which gets the certificate itself:

```caddy
dcim.example.com {
    reverse_proxy 127.0.0.1:8740
}
```

Then start dcimsum with the address people open and the proxy's address, so that links are right, the cookie is for
https only, and the log and the audit show the client's address instead of the proxy's. Wrong passwords and sign-ins at
the same moment are counted by address too; without the proxy's address, everyone behind it counts as one:

```sh
dcimsum serve --listen 127.0.0.1:8740 --public-url https://dcim.example.com --trusted-proxies 127.0.0.1
```

The server sends something on the event stream and on every console at least every 25 seconds, so that a proxy that
closes quiet connections keeps them open.

### Under a path

dcimsum can share a name with other programs, at an address such as `https://example.com/dcim`. The path is part of
`--public-url`, and that is all there is to set in dcimsum:

```sh
dcimsum serve --listen 127.0.0.1:8740 --public-url https://example.com/dcim --trusted-proxies 127.0.0.1
```

The proxy may pass the path on or take it away: dcimsum answers with it and without it. In nginx that is
`location /dcim/ { proxy_pass http://127.0.0.1:8740; … }` with the other lines as above, and in Caddy, inside the site:

```
@dcim path /dcim /dcim/*
reverse_proxy @dcim 127.0.0.1:8740
```

The command line takes the whole address, as in
`dcimsum login https://example.com/dcim`, an MCP client `https://example.com/dcim/mcp`, and Prometheus finds
`/dcim/metrics`.

## HTTPS without a proxy

```sh
dcimsum serve --listen :8443 --tls-cert cert.pem --tls-key key.pem
```

The files are read at the start; a renewed certificate takes a restart. The sign-in cookie goes over https only.

## Backup and restore

The server writes a copy of its database to `backups/` in the data folder every day at 03:00 in the installation's
time zone, while it goes on working, and keeps the last 7. The time, the number and whether it does so at all are on the
Settings page, under Backup; an admin makes one there at any moment, downloads one and deletes one. A backup missed
while the server was off is made when it starts. The daily ones are named `dcimsum-auto-<time>.db` and the others
`dcimsum-<time>.db`, with the time in UTC. They are on the same disk as the database, so copy them to another machine
too. From a script, on the server or through the API:

```sh
dcimsum backup --data /var/lib/dcimsum --out /mnt/backup/dcimsum.db
curl -fsS -H "Authorization: Bearer $DCIMSUM_TOKEN" -X POST https://dcim.example.com/api/v1/backups
```

The photos of racks and devices are in the database, so every backup has them all. One added in the browser takes about
1 MB, whatever the phone made of it; one sent by a script up to 8 MB. 200 photos make the database, and each of the 7
copies kept, about 200 MB larger. The file of the export (`dcimsum export`) has no photos.

A backup holds the credentials encrypted with `secret.key`, which is not in it: keep the key apart from the backups,
since a restore on another machine needs it too, the one in the data folder or the one in `DCIMSUM_SECRET_KEY`.

To restore, stop the server, put the backup in the place of the database, and start it:

```sh
sudo systemctl stop dcimsum
sudo -u dcimsum /usr/local/bin/dcimsum restore dcimsum-auto-20261218-180000.db --data /var/lib/dcimsum
sudo systemctl start dcimsum
```

With the container image:

```sh
docker stop dcimsum
docker run --rm -v dcimsum-data:/data --entrypoint /usr/local/bin/dcimsum ghcr.io/kanggu12/dcimsum:X.Y.Z restore dcimsum-auto-20261218-180000.db --data /data
docker start dcimsum
```

With the data on a [database server](#the-database), both commands take its address with `--database-url-file`, and every
server on that database is stopped first. The Settings page shows the command with all it takes.

`restore` takes the name of a file in `backups/` or the path of any other, and without one lists what is in
`backups/`. It reads the whole file before it changes anything and refuses a damaged one, one that is not dcimsum's,
and one that a newer version made. The database that was there stays beside the new one as `dcimsum.db.before-<time>`, or
as one more backup when it is on a server; delete it when all is well. Everyone signs in again. Users, passwords, API
tokens and calendar addresses are as they were when the copy was made, so a token revoked since works again until it is
revoked again. On a new machine it makes the data folder, and says so when the `secret.key` there is not the one the
credentials were sealed with: put the old one there before you start the server.

A server refuses to start with a key that does not open the database's credentials. When the key is lost, stop the
server and run `dcimsum admin forget-secrets --data FOLDER` as the user the server runs as, so that the new key is that
user's; for the service:

```sh
sudo systemctl stop dcimsum
sudo -u dcimsum /usr/local/bin/dcimsum admin forget-secrets --data /var/lib/dcimsum
sudo systemctl start dcimsum
```

It empties the stored secrets, keeping the credentials' names and users, and the server starts with a new key; the
secrets are then typed again: those of credentials on the Access page, the others where the alert channel, identity
provider, cluster, NetBox or openDCIM is edited. Neither command runs while a server uses the folder, which holds a lock
on `dcimsum.lock` there as long as it runs.

## Upgrade

Run the install script of the new release the way the old one was installed, and start the server again. Installed for
yourself, as in the quick start, and started with `dcimsum serve`:

```sh
curl -fsSL https://github.com/kanggu12/dcimsum/releases/download/vX.Y.Z/dcimsum-X.Y.Z-linux-installer.sh | sh
```

With the service, the new binary puts itself in the old one's place, brings the unit up to date and starts the server
again:

```sh
curl -fsSL https://github.com/kanggu12/dcimsum/releases/download/vX.Y.Z/dcimsum-X.Y.Z-linux-installer.sh | sudo sh
sudo /usr/local/bin/dcimsum service install
```

The two are separate copies, in `~/.local/bin` and in `/usr/local/bin`, and a terminal takes the first one its PATH
has. The data is apart as well. A service takes over what you tried in a terminal like this, once that server is
stopped:

```sh
sudo systemctl stop dcimsum
sudo cp -a ~/.local/share/dcimsum/. /var/lib/dcimsum/
sudo chown -R dcimsum: /var/lib/dcimsum
sudo systemctl start dcimsum
```

A running server goes on with the old binary until it is started again. The new version brings the database up to
date when it starts. An older version does not open a database that a newer one brought up to date; going back takes a
backup made before. With the image, pull the new tag and start a new container on the same volume:

```sh
docker pull ghcr.io/kanggu12/dcimsum:X.Y.Z
docker rm -f dcimsum
docker run -d --name dcimsum -p 8740:8740 -v dcimsum-data:/data --restart unless-stopped ghcr.io/kanggu12/dcimsum:X.Y.Z
```

## Start over

Setup is asked once. For an empty dcimsum again, stop the server, move the data folder away and start it: it makes a
new one and prints a new setup code. With the service:

```sh
sudo systemctl stop dcimsum
sudo mv /var/lib/dcimsum /var/lib/dcimsum.old
sudo systemctl start dcimsum
sudo journalctl -u dcimsum
```

Without it, the folder is `~/.local/share/dcimsum`. In a container, remove the container and its volume and run it
again.

With the data in a database, the folder stays, as it has the key and the backups. Stop the server, remove the database
and make it again as in [The database](#the-database), and start the server.

## Uninstall

With the service:

```sh
sudo /usr/local/bin/dcimsum service remove
```

It stops the service and takes it out of systemd. The data, the user and the binary stay, until the commands it prints
remove them:

```sh
sudo rm -rf /var/lib/dcimsum
sudo userdel dcimsum
sudo rm /usr/local/bin/dcimsum
```

Files you put in `/etc/dcimsum` yourself are yours to remove, and so is a [database](#the-database) elsewhere.

Without it, remove the binary (`~/.local/bin/dcimsum` or `/usr/local/bin/dcimsum`), the lines under `# dcimsum` in
the shells' start-up files named in [With the install script](#with-the-install-script), and the data folder. The
command line keeps its sign-in in `~/.config/dcimsum/client.json`; `dcimsum logout` revokes the token and removes it.

The container:

```sh
docker rm -f dcimsum
docker volume rm dcimsum-data
```
