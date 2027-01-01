# What dcimsum does

Every part of dcimsum, from the floor plan to the API. [The demo](https://kanggu12.github.io/dcimsum/) has all of it in
the browser, with an example data center, and [Quick start](../README.md#quick-start) starts a server, which offers the
same example.

- [Rooms and racks](#rooms-and-racks)
- [Recorded and collected](#recorded-and-collected)
- [Collection](#collection)
- [Monitoring and power](#monitoring-and-power)
- [Data and access](#data-and-access)

<p>
  <img alt="The dashboard of the example data center. Along the top the devices, the power they draw, the warmest inlet and the rack space, each with its own small drawing. Under it the 48 racks of Hall A with each device in its units, colored by health, and beside it the open issues with the device, rack and unit of each. Below, the last day of power and of the air at each rack, and what else needs a look." src="assets/screen-overview-dark.webp" width="100%">
</p>

## Rooms and racks

### Floor plan

Sites, rooms drawn to scale on a tile grid, racks in rows, and devices in their units, front or rear, as wide as the
rack or side by side in bays, as the nodes of a chassis are. The plan is seen from above, with the devices drawn in
each rack, or in 3D, and colored by health, power, inlet temperature or space. It is dimensioned like a building's
drawing, in millimeters: the room from wall to wall, and the rows of racks with the aisles between them, or with a rack
selected, where that one stands. A search from an open plan goes to the rack on it, with the device marked. A deep room
is turned to lie across a wide window, and is drawn on as it lies.

<p>
  <img alt="A room of the example in 3D, with light and shadow: the racks with their devices in front, colored by health, the planned ones in outline, and on the ground along two walls the lengths of the rows, the aisles and the room in millimeters." src="assets/screen-plan3d-dark.webp" width="100%">
</p>

### Drawing the plan

One drag lays a row of racks, named and numbered, or several rows that face each other over their aisles, and the next
row put down or copied faces the one before it. Walls, zones, doors, columns, cooling units and UPS cabinets are drawn
to size, and edges snap to what stands near them. Rows are copied, lined up, spaced and numbered at once, distances are
read off the drawing and typed on it, and all of it can be undone until it is saved in one step. A rack put where
something stands is marked on the floor and named beside it. A drawing left unsaved is offered again the next time, and
the names of who else has the room open stand beside its name. When two people change the same rack, what each changed
is saved together, and only where both changed the same is it asked whose stays.

### Background picture, export and print

A picture of the building goes under the plan and is brought to scale by marking a distance that is known on it. The
plan is saved as SVG or PNG, or printed, as a sheet with its dimensions, a legend, a scale bar and a title block, in the
colors it has on the screen.

<p>
  <img alt="An exported plan on paper: a room of 12 by 9 meters inside a frame, with hatched walls, a door, two rows of racks colored by health, cooling units, UPSes, sensors and a column, its dimensions below and at the right, a legend, and a title block with the room, its site, its size, a scale bar and the date." src="assets/screen-plan-sheet.webp" width="100%">
</p>

### Racks

A device is dragged to other units or to another bay, or moved with the arrow keys; what is in its way turns red, and
a move can be undone. A click on free units puts a new device there, one that has no rack yet, or a numbered row of
them. Several go to another rack together: the sheet says what that rack would have left of its units, power and weight,
and finds those that take them. A rack is copied with what is in it. The front shows each device's
model, power, inlet temperature, role or drift. All racks are listed with their units, power and warmest inlet, and a
PDU with the device in each outlet and its load against its rating. A rack is printed for its door, with a QR code of
its page.

The racks of a row stand side by side as they do on the plan, from the front or from the rear, and a device is dragged
from one to a free unit of another. They take the whole width of the window, or are drawn narrow for a row of twenty.
Racks of different rows and rooms are picked on the plan or in the list of racks and shown the same way. Vertical PDUs
are drawn along the rear, on the side on record or the one their names say.

<p>
  <img alt="Racks A03 to A07 of row A side by side from the front: in each its devices with name, model, power light and unit, and above it the units and the weight taken." src="assets/screen-row-dark.webp" width="100%">
</p>

### A place for new devices

What is about to come is typed once: how many, how high, what each draws and weighs, or the model, whose height and
weight are known and whose draw is the highest of the last 30 days here, or else the most that its power supplies may
draw. The racks that take it are listed, the best first, each drawn with the units it would take and with what is left
after it: units, power, weight, and what each circuit would carry if the other side failed. The devices go into one rack
or over several, in one room, with two power feeds or in racks below their inlet limit, and the racks that do not take
them say why, in numbers. A rack that is over its budget or its weight limit already takes nothing more, and one that is
only planned is named as such and comes after those that stand there. Devices that are on record are placed the same
way, and one that is in a rack takes its units, its weight and its power along.

<p>
  <img alt="Eight servers of the model EX-2200 looked for: the fields at the left with the power, the height and the weight filled in from the model, and at the right the racks that take them, each drawn with the units they would take and with bars of its units, power, weight and circuits." src="assets/screen-find-dark.webp" width="100%">
</p>

The units found are reserved, with what for, for whom and until which day, or the devices are added there, or the work
is planned with a step for each. Reserved units are hatched in the rack, in its row and on the plan, and count as taken
with the power and the weight of what is to come. The devices of whoever reserved them go in by themselves, a numbered
row of them in one step with the names filled in, and the last one ends the reservation; one that says no number of
devices ends with its last unit. A device of someone else is refused there with whose the units are, and goes in all the
same when it is said so. Reservations are listed beside the racks, are moved, extended or released together, and one
whose day has passed is a warning of its rack. All of it is in the API, on the command line (`dcimsum space`, `dcimsum
reserve`) and over [MCP](mcp.md) too.

### Weight

A device has a weight and a rack the weight it can carry. The rack's page, the racks list, the plan and the dashboard say
how much of it is taken and which racks are over it, and how many devices have no weight yet; a weight is entered once
for all devices of a [model](#models). Adding or moving a device says when its rack would be over the limit, and goes
through all the same.

### Models

What a device is like comes from its model. A few letters in the form of a new device find it, first among the models in
use here and then in a library of 5,796 models of 300 makers that is part of dcimsum, and picking one fills in the kind,
the height, the depth, the weight and the power inlets, each of which can still be changed. A numbered row of new
devices, a sheet with a column for the model and machines added from a network scan get the same. The page Models lists
every model in use, with how many devices are of it, its height and weight, its maximum power and the highest that was
measured here in the last 30 days, the end of its sale and support, and what its devices lack. What is entered there
wins over the library, for all devices of the model at once; a model that the library does not have is added with its
own values and ports. Devices recorded without a weight or a number of inlets, or with another height, are filled in
together after a look at the list of them. Each model is drawn with its front as high as it is, also in its form as the
values are typed.

<p>
  <img alt="The models in use: 14 of them with the number of devices, height, weight, maximum power, the highest of the last 30 days, end of support, and a button that fills in the devices that lack a weight." src="assets/screen-models-dark.webp" width="100%">
</p>

The ports of a switch, a PDU or a patch panel that nothing is read from are those of its model, and a cable is recorded
at them by name. The library is made from the [device type library of the NetBox
community](https://github.com/netbox-community/devicetype-library), which is in the public domain. It has the weight of
seven in ten of its models and the most that the power supplies draw of four in ten; where it has none, the field stays
empty.

### Firmware

<p>
  <img alt="The firmware of the models: a row for each with its part, how many devices have it, a strip of its versions from the oldest to the newest, and a button that sets its baseline." src="assets/screen-firmware-dark.webp" width="100%">
</p>

The second tab of the page Models has the firmware of what was read: the BIOS and the BMC of each model of server, the
system of switches, PDUs and UPSes, InfiniBand and RoCE cards, GPUs, RAID controllers and disks. Every model is one row
with a strip of its versions, the oldest at the left, each as long as many devices have it. A press on one lists those
devices, and another makes it the baseline: from then on the row says how many devices are off it, and the part is
marked on the hardware tab of each of them. A baseline asks for its version or a later one, or for that version alone,
holds a note and a link to where the version is found, and opens an [issue](#issues-and-alerts) for each device off it
if that is wanted.

Versions are compared as their makers write them, such as `U46 v2.10 (07/14/2024)`, `10.2(3)F` or
`C220M5.4.2.1a.0.0106220001`. One that cannot be compared with the baseline counts as another version, not as a later
one. Nothing more is read from the devices for any of this, and an installation that is updated has the versions of its
last reads at once. `dcimsum firmware` lists the versions, `dcimsum firmware devices --differ` what is off its baseline,
and `dcimsum firmware want EX-2200 1.21.4 --part bmc` sets one; both lists are exported as CSV and XLSX.

### Patch panels and labels

A patch panel's front port N is wired to its rear port N, written F3 and R3, and a cable plugs into either. A cable is
followed from a device's port through the panels to the port at its far end, on the device's network tab, the cables
page and the cable map, and a way that stops at a panel or comes back on itself says where. LLDP is held against the
device at the far end, so a cable through a panel is not drift.

Labels for devices, for racks and for cables, one for each end with both ends' rack, unit, device and port, are made on
one page: pick what they look like from cards, tick what they are for, and see them at their size on paper. A work order
makes those of the devices and cables it put in.

What a label looks like is a template. Nine come with dcimsum: a name with its QR code, an asset label with a barcode,
one with the addresses, a full one of 100 x 50 mm, a small one, two for racks, and two for cables, one of which repeats
its text so that it is read from every side of the cable. An operator copies one of them or makes a new one, and sees
the label change with every letter:

- **Lines** of words with fields in braces, such as `S/N {serial}`, each small, normal, large or huge. Typing `{` lists the
  fields, the custom ones of the installation too. A line whose fields are empty for a device is left out of its label.
- A **QR code** of the page of the thing, of its asset tag, of its serial or of any text, a **barcode** (Code 128) and a
  **logo**. What there is no room for at a size is said, and never pressed into it.
- A size of 10 to 300 mm a side, left or centered, in a sans or a monospace typeface, with a border or without.

<p>
  <img alt="A template of a label being designed: its lines at the left with the fields name, model, serial and place marked in them, and the sizes of their letters, a QR code of the page and a logo under them. At the right the label as it prints, with its sides of 62 and 29 millimeters measured as in a drawing." src="assets/screen-labels-dark.webp" width="100%">
</p>

Labels print from the browser, one to a page for a label printer that the computer has, or side by side on A4. A label
printer on the network that reads **ZPL**, as those of Zebra and many others do, is added with its address, and labels
are sent to it from the page, the command line and the API; for any other way to it they are saved as a ZPL file. From
the page they are drawn in the printer's own dots at 203, 300 or 600 dpi, so that every script and the logo print.

```sh
dcimsum labels --device cn001 --device cn002 --template device-asset --out labels.html
dcimsum labels --rack A01 --printer "Hall A desk" --copies 2
dcimsum label-templates
```

### Warranties and spare parts

A device has its purchase day, the last day of its warranty and its support contract, and a [model](#models) the end of
its sale and of its support, entered once for all devices of it. A warranty that ends within 90 days and a model out of
support are issues, the device list filters and sorts by both, and a chart shows the warranties that end in each month
of the coming year, each month a link to its devices (`warranty_month=2027-03` in the API, `--warranty-month` on the
command line). Spare parts are kept by room, each with a slot for every piece there is and an empty one for every piece
that is missing to its minimum. One that is taken out says which
device it went into, and is listed there and with the part.

### RMA

<p>
  <img alt="An RMA of a disk: requested, approved and the new part received, with six days left to return the old one. Under the steps the disk with its serial numbers and what the kernel said of it, the numbers and addresses of the vendor, and the notes." src="assets/screen-rma-dark.webp" width="100%">
</p>

A part or a whole device that goes back to its maker is followed from the first request to the last parcel. It is begun
from the issue it was found by, with the part, its serial number and what the machine said of it filled in, or from the
device or by hand. A vendor who was asked before brings their address and contacts along. The statement for the vendor
is printed or saved as a PDF in English or Korean, copied as text for their form or a mail, or exported as XLSX or CSV.

There are four types: the new part comes first and the old one goes back, a repair, a visit on site, and a credit. Each
has its own steps, and the page asks for what the next one brings: the RMA number, a tracking number, the day the old
part has to be back, the serial number of the new one. Three days before that day the device has an issue, since a part
that is not sent back is charged. The page says which of the two parts collection sees in the device now, and a spare
that filled in is taken out of the stock and put back. Where a whole device came back as another one, the device on
record gets the new serial number.

### Disposals

A device that leaves for good is planned with its day, its receiver and how it goes: recycled, sold, donated, returned
or destroyed. Its disks come from what collection saw, each with what was done to its data, when, by whom and under
which certificate, for one or for all at once. When it is gone it is taken off the record with its cables, one device
or many together, and the disposal stays: what it was, where it stood and every disk by serial number. A disposal
certificate is printed for each, and a year of them is exported as XLSX or CSV, one row for each device or each disk.

### Custom fields

What an installation keeps of its devices and racks beside all this, such as a cost center, a contract, a security level
or a link to a runbook, goes into fields that an admin defines: text, a number with its unit, a date, a choice from a
list, yes or no, or a link. They stand in the forms and on the pages of what has them, two devices are compared by them,
a search finds their values, and the history has each change. The lists of devices and racks show the ones that are
picked as columns, sort by them and are narrowed by them, and a saved view keeps that. Many devices or racks get a value
at once. A choice that gets another name has it everywhere, and a file, a sheet or a NetBox that still has the old one
means the new one. Before a choice or a field with values goes, the page says how many devices and racks have it. Where
none are defined, nothing of them shows.

### Photos

Racks and devices have photos, added from a file, from the clipboard, or straight from the camera of a phone in front of
the rack, with a caption. Where and with what a photo was taken is removed from it. One page has all of them, by room.

### Texts

Every note, description and report is written in one editor, as it will look: headings, lists, checklists, tables, code
with its colors, quotes, callouts, links and pictures. The bar over the text has the common tools, `/` lists everything
that can be put in, and the signs of Markdown work as they are typed (`## `, `- `, `[] `, `**bold**`, three backticks).
`@` finds a device, a rack, a work order or another page and puts in a link that has its name. What is copied from a
page, a sheet or another tool keeps its tables and lists, and a picture is pasted, dropped or taken with the camera of a
phone. A text can be written in a window of its own, and goes back into the form with one key.

Where a text is read, the boxes of its checklists are ticked with one press by whoever may change it, and a picture
opens in its full size. A list, a search, a message and a ticket have the words without the signs. The text is stored as
Markdown: the API, the command line, exports and tools for agents read and write the same words.

## Recorded and collected

### Drift

Each device's page puts what is on record beside what was seen: maker, model, serial, hostname, addresses, and for
every port the cable on record beside the neighbor LLDP sees. Where they disagree, the device is listed under Drift
until one side is fixed; when the machine is right, the value seen is taken into the record from that list, for one
device or many. The same page finds the serial that two devices have, and the node whose kernel, BIOS or memory is
unlike the others of its model.

### Checks at the rack

A rack is checked on a phone, opened from the QR code on its door, from the top unit down: each device is as recorded,
missing or different, with the serial on its label, a note and a photo, and a device that is not on record is added.
Two people can check one rack together. A check ended early leaves the devices nobody looked at not marked, or marks
them as recorded when the person says so. One that leaves any is partial: it says which, and does not count as the
rack checked. What was found waits on the drift page until the serial is taken into the record, the device found is
added, or it is left as it is, and the page of the device says it until then. The racks list says when each was last
checked and sorts by it, and a setting makes a rack that was not checked in so many days a warning of the rack.

### Work at the racks

A move, an install or a removal is planned as a work order in steps: move a device, put in a new one, take one out,
connect or disconnect a cable, or a note. Several new servers are planned at once, their names and units counting on,
and a cable can be planned to one of them before it is on record. A move to another rack says which cables the device
has plugged in, and plans the steps that disconnect them before it and connect them again after it. A power cable whose
outlet was left open asks for it at the rack, where it is known. A work order has an
assignee, a time and a link to the ticket, and the racks are drawn as it will leave them. Where an alert channel goes to
a Jira or a ServiceNow, a press opens the ticket there, or its key is typed, and its state is shown. A phone goes
through the steps one at a time, and each step changes the record when it is marked done, after saying what changed
since it was planned. A move or a connect marked done by mistake is taken back while the records are as it left them; an
install or a disconnect asks first. A device that a step puts in with an address, or moves to where another credential
fits it, waits for an admin to confirm how it is reached, whoever marks the step done. Work orders with a time are in
the calendar feed.

### Comparing devices

Two to eight devices stand beside each other, line by line, in what is recorded and in what was collected, down to each
memory module, disk, GPU and port. What differs is marked, and what is the same can be left out.

<p>
  <img alt="Three GPU servers beside each other, only their differences shown: one has 7 of its 8 GPUs, and its BMC says that the sixth is critical." src="assets/screen-compare-dark.webp" width="100%">
</p>

### Cables

Cables are recorded from what LLDP sees, one or many at once, and drawn by switch and rack. A switch that nothing is
collected from still has its ports, as the machines plugged into it see them. A machine that does not speak LLDP is
found by its MAC address, in the tables of the switches. A switch that nothing is seen of has the ports of its
[model](#models). The ports of InfiniBand are read as those of Ethernet are.

### Network scan

Give a network and dcimsum lists the SSH servers and BMCs that answer there, also behind jump hosts and gateways. With a
credential picked for it, it signs in once to each and knows the model and the serial, puts a server and its BMC
together, and says which are recorded already and which moved to another address. The rest are named, given a role and
added at once, with the height and the weight of their [model](#models) and the credential that signed in. While the
scan is still to sign in to a machine it cannot be added, as nobody knows yet which BMC is its own.

## Collection

### Servers and BMCs

Over SSH it runs one read-only script, every 5 minutes for load and health and every 6 hours for the rest: hardware, the
operating system, disks with their partitions, LVM, RAID and file systems, RAID controllers with their arrays, GPUs and
the CUDA version, InfiniBand ports, network addresses and neighbors, listening ports, services, and who is signed in. It
reads what it can as the account it signs in with, and uses sudo for the rest when the credential says the account has
it. BMCs are read over Redfish or IPMI: power, health, power supplies, memory modules, GPUs, drives, firmware and the
event log. How little that asks of a machine is measured in [What a read costs](collection.md#what-a-read-costs). SSH
and Redfish go through jump hosts, and the same private address can be two machines behind two of them. IPMI and SNMP
are UDP, which SSH does not carry: those go through a gateway.

What a device answered is on its **Raw output** tab. **Masked file** there gives all of it with names, addresses, serial
numbers and secrets replaced, for a [report](collection.md#when-a-device-is-read-wrong) about one that is read wrong.

### Gateways

A gateway is dcimsum's own program in another site or a management network. It connects out to the server, which then
reads the devices there and opens their consoles through it, with no way in through the firewall. SNMP and IPMI are read
at the gateway, so that a long line does not slow them down: a PDU took 0.3 seconds and not 11.7 at 100 ms there and
back. While the line is cut the gateway goes on reading, and the graphs have no gap afterwards. One that is away is one
issue, and not one for each device behind it. [Gateways](gateways.md) has the rest.

### Switches and PDUs

Over SNMP, version 2c or 3, a switch gives its ports with their speed, traffic and errors, its VLANs, neighbors and
PoE. Power supplies, fans and temperatures become issues like those of a server.

A PDU gives its watts and amps, those of each outlet that is measured, and what each phase and breaker carries of its
rating: a breaker that is close to it is an issue before it trips. PDUs of APC, Raritan, Vertiv, Eaton, Server
Technology, CyberPower, Panduit, Enlogic, Tripp Lite and Rittal are read by the makers' own lists ([what is read from
which](collection.md#what-is-read-from-which-maker)), and one of any other maker by a definition: which of its values is
what, looked for in what the device answers and tried on it before it is saved.

The card in a PDU has a weak processor. The reading every few minutes asks it for what moves alone, in two to five
questions as a rule, and one that loses answers is left to rest.

### Room sensors

Temperature, humidity, water, smoke and doors, from units of APC NetBotz, AKCP, Vertiv Geist and Rittal and from probes
plugged into a PDU, a UPS or a cooling unit. A sensor on the floor plan stands for a unit or for one of its probes and
shows what it reads there. Water and smoke are critical issues, a reading past the limits of its sensor is one too, and
an open door is shown as such.

### Clusters

dcimsum asks a Kubernetes, a Slurm or a Prometheus every minute how its nodes are: ready, drained and by whom, or down,
with the reason. Each node is put on its device by name, hostname or address, or by hand, and its state stands on the
device, in the list, on the plan and on the dashboard. A node that is down and an alert that fires are issues like any
other, and the nodes that no device was found for are listed.

<p>
  <img alt="A Kubernetes and a Slurm cluster, each a strip of its nodes by state, and under them the list of nodes: three down and three drained, with the reason and the device of each." src="assets/screen-clusters-dark.webp" width="100%">
</p>

## Monitoring and power

### Operating systems and BMCs

A machine is watched from two sides, and each has a page of its own under **Monitoring**. The operating system says
where the work is: processors, memory, the fullest disk, GPUs, and how long work waited for a processor, for memory or
for a disk. The page shows how all machines are spread over each of these, every machine in its rack in the shade of it,
the ten with the most or the least, and what the kernels wrote of memory, disks, GPUs and PCI. Memory and disks past
the limits in Settings have the colors of a warning and of trouble, as in the list of devices. What is picked stands
in the address: whoever opens one machine after the other comes back to the same list, and a link shows it to others.

<p>
  <img alt="The operating systems of 657 machines: a histogram each of CPU, memory, fullest disk, GPU and waiting, under them every machine as a cell in the row of its rack, shaded by its CPU, and beside that the busiest." src="assets/screen-monitor-os-dark.webp" width="100%">
</p>

The BMC says how the hardware is, also of a machine that is off or whose system hangs. Its page has the power that all
of them draw, how far the sensors are from the limits their makers set, the air in front of the machines, the power
supplies and fans that failed, the logs of the BMCs, and which firmware the machines of each model run, so that one left
out of an update is seen.

<p>
  <img alt="The BMCs of 605 machines: 698 kW, 16 degrees to the nearest limit, the inlet air, one power supply that failed and no fan, and under them the ten sensors nearest to their limits and the firmware versions of each model." src="assets/screen-monitor-bmc-dark.webp" width="100%">
</p>

<p>
  <img alt="The BMC of the GPU server gpu03: its temperatures on one scale with their limits, six fans, four power supplies by their load, and the voltages in their bands. Over them the parts of the page by name, with a red mark at the one where a GPU is critical." src="assets/screen-device-bmc-dark.webp" width="100%">
</p>

A device has the same two as tabs. **BMC** draws its temperatures on one scale with their limits, its fans, power
supplies and voltages, and its memory modules, GPUs and drives as the slots they sit in, each with its part number and
serial. **Software** starts with what the system waited for and what its kernel counted over a day: memory errors by
module, PCI errors, slowdowns for heat, and programs that were ended for lack of memory.

Both logs are kept for a year and read for what they mean: a memory error that was not corrected, a failed supply, a GPU
that fell off the bus or a disk with bad sectors is an issue of its part, and leads to those entries. In a terminal,
`dcimsum events` prints the logs and `dcimsum monitor os` or `bmc` the machines; in the API the logs are at
`/device-events`.

### Metrics

Load, memory, disks, GPUs, network, power and temperatures, now and over up to 180 days, each drawn in the form that
fits it. A GPU server has a strip of time for each card, of its work, heat, memory, power and clock, and of what holds
the clock down: its power limit, heat or a brake from outside. A port has the share of its speed that goes through it,
and columns for when it counted errors. A strip over all of them says when the device answered, when it failed and when
it was off, and what was wrong with it. A disk that fills up says when it is full, going on as it did over the last
seven days, and one that will be within a week is an issue already: the list of issues shows those of all devices, and
alerts tell of them. A PDU has the load of its breakers against their limit, and where it measures its outlets a strip
for each, by the device in it. A UPS shows its charge, its load and how long its battery lasts, with the times it ran on
it, and a cooling unit the air it gives and takes back, its fans and the heat it takes away.

A stretch dragged out in any graph, or chosen by its two ends, by "last night" or by a step back, is what the page
shows then. The day or the week before lies behind the graphs as a thin line. The time is in the address, so that what
is seen can be sent as a link, and an issue leads to the graphs of the time it began.

A rack draws what its PDUs measure when all of them do and feed that rack alone, or else its devices added up, against
its budget, and the air each of its devices takes in is a strip of its own.

### Dashboard and display mode

The dashboard is one window of how everything is doing now: how many devices there are and how many of them have an
issue, the power, the warmest inlet and the rack space, every device of every rack by health, load, power or inlet
temperature, the open issues, the last day of power and air, and what else needs a look. Its panes are as high as the
window leaves them. In a low one they stand closer, and on a small laptop what needs a look is one line under the racks
and the last day of power is left to the **Breakdown**. That says what all of it is made of: the devices by status and
type, the racks that run out of units, power or weight, the issues by kind, and the power and air of everything or of
one room over any time.

**Display mode** is for a screen on the wall: all of the screen, with figures that are read from the other end of the room,
the time, and the number of critical issues and warnings in every view. In the middle of it the room turns slowly in 3D,
one room after the other, with a sign over each rack that something is wrong in. Round it are how long all has been well
or something has been critical, the power, the warmest inlet, the devices that answer, the open issues, and what has just
begun or is over. When a critical issue comes in the view goes up to its rack, sees through what stands before it, says
what it is, with a sound if you want one, and goes back. The other views are every device of every rack, the operating
systems, and the power; it stays with one or goes from one to the next every 15, 30 or 60 seconds. How much there is goes
by the size of the screen, from a small one over 4K to a very wide one or one that stands upright, and by how large you
want the letters. The room turns where the machine has a graphics card, and stands still where it has none. Where a site
has more rooms than go in, those with the most wrong in them are among the racks. When the server cannot be reached the screen says since when. The screen is kept awake, and
[one can start with it by itself](guide.md#put-it-on-a-screen).

<p>
  <img alt="The display mode on a large screen. In the middle Hall A in 3D, its 48 racks colored by health, with signs over the six that something is wrong in. At the left how long something has been critical, the power, the warmest inlet on its scale, the 754 of 756 devices that answer, and the issues of each of the last 24 hours. At the right the open issues with the device, rack and unit of each, along the top their number and the time, and along the bottom what began last." src="assets/screen-display-dark.webp" width="100%">
</p>

<p>
  <img alt="The last 24 hours of the GPU server gpu01: processors, load and how long work waited, under a strip that says when it was up." src="assets/screen-trends-dark.webp" width="100%">
</p>

### The power chain

The UPSes and utility feeds, the panels they feed, the circuits of each panel with their breakers, and the circuit each
PDU is plugged into. The Power page draws them as a one-line diagram, with each part's load against its rating, and
shows what each rack has left of its budget and the way of each power cable of a device. It says what goes dark and what
loses its second feed when a source, a panel, a circuit or a PDU fails. A device whose power cables all go through one
part, and a part that would be over its rating if the other side failed, are issues. A cable into a dead power supply
counts as giving no power. A room gets all of it in one go, a circuit of each side with a PDU for every rack, on the
page or with `dcimsum power-chain build`; the circuits of one panel are added many at a time with `dcimsum power-chain
add circuit PANEL/A1-01 --count 12`. A large chain opens with its panels folded, each with its load and what is over its
rating in it.

<p>
  <img alt="The Power page of the example: UPS-A and UPS-B on mains with 44 minutes of battery, each feeding a panel in Hall A that is folded, with 46 circuits and their PDUs. Every part shows its load against its rating, what it would carry if the other side failed, 55 percent for either UPS, and how many devices it feeds. A tab beside it has the 53 racks with what each draws of its budget." src="assets/screen-power-dark.webp" width="100%">
</p>

UPSes and cooling units are devices, read over SNMP: UPSes by UPS-MIB and the lists of APC, Eaton, Vertiv and
CyberPower, cooling units of APC, Vertiv, Stulz and Rittal. Leak detectors are read over Redfish. A UPS or a cooling
unit drawn on the plan and tied to its device shows what it reads, on the plan and in 3D, and the Power page shows each
UPS on mains or on battery with the minutes left. A leak, a UPS on battery or low, a battery to be replaced, a self-test
that failed and a cooling unit's alarm are issues and alerts.

### Energy and PUE

<p>
  <img alt="The energy of a site in November: what the whole facility and the IT equipment took, the average power, a PUE of 1.28, the cost and the CO2. Under them twelve months as bars with the PUE above each, and beside them the server rooms." src="assets/screen-energy-dark.webp" width="100%">
</p>

The Power page has the energy of each month: what the IT equipment took, its average and its peak, what the whole
facility took, the PUE, the cost and the CO2, for everything, for each site and for each server room. Twelve months
stand beside each other, and a month is printed on one sheet of paper or saved as CSV or XLSX with all the others.

The energy of the IT equipment is what the devices were read to draw. That of the facility comes from one of two:

- **Meters.** Devices that say over SNMP what power goes through them: a UPS by its input, a PDU, or a power meter whose
  [definition](collection.md) gives it. The power of all the meters of a site or a room is added up hour by hour.
- **Bills.** The energy of a month as the bill has it, with its cost. A year is typed on one form, or pasted from a
  spreadsheet. A month with a bill goes by it, whatever the meters say.

The PUE compares the same time and the same places. With meters it is over the hours in which both sides were read; with
a bill, which is of the whole month, the average power of the equipment is taken for the whole month. A site without
meters or bills of its own goes by those of its server rooms, and the page says how many of them have any. Beside each
number is the share of the hours that were measured, and an hour that was not measured is not guessed. A device that is
fed by another meter of the same place is refused as one, as its power would count twice.

The price of a kilowatt-hour, the currency and the grams of CO2 are in the settings under **Energy**; without them there
is no cost and no CO2. Both are of the whole facility, and of the IT equipment alone where there is no figure of the
facility. The hours behind it are kept for 1,130 days, which is three years and a month.

### Reliability

<p>
  <img alt="The reliability of everything over 30 days: an availability of 99.999% against a target of 99.9%, how much of the downtime that is allowed is left, MTTR, MTTA and MTBF. Under them the downtime of twelve months, and every room and team with a strip of its days." src="assets/screen-reliability-dark.webp" width="100%">
</p>

How dependable the devices were, over 30 days, 90 days, twelve months or any month, of everything, a room or a team:

- **Availability against a target.** For how much of the time the devices were there, and how much of the downtime that the
  target allows is left. The target is one for everything, and a site, a room or a team can have its own.
- **MTTR, MTTA and MTBF.** How long an issue took until it was over, how long until somebody acknowledged it, and how long
  a device ran between two of them, each beside that of the time before.
- **What it was made of.** The downtime of each month beside what was allowed, each place with a strip of its days, and
  the longest times that a device was down, with the devices, the models and the kinds of issue that had most.

A device is down while it cannot be reached, a server over SSH and a switch or a PDU over SNMP, or while it is off
although it is on record as in use; or, if you choose, while it has any critical issue. It counts for the time that it
was read: maintenance that was entered as a [quiet time](#issues-and-alerts), devices that were turned off on purpose,
and time without readings are left out, and the page says how much that was. The hours that count are all of them, or
those of work. An issue that went away by itself within five minutes is counted apart, and one that ended as its device
was taken out of use was not repaired and is not in the MTTR.

The report goes on one sheet of paper, into a workbook or a CSV file, out of the API and the command line, and the last
30 days of each site, room and team are [metrics for Prometheus](running.md#prometheus). It begins with the issues that
are on record when dcimsum is updated, and what it is made of is kept for 1,130 days, also of devices that are deleted
since.

### Root cause analysis

<p>
  <img alt="The report of a rack that was cut off when its switch failed: it lasted 2 hours and 56 minutes, was noticed after 8 minutes, and took 14 devices down. Under the figures a bar for each device over the same hours, and beside the summary, the impact and the causes the timeline." src="assets/screen-rca-dark.webp" width="100%">
</p>

What went wrong is written down once it is over, or while it still goes on. A report is begun from one issue or from
several that are ticked, and has at once what dcimsum knows of them:

- **Times and devices.** When it began, when somebody noticed, when it was over, and how long all devices were down
  together. Other issues that began at about the same time in the same rack, on the same circuit or on the same device
  are offered to be added.
- **A timeline.** The issues, the lines of the logs of the OS and the BMC, what changed on the devices in the week before,
  orders to turn them on or off, work orders and maintenance, in the order of their times. An entry is marked as one that
  tells the story or hidden, and people write their own between them. It is kept with the report, also when the history
  that it comes from has been cleaned up.
- **Causes.** The root cause, what set it off and what made it worse, each of a kind, with the answers to one "why" after
  the other.
- **Actions.** What ended it, what keeps it from happening again and what shows it sooner, each with an owner and a day.
  One is made into a work order with one press, and is done when that is. Those whose day has passed are on the
  dashboard.

Other reports of the same device, the same model or the same kind of issue are listed beside it, and what went back to
its maker since. All actions are on one list, and the analysis has the reports by month, severity and cause, how long
they took, how many actions were done in time, and what came more than once. A report goes on paper or into a PDF in
English or Korean, into a mail as text, and into a workbook.

### Issues and alerts

Issues are of devices, racks and rooms, and of dcimsum itself: a backup that failed, a cluster that does not answer, a
credential that is a year old. They go to Slack, Microsoft Teams, Discord, Google Chat, Mattermost, Telegram, PagerDuty,
ntfy, mail or a webhook, each in the form that shows best there. Each channel picks or leaves out kinds, rooms, teams,
racks, roles, tags, names and [custom fields](#custom-fields), has its hours, and shows while it is set up what it would
have told in the last week. It can repeat, pass on what nobody acknowledged, and send a heartbeat. Devices that fail
together, as when a rack loses its power, come as one message, a message that does not get through is tried again for a
day, and a maintenance window, once or every week, keeps devices, racks or a room silent while someone works on them.
Everyone can have the windows and the work orders in their own calendar program, which subscribes to an address with a
key in it. The health and the last readings of every device, what the UPSes, PDUs and cooling units say, the power, the
units and the limits of every rack and the clusters' nodes are at `/metrics` for Prometheus. The issues that are over
are listed by when they ended, for any time, under how many began in each hour of it.

A channel to a Jira, in the cloud or a Data Center, or to a ServiceNow opens a ticket for each issue, with the project,
type, priority, assignee, labels or group that are picked from what the service has. What fails together in a rack is
one ticket, and an issue that comes and goes stays the same one. It gets a comment when the issue gets worse, is
acknowledged or is over, and is moved to a state of your choice then. The list of
issues and the page of a device have the ticket of each with a link and its state, which is read back every few minutes,
the dashboard has its number, and the list of devices a mark that leads to it.

<p>
  <img alt="An alert channel being added: its name and address, what it tells of, where, when and how, and beside that what it would have sent in the last seven days, 39 issues in 41 messages, and how a message reads with a strip of color for each issue." src="assets/screen-alerts-dark.webp" width="100%">
</p>

### Power control

Devices are turned on, shut down, restarted or forced, one, several or a rack at a time, from the pages, the command
line or the API. What a machine starts from next and its identify light are set the same way. Each order ends with what
the BMC then showed: done and seen, or sent and not seen. Before a machine is shut down or restarted it says who was
signed in to it at the last collection, and what its Slurm and Kubernetes clusters run on it. Where a cluster allows it,
an order can have the node drained or cordoned first, and put back into work once the machine is on again; the power
dialog has both chosen. Several machines start a few seconds apart. A setting says whether admins alone may do it or
operators too.

A device without a BMC is switched through the PDU outlets its power cables go to, over SNMP with a write credential of
its own, and each outlet is read back before the order is done. Every PDU of the device is reached and read before any
is switched, and what went off on one side when the other refused is switched back on. A PDU's page switches one
outlet. Where an outlet cannot be switched, the power dialog says what its PDU lacks and leads to where that is put
right.

### Consoles

A device's shell over SSH, its serial port through the BMC, and the BMC's own command line open at the foot of the page,
and stay open while other pages are looked at, two beside each other on a wide window. The button on a device opens the
kind that was opened last, and the arrow beside it has the others. A console goes on when the page is closed or the
connection drops, and is found again where it was. Others can watch one and take over the keyboard, its text can be
searched and saved as a file, and `dcimsum console NAME` opens the same ones in a terminal. **Open consoles** lists all
that are open, with who has them and who types.

A serial console shows a machine start, from its firmware on, with the power button beside it. It stands in 80 by 25
characters, for which firmware draws, or in 100 by 31, or as large as the window; F1 to F12, Del and the like have
buttons, also as Escape and a number for firmware set to VT100+. When the BMC stops answering, as while it restarts, the
console waits for it for five minutes and goes on, with what was printed before still there. A port that another program
takes is left to it, and the page says from which address where the BMC tells.

What a serial port prints can be kept while nobody looks. A machine that went down at night has said why there: with
**Start recording** on its BMC tab, or `dcimsum set NAME --serial-log on` for many, the lines are kept with their times,
and can be searched and downloaded. A console opened on such a device is the same one, with the keyboard for whoever
comes. The BMC then has its serial port in use for every other program.

The screen of a BMC's KVM opens in the browser on a page of its own, is its opener's alone, and ends when that page
closes. `dcimsum screen NAME` passes it to a VNC viewer on your own machine, which signs in with a password that it
prints for that run only.

They sign in with the credential and over the jump hosts that collection uses, or with an account typed in for that one
time, which is not kept. A console opened that way is its opener's alone. The serial port goes over IPMI (Serial over
LAN), also for a BMC that is read over Redfish. A BMC behind a jump host is asked over SSH instead, which is known for
iDRAC, iLO 5, XClarity and OpenBMC ([The serial port behind a jump
host](connections.md#the-serial-port-behind-a-jump-host)). Admins have them; a setting gives them to operators too or
turns them off. The audit log has who opened which, who watched and who took over, and not what was typed.

<p>
  <img alt="A shell on a GPU server at the foot of its page: the uptime, the file systems and a line for each of its 8 GPUs." src="assets/screen-console-dark.webp" width="100%">
</p>

## Data and access

### Search

`/` or Ctrl+K opens a search from any page: racks and devices by name, serial, address or the value of a custom field,
cables by their label or by the device and the port at an end (`leaf-a02 Ethernet5`), power circuits and panels, work
orders, spare parts, RMAs, RCA reports, disposals, reservations, what was looked at last, every page, and what can be added. Serials, addresses and
the SSH command of a machine, jump hosts included, are copied with a press. The filters of a list are saved under a
name, for yourself or for everyone, and are found here too.

Devices that are ticked in a list or in a rack are read, switched, compared, labeled or deleted together, and **Change**
gives all of them a role, a team, a warranty, a credential, tags or a custom field in one go. What is left alone stays
as it is on each. The ticks hold over the pages of the list, and one press ticks all that its filters leave, up to
5,000.

### In any window

The pages take the width there is, from a phone to a large monitor. As a window gets narrower the search gives up its
room first, and then the menu its words, one at a time, into a list beside **Manage**; the page that is open stays in
the menu. Figures, panes and filters stand in as many columns as fit with none left alone in the last line, and lists
give up their least important columns first. A wide window shows more: the BMC address, the serial number and the
operating system in the list of devices, and the power and the links of a rack beside its drawings. On a phone a sheet
keeps its buttons over the keys of the screen, and a plan has the height of a phone that lies on its side.

A page of a list has as many rows as the window has room for, so that all of it is seen at once, and a window made
higher has more of them. Under the list you can choose 25, 50 or 100 rows instead, for all lists of that browser; the
page then goes on below the window, with the head of the list under the menu and the page numbers at the foot of the
window.

Nothing stands under a list that grows, where nobody would come to see it: what belongs beside it is a tab. A page of
several parts, as that of a server or a rack, names them in a line under the menu, with a mark where something is wrong.
It begins at the one you pick and has as many of the next ones as the window has room for; **Show all** has all of them
under each other.

A page comes in over the one before it, and going back leads to where the page and its list were. The window is all that
scrolls.

### What moves

The pages show that the room is at work, and nothing on them moves for show.

| What | When |
| --- | --- |
| A light passes over a device on the dashboard, in its rack, on the plan and in monitoring | it was read |
| The lights on the front of a server in a rack blink, faster under load, and those of a switch at the ports with a link | the machine is on and answers |
| The strip beside the title gets a bar, with the name of the device | one was read, for the last minute |
| The edge of a device and its mark in the list of issues breathe | something critical is wrong with it that nobody has acknowledged |
| A figure turns to its new value, and a graph goes on to it | a reading came |
| A row makes room for itself or closes up, and a cell lights up | an issue, a job, a console or a device came, went or changed |

**Motion** in the account's menu follows the system's setting, or turns all of it on or off for the browser at hand.

### Import and export

Devices come in from a spreadsheet (CSV or XLSX, with the columns matched on the page), from a dcimsum file, from a
NetBox or from an openDCIM, which names what it cannot carry over by its openDCIM name and id. A patch panel comes in
with its paired ports from each of them: a sheet has a column for how many pairs it has, and a NetBox panel whose front
ports each go to one rear port becomes one with as many pairs. A sheet may say where a device is by its lowest unit or
by all of them (14-15) and name rooms that are not there yet, for whose site the page asks, the columns nothing is read
from are named, and rows that cannot come in can be left out while the rest goes in. A sheet with the models of its
devices needs no heights or weights, and the device types of a NetBox that are in use come in as [models](#models).
[Custom fields](#custom-fields) are columns of a sheet, come in from a NetBox and an openDCIM, and are in every file
that goes out. The whole record, or one room of it, goes out as one JSON file, and any filtered list of devices as a
spreadsheet, an ssh_config or an Ansible inventory; the list of models goes out as a spreadsheet too. RMAs, RCA reports,
disposals, the meters and bills of the energy, the targets of reliability, label templates and the pictures in texts are
not in the JSON file: the first two have files of their own, and all of them are in the backup of the database, which is
made every day.

### Following a NetBox

A NetBox is read once, or every hour, day or week from then on. A value that came from it follows it; one that someone
changed here stays, and the report of each run names it with what NetBox has. A setting has NetBox's values win instead,
or only adds what is new. Nothing is deleted: what is gone from NetBox is listed. The first look shows what would come
in before anything is stored.

### The database and several servers

The data is in a file of dcimsum's own, or in [PostgreSQL, MySQL or MariaDB](running.md#the-database) for those who run
one. Then [several servers](running.md#several-servers) can work on it at once: each answers and stores, and when one is
gone the others go on, with a database that is itself kept on several machines too. A backup of one database goes into
any other, so an installation can start with the file and move later. On [Kubernetes](kubernetes.md) the chart does all
of it, with a PostgreSQL of the CloudNativePG operator if there is none yet.

### Passwords and keys

What dcimsum signs in with is sealed in its database with a key that is a file of its own and can be changed, or stays
in a [HashiCorp Vault or an OpenBao](connections.md#secret-stores), from which it is read every minute. Rules give one
credential to hundreds of devices, and one device or many can be given [one of their
own](connections.md). A new password is tried on one of them before it is saved, and the list says what
uses each credential and which was not changed for a year.

The address and the certificate or key of what is signed in to are kept from the first time. One that is another later
is marked, with the old and the new fingerprint drawn and written beside each other, and nothing is sent to it until an
admin trusts it.

### History and audit log

Every change of a collected value is kept with its time for a year, and every edit by a person stays in the audit log
for two years. The Settings page changes each time, and shows [what the data takes](running.md#what-the-data-takes), how
fast it grows and when the disk is full.

### The first setup

The first start prints a link to a setup in the browser that goes from an empty server to racks, power and devices that
are being read: the admin account, a name and a time zone, and how to begin, which is a new room, a list or a NetBox to
import, or the example.

<p>
  <img alt="The fifth step of the setup, Power: the steps done are listed at the left with what was given in each. The fields ask for two sides with a UPS and a panel each, the voltage and the breaker. Beside them the room is drawn with its lengths and twelve racks, and two lines that go from the panels at the wall to every rack." src="assets/screen-setup-dark.webp" width="100%">
</p>

- **The room** is drawn as its numbers are typed, with the rows of racks and their names.
- **The power** of all of it is made in one go: a source and a panel for each side, and for every rack a circuit of each
  with a PDU on it. The Power page does the same for any room later, and leaves what feeds a rack as it is.
- **The devices** are looked for in a network, with the accounts given a step before. The networks the server stands in
  are offered. What let dcimsum in comes ticked, with its name and its model, and is recorded and read with one press; a
  password that was refused is seen at once.

Each step can be skipped, and gone back to from the list at the left. What is left is on the dashboard: places in the
racks for the devices, their cables, alerts. `dcimsum setup` does the first of it in a terminal, for a server without a
browser near it.

### Users and sign-in

Admins, operators and viewers, with a password here or with the account they have already: an OpenID Connect provider
such as Keycloak, a SAML 2.0 provider such as Okta or AD FS, or a directory such as Active Directory and OpenLDAP.
Groups there decide the role at each sign-in, and it can hold for [some places alone](#teams-and-places).

Beside a password typed at dcimsum, a [code from a phone](sign-in.md#two-step-sign-in) can be asked for: each user turns
it on for themselves, or an admin asks it of admins or of everyone. Recovery codes sign in without the phone.

A SAML provider is set up from its metadata, which shows its certificates with their ends, and an admin can try a
sign-in before anybody uses it: the page lists what the provider sent and the role that follows, or why it would be
refused. A new certificate at the provider is taken over by itself. [Sign-in](sign-in.md) has the steps for each.

### Teams and places

An account sees everything, or only what it is given: sites, server rooms, and what is of its teams. In each site and
room it is a viewer or an operator, and somebody who sees all of it can be an operator in one room. The rest is left out
for them wherever it could show: in the lists and their numbers, the search, the plan, the issues, exports, the
calendar, the API, the command line and what an agent is told. An address of something else says that there is nothing
there. Where a rack stands in a room and how large it is are for the operators of the room; its team has its name, its
tags and the devices in it.

A device of a team in a rack of others keeps the units it has: its team can take it out or make it smaller, and to other
units it goes by the operators of that rack. A device in no rack is seen by its team, and by whoever has the room whose
plan it is drawn on. So an operator of a room alone does not take a device out of its rack without deleting it or giving
it to a team, and does not take the only place on the plan from a cooling unit. A network that such an operator writes
down says nothing of the addresses in it that others have.

A team is who a rack or a device belongs to. A device is of the team of its rack unless it has one of its own, so that a
rack can hold the switch of the network team among the servers of another. Whoever sees only a part of a rack sees the
units of the others as taken, without a name. The lists of racks, devices and issues are narrowed and sorted by team,
many racks or devices are given to one at once, the plan can be painted by team, and an alert channel can tell of one
team's.

<p>
  <img alt="The page of the team AI research. Along the top its power and its warmest inlet over a week. Under them its racks with the units used in each and what they draw, its people with their roles, and its energy, average and peak power and units in January." src="assets/screen-team-dark.webp" width="100%">
</p>

The page **Teams** has for each team its people, racks, devices, units, power and health, and for each month the energy
its devices drew, their average and peak power and the units they took, which goes out as a spreadsheet to share out
costs by. The people of a team are accounts or a group of the identity provider, and a team can be given places besides
what it owns. The tenants of a [NetBox](connections.md#following-a-netbox) come in as teams.

### The API and the command line

Everything the pages do is an operation of an HTTP API described in OpenAPI 3.1, which the page Account shows with an
example for each. Scripts use a token with a role of its own, and the command line talks to the same API from any
machine. `dcimsum qr` prints the QR code of a rack's or a device's page, for a label or a phone in front of the screen.

### Running it

One binary that needs nothing beside it, or a container image. `dcimsum service install` makes it a systemd service with
a user of its own and as few rights as it can do with. The first run is set up on a page, or in a terminal with
`dcimsum setup`. [Installing](install.md) and [Running dcimsum](running.md) have all of it.

### Tools for agents

An MCP client, such as an agent or an editor, gets what dcimsum can do as tools: it finds devices, reads their health,
records changes and gives power orders, as far as the role of its token goes. [dcimsum as an MCP server](mcp.md) has
how to connect one, and the tools.
