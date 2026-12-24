# Reading your machines

How to prepare servers, BMCs, switches and PDUs so that dcimsum can read them, and what to do when a collection does not
work. Nothing is installed on any of them: each needs an account and a way through the network.

- [What dcimsum connects to](#what-dcimsum-connects-to)
- [Linux servers](#linux-servers)
- [BMCs](#bmcs)
- [Switches, PDUs, UPSes and cooling units](#switches-pdus-upses-and-cooling-units)
- [Behind a jump host](#behind-a-jump-host)
- [Giving dcimsum the accounts](#giving-dcimsum-the-accounts)
- [What a read costs](#what-a-read-costs)
- [When a collection does not work](#when-a-collection-does-not-work)
- [When values are missing](#when-values-are-missing)

## What dcimsum connects to

Every connection goes out from the dcimsum server. Nothing connects back to it.

| To | Port | For |
|:---|:---|:---|
| Linux servers, switches with a Linux shell | 22/tcp | everything about the system, and a shell in the browser |
| BMCs with Redfish | 443/tcp | power, health, parts, firmware, event log, power orders |
| BMCs with IPMI | 623/udp | the same where there is no Redfish, and the serial console of every BMC |
| BMCs | 22/tcp, 2200/tcp for OpenBMC, or the device's own | their command line, and the serial console of one behind a jump host |
| BMCs with a VNC server | 5900/tcp, 5901/tcp for iDRAC | the screen in the browser |
| Switches, PDUs, UPSes, cooling units | 161/udp | ports, neighbors and MAC tables, power, battery, air |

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

## Switches, PDUs, UPSes and cooling units

They are read over SNMP, version 2c or 3. Turn SNMP on in the device, limit it to the address of the dcimsum server, and
give it a community of its own or, better, a version 3 user with authentication and privacy. Read access is enough. Then
turn SNMP on for the device in dcimsum, on its form or with `dcimsum set NAME --snmp on`: it is not guessed, so that no
community goes to a device that has nothing to do with it.

To switch the outlets of a PDU, dcimsum uses a second credential that may write
([Switching PDU outlets](connections.md#switching-pdu-outlets)).

## Behind a jump host

Under **Access**, **Paths**, a path names the hosts to go through in their order, each with the account to sign in
there. Give it to the devices behind them. SSH, Redfish and the consoles go through. IPMI and SNMP do not, as they are
UDP: where only those are spoken, run a dcimsum that reaches them itself. The serial console of such a BMC goes over its
SSH, for the makers in [The serial port behind a jump host](connections.md#the-serial-port-behind-a-jump-host).

The jump host needs nothing but `AllowTcpForwarding yes`, which is the default of OpenSSH.

## Giving dcimsum the accounts

The setup asks for one account for all servers and one for all BMCs. More are under **Access**:

1. **Credentials** holds the account: a password, a key, a community. It is stored encrypted and never shown again.
2. **Rules** says which devices it is for: all of them, or those of a role, a tag, a room, a name such as `gpu*`, or a
   network. The rule with the highest priority wins, and its form lists the devices it fits before it is saved.
3. A device can also have a credential of its own, on its form, over every rule.

Try it on one device before the schedule gets to all of them. On its page, **Test connection** knocks at every port
without signing in, and **Collect now** reads it. In a terminal:

```sh
dcimsum check cn001
dcimsum collect cn001
```

From then on each device is read every 5 minutes for how it is doing, and in full every 6 hours over SSH and SNMP and
once a day through its BMC. Settings changes each of them. A device that was turned on or restarted from dcimsum is asked
once a minute until it answers.

## What a read costs

Watching a machine must not slow it down, and least of all one that is in trouble already.

**A server** is read in short every 5 minutes, for how it is doing, and in full every 6 hours. The short read is files of
`/proc` and `/sys`, taken by two commands, and six small tools beside them. It runs at the lowest priority for the processor
and the disks. The connection is kept for an hour, so that twelve reads are one sign-in, which costs a machine far more
than the reading: systemd starts a session and a manager for the account, and takes both down again.

| Each read | Processor time | Processes started | Lines in the journal |
|:---|---:|---:|---:|
| Short, Ubuntu 24.04, over the connection that is there | 101 ms | 40 | 0 |
| The same with a sign-in of its own | 684 ms | 116 | 68 |
| Short, Rocky Linux 9, over the connection that is there | 174 ms | 54 | 0 |
| The same with a sign-in of its own | 435 ms | 70 | 51 |

These were virtual machines, in which starting a process costs several times what it does on a real one: in a container on
the machine that they ran on, the same short read took 17 ms. A full read took 0.9 s of processor time on the Rocky Linux
and started 226 processes. The kept connection takes about 30 MiB on the server, counted with what it shares with other
programs. **SSH connection reuse** in Settings
(`collect.ssh_keep_min`) says how long it is kept, and 0 signs in for each read, for a site where no session may stay open.
A read that a person asks for always signs in anew, and so does the first one after an hour, so that an account that no
longer works is noticed.

**A BMC** is asked every 5 minutes for its power, its health, its sensors and the entries of its log that are new. When
nothing is, that is seven questions over Redfish, over the TLS session of the time before. Its parts, its firmware and its
whole log are read once a day. **PDUs, UPSes and switches** are asked over SNMP.

What goes wrong is kept from getting worse:

- A device is read for a tenth of the time at the most. One whose read took a minute is read every ten, and never less often
  than every 20 minutes.
- A command that hangs is stopped after 10 seconds. One that the kernel does not let go of, as with a driver that is stuck,
  is not started a second time, and the issue **Command does not answer** names it.
- When a file server is gone, the machine's own disks are read without it, and **File server does not answer** names the
  mount and the server.
- When a machine goes silent its BMC is read at once, and no device more often than once in ten minutes for that, nor more
  than thirty in a minute over all of them: a room that loses its power is no storm of reads.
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
| Not possible through a jump host | SNMP or IPMI to a device behind one | An address the dcimsum server reaches itself |
| Jump host connection limit reached | Up to 8 devices are read through one path at a time, and the others before this one took all of its time | A second path for some of the devices, or a longer **Time limit per device** |
| Invalid response, Not supported | Something else is at that address, or the BMC does not speak what the device says it does | The address, and **BMC protocol** on the device's form |

The **History** tab of a device has its last runs, with how long each took and why it failed. `dcimsum issues` prints
what is open now.

## When values are missing

A value that could not be read says why in its place on the device's page. The usual reasons:

- **It needs root.** Serial numbers, memory modules and disk health of a server come with [sudo](#linux-servers).
- **The tool is not there.** See the [list](#linux-servers).
- **LLDP is off.** Neighbors come from `lldpd` on a server or from the switch. One side is enough, and a device that
  speaks no LLDP is found by its MAC address in the tables of a switch read over SNMP.
- **The BMC does not say it.** Many give no watts, or no inlet temperature. A PDU that measures its outlets fills in the
  power of what is plugged into them.
- **It is old.** A collection that fails keeps what was read before, with the time beside it.
