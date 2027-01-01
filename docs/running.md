# Running dcimsum

What a server that is [installed](install.md) needs from then on: its settings, where the data is, a second server,
HTTPS, backups and upgrades.

- [Settings](#settings)
- [The database](#the-database)
- [Several servers](#several-servers)
- [Behind a reverse proxy](#behind-a-reverse-proxy)
- [HTTPS without a proxy](#https-without-a-proxy)
- [What the data takes](#what-the-data-takes)
- [Backup and restore](#backup-and-restore)
- [Upgrade](#upgrade)
- [Prometheus](#prometheus)

## Settings

Each setting is a flag of `dcimsum serve` and of `dcimsum service install`, or the environment variable of the same
name. A flag wins over the variable. A variable or flag that dcimsum does not know stops the start with a message.

| Flag | Variable | Default | What it sets |
|:---|:---|:---|:---|
| `--data` | `DCIMSUM_DATA` | see [the first start](install.md#the-first-start) | The folder for the database, the key and backups. |
| `--database-url-file` | `DCIMSUM_DATABASE_URL_FILE` | | A file with the address of a [database](#the-database) to use instead of the one in the data folder. |
| | `DCIMSUM_DATABASE_URL` | | That address itself. |
| `--secret-key-file` | `DCIMSUM_SECRET_KEY_FILE` | | A file with the credentials' key, 32 bytes in base64, instead of `secret.key` in the data folder. |
| | `DCIMSUM_SECRET_KEY` | | That key itself. |
| `--listen` | `DCIMSUM_LISTEN` | `:8740` | The address to serve on; `127.0.0.1:8740` for this machine only. |
| `--public-url` | `DCIMSUM_PUBLIC_URL` | | The address people open, such as `https://dcim.example.com` or, [under a path](#under-a-path), `https://example.com/dcim`, for links. [SAML](sign-in.md#saml-20) needs it. When it is https, or dcimsum serves TLS itself, the sign-in cookie goes over https only. |
| `--trusted-proxies` | `DCIMSUM_TRUSTED_PROXIES` | | Addresses or networks of reverse proxies, comma-separated, whose `X-Forwarded-For` names the client. |
| `--tls-cert`, `--tls-key` | `DCIMSUM_TLS_CERT`, `DCIMSUM_TLS_KEY` | | A certificate and its key, to serve https itself. |
| `--log-format` | `DCIMSUM_LOG_FORMAT` | `text` | `text` or `json`. |
| `--log-level` | `DCIMSUM_LOG_LEVEL` | `info` | `debug`, `info`, `warn` or `error`. |
| `--no-collect` | `DCIMSUM_NO_COLLECT` | `false` | Collect from no device, read no cluster, read no NetBox by itself and send no alerts but tests, for a copy of a database. |
| `--peer-url` | `DCIMSUM_PEER_URL` | found by itself | The address at which the [other servers](#several-servers) on the same database reach this one. |
| `--allow-this-host` | `DCIMSUM_ALLOW_THIS_HOST` | `false` | Let alerts go to services on this machine's own loopback addresses, and an identity provider, a NetBox, an openDCIM or a cluster be there. |

What the server keeps, and for how long, is set on its Settings page or through `PUT /api/v1/settings`. By default it
deletes the history of collected values and what BMCs and kernels wrote after 365 days, the record of collection runs
after 90 (but for the last run of each device over SSH, its BMC and SNMP), the log of alerts after 90, what serial ports
printed after 30 and the audit log after 730. Of the daily backups it keeps the last 7; a backup made by hand stays in
`backups/` until someone deletes it.

## The database

By default the data is in `dcimsum.db`, an SQLite file in the data folder: there is nothing to install beside dcimsum.
What someone saves is on the disk before the page says so, and a server that loses its power still has it; only readings
of the last half a minute can be missing.

It can be on a database server instead, for one that you run and back up already, or for [several
servers](#several-servers):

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

dcimsum tells each connection how to compare text and how long to wait. A pooler between the two, such as PgBouncer, has
to give each client a connection of its own, as in its mode `session`.

The data folder stays: it has the key, unless that is elsewhere, and the [backups](#backup-and-restore). The commands
that work on the data, `backup`, `restore` and `admin`, take `--database-url-file` and `--secret-key-file` as the server
does.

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

With Docker Compose, from [`compose.yaml`](install.md#docker-compose) to `postgres.yaml` in the same folder, the key
that is in use goes into `.env` as well:

```sh
docker compose exec dcimsum /usr/local/bin/dcimsum backup
docker compose cp dcimsum:/data/secret.key .
docker compose down
echo "DATABASE_PASSWORD=$(openssl rand -hex 24)" >> .env
echo "DCIMSUM_SECRET_KEY=$(cat secret.key)" >> .env
docker compose -f postgres.yaml run --rm dcimsum restore dcimsum-20261218-091500.db
docker compose -f postgres.yaml up -d
```

For Kubernetes the steps are in [From the volume to a database in a
cluster](kubernetes.md#from-the-volume-to-a-database-in-a-cluster).

## Several servers

Two servers or more can work on the same database, all of them at once. Each answers people and programs and stores what
they send, and a page that is open at one shows within a second what was changed at another. One of them leads: it also
reads the devices, sends the alerts, makes the backups and holds the consoles. What only the leader can do is passed on
to it by whichever server is asked. When it ends, another leads within a few seconds, and within about 10 when its
machine or its network is gone without a word; pages and changes go on meanwhile. Everyone stays signed in.

This takes:

- a [database on a server](#the-database) that all of them reach,
- the same key for the stored passwords on each of them,
- a way between them: each has to reach the others at the port it serves on,
- a load balancer or a proxy in front, which spreads people over those that answer.

Once the first server runs with the database, copy its key and the address to the other machine, and install dcimsum
there with both:

```sh
sudo install -D -m 0600 secret.key /etc/dcimsum/secret-key
sudo install -D -m 0600 database-url /etc/dcimsum/database-url
sudo ~/.local/bin/dcimsum service install --database-url-file /etc/dcimsum/database-url --secret-key-file /etc/dcimsum/secret-key --public-url https://dcim.example.com --trusted-proxies 192.0.2.10
```

A key that does not open the stored passwords is refused then. The Settings page lists the servers and which one leads,
and so do `dcimsum servers` and `GET /api/v1/servers`.

The load balancer asks each server for `/api/v1/health`, which answers 200 while the server and its database work. With
HAProxy, whose address is the one in [`--trusted-proxies`](#behind-a-reverse-proxy):

```haproxy
defaults
    mode http
    timeout connect 2s
    # As long as the import of a large file may take.
    timeout client 10m
    timeout server 10m
    # A server that is gone: the request goes to the next one.
    retries 2
    option redispatch 1

frontend people
    bind :443 ssl crt /etc/ssl/dcim.example.com.pem
    option forwardfor
    default_backend servers

backend servers
    balance leastconn
    option httpchk GET /api/v1/health
    default-server check inter 2s fall 2 rise 1
    server one 192.0.2.11:8740
    server two 192.0.2.12:8740
    server three 192.0.2.13:8740
```

A server says in the database where the others reach it: the address of its machine on the way to the database, and the
port of `--listen`. Where that is not it, as behind NAT or with `--listen 127.0.0.1:8740`, `--peer-url` names it. A
server that cannot reach the one that leads says so in its log and on the Settings page. With a certificate of its own
(`--tls-cert`) the servers talk to each other over TLS as well.

The servers share no files, and their clocks may differ by up to an hour. A backup is in the data folder of the
server that led when it was made; the Settings page lists those of all servers and says which one has each. A server
that takes the lead makes the daily one if it has none of that day itself. All servers have to be able to reach the
devices, since any of them may lead.

For an [upgrade](#upgrade), start the servers with the new version one after the other. The first one brings the
database up to date if the version needs that, and from then on the older ones end and wait to be upgraded.

[Kubernetes](kubernetes.md#one-server-or-several) does all of this with `replicas: 3`.

### A database that outlives a server

Several servers of dcimsum are worth as much as the database behind them. dcimsum takes one that is kept on several
machines, with all of them in the address:

```text
postgres://dcimsum:PASSWORD@db1.example.com,db2.example.com,db3.example.com/dcimsum
mysql://dcimsum:PASSWORD@db1.example.com,db2.example.com,db3.example.com/dcimsum
```

It works with the one that takes writes, and finds the new one when that changes. One address that leads there does as
well: a virtual address, HAProxy, ProxySQL, MySQL Router or a Service of Kubernetes.

| Database | How it is kept on several machines | So that nothing that was confirmed is lost |
|:---|:---|:---|
| PostgreSQL | Patroni, CloudNativePG, repmgr or a managed service, which choose the next primary | `synchronous_standby_names = 'ANY 1 (...)'`, or `synchronous_mode` in Patroni |
| MySQL | Group Replication or InnoDB Cluster, with one primary (`group_replication_single_primary_mode=ON`, the default) | `group_replication_consistency = 'BEFORE_ON_PRIMARY_FAILOVER'` |
| MariaDB, Percona XtraDB Cluster | Galera, with three nodes or two and an arbitrator | as it is |

In a MySQL group, a primary that is cut off from the other two goes on taking connections. For dcimsum to leave it, set
`group_replication_unreachable_majority_timeout = 5` on each server, and let the user see the group:
`GRANT SELECT ON performance_schema.replication_group_members TO dcimsum`.

A new node of Percona XtraDB Cluster is given a copy of all the data. When that is done while changes are stored it can
leave the cluster again, with `Could not insert streaming applier` in its log: in one of 24 times as measured with 8.4.
The other nodes go on, nothing is lost, and the node joins when it is started again.

The clocks of the database's servers have to agree to a second or so, as NTP keeps them: which server of dcimsum is
there is told by the clock of the one that takes writes.

With replication that is not synchronous, the last changes before a failure can be missing on the next primary,
dcimsum's too. What was measured with each of them is in [Architecture](architecture.md#availability).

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

```caddyfile
@dcim path /dcim /dcim/*
reverse_proxy @dcim 127.0.0.1:8740
```

The command line takes the whole address, as in `dcimsum login https://example.com/dcim`, an MCP client
`https://example.com/dcim/mcp`, and Prometheus finds `/dcim/metrics`.

## HTTPS without a proxy

```sh
dcimsum serve --listen :8443 --tls-cert cert.pem --tls-key key.pem
```

The files are read at the start; a renewed certificate takes a restart. The sign-in cookie goes over https only.

## What the data takes

Every history has an end. What is past it is deleted once a day, the short reads that went well once an hour, a few
thousand rows at a time so that nobody who saves something waits for it. The times are on the Settings page, under Data
retention, with what each kind of data takes, how much was added a day in the last week, and when the disk is full at
that pace. `dcimsum storage` prints the same.

| | Kept for | One server adds a day | Of one server, once full |
|:---|---:|---:|---:|
| Every reading of the graphs | 7 days | 63 KiB | 0.4 MiB |
| The lowest, average and highest of each hour | 180 days | 14 KiB | 2.5 MiB |
| The energy of each hour of rooms, of everything and of meters | 1,130 days | next to nothing | |
| When each device was watched and what was wrong with it, for its reliability | 1,130 days | next to nothing | |
| The record of short reads that went well | 24 hours | 68 KiB | 0.1 MiB |
| The record of the other collection runs | 90 days | 1 KiB | 0.1 MiB |
| What its BMC and its kernel wrote | 365 days | what they write | 0.6 MiB at the most, 3,000 entries |
| What was collected, as it is now | with the device | | 24 KiB |

These are for a server read over SSH and its BMC every 5 minutes, with the data in SQLite; one with eight GPUs takes
about twice as much. So 1,000 servers come to about 3 GiB and 20,000 to 60 GiB. PostgreSQL takes about a quarter more,
and MySQL three quarters.

Where what a serial port prints is kept, it takes what the machine prints, and never more than 16 MiB of one device: the
oldest of it goes first, whatever the days say.

A daily backup is as large as the data, and 7 are kept: with 1,000 servers plan for 25 GiB. Nearly all of it are the
readings, and the setting `backup.readings` leaves them out, and the output of serial ports with them: a backup without
them has everything else, and takes about a tenth.

What is deleted from an SQLite file is used again by what comes next. When more than a quarter of the file is free, as
after a time was made shorter, the disk gets it back by itself. A file that was made before dcimsum 0.6.0 has to be
written anew once for that, with the button beside "Storage" or `dcimsum storage --compact`: what is saved meanwhile
waits, for about ten seconds for each gigabyte. A PostgreSQL uses the room again after its own clean-up, and gives it
back with `VACUUM FULL`; a MySQL with `OPTIMIZE TABLE`.

The log goes to standard output. systemd's journal and Kubernetes limit what they keep of it, and the Compose files here
have Docker turn it over at 100 MB. A container started with `docker run` takes `--log-driver local` for the same.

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

The pictures in notes and reports are in the database as well. One that no text names any more is kept for 30
days, so that a text can be put back, and then deleted.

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

With the data on a [database server](#the-database), both commands take its address with `--database-url-file`, and
every server on that database is stopped first. The Settings page shows the command with all it takes.

`restore` takes the name of a file in `backups/` or the path of any other, and without one lists what is in `backups/`.
It reads the whole file before it changes anything and refuses a damaged one, one that is not dcimsum's, and one that a
newer version made. The database that was there stays beside the new one as `dcimsum.db.before-<time>`, or as one more
backup when it is on a server; delete it when all is well. Everyone signs in again. Users, passwords, API tokens and
calendar addresses are as they were when the copy was made, so a token revoked since works again until it is revoked
again. On a new machine it makes the data folder, and says so when the `secret.key` there is not the one the credentials
were sealed with: put the old one there before you start the server, or restore with `--backup-key-file`.

### Another secret key

When someone may have seen `secret.key`, change it, with the server stopped:

```sh
sudo systemctl stop dcimsum
sudo -u dcimsum /usr/local/bin/dcimsum admin change-key --data /var/lib/dcimsum
sudo systemctl start dcimsum
```

It makes a new key, seals every stored secret with it, all of them or none, and keeps the key before as
`secret.key.old-<time>`. A backup made until then is still sealed with that one: `restore` finds it there and seals the
secrets of the backup with the key in use. On another machine the old key is given with `--backup-key-file`. Who has the
old key and such a backup has the passwords in it, so change those on the devices too, and delete the old backups with
the old key once they are not needed any more.

A key that every server is given with `--secret-key-file` or `DCIMSUM_SECRET_KEY` changes the same way, with all servers
stopped: `--new-key-file FILE` says where the new one goes, and each server is started with that.

### A lost secret key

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
provider, cluster, NetBox or openDCIM is edited. [Two-step sign-in](sign-in.md#two-step-sign-in) is off for everyone
until they set it up again. dcimsum's own certificate for
[SAML](sign-in.md#certificates-that-change) is another one after it, so SAML providers are given its metadata again.
Neither command runs while a server uses the folder, which holds a lock on `dcimsum.lock` there as long as it runs.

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
backup made before. [Gateways](gateways.md#updates) are updated after the server. With the image, pull the new tag and
start a new container on the same volume:

```sh
docker pull ghcr.io/kanggu12/dcimsum:X.Y.Z
docker rm -f dcimsum
docker run -d --name dcimsum -p 8740:8740 -v dcimsum-data:/data --restart unless-stopped ghcr.io/kanggu12/dcimsum:X.Y.Z
```

## Prometheus

`/metrics` has the health, the open issues and the last readings of every device, what its operating system waits for
and what its BMC says of its supplies, fans and temperatures, what the PDUs, UPSes, cooling units and room sensors say,
the height, the units in use and reserved, the power, the power limit, the weight and the weight limit of every rack,
the state of the clusters and their nodes, and the state of the server itself, with what its database takes and how full
its disk is, in Prometheus' text format. It takes an API token with the role viewer, made on the Account page:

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

At the one address of [several servers](#several-servers) the answer is always that of the server that leads. To see
each of them, name them all and add `params: {each: ["1"]}`: what is of the devices then comes from the one that leads,
and from every server its own state (`dcimsum_leader`, `dcimsum_servers`, `dcimsum_data_disk_free_bytes`).

A reading is left out once the device did not answer the last time or the reading is a day old, so a graph ends where
the machine stopped answering. `dcimsum_device_info` names the site, the room, the rack and the kind of each device,
and the metrics of a rack have the same three names:

```promql
# The power of each rack, in kilowatts: what its PDUs measure when all do and feed it alone, or else its devices.
dcimsum_rack_power_watts / 1000

# The same as a share of the power the rack may draw.
dcimsum_rack_power_watts / dcimsum_rack_power_limit_watts

# The power of the servers of each room alone, by what their BMCs say.
sum by (site, room) (dcimsum_device_power_watts * on (device) group_left (site, room) dcimsum_device_info{kind="server"})

# How much of its rating each PDU carries, and the UPSes that run on their battery.
dcimsum_pdu_power_watts / dcimsum_pdu_rated_watts
dcimsum_ups_on_battery == 1

# The machines whose work waits for a disk more than a fifth of the time.
dcimsum_device_waiting_ratio{resource="io"} > 0.2

# Those that run on a supply less, and those with a sensor within 10 degrees of the limit of its maker.
dcimsum_device_power_supplies{state="failed"} > 0
dcimsum_device_temperature_margin_celsius < 10

# How many machines of each model run which firmware of the BMC.
count by (model, firmware) (dcimsum_device_bmc_info)

# The breakers of the PDUs that carry more than 80% of their rating.
dcimsum_pdu_part_load_ratio{kind="breaker"} > 0.8

# The warmest reading of all room sensors, and any that has found water or smoke.
max(dcimsum_sensor_temperature_celsius)
dcimsum_sensor_found{kind=~"water|smoke"} == 1

# How much warmer the air comes back to each cooling unit than it leaves.
dcimsum_cooling_return_temperature_celsius - dcimsum_cooling_supply_temperature_celsius

# The units of each rack that are free and not reserved.
dcimsum_rack_units - dcimsum_rack_units_used - dcimsum_rack_units_reserved

# The places that missed their target of availability in the last 30 days, and those that used up four fifths of the
# downtime that it allows. Of all devices, of each site, of each room and of each team, by the label of.
dcimsum_availability_ratio < dcimsum_availability_target_ratio
dcimsum_allowed_downtime_used_ratio{of="room"} > 0.8

# How many hours a critical issue takes until it is over, and how many minutes until somebody acknowledged it.
dcimsum_mttr_seconds{of="all"} / 3600
dcimsum_mtta_seconds{of="all"} / 60

# How full the disk with dcimsum's own data is.
1 - dcimsum_data_disk_free_bytes / dcimsum_data_disk_size_bytes

# What each rack can still carry, in kilograms, where the weight of all its devices is recorded.
(dcimsum_rack_weight_limit_kilograms - dcimsum_rack_weight_kilograms)
  and on (site, room, rack) dcimsum_rack_devices_without_weight == 0
```

[deploy/grafana/dcimsum.json](../deploy/grafana/dcimsum.json) is a Grafana dashboard of them: the state of the devices,
the power and the space of each rack, the UPSes, PDUs and cooling units, temperatures, GPUs, the operating systems and
BMCs, and collection. Import it under Dashboards, New, Import.
