<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="docs/assets/logo-dark.svg">
    <img alt="dcimsum" src="docs/assets/logo-light.svg" width="380">
  </picture>
</p>

<p align="center">
  <b>A console for server rooms, in one file.</b><br>
  Where every machine is, what it is, and whether that is still true.
</p>

<p align="center">
  <a href="https://github.com/kanggu12/dcimsum/actions/workflows/ci.yml"><img alt="CI" src="https://github.com/kanggu12/dcimsum/actions/workflows/ci.yml/badge.svg"></a>
  <a href="https://github.com/kanggu12/dcimsum/releases"><img alt="Release v0.1.0" src="docs/assets/badges/release.svg"></a>
  <a href="LICENSE"><img alt="License: MIT" src="docs/assets/badges/license.svg"></a>
  <img alt="Runs on Linux" src="docs/assets/badges/runs-on.svg">
</p>

<p align="center">
  <a href="#quick-start">Quick start</a> |
  <a href="#what-it-does">What it does</a> |
  <a href="#how-it-works">How it works</a> |
  <a href="#how-it-compares">How it compares</a> |
  <a href="#what-it-runs-on">What it runs on</a> |
  <a href="#documentation">Documentation</a> |
  <a href="#contributing">Contributing</a>
</p>

<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="docs/assets/hero-dark.png">
    <img alt="The overview of a sample data center: 104 devices, 72 kilowatts, the warmest inlet at 34.3 degrees and 22 percent of the rack space, over every rack of two halls with each device in its units, colored by health. In front of it stands one of the halls in 3D, with its two rows of racks, cooling units, batteries and door." src="docs/assets/hero-light.png" width="100%">
  </picture>
</p>

dcimsum keeps the record of a server room, its floor plan, racks, devices, cables and addresses, and checks that record
against the machines. It signs in to the servers over SSH, reads their BMCs, switches and PDUs, and shows what it saw
beside what is written down: the serial that changed with a board, the cable that goes to another switch port, the node
that answers on another address. It is one program with its database and its pages inside, and it installs nothing on
the machines it reads.

## Quick start

On Linux, x64 or arm64, these lines install dcimsum and start it:

```bash
curl -fsSL https://github.com/kanggu12/dcimsum/releases/download/v0.1.0/dcimsum-0.1.0-linux-installer.sh | sh
export PATH="$HOME/.local/bin:$PATH"
dcimsum serve
```

With Docker, the data is in a volume:

```bash
docker run -d --name dcimsum -p 8740:8740 -v dcimsum-data:/data ghcr.io/kanggu12/dcimsum:0.1.0
docker logs dcimsum
```

`docker compose up -d` with [compose.yaml](compose.yaml) does the same. In Kubernetes, with Helm:

```bash
helm install dcimsum oci://ghcr.io/kanggu12/charts/dcimsum --version 0.1.0
kubectl logs statefulset/dcimsum
kubectl port-forward service/dcimsum 8740:8740
```

The first start prints a link. It opens a short setup in the browser: the admin account, then your first room, a list to
import, or an example data center to look around in. `sudo "$(command -v dcimsum)" service install` makes dcimsum a
systemd service that starts with the machine. [Installing and running](docs/install.md) has the setup in a terminal,
Docker Compose, archives, a reverse proxy, backups and upgrades.

## What it does

### Draw the room

Rooms are drawn to scale, with tools for rows of racks, walls, doors, cooling and power, over a picture of the building
if there is one. The same room is there in 3D, and both are colored by health, power, inlet temperature or free space.

<p>
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="docs/assets/screen-plan-dark.png">
    <img alt="The floor plan of a room being edited. Two rows of racks stand between two cooling units, each drawn with the devices in it, with a column, a UPS and the door of the room. The tool for racks is in hand: a third row of six racks, named C01 to C06, is being drawn with its size under it. The drawing tools are at the left, and the panel at the right holds the first name, the size of the racks, the aisle and which side the front is on." src="docs/assets/screen-plan-light.png" width="100%">
  </picture>
</p>

### Fill the racks

Front and rear, down to the drive bays. Devices are dragged to other units or sent to another rack, many at a time, and
a move can be undone. Beside the rack are the units taken, the power drawn and the warmest inlet.

<p>
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="docs/assets/screen-rack-dark.png">
    <img alt="Rack A05 from the front and the rear, each device with its drive bays, name, model and power light, and beside it the units taken, the power drawn and the warmest inlet." src="docs/assets/screen-rack-light.png" width="100%">
  </picture>
</p>

### See where the record is wrong

Collection never overwrites what people wrote down. Where the two disagree, both values are shown with the time, and
the one that was seen goes into the record with a press, for one device or for many. Cables are compared the same way,
from LLDP and the MAC tables of the switches.

<p>
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="docs/assets/screen-drift-dark.png">
    <img alt="The Drift page with three devices: one whose cable goes to another switch port than recorded, one whose serial is another than recorded, and one that still has the host name of a template. Each row has the recorded value, the collected one, since when, and a button that updates the record." src="docs/assets/screen-drift-light.png" width="100%">
  </picture>
</p>

### Watch the machines

Load, memory, disks, GPUs, network, power and temperatures, now and over up to 180 days. A failing disk, a lost GPU or a
certificate about to run out is an issue, sent to Slack, Microsoft Teams, mail or a webhook. Devices are turned on, shut
down or restarted through their BMC, one or a rack at a time, and each order ends with what the BMC showed afterwards.

<p>
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="docs/assets/screen-device-dark.png">
    <img alt="A GPU server now: a dial for the processors, blocks for the memory, bars for the filesystems, traffic in and out, a column and a strip of time for each GPU, watts, and a scale with the inlet temperature." src="docs/assets/screen-device-light.png" width="100%">
  </picture>
</p>

### Connect what you have

| For | There is |
|:---|:---|
| **Sign-in** | Keycloak or another OpenID Connect provider, Active Directory, OpenLDAP or another LDAP directory, with [roles by group](docs/sign-in.md) |
| **Monitoring** | `/metrics` for Prometheus, a Grafana dashboard, a health check for load balancers |
| **Automation** | [An HTTP API](api/openapi.json) with everything the pages do, described in OpenAPI 3.1, and a command line that talks to it |
| **Agents and editors** | [49 tools over MCP](docs/mcp.md): find devices, read their health, change the record, give power orders, as far as the token's role goes |
| **Data in** | A scan of a network for servers and BMCs, CSV, XLSX, NetBox |
| **Data out** | CSV, XLSX, an ssh_config, an Ansible inventory, plans and racks as SVG, PNG or print |
| **Who did what** | An audit log of every edit, the history of every value that was seen, and a backup every day |

[What dcimsum does](docs/features.md) goes through all of it, part by part.

## How it works

<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="docs/assets/how-it-works-dark.png">
    <img alt="How dcimsum fits together. On the left, people and programs: a browser; the command line and scripts over the API; agents and editors over MCP; Prometheus. They reach one program over HTTP on port 8740. In it: the pages and API, sign-in with its own accounts, OpenID Connect, LDAP and Active Directory, a scheduler that reads load and health every 5 minutes and all the rest every 6 hours or daily, trust in host keys and certificates pinned on first sight, the database, which is SQLite in the data folder or PostgreSQL, MySQL or MariaDB, and alerts to Slack, Teams, mail and webhooks. On the right, what it reads without installing anything: servers over SSH with one read-only script, servers and BMCs behind jump hosts, BMCs over Redfish and IPMI, and switches and PDUs over SNMP." src="docs/assets/how-it-works-light.png" width="100%">
  </picture>
</p>

- **One process, one folder.** A Go program with SQLite inside. The folder has the database, the key of the credentials
  and the daily backups.
- **Or a database you run already.** The data can be in PostgreSQL, MySQL or MariaDB instead, and a second server then
  stands by and takes over within seconds. The Helm chart runs both, with the database if there is none yet.
- **Nothing on the machines.** One read-only script over SSH, also through jump hosts, and the protocols that BMCs,
  switches and PDUs speak already.
- **Passwords go where an admin said.** A credential is sent only to an address an admin set or confirmed, and not at
  all once a host key or certificate has changed. They are stored encrypted, and the API never gives them back.
- **No locked accounts.** A credential that a device refused three times in a row rests until someone collects by hand.

[Architecture](docs/architecture.md) has the whole of it: one read from start to end, what is kept and where, measured
sizes, and what happens when something fails.

## How it compares

[NetBox](https://github.com/netbox-community/netbox) models a network's intended state in great depth: circuits,
VLANs, virtual machines, and plugins for much more. It runs on Python with PostgreSQL and Redis, and leaves discovery
to other tools on purpose. [openDCIM](https://github.com/opendcim/openDCIM) draws racks, power and cabling, and polls
switches, power strips and sensors over SNMP; it runs on PHP and MySQL behind a web server. dcimsum covers less of the
network than NetBox and less of the power than openDCIM. What it adds is reading the servers themselves and holding
that against the record, with nothing to set up but one program. It can read a NetBox once, to start from what is
already written down there.

## What it runs on

The server and its command line run on Linux, on x64 and arm64, as one binary or as a container image. It collects from
Linux machines over SSH, any distribution with `/bin/sh`, from BMCs that speak Redfish or IPMI 2.0, and from switches
and PDUs that speak SNMP version 2c or 3, with the standard tables and those of APC and Raritan PDUs. The pages need
a current Chrome, Edge, Firefox or Safari. To try collection without a data center, [the lab](lab/README.md) starts
pretend equipment in Docker beside a server: a jump host, BMCs that serve the DMTF's Redfish mockups, an IPMI simulator,
a switch and a PDU.

## Documentation

| Page | What is in it |
|:---|:---|
| [What dcimsum does](docs/features.md) | Every part, from the floor plan to the alerts |
| [Installing and running](docs/install.md) | The script, Docker, Compose, Helm, systemd, HTTPS, backups, upgrades, removal |
| [Sign-in](docs/sign-in.md) | OpenID Connect and LDAP, step by step: Keycloak, Entra ID, Active Directory, OpenLDAP |
| [MCP server](docs/mcp.md) | Connecting an agent or an editor, and its tools |
| [Architecture](docs/architecture.md) | How it is built, trust and secrets, size and load, availability |
| [The lab](lab/README.md) | Pretend servers, BMCs, a switch and a PDU to collect from |
| The API | `dcimsum openapi` prints its description, and a server has it at `/api/v1/openapi.json` |

## Contributing

[CONTRIBUTING.md](.github/CONTRIBUTING.md) has how the code fits together, how to build and test it, and what a change
needs. Report a problem in [Issues](https://github.com/kanggu12/dcimsum/issues/new/choose), which asks for what helps
to find it. [CHANGELOG.md](CHANGELOG.md) lists what changed, and security problems are reported as
[SECURITY.md](.github/SECURITY.md) says.

## License

MIT ([LICENSE](LICENSE)). The libraries dcimsum is built from and the fonts in its pages are listed with their licenses
in [THIRD_PARTY_NOTICES.md](docs/THIRD_PARTY_NOTICES.md).
