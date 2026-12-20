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
  <img alt="Runs on Linux, macOS and Windows" src="docs/assets/badges/runs-on.svg">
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

Paste the lines for your system: they install dcimsum and start it.

Linux, x64 or arm64:

```bash
curl -fsSL https://github.com/kanggu12/dcimsum/releases/download/v0.1.0/dcimsum-0.1.0-linux-installer.sh | sh
export PATH="$HOME/.local/bin:$PATH"
dcimsum serve
```

macOS, Apple silicon or Intel:

```bash
curl -fsSL https://github.com/kanggu12/dcimsum/releases/download/v0.1.0/dcimsum-0.1.0-macos-installer.sh | sh
export PATH="$HOME/.local/bin:$PATH"
dcimsum serve
```

Windows, in PowerShell:

```powershell
[Net.ServicePointManager]::SecurityProtocol = [Net.ServicePointManager]::SecurityProtocol -bor [Net.SecurityProtocolType]::Tls12
irm https://github.com/kanggu12/dcimsum/releases/download/v0.1.0/dcimsum-0.1.0-windows-installer.ps1 | iex
dcimsum serve
```

Docker, with the data in a volume:

```bash
docker run -d --name dcimsum -p 8740:8740 -v dcimsum-data:/data ghcr.io/kanggu12/dcimsum:0.1.0
docker logs dcimsum
```

The first start prints a link with a setup code. Open it, make the admin account, and start empty or with an example
data centre to look around in. To collect, add a credential and a rule on the Access page, have the servers of a
network found (Devices, then Find on the network) or give devices their addresses by hand, and press Collect now. The
script puts the binary in `/usr/local/bin` as root and in `~/.local/bin`
otherwise, and puts that folder on the PATH of new terminals; the `export` line does it for the one you have open.
[Installing dcimsum](docs/install.md) has the archives, a systemd service, a reverse proxy, backups and upgrades.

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

- **The room as it stands.** Sites, rooms drawn to scale on a tile grid, racks in rows, and devices in their units,
  front or rear, as wide as the rack or side by side in bays, as the nodes of a chassis are. The plan is seen from
  above, with the devices drawn in each rack, or in 3D, and coloured by health, power, inlet temperature or space.
- **A plan that is drawn.** One drag lays a row of racks, named and numbered, or several rows that face each other
  over their aisles. Walls, zones, doors, columns, cooling units and UPS cabinets are drawn to size, and edges snap to
  what stands near them. Rows are copied, lined up, spaced and numbered at once, distances are read off the drawing,
  and all of it can be undone until it is saved in one step. A rack put where something stands is marked on the floor
  and named beside it. A drawing left unsaved is offered again the next time, the names of who else has the room open
  stand beside its name, and two people changing the same rack get asked whose version to keep.
- **A plan to start from and to take along.** A picture of the building goes under the plan, brought to scale by
  dragging along a distance that is known. The plan is saved as SVG or PNG, or printed, painted by health, power or
  whatever is on the screen.
- **Racks that are rearranged.** A device is dragged to other units or to another bay, or moved with the arrow keys;
  what is in its way turns red, and a move can be undone. A new device, one that waits outside or a numbered row of
  them goes into the units pressed, several go to another rack together, and a rack is copied with what is in it. The
  front shows each device's model, power, inlet temperature, role or drift. All racks are listed with their units,
  power and warmest inlet, and a PDU with the device in each outlet and its load against its rating. A rack is printed
  for its door, with a QR code of its page.
- **The record against the machines.** Each device's page puts what is on record beside what was seen: maker, model,
  serial, hostname, addresses, and for every port the cable on record beside the neighbour LLDP sees. Where they
  disagree, the device is listed under Drift until one side is fixed; when the machine is right, the value seen is
  taken into the record from that list, for one device or many. The same page finds the serial that two devices have,
  and the node whose kernel, BIOS or memory is unlike the others of its model.
- **The cabling.** Cables are recorded from what LLDP sees, one or many at once, and drawn by switch and rack. A switch
  that nothing is collected from still has its ports, as the machines plugged into it see them. A machine that does
  not speak LLDP is found by its MAC address, in the tables of the switches.
- **Collection without agents.** Over SSH it runs one read-only script: hardware, the operating system, disks, GPUs,
  InfiniBand ports, network addresses and neighbours, listening ports and services. It reads what it can as the
  account it signs in with, and uses sudo for the rest when the credential says the account has it. BMCs are read
  over Redfish or IPMI: power, health, power supplies, drives, firmware and the event log. SSH and Redfish go through
  jump hosts, and the same private address can be two machines behind two of them. IPMI and SNMP are UDP, which SSH
  does not carry: those need a way from the dcimsum server itself.
- **Switches and PDUs.** Over SNMP, version 2c or 3, a switch gives its ports with their speed, traffic and errors, its
  VLANs, neighbours and PoE, and a PDU the watts and amps of the whole and of each outlet that measures them. Power
  supplies, fans and temperatures become issues like those of a server.
- **Machines found, not typed in.** Give a network and dcimsum lists the SSH servers and BMCs that answer there, also
  behind jump hosts. With a credential picked for it, it signs in once to each and knows the model and the serial, puts
  a server and its BMC together, and says which are recorded already and which moved to another address. The rest are
  named, given a role and added at once.
- **Power through the BMC.** Devices are turned on, shut down, restarted or forced, one, several or a rack at a time,
  from the pages, the command line or the API. What a machine starts from next and its identify light are set the same
  way. Each order ends with what the BMC then showed: done and seen, or sent and not seen. Several machines start a
  few seconds apart. A setting says whether admins alone may do it or operators too.
- **How each machine is doing.** Load, memory, disks, GPUs, network, power and temperatures, now and over up to 180
  days, each drawn in the form that fits it: a GPU server has a strip of time for each card. A rack adds up what its
  devices draw, and the front page shows every device of every rack by health, load, power or inlet temperature.
- **A short way to everything.** `/` or Ctrl+K opens a search from any page: racks and devices by name, serial or
  address, what was looked at last, every page, and what can be added. Serials, addresses and the SSH command of a
  machine, jump hosts included, are copied with a press.
- **History.** Every change of a value seen is kept with its time, for a year, and every edit by a person goes into the
  audit log, for two; the Settings page changes both.
- **Alerts where people are.** Issues go to a webhook, Slack, Microsoft Teams or mail, each channel with its own level,
  kinds and rooms. A rack that loses its power is one message and not thirty, a message that does not get through is
  tried again for a day, and a quiet time keeps a device, a rack or a room silent while someone works on it. The
  health and the last readings of every device are at `/metrics` for Prometheus.
- **In and out.** Devices come in from a spreadsheet (CSV or XLSX, with the columns matched on the page), from a
  dcimsum file, or from a NetBox, read once. The whole record, or one room of it, goes out as one JSON file, and any
  filtered list of devices as a spreadsheet, an ssh_config or an Ansible inventory. The database is backed up every day.
- **People and programs.** Admins, operators and viewers; API tokens for scripts; an HTTP API described in OpenAPI
  3.1, and a command line that talks to it from any machine.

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

The server runs on Linux, macOS and Windows, on x64 and arm64, and as a container image for Linux. It collects from
Linux machines over SSH, any distribution with `/bin/sh`, from BMCs that speak Redfish or IPMI 2.0, and from switches
and PDUs that speak SNMP version 2c or 3: the standard tables, and the own ones of APC and Raritan PDUs. The pages need
a current Chrome, Edge, Firefox or Safari. To try collection without a data centre, [the lab](lab/README.md) starts
pretend equipment in Docker beside a server: a jump host, BMCs that serve the DMTF's Redfish mockups, an IPMI simulator,
a switch and a PDU.

## Documentation

- [Installing dcimsum](docs/install.md): every way to install, run, back up and upgrade it
- [The lab](lab/README.md): pretend equipment to collect from
- [Changes](CHANGELOG.md), [security](.github/SECURITY.md), [third-party notices](docs/THIRD_PARTY_NOTICES.md)
- The API: `dcimsum openapi` prints its description, which the server also serves at `/api/v1/openapi.json`

## Contributing

Bug reports and pull requests are welcome. [CONTRIBUTING.md](.github/CONTRIBUTING.md) says how to build it, run the
tests and the lab, and where things are in the code.

## License

MIT. The fonts in the pages, Pretendard, JetBrains Mono and Unbounded, are under the SIL Open Font License 1.1.
