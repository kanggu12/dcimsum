# Changelog

All notable changes are listed here. The format follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and
versions follow [semantic versioning](https://semver.org/): a release that adds something raises the minor number, one
that only fixes raises the patch number. Each release's section here is its release notes, and its heading gets the
date when the release is tagged.

## [Unreleased]

### Added

- Consoles: a device's shell over SSH, its serial port through the BMC, and the BMC's own command line, in the browser
  and with `dcimsum console`. They go on when the page is closed, others can watch and take over, and the text can be
  searched and saved. The setting `console.role` says who has them: admins, operators too, or nobody.
- dcimsum can be served under a path of an address that others share, such as `https://example.com/dcim`.

### Changed

- nginx in front of dcimsum needs two more lines to pass consoles on: see [behind a reverse
  proxy](https://github.com/kanggu12/dcimsum/blob/main/docs/install.md#behind-a-reverse-proxy).

## [0.1.0] - 2026-12-21

The first release of dcimsum: a console for server rooms in one binary, which keeps where every device stands and
reads from the devices themselves what each one is. [What dcimsum
does](https://github.com/kanggu12/dcimsum/blob/v0.1.0/docs/features.md) goes through it part by part.

### Added

- Floor plans drawn to scale with tools for rows of racks, walls, doors and cooling, seen from above or in 3D, over a
  picture of the building, and saved as SVG or PNG or printed.
- Racks with their front and back, where devices are dragged to other units and bays, added, copied and moved many at
  once, with undo.
- Collection from servers over SSH without an agent, from BMCs over Redfish or IPMI, and from switches and PDUs over
  SNMP, with jump hosts for SSH and Redfish. Host keys and certificates are pinned on first use.
- A scan of a network for servers and BMCs that are not recorded yet.
- Drift: what is recorded beside what was collected, with the collected value taken into the record for one device or
  many, and the devices unlike the others of their role and model.
- Cables recorded from LLDP and the MAC tables of switches, or by hand, with a diagram of them by switch and rack.
- Readings of load, memory, disks, GPUs, network, power and temperatures for up to 180 days, and `/metrics` for
  Prometheus, with the units and the power limit of every rack.
- Issues found in what was collected, sent to webhooks, Slack, Microsoft Teams and mail, with maintenance windows.
- Power control through the BMC, for one device or many: on, shut down, restart, force off, force restart, the next
  boot device and the identify light. Each order says what the BMC showed afterwards.
- IP networks with their free addresses.
- Import from CSV, XLSX, NetBox and dcimsum files; export to CSV, XLSX, an ssh_config, an Ansible inventory and a
  dcimsum file.
- Users with the roles viewer, operator and admin, API tokens, an audit log, the history of every collected value, and a
  backup of the database every day.
- The data in SQLite with nothing to set up, or in PostgreSQL, MySQL or MariaDB, where further servers can stand by and
  take over when the one at work is gone. A backup of one database goes into any other.
- Sign-in with an OpenID Connect provider such as Keycloak, or with a directory such as Active Directory or OpenLDAP,
  with the role decided by the groups there.
- An HTTP API described by OpenAPI 3.1, and a command line that works with it.
- An MCP server, at `/mcp` and as `dcimsum mcp`, with 49 tools for agents and editors, each within the role of its
  token.
- A setup in the browser or the terminal, pages in English and Korean that need no internet access, and an example data
  center to try.
- Archives for Linux on x64 and arm64, an install script that can be followed by `dcimsum service install` for systemd, a
  container image, Docker Compose files and a Grafana dashboard. Archives, image and chart have signed build records,
  which `gh attestation verify` checks.
- A Helm chart with several servers on one database, an Ingress or an HTTPRoute of the Gateway API, a PostgreSQL made by
  the CloudNativePG operator, and a ServiceMonitor, alert rules and the dashboard for Prometheus and Grafana.
