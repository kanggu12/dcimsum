<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="docs/assets/logo-dark.svg">
    <source media="(prefers-color-scheme: light)" srcset="docs/assets/logo-light.svg">
    <img alt="dcimsum" src="docs/assets/logo.svg" width="380">
  </picture>
</p>

<p align="center">
  <b>A console for server rooms, in one file.</b><br>
  Where every machine is, what it is, and whether that is still true.
</p>

<p align="center">
  <a href="https://github.com/kanggu12/dcimsum/actions/workflows/ci.yml"><img alt="CI" src="https://github.com/kanggu12/dcimsum/actions/workflows/ci.yml/badge.svg"></a>
  <a href="https://github.com/kanggu12/dcimsum/releases"><img alt="Release v0.20.2" src="docs/assets/badges/release.svg"></a>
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
    <source media="(prefers-reduced-motion: reduce)" srcset="docs/assets/hero-still-dark.webp">
    <img alt="A server room in 3D that turns slowly: four rows of racks with every device in its units, between cooling units, first colored by health, then by the temperature of the air at their inlets, then by the power they draw. Over it stand the open issues with their tickets, and the figures of a sample data center: 764 devices, 704 kilowatts, the warmest inlet at 33 degrees and 70 percent of the rack space." src="docs/assets/hero-dark.webp" width="100%">
  </picture>
</p>

<p align="center">
  <a href="https://kanggu12.github.io/dcimsum/"><picture>
    <source media="(prefers-color-scheme: dark)" srcset="docs/assets/badges/demo-dark.svg">
    <source media="(prefers-color-scheme: light)" srcset="docs/assets/badges/demo-light.svg">
    <img alt="Try it in the browser" src="docs/assets/badges/demo-light.svg" height="40">
  </picture></a><br>
  An example data center to look around in, with nothing to install.
</p>

dcimsum keeps the floor plan, racks, devices, cables and addresses of a server room, and checks them against the
machines. It reads servers over SSH and BMCs, switches and PDUs in the protocols they speak, and shows where what it saw
is not what is written down. Nothing is installed on the machines.

## Quick start

Linux on x64 or arm64:

```bash
curl -fsSL https://github.com/kanggu12/dcimsum/releases/download/v0.20.2/dcimsum-0.20.2-linux-installer.sh | sh
export PATH="$HOME/.local/bin:$PATH"
dcimsum serve
```

Docker:

```bash
docker run -d --name dcimsum -p 8740:8740 -v dcimsum-data:/data ghcr.io/kanggu12/dcimsum:0.20.2
docker logs dcimsum
```

Kubernetes, with Helm:

```bash
helm install dcimsum oci://ghcr.io/kanggu12/charts/dcimsum --version 0.20.2
kubectl logs statefulset/dcimsum
kubectl port-forward service/dcimsum 8740:8740
```

The first start prints a link to a setup in the browser that draws the first room and its power and finds the devices in
your network, or fills in an example data center to look around in. [The first days with dcimsum](docs/guide.md) goes on from there, and [Installing](docs/install.md) has systemd,
Docker Compose and the rest.

## What it does

<table>
<tr>
<td width="50%" valign="top">
<img alt="The dashboard: the devices, power, warmest inlet and rack space in four figures, every device of a room's racks colored by health, the open issues, the last day of power and air, and what else needs a look." src="docs/assets/readme-dash-dark.webp" width="100%"><br>
<b>See all of it at once</b><br>
A dashboard as high as your window, with every device in its rack.
</td>
<td width="50%" valign="top">
<img alt="The display mode, to be read from across a room: the room in 3D in the middle with a sign over each rack that something is wrong in, how long something has been critical, the power, the warmest inlet and the devices that answer at the left, and the open issues at the right." src="docs/assets/readme-wall-dark.webp" width="100%"><br>
<b>Put it on the wall</b><br>
A display mode for a large screen, which shows a new critical issue over all else.
</td>
</tr>
<tr>
<td width="50%" valign="top">
<img alt="The floor plan being edited: the tools at the left, and the room turned so that its four rows of twelve racks stand upright, colored by health, between the cooling units, the UPSes and the sensors with what they read. Its walls are hatched, and along two of them stand the lengths of the rows, the aisles and the room in millimeters." src="docs/assets/readme-plan-dark.webp" width="100%"><br>
<b>Draw the room</b><br>
To scale and dimensioned in millimeters, in 2D and 3D, and printed as a sheet.
</td>
<td width="50%" valign="top">
<img alt="A rack of 20 units from the front and the rear: two switches and a patch panel with their ports, servers, a GPU server and a storage with their drive bays, each with its name, model and power light." src="docs/assets/readme-rack-dark.webp" width="100%"><br>
<b>Fill the racks</b><br>
Drag a device to another unit; space, power and weight add up beside it.
</td>
</tr>
<tr>
<td width="50%" valign="top">
<img alt="All machines by their operating systems: how they are spread over the use of CPU, memory, disk and GPU, with the median and the highest of each." src="docs/assets/readme-os-dark.webp" width="100%"><br>
<b>Watch all machines</b><br>
Load, memory, disks and GPUs of every one of them on a page.
</td>
<td width="50%" valign="top">
<img alt="One GPU server: how busy each of its eight GPUs is now and was over a day, its power of 5,913 watts, low while no job ran, and the temperature of its inlet." src="docs/assets/readme-inside-dark.webp" width="100%"><br>
<b>Look inside one</b><br>
Each GPU, disk, fan and power supply, now and over 180 days.
</td>
</tr>
<tr>
<td width="50%" valign="top">
<img alt="What happens when UPS-A fails: two machines go dark and 627 are down to one feed, on the floor plan and by name, and the load that moves to UPS-B." src="docs/assets/readme-power-dark.webp" width="100%"><br>
<b>Know what a failure takes down</b><br>
Every cord followed to its UPS, and what goes dark or loses a feed without it.
</td>
<td width="50%" valign="top">
<img alt="Devices that are not as recorded: a cable in another switch port, another serial, and InfiniBand links of the GPU servers with no cable recorded." src="docs/assets/readme-drift-dark.webp" width="100%"><br>
<b>Catch what changed</b><br>
The recorded value beside the collected one, taken over with a press.
</td>
</tr>
<tr>
<td width="50%" valign="top">
<img alt="How dependable all devices were over 30 days: the availability against its target, the downtime that is left, MTTR, MTTA and MTBF, and under them the downtime of twelve months." src="docs/assets/readme-reliability-dark.webp" width="100%"><br>
<b>Say how dependable it was</b><br>
Availability against a target, MTTR and MTBF, for each room and team.
</td>
<td width="50%" valign="top">
<img alt="The figures of an outage of 2 hours and 56 minutes, and under them a bar for each of the first eight of 14 devices that were down, over the same hours." src="docs/assets/readme-rca-dark.webp" width="100%"><br>
<b>Learn from an outage</b><br>
An RCA begun from its issues, with the timeline filled in and the actions followed.
</td>
</tr>
<tr>
<td width="50%" valign="top">
<img alt="An RMA of a disk that failed: three of its five steps are done and six days are left to return the old part, with the serial numbers of both, what the kernel said of it, and the numbers and addresses of the vendor." src="docs/assets/readme-rma-dark.webp" width="100%"><br>
<b>Send a part back</b><br>
From the issue to the last parcel, with the statement that the vendor asks for.
</td>
<td width="50%" valign="top">
<img alt="The energy of a site in a month: 652,754 kilowatt-hours for the facility and 511,565 for the IT equipment, a PUE of 1.28, the cost and the CO2, over the bars of twelve months." src="docs/assets/readme-energy-dark.webp" width="100%"><br>
<b>Add up the month</b><br>
The energy, PUE, cost and CO2 of each site and room, on one sheet to hand in.
</td>
</tr>
</table>

- **Finds what is there.** A scan lists the servers and BMCs of a network, LLDP and MAC tables give the cables, and a
  device's model its height, weight and ports. What only you keep, such as a cost center, goes into fields of your own.
- **Finds a place for new servers.** Say how many of which model, and it lists the racks with the units, power, weight
  and feeds for them, and keeps the units until they arrive.
- **Says what broke.** A failing disk, a bad memory module or a lost GPU, from readings or from the logs of BMC and
  kernel, goes to Slack, Teams, mail and others, or opens a ticket in Jira or ServiceNow.
- **Keeps firmware in step.** Which versions of BIOS, BMC, switch, disk and GPU each model runs, and the devices that
  have another one than you [want](docs/features.md#firmware).
- **Goes easy on the machines.** Twelve reads take one sign-in, a slow machine is read less often, and
  [what a read costs](docs/collection.md#what-a-read-costs) is measured.
- **Reaches other sites.** A [gateway](docs/gateways.md) there connects out to the server, so that nothing has to be let
  in, and goes on reading while its line is cut.
- **Opens their consoles** in the browser, a shell, the serial port (Serial over LAN) or the screen, and turns them on
  and off through the BMC or the PDU outlet.
- **Reads the room.** Rack PDUs of ten makers down to each breaker and outlet, UPSes, cooling units, and sensors for
  temperature, humidity, water, smoke and doors. A definition made on a page reads those of any other maker.
- **Learns from yours.** What a device answered comes as [one file](docs/collection.md#when-a-device-is-read-wrong) with
  its names, addresses and secrets replaced, for a report about one that is read wrong.
- **Goes to the rack with you.** Work planned in steps and racks checked from a phone, cables traced through patch
  panels, [labels](docs/features.md#patch-panels-and-labels) designed and sent to a label printer, warranties and spare
  parts.
- **Keeps what you write.** Notes, steps and reports are [written](docs/features.md#texts) with headings, checklists, tables
  and pictures, and are Markdown underneath.
- **Keeps track of what leaves.** A disposal certificate for each device, with what was done to each of its disks.
- **Knows the clusters.** What Kubernetes, Slurm and Prometheus say of a machine stands beside it.
- **Knows your people.** Keycloak and other OpenID Connect or SAML providers, Active Directory and LDAP, with roles by
  group, for all of it or for the rooms and racks of a [team](docs/features.md#teams-and-places).
- **Works with the rest.** An [HTTP API](api/openapi.json), a command line, [153 MCP tools](docs/mcp.md), Prometheus and
  Grafana, CSV, XLSX, Ansible, a NetBox read once or followed, and openDCIM to move from.

[What dcimsum does](docs/features.md) goes through all of it.

## How it works

<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="docs/assets/how-it-works-dark.png">
    <source media="(prefers-color-scheme: light)" srcset="docs/assets/how-it-works-light.png">
    <img alt="Browsers, the command line and scripts, agents and editors over MCP, Prometheus and calendars all reach dcimsum on its one port, 8740. In the program are the pages and the API, sign-in with own accounts, OpenID Connect, SAML and LDAP, who sees what by roles, sites, rooms and teams, a scheduler that reads 32 devices at once by each way, consoles, and the database. Over SSH it reads the servers of a rack, over Redfish and IPMI their BMCs, and over SNMP switches, PDUs, room sensors and UPSes, all of them through a gateway or jump hosts where they are in another network; over HTTPS or SSH Kubernetes, Slurm and Prometheus every minute, and a NetBox or an openDCIM. It tells of issues in Slack, Teams, Discord, PagerDuty, Telegram, ntfy, mail and webhooks, and opens tickets in Jira and ServiceNow." src="docs/assets/how-it-works-dark.png" width="100%">
  </picture>
</p>

One program has the pages, the API and the database in it. The data can also be in PostgreSQL, MySQL or MariaDB, where
several servers work on it at once and go on when one is gone. A credential is stored encrypted and goes only to an
address that an admin confirmed. [Architecture](docs/architecture.md) has the rest, with measured sizes and what happens
when something fails.

## How it compares

[NetBox](https://github.com/netbox-community/netbox) describes the network a site should have in far more depth, and
leaves finding out what is there to other tools. [openDCIM](https://github.com/opendcim/openDCIM) keeps much the same
record as dcimsum, entered by hand. dcimsum reads the servers themselves and holds that against the record, and it can
start from what a NetBox or an openDCIM has.

## What it runs on

Linux on x64 or arm64, or a container. It collects from Linux machines over SSH, from BMCs with Redfish or IPMI 2.0, and
from switches, PDUs, UPSes, cooling units and room sensors with SNMP 2c or 3. [The lab](lab/README.md) has pretend ones
in Docker.

## Documentation

- [The first days](docs/guide.md): what to put in first, and the jobs of a week
- [What dcimsum does](docs/features.md): every part, from the floor plan to the alerts
- [Installing](docs/install.md), also [on Kubernetes](docs/kubernetes.md)
- [Reading your machines](docs/collection.md): accounts, sudo and ports, the makers of PDUs and sensors, what a read
  costs, and what a failed collection means
- [Gateways](docs/gateways.md): machines of another site or a management network
- [Running](docs/running.md): settings, PostgreSQL and MySQL, several servers, HTTPS, backups, upgrades
- [Connecting](docs/connections.md): alerts, clusters, NetBox, openDCIM
- [Sign-in](docs/sign-in.md): Keycloak, Entra ID, SAML, Active Directory and OpenLDAP
- [MCP server](docs/mcp.md): connecting an agent or an editor, and its tools
- [Architecture](docs/architecture.md): how it is built, trust and secrets, size and load

## Contributing

[CONTRIBUTING.md](.github/CONTRIBUTING.md) has how the pieces fit, how to build and test, and what a change needs.
Report a problem in [Issues](https://github.com/kanggu12/dcimsum/issues/new/choose), which asks for what helps to find
it; see what changed in [CHANGELOG.md](CHANGELOG.md), and report security problems as [SECURITY.md](.github/SECURITY.md)
says.

## License

MIT ([LICENSE](LICENSE)). The libraries dcimsum is built from and the fonts in its pages are listed with their licenses
in [THIRD_PARTY_NOTICES.md](docs/THIRD_PARTY_NOTICES.md), and `dcimsum licenses` prints them all.
