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
  <a href="https://github.com/kanggu12/dcimsum/releases"><img alt="Release v0.8.0" src="docs/assets/badges/release.svg"></a>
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
  <a href="https://kanggu12.github.io/dcimsum/"><picture>
    <source media="(prefers-color-scheme: dark)" srcset="docs/assets/badges/demo-dark.svg">
    <source media="(prefers-color-scheme: light)" srcset="docs/assets/badges/demo-light.svg">
    <img alt="Try it in the browser" src="docs/assets/badges/demo-light.svg" height="40">
  </picture></a><br>
  An example data center to look around in, with nothing to install.
</p>

<p align="center">
  <img alt="The overview of a sample data center: 111 devices, 80.5 kilowatts, the warmest inlet at 33.9 degrees and 22 percent of the rack space, over every rack of two halls with each device in its units, colored by health. In front of it stands one of the halls in 3D, with its two rows of racks, cooling units, two UPSes and the entrance." src="docs/assets/hero-dark.png" width="100%">
</p>

dcimsum keeps the floor plan, racks, devices, cables and addresses of a server room, and checks them against the
machines. It reads servers over SSH and BMCs, switches and PDUs in the protocols they speak, and shows where what it saw
is not what is written down. Nothing is installed on the machines.

## Quick start

Linux on x64 or arm64:

```bash
curl -fsSL https://github.com/kanggu12/dcimsum/releases/download/v0.8.0/dcimsum-0.8.0-linux-installer.sh | sh
export PATH="$HOME/.local/bin:$PATH"
dcimsum serve
```

Docker:

```bash
docker run -d --name dcimsum -p 8740:8740 -v dcimsum-data:/data ghcr.io/kanggu12/dcimsum:0.8.0
docker logs dcimsum
```

Kubernetes, with Helm:

```bash
helm install dcimsum oci://ghcr.io/kanggu12/charts/dcimsum --version 0.8.0
kubectl logs statefulset/dcimsum
kubectl port-forward service/dcimsum 8740:8740
```

The first start prints a link to a short setup in the browser, which can fill in an example data center to look around
in. [The first days with dcimsum](docs/guide.md) goes on from there, and [Installing](docs/install.md) has systemd,
Docker Compose and the rest.

## What it does

<table>
<tr>
<td width="50%" valign="top">
<img alt="The floor plan being edited: two rows of racks with their devices between two cooling units, one with an alarm, two UPSes at full charge, and a third row of six racks being drawn." src="docs/assets/screen-plan-dark.png" width="100%"><br>
<b>Draw the room</b><br>
Rows of racks, walls, doors and cooling to scale, in 2D and 3D.
</td>
<td width="50%" valign="top">
<img alt="A rack from the front and the rear, each device with its drive bays, name, model and power light, and in its head the circuits and UPSes it is fed from." src="docs/assets/screen-rack-dark.png" width="100%"><br>
<b>Fill the racks</b><br>
Drag devices to other units, with the power and the space beside it.
</td>
</tr>
<tr>
<td width="50%" valign="top">
<img alt="Devices that are not as recorded: a cable in another switch port, another serial, and InfiniBand links of the GPU servers with no cable recorded." src="docs/assets/screen-drift-dark.png" width="100%"><br>
<b>See where the record is wrong</b><br>
The recorded value beside the collected one, taken over with a press.
</td>
<td width="50%" valign="top">
<img alt="All machines by their operating systems: how they are spread over the use of CPU, memory, disk and GPU, each as a cell in the row of its rack, and the ten busiest." src="docs/assets/screen-monitor-os-dark.png" width="100%"><br>
<b>Watch the machines</b><br>
Operating systems for the load, BMCs for the hardware, now and over 180 days.
</td>
</tr>
</table>

- **Finds what is there.** A scan lists the servers and BMCs of a network, LLDP and MAC tables give the cables, and a
  device's model its height, weight and ports. What only you keep, such as a cost center, goes into fields of your own.
- **Finds a place for new servers.** Say how many of which model, and it lists the racks with the units, power, weight
  and feeds for them, and keeps the units until they arrive.
- **Says what broke.** A failing disk, a bad memory module or a lost GPU, from readings or from the logs of BMC and
  kernel, goes to Slack, Teams, mail and others, or opens a ticket in Jira or ServiceNow.
- **Goes easy on the machines.** Twelve reads take one sign-in, a slow machine is read less often, and
  [what a read costs](docs/collection.md#what-a-read-costs) is measured.
- **Opens their consoles**, a shell, the serial port or the screen, in the browser, and turns them on and off through
  the BMC or the PDU outlet.
- **Follows the power** from each UPS through its panels and circuits to the plug, and says what a failure takes down.
- **Reads the room.** Rack PDUs of ten makers down to each breaker and outlet, UPSes, cooling units, and sensors for
  temperature, humidity, water, smoke and doors. A definition made on a page reads those of any other maker.
- **Goes to the rack with you.** Work planned in steps and racks checked from a phone, cables traced through patch
  panels, labels to print, warranties and spare parts.
- **Knows the clusters.** What Kubernetes, Slurm and Prometheus say of a machine stands beside it.
- **Knows your people.** Keycloak and other OpenID Connect or SAML providers, Active Directory and LDAP, with roles by
  group, for all of it or for the rooms and racks of a [team](docs/features.md#teams-and-places).
- **Works with the rest.** An [HTTP API](api/openapi.json), a command line, [119 MCP tools](docs/mcp.md), Prometheus and
  Grafana, CSV, XLSX, Ansible, a NetBox read once or followed, and openDCIM to move from.

[What dcimsum does](docs/features.md) goes through all of it.

## How it works

<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="docs/assets/how-it-works-dark.png">
    <source media="(prefers-color-scheme: light)" srcset="docs/assets/how-it-works-light.png">
    <img alt="How dcimsum fits together. Browsers, the command line, agents over MCP, Prometheus and calendars reach one program on port 8740, which has the pages, the API, sign-in, the scheduler, consoles of shells, serial ports and screens, and the database in it and sends alerts. It reads servers over SSH, also behind jump hosts, BMCs over Redfish and IPMI, switches, PDUs, UPSes, cooling units and room sensors over SNMP, and Kubernetes, Slurm, Prometheus, a NetBox and an openDCIM, with nothing installed on them." src="docs/assets/how-it-works-dark.png" width="100%">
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
in [THIRD_PARTY_NOTICES.md](docs/THIRD_PARTY_NOTICES.md).
