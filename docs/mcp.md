# dcimsum as an MCP server

The [Model Context Protocol](https://modelcontextprotocol.io) lets a program hand its functions to agents, editors and
chat clients as tools. dcimsum speaks it, so such a client can look up what is in the rooms and how it is doing, and
change what the person at it may change: "which racks have room for four 2U servers and 3 kW", "what is wrong in Hall
A", "record a cable from cn001 to the new switch", "restart the BMC of cn042".

Each tool is a request to dcimsum's API with the client's own token. What the token may not do, the tool may not do
either, and what it changes is in the audit log with the token's name.

- [Two ways to connect](#two-ways-to-connect)
- [Over standard input and output](#over-standard-input-and-output)
- [Over HTTP](#over-http)
- [Roles and reading only](#roles-and-reading-only)
- [Only some of the tools](#only-some-of-the-tools)
- [Tools](#tools)
- [The rest of the API](#the-rest-of-the-api)
- [Answers](#answers)

## Two ways to connect

| | Over standard input and output | Over HTTP |
|---|---|---|
| What the client does | starts `dcimsum mcp` on its own machine | calls `https://dcim.example.net/mcp` |
| What it needs | the `dcimsum` program and a sign-in | the address and an API token |
| Where the token is | in the saved sign-in of the command line | in the client's configuration |

The tools are the same. Both ways speak the protocol's revision 2026-07-28 and the ones before it, back to 2024-11-05,
and the client picks.

## Over standard input and output

Sign in once, as for the rest of the command line:

```sh
dcimsum login https://dcim.example.net
```

Then have the client start `dcimsum mcp`. Most clients take this form, in a file of their own:

```json
{
  "mcpServers": {
    "dcimsum": {
      "command": "dcimsum",
      "args": ["mcp"]
    }
  }
}
```

| Client | Where |
|---|---|
| Claude Code | `claude mcp add dcimsum -- dcimsum mcp`, or the form above in `.mcp.json` of a project |
| Codex CLI | `codex mcp add dcimsum -- dcimsum mcp`, which writes `~/.codex/config.toml` |
| VS Code | the form above in `.mcp.json` of the workspace, or in `~/.copilot/mcp-config.json` for all of them |

A client that does not find the program takes its whole path, which `command -v dcimsum` prints.

`dcimsum mcp --server URL` connects to another server than the one signed in to. `DCIMSUM_SERVER` and `DCIMSUM_TOKEN`
in the client's environment settings stand in for a saved sign-in. The token of a saved one is sent only to the server
it was made on.

## Over HTTP

The server has the tools at `/mcp` under its own address. It takes an API token there, made on the Account page with
the role the client is to have, and no other sign-in. With the token in `DCIMSUM_TOKEN`:

```json
{
  "mcpServers": {
    "dcimsum": {
      "type": "http",
      "url": "https://dcim.example.net/mcp",
      "headers": { "Authorization": "Bearer ${DCIMSUM_TOKEN}" }
    }
  }
}
```

Claude Code and VS Code read this form from `.mcp.json` and fill in the variable. The command for Claude Code is:

```sh
claude mcp add --transport http dcimsum https://dcim.example.net/mcp --header "Authorization: Bearer $DCIMSUM_TOKEN"
```

Codex CLI has it in `~/.codex/config.toml`:

```toml
[mcp_servers.dcimsum]
url = "https://dcim.example.net/mcp"
bearer_token_env_var = "DCIMSUM_TOKEN"
```

Any other client needs the address and the header `Authorization: Bearer` with the token. The transport is Streamable
HTTP with a JSON answer to every message, without sessions, so it passes through a reverse proxy as the API does. A
page in a browser is answered when it comes from the address in `--public-url`, or from the IP address or `localhost`
that the request went to.

## Roles and reading only

A token has a role: viewer, operator or admin, at most that of its user.

- Over HTTP, a client with a viewer's token is offered only the tools that read.
- `dcimsum mcp --read-only` offers only those as well, whatever the sign-in may do.
- Any other client is offered all tools, and the API refuses what its role does not cover.

With only the tools that read, `api_call` takes operations that read and no others. Each tool also tells the client
whether it only reads, whether it takes something away or stops something, and whether it reaches machines, which
clients use to decide when to ask the person at them.

## Only some of the tools

There are 153 tools, and their descriptions take about 40,000 tokens. Clients that look tools up as they need them do
well with all of them. For one that hands every description to its model, or takes no more than so many tools, name the
parts it is to have:

| | |
|---|---|
| Over HTTP | `https://dcim.example.net/mcp?tools=devices,issues` |
| Over standard input and output | `dcimsum mcp --tools devices,issues` |

The parts are `devices`, `racks`, `power`, `photos`, `network`, `issues`, `work`, `clusters`, `collection`, `import` and
`system`. `get_overview`, `search` and the three tools for [the rest of the API](#the-rest-of-the-api) are always there,
so that nothing is out of reach. This is about room and not about rights, which are the token's.

## Tools

Sites, rooms, racks, devices, networks and the rest go by name or by id. A rack's name that two rooms have is written
`ROOM/RACK`.

| Tool | Role | What it does |
|---|---|---|
| **Looking** | | always offered |
| `get_overview` | viewer | counts of the whole installation, its sites and rooms |
| `search` | viewer | a text in devices, racks, rooms, networks, reserved addresses, cables by their label or by a device and its port, power circuits and panels, work orders, spare parts, reservations and teams |
| **Devices** | | part `devices` |
| `list_devices` | viewer | devices by place, team, kind, status, role, tag, health, issue, power, cluster or warranty (ending within days, in a month, ended), sorted |
| `get_device` | viewer | one device: record, health, issues, drift, last collection, and the facts seen; or, with `answer` and for an operator, what the device answered with everything private in it replaced |
| `compare_devices` | viewer | two to eight devices beside each other, with what is not alike |
| `get_metrics` | viewer | readings over time of a device, a UPS or a cooling unit, a rack or each of its devices, a room or everything |
| `get_timeline` | viewer | how a device answered over time: when it failed, when it was off, and the issues it had |
| `get_forecast` | viewer | when the file systems of a device are full, filling up as they did over the last week |
| `get_serial_log` | operator | what the serial port of a device printed, or the lines of it with some words, where that is kept; for the role that may open consoles (`console.role`) |
| `add_devices` | operator | adds devices, a patch panel with its paired ports; those that come for a reservation end it |
| `update_devices` | operator | changes their record |
| `move_devices` | operator | moves them to other units or racks, or out of their racks |
| `delete_devices` | operator | deletes them |
| **Models** | | part `devices` |
| `list_models` | viewer | the models devices are recorded with: height, weight, power, the days each is sold and supported until, and what its devices lack; or the models of the library that have some words |
| `get_model` | viewer | all that is known of one model, by the name people or the machine itself use for it, with its ports |
| `update_model` | operator | enters what a model is like, once for all its devices |
| `fill_model_devices` | operator | puts what is known of a model into the devices of it that lack it, or says which those are |
| **Firmware** | | part `devices` |
| `list_firmware` | viewer | the firmware versions there are of each model of server, BMC, switch, network card, GPU, RAID controller and disk, how many devices have each, and the baseline; or the devices themselves, also those alone that have another version than the baseline |
| `save_firmware_baseline` | operator | says which version is wanted on a model, whether a newer one is as good and whether devices with another one have an issue, or takes the baseline away |
| **Custom fields** | | part `devices` |
| `list_fields` | viewer | the custom fields of devices and racks: their keys, names, kinds, units and choices, and how many have a value |
| `save_field` | admin | adds a custom field, or changes one: its name, its choices, what has it; a choice with another name gets it everywhere |
| `delete_field` | admin | deletes a custom field, with its values where that is said |
| **Spare parts** | | part `devices` |
| `list_spares` | viewer | the spare parts kept in each room, those with fewer than the minimum to keep, and when parts were taken out and into which device |
| `save_spare` | operator | starts keeping a spare part in a room, or changes one |
| `move_spares` | operator | takes spare parts out, into a device or not, or puts them back |
| `delete_spare` | operator | stops keeping a spare part |
| **RMA and disposals** | | part `devices` |
| `list_parts` | viewer | the parts of a device with their serial numbers, those that are not well first |
| `list_rmas` | viewer | what goes back to its maker, how far each is and what is late, or one of them with its statement for the vendor |
| `add_rma` | operator | writes down that parts of devices, or whole ones, go back to a vendor |
| `step_rma` | operator | writes down that a step is done, with its day, its numbers and the serial number of what came |
| `list_disposals` | viewer | the devices that are to leave and those that have left, with what was done with their disks |
| `add_disposals` | operator | plans that devices leave: how, to whom and when |
| `erase_disks` | operator | writes down what was done with the data on the disks of a device |
| `finish_disposals` | operator | writes down that devices have left, and takes them off the record |
| **Racks** | | part `racks` |
| `list_racks` | viewer | racks with their space, power, weight, warmest inlet and health |
| `get_rack` | viewer | what is in a rack, its free units, those reserved and the links out of it |
| `add_racks` | operator | adds racks to a room |
| `update_racks` | operator | changes racks |
| **Teams** | | part `racks` |
| `list_teams` | viewer | the teams with what they have: racks, devices, units, power and health; or what the devices of each drew and took in a month |
| `save_team` | admin | adds a team, or changes its name, mark, description or members |
| `give_to_team` | operator | gives racks and devices to a team, or takes them from the one they are of |
| **A place for new devices** | | part `racks` |
| `find_free_space` | viewer | racks that take new devices, with the units they go into, what is left of the rack after them and whether its circuits hold when one side fails; and why the others do not |
| `list_reservations` | viewer | the units reserved for something that is to come, whom for and until when |
| `reserve_units` | operator | reserves units, in one rack or several |
| `update_reservation` | operator | moves a reservation, changes it or gives it another day |
| `end_reservations` | operator | lets the units go |
| **The power chain** | | part `power` |
| `get_power_chain` | viewer | the sources, panels, circuits and PDUs with their load against their rating, left out while nothing was read, and what each rack has left of its budget |
| `what_if_power_fails` | viewer | what goes dark and what is down to one feed when a source, panel, circuit or PDU fails, and the load that moves |
| `get_power_feeds` | viewer | where each power cable of a device leads: PDU and outlet, circuit, panel and source, and which of its power supplies are out |
| `get_plant` | viewer | the UPSes, cooling units and room sensors with what each says: on battery, charge and minutes left; supply and return air, fans, a leak and alarms; temperature, humidity, water, smoke and doors |
| `build_power_chain` | operator | makes the chain of a room in one go: sources, panels, and a circuit and a PDU of each side for every rack; with `dry_run`, says what would be made |
| **Energy** | | part `power` |
| `energy_report` | viewer | what the devices and what the whole facility took in each month, the PUE, the cost and the carbon dioxide, of everything, each site and each room, with how much of the time was measured |
| `save_energy` | operator | what a site or a room takes as a whole: the energy and the cost of its bills, or the devices that are its meters |
| **Switching power** | | part `power` |
| `get_power` | operator | the power state, boot device and light, as the BMC says now, who was signed in to the device when it was last collected, its nodes in the clusters, and the PDU outlets its power cables go to |
| `set_power` | admin, or operator by the setting `power.role` | on, shutdown, restart, forced off, forced restart, restart of the BMC; with `drain`, the nodes are taken out of work first, and with `put_back` put back once the device is on again; with `via` `outlets`, through the PDU outlets of its power cables, and `outlet` switches one outlet of a PDU |
| `set_boot_device` | the same | what a machine starts from next |
| `set_identify_light` | the same | the light that tells a device from its neighbors |
| `put_back_nodes` | the same | puts back into work the cluster nodes that dcimsum took out before switching their devices off |
| **Photos** | | part `photos` |
| `list_photos` | viewer | the photos of racks and devices, the last one added first |
| `show_photo` | viewer | one of them as a picture, with a long side of 480 pixels |
| `show_picture` | viewer | a picture that stands in a text, by its address in the Markdown (`/pictures/...`) |
| **Cables and addresses** | | part `network` |
| `list_cables` | viewer | the cables on record |
| `trace_cables` | viewer | what is at a device's ports, or the way to another device |
| `add_cables` | operator | records cables |
| `delete_cables` | operator | deletes them |
| `list_addresses` | viewer | networks with how full they are, or who has the addresses of one |
| `reserve_address` | operator | reserves an address, or the first free one |
| `release_address` | operator | gives a reserved one back |
| `follow_cable` | viewer | the way of a cable through the patch panels, from end to end |
| `list_label_templates` | viewer | what labels can look like, what their texts can name, and the label printers |
| `save_label_template` | operator | makes a template, changes one, or takes it away |
| `print_labels` | operator | labels for devices, racks and both ends of cables: on a label printer, or to print from the page |
| **Faults and alerts** | | part `issues` |
| `list_issues` | viewer | what is wrong, worst first, with the tickets that were opened for it |
| `count_issues` | viewer | how many issues began and ended over time, to see when things went wrong |
| `monitor_systems` | viewer | how busy each machine is and what it waits for, as its operating system says |
| `monitor_bmcs` | viewer | how the hardware of each machine is, as its BMC says: supplies, fans, the sensor nearest to its limit, firmware |
| `list_events` | viewer | what the logs of BMCs and of operating systems tell, newest first |
| `acknowledge_issues` | operator | marks issues as known, or all that an alert told of, with a note |
| `list_drift` | viewer | where the record and the machines disagree |
| `accept_drift` | operator | takes what was seen into the record |
| `list_maintenance` | viewer | the maintenance windows |
| `add_maintenance` | operator | adds one, in which nothing is told of faults |
| `end_maintenance` | operator | ends one; the work orders in one that has not started keep its time |
| `list_alerts` | operator | the alert channels and the messages sent; for an operator without whom they reach |
| `test_alert_channel` | admin | sends a test message, or opens a test ticket |
| `preview_alert_channel` | admin | what a channel would have told of late, and how a message of it reads |
| `list_limits` | viewer | the rooms and devices with limits of their own |
| `set_limits` | operator | gives one limits of its own, or takes them away |
| `suggest_rca` | viewer | what a root cause analysis of some issues begins with: its time, its devices, the issues that began together with them and the analyses of the like |
| `list_rcas` | viewer | what went wrong, why, and how far each is settled |
| `get_rca` | viewer | all of one analysis, its timeline a page at a time |
| `add_rca` | operator | writes one down for some issues or a time; its timeline fills itself in |
| `update_rca` | operator | writes in one: what happened, causes, actions, more issues and devices |
| `edit_rca_timeline` | operator | writes a line into a timeline, marks lines that matter and hides others |
| `list_rca_actions` | viewer | what is to be done so that it does not come again, of all analyses |
| `step_rca_action` | operator | an action is done, has an owner or a day, becomes a work order, or is tied to one or to an RMA |
| `analyze_rcas` | viewer | what some months come to: kinds of causes, what was there again, actions open and late |
| `reliability_report` | viewer | how dependable the devices were over a month or some days: availability against its target, MTTR, MTTA and MTBF, the longest outages and what fails most |
| `set_reliability_target` | operator | gives a site, a room or a team a target of its own, or takes it away |
| **Work orders** | | part `work` |
| `list_work_orders` | viewer | work to be done at the racks, the soonest first, with how far each is |
| `get_work_order` | viewer | one with its steps, and what changed in the records since each was planned |
| `add_work_order` | operator | adds one, with its steps |
| `update_work_order` | operator | changes its title, state, assignee, time, ticket or notes |
| `open_work_ticket` | operator | opens a ticket for one in the Jira or the ServiceNow of an alert channel |
| `add_work_step` | operator | plans one more step, or an install step for each of several new devices; a cable may go to a device that a step puts in, and a move can plan the steps for its cables |
| `write_work_step` | operator | changes the words of a step that is not done, as where a box of a checklist is ticked |
| `do_work_step` | operator | marks a step done, which makes its change in the records |
| `undo_work_step` | operator | takes a done step back: a note, or a move or a connect while the records are as it left them |
| **Rack checks** | | part `work` |
| `list_rack_checks` | viewer | checks of racks done at the racks, with what each found |
| `racks_checked` | viewer | when each rack was last checked with every device marked, and which are past the days of the setting |
| `get_rack_check` | viewer | one with every mark, and the devices still to mark |
| `start_rack_check` | operator | begins a check of a rack, or joins the one being done |
| `mark_rack_device` | operator | says of a device whether it is there as recorded, missing or different |
| `add_rack_check_found` | operator | adds a device that is in the rack and not on record |
| `unmark_rack_device` | operator | takes a mark of an open check back |
| `end_rack_check` | operator | ends a check, keeping who, when and what it found; the devices not marked are marked as recorded, or left not marked, which makes the check partial |
| `delete_rack_check` | operator | deletes a check that is being done |
| `settle_rack_finding` | operator | puts a finding into the records, or leaves it as it is |
| **Clusters** | | part `clusters` |
| `list_clusters` | viewer | the Kubernetes, Slurm and Prometheus that are read, and how their nodes are |
| `list_cluster_nodes` | viewer | their nodes with the device each is, the state, since when and why |
| `match_cluster_node` | operator | says which device a node is, or that it is none |
| **Collection and discovery** | | part `collection` |
| `collect_now` | operator | reads devices now |
| `get_job` | viewer | how a collection, a scan or a power order goes |
| `check_connection` | operator | whether a device's SSH and BMC ports answer |
| `start_scan` | admin | looks for machines on networks |
| `get_scan` | operator | what the last scan found |
| `add_found` | operator | records the machines it found |
| `set_credential` | admin | chooses the saved credential that devices are signed in to with, or lets the rules pick again |
| `list_gateways` | viewer | the gateways in other networks: whether each is connected, from where, and what is reached through it |
| `save_gateway` | admin | adds a gateway or changes one; its token is made on the page or with `dcimsum gateways` |
| `delete_gateway` | admin | deletes a gateway that no access path begins at |
| **SNMP devices of other makers** | | part `collection` |
| `list_snmp_definitions` | operator | how devices are read that dcimsum has no list for, one with its entries, and what an object can be |
| `walk_snmp` | admin | what a device answers below a place in its tree, 200 values at a time |
| `try_snmp_definition` | admin | what came back for each entry of a definition, stored or not, and what it was read as |
| `save_snmp_definition` | admin | adds a definition, or changes the one of that name |
| `delete_snmp_definition` | admin | deletes one |
| **NetBox** | | part `import` |
| `list_netboxes` | admin | the NetBoxes that are followed, and how their last runs went |
| `preview_netbox` | admin | what the next run would create, change, keep and refuse |
| `run_netbox` | admin | reads one now and says what that did |
| **openDCIM** | | part `import` |
| `list_opendcims` | admin | the openDCIMs things are taken in from, and when each was last taken in |
| `preview_opendcim` | admin | what taking one in would create, change and refuse, and what comes over with a change |
| `import_opendcim` | admin | takes in an openDCIM's data centers, cabinets, devices and connections, and says what that did |
| **The installation** | | part `system` |
| `list_audit` | operator | who changed what, and when |
| `list_users` | admin | the users, their roles and where these hold |
| `get_settings` | viewer | the settings and what each is for |
| `update_settings` | admin | changes them |
| `list_servers` | viewer | the servers that work on the database together, which of them leads and which are gone |
| `list_backups` | admin | the copies of the database |
| `make_backup` | admin | makes one |
| **The rest of the API** | | always offered |
| `api_search` | viewer | finds operations of the API by words |
| `api_describe` | viewer | one operation with its parameters and schemas |
| `api_call` | viewer | calls one; the operation has a role of its own |

## The rest of the API

The last three tools reach everything else dcimsum can do: drawing rooms, sites and roles, credentials, their rules and
secret stores, imports, exports and more. A client searches for an operation, reads what it takes and calls it. A change
of a record is made from a version of it, and refused when someone else changed the record since; `api_call` takes the
version it is given, or reads the present one.

`api_call` leaves out signing in and out, the first run, passwords, adding users, making API tokens and calendar
addresses and setting up identity providers, as the secrets in them do not belong in a conversation, the stream of
events, which does not end, and opening a console and looking at one, which takes a person. The answer of an operation
that gives a file, such as a backup or a spreadsheet, says how to fetch it.

## Answers

Answers are compact JSON without the fields that are empty. A list has `total`, where the API counts it, and `next`
when there is more. One answer has at most 60 KB, and a list that is longer ends after a whole row, with a note on what
makes it shorter. What the API refuses comes back as an error of the tool, with the API's own words and the fields that
were wrong.

Tools that start work (`collect_now`, `start_scan`, `run_netbox` and those for power) wait up to 20 seconds for its
end, or as long as `wait_seconds` says, at most 50. Work that takes longer goes on, and `get_job` says how it went.
