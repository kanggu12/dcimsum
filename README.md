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

dcimsum keeps the record of a server room: its floor plan, racks, devices, cables and addresses. Then it checks the
record against the machines. It signs in to the servers over SSH, reads their BMCs, and reads switches and PDUs over
SNMP, and it shows what was seen beside what is written down: the serial that changed when a board was swapped, the
cable that goes to another switch port, the node that answers on another address. It is one program with its database
and its pages inside, and it installs nothing on the machines it reads.

## Quick start

On Linux, x64 or arm64, these lines install dcimsum and start it:

```bash
curl -fsSL https://github.com/kanggu12/dcimsum/releases/download/v0.1.0/dcimsum-0.1.0-linux-installer.sh | sh
export PATH="$HOME/.local/bin:$PATH"
dcimsum serve
```

Or with Docker, with the data in a volume:

```bash
docker run -d --name dcimsum -p 8740:8740 -v dcimsum-data:/data ghcr.io/kanggu12/dcimsum:0.1.0
docker logs dcimsum
```

The first start prints a link with a setup code. Open it, make the admin account, and start empty or with an example
data centre to look around in. To collect, add a credential and a rule on the Access page, have the servers of a
network found (Devices, then Find on the network) or give devices their addresses by hand, and press Collect now.

The script puts the binary in `/usr/local/bin` as root and in `~/.local/bin` otherwise, and puts that folder on the
PATH of new terminals; the `export` line does it for the one you have open. [Installing dcimsum](docs/install.md) has
the archives, a systemd service, a reverse proxy, backups and upgrades.

## What it does

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/assets/screen-overview-dark.png">
  <img alt="The overview of a sample data centre. Along the top the devices, the power they draw, the warmest inlet and the rack space, each with its own small drawing. Under it every rack of both rooms with each device in its units, coloured by health: most are blue, a few yellow and red. Below, what needs a look and the open issues with the device, rack and unit of each." src="docs/assets/screen-overview-light.png" width="100%">
</picture>

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/assets/screen-plan-dark.png">
  <img alt="The floor plan of a room being edited. Two rows of racks stand between two cooling units, each drawn with the devices in it, with a column, a UPS and the door of the room. The tool for racks is in hand: a third row of six racks, named C01 to C06, is being drawn with its size under it. The drawing tools are at the left, and the panel at the right holds the first name, the size of the racks, the aisle and which side the front is on." src="docs/assets/screen-plan-light.png" width="100%">
</picture>

<p>
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="docs/assets/screen-plan3d-dark.png">
    <img alt="The same room in 3D, with light and shadow: the racks with their devices in front, coloured by health, the planned ones in outline." src="docs/assets/screen-plan3d-light.png" width="49%">
  </picture>
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="docs/assets/screen-rack-dark.png">
    <img alt="Rack A05 from the front and the rear, each device with its drive bays, name, model and power light, and beside it the units taken, the power drawn and the warmest inlet." src="docs/assets/screen-rack-light.png" width="49%">
  </picture>
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="docs/assets/screen-device-dark.png">
    <img alt="A GPU server now: a dial for the processors, blocks for the memory, bars for the filesystems, traffic in and out, a column and a strip of time for each GPU, watts, and a scale with the inlet temperature." src="docs/assets/screen-device-light.png" width="49%">
  </picture>
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="docs/assets/screen-trends-dark.png">
    <img alt="The last 24 hours of the same server: processors, load, memory with its warning line, and filesystems." src="docs/assets/screen-trends-light.png" width="49%">
  </picture>
</p>

- **Floor plans and racks.** Rooms are drawn to scale, with tools for rows of racks, walls, doors and cooling, and
  seen from above or in 3D, coloured by health, power, inlet temperature or space. Devices are dragged to other units
  and bays or sent to another rack, and a move can be undone.
- **The record against the machines.** Each device shows what is recorded beside what was seen: model, serial,
  hostname, addresses and cables. What disagrees is listed under Drift, and the value seen is taken into the record
  from there.
- **Collection without agents.** One read-only script over SSH, Redfish or IPMI for BMCs, and SNMP for switches and
  PDUs. SSH and Redfish go through jump hosts. A scan of a network lists the servers and BMCs that are not recorded
  yet.
- **Health, trends and alerts.** Load, memory, disks, GPUs, network, power and temperatures, now and over up to 180
  days. A failing disk, a lost GPU or a certificate about to run out is an issue, sent to Slack, Microsoft Teams, a
  webhook or mail. Prometheus reads `/metrics`.
- **Cabling.** Cables are recorded from what LLDP and the switches' MAC tables show, or by hand, and drawn by switch
  and rack.
- **Power through the BMC.** Devices are turned on, shut down or restarted, one or a rack at a time, and each order
  ends with what the BMC showed afterwards.
- **In and out.** Devices come in from CSV, XLSX, NetBox or a dcimsum file, and go out as a spreadsheet, an ssh_config
  or an Ansible inventory. Everything the pages do is in an HTTP API described in OpenAPI 3.1, and a command line
  talks to it.
- **A record of changes.** Roles for people, tokens for scripts, an audit log of every edit, the history of every
  value seen, and a backup of the database every day.

[What dcimsum does](docs/features.md) goes through all of it, part by part.

## How it works

<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="docs/assets/how-it-works-dark.png">
    <img alt="How dcimsum fits together. On the left, people and programs: a browser showing the plan, racks, each machine and what drifted; the command line; scripts using the REST API with a token. They reach one program over HTTP on port 8740. In it: the pages and API, a scheduler that reads load and health every 5 minutes and all the rest every 6 hours or daily, trust in host keys and certificates pinned on first sight, the SQLite database in the data folder, and import of CSV and XLSX lists, dcimsum files and a NetBox. On the right, what it reads without installing anything: servers over SSH with one read-only script, one of them with a serial that differs from the record; servers and BMCs behind jump hosts; BMCs over Redfish and IPMI; and switches and PDUs over SNMP." src="docs/assets/how-it-works-light.png" width="100%">
  </picture>
</p>

dcimsum is a Go program. It keeps its data in SQLite, in one folder, and serves its pages and its API on one port. A
scheduler collects from each device on its own interval: every 6 hours over SSH, the BMC's power and health every 5
minutes and the rest of it once a day, the ports and loads of switches and PDUs every 5 minutes and the rest of them
every 6 hours, by default. A collection run is a job that the pages follow as it goes. The first host key and the first
BMC certificate seen at an address are trusted; a different one later stops collection from that address until an admin
looks. A credential refused three times in a row is not tried again until someone collects by hand, so a wrong password
cannot lock an account. A credential goes only to an address an admin set or confirmed: when an operator changes how a
device is reached, or which credential it gets, collection sends it nothing until an admin confirms. The secrets of the
credentials are encrypted with a key kept beside the database, and never come back out of the API.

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
and PDUs that speak SNMP version 2c or 3: the standard tables, and the own ones of APC and Raritan PDUs. The pages need
a current Chrome, Edge, Firefox or Safari. To try collection without a data centre, [the lab](lab/README.md) starts
pretend equipment in Docker beside a server: a jump host, BMCs that serve the DMTF's Redfish mockups, an IPMI simulator,
a switch and a PDU.

## Documentation

- [What dcimsum does](docs/features.md): every part of it, from the floor plan to the alerts
- [Installing dcimsum](docs/install.md): every way to install, run, back up and upgrade it
- [The lab](lab/README.md): pretend equipment to collect from
- The API: `dcimsum openapi` prints its description, which the server also serves at `/api/v1/openapi.json`

## Contributing

[CONTRIBUTING.md](.github/CONTRIBUTING.md) has how the code fits together, how to build and test it, and what a change
needs. Report a problem in [Issues](https://github.com/kanggu12/dcimsum/issues/new/choose), which asks for what helps
to find it. [CHANGELOG.md](CHANGELOG.md) lists what changed, and security problems are reported as
[SECURITY.md](.github/SECURITY.md) says.

## License

MIT ([LICENSE](LICENSE)). The libraries dcimsum is built from and the fonts in its pages are listed with their licenses
in [THIRD_PARTY_NOTICES.md](docs/THIRD_PARTY_NOTICES.md).
