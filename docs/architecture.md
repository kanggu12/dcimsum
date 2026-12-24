# Architecture

How dcimsum is built and why: for whoever decides whether it fits their network, runs it, or changes it. How to use
it is in [What dcimsum does](features.md), and the folders of the code are in
[Contributing](../.github/CONTRIBUTING.md#how-the-pieces-fit).

- [The parts](#the-parts)
- [One read of a device](#one-read-of-a-device)
- [What the record is and what was seen](#what-the-record-is-and-what-was-seen)
- [The ways in](#the-ways-in)
- [What is kept, and where](#what-is-kept-and-where)
- [Trust and secrets](#trust-and-secrets)
- [Size and load](#size-and-load)
- [Availability](#availability)
- [The demo](#the-demo)
- [Design decisions](#design-decisions)

## The parts

<p>
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="assets/how-it-works-dark.png">
    <source media="(prefers-color-scheme: light)" srcset="assets/how-it-works-light.png">
    <img alt="A browser, the command line and scripts, agents and editors, Prometheus and calendars reach dcimsum over HTTP on one port. Inside are the pages and the API, sign-in, the scheduler, consoles, trust, the database and alerts. dcimsum reads servers over SSH, servers and BMCs in closed networks through jump hosts, BMCs over Redfish and IPMI, switches, PDUs, UPSes, cooling units and room sensors over SNMP, and Kubernetes, Slurm, Prometheus, a NetBox and an openDCIM over HTTPS or SSH." src="assets/how-it-works-dark.png" width="100%">
  </picture>
</p>

dcimsum is one program, written in Go, that is the whole server: the pages, the API, collection, alerts and the
database. It listens on one port and keeps everything in one folder. There is no second service to run, no agent to
install on the devices, and nothing is loaded from the internet. The data can be in PostgreSQL, MySQL or MariaDB instead
of that folder, for those who run one or want several servers of dcimsum on it.

| Part | What it does |
|:---|:---|
| Pages | A React app, built ahead and served from inside the program. It uses the API and nothing else. |
| API | Every operation, described in OpenAPI 3.1. The pages, the command line, the MCP tools and scripts all go through it, so a role or a check is in one place. |
| Scheduler and collectors | Decide when each device is due, and read it over SSH, Redfish, IPMI or SNMP. |
| Clusters, NetBoxes and openDCIMs | Ask each Kubernetes, Slurm and Prometheus every minute how its nodes are, take in what is new in a NetBox on its schedule, and read an openDCIM when asked. |
| Consoles | Hold the connections to shells and serial ports, with the last of what each printed, for whoever looks at them, and pass the screen of a BMC on to the browser. |
| Health and alerts | Turn what was read into issues, tell the channels that want to know, and read back the states of the tickets that were opened, in one request for all of a channel each five minutes at most. |
| Jobs | Long work that outlives the request that asked for it: collecting from many devices, a scan, power orders through BMCs or PDU outlets with the drains of their nodes. |
| Events | Tell open pages what changed, over one stream per page, so that they fetch that and nothing else. |
| Store | The database, with one writer and many readers: an SQLite file, or one on a PostgreSQL, MySQL or MariaDB server. |
| Models | The heights, weights, inlets and ports of 5,796 device models, a list of 115 KiB in the program that is unpacked when it is first asked for. What is entered of a model is in the database and wins over it. |
| Vault | Seals passwords and keys with a key that is not in the database. |

## One read of a device

<p>
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="assets/one-read-dark.png">
    <source media="(prefers-color-scheme: light)" srcset="assets/one-read-light.png">
    <img alt="Five steps. Due: every device has its own time. Credential: the first rule that fits, and only to an address an admin has set or confirmed; after three refusals it is not tried again until someone collects by hand. Identity: the host key or certificate is the one seen the first time; with another key no password is sent until an admin has looked. Read: one script over SSH, or Redfish, IPMI and SNMP, with limits of time and size; with no answer the last facts stay. Store: facts, changes and readings in one write, from which come drift, issues, pages, graphs and metrics." src="assets/one-read-dark.png" width="100%">
  </picture>
</p>

1. **Due.** Every device and every way to it (SSH, BMC, SNMP) has its own time. Up to 32 of each way are read at once
   and the others wait their turn, so a thousand devices are not a thousand connections. A full read that could not
   reach the device is tried again after half an hour. A device that is slow is read less often, so that it is being
   read a tenth of the time at the most. When an operating system goes silent, starts or counts an error, its BMC is
   read at once, and when a BMC writes of a fault, its operating system is: each device once in ten minutes, and thirty
   in a minute over all of them, so that a room that goes dark is no storm of reads.
2. **Credential.** A device has a credential of its own, or rules decide: by role, tag, room, name or network. A
   password goes only to an address that an admin has set or confirmed, so an operator cannot point a device at a
   machine of their own and receive it.
3. **Identity.** The host key or the BMC's certificate has to be the one seen the first time. With another one, nothing
   is sent until an admin has compared the two.
4. **Read.** Over SSH it is one POSIX shell script, sent over the connection and run by `sh` at the lowest priority. It
   changes nothing on the server and leaves no file there, and the connection serves the short reads of an hour ([What a
   read costs](collection.md#what-a-read-costs)). Its output goes back as it is and is parsed in dcimsum. Each part of
   it and the whole have a limit of time and size, so a device that hangs or pours out data holds up only itself.
5. **Store.** Facts, what changed since the last time, new entries of the log of the BMC or the kernel, and the readings
   for the graphs go in as one write. Drift and issues are worked out from them in the same step. With several servers
   the one that leads does all of this, and another goes on from what is stored.

After three refused sign-ins in a row the pair of device and credential rests until someone collects by hand, because
many BMCs and servers lock an account that fails too often.

## What the record is and what was seen

Two things are kept apart that other tools mix:

- **The record** is what people say: this server is `cn042`, stands in rack B07 at U12, has this serial. Only a person,
  an import or an API call changes it.
- **The facts** are what the device said: its serial, its disks, its addresses, each with the time it was seen and
  which way. Only a collection changes them.

Drift is where the two disagree. Collection never overwrites the record, so a wrong cable, a swapped node or a typing
mistake shows up, and a person decides which of the two is right.

A device that stops answering keeps its last facts, with their time. "Not seen since Tuesday" is a fact too, and
different from "has no disks".

## The ways in

| Way | For | How it is let in |
|:---|:---|:---|
| `/` | People, in a browser | A session cookie, after a password or [an identity provider](sign-in.md) |
| `/api/v1/` | Scripts, the command line, the pages | The session, or an API token with a role |
| `/mcp` | Agents and editors, over [MCP](mcp.md) | An API token |
| `/metrics` | [Prometheus](running.md#prometheus) | An API token |
| `/api/v1/calendar/` | Calendar programs, which read the [maintenance windows](connections.md#alerts) and work orders | The key in a user's calendar address |
| `/api/v1/health` | Monitors and load balancers | Open; it says only whether the server works |

There are three roles. A viewer reads, an operator also changes the record and collects, and an admin also manages
users, credentials, connections and settings. Power control and consoles are for admins, or for operators too when a
setting says so. A token has its own role, never above the one of its user.

A text console is a WebSocket on the same address. The server holds the connection to the device and the last of what it
printed, so a page that comes back, a second window and a colleague see the same console, and one of them at a time has
the keyboard. It ends when nobody has looked at it for 10 minutes, when nothing was typed or printed for an hour, when
consoles are turned off in the settings, and when the server stops. Who signs out or loses the role sees nothing more of
it from then on. The server says on the line every five seconds that it is there and how much of what was typed it has,
so that a page notices a line that broke without a word, and says which keys were not sent. What was typed into such a
line is not carried out later. A serial port is asked every ten seconds whose it is (IPMI's Get Payload Instance Info):
one that somebody else took is left to them, and one whose BMC was away is opened again. A graphical console is a
WebSocket too, and is its opener's alone, on one page: it ends when that page closes.

## What is kept, and where

Everything is in the data folder:

| File | What it is |
|:---|:---|
| `dcimsum.db` | The database: the record, facts, readings, history, users, sealed credentials, pictures of the floor, photos. Not there when the data is on a [database server](running.md#the-database). |
| `secret.key` | The key the credentials are sealed with. It can come from another file or from `DCIMSUM_SECRET_KEY` instead. |
| `backups/` | A whole copy of the database every day, 7 of them by default. |

A backup is an SQLite file whichever database it is a copy of, and can be put into any other. That is how an
installation moves from one to another.

The store's SQL is written once, as SQLite reads it. For the servers a thin layer under it puts the few things they say
in another way into their words: the marks of parameters, the functions on JSON, what to do with a row that is there
already. The tests run on the oldest and the newest release of each that dcimsum supports, all of them and not only
those about the database.

The [custom fields](features.md#custom-fields) are two tables: what each field is, and a row for each value with the
device or rack it is of. A value is kept as it was written, and beside it as what a list is sorted and narrowed by: its
first hundred letters in lower case, and a number for a number, for yes or no, and for the place of a choice among the
others. Both have an index with the field, so that a list by one of twenty fields costs no more than one by the only
field, and a new field changes no table. Which kind of value a field takes is checked where it is written, by a person, a
file, an import or a script alike.

The graphs keep every reading for 7 days and the lowest, average and highest of each hour for 180. One read of a server
has about fifty readings, which are packed into one row; what is counted, as the errors of a memory module, takes room
only where there were some. Changes of facts and the entries of the BMCs' and kernels' logs stay for a year and the
audit log for two. Each of these times is a setting, and [what they come to](running.md#what-the-data-takes) is on the
Settings page. The tables are not split into partitions, nor the data over several databases: a day of 20,000 servers is
deleted in seconds beside the ones who write, and one database has room for them.

The power and the air of racks, rooms and everything are added up from the hours of their devices once each hour is
over, and kept as long. After an update the hours that were there before are added up a day at a time, the newest first,
and until that is done a graph adds up the rest by itself: it is slower then, and never another. What was drawn in a
rack stays in the graph of that rack when a device moves on or is deleted.

## Trust and secrets

- **Passwords and keys of devices** are sealed with AES-256-GCM, each bound to its own row. They go in through the API
  and never come out: not in an answer, an export, the audit log or the server's log. A backup without `secret.key` does
  not open them. They can also stay in a [Vault or an OpenBao](connections.md#secret-stores); what is read from there is
  kept in memory alone.
- **Passwords of people** are hashed with argon2id. Session and token values are stored as hashes, and so
  is the key of a calendar address.
- **Sign-ins with SAML** are taken from what the provider signed and from nothing else, once for each assertion over all
  servers of an installation, and in the browser that asked for them. [What is checked](sign-in.md#what-is-checked).
- **Host keys and BMC certificates** are pinned the first time they are seen.
- **What a device sends** is data from a stranger: it is read with limits, cleaned before it is stored, and shown as
  text.
- **Somebody who sees some places** is held to them in one place, under all the code that asks: each statement that
  reads for them gets a view of every table with the rows that are theirs in front, so that a new list or a new number
  is held to it without knowing of it. A table without such a rule fails a test. Of what they do not see they are told
  neither a name nor an id, and an address of it answers as one that never was. An operation is closed to them until it
  is on the list of those that are for a place, and a change is looked at once more in the transaction that makes it.
- **The secrets of clusters, secret stores, NetBoxes and openDCIMs** are sealed in the same way, and go only to the
  address, certificate authority and check of the certificate they were given for: with another one they have to be
  given again.
- **Addresses people type in** (a webhook, a Jira, an identity provider, a secret store, a cluster, a NetBox, an openDCIM)
  cannot be link-local ones, such as a cloud's metadata service, nor this machine itself unless the server is started
  with `--allow-this-host`.
- **What a Jira, a ServiceNow or a messenger answers** is text from outside. The keys and ids of tickets are taken only in
  the form they have there, the link to a ticket is made from the address that an admin typed, and the name of a state is
  shown as text and nothing else.
- **The first admin** is made with a setup code that only the server's own output and data folder have.

[Security](../.github/SECURITY.md) says what counts as a vulnerability and how to report one.

## Size and load

The figures are from one machine with the numbers of CPUs and memory given, and from a made-up record.

| What | Measured |
|:---|:---|
| 20,000 servers in 800 racks, each with two power cables and a link, 4 CPUs | Front page data 100 ms, a page of 50 devices 7 ms, a search over everything 170 ms, the whole power chain 230 ms; the server takes up to 250 MiB, without collecting |
| The same taken in as one file | 34 s |
| The same with twenty custom fields filled in on each device and rack, 480,080 values | A page of 50 devices 7 ms, sorted by one of the fields 38 ms, narrowed by one 5 to 17 ms; a search over everything 170 ms; all devices as a spreadsheet 1.3 s, 0.8 s without the fields |
| 2,000 servers whose connections are kept | 136 MiB more, and 45 ms of processor time in 20 s while they rest |
| 20,000 reads waiting for their turn, 32 at a time | half a second of processor time for the whole queue |
| A hall with 320 racks and 3,200 devices in 3D, on a discrete GPU | Opens in 0.34 s and turns at 240 frames a second |
| 1,000 open pages while 20,000 changes go out, 2 CPUs and 1 GiB | Every page gets all of them; the server takes 151 MiB |
| 300 sign-ins in the same moment, 2 CPUs and 1 GiB | 68 are checked, 232 are asked to try again; 134 MiB |
| 1,600 writes at once, 2 CPUs and 1 GiB | 2,292 a second |
| The server killed in the middle of writes | Every write it had confirmed is there after the start |
| A full disk | Pages and reads go on, a write says that the disk is full, and it goes on when there is room |

`scripts/scale.sh` repeats the first three of them in a container, and `scripts/load.sh` the last five.

These are with SQLite. A database server answers the pages about as fast and stores more slowly: to store one read of a
device takes some forty trips to it, so the network between the two counts. A record of 20,200 devices with each of
them, on 32 CPUs and with the database servers in containers beside dcimsum, their data in memory:

| What | SQLite | PostgreSQL 18 | MariaDB 11.8 |
|:---|:---|:---|:---|
| Front page data | 64 ms | 91 ms | 65 ms |
| A page of 50 devices | 8 ms | 8 ms | 12 ms |
| A search | 46 ms | 118 ms | 170 ms |
| Reads of a device stored | 470 a second | 76 a second | 108 a second |
| A backup, 180 MiB | 0.6 s | 12 s | 10 s |
| The same put back | 4 s | 83 s | 36 s |

A thousand servers read at the default times, over SSH and through their BMCs, come to about seven reads a second.

## Availability

With SQLite there is one server. It has the data folder to itself, and a second process on the same folder waits half a
minute for it and then ends with a message.

With the data on a database server, [several](running.md#several-servers) work on it at once. Each answers people and
programs from the database and stores what they send. What there may be only one of is done by the one that leads: the
schedule, the alerts, the backups, and what lives in memory, as a console or a job.

- **Who leads** stands in a row of the database, with the time until which it does, by the database's own clock. The
  leader moves that on every two seconds. When it stops, it gives the row up; when it is gone, another takes it after
  nine. It is a row and no lock of the database's, since a lock is forgotten when another server of the database takes
  over.
- **Writes** go one after the other, whichever server they come from. Each begins by changing one row, and so reads what
  the one before it left: two people who put a device into the same unit at two servers are told so as at one. What the
  leader's work stores is refused once another leads.
- **A server that is gone** in the middle of a write would hold up everyone's for as long as the database waits for it.
  The others end its connections as soon as its time is over.
- **What only the leader does** is passed on to it by any server that is asked, with who asks and from where, signed
  with a key made of the installation's secret key. The leader checks the session or the token itself.
- **What changed** is written into the database by each server, some times a second, and read there by the others, for
  the pages that are open on them. A page may be told that everything may have changed, when a server was lost before it
  could say what.

What happens when something fails:

| What fails | What happens |
|:---|:---|
| The process | systemd, Docker or Kubernetes starts it again, in a second or two. Jobs that were cut off are marked as such; collection goes on where it was due. |
| One of several servers | The others go on. When it was the one that led, another leads: at once when it was stopped, and after about 10 seconds when it is gone without a word. Jobs it was at are marked as cut off, and its consoles end. |
| The database server | Pages and the API say that the database does not answer, and go on by themselves when it does. A write under way when its machine or the network goes is given up after half a minute. |
| The one that takes writes, of a database on several machines | dcimsum finds the next one as soon as there is one, and nobody signs in again. |
| The machine, under Kubernetes | The pod starts on another node with the same volume once the lost node is back, drained or deleted. Kubernetes starts no second one while the first may still be running. |
| The machine, elsewhere | The last backup and `secret.key` are [put back](running.md#backup-and-restore) on another one. What changed since the backup is missing. |
| The disk is full | Nothing is lost that was confirmed. The health check fails, so a monitor sees it. |
| A device or a whole network | Its devices are shown as not answering, with their last facts. The rest goes on. |

For how long that takes is measured by `scripts/ha.sh`, which ends servers one after the other while changes are stored
some twenty times a second. This is the longest time in which nothing went through, with three servers of dcimsum on
three of the database, everything on one machine:

| What ends | Storing a change | What only the leader does |
|:---|:---|:---|
| The leader is stopped, as for an update | under 1 second | up to 1 second |
| The leader is killed, stands still or loses the network | about 1 second, or up to 10 when it was in the middle of a write | 7 to 11 seconds |
| Another server is killed | 1 second | under 1 second |
| PostgreSQL's primary is killed, and a standby promoted after 5 seconds | 10 seconds | 10 seconds |
| The primary of a MySQL group is killed or cut off | 22 seconds, in which the group chooses the next | 13 to 22 seconds |
| A node of a Galera cluster, MariaDB's or Percona's, is killed or cut off | 5 to 7 seconds | 4 to 6 seconds |

Of the changes that were confirmed in these runs, ten to twenty thousand in each, none was missing at the end.

The servers in the racks do not depend on dcimsum: while it is down, they lose nothing but its readings.

## The demo

[The demo](https://kanggu12.github.io/dcimsum/) is this server in the visitor's browser: the same Go code compiled to
WebAssembly, in a worker of the page, with SQLite in memory, the example data center in it and the visitor signed in.
The pages are those of the release too. A script in front of them carries what they ask to the worker in place of the
network, so an operation or a page that is new is in the demo with nothing done for it. It is a folder of files on
GitHub Pages, and nothing that a visitor does leaves the browser.

- **The first page does not wait for the server**, which is 9 MB on the line and takes some seconds to start. When the
  site is built, every page is opened once and what the server answers is recorded. Until the visitor's own is up they
  get those answers, with the times in them moved to now. A change waits for it.
- **It begins with a database** that is made with the site, with the example in it as after the first run, and moves its
  times to now as well. The readings of the weeks before are made up in the tab: they would be more than all the rest.
- **Changes are in the memory of the tab**, and gone with a reload. A console in a window of its own has the server of
  the window it came from; any other tab has another.
- **What needs a file or a network says so**: a backup, an alert, a sign-in provider, another cluster, a machine that the
  visitor added. The machines of the example answer out of the program, as they do on any server, with their consoles.

| On one PC, in Chromium | 50 Mbps | 1.6 Mbps and 150 ms | 10 Mbps, one processor for the whole browser |
|:---|:---|:---|:---|
| The first page is whole | 0.6 s, 573 KB | 3.5 s | 1.5 s |
| The server answers, and a change is stored | 8 s | 56 s | 23 s |
| The graphs have their weeks | 15 s | 63 s | 34 s |

Safari's engine is as quick. Firefox runs the server several times slower: it answers there some seconds later, and has the weeks of
the graphs after about a minute.

`scripts/demo.sh` builds the site and `scripts/demotest.sh` opens every page of it, with the server and without. CI does
both for each change, and the [release](../.github/CONTRIBUTING.md#release) publishes it.

## Design decisions

| Decision | Why | What it costs |
|:---|:---|:---|
| One program with everything inside | A server room's record is often kept by one or two people. One file to copy, one folder to back up, and it runs in a network without internet access. | The parts cannot be scaled one by one. |
| SQLite unless told otherwise | No database server to install, secure and back up. The whole state is one file, and a backup is a copy of it. | Several servers need one of the others. |
| All servers answer, one leads | People and programs go on while any server is there. Every schedule, limit and pinned key still has one place, so no device is read or switched twice. | The servers need a way to each other, and a page shows what was changed at another server up to a second later. |
| The servers meet in the database alone | It has to be there anyway, and what is told goes with what is stored. There is no second system, as a message broker or a cluster protocol, that could disagree with it. | Writes are no quicker with more servers. |
| No cache beside the database, such as Redis | A page keeps what it was told until the server says that something changed, and what it asks is read in milliseconds where the data lies. A question that was slow with 20,000 servers got a better query, which is quick for everyone and never out of date. | A slow question has to be found and measured: `scripts/scale.sh` does. |
| No agent on the devices | Nothing to roll out to a thousand servers, nothing that breaks with an update of theirs, and a BMC cannot have one. | An account on each server, and readings every few minutes and not every second. |
| The script only reads | It can run on a production server without a change window. | dcimsum configures nothing on a server. Through the BMC it turns power on and off, sets the next boot device and switches the identify light; over SNMP it switches PDU outlets, with a credential of its own; in a cluster that allows it, it takes nodes out of work before a power order and puts them back after. |
| Seen and recorded kept apart | A record that follows the device silently hides the very mistakes it is there to find. | Someone has to accept a difference, or many at once. |
| Pinning on first use | Most BMCs have certificates they signed themselves, and SSH host keys are rarely in a directory. | The first connection is taken on trust. The fingerprints are on the page to compare. |
| Places are held to in the database's answers, not in the pages | What a person may see is decided once, for the pages, the API, exports, events and agents alike, and nothing that is written later can forget it. Whoever sees everything gets the statement as it was, at no cost. | The questions of people of some places are longer, and the database works a little more on them. |
| The pages use only the public API | What a person can do, a script and an MCP client can do, with the same checks. | Every feature needs its operation described first. |
