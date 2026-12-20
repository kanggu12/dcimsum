# Installing dcimsum

dcimsum is one binary with its database and web pages built in. It runs on Linux, macOS and Windows, on x64 and
arm64, and as a container image for Linux. Each release on GitHub carries an archive for each system, install scripts
and a checksums file; the image is `ghcr.io/kanggu12/dcimsum`.

- [Linux and macOS](#linux-and-macos)
- [Windows](#windows)
- [From an archive](#from-an-archive)
- [Container](#container)
- [As a systemd service](#as-a-systemd-service)
- [The first start](#the-first-start)
- [Settings](#settings)
- [Alerts](#alerts)
- [Prometheus](#prometheus)
- [Behind a reverse proxy](#behind-a-reverse-proxy)
- [HTTPS without a proxy](#https-without-a-proxy)
- [Backup and restore](#backup-and-restore)
- [Upgrade](#upgrade)
- [Start over](#start-over)
- [Uninstall](#uninstall)

In the commands below, `X.Y.Z` is the release, such as `0.1.0`.

## Linux and macOS

```sh
curl -fsSL https://github.com/kanggu12/dcimsum/releases/download/vX.Y.Z/dcimsum-X.Y.Z-linux-installer.sh | sh
curl -fsSL https://github.com/kanggu12/dcimsum/releases/download/vX.Y.Z/dcimsum-X.Y.Z-macos-installer.sh | sh
```

The script downloads the archive for the system and the processor, checks it against the release's checksums, and puts
the binary in `~/.local/bin`, or in `/usr/local/bin` when run as root. It replaces a dcimsum that is there only once
the new one is downloaded and checked, and leaves it as it was when the disk is full. It starts nothing. When the
folder is not on the PATH, the script adds it for terminals opened from now on, in the start-up files of the user's
shell: `~/.profile` (and `~/.bash_profile` when there is one), with `~/.bashrc` for bash, `~/.zshenv` and
`~/.zprofile` for zsh, `~/.config/fish/conf.d/dcimsum.fish` for fish, `~/.cshrc` or `~/.tcshrc` for csh. Each line
starts with a `# dcimsum` line above it. In the terminal it ran in, `export PATH="$HOME/.local/bin:$PATH"` does it
(for csh the script prints it with setenv).

| Variable | What it sets |
|:---|:---|
| `DCIMSUM_VERSION` | The release to install, instead of the one the script came with. |
| `DCIMSUM_BIN_DIR` | The folder for the binary. |
| `DCIMSUM_NO_PATH` | `1` leaves the shells' start-up files as they are. |
| `DCIMSUM_BASE_URL` | Where to download from instead of GitHub: a mirror laid out as GitHub's releases are, `BASE/vX.Y.Z/dcimsum-X.Y.Z-linux-x64.tar.gz`. |

```sh
curl -fsSL https://github.com/kanggu12/dcimsum/releases/download/vX.Y.Z/dcimsum-X.Y.Z-linux-installer.sh | DCIMSUM_BIN_DIR=/opt/dcimsum/bin sh
```

Then start it with `dcimsum serve`, and open the link it prints ([the first start](#the-first-start)).

## Windows

In PowerShell:

```powershell
[Net.ServicePointManager]::SecurityProtocol = [Net.ServicePointManager]::SecurityProtocol -bor [Net.SecurityProtocolType]::Tls12
irm https://github.com/kanggu12/dcimsum/releases/download/vX.Y.Z/dcimsum-X.Y.Z-windows-installer.ps1 | iex
```

The first line turns on TLS 1.2, which GitHub needs and Windows PowerShell 5.1 leaves off on an older Windows; in a new
window, run it before the command below too.

The script downloads the zip for the processor, checks it against the release's checksums, puts `dcimsum.exe` in
`%LOCALAPPDATA%\Programs\dcimsum` and adds that folder to the user's PATH, and to the PATH of the terminal it ran in. A
dcimsum.exe that a running server uses is moved aside and removed by the next install. It takes `DCIMSUM_VERSION`,
`DCIMSUM_BIN_DIR` and `DCIMSUM_BASE_URL` as the script for Linux does, and `DCIMSUM_NO_PATH=1` to leave the PATH as it
is:

```powershell
$env:DCIMSUM_NO_PATH = '1'; irm https://github.com/kanggu12/dcimsum/releases/download/vX.Y.Z/dcimsum-X.Y.Z-windows-installer.ps1 | iex
```

Then start it with `dcimsum serve`. Its data is in `%LOCALAPPDATA%\dcimsum`.

## From an archive

Download the archive and the checksums file from the release, check one against the other, and put the binary where
you like:

```sh
sha256sum --check --ignore-missing dcimsum-X.Y.Z-checksums.txt
tar -xzf dcimsum-X.Y.Z-linux-x64.tar.gz
sudo install -m 0755 dcimsum-X.Y.Z-linux-x64/dcimsum /usr/local/bin/dcimsum
dcimsum version
```

On macOS, `shasum -a 256 --check --ignore-missing dcimsum-X.Y.Z-checksums.txt` checks it. A browser marks what it
downloads, and macOS then refuses to run the binary, which is not signed;
`xattr -dr com.apple.quarantine dcimsum-X.Y.Z-macos-arm64` takes the mark off the unpacked folder (curl leaves none).
The archive also holds the license, the third-party notices, the changelog and, for Linux, `dcimsum.service` for
systemd. The Windows zips hold `dcimsum.exe`.

## Container

```sh
docker run -d --name dcimsum -p 8740:8740 -v dcimsum-data:/data --restart unless-stopped ghcr.io/kanggu12/dcimsum:X.Y.Z
docker logs dcimsum
```

The image is for x64 and arm64. The server runs as user 65532, not root, with its data in the volume at `/data`; a new
volume gets that owner and mode 0700 from the image. A folder of the host used in its place is given to that user
first, with `sudo chown 65532:65532 FOLDER`. `latest` is the newest release. The settings below go in as
`-e DCIMSUM_...` variables. The same with Compose:

```yaml
services:
  dcimsum:
    image: ghcr.io/kanggu12/dcimsum:X.Y.Z
    ports:
      - "8740:8740"
    volumes:
      - data:/data
    restart: unless-stopped
volumes:
  data:
```

The commands of the binary run in the container too, on a stopped server's volume as well:

```sh
docker run --rm -v dcimsum-data:/data --entrypoint /usr/local/bin/dcimsum ghcr.io/kanggu12/dcimsum:X.Y.Z backup --data /data
```

## As a systemd service

The Linux archives hold `dcimsum.service`, which runs `/usr/local/bin/dcimsum serve --data /var/lib/dcimsum` as a
system user of its own. systemd makes `/var/lib/dcimsum` for that user, closed to others.

```sh
sudo useradd --system --home-dir /var/lib/dcimsum --shell /usr/sbin/nologin dcimsum
sudo install -m 0644 dcimsum-X.Y.Z-linux-x64/dcimsum.service /etc/systemd/system/dcimsum.service
sudo systemctl daemon-reload
sudo systemctl enable --now dcimsum
sudo journalctl -u dcimsum
```

Settings go on the `ExecStart` line as flags, or in a drop-in that `sudo systemctl edit dcimsum` opens:

```ini
[Service]
Environment=DCIMSUM_PUBLIC_URL=https://dcim.example.com
Environment=DCIMSUM_TRUSTED_PROXIES=127.0.0.1
```

The commands that work on the data folder run as that user, so that the files they make stay its own. The binary
goes by its whole path, since sudo on Red Hat systems does not look in `/usr/local/bin`:

```sh
sudo -u dcimsum /usr/local/bin/dcimsum backup --data /var/lib/dcimsum
sudo -u dcimsum /usr/local/bin/dcimsum admin reset-password admin --data /var/lib/dcimsum
```

## The first start

An empty data folder starts the setup. The server makes a setup code, keeps it in `setup-code` in the data folder, and
prints a link with it:

```text
Set up dcimsum by opening:

    http://localhost:8740/setup?code=k7m2-x9qd-4hrt-0bvn-c3ws

The code is also in /var/lib/dcimsum/setup-code.
```

The link opens the setup with the code filled in: only someone with the code can make the first admin. On another
machine, open it with the server's address in place of `localhost`, or set `--public-url` and the link has it. The code
can also be typed by hand, from a console with no clipboard: it has no letters that look alike, and case, dashes and
spaces do not count. The setup then asks for the admin's name and password, a name and time zone for the installation,
and whether to start empty or with the example installation, which `dcimsum remove-example` takes away again. Once the
admin is made, the code file is gone and a restart prints no link.

Where the data is kept when `--data` is not given:

| System | Folder |
|:---|:---|
| Linux, as root | `/var/lib/dcimsum` |
| Linux, as a user | `$XDG_DATA_HOME/dcimsum`, by default `~/.local/share/dcimsum` |
| macOS, as root | `/Library/Application Support/dcimsum` |
| macOS, as a user | `~/Library/Application Support/dcimsum` |
| Windows | `%LOCALAPPDATA%\dcimsum` |
| The container image | `/data` |

The folder holds the database `dcimsum.db`, the key `secret.key` that the stored credentials are encrypted with, and
`backups/`. A folder the server makes is for the account it runs as: mode 0700, or on Windows full control for that
account, SYSTEM and the administrators and nobody else. A folder that is already there keeps the permissions it has. A
forgotten password is set again with `dcimsum admin reset-password USER --data FOLDER`, with the server running or not.

One server uses a data folder at a time. A second one started on the same folder waits half a minute for the first to
stop, as one that takes its place may need, and then ends with a message.

## Settings

Each setting is a flag of `dcimsum serve`, or the environment variable of the same name. A flag wins over the
variable. A variable or flag that dcimsum does not know stops the start with a message.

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
| `--alerts-to-this-host` | `DCIMSUM_ALERTS_TO_THIS_HOST` | `false` | Let alerts go to services on this machine's own loopback addresses. |
| | `DCIMSUM_SECRET_KEY` | | The credentials' key in base64, instead of `secret.key` in the data folder. |

What the server keeps, and for how long, is set on its Settings page or through `PUT /api/v1/settings`. By default it
deletes the history of collected values after 365 days, the record of collection runs after 90 (keeping the last run of
each device and way), the log of alerts after 90 and the audit log after 730. Of the daily backups it keeps the last 7;
a backup made by hand stays in `backups/` until someone deletes it.

## Alerts

An admin adds channels on the Alerts page: a webhook, Slack, Microsoft Teams or mail. Each channel has its own level,
kinds of issue and server rooms, and tells of an issue once it has lasted as long as the channel says. Devices that
fail together, as when a rack loses its power, come as one message. A message that does not get through is sent again
with growing gaps for a day, also after a restart of the server. Quiet times stop the alerts of a device, a rack, a
room or everything while someone works on it.

- Slack: the address of an incoming webhook. Mattermost and Rocket.Chat take the same messages.
- Teams: the address that the Workflows app gives for "Post to a channel when a webhook request is received".
- Mail: a mail server with STARTTLS or TLS; a password is never sent without one of them.
- Webhook: a POST with JSON, which has the issues as fields and as `title` and `text`.

Addresses on private networks are allowed. Addresses on the server's own machine are refused unless it was started
with `--alerts-to-this-host`, since a service that listens there trusts whoever reaches it. Link-local addresses,
where clouds hand out credentials, are always refused, and redirects are not followed. A proxy is taken from
`HTTPS_PROXY`, and a private certificate authority from `SSL_CERT_FILE`.

Every request of a webhook carries an `Idempotency-Key`, which stays the same when a message is sent again because
nobody knows whether it arrived: a receiver that has seen the key has the message already. With a signing secret it
also carries `X-Dcimsum-Timestamp` and `X-Dcimsum-Signature`, the HMAC-SHA256 of the timestamp, a full stop and the
body as it came:

```python
import hashlib, hmac

def is_from_dcimsum(secret: str, headers, body: bytes) -> bool:
    signed = headers["X-Dcimsum-Timestamp"].encode() + b"." + body
    want = "sha256=" + hmac.new(secret.encode(), signed, hashlib.sha256).hexdigest()
    return hmac.compare_digest(want, headers["X-Dcimsum-Signature"])
```

## Prometheus

`/metrics` has the health, the open issues and the last readings of every device, and the state of the server itself,
in Prometheus' text format. It takes an API token with the role viewer, made on the Account page:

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
the machine stopped answering. `dcimsum_device_info` names the room, the rack and the kind of each device:

```promql
# The power of each rack, in kilowatts.
sum by (room, rack) (dcimsum_device_power_watts * on (device) group_left (room, rack) dcimsum_device_info) / 1000
```

## Behind a reverse proxy

dcimsum serves at the root of its address. The proxy passes everything to it, and the event stream at
`/api/v1/events`, which stays open while a page is, goes through as it comes. With nginx:

```nginx
server {
    listen 443 ssl;
    server_name dcim.example.com;
    # ssl_certificate and ssl_certificate_key as for any site.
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
https only, and the log and the audit show the client's address instead of the proxy's:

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

`restore` takes the name of a file in `backups/` or the path of any other, and without one lists what is in `backups/`.
It reads the whole file before it changes anything and refuses a damaged one, one that is not dcimsum's, and one that a
newer version made. The database that was there stays beside the new one as `dcimsum.db.before-<time>`; delete it when
all is well. Everyone signs in again. Users, passwords and API tokens are as they were when the copy was made, so a token
revoked since works again until it is revoked again. On a new machine it makes the data folder, and says so when the
`secret.key` there is not the one the credentials were sealed with: put the old one there before you start the server.

A server refuses to start with a key that does not open the database's credentials. When the key is lost, stop the
server and run `dcimsum admin forget-secrets --data FOLDER` as the user the server runs as, so that the new key is that
user's; for the service:

```sh
sudo systemctl stop dcimsum
sudo -u dcimsum /usr/local/bin/dcimsum admin forget-secrets --data /var/lib/dcimsum
sudo systemctl start dcimsum
```

It empties the stored secrets, keeping the credentials' names and users, and the server starts with a new key; the
secrets are then typed again on the access page. Neither command runs while a server uses the folder, which holds a lock
on `dcimsum.lock` there as long as it runs.

## Upgrade

Run the install script of the new release the way the old one was installed, and start the server again. Installed for
yourself, as in the quick start:

```sh
curl -fsSL https://github.com/kanggu12/dcimsum/releases/download/vX.Y.Z/dcimsum-X.Y.Z-linux-installer.sh | sh
```

Installed for everyone, with the service:

```sh
curl -fsSL https://github.com/kanggu12/dcimsum/releases/download/vX.Y.Z/dcimsum-X.Y.Z-linux-installer.sh | sudo sh
sudo systemctl restart dcimsum
```

The two are separate copies, in `~/.local/bin` and in `/usr/local/bin`, and a terminal takes the first one its PATH
has. To go from the one to the other, remove the old binary, and take the data along: stop the server, then
`sudo cp -a ~/.local/share/dcimsum/. /var/lib/dcimsum/` and `sudo chown -R dcimsum: /var/lib/dcimsum`.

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

Without it, the folder is `~/.local/share/dcimsum` (on macOS `~/Library/Application Support/dcimsum`, on Windows
`%LOCALAPPDATA%\dcimsum`). In a container, remove the container and its volume and run it again.

## Uninstall

Linux, with the service:

```sh
sudo systemctl disable --now dcimsum
sudo rm /etc/systemd/system/dcimsum.service /usr/local/bin/dcimsum
sudo rm -rf /var/lib/dcimsum
sudo userdel dcimsum
```

Without it, remove the binary (`~/.local/bin/dcimsum` or `/usr/local/bin/dcimsum`), the lines under `# dcimsum` in
the shells' start-up files named in [Linux and macOS](#linux-and-macos), and the data folder. The command line keeps
its sign-in in `dcimsum/client.json` in the user's configuration folder (`~/.config` on Linux,
`~/Library/Application Support` on macOS, `%APPDATA%` on Windows); `dcimsum logout` revokes the token and removes it.

Windows: remove `%LOCALAPPDATA%\Programs\dcimsum` and `%LOCALAPPDATA%\dcimsum`, and the first folder from the user's
PATH in the system settings (Environment Variables).

The container:

```sh
docker rm -f dcimsum
docker volume rm dcimsum-data
```
