# The first days with dcimsum

From an empty installation to one you work with: first what to put in, in an order that lets each step help the next,
then the jobs that come up every week. The names in **bold** are those on the pages. Most steps also have a command, for
a script or for a list that is already in a terminal; `dcimsum login URL` signs a terminal in once.

The bar at the top has what is looked at every day. **Models**, **Import and export**, **Access**, **Alerts**,
**Users**, **Teams**, **Labels**, **Spare parts**, **RMA**, **Disposals** and **Custom fields** are in its menu
**Manage**.

To look around first, open [the demo](https://kanggu12.github.io/dcimsum/), which runs in the browser, or let the setup
fill in the same example data center. It is taken out again under **Import and export**.

**Put in**

1. [The room](#1-the-room)
2. [The devices](#2-the-devices)
3. [The first collection](#3-the-first-collection)
4. [What differs](#4-what-differs)
5. [The cables](#5-the-cables)
6. [The power](#6-the-power)
7. [Alerts, people and backups](#7-alerts-people-and-backups)

**Every week**

- [Look over the machines](#look-over-the-machines)
- [Find a place for new servers](#find-a-place-for-new-servers)
- [Put new servers in](#put-new-servers-in)
- [Move a device](#move-a-device)
- [Turn a server off for work on it](#turn-a-server-off-for-work-on-it)
- [Find out what a power failure takes down](#find-out-what-a-power-failure-takes-down)
- [Follow a cable](#follow-a-cable)
- [Check a rack](#check-a-rack)
- [Models](#models)
- [Warranties and spare parts](#warranties-and-spare-parts)
- [Send a part back to its maker](#send-a-part-back-to-its-maker)
- [Dispose of a device](#dispose-of-a-device)
- [Hand in the energy of a month](#hand-in-the-energy-of-a-month)
- [Report how dependable a room was](#report-how-dependable-a-room-was)
- [Share a room among teams](#share-a-room-among-teams)
- [Fields of your own](#fields-of-your-own)

## 1. The room

The setup asks for the size of the room and how many racks stand in it, draws them, and goes on to their power, the
accounts and the devices. What was skipped there is under **Getting started** on the dashboard. Open the room on **Floor
plan**, and **Edit plan** puts the rest in: drag along the floor for a row of racks, and pick walls, doors, cooling
units and UPSes from the bar. A picture of the building can lie under it to draw after. Nothing is stored until
**Save**.

Rack names matter more than the drawing: a list, a label and a phone at the rack all go by them. Select a row in the
editor to number it at once.

```sh
dcimsum add-racks A01 --room "Hall A" --count 12
```

## 2. The devices

Three ways, and they mix:

- **You have a list.** **Import and export** takes a CSV or XLSX file. Its columns are matched by their names, in
  English or Korean, and shown for you to correct; those that are not taken are named. The review says what would be
  added, changed or refused before anything is stored. A NetBox and an openDCIM are read the same way ([Connecting
  dcimsum](connections.md#following-a-netbox)).
- **You have a network.** **Devices**, **Discover devices** asks a range of addresses who answers SSH or as a BMC. With
  an account to sign in with, each comes with its model and serial number, a server together with its BMC. The networks
  on record and those the server stands in are offered; `dcimsum discover --networks` lists the latter.
- **You have the rack in front of you.** A click on free units of a rack puts one device there, or a numbered row of
  them.

The least a list needs is a name. With these it is worth most:

```csv
name,kind,rack,position,height,model,serial,host ip,bmc ip
cn001,server,A01,1,1,EX-2200,EX0001001,192.0.2.11,192.0.2.111
cn002,server,A01,2,1,EX-2200,EX0001002,192.0.2.12,192.0.2.112
leaf-a01,switch,A01,42,1,EX-T48,,192.0.2.2,
```

```sh
dcimsum import servers.csv --room "Hall A" --dry-run
dcimsum import servers.csv --room "Hall A"
```

A list that has the rooms in a column of its own makes those you have not drawn yet with `--create-missing`. With more
than one site and no column for it, `--new-room-site North` says where they go. The page asks for it once **Add missing
racks, rooms and roles automatically** is on.

What many of them have in common, a tag, a role or a team, they are given together: narrow the list of devices with its
filters, tick the box at its head and choose **Select all**. A selection holds over the pages of the list, and one change
takes up to 5,000 devices.

What your list has and dcimsum has no field for, such as a cost center, goes into [a field of your
own](#fields-of-your-own): define it first, and a column of its name is taken for it.

The model says the most of a device: its height, weight and power inlets come from it where the list does not say them,
for the 5,796 models dcimsum knows and for those of your own under **Models**. The review names what each model filled
in.

## 3. The first collection

[Reading your machines](collection.md) has the account a server needs, what sudo adds, and the ports. Give the accounts
to dcimsum under **Access**, with a rule that says which devices each is for, try one device with **Collect now** on its
page, and then leave it to the schedule.

Devices in a network that the server does not reach are read through a [gateway](gateways.md) there, or a
[jump host](collection.md#behind-a-jump-host).

A device that does not answer is under **Issues** with the reason. [When a collection does not
work](collection.md#when-a-collection-does-not-work) goes through them.

## 4. What differs

**Drift** lists every device whose record is not what was read from it: another serial number, another address, a cable
in another port. Two things can be true. Where the machine is right, take what was seen into the record, for one device
or all that are selected. Where the record is right, someone has to go to the rack, and the line stays until that is
done.

The first time the list is long, and most of it is a list of serial numbers that nobody had typed in. Take those over at
once and look at the rest.

## 5. The cables

Do not type them. Once servers or switches are read, **Cables** offers the links that LLDP and the switches' MAC tables
show and that have no record. Look through them and record them all.

What nobody sees is typed: power cables, and cables through a patch panel. A patch panel is a device with a number of
pairs. Front port 3 goes on to rear port 3, and dcimsum follows a cable through it to the device at the far end.

```sh
dcimsum links --record
```

## 6. The power

On **Power**, **Set up a room's power** makes it for all racks of a room, or for one row: a UPS or utility feed and a
panel for each side, and for every rack a circuit of each with a PDU on it. It says first what it would make, takes PDUs
that stand in the racks already, and can be run again when racks have come.

```sh
dcimsum power-chain build --room "Hall A" --side A --side B --volts 230 --amps 32 --dry-run
dcimsum power-chain build --room "Hall A" --side A --side B --volts 230 --amps 32
```

What is different somewhere is added by itself, from the top down: a source, a panel, the circuits of a panel, several
in one go, and into each circuit its PDU. Then the power cables of the servers, from each power supply to an outlet.

```sh
dcimsum power-chain add source UPS-C --side A --rated 80000
dcimsum power-chain add panel PP-C1 --room "Hall A" --source UPS-C --volts 400 --amps 250
dcimsum power-chain add circuit PP-C1/C1-01 --volts 230 --amps 32 --count 12
```

From then on the page says what each part carries, what it would carry if its partner failed, and which devices have
only one way for their power.

## 7. Alerts, people and backups

- **Alerts** sends issues to Slack, Teams, Discord, Telegram, mail and [others](connections.md#where-it-sends). One
  channel for everything critical is a good start; a second one for a room or a kind of issue can come later. Send a
  test message.
- Where the team works in a Jira or a ServiceNow, a channel there [opens a ticket](connections.md#tickets) for each
  issue, comments on it and closes it, and the issue shows the ticket with its state.
- **Users** makes accounts: viewers look, operators change the record, admins also hold the credentials. People can sign
  in with [the account they have](sign-in.md), with OpenID Connect, SAML or a directory. Somebody who is there for one
  room or for the machines of one team [sees those alone](#share-a-room-among-teams).
- A backup is made every day into the data folder. It is of use only on another machine, together with `secret.key`:
  [Backup and restore](running.md#backup-and-restore).

---

## Look over the machines

**Monitoring** has a tab for each of the two that watch a machine: its operating system and its BMC.

- **Operating systems**: pick CPU, memory, the fullest disk, GPU or waiting. Every machine is a cell in the row of its
  rack, darker or lighter by that value, and **Ranking** has the ten highest or lowest. An idle GPU server and a rack
  that does all the work stand out. The kernel log below has the errors of the last week, from servers read with
  [sudo](collection.md#linux-servers).
- **BMCs**: power supplies and fans that failed, the sensors nearest to their limits, and the logs of the BMCs. Under
  **Firmware versions**, the last block of a bar is the machines with the oldest version: press it for their names.

A cell, a name or a log entry leads to the machine, whose tabs **Software** and **BMC** have the same for it alone.

```sh
dcimsum monitor os --sort wait
dcimsum monitor bmc --sort margin
dcimsum events --bad --since 7d
```

## Put it on a screen

**Display mode** on the dashboard takes all of the screen and is read from the other end of the room. Move the pointer
to choose what it shows, how often it goes on to the next view, how large the letters are, and whether a new critical
issue makes a sound; the arrow keys go through the views, `F` turns the full screen on and off, and `Esc` leads back.

How much is on the screen goes by its size: a small one has the room and the worst issues, a large one also the last day
of each figure and what has just happened, and a very wide one two or three rooms beside each other. Larger letters, for
a screen that is read from farther away, leave room for less.

What you choose is in the address, so a machine that hangs behind a screen can start with it. Make an account for it
with the role Viewer, sign in once, and have the machine start this at login:

```bash
chromium --kiosk --autoplay-policy=no-user-gesture-required "https://dcim.example.com/display?every=30&sound=1"
```

| In the address | What it does |
| --- | --- |
| `show=racks`, `monitor` or `power` | starts with that view; without it with everything at a glance |
| `every=15`, `30` or `60` | goes on to the next view after so many seconds; without it the view stays |
| `sound=1` | a new critical issue makes a sound |

The sign-in lasts while the screen is in use, for 30 days at the most, or for as long as **Sign out after inactivity**
in the settings where that is longer. An account of an identity provider signs in every day. The browser keeps the
screen from going dark over HTTPS, or on the machine that dcimsum itself runs on; over plain HTTP turn that off in the
settings of the system.

## Find a place for new servers

1. **Racks**, **Find a place**. Type how many come, how high each is, what it draws and what it weighs. For a model
   that dcimsum knows, its name is enough.
2. The racks that take them are there as you type, the best first. When none takes all of them, **Several racks**
   spreads them.
3. **Reserve** keeps the units: say what for, and until when. **Add devices** puts them on record there at once, with
   addresses counted on from the first, and **Plan work** makes a work order with a step for each.
4. When they come, **Racks**, **Reservations**, **Add the devices**. The names, the units and the model are filled in,
   and the reservation ends with the last of them.

```sh
dcimsum space --count 8 --height 2 --watts 800 --reserve "Order 1182" --until 2027-01-15
dcimsum reserve fill "Order 1182" --first web01
```

## Put new servers in

Servers whose units are reserved go in with **Add the devices**, as above. A work order is for when somebody else does
the work at the rack, a step at a time.

1. **Work orders**, **New work order**. Give it a title, a time and who does it.
2. Add a step of the kind install. For ten servers, say how many: the names and units count on, and each becomes a step.
3. Add steps that connect them. The servers this work puts in can be picked as an end, before they exist.
4. At the rack, open the work order on a phone and go through it a step at a time. **Done** puts the device on record in
   that place, and collection finds it from then on.
5. Once the last step is done, **Make labels** on the same page has a label for each server and for each end of each
   cable.

A cable or a move that was marked done by mistake is taken back right there. For a server that was not put in after all,
change its record.

```sh
dcimsum work add "Install the new nodes" --kind install --at "2027-02-01 09:00"
dcimsum work step 1 install cn101 A05 1 --count 10
```

## Move a device

In the same rack, drag it, or press the arrow keys. To another rack, plan it: a move step shows which cables hang on the
device and offers steps that disconnect them before and connect them after, a power cable to a free outlet of the new
rack's PDUs, or left open where there is none: marked done, that step asks which outlet it went into. A move made
straight on the page (**Move**) leaves the cables where they were on record.

Which rack has room for it, the same sheet says: with a rack chosen it has the units, the power and the weight there
with the device in it, and what each circuit carries when the other side fails. **Find a rack that takes them** lists the
racks that have enough of all of it, the best first.

## Turn a server off for work on it

1. On its page, **More**, **Maintenance window**, so that nobody is woken by it.
2. **Power**, **Shut down**. The dialog says who is signed in and what Slurm and Kubernetes run there, and where a
   cluster allows it, dcimsum drains the node first and puts it back after.
3. **Console**, the serial port or the screen, shows it start again.

A server without a BMC is switched through its PDU outlets, once the PDU has [a credential that may
write](connections.md#switching-pdu-outlets).

```sh
dcimsum quiet add --device cn017 --for 2h --reason "new memory"
dcimsum power off cn017 --drain
```

## Find out what a power failure takes down

On **Power**, the sign under **If it fails** at a source, panel, circuit or PDU lists the devices that go dark, those
left with one feed, and the load that moves to the other side. A power supply that has failed already counts as failed.
Before work on a UPS, this is the list to go through.

```sh
dcimsum power-chain fail source UPS-A
```

## Follow a cable

On a device's **Network** tab each port has the way of its cable, through every patch panel to the port at the far end.
With a label in your hand, type it into the search (`/`): it finds cables, circuits and devices. In front of a switch,
type the switch and the port: `leaf-a02 Ethernet5` finds the cable in it, and `dcimsum search` does the same.

```sh
dcimsum trace cn001 eth0
```

## Make labels

1. **Manage**, **Labels**. Pick devices, racks or cables above the cards, and a card with the label you want. The **...** of
   a card copies or edits it; **New template** starts from an empty one. Type `{` in a line to put in a field, such as the
   serial or the rack and unit, and the label beside it changes as you type.
2. Tick what the labels are for. From a device, a rack, a cable path or a work order, **Make labels** opens the page with
   them ticked.
3. Under **Print to** pick the paper: labels one to a page, A4 sheets, a label printer on the network, or a ZPL file. An
   administrator adds a printer there, with its address and its resolution.

**Use as the standard** makes a template the one that everybody starts with.

## Check a rack

Print the rack's label with its QR code and put it on the door. Scanning it opens the rack on a phone. **More**,
**Check this rack** goes from the top unit down: each device matches, is different, or is missing, and one that is not
on record is added. What was found waits under **Drift**, **Rack checks** until someone settles it. **Racks** sorts by
when each was last checked.

## Models

**Models** lists what is in use, with what its devices lack. **Fill in** shows the devices that would change, and puts
the weight, the height or the power inlets of the model into those that are left ticked. Opening a model shows what the
library has of it; what is entered there wins over it, for all devices of the model.

```sh
dcimsum models --gaps
dcimsum set-model "EX-2200" --weight 28.6 --watts 1100
dcimsum fill-model "EX-2200" --weight --inlets --dry-run
```

## Warranties and spare parts

A device has the last day of its warranty and a model the end of its support, entered once for all devices of it under
**Models**. **Devices**, **Other filters** draws how many warranties end in each month of the coming year. **Spare
parts** keeps what each room has: take one out and say which device it went into, and the part and the device both
remember it.

```sh
dcimsum warranty --warranty-within 90
dcimsum spares take "Power supply 1600 W" --room "Hall A" --device cn017
```

## Send a part back to its maker

1. On the page of the device, press **RMA** beside the issue, or pick **Start an RMA** under **More**. The part and its
   serial number are filled in. Enter the vendor and press **Create**.
2. **Statement** has what the vendor asks for. Print it, save it as a PDF, or copy it as text into their form.
3. When a step is done, enter its day and what came with it on the page of the RMA and press **Mark as done**. To pass
   over a step, press the one after it.

```sh
dcimsum rma parts cn017
dcimsum rma add cn017 --serial EXP0888249 --vendor "Example Systems" --fault "No output"
dcimsum rma sheet "#1"
dcimsum rma step "#1" approved --number R-5518203 --due 2027-01-13
```

## Dispose of a device

1. Pick **Dispose** under **More** on the page of the device, or tick several in the list of devices and press
   **Dispose**. Say how they go, to whom and when.
2. Open one under **Manage**, **Disposals** and enter what was done to the data on each disk, or on all of them with one
   press.
3. Once it has left, press **Mark as gone**. The device and its cables are taken off the record, and the disposal stays.
   **Disposal certificate** prints a page to sign.

```sh
dcimsum disposals add cn002 --way recycled --to "Example Recycling" --on 2027-01-23
dcimsum disposals erase cn002 --how wiped --by "Operations team"
dcimsum disposals finish cn002 --by "Operations team"
```

## Hand in the energy of a month

**Power**, **Energy** has what the IT equipment took in each month, as far as it was read. What the whole facility took,
with its cooling, is told once:

1. **Meters** picks the devices whose power is that of a site or a room: the UPS in front of it, its PDUs, or a power
   meter that is read over SNMP. They count for the hours that they were already read in as well.
2. Or **Bills** takes the energy and the cost of each month. A column copied from a spreadsheet fills the year.

The settings under **Energy** have the price, the currency and the grams of CO2 of a kilowatt-hour. **Print** puts the
month on one sheet, with a line for every site and room.

```sh
dcimsum energy --month 2026-11
dcimsum energy --from 2026-01 --to 2026-12 --out energy-2026.xlsx
dcimsum energy meter add "Hall A" ups-a ups-b
dcimsum energy bill Main 2026-11 --kwh 41200 --cost 7004
```

## Report how dependable a room was

**Manage**, **Reliability** has the availability, MTTR, MTTA and MTBF of the last 30 days. Choose a month, a room or a team
over it, or press a month in the graph or a row of the table.

1. **Targets** has the availability that is agreed on, such as 99.9%, and says how long a device may be down by it. A room
   or a team with an agreement of its own gets its own number under it.
2. The same sheet has what counts: whether a device is down when it cannot be reached or with any critical issue, and
   whether all hours count or those of work. With those of work, an issue that came and went in a night is not counted.
3. Enter maintenance as a quiet time before you begin. It is left out then, as neither up nor down.

**Print** puts a month on one sheet, and **Export** has the places, the months and every device and outage in a workbook.

```sh
dcimsum reliability --month 2026-12
dcimsum reliability --days 90 --room "Hall A" --sheet outages
dcimsum reliability --month 2026-12 --out reliability-2026-12.xlsx
dcimsum reliability target "Hall A" 99.95
```

## Find out why something failed, and write it down

1. Tick the issues that belong together in the list of issues and press **RCA**. For one alone, press the magnifying glass
   beside it on the page of its device.
2. The form has the times and the devices. Add what began at about the same time where it is part of it, and press
   **Create**.
3. The timeline is filled in. Mark the entries that tell the story, hide what has nothing to do with it, and add what was
   seen and done at the rack.
4. Write the summary and the impact, add the causes, and ask "why" until the answer is something that can be changed.
5. Add what is done about it, each with an owner and a day. **Make a work order** hands one on to whoever goes to the
   rack.
6. **Send to review**, and **Mark as done** once it was read. **Report** prints it.

**Manage**, **Root cause analysis (RCA)** has all reports, all actions that are still to be done, and what the reports come
to over a year.

```sh
dcimsum rca add "Rack A04 lost its switch" --issue 812 --issue 813
dcimsum rca cause 7 "Everything in the rack hangs on one switch" --role root --kind design
dcimsum rca action 7 "Give the rack a second switch" --kind prevent --owner "Network team" --by 2027-01-25
dcimsum rca sheet 7 --out rca-7.xlsx
```

## Write a note that helps the next person

1. Open the form of a device, a rack, a work order or a report and write in **Notes**. Press `/` for a table, a
   checklist, code or a callout, and `@` with the first letters of a device to link it.
2. Copy a screenshot and paste it where it belongs. On a phone, **Picture** opens the camera.
3. Press **Write in a large window** for a longer text, and **Done** to go back to the form.
4. Save. Whoever works through a checklist ticks its boxes on the page itself, in the steps of a work order and in the
   causes and actions of a report as well.

With the keyboard alone, `Alt+F10` goes from the text to the tools of the table, the code or the picture that the cursor
is in, the arrows go along them, and `Escape` goes back.

A text from a script is Markdown:

```sh
dcimsum add-pictures rack-a04.jpg
dcimsum rca set 7 --lessons "$(cat lessons.md)"
dcimsum work text 1 2 "- [x] Label both ends"
```

## Share a room among teams

1. **Teams**, **Add team**: a name, a few letters for the lists, and its people, as accounts or as a group of the
   identity provider.
2. In the list of racks, tick the racks of the team and pick it under **Set the team**. Their devices are of it too. A
   device that is of another team, such as a switch of the network team, has its own in its form.
3. On the page **Users**, set **Can see** of the people to **Only some places**. They then see what is of their teams,
   and the sites and rooms that are added there, each as a viewer or an operator. **Teams** there puts somebody into a
   team as well.
4. To have a team told of its own issues, add a channel under **Alerts** and pick the team under **Where**.

A device of a team in the rack of another shows them that rack with the other units as taken, and stays in its units:
moving it there is for the operators of that rack. Whoever has a room alone deletes a device that goes, or gives it to a
team first: in no rack and no team it would be seen by those alone who see everything. To see what somebody sees, sign in
as an account that has the same.

```sh
dcimsum teams add "AI research" --mark AI
dcimsum teams give "AI research" --room "Hall A" --rack "A0*"
dcimsum teams set "AI research" --member mina --place "Main/Hall A=viewer"
dcimsum racks --team "AI research"
dcimsum teams usage --month 2026-12 --out december.xlsx
```

At the end of a month the page **Teams** has the energy, the average and peak power and the units of each team, to share
out the costs by. It counts from when racks were given to a team.

Some things stay with those who see everything, as they are of no single place: credentials, imports, alert channels,
scans of a network, models, and the raw output of a device, in which the machines beside it have names.

## Fields of your own

What you keep of a device or a rack that has no field here, such as a cost center or a security level, an admin defines
under **Manage**, **Custom fields**. From then on it is in the forms and on the pages. In the lists of devices and
racks, **Columns and filters** has the ones to show as columns and to narrow the list by, and **Save as view** keeps
both. With several devices ticked, **Change** gives all of them a value, a role, a team or tags; with racks it is
**Set fields**.

```sh
dcimsum fields add cost_center --name "Cost center" --for device,rack
dcimsum fields add security --name "Security level" --kind choice --choice Internal --choice Confidential
dcimsum set cn017 --field cost_center=CC-1100 --field security=Internal
dcimsum devices --field cost_center=CC-1100 --field "security!="
dcimsum fields set security --rename Internal=Restricted
```

In a CSV or XLSX file they are the columns `field.cost_center` and `field.security`, or simply their names. In the API a
device and a rack have them in the object `fields`: a change with `fields` gives all of them, and one without it leaves
them as they are. `GET /api/v1/devices?field=cost_center=CC-1100&sort=field.security` is a list by them.
