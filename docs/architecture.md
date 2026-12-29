# Architecture

How dcimsum is built and why: for whoever decides whether it fits their network, runs it, or changes it. How to use
it is in [What dcimsum does](features.md), and the folders of the code are in
[Contributing](../.github/CONTRIBUTING.md#how-the-pieces-fit).

- What it is made of: [The parts](#the-parts), [The two ways through it](#the-two-ways-through-it), [What the data is
  made of](#what-the-data-is-made-of)
- What happens in it: [One read of a device](#one-read-of-a-device), [What the record is and what was
  seen](#what-the-record-is-and-what-was-seen), [From an issue to a ticket](#from-an-issue-to-a-ticket)
- Who gets at it: [The ways in](#the-ways-in), [Another network](#another-network), [Consoles](#consoles), [Who sees
  what](#who-sees-what), [Trust and secrets](#trust-and-secrets)
- What it keeps, and what it withstands: [What is kept, and where](#what-is-kept-and-where), [Size and
  load](#size-and-load), [Availability](#availability)
- And besides: [The demo](#the-demo), [Design decisions](#design-decisions)

## The parts

<p>
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="assets/how-it-works-dark.png">
    <source media="(prefers-color-scheme: light)" srcset="assets/how-it-works-light.png">
    <img alt="Browsers, the command line and scripts, agents and editors over MCP, Prometheus and calendars all reach dcimsum on its one port, 8740. In the program are the pages and the API, sign-in with own accounts, OpenID Connect, SAML and LDAP, who sees what by roles, sites, rooms and teams, a scheduler that reads 32 devices at once by each way, consoles, and the database. Over SSH it reads the servers of a rack, over Redfish and IPMI their BMCs, and over SNMP switches, PDUs, room sensors and UPSes, all of them through a gateway or jump hosts where they are in another network; over HTTPS or SSH Kubernetes, Slurm and Prometheus every minute, and a NetBox or an openDCIM. It tells of issues in Slack, Teams, Discord, PagerDuty, Telegram, ntfy, mail and webhooks, and opens tickets in Jira and ServiceNow." src="assets/how-it-works-dark.png" width="100%">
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
| Gateways | The same program in other networks, each with one connection to the server that leads. Connections to devices begin there, and SNMP and IPMI are read there. |
| Clusters, NetBoxes and openDCIMs | Ask each Kubernetes, Slurm and Prometheus every minute how its nodes are, take in what is new in a NetBox on its schedule, and read an openDCIM when asked. |
| Consoles | Hold the connections to shells and serial ports, with the last of what each printed, for whoever looks at them, and pass the screen of a BMC on to the browser. |
| Health and alerts | Turn what was read into issues, tell the channels that want to know, and read back the states of the tickets that were opened, in one request for all of a channel each five minutes at most. |
| Jobs | Long work that outlives the request that asked for it: collecting from many devices, a scan, power orders through BMCs or PDU outlets with the drains of their nodes. |
| Events | Tell open pages what changed, over one stream per page, so that they fetch that and nothing else. |
| Store | The database, with one writer and many readers: an SQLite file, or one on a PostgreSQL, MySQL or MariaDB server. |
| Models | The heights, weights, inlets and ports of 5,796 device models, a list of 115 KiB in the program that is unpacked when it is first asked for. What is entered of a model is in the database and wins over it. |
| Vault | Seals passwords and keys with a key that is not in the database. |

## The two ways through it

<p>
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="assets/inside-dark.webp">
    <source media="(prefers-color-scheme: light)" srcset="assets/inside-light.webp">
    <img alt="Two ways that meet at the store. Down the left, a request: a page, the command line or an MCP tool sends it, and it passes the sign-in or gets 401, the role or 403, the sites, rooms and teams or 404, and the operation, which refuses a change of an old version with 412. Down the right, a read: the schedule, a line of 32 at once for each way, the read itself, the facts and what changed since, and the drift and issues worked out in the same write. Between them one database, with many readers at the same time and one writer, in which changes with their audit entries and reads of devices go one after the other. From the store go events, by which open pages fetch what changed, and the alerts and tickets, which look at the issues every 10 seconds." src="assets/inside-dark.webp" width="100%">
  </picture>
</p>

**A request** is the same whoever sends it. A click on a page, a line of the command line and a tool that an agent calls
all come to an operation of the API, and pass the same things on the way: who it is, whether the role is enough, and
whether the thing is in a place that they are given. An operation that does not say which role it needs is refused, so
that a forgotten rule closes the door.

**A read** begins with the clock. Once a minute the scheduler looks at which devices are due and puts them in a line,
and what comes of each read is stored with what follows from it: which facts changed, where the record differs, and what
is wrong now.

**The store** is where the two meet. Writes go one after the other, so that a check and what is written on the strength
of it always see the same data: two people who put a server into the same unit get one server and one refusal. Reads go
on beside them, on as many connections as the machine has processors, four at least and with a database server 16 at
most. Every change through the API is written together with its entry in the audit log. On an SQLite file such a change
is on the disk before the answer goes out. What was read of devices does not wait for the disk, as it is read again in
minutes, and a power cut can take back the last half a minute of it.

**Events** go out once a write is done. An event names the thing that changed and has nothing of its contents, and each
open page fetches again what it shows of it, with its own rights. When more than fifty things of a kind change at once,
as with an import, one event stands for all. A page that cannot keep up has its line of events emptied and is told to
fetch everything once, so a slow network holds up nobody else.

## What the data is made of

<p>
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="assets/data-shape-dark.webp">
    <source media="(prefers-color-scheme: light)" srcset="assets/data-shape-light.webp">
    <img alt="From the outside in: a site and its rooms, drawn as a plan with hatched walls, its length, two rows of racks and a power panel at the wall; one rack of it with a leaf switch, three GPU servers and a PDU along its side; one server of that from behind, with its ports; and a cable from its first port to the leaf switch, which has a kind, a length, a label and a color. Below, the way of the power, from a source over a panel, a circuit and the outlet of a PDU to a supply of the device. A rack or a device also has a team, fields of your own, photos, tags and a description." src="assets/data-shape-dark.webp" width="100%">
  </picture>
</p>

The API, the command line and the files that go in and out all have these things under the same names:

| Thing | What it hangs on |
|:---|:---|
| Site, room | A room is of a site. It has its size, a plan with walls and zones, and what stands on the floor. |
| Rack | In a room, at a place of the plan. It has its units, what it may draw and what it may carry. |
| Device | In units of a rack, in front or behind, or in a bay beside others; or beside the units, on the floor of a room, or in no place yet. Servers, switches, storage, PDUs, UPSes, cooling units, sensors and patch panels are all devices, told apart by their kind. |
| Port, cable | A cable has two ends, each at a port of a device; the far one can be left open until somebody has followed it. Through a patch panel it is followed to the device at the far end. |
| Source, panel, circuit | A source of power feeds panels, a panel has circuits, and a circuit feeds a PDU. From there on a power cable goes from an outlet to a supply. |
| Team | Owns racks and devices. A device is of the team of its rack unless it has one of its own. |
| Custom field | What you keep of a rack or a device that has no field here. |
| Facts, readings, issues | What was seen of a device: as it is now, over time, and what is wrong with it. |

The [custom fields](features.md#custom-fields) are two tables: what each field is, and a row for each value with the
device or rack it is of. A value is kept as it was written, and beside it as what a list is sorted and narrowed by: its
first hundred letters in lower case, and a number for a number, for yes or no, and for the place of a choice among the
others. Both have an index with the field, so that a list by one of twenty fields costs no more than one by the only
field, and a new field changes no table. Which kind of value a field takes is checked where it is written, by a person,
a file, an import or a script alike.

## One read of a device

<p>
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="assets/one-read-dark.webp">
    <source media="(prefers-color-scheme: light)" srcset="assets/one-read-light.webp">
    <img alt="Five steps. Due: load and health every 5 minutes, the rest every 6 hours or once a day, or at once when its BMC tells of a fault or its system stops answering. Credential: the device's own, or that of the first rule that fits; refused three times, it is not tried again until someone asks, so that no account is locked. Identity: the same host key or certificate as the first time; with another one no password is sent until an admin has compared the two. Read: one script over SSH, or Redfish, IPMI and SNMP, with limits of time and size; with no answer the last facts stay, with the time they were seen. Store: facts, what changed and the readings in one write, with the drift, issues and graphs that come of them." src="assets/one-read-dark.webp" width="100%">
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

### An hour of one server

<p>
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="assets/one-hour-dark.webp">
    <source media="(prefers-color-scheme: light)" srcset="assets/one-hour-light.webp">
    <img alt="Sixty minutes of one server. Over SSH there is one sign-in and a connection that stays, with a read every 5 minutes, one of them the full read that is due every 6 hours. Its BMC is asked every 5 minutes over Redfish. In minute 38 the BMC has a fault in its log, and the system is read in full at once. The graphs have a point of processor and power for each read. Below, the processor time of a short read, measured in virtual machines: on Ubuntu 24.04 101 ms over the connection that is there and 684 ms with a sign-in of its own, on Rocky Linux 9 174 ms and 435 ms." src="assets/one-hour-dark.webp" width="100%">
  </picture>
</p>

Most of what a short read costs a machine is the sign-in, for which systemd starts a session and takes it down again. So
the connection is kept for an hour and used for all the reads in it. [What a read
costs](collection.md#what-a-read-costs) has the processes and the lines in the journal too, and what is left out of a
read when something on the machine hangs.

## What the record is and what was seen

<p>
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="assets/record-and-seen-dark.webp">
    <source media="(prefers-color-scheme: light)" srcset="assets/record-and-seen-light.webp">
    <img alt="The server cn042 twice, side by side. On the left the record, what people say: rack B07, unit 12, its hostname, serial number, address and the switch port its cable goes to. On the right the facts, what the device said two minutes ago. Between them the drift: hostname and address are the same, the serial number and the switch port differ. A person decides. Where the machine is right, the value seen goes into the record; where the record is right, somebody goes to the rack." src="assets/record-and-seen-dark.webp" width="100%">
  </picture>
</p>

Two things are kept apart that other tools mix:

- **The record** is what people say: this server is `cn042`, stands in rack B07 at U12, has this serial. Only a person,
  an import or an API call changes it.
- **The facts** are what the device said: its serial, its disks, its addresses, each with the time it was seen and
  which way. Only a collection changes them.

Drift is where the two disagree. Collection never overwrites the record, so a wrong cable, a swapped node or a typing
mistake shows up, and a person decides which of the two is right.

A device that stops answering keeps its last facts, with their time. "Not seen since Tuesday" is a fact too, and
different from "has no disks".

## From an issue to a ticket

<p>
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="assets/issue-to-ticket-dark.webp">
    <source media="(prefers-color-scheme: light)" srcset="assets/issue-to-ticket-light.webp">
    <img alt="Three machines of a rack stop answering, and an issue opens for each. What belongs together is gathered, for 30 seconds or for up to three minutes while more come. Each channel has its own rules: which issues, where, when and once they last. It then sends one message, which goes again for a day when it is not taken, or opens one ticket for all three in a Jira or a ServiceNow. After that the state of the ticket is read back every 5 minutes. It gets a comment when an issue gets worse or is acknowledged, and when all have been over for 10 minutes it is moved to the state that was picked. An issue that is back within a day goes on in the same ticket. One that somebody closed or deleted is not opened again." src="assets/issue-to-ticket-dark.webp" width="100%">
  </picture>
</p>

An issue of a device opens in the write that stored the read it was found in, and closes in the same way. It has a kind,
a level and the thing it is of, and stays in the history of the device when it is over. An issue of a
reading closes once the reading is some way back under its limit, so that one that hovers there stays one issue.

- **What to tell** is worked out every ten seconds, for each channel by its own conditions. A new issue waits thirty
  seconds for what belongs with it. When three devices or more have something new, the message waits on until 70 seconds
  have passed without another, and for three minutes at most: a rack that lost its power is found over several rounds of
  collection.
- **A message** stands in the database before it is sent, and goes out again with the same key after a restart. One that
  is not taken is tried again after 30 seconds, a minute, two and so on up to every two hours, for a day. What gathers
  meanwhile is told in one message, about how things are then.
- **A ticket** is opened in place of a message, by the same conditions. Three devices or more of a rack that fail within
  minutes of each other share one, and so do three such racks of a room. The states are read back, up to a hundred
  tickets in a request, since a Jira and a ServiceNow tell nobody outside by themselves.

What a channel can be set to, and what every service gets, is in [Alerts](connections.md#alerts) and
[Tickets](connections.md#tickets).

## The ways in

| Way | For | How it is let in |
|:---|:---|:---|
| `/` | People, in a browser | A session cookie, after a password or [an identity provider](sign-in.md) |
| `/api/v1/` | Scripts, the command line, the pages | The session, or an API token with a role |
| `/mcp` | Agents and editors, over [MCP](mcp.md) | An API token |
| `/metrics` | [Prometheus](running.md#prometheus) | An API token |
| `/api/v1/calendar/` | Calendar programs, which read the [maintenance windows](connections.md#alerts) and work orders | The key in a user's calendar address |
| `/api/v1/health` | Monitors and load balancers | Open; it says only whether the server works |

The API has a few rules that hold everywhere, and [api/openapi.json](../api/openapi.json) has each operation:

- **A change names the version it is made from.** What is read comes with an `ETag`, and a change or a deletion of it
  sends that back in `If-Match`. Without one the answer is 428. With an old one it is 412 and has the thing as it is
  now, so that of two people who save the same form the second one is told what the first one did.
- **An error has a code.** Every one is a problem of RFC 9457 with a `code` from a fixed list and, where fields are
  wrong, which and how. The words are for people, and may change.
- **A list comes in pages.** It has `items` and the `total`, and takes `limit` and `offset`. A page of devices has 500
  of them unless told otherwise, and 5,000 at most.
- **A write from a page** also carries a value of the session in a header, which another website cannot read.
- **A server that is busy** answers 429 or 503, with the seconds to wait in `Retry-After` where they are known.

## Another network

<p>
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="assets/gateway-dark.webp">
    <img alt="On the left the dcimsum server, which decides what is read and when, keeps the credentials, has the consoles and stores what comes back. A firewall stands between it and another site, and nothing comes in through it. On the right a gateway in that site, which connects out over HTTPS. It carries SSH, Redfish, consoles and BMC screens, reads SNMP and IPMI itself and sends what they said, and goes only to the networks it was given. Below, an hour of a PDU's power: the line is cut for 18 minutes, and the bars of that time are those that the gateway read meanwhile." src="assets/gateway-light.webp" width="100%">
  </picture>
</p>

A [gateway](gateways.md) is the program `dcimsum gateway` in a network that the server does not reach. It opens one
WebSocket to the server, and on that runs one connection of SSH's own protocol, in which each connection to a device is
a stream with a window of its own: a console that prints much does not hold up a reading. A packet of UDP is sent with
its length in a stream for each port.

The server decides all there is to decide. An access path can begin at a gateway, and then the first connection of a
reading, a console, a power order or a scan is made there, by the same code that makes it at the server. The keys of
devices are kept by gateway, since one private address behind two of them is two machines. SSH and TLS end at the server
and at the device, so of a device whose key is known a gateway sees neither the password nor what is said. Where it is
to go on with SSH and Redfish while it is cut off, it is given their passwords and signs in itself then.

SNMP and IPMI are the exception, as they wait for an answer to each of some hundred questions. The gateway is sent what
to read with the secret for it, reads by the server's own code and answers with the result. That takes the same version
at both ends; with two the server asks through the gateway, which is slower and not wrong.

The connection ends at the server that leads, as that one collects and has the consoles; another one passes it on. When
the leader is gone, the gateway comes to the next one by itself. What a gateway read while it was cut off it numbers and
keeps until the server says that it is stored. The server stores each number once, at the time of the reading, and works
out the issues from the last one, so that nobody is told of a fault that was over by then.

## Consoles

<p>
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="assets/console-dark.webp">
    <source media="(prefers-color-scheme: light)" srcset="assets/console-light.webp">
    <img alt="A page with a shell on gpu01, a colleague who sees the same and may take over, and a page that comes back and has what was printed meanwhile, all on a WebSocket to the server. The server holds the connection and the last 512 KiB of what was printed, lets one at a time type, and says every 5 seconds that it is there. From it goes one connection to the device: a shell over SSH, the serial port over IPMI or SSH to the BMC, or the BMC's screen, which is for one page alone. A strip of time below shows pages that come and go while the connection stays; 10 minutes after the last one it ends." src="assets/console-dark.webp" width="100%">
  </picture>
</p>

A text console is a WebSocket on the same address. The server holds the connection to the device and the last of what it
printed, so a page that comes back, a second window and a colleague see the same console, and one of them at a time has
the keyboard. It ends when nobody has looked at it for 10 minutes, when nothing was typed or printed for an hour, when
consoles are turned off in the settings, and when the server stops. Who signs out or loses the role sees nothing more of
it from then on. The server says on the line every five seconds that it is there and how much of what was typed it has,
so that a page notices a line that broke without a word, and says which keys were not sent. What was typed into such a
line is not carried out later.

A serial port is asked every ten seconds whose it is (IPMI's Get Payload Instance Info): one that somebody else took is
left to them, and one whose BMC was away is opened again. Where a device is set to it, what its port prints is
[kept](features.md#consoles) while nobody looks. A BMC gives its port to one program, so the recorder has no line of its
own: it listens to the same console that people open, holds it open, and never has the keyboard.

A graphical console is a WebSocket too, and is its opener's alone, on one page: it ends when that page closes.

## Who sees what

<p>
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="assets/who-sees-what-dark.webp">
    <source media="(prefers-color-scheme: light)" srcset="assets/who-sees-what-light.webp">
    <img alt="Three people ask for the names of all devices. For a viewer of everything the statement goes to the database as it is, and 18 devices in four racks of two rooms come back. For an operator of Hall A a view with the devices of that room is put in front of the same statement: 11 devices in two racks come back, and Hall B is not there. For somebody of the team AI research the view has what is of the team: 5 devices, four in the team's own rack and one in a rack of others, where the rest of the units are taken and have no name." src="assets/who-sees-what-dark.webp" width="100%">
  </picture>
</p>

There are three roles. A viewer reads, an operator also changes the record and collects, and an admin also manages
users, credentials, connections and settings. Power control and consoles are for admins, or for operators too when a
setting says so. A token has its own role, never above the one of its user.

A role holds everywhere, or for [some places](features.md#teams-and-places): sites, rooms, and what is of the person's
teams. Then the same question has another answer for each of them, and what decides it is in the store, under all the
code that asks:

- **Reading.** Each statement that reads for such a person gets a view in front of every table that it names, under the
  table's own name, with the rows that are theirs. So a new list or a new number is held to it without knowing of it. A
  table without such a rule is refused to them, and fails a test. For whoever sees everything the statement stays as it
  was.
- **Changing.** A change is looked at once more in the transaction that makes it, before it and after it, as a move can
  take a thing out of a place. What they do not see answers 404, and what they see and may not change 403.
- **Asking at all.** An operation is closed to them until it is on the list of those that are for a place. That leaves
  out what is of no single place, as credentials, scans of a network and alert channels.
- **What is no row.** Events have the ids of what they see and of nothing else, a console asks again whether the device
  is still theirs, and an answer that is kept for a moment is kept for each set of places apart.

A device of a team that stands in the rack of another shows them that rack by its name and size, and its other units as
taken. What is worked out for everybody, as whether a unit is free or a name is in use, is worked out from everything,
and what stands in the way is named only to those who see it.

## Trust and secrets

<p>
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="assets/secrets-dark.webp">
    <source media="(prefers-color-scheme: light)" srcset="assets/secrets-light.webp">
    <img alt="A password is typed once and never comes out again. It is sealed in its row of the database with AES-256-GCM, by a key that is in a file beside the database or given at the start, and that is in no backup. On its way to a device it has to pass four steps. The address was set or confirmed by an admin; one that an operator changed waits for that. It is opened in memory for this read alone, or read from a Vault or an OpenBao. The sign-in was not refused three times in a row, or it rests until someone collects by hand. The device shows the host key or certificate that was seen first; with another one it is not sent until an admin has compared them." src="assets/secrets-dark.webp" width="100%">
  </picture>
</p>

- **Passwords and keys of devices** are sealed with AES-256-GCM, each bound to its own row. They go in through the API
  and never come out: not in an answer, an export, the audit log or the server's log. A backup without `secret.key` does
  not open them. They can also stay in a [Vault or an OpenBao](connections.md#secret-stores); what is read from there is
  kept in memory alone.
- **Passwords of people** are hashed with argon2id. Session and token values are stored as hashes, and so
  is the key of a calendar address.
- **Sign-ins with SAML** are taken from what the provider signed and from nothing else, once for each assertion over all
  servers of an installation, and in the browser that asked for them. [What is checked](sign-in.md#what-is-checked).
- **Host keys and BMC certificates** are pinned the first time they are seen. A device that is given another way,
  through a jump host or a gateway, is held against those that it had.
- **What a device sends** is data from a stranger: it is read with limits, cleaned before it is stored, and shown as
  text.
- **Somebody who sees some places** is held to them [in the store](#who-sees-what). Of what they do not see they are
  told neither a name nor an id, and an address of it answers as one that never was.
- **The secrets of clusters, secret stores, NetBoxes and openDCIMs** are sealed in the same way, and go only to the
  address, certificate authority and check of the certificate they were given for: with another one they have to be
  given again.
- **Addresses people type in** (a webhook, a Jira, an identity provider, a secret store, a cluster, a NetBox, an
  openDCIM) cannot be link-local ones, such as a cloud's metadata service, nor this machine itself unless the server is
  started with `--allow-this-host`.
- **What a Jira, a ServiceNow or a messenger answers** is text from outside. The keys and ids of tickets are taken only
  in the form they have there, the link to a ticket is made from the address that an admin typed, and the name of a
  state is shown as text and nothing else.
- **The first admin** is made with a setup code that only the server's own output and data folder have.

[Security](../.github/SECURITY.md) says what counts as a vulnerability and how to report one.

## What is kept, and where

Everything is in the data folder:

| File | What it is |
|:---|:---|
| `dcimsum.db` | The database: the record, facts, readings, history, users, sealed credentials, pictures of the floor, photos. Not there when the data is on a [database server](running.md#the-database). |
| `secret.key` | The key the credentials are sealed with. It can come from another file or from `DCIMSUM_SECRET_KEY` instead. |
| `backups/` | A whole copy of the database every day, 7 of them by default. |

A backup is an SQLite file whichever database it is a copy of, and can be put into any other. That is how an
installation moves from one to another. It is made while the server goes on working.

The store's SQL is written once, as SQLite reads it. For the servers a thin layer under it puts the few things they say
in another way into their words: the marks of parameters, the functions on JSON, what to do with a row that is there
already. The tests run on the oldest and the newest release of each that dcimsum supports, all of them and not only
those about the database.

A new version brings the tables up to date when it starts. Each step is a numbered file, run once and in a transaction
of its own, and the database keeps the number of the last one. A version that finds a higher number than it knows does
not open the database, and among several servers those of the older version store nothing more from then on.

### How long

<p>
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="assets/kept-dark.webp">
    <source media="(prefers-color-scheme: light)" srcset="assets/kept-light.webp">
    <img alt="One axis of time from now back to two years. Every reading is kept for 7 days, 0.4 MiB of one server; the lowest, average and highest of each hour for 180 days, 2.5 MiB; short runs of the collection for a day and the others for 90 days, 0.1 MiB each; the output of serial ports for 30 days where a device is set to it, 16 MiB at most; facts that changed and the logs of BMC and kernel for a year, the logs 0.6 MiB at most; alerts that were sent for 90 days; the audit log for two years; and the last 7 daily backups. Each time is a setting." src="assets/kept-dark.webp" width="100%">
  </picture>
</p>

The graphs keep every reading for 7 days and the lowest, average and highest of each hour for 180. One read of a server
has about fifty readings, which are packed into one row; what is counted, as the errors of a memory module, takes room
only where there were some. Changes of facts and the entries of the BMCs' and kernels' logs stay for a year and the
audit log for two. Each of these times is a setting, and [what they come to](running.md#what-the-data-takes) is on the
Settings page. The tables are not split into partitions, nor the data over several databases: a day of 20,000 servers is
deleted in seconds beside the ones who write, and one database has room for them.

The power and the air of racks, rooms and everything are added up from the hours of their devices once each hour is
over, and kept as long. After an update the hours that were there before are added up a day at a time, the newest first,
and until that is done a graph adds up the rest by itself: it is slower then, and the same. What was drawn in a
rack stays in the graph of that rack when a device moves on or is deleted.

## Size and load

The figures are from one machine with the numbers of CPUs and memory given, and from a made-up record.

| What | Measured |
|:---|:---|
| 20,000 servers in 800 racks, each with two power cables and a link, 4 CPUs | Front page data 100 ms, a page of 50 devices 7 ms, a search over everything 170 ms, the whole power chain 230 ms; the server takes up to 250 MiB, without collecting |
| The same taken in as one file | 34 s |
| The same with twenty custom fields filled in on each device and rack, 480,080 values | A page of 50 devices 7 ms, sorted by one of the fields 38 ms, narrowed by one 5 to 17 ms; a search over everything 170 ms; all devices as a spreadsheet 1.3 s, 0.8 s without the fields |
| 2,000 servers whose connections are kept | 136 MiB more, and 45 ms of processor time in 20 s while they rest |
| 20,000 reads waiting for their turn, 32 at a time | Half a second of processor time for the whole queue |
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

<p>
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="assets/failover-dark.webp">
    <source media="(prefers-color-scheme: light)" srcset="assets/failover-light.webp">
    <img alt="Three servers over fourteen seconds, each saying every 2 seconds that it is there. The first one leads and is gone without a word at second 0. The row in the database that says who leads is still its own until 9 seconds after it last said so; then it is free, and the second server takes it and leads. As measured, storing a change goes on after about 1 second, or after 10 when the server was in a write, and what only the leader does goes on after 7 to 11 seconds." src="assets/failover-dark.webp" width="100%">
  </picture>
</p>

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
- **What changed** is written into the database by each server, a few times a second, and read there by the others, for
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

How long that takes is measured with `scripts/ha.sh`, which ends servers one after the other while changes are stored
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
- **What needs a file or a network says so**: a backup, an alert, a sign-in provider, another cluster, a machine that
  the visitor added. The machines of the example answer out of the program, as they do on any server, with their
  consoles.

| On one PC, in Chromium | 50 Mbps | 1.6 Mbps and 150 ms | 10 Mbps, one processor for the whole browser |
|:---|:---|:---|:---|
| The first page is whole | 0.6 s, 573 KB | 3.5 s | 1.5 s |
| The server answers, and a change is stored | 8 s | 56 s | 23 s |
| The graphs have their weeks | 15 s | 63 s | 34 s |

Safari's engine is as quick. Firefox runs the server several times slower: it answers there some seconds later, and has
the weeks of the graphs after about a minute.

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
| What a page begins with is asked for while the pointer rests on its word in the menu, and is kept for half an hour | A page is whole as it comes, and one that was open before is there at once. The server's events say what changed, and only that is read again. | A pointer that rests on every word of the menu asks 26 questions. With 20,000 devices that is 1.9 MB and 2.3 seconds of a processor. |
| The pages use only the public API | What a person can do, a script and an MCP client can do, with the same checks. | Every feature needs its operation described first. |
