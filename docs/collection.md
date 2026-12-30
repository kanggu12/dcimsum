# Reading your machines

How to prepare servers, BMCs, switches and PDUs so that dcimsum can read them, and what to do when a collection does not
work. Nothing is installed on any of them: each needs an account and a way through the network.

- [What dcimsum connects to](#what-dcimsum-connects-to)
- [Linux servers](#linux-servers)
- [BMCs](#bmcs)
- [Switches, PDUs, UPSes, cooling units and room sensors](#switches-pdus-upses-cooling-units-and-room-sensors)
  - [What is read from which maker](#what-is-read-from-which-maker)
  - [How little a device is asked](#how-little-a-device-is-asked)
  - [A device of another maker](#a-device-of-another-maker)
- [Behind a jump host](#behind-a-jump-host)
- [Behind a gateway](#behind-a-gateway)
- [Giving dcimsum the accounts](#giving-dcimsum-the-accounts)
- [What a read costs](#what-a-read-costs)
- [When a collection does not work](#when-a-collection-does-not-work)
- [When values are missing](#when-values-are-missing)
- [When a device is read wrong](#when-a-device-is-read-wrong)

## What dcimsum connects to

Every connection goes out from the dcimsum server. Nothing connects back to it.

| To | Port | For |
|:---|:---|:---|
| Linux servers, switches with a Linux shell | 22/tcp | everything about the system, and a shell in the browser |
| BMCs with Redfish | 443/tcp | power, health, parts, firmware, event log, power orders |
| BMCs with IPMI | 623/udp | the same where there is no Redfish, and the serial console of every BMC |
| BMCs | 22/tcp, 2200/tcp for OpenBMC, or the device's own | their command line, and the serial console of one behind a jump host |
| BMCs with a VNC server | 5900/tcp, 5901/tcp for iDRAC | the screen in the browser |
| Switches, PDUs, UPSes, cooling units, room sensors | 161/udp | ports, neighbors and MAC tables, power, breakers, battery, air, temperature, humidity, water, smoke, doors |

A port other than these is set on the device.

## Linux servers

Make an account for dcimsum on each server and let it in with a key. On the machine you work from:

```sh
ssh-keygen -t ed25519 -N '' -C dcimsum -f dcimsum_key
```

On each server, as root, with the line of `dcimsum_key.pub` in place of the one here:

```sh
useradd --system --create-home --home-dir /var/lib/dcimsum --shell /bin/sh dcimsum
install -d -o dcimsum -m 0700 /var/lib/dcimsum/.ssh
echo 'ssh-ed25519 AAAA... dcimsum' >/var/lib/dcimsum/.ssh/authorized_keys
chown dcimsum /var/lib/dcimsum/.ssh/authorized_keys
```

That account can already read most of it: processors, memory, file systems, GPUs, network ports and addresses, load and
temperatures. Root adds the memory modules by slot, serial numbers, the health of the disks (SMART), RAID controllers,
LLDP neighbors, the processes behind listening ports and the kernel's errors. For those, allow it these two commands
with sudo:

```sh
echo 'dcimsum ALL=(root) NOPASSWD: /usr/bin/true, /bin/true, /usr/bin/sh -s, /bin/sh -s' >/etc/sudoers.d/dcimsum
chmod 0440 /etc/sudoers.d/dcimsum
visudo -cf /etc/sudoers.d/dcimsum
```

dcimsum sends one script to `sh -s`, so with that line the account can do whatever root can. What the script runs is in
[root.sh](../internal/collect/probe/root.sh) and [probe.sh](../internal/collect/probe/probe.sh): it only reads and
writes no file. Root is used by the full read every 6 hours alone, with two lines in the server's log each time.

Some of it comes from tools that a small installation may lack. Without them those values stay empty and everything
else is read:

| Tool | Package | For |
|:---|:---|:---|
| `dmidecode` | dmidecode | memory modules, slots, the board |
| `smartctl` | smartmontools | the health and the wear of disks |
| `lldpcli` | lldpd, with its service running | the switch port at the other end of each cable |
| `ss`, `lsblk` | iproute2, util-linux | listening ports, disks |
| `nvidia-smi` | the NVIDIA driver | GPUs |
| `storcli`, `perccli` or `ssacli` | the maker's | RAID arrays behind a controller |

## BMCs

| | Redfish | IPMI |
|:---|:---|:---|
| To read | an account with the role `ReadOnly` | the privilege `User`; `Operator` also reads the network settings |
| To turn machines on and off | `Operator` | `Operator` |
| The serial console | over IPMI | `Operator`, and Serial over LAN allowed for the account |
| To restart the BMC | `Administrator` | `Administrator` |

dcimsum tries Redfish first and falls back to IPMI, unless the device says which of the two it has. A BMC's certificate
is rarely signed by anyone, so the one seen the first time is kept, and with another one no password is sent.

## Switches, PDUs, UPSes, cooling units and room sensors

They are read over SNMP, version 2c or 3. Turn SNMP on in the device, limit it to the address of the dcimsum server, and
give it a community of its own or, better, a version 3 user with authentication and privacy. Read access is enough. Then
turn SNMP on for the device in dcimsum, on its form or with `dcimsum set NAME --snmp on`: it is not guessed, so that no
community goes to a device that has nothing to do with it.

With SNMP on they are read over SSH as well only when they answered over SSH before, or have an SSH credential that is
meant for them: one of their own, or that of a rule with their name. A rule for all devices, a network or a role is not.

To switch the outlets of a PDU, dcimsum uses a second credential that may write ([Switching PDU
outlets](connections.md#switching-pdu-outlets)).

The kind a device is recorded with (PDU, UPS, cooling unit, room sensor) decides which lists it is asked for. A room
sensor is a unit that has sensors of its own or takes probes. Sensors that are plugged into a PDU, a UPS or a cooling
unit are read with it.

### What is read from which maker

Each maker has a list of its own for what its devices say, a MIB. dcimsum knows the list by the device's sysObjectID,
and where that is somebody else's, as with a PDU sold under another name, it tries the lists it has. "Recorded answers"
are what a real device of that model once answered, published by others: the reader was run against them and its values
were held against theirs. "Document" means that only the MIB was read. Neither is the device itself, so [open an
issue](https://github.com/kanggu12/dcimsum/issues/new/choose) when yours shows something else. "Full read" and "Short
read" are how many questions the device is asked, every 6 hours and every 5 minutes.

A PDU gives the watts and amps of the whole, and each of its phases and breakers with its load against its rating where
the list has one. What it gives of each outlet, and whether it can switch them, is in the table.

| PDUs | Each outlet | Switches | Read from | Full read | Short read |
|:---|:---|:---|:---|---:|---:|
| APC (rPDU2, and the older rPDU) | name, state, and amps and watts where it measures them | yes | recorded answers of AP8853, AP8959EU3, AP7900B | 23 to 37 | 2 |
| Raritan PX | name, state, amps, watts | yes | recorded answers of PX2, PX3, PX4 | 21 to 56 | 3 to 9 |
| Vertiv Geist | name, state, amps, watts | yes | recorded answers of MN03EDR1, MG02E4W1, GTHD; the outlets from the document | 20 to 36 | 2 |
| Vertiv Liebert MPH, MPX | name, state, amps, watts | yes | recorded answers of MPH2 | 46 | 4 |
| Eaton ePDU G2, G3, several in a chain | name, state, amps, watts | yes | recorded answers of two models | 46; 61 for three in a chain, 72 outlets | 5; 15 |
| Server Technology Sentry3 | name, state, amps, watts | yes | recorded answers of three models | 28 to 47 | 3 or 4 |
| Server Technology Sentry4, PRO2 | name, state, amps, watts | yes | recorded answers of two models | 47 | 3 or 4 |
| CyberPower | name, state, amps, watts | yes | recorded answers of PDU81005 | 27 | 3 |
| Panduit G5 | name, state, amps, watts | yes | recorded answers of two models; the outlets from the document | 18 to 32 | 4 |
| Enlogic | name, state, amps, watts | yes | recorded answers of one model; the outlets from the document | 18 | 3 |
| Tripp Lite | name, state, amps, watts | yes | recorded answers of PDUMV30HVNETLX | 38 | 3 |
| Rittal PDU, at a CMC III | name, state, amps, watts | no | recorded answers of a PDU controller | 62 | 7 |

Outlet orders were tried on pretend devices alone, which follow the makers' documents.

| UPSes | Beside what UPS-MIB has | Read from | Full read | Short read |
|:---|:---|:---|---:|---:|
| any that speaks UPS-MIB (RFC 1628) | battery, charge, minutes left, input, output, load, alarms, temperature |  | as below | as below |
| APC (PowerNet) | battery to be replaced, temperature, last self-test and its day; all of it where the UPS lacks UPS-MIB | recorded answers of SMT750X, Smart-UPS 1500, Symmetra LX | 18 to 32 | 2 |
| Eaton, Powerware (XUPS), MGE | battery to be replaced, temperature, last self-test, sensors at the card | recorded answers of 9PX, 93PS and two older ones | 31 to 37 | 3 to 7 |
| Vertiv Liebert | battery to be replaced, temperature, last self-test | recorded answers of GXT5, APM | 14 to 28 | 2 or 3 |
| CyberPower | battery to be replaced, temperature, last self-test, sensors at the card | recorded answers of two models | 13 to 34 | 2 or 3 |

| Cooling units | What they give | Read from | Full read | Short read |
|:---|:---|:---|---:|---:|
| APC InRow RC, RD, DX, and Uniflair | mode, supply, return and rack air, humidity, fans, heat removed, leak, alarms | recorded answers of ACRC103, RC, DX, Uniflair SP | 9 to 50 | 3 or 4 |
| Vertiv Liebert | mode, supply and return air, humidity, fans, leak, alarms | recorded answers of one unit behind a web card | 15 | 3 |
| Stulz WIB 8000, several units behind one card | mode, supply and return air, humidity, fans, alarms of each unit | recorded answers | 30 | 4 |
| Rittal LCP | supply and return air, fans, heat removed, leak | recorded answers of an LCP at a CMC III | 55 | 5 |

| Room sensors | What they give | Read from | Full read | Short read |
|:---|:---|:---|---:|---:|
| APC NetBotz, Environmental Manager, and the probes of APC's cards | temperature, humidity, dew point, airflow, water, smoke, door, motion, contacts | recorded answers of NetBotz 750 and 250, an Environmental Manager and a UPS card with a probe | 29 to 36 | 2 to 5 |
| AKCP sensorProbe, securityProbe, sensorProbe+ | temperature, humidity, water, smoke, door, motion, airflow, contacts | recorded answers of a securityProbe; sensorProbe+ from the document | 56 | 11 |
| Vertiv Geist Watchdog | temperature, humidity, dew point, airflow, door, water | recorded answers of GTHD; the Watchdog itself from the document | 15 | 2 |
| Rittal CMC III | temperature, humidity, water, smoke, door, motion | recorded answers of a CMC III and a CMC III Compact | 32 to 73 | 2 to 6 |

The limits that are set on a sensor decide whether its reading is a warning or critical. Water and smoke are critical,
and a door is a state and no fault. PDUs of Schleifenbauer, Bachmann, Chatsworth, HPE and Dell and the APC Easy PDU have
no list here; [a definition](#a-device-of-another-maker) reads them.

### How little a device is asked

The card in a PDU, a UPS, a cooling unit or a sensor has a weak processor and loses packets when it is hurried. So a
full reading, every 6 hours, finds out which rows there are, with their names and ratings. The short one every few
minutes asks by name for what moves alone, 20 values to a question. After each answer the device has as long a rest as
the answer took, up to a quarter of a second. When an answer is lost, the question is asked once more after 3 seconds;
when a second one is, the reading ends with what there is, and goes on from there the next time.

How many questions that takes is in the tables above, as counted with the recorded answers. Against a device that takes
20 ms over an answer, a full reading of 20 questions lasts 0.8 seconds and one of 62 lasts 2.6, and a short one of 2 to
5 questions lasts 0.04 to 0.2 seconds; the longest short one, of 72 outlets, 0.6. A switch is not among them: it is
asked as fast as it answers.

### A device of another maker

A PDU, a UPS, a cooling unit or a sensor that none of these lists fits is read by a definition: which devices it is for,
and what each of their values is. **Access**, **SNMP definitions** has them, for an admin to change, and the page of a
device that answers and says nothing of its kind leads there:

1. **New definition**, and under **Try on** one of the devices, which has its address and credential already.
2. **Browse** shows what the device answers under the maker's own numbers. **Add** takes a value, and **Add column** the
   whole column of a table, as the watts of all outlets.
3. Say what each of them is: the power of the whole, the name, state, amps or watts of an outlet, the amps and rating of
   a breaker, the charge and load of a UPS, the air of a cooling unit, or a sensor for temperature, humidity, water,
   smoke or a door. Give a number its unit and what to multiply it by (0.1 where the device counts tenths), and a state
   the number of each word. `dcimsum snmp facts` lists them all.
4. **Try** asks the device and shows what came back for each beside what it was read as.
5. The definition is for every device whose sysObjectID begins as this one's, or for those picked by hand.

What a definition names wins over a maker's list. It is read only: nothing is ever set by one. **Export** gives
it as a small file, and **Import** takes one in.

A definition has 60 values at most, a column 64 rows, and the short reading asks for 200 values at most. Looking around
and trying take 20 seconds at most, 200 values at a time, one at a time for each device and never while it is being
read. What a look gave is shown and kept nowhere; the audit log has who looked where.

In a terminal:

```sh
dcimsum snmp walk pdu-x 1.3.6.1.4.1
dcimsum snmp facts
dcimsum snmp try pdu-x --file example-pdu.json
dcimsum snmp import example-pdu.json
```

with a file such as this one, which fits the PDU at port 1183 of [the
lab](../lab/README.md#the-devices-of-the-other-makers):

```json
{
  "name": "Example PDU",
  "object_id": "1.3.6.1.4.1.32473.9",
  "entries": [
    { "fact": "outlet.name", "oid": "1.3.6.1.4.1.32473.9.2.4.1.2" },
    { "fact": "outlet.state", "oid": "1.3.6.1.4.1.32473.9.2.4.1.3", "states": { "1": "on", "2": "off" } },
    { "fact": "outlet.power_watts", "oid": "1.3.6.1.4.1.32473.9.2.4.1.4" },
    { "fact": "breaker.current_amps", "oid": "1.3.6.1.4.1.32473.9.2.3.1.3", "unit": "milliamps" },
    { "fact": "room.temperature", "oid": "1.3.6.1.4.1.32473.9.2.5.0", "name": "Cold aisle", "unit": "fahrenheit", "scale": 0.1 }
  ]
}
```

## Behind a jump host

Under **Access**, **Paths**, a path names the hosts to go through in their order, each with the account to sign in
there. Give it to the devices behind them. SSH, Redfish and the consoles go through. IPMI and SNMP do not, as they are
UDP: those take a [gateway](#behind-a-gateway). The serial console of such a BMC goes over its SSH, for the makers in
[The serial port behind a jump host](connections.md#the-serial-port-behind-a-jump-host).

The jump host needs nothing but `AllowTcpForwarding yes`, which is the default of OpenSSH.

## Behind a gateway

A gateway is dcimsum's own program in another network. It connects out to the server, so no firewall has to let anything
in, and it takes IPMI and SNMP as well as the rest. [Gateways](gateways.md) has how one is started, what it may reach and
what happens while its line is cut.

## Giving dcimsum the accounts

The setup asks for one account for all servers and one for all BMCs. More are under **Access**:

1. **Credentials** holds the account: a password, a key, a community. It is stored encrypted and never shown again.
2. **Rules** says which devices it is for: all of them, or those of a role, a tag, a room, a name such as `gpu*`, or a
   network. The rule with the highest priority wins, and its form lists the devices it fits before it is saved.
3. A device can also have a credential of its own, over every rule: the one that the [network
   scan](features.md#network-scan) signed in to it with, unless a rule gives it the same.

Try it on one device before the schedule gets to all of them. On its page, **Test connection** knocks at every port
without signing in, and **Collect now** reads it. In a terminal:

```sh
dcimsum check cn001
dcimsum collect cn001
```

From then on each device is read every 5 minutes for how it is doing, and in full every 6 hours over SSH and SNMP and
once a day through its BMC. Settings changes each of them. A device that was turned on or restarted from dcimsum is
asked once a minute until it answers.

Each has its own time in the round, which stays the same after a restart, so that a hundred servers are read one after
another over the five minutes and not at once every fifth: the devices, the hosts on the way and the network have an even
load, and the pages something new all the time. Only a server that starts for the first time, or was off for longer than
a round, reads all of them at once.

## What a read costs

Watching a machine must not slow it down, and least of all one that is in trouble already.

**A server** is read in short every 5 minutes, for how it is doing, and in full every 6 hours. The short read is files
of `/proc` and `/sys`, taken by two commands, and six small tools beside them. Of the sensors under `/sys` only those of
the processors are read, as an NVMe disk gets a command for each look at its temperature. What the machine draws by its
own firmware is read in short only where no BMC says it, and by no scheduled read once the firmware had no answer: that
of some machines writes errors into the kernel's log each time. The short read runs at the lowest priority for the
processor and the disks. The connection is kept for an hour, so that twelve reads are one sign-in, which costs a machine
far more than the reading: systemd starts a session and a manager for the account, and takes both down again.

| Each read | Processor time | Processes started | Lines in the journal |
|:---|---:|---:|---:|
| Short, Ubuntu 24.04, over the connection that is there | 101 ms | 40 | 0 |
| The same with a sign-in of its own | 684 ms | 116 | 68 |
| Short, Rocky Linux 9, over the connection that is there | 174 ms | 54 | 0 |
| The same with a sign-in of its own | 435 ms | 70 | 51 |

These were virtual machines, in which starting a process costs several times what it does on a real one: in a container
on the machine that they ran on, the same short read took 17 ms. A full read took 0.9 s of processor time on the Rocky
Linux and started 226 processes. The kept connection takes about 30 MiB of memory on the machine that is read, counted
with what it shares with other programs. **SSH connection reuse** in Settings (`collect.ssh_keep_min`) says how long it
is kept, and 0 signs in for each read, for a site where no session may stay open. A read that a person asks for always
signs in anew, and so does the first one after an hour, so that an account that no longer works is noticed.

**dcimsum itself** takes about 70 KiB for each connection that it keeps: 136 MiB with 2,000 machines, and next to no
processor time while they rest. No connection is kept that the next read would come too late for, 15 minutes after the
last.

**A BMC** is asked every 5 minutes for its power, its health, its sensors and the entries of its log that are new. When
nothing is, that is six questions over Redfish between a sign-in and a sign-out, over the TLS session of the time
before, as measured with the recorded answers of a server with one chassis. Its parts, its firmware and its whole log
are read once a day. PDUs, UPSes, cooling units and sensors are asked for what moves alone ([How little a device is
asked](#how-little-a-device-is-asked)).

What goes wrong is kept from getting worse:

- A device is read for a tenth of the time at the most. One whose read took a minute is read every ten, and never less
  often than every 20 minutes.
- A command that hangs is stopped after 10 seconds. One that the kernel does not let go of, as with a driver that is
  stuck, is not started a second time, and the issue **Command does not answer** names it.
- When a file server is gone, the machine's own disks are read without it, and **File server does not answer** names the
  mount and the server.
- When a machine goes silent its BMC is read at once, once for each time that it does, and not more than thirty in a
  minute over all of them: a room that loses its power is no storm of reads.
- Machines that do not answer do not hold up the others. From the second time on each has 3.5 seconds to answer in place
  of 10, with the full time at every fourth try, and all of them together take a quarter of the places at most. While
  many go silent in the same minute, that is so from the first time. With 1,000 of 2,000 made-up machines dark, 95 of
  100 of the others were read again within 6 minutes 12 seconds just after, and within 5 minutes 5 seconds from then on.
- A read that a person asks for goes before everything that is scheduled.
- A machine's own BMC is asked from inside, with `ipmitool`, only where nothing reads it over the network.

## When a collection does not work

The device's page says why its last collection failed, and **Issues** lists every device it happened to.

| It says | What happened | What to do |
|:---|:---|:---|
| Connection failed | Nothing answered at the address, or the port is closed | **Test connection** shows which port. Look for a firewall between the dcimsum server and the device, a wrong address, a machine that is off |
| Sign-in refused | The device answered and does not take the account | Try the same account by hand from the dcimsum server. For a key, look at the owner and mode of `authorized_keys` and its folder |
| The credential was refused 3 times in a row | The schedule stopped before the device locks the account | Correct the credential, which starts it again, or press **Resume** under **Access** |
| sudo refused | Signed in, and `sudo -n` was not allowed | The two commands [above](#linux-servers), or **No sudo** on the credential if you want none |
| SSH host key changed, BMC certificate changed | Another key than the one seen the first time: a machine installed again, a board replaced, or something in between | Compare the fingerprints under **Access**, **Keys**, and trust the new one if you know why it changed. Until then nothing is sent |
| Connection not confirmed | Someone who is not an admin changed the address or the credential | An admin confirms it on the device's page. A password goes only where an admin has let it |
| Timed out | It was too slow for the time a collection has, 90 seconds | One slow disk or a busy BMC. What was read is kept. **Time limit per device** in Settings gives it more |
| Not configured | No credential fits the device, or SNMP is off for it | A rule that fits it, or SNMP turned on |
| Not possible through a jump host | SNMP or IPMI to a device behind one | A [gateway](gateways.md) there, or an address the dcimsum server reaches itself |
| Gateway not connected | The program in the other network does not run, or does not reach the server | Its state and the reason are under **Access**, **Gateways** |
| Not allowed by the gateway | The address is in none of the networks that the gateway goes to | `--allow` with the network of the device beside those it has, where the gateway is started |
| Machine that the gateway runs on | A gateway never connects to its own machine | The gateway in a container there, or another access path for the device |
| Jump host connection limit reached | Up to 8 devices are read through one path at a time, and the others before this one took all of its time | A second path for some of the devices, or a longer **Time limit per device** |
| Invalid response, Not supported | Something else is at that address, or the BMC does not speak what the device says it does | The address, and **BMC protocol** on the device's form |

The **History** tab of a device has its last runs, with how long each took and why it failed. `dcimsum issues` prints
what is open now.

## When values are missing

A value that could not be read says why in its place on the device's page. The usual reasons:

- **It needs root.** Serial numbers, memory modules, disk health and the kernel's log of a server come with
  [sudo](#linux-servers). A viewer sees that the kernel wrote something and of which part; operators see its words.
- **The tool is not there.** See the [list](#linux-servers).
- **LLDP is off.** Neighbors come from `lldpd` on a server or from the switch. One side is enough, and a device that
  speaks no LLDP is found by its MAC address in the tables of a switch read over SNMP.
- **The BMC does not say it.** Many give no watts, or no inlet temperature. A PDU that measures its outlets fills in the
  power of what is plugged into them.
- **It is old.** A collection that fails keeps what was read before, with the time beside it.

## When a device is read wrong

A value that is not right, or a device that answers and is not understood, can only be put right with what the device
answered. **Masked file**, on the **Raw output** tab of its page, gives that as one text, for an operator:

- the maker, the model and the firmware of the device, and the version of dcimsum
- how each way of reading it ended the last time, with the error if there was one
- what came back over SSH, Redfish and SNMP, word for word
- what dcimsum read of that

Names, addresses, serial numbers and secrets in it are replaced: all that dcimsum has on record, such as the names of
devices, rooms, users and networks, the tags and the custom fields, and all that looks like an address, a MAC address, a
serial number, a UUID, an e-mail address, a key or a password. The same one is replaced by the same all through, so the
text still tells which disk is in which array, and dcimsum reads it as it read the device. Makers, models, part numbers,
versions and readings stay. A password goes even if it is an ordinary word or a number, where a label, an option or a
command says that it is one.

Some names stay where nothing beside them says that they are names, as they would take half of the text with them: an
ordinary word, such as `storage` or `web`, one of fewer than three letters and digits, one of digits alone, and a rack
or an outlet called `A01`.

The sheet says how much was replaced and shows the text with those places marked. **Find in the file** looks for a word
that should not be there, and one under **More words to mask** is taken out wherever it stands. dcimsum sends the file
nowhere, and what was replaced by what is not kept.

Attach it to a [report](https://github.com/kanggu12/dcimsum/issues/new?template=device_report.yml).

In a terminal:

```sh
dcimsum devices answer gpu-01 --hide Umbrella --out answer.txt
```

Over the API it is `GET /api/v1/devices/{id}/answer`, with `hide=` once for each word, and `format=json` for what was
replaced and where.
