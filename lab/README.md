# The lab

Pretend equipment for the tests and for trying dcimsum out without a data center. It runs in
Docker on this machine only, on two networks of its own:

- `dcimsum-lab-mgmt`, the management network the dcimsum server is on
- `dcimsum-lab-internal`, which a server on mgmt reaches only through the jump host, and which
  has no way out of Docker

```sh
scripts/lab.sh up     # build and start it, wait until every device is healthy
scripts/lab.sh ps     # list what runs
scripts/lab.sh down   # stop it and delete its containers, volumes and networks
```

## Try dcimsum against it

The lab comes with the repository, and the server joins its management network, where the
names below resolve:

```sh
git clone https://github.com/kanggu12/dcimsum && cd dcimsum
scripts/lab.sh up
docker run -d --name dcimsum-lab-server --network dcimsum-lab-mgmt -p 127.0.0.1:8740:8740 -v dcimsum-lab-data:/data ghcr.io/kanggu12/dcimsum:0.10.0
docker logs dcimsum-lab-server
```

Open the link in the log and start empty. On the Access page, add the Redfish account below and
a rule for it, give a device the BMC address `bmc-rf1`, and press Collect now. `bmc-rf3` is
reached through an access path with `jump` as its hop. To take it all away:

```sh
docker rm -f dcimsum-lab-server && docker volume rm dcimsum-lab-data
scripts/lab.sh down
```

## Devices

Names resolve on the lab networks. All accounts are made up and only exist in the lab.

| Name | Network | Speaks | Account | What it is |
| --- | --- | --- | --- | --- |
| `jump` | mgmt, internal | SSH 22 | `jump` / `Lab-Jump-Pass1` | The jump host to the internal network |
| `bmc-rf1` | mgmt | Redfish, HTTPS 443 | `labadmin` / `Lab-Redfish-Pass1` | DMTF mockup public-rackmount1: Contoso 3500, serial 437XR1138R2, older and newer Redfish resources |
| `bmc-rf2` | mgmt | Redfish, HTTPS 8443 | `labadmin` / `Lab-Redfish-Pass1` | DMTF mockup public-liquid-cooled-server: Contoso 3500, serial 437XR1138R2, newer resources only |
| `bmc-rf3` | internal | Redfish, HTTPS 443 | `labadmin` / `Lab-Redfish-Pass1` | DMTF mockup public-catfish: CatfishManufacturer YellowCat1000, serial 2M220100SL, older resources only |
| `bmc-ipmi1` | mgmt | IPMI 2.0, UDP 623 | `labadmin` / `Lab-Ipmi-Pass1` | OpenIPMI ipmi_sim: Lab Systems LS-1U-2, serial LSX24000117, 8 sensors, 7 events |
| `bmc-rf4` | mgmt | Redfish, HTTPS 443 | `labadmin` / `Lab-Redfish-Pass1` | The mockup of `bmc-rf1` with the serial LSX24000204 and two dry leak detectors, and takes orders |
| `bmc-ipmi2` | mgmt | IPMI 2.0, UDP 623 | `labadmin` / `Lab-Ipmi-Pass1` | The simulator of `bmc-ipmi1`, and takes orders |
| `sw1` | mgmt | SNMP, UDP 161 | below | A switch of 24 ports with PoE, serial LSX24000301, with two devices in its MAC table and one over LLDP |
| `pdu1` | mgmt | SNMP, UDP 161 | below | An APC rack PDU of three phases, serial LSX24000302, with 8 outlets that are measured and switched |
| `ups1` | mgmt | SNMP, UDP 161 | below | A UPS of three phases that answers UPS-MIB, on the utility with its battery full and 38 minutes left |
| `cooling1` | mgmt | SNMP, UDP 161 | below | An APC in-row cooling unit, serial LSX24000303, running and dry, with one alarm |
| `makers` | mgmt | SNMP, UDP 1161 to 1183 | below | A device of each other maker, [listed below](#the-devices-of-the-other-makers) |
| `kvm1` | internal | VNC, TCP 5900 | password `Lab-Kvm-Pass1` (VNC keeps `Lab-Kvm-`) | A BMC's graphical console as plain VNC: a screen of 800 by 600 in one blue (#2f6f9f), reached through `jump` |
| `slurm` | mgmt | SSH 22 | `ops` / `Lab-Slurm-Pass1`; `slurm` / `Lab-Slurm-Pass2` | A Slurm cluster in one container: `lab1` is idle, `lab2` drained, and `lab3` and `lab4` do not exist. `slurm` is the SlurmUser, which may drain and resume nodes |

`sw1`, `pdu1`, `ups1`, `cooling1` and those of `makers` answer version 2c with the community `lab-community`, and version 3 to the user
`labreader`, signed with SHA-256 and `Lab-Snmp-Sign1` and encrypted with AES-128 and
`Lab-Snmp-Encrypt1`. Turn SNMP on for a device and give it one of the names as its SNMP address.
`pdu1` and the PDUs of `makers` switch their outlets for the community `lab-write-community`, `pdu1` also for the user
`labswitcher`, signed with `Lab-Snmp-Sign2` and encrypted with `Lab-Snmp-Encrypt2`; the read ones
are answered with noAccess.

### The devices of the other makers

`makers` is one container with a device at each port, so its SNMP address in dcimsum has the port, as `makers:1161`.
They take 20 ms over an answer, as a management card does.

| Port | Kind | What it is |
| --- | --- | --- |
| 1161, 1162 | PDU | Vertiv Geist, and Vertiv Liebert MPH2 |
| 1163 | PDU | Eaton ePDU, two in a chain |
| 1164, 1165 | PDU | Server Technology Sentry3 and Sentry4 |
| 1166 to 1169 | PDU | CyberPower, Panduit, Enlogic, Tripp Lite |
| 1170 | PDU | a Rittal PDU at a CMC III |
| 1171 to 1174 | UPS | APC without UPS-MIB, Eaton, Vertiv with a battery to be replaced, CyberPower on its battery |
| 1175 to 1177 | cooling unit | Vertiv, Stulz with several units behind one card, Rittal LCP |
| 1178 to 1182 | room sensor | APC NetBotz, AKCP sensorProbe and sensorProbe+, Vertiv Geist Watchdog, Rittal CMC III |
| 1183 | PDU | one of a maker that has no list, for a definition: its values are under 1.3.6.1.4.1.32473.9.2 |

Each Redfish BMC has its own self-signed certificate, made when its image is built. The
Redfish ones serve the public mockups of the DMTF (the Redfish standards body) at one fixed
commit, behind a small wrapper that adds sessions and logins (`bmc/redfish/serve.py`).
`bmc-rf1` and `bmc-rf2` have the same serial, since the DMTF published both mockups with it.

Only `bmc-rf4` and `bmc-ipmi2` take orders, for machines that exist in their memory; the others
refuse every change. `bmc-rf4` turns on and off, restarts, keeps a boot device and a light, and
is gone for a few seconds when the BMC itself is restarted. The machine of `bmc-ipmi2` ignores a
request to shut down, so only forcing it off works. Both are on again after `scripts/lab.sh down`
and `up`.

`bmc-ipmi1` and `bmc-ipmi2` have a serial port, with a login on it that takes any name and repeats it
(`bmc/ipmi/serial`).

`bmc-ipmi1` answers IPMI only. Its sensors, FRU and event log are set in `bmc/ipmi`: FAN2 runs
under its warning line, so its health is a warning.

## Tests against the lab

The tests that need the lab have the build tag `lab`. They run in a throwaway container on the
mgmt network:

```sh
scripts/lab.sh up
NET=dcimsum-lab-mgmt scripts/throwaway.sh go test -tags lab -count=1 -p 1 -run TestLab ./internal/hw ./internal/api ./internal/snmp ./internal/discover
scripts/lab.sh down
```

`-p 1` runs the packages one after the other: the first two give orders to the same two BMCs.

The unit tests of `internal/hw` play back answers recorded from these BMCs, so they run without
the lab. To record them again after a change to the lab, see `TestLabRecordFixtures` in
`internal/hw/record_lab_test.go`.
