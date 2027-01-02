# Installing dcimsum

dcimsum is one binary with its database and web pages built in. It runs on Linux, on x64 and arm64, and as a container
image. Each release on GitHub carries an archive for each processor, an install script and a checksums file; the image
is `ghcr.io/kanggu12/dcimsum`.

| To | Take |
|:---|:---|
| look at it first, with nothing installed | [the demo](https://kanggu12.github.io/dcimsum/), which runs in the browser |
| try it on this machine | the [install script](#with-the-install-script), then `dcimsum serve` |
| run it on a server of its own | the install script, then a [systemd service](#as-a-systemd-service) |
| run it beside other containers | the [image](#container) or [Docker Compose](#docker-compose) |
| run it in a cluster | the Helm chart: [dcimsum on Kubernetes](kubernetes.md) |
| install where there is no internet | an [archive](#from-an-archive), or a mirror with `DCIMSUM_BASE_URL` |

Then comes [the first start](#the-first-start) and [setting it up](#setting-it-up). From there on:

- [The first days with dcimsum](guide.md): the room, the devices, the first collection, and the jobs of a week
- [Reading your machines](collection.md): the accounts and ports that servers, BMCs and switches need
- [Running dcimsum](running.md): settings, PostgreSQL and MySQL, a second server, HTTPS, backups, upgrades
- [Connecting dcimsum to other systems](connections.md): alerts and tickets, clusters, NetBox, openDCIM

To take it off again, or to begin anew: [Start over](#start-over), [Uninstall](#uninstall).

In the commands below, `X.Y.Z` is the release, such as `0.20.0`.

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
is set), `~/.cshrc` or `~/.tcshrc` for csh. Each line starts with a `# dcimsum` line above it. In the terminal it ran
in, `export PATH="$HOME/.local/bin:$PATH"` does it (for csh the script prints it with setenv).

| Variable | What it sets |
|:---|:---|
| `DCIMSUM_VERSION` | The release to install, instead of the one the script came with. |
| `DCIMSUM_BIN_DIR` | The folder for the binary. |
| `DCIMSUM_NO_PATH` | `1` leaves the shells' start-up files as they are. |
| `DCIMSUM_BASE_URL` | Where to download from instead of GitHub: a mirror laid out as GitHub's releases are, `BASE/vX.Y.Z/dcimsum-X.Y.Z-linux-x64.tar.gz`. |

```sh
curl -fsSL https://github.com/kanggu12/dcimsum/releases/download/vX.Y.Z/dcimsum-X.Y.Z-linux-installer.sh | DCIMSUM_BIN_DIR=/opt/dcimsum/bin sh
```

Behind a proxy that is named in `HTTPS_PROXY`, `sudo` has to be given it, as it passes on none of the terminal's
variables: `| sudo HTTPS_PROXY="$HTTPS_PROXY" sh`.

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

The archive also holds the license, the third-party notices, the changelog and `dcimsum.service` for systemd. The binary
has the first two in it as well, for wherever it goes alone: `dcimsum licenses` prints them. A signed record says which
commit and workflow built each file of a release, and the GitHub CLI checks a download against it: `gh attestation
verify dcimsum-X.Y.Z-linux-x64.tar.gz --repo kanggu12/dcimsum`.

## Container

```sh
docker run -d --name dcimsum -p 8740:8740 -v dcimsum-data:/data --restart unless-stopped ghcr.io/kanggu12/dcimsum:X.Y.Z
docker logs dcimsum
```

The image is for x64 and arm64. The server runs as user 65532, not root, with its data in the volume at `/data`; a new
volume gets that owner and mode 0700 from the image. A folder of the host used in its place is given to that user first,
with `sudo chown 65532:65532 FOLDER`. The [settings](running.md#settings) go in as `-e DCIMSUM_...` variables. With
`--read-only` the container also needs `--tmpfs /tmp`, for the temporary files of the database.

| Tag | What it is |
|:---|:---|
| `X.Y.Z` | one release, which stays as it is |
| `X.Y` | the newest fix of that release, from 0.12 on |
| `latest` | the newest release, which a fix of an older one does not become |

`docker ps` says `healthy` once the server answers. The image has Docker ask `dcimsum status` every 30 seconds, which finds
the server in the container and its address, whatever flags it was started with; for a [gateway](gateways.md) it is whether
that is connected.

The commands of the binary run in the container too, on a stopped server's volume as well:

```sh
docker run --rm -v dcimsum-data:/data --entrypoint /usr/local/bin/dcimsum ghcr.io/kanggu12/dcimsum:X.Y.Z backup --data /data
```

The image has a signed record as the archives do: `gh attestation verify oci://ghcr.io/kanggu12/dcimsum:X.Y.Z --repo
kanggu12/dcimsum`. It also has a list of what is in it (an SBOM, in the SPDX format) for each processor: the Go modules
in the program and the Debian packages under it. What the web pages are made of is in the notices, which are in the image
at `/usr/share/doc/dcimsum`:

```sh
docker buildx imagetools inspect ghcr.io/kanggu12/dcimsum:X.Y.Z --format '{{json .SBOM}}'
docker run --rm ghcr.io/kanggu12/dcimsum:X.Y.Z licenses
```

## Docker Compose

[compose.yaml](../compose.yaml) runs the image with its data in a volume, a read-only file system and no capabilities.
The file alone is enough:

```sh
curl -fsSLO https://raw.githubusercontent.com/kanggu12/dcimsum/vX.Y.Z/compose.yaml
docker compose up -d --wait --wait-timeout 120
docker compose logs dcimsum
```

`--wait` comes back once the server answers, or after two minutes when it does not: the log then says why. What the file
passes on to dcimsum it takes from the shell or from a file named `.env` beside it:

```sh
DCIMSUM_VERSION=X.Y.Z
DCIMSUM_PUBLIC_URL=https://dcim.example.com
DCIMSUM_TRUSTED_PROXIES=192.0.2.10
```

`DCIMSUM_VERSION` is the release, `latest` when it is not set, `DCIMSUM_SECRET_KEY` the key for the stored passwords and
`DCIMSUM_DATABASE_URL` a [database](running.md#the-database) of your own. Any other [setting](running.md#settings) goes
under `environment` in the file. For a new release, change `DCIMSUM_VERSION` and run `docker compose pull` and `docker
compose up -d`. To put a backup back:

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
docker compose -f postgres.yaml up -d --wait --wait-timeout 120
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

`docker compose -f compose.yaml -f deploy/compose/build.yaml up -d --build` in the same folder builds it and starts it.
For a registry of your own, with both processors in one image:

```sh
docker buildx build --platform linux/amd64,linux/arm64 -t registry.example.com/dcimsum:X.Y.Z --build-arg VERSION=vX.Y.Z --push .
```

## As a systemd service

```sh
sudo ~/.local/bin/dcimsum service install
```

This makes dcimsum a service that starts with the machine, from the binary the install script or the archive gave you,
wherever it is. It copies the binary to `/usr/local/bin/dcimsum`, makes the system user `dcimsum`, writes
`/etc/systemd/system/dcimsum.service`, starts the service, waits until it answers and prints the link that sets it up.
The data is in `/var/lib/dcimsum`, closed to everyone but that user and root.

Its flags are the [settings](running.md#settings), the same as those of `dcimsum serve`:

```sh
sudo /usr/local/bin/dcimsum service install --listen 127.0.0.1:8740 --public-url https://dcim.example.com --trusted-proxies 127.0.0.1
```

They are kept in a drop-in, `/etc/systemd/system/dcimsum.service.d/settings.conf`. Run again, the command brings the
service up to date: with a new binary after an [upgrade](running.md#upgrade), and with the flags given this time. A
setting not named stays as it is, and one given empty, as in `--public-url ""`, goes back to its default. What a setting
needs of systemd is written with it:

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
server running or not, and `dcimsum admin reset-second-step USER` lets in someone who has lost their phone and their
[recovery codes](sign-in.md#two-step-sign-in).

One server uses a data folder at a time, and each of [several servers](running.md#several-servers) has a folder of its
own. A second one started on the same folder waits half a minute for the first to stop, so that a restart works, and
then ends with a message.

## Setting it up

Setup makes the first admin and gives the installation a name and a time zone. Only someone with the setup code can do
it.

**In a browser**, the link opens the setup with the code filled in. The code can also be typed by hand, from a console
with no clipboard: it has no letters that look alike, and case, dashes and spaces do not count. After the admin, the
name and the time zone, it asks how to begin: with a new server room, for which it takes the size and the number of
racks and draws them, and then how power comes to them; with a list or another tool's record to import; or with the
example data center, which can be deleted at any time. Then it takes the accounts with which dcimsum reads the servers
and the BMCs, and looks for those in the networks you name. Each of these can be skipped and made later.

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
and make it again as in [The database](running.md#the-database), and start the server.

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

Files you put in `/etc/dcimsum` yourself are yours to remove, and so is a [database](running.md#the-database) elsewhere.

Without it, remove the binary (`~/.local/bin/dcimsum` or `/usr/local/bin/dcimsum`), the lines under `# dcimsum` in
the shells' start-up files named in [With the install script](#with-the-install-script), and the data folder. The
command line keeps its sign-in in `~/.config/dcimsum/client.json`; `dcimsum logout` revokes the token and removes it.

The container:

```sh
docker rm -f dcimsum
docker volume rm dcimsum-data
```
