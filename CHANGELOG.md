# Changelog

All notable changes are listed here. The format follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and
versions follow [semantic versioning](https://semver.org/): a release that adds something raises the minor number, one
that only fixes raises the patch number. Each release's section here is its release notes, and its heading gets the
date when the release is tagged.

## [0.2.1] - 2026-12-21

A fix release: moves taken back by the keys on a rack's page, an IPMI console that could stand still, the audit log on
MariaDB 13.1, and four pages where a button was out of sight, or a pane out of line, at some window widths.

### Fixed

- On a rack's page and in its row, Ctrl+Z pressed twice at once took one move back, and pressed as a device was put down
  it took none. Each now waits for the one before.
- An IPMI serial console could stand still for good when the network lost the BMC's packets for a few seconds while the
  machine printed: once their numbers had gone more than half way round, the BMC and dcimsum sent one packet back and
  forth thousands of times a second, with nothing shown. The console now opens the port again, says that some output is
  missing, and goes on.
- On MariaDB 13.1 the audit log, narrowed to a kind of thing and what was done to it, could be empty: the server's filter
  of row ids gave no rows when they were read newest first. dcimsum leaves that filter off on MariaDB.
- In the list of jobs, Stop was past the side of the table at 744 and 1024 px. Below 1280 px the end of a job is left to
  its start and duration, and below 768 px the count of what waits is left to the bar.
- In the ports of a switch, Edit cable was past the side of the table at 744 and 1024 px. A cable's state goes under its
  device when the row has no room for it beside.
- At the top of the API reference, the token's name broke in two at 1024 px, and the two boxes stood out of line when
  one description was longer. Copy stands under the command now.
- On the overview, the pane of what needs attention was farther from its foot than from its top when its head had a
  button, and the tone under the pointer on the last open issue stopped short of its pane's edge.

## [0.2.0] - 2026-12-21

Consoles in the browser, the state of the clusters the machines work in, photos, weights, and a NetBox that is followed.

### Added

- Consoles: a device's shell over SSH, its serial port through the BMC, and the BMC's own command line, in the browser
  and with `dcimsum console`. They go on when the page is closed, others can watch and take over, and the text can be
  searched and saved. The setting `console.role` says who has them: admins, operators too, or nobody.
- Clusters: what Kubernetes, Slurm and Prometheus say of each machine, on its page, in the list, on the plan, in the
  overview and as issues, read every minute.
- Following a NetBox: what is new there comes in every hour, every day or every week. A value that someone changed here
  stays and is named, unless NetBox is set to win, and nothing is deleted.
- The maintenance windows in everyone's own calendar program, which subscribes to an address that opens nothing else.
- Photos of racks and devices, from a file or straight from the camera of a phone. Where they were taken is removed from
  them.
- The weight of devices and the weight limit of racks, on the plan, in the lists and in `/metrics`, with a word when a
  device would put its rack over it.
- A rack's whole row side by side, from the front or the rear, where a device is dragged from rack to rack.
- Two to eight devices compared line by line, recorded and collected, with what differs marked.
- The filters, search and order of a list saved under a name, for yourself or for everyone.
- More read over SSH: who is signed in, the partitions, LVM, RAID and file systems of every disk, hardware RAID
  controllers with storcli, perccli and ssacli, the CUDA version, and the switch port each InfiniBand port is plugged
  into. A degraded array, a failed disk behind a controller and a failed cache battery are issues.
- `dcimsum qr` prints the QR code of a device's or a rack's page in the terminal, or writes it as SVG or PNG.
- Commands and operations of the API for all of it, and MCP tools for most: `dcimsum clusters`, `netbox`, `photos`,
  `compare`, `views` and more.
- dcimsum can be served under a path of an address that others share, such as `https://example.com/dcim`.

### Changed

- Lists and menus hang from the field or button that opened them, their words under each other, and stay in the window
  of a phone. Rows are taller under a finger.
- The power dialog says how many people are signed in before a machine is shut down or restarted.
- Viewers can select devices in the list of a rack, to compare them.
- nginx in front of dcimsum needs a `map` block and two more lines to pass consoles on: see [behind a reverse
  proxy](https://github.com/kanggu12/dcimsum/blob/main/docs/install.md#behind-a-reverse-proxy).
- What the server says of a problem stands folded under the page's own words, which are in the page's language.
- Every secret field has a button that shows what was typed.
- A link at the top of every page skips the menus for the keyboard.
- A table, or a row of racks, that is wider than its place fades at the side where there is more.

### Fixed

- Fans that the BMC reports in percent were shown as RPM. They are `fan.duty` now.
- A failed or refused SSH collection was called no answer.
- The overview read the hottest inlet from racks only, and missed devices outside them.
- Placing many racks with the keyboard filled the aisles, and a row begun near a wall was not drawn.
- A user that already exists was said twice in its form.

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
