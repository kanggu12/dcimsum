# Changelog

All notable changes are listed here. The format follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and
versions follow [semantic versioning](https://semver.org/): a release that adds something raises the minor number, one
that only fixes raises the patch number. Each release's section here is its release notes, and its heading gets the
date when the release is tagged.

## [Unreleased]

## [0.1.0]

The first release of dcimsum: a console for server rooms in one binary, which keeps where every device stands and
reads from the devices themselves what each one is.

### Added

- Sites, server rooms drawn to scale, racks, devices, cables, networks and reserved addresses, edited in the web
  pages and through a REST API described by OpenAPI 3.1. Two people editing the same thing at once are told, instead
  of one overwriting the other.
- A room plan drawn with tools: rows of racks laid and named in one drag, walls, zones, doors and cooling units drawn
  to size, with snapping, distances, copies, alignment and undo, saved in one step, which undo still takes back, and
  kept in the browser until then; seen from above, each rack with the devices in it, or in 3D, with the front and
  back of each rack. Racks and devices are coloured by health, power, inlet temperature, space, role, status or drift.
- On the plan: a picture of the building laid under it and brought to scale, many racks changed at once, racks and
  walls held where they are, layers put out of sight, the cables of the rack in hand with the racks they lead to, and
  who else has the room open.
- The plan saved as an SVG or PNG picture, or printed, and one room exported as a file of its own.
- A rack's page with its front and back: devices dragged to other units or picked and sent to another rack, with undo
  and redo; several added at once, with names, host addresses and BMC addresses that count on from the first, or one
  after another, also half units, chassis nodes and PDUs that stand upright beside the units; and those picked given a
  status, a role or tags, collected, turned on or off, or deleted together.
- Collection over SSH, through chains of jump hosts, with host keys pinned on first use: hardware, operating system,
  disks, network interfaces and LLDP neighbors, also without root.
- Collection from BMCs over Redfish, with the certificate pinned, or IPMI: power state, sensors, the event log and
  the inventory.
- Collection from switches and PDUs over SNMP, version 2c or 3: ports with their state, speed, traffic and errors,
  VLANs, LLDP neighbors, PoE, parts and sensors, and the load of a PDU and of its outlets, from the standard tables and
  those of APC and Raritan. Devices that do not speak LLDP are found by the MAC addresses the switches have learned,
  and may be recorded as cables from there.
- Orders to BMCs over Redfish or IPMI, for one device or many: on, shut down, restart, force off, force restart, the
  next boot device, the identify light and a restart of the BMC itself. Each says what the BMC showed afterwards,
  several machines start apart, a second order to a device under way is refused, and an order cut off by a restart of
  the server is not sent again. Admins may give them, and operators when the `power.role` setting says so. A device
  turned off this way is not an issue.
- Differences between what was recorded and what was collected, per device and in one list, and the values seen
  taken into the record from that list, one or many at once. Beside them, the serials and hostnames that more than one
  device has, and the devices whose kernel, operating system, BIOS, GPU driver or memory is unlike the others of their
  role and model.
- Cables recorded from what LLDP sees, one or many at once, or by hand one after another, with the ports that a device is
  known to have to pick from, or with one end until the other is known. A switch's ports show what is plugged into each
  as the machines at the other end see it, also when nothing is collected from the switch, and which are free. A diagram
  draws the cabling of a room or of one device by switch and rack, and marks the cables that LLDP sees going elsewhere.
- Networks with their gateway, DHCP range, resolvers and VLAN name; the first free address offered is outside them. A
  network is drawn address by address, and a free one is reserved from there.
- What is wrong with each device as one list of issues: no answer, a failing disk or power supply, a lost GPU, a full
  filesystem, air that is too warm, a failed service, a certificate about to run out, a clock that is off, and more.
  The limits are on the Settings page and hold at once when they are changed, an issue may be acknowledged with a note
  and leads to the part it is about, and the plan, the racks, the lists and the front page show the same state.
- Readings every few minutes: load, memory, filesystems, GPUs, temperatures, power, network and disks, drawn over an
  hour up to 180 days, each in the form that fits it: shares as filled blocks up to their limit, what goes in and out
  as two sides of one line, power as columns from zero, the GPUs of a machine as a strip of time for each card. What a
  device said before it stopped answering is in its graphs, and nowhere shown as now.
- The racks of every room on the front page as a wall, every device in its units, by health, load, power or inlet
  temperature, and the power, the load and the warmest inlet of each rack over time on the rack's page.
- A search that is opened from anywhere with `/` or Ctrl+K: racks and devices by name, serial, address or tag, what was
  looked at last, every page, and what may be added. Serials and addresses are copied with a press, and so is the SSH
  command of a device with its port and jump hosts.
- Alerts of issues to webhooks, Slack, Microsoft Teams and mail, with a level, kinds and rooms for each channel,
  devices that fail together in one message, a queue that outlasts a restart, a log, and maintenance windows for a
  device, a rack, a room or everything.
- `/metrics` for Prometheus: the health, the issues and the last readings of every device, and the server's own state.
- Credentials kept encrypted, chosen for each device by rules, and access paths of jump hosts. A credential goes only
  where an admin set or confirmed: when someone else changes how a device is reached, or which credential it gets,
  collection sends it nothing until an admin confirms the change. A rule shows the devices it matches and what each
  would get before it is saved, and the credentials that the schedule stopped using are listed and released together.
- Discovery of SSH servers and BMCs on the network, straight or through jump hosts: what answered, which of it is
  recorded already or has moved to another address, and the rest added in one go. A credential picked for it is tried
  once on each machine, and kept from the rest once three have refused it.
- Import from a dcimsum file, from CSV or XLSX lists of devices, and from a NetBox through its API; export to a
  dcimsum file, and of the device list as it is filtered to CSV, XLSX, an ssh_config or an Ansible inventory.
- Users with the roles viewer, operator and admin, API tokens with the API described beside them, and an audit log of
  every change, searched by word, by person and by what was done.
- A first run in the browser with a setup link that the start prints, and an example installation to try. An
  installation started empty is asked for one credential to collect with, which may be skipped.
- The history of every value collected, kept as it changed for 365 days, and the audit log for 730, both set on the
  Settings page.
- A backup of the database every day, the last seven kept, and one at any time from the Settings page or with
  `dcimsum backup` while the server runs; `dcimsum restore` puts one back.
- `dcimsum admin reset-password` and `admin forget-secrets`, and commands that talk to a server: `login`, `logout`,
  `devices`, `device`, `issues`, `alerts`, `quiet`, `metrics`, `collect`, `check`, `discover`, `power`, `boot`,
  `identify`, `drift`, `rooms`, `set-room`, `room-picture`, `plan`, `racks`, `wall`, `rack-metrics`, `rack`,
  `set-racks`, `add-racks`, `copy-rack`, `add`, `move`, `set`, `delete`, `pdu`, `cables`, `cable-map`, `ports`, `macs`,
  `links`, `networks`, `addresses`, `credentials`, `rules`, `audit`, `export`, `import`, `import-netbox`,
  `remove-example`.
- The web pages in English and Korean, with fonts built in, for a server room without internet access.
- Release archives for Linux, macOS and Windows on x64 and arm64, install scripts, and a container image for Linux.
