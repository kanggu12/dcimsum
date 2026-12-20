# Installing dcimsum

dcimsum is one binary with its database and web pages built in. It runs on Linux, on x64 and arm64, and as a container
image. Each release on GitHub carries an archive for each processor, an install script and a checksums file; the image
is `ghcr.io/kanggu12/dcimsum`.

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
- [Alerts](#alerts)
- [Prometheus](#prometheus)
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
`~/.zshenv` and `~/.zprofile` for zsh, `~/.config/fish/conf.d/dcimsum.fish` for fish, `~/.cshrc` or `~/.tcshrc` for csh.
Each line starts with a `# dcimsum` line above it. In the terminal it ran in, `export PATH="$HOME/.local/bin:$PATH"`
does it (for csh the script prints it with setenv).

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

`DCIMSUM_VERSION` is the release, `latest` when it is not set, and `DCIMSUM_SECRET_KEY` the key for the stored
passwords. Any other [setting](#settings) goes under `environment` in the file. For a new release, change
`DCIMSUM_VERSION` and run `docker compose pull` and `docker compose up -d`. To put a backup back:

```sh
docker compose stop
docker compose run --rm dcimsum restore dcimsum-auto-20261218-180000.db
docker compose start
```

`docker compose down` removes the container and leaves the volume; with `--volumes` the data goes too.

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

It runs as one copy. The database is a file on one volume that one server has open, so there is no mode with two
servers that stand in for each other, and the chart has no value for it. When the pod ends or its node fails,
Kubernetes starts it again, on another node if need be and on the same volume, and dcimsum does not answer until it
has. Two things decide how long that takes. The volume has to be one that other nodes can attach. And a node that has
only stopped answering may still run the pod, so Kubernetes starts no other until the node is back, or until someone
says that it is off, with `kubectl delete node NODE` or
`kubectl taint node NODE node.kubernetes.io/out-of-service=nodeshutdown:NoExecute`.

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
- **Any other setting** goes in `extraEnv`, as `DCIMSUM_LOG_FORMAT`, `HTTPS_PROXY` or `SSL_CERT_FILE`.

[The chart's README](../deploy/helm/dcimsum/README.md) lists every value. The probes ask `/api/v1/info`, which answers
as long as the server works. A monitor outside the cluster asks `/api/v1/health` instead: it also answers 503 when the
volume is nearly full, with less than 32 MiB left, which no restart would mend.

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
kubectl wait --for=delete pod/dcimsum-0 --timeout=2m
kubectl apply -f restore.yaml
kubectl wait --for=jsonpath='{.status.phase}'=Succeeded pod/dcimsum-restore --timeout=5m
kubectl logs dcimsum-restore
kubectl delete pod dcimsum-restore
kubectl scale statefulset/dcimsum --replicas=1
```

A copy that is not in the volume is put there first, with the server stopped. dcimsum's own image has no `tar`, which
`kubectl cp` needs, so the same pod does it with `image: busybox` and `command: [sleep, "3600"]` in place of `args`:
`kubectl cp dcimsum-auto-20261218-180000.db dcimsum-restore:/data/backups/`, and then the pod is deleted.
[Backup and restore](#backup-and-restore) says what `restore` does and what it leaves alone.

### Removal

```sh
helm uninstall dcimsum
kubectl delete pvc data-dcimsum-0
```

The first command leaves the volume and the Secrets you made, and an install of the same name finds the data again.
The second deletes the data.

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
data, give it to the service from a file that only root reads. The second line writes the key there is to it:

```sh
sudo install -d /etc/dcimsum
sudo sh -c 'umask 077; printf "DCIMSUM_SECRET_KEY=%s\n" "$(cat /var/lib/dcimsum/secret.key)" >/etc/dcimsum/key.env'
sudo systemctl edit dcimsum
sudo systemctl restart dcimsum
```

The drop-in that `systemctl edit` opens gets these two lines. The key is in a file and not in the drop-in itself, since
`systemctl show` gives the variables of a unit to every user of the machine:

```ini
[Service]
EnvironmentFile=/etc/dcimsum/key.env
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

One server uses a data folder at a time. A second one started on the same folder waits half a minute for the first to
stop, so that a restart works, and then ends with a message.

## Setting it up

Setup makes the first admin, gives the installation a name and a time zone, and starts it empty or with the example
installation, which `dcimsum remove-example` takes away again. Only someone with the setup code can do it.

**In a browser**, the link opens the setup with the code filled in. The code can also be typed by hand, from a console
with no clipboard: it has no letters that look alike, and case, dashes and spaces do not count.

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
| `--listen` | `DCIMSUM_LISTEN` | `:8740` | The address to serve on; `127.0.0.1:8740` for this machine only. |
| `--public-url` | `DCIMSUM_PUBLIC_URL` | | The address people open, such as `https://dcim.example.com`, for links. When it is https, or dcimsum serves TLS itself, the sign-in cookie goes over https only. |
| `--trusted-proxies` | `DCIMSUM_TRUSTED_PROXIES` | | Addresses or networks of reverse proxies, comma-separated, whose `X-Forwarded-For` names the client. |
| `--tls-cert`, `--tls-key` | `DCIMSUM_TLS_CERT`, `DCIMSUM_TLS_KEY` | | A certificate and its key, to serve https itself. |
| `--log-format` | `DCIMSUM_LOG_FORMAT` | `text` | `text` or `json`. |
| `--log-level` | `DCIMSUM_LOG_LEVEL` | `info` | `debug`, `info`, `warn` or `error`. |
| `--no-collect` | `DCIMSUM_NO_COLLECT` | `false` | Collect from no device and send no alerts but tests, for a copy of a database. |
| `--allow-this-host` | `DCIMSUM_ALLOW_THIS_HOST` | `false` | Let alerts go to services on this machine's own loopback addresses, and an identity provider or a NetBox be there. |
| | `DCIMSUM_SECRET_KEY` | | The credentials' key in base64, instead of `secret.key` in the data folder. |

What the server keeps, and for how long, is set on its Settings page or through `PUT /api/v1/settings`. By default it
deletes the history of collected values after 365 days, the record of collection runs after 90 (but for the last run
of each device over SSH, its BMC and SNMP), the log of alerts after 90 and the audit log after 730. Of the daily
backups it keeps the last 7; a backup made by hand stays in `backups/` until someone deletes it.

## Alerts

An admin adds channels on the Alerts page: a webhook, Slack, Microsoft Teams or mail. Each channel has its own level,
kinds of issue and server rooms, and tells of an issue once it has lasted as long as the channel says. Devices that
fail together, as when a rack loses its power, come as one message. A message that does not get through is sent again
with growing gaps for a day, also after a restart of the server. A maintenance window, `dcimsum quiet` on the
command line, stops the alerts of a device, a rack, a room or everything while someone works on it.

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

## Prometheus

`/metrics` has the health, the open issues and the last readings of every device, the height, the units in use and the
power limit of every rack, and the state of the server itself, in Prometheus' text format. It takes an API token with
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
```

[deploy/grafana/dcimsum.json](../deploy/grafana/dcimsum.json) is a Grafana dashboard of them: the state of the devices,
the power and the space of each rack, temperatures, GPUs and collection. Import it under Dashboards, New, Import.

## MCP clients

Agents and editors that speak the Model Context Protocol find dcimsum's tools at `/mcp`, or start `dcimsum mcp`.
[dcimsum as an MCP server](mcp.md) has both, with the form several clients take them in.

## Behind a reverse proxy

dcimsum serves at the root of its address. The proxy passes everything to it, and the event stream at
`/api/v1/events`, which stays open while a page is, goes through as it comes. With nginx:

```nginx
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

The server sends a comment on the event stream every 25 seconds, so that a proxy that closes quiet connections keeps
it open.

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

`restore` takes the name of a file in `backups/` or the path of any other, and without one lists what is in
`backups/`. It reads the whole file before it changes anything and refuses a damaged one, one that is not dcimsum's,
and one that a newer version made. The database that was there stays beside the new one as `dcimsum.db.before-<time>`;
delete it when all is well. Everyone signs in again. Users, passwords and API tokens are as they were when the copy
was made, so a token revoked since works again until it is revoked again. On a new machine it makes the data folder,
and says so when the `secret.key` there is not the one the credentials were sealed with: put the old one there before
you start the server.

A server refuses to start with a key that does not open the database's credentials. When the key is lost, stop the
server and run `dcimsum admin forget-secrets --data FOLDER` as the user the server runs as, so that the new key is that
user's; for the service:

```sh
sudo systemctl stop dcimsum
sudo -u dcimsum /usr/local/bin/dcimsum admin forget-secrets --data /var/lib/dcimsum
sudo systemctl start dcimsum
```

It empties the stored secrets, keeping the credentials' names and users, and the server starts with a new key; the
secrets are then typed again on the Access page. Neither command runs while a server uses the folder, which holds a lock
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

Files you put in `/etc/dcimsum` yourself are yours to remove.

Without it, remove the binary (`~/.local/bin/dcimsum` or `/usr/local/bin/dcimsum`), the lines under `# dcimsum` in
the shells' start-up files named in [With the install script](#with-the-install-script), and the data folder. The
command line keeps its sign-in in `~/.config/dcimsum/client.json`; `dcimsum logout` revokes the token and removes it.

The container:

```sh
docker rm -f dcimsum
docker volume rm dcimsum-data
```
