// A device's own page (every tab, the delete dialog, the states before and after a failed
// collection), the drift list and the jobs. The server here does not collect, so what
// collection would have seen is written into its database directly: made-up facts, runs, raw
// output and jobs. Edits made through the API afterwards make the server work out the drift from
// them itself. Addresses are in the documentation ranges.
import { DatabaseSync } from "node:sqlite";
import { gzipSync } from "node:zlib";

// The devices the pictures are of, found by name in seed.
const at = {};

// The fields of a device that PUT takes, copied from what GET gives.
const inputFields = [
  "name", "kind", "status", "role_id", "rack_id", "position_u", "height_u", "face", "full_depth", "bays", "bay", "host_ip", "ssh_port",
  "access_path_id", "bmc_address", "bmc_protocol", "bmc_tls", "bmc_access_path_id", "snmp_enabled", "snmp_address", "recorded_hostname", "recorded_manufacturer",
  "recorded_model", "recorded_serial", "asset_tag", "description", "tags", "collect_enabled", "collect_interval_min",
];

const MIN = 60_000;
const HOUR = 60 * MIN;
const DAY = 24 * HOUR;

export async function seed({ api }) {
  const me = await api("GET", "/auth/me");
  const all = (await api("GET", "/devices?limit=5000")).items;
  const by = (name) => {
    const d = all.find((x) => x.name === name);
    if (!d) throw new Error(`no device ${name}`);
    return d;
  };
  const gpu = by("gpu002");
  const drifted = by("cn013");
  const moved = by("cn014");
  const failed = by("cn015");
  const never = by("cn016");
  const partial = by("gpu003");
  const tor1 = by("sw-a1-tor");
  const tor2 = by("sw-a2-tor");
  Object.assign(at, { gpu: gpu.id, drifted: drifted.id, failed: failed.id, never: never.id, tor: tor1.id });
  // A spare with neither a host address nor a BMC: there is nothing to collect it from.
  const spare = await api("POST", "/devices", { name: "spare-07", kind: "server", status: "planned", ssh_port: 22, bmc_protocol: "auto", bmc_tls: "pin", collect_enabled: true, tags: [] });
  at.spare = spare.id;
  // cn015's sign-in credential, refused three times in a row, so that the schedule stopped
  // using it there.
  const ops = await api("POST", "/credentials", { name: "ops-ssh", kind: "ssh_password", username: "ops", secret: "made-up" });
  await api("PUT", `/devices/${failed.id}/credentials/ssh`, { credential_id: ops.id });

  const now = Date.now();
  const db = new DatabaseSync("/w/data/dcimsum.db");
  db.exec("PRAGMA busy_timeout = 10000");
  db.exec("BEGIN IMMEDIATE");
  const q = (sql) => db.prepare(sql);
  const job = q("INSERT INTO jobs (kind, state, created_by, actor, created_at, started_at, finished_at, total, done, failed, params, summary) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)");
  const run = q("INSERT INTO runs (device_id, source, job_id, started_at, finished_at, outcome, error_class, error_detail, sudo_used, duration_ms) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)");
  const fact = q("INSERT INTO facts (device_id, key, value, source, run_id, observed_at, changed_at) VALUES (?, ?, ?, ?, ?, ?, ?)");
  const change = q("INSERT INTO fact_changes (device_id, key, old_value, new_value, run_id, at) VALUES (?, ?, ?, ?, ?, ?)");
  const missing = q("INSERT INTO fact_missing (device_id, key, reason, source, run_id) VALUES (?, ?, ?, ?, ?)");
  const address = q("INSERT INTO observed_addresses (device_id, interface, address, mac, source) VALUES (?, ?, ?, ?, ?)");
  const neighbor = q("INSERT INTO observed_neighbors (device_id, local_port, chassis_id, system_name, port_id, port_descr, mgmt_address, source) VALUES (?, ?, ?, ?, ?, ?, ?, ?)");
  const raw = q("INSERT INTO raw_outputs (device_id, source, run_id, at, data) VALUES (?, ?, ?, ?, ?)");
  const id = (r) => Number(r.lastInsertRowid);

  // Jobs, oldest first: one that failed three days ago, one done six hours ago, and one running
  // now that the schedule started.
  id(job.run("collect", "failed", me.user.id, me.user.username, now - 3 * DAY, now - 3 * DAY, now - 3 * DAY + 1200, 3, 0, 0, JSON.stringify({ devices: [failed.id, never.id, moved.id] }), JSON.stringify({ error: "the credential vault is locked" })));
  const doneIDs = all.filter((d) => /^(gpu0(0[2-9]|1[01])|cn01[3-5])$/.test(d.name)).map((d) => d.id);
  const doneJob = id(job.run("collect", "done", me.user.id, me.user.username, now - 6 * HOUR, now - 6 * HOUR, now - 6 * HOUR + 94_000, doneIDs.length, doneIDs.length, 2, JSON.stringify({ devices: doneIDs, sources: ["ssh", "bmc"] }), "{}"));
  const hallIDs = all.filter((d) => d.room_id && d.status === "active").map((d) => d.id);
  const runningJob = id(job.run("collect", "running", null, "", now - 40_000, now - 40_000, null, hallIDs.length, 17, 1, JSON.stringify({ devices: hallIDs, sources: ["bmc"] }), "{}"));
  at.doneJob = doneJob;
  at.runningJob = runningJob;

  // runAt records a finished run and returns its id.
  // With it the row a device has of how it is now, which says whether what was seen is of a run that
  // worked.
  const nowOf = Object.fromEntries(["ssh", "bmc", "snmp"].map((w) => [w, q(`INSERT INTO device_now (device_id, ${w}_ok, ${w}_seen_at) VALUES (?, ?, ?) ON CONFLICT (device_id) DO UPDATE SET ${w}_ok = excluded.${w}_ok, ${w}_seen_at = coalesce(excluded.${w}_seen_at, ${w}_seen_at)`)]));
  const runAt = (device, source, start, ms, outcome, job = null, cls = "", detail = "", sudo = 1) => {
    const ok = outcome === "ok" || outcome === "partial";
    nowOf[source === "ssh" || source === "snmp" ? source : "bmc"].run(device, ok ? 1 : 0, ok ? start + ms : null);
    return id(run.run(device, source, job, start, start + ms, outcome, cls, detail, source === "ssh" ? sudo : 0, ms));
  };

  // gpu002: a GPU server collected for two weeks, with a memory upgrade, a firmware update and a
  // power supply that started warning; one of its cables is on the wrong switch port.
  const g = gpu.id;
  const ssh0 = runAt(g, "ssh", now - 14 * DAY, 4210, "ok");
  const bmc0 = runAt(g, "redfish", now - 14 * DAY + 5000, 2870, "ok");
  const ssh1 = runAt(g, "ssh", now - 7 * DAY, 3980, "ok");
  const bmc1 = runAt(g, "redfish", now - 3 * DAY, 3120, "ok");
  runAt(g, "ssh", now - 2 * DAY, 30_000, "failed", null, "timeout", "ssh: dial tcp 198.51.100.2:22: i/o timeout");
  const ssh2 = runAt(g, "ssh", now - 6 * HOUR + 2000, 4050, "ok", doneJob);
  runAt(g, "redfish", now - 6 * HOUR + 6000, 2710, "ok", doneJob);
  const bmc2 = runAt(g, "redfish", now - 4 * MIN, 2650, "ok");
  const sensors = [
    ["Inlet Temp", "temperature", 23.5, "celsius", "ok", null, null, 40, 45],
    ["CPU1 Temp", "temperature", 61, "celsius", "ok", null, null, 90, 95],
    ["CPU2 Temp", "temperature", 64, "celsius", "ok", null, null, 90, 95],
    ["GPU1 Temp", "temperature", 52, "celsius", "ok", null, null, 85, 90],
    ["GPU5 Temp", "temperature", 83, "celsius", "warning", null, null, 80, 90],
    ["FAN1", "fan", 7200, "rpm", "ok", 420, 700, null, null],
    ["FAN2", "fan", 7150, "rpm", "ok", 420, 700, null, null],
    ["FAN3", "fan", 7300, "rpm", "ok", 420, 700, null, null],
    ["12V", "voltage", 12.09, "volts", "ok", 10.8, 11.2, 12.8, 13.2],
    ["PSU1 Current", "current", 6.2, "amps", "ok", null, null, null, 16],
    ["System Power", "power", 2840, "watts", "ok", null, null, null, null],
  ].map(([name, kind, value, unit, status, lc, lw, uw, uc]) => ({ name, kind, value, unit, status, lower_critical: lc, lower_warning: lw, upper_warning: uw, upper_critical: uc }));
  const psu = (n, state, input) => ({ name: `PSU${n}`, state, capacity_watts: 3000, input_watts: input, model: "PWS-3K04G-2R", serial: `P3K04200${n}0274` });
  const drive = (name, model, serial, bytes, media, protocol) => ({ name, model, serial, capacity_bytes: bytes, media, protocol, health: "ok" });
  const drivesBefore = [drive("NVMe0", "Micron 7450 MTFDKCC3T8TFR", "23314A7B0C11", 3840755982336, "ssd", "NVMe"), drive("NVMe1", "Micron 7450 MTFDKCC3T8TFR", "23314A7B0C2F", 3840755982336, "ssd", "NVMe")];
  const drivesNow = [...drivesBefore, drive("SATA0", "Samsung PM893 MZ7L3960HCJR", "S6KMNE0T402117", 960197124096, "ssd", "SATA")];
  const psusBefore = [psu(1, "ok", 1420), psu(2, "ok", 1405), psu(3, "ok", 0), psu(4, "ok", 0)];
  const psusNow = [psu(1, "ok", 1430), psu(2, "ok", 1410), psu(3, "warning", 0), psu(4, "ok", 0)];
  const sel = [
    { id: "41", time: new Date(now - 3 * DAY - 2 * HOUR).toISOString().replace(/\.\d+Z$/, "Z"), severity: "warning", message: "Power supply PSU3 input lost", sensor: "PSU3 Status" },
    { id: "40", time: new Date(now - 5 * DAY).toISOString().replace(/\.\d+Z$/, "Z"), severity: "info", message: "BMC firmware update completed", sensor: "" },
    { id: "39", time: new Date(now - 7 * DAY - HOUR).toISOString().replace(/\.\d+Z$/, "Z"), severity: "info", message: "System restart", sensor: "" },
    { id: "38", time: new Date(now - 7 * DAY - 2 * HOUR).toISOString().replace(/\.\d+Z$/, "Z"), severity: "critical", message: "Memory DIMM P2-DIMMH1 uncorrectable ECC", sensor: "Memory" },
    { id: "37", time: "", severity: "info", message: "Event log cleared", sensor: "" },
  ];
  const nics = [
    { name: "eth0", mac: "3c:ec:ef:00:12:10", speed_mbps: 25000, link: "up" },
    { name: "eth1", mac: "3c:ec:ef:00:12:11", speed_mbps: 25000, link: "up" },
    { name: "eth2", mac: "3c:ec:ef:00:12:12", speed_mbps: 25000, link: "up" },
    { name: "eth3", mac: "3c:ec:ef:00:12:13", speed_mbps: 25000, link: "down" },
  ];
  const sshFacts = {
    "os.hostname": "gpu002",
    "os.fqdn": "gpu002.hall-a.example.net",
    "os.name": "Ubuntu 24.04.1 LTS",
    "system.manufacturer": "Supermicro",
    "system.product": "SYS-421GE-TNRT",
    "system.serial": "SN100074",
    "cpu.model": "Intel(R) Xeon(R) Platinum 8480+",
    "memory.total_bytes": 2199023255552,
  };
  const bmcFacts = {
    "bmc.power_state": "on",
    "bmc.power_watts": 2840,
    "bmc.inlet_temp_c": 23.5,
    "bmc.health": "warning",
    "bmc.sensors": sensors,
    "bmc.vendor": "Supermicro",
    "bmc.model": "AST2600",
    "bmc.firmware": "01.03.12",
    "bmc.mac": "3c:ec:ef:00:12:02",
    "bmc.ip": "192.0.2.2",
    "bmc.redfish_version": "1.17.0",
    "bmc.sel": sel,
    "bmc.system.manufacturer": "Supermicro",
    "bmc.system.model": "SYS-421GE-TNRT",
    "bmc.system.serial": "SN100074",
    "bmc.system.uuid": "6d1f9b2e-0b4a-4c1e-9a53-2f7c5e8d0002",
    "bmc.chassis.serial": "C421AH24B00274",
    "bmc.board.serial": "OM24BS000274",
    "bmc.bios.version": "2.1",
    "bmc.memory_total_bytes": 2199023255552,
    "bmc.cpu_model": "Intel(R) Xeon(R) Platinum 8480+",
    "bmc.cpu_count": 2,
    "bmc.cpu_cores": 112,
    "bmc.psus": psusNow,
    "bmc.nics": nics,
    "bmc.drives": drivesNow,
  };
  // When each value last changed: most on the first run, some later.
  const changedAt = { "memory.total_bytes": now - 7 * DAY, "os.name": now - 7 * DAY, "bmc.firmware": now - 3 * DAY, "bmc.drives": now - 3 * DAY, "bmc.psus": now - 3 * DAY, "bmc.health": now - 3 * DAY };
  for (const [k, v] of Object.entries(sshFacts)) fact.run(g, k, JSON.stringify(v), "ssh", ssh2, now - 6 * HOUR, changedAt[k] ?? now - 14 * DAY);
  for (const [k, v] of Object.entries(bmcFacts)) fact.run(g, k, JSON.stringify(v), "bmc", bmc2, now - 4 * MIN, changedAt[k] ?? now - 14 * DAY);
  missing.run(g, "bmc.ipmi_version", "unsupported", "bmc", bmc2);
  missing.run(g, "bmc.ipmi_cipher_suite", "unsupported", "bmc", bmc2);
  missing.run(g, "bmc.system.asset_tag", "unsupported", "bmc", bmc2);
  // The history: every value first seen two weeks ago, then the changes.
  const first = { ...sshFacts, "memory.total_bytes": 1099511627776, "os.name": "Ubuntu 22.04.4 LTS" };
  for (const [k, v] of Object.entries(first)) change.run(g, k, null, JSON.stringify(v), ssh0, now - 14 * DAY);
  const firstBMC = { ...bmcFacts, "bmc.firmware": "01.02.08", "bmc.drives": drivesBefore, "bmc.psus": psusBefore, "bmc.health": "ok" };
  for (const [k, v] of Object.entries(firstBMC)) if (k !== "bmc.power_watts" && k !== "bmc.inlet_temp_c" && k !== "bmc.sel") change.run(g, k, null, JSON.stringify(v), bmc0, now - 14 * DAY + 8000);
  change.run(g, "memory.total_bytes", "1099511627776", "2199023255552", ssh1, now - 7 * DAY);
  change.run(g, "os.name", JSON.stringify("Ubuntu 22.04.4 LTS"), JSON.stringify("Ubuntu 24.04.1 LTS"), ssh1, now - 7 * DAY);
  change.run(g, "bmc.firmware", JSON.stringify("01.02.08"), JSON.stringify("01.03.12"), bmc1, now - 3 * DAY);
  change.run(g, "bmc.health", JSON.stringify("ok"), JSON.stringify("warning"), bmc1, now - 3 * DAY);
  change.run(g, "bmc.psus", JSON.stringify(psusBefore), JSON.stringify(psusNow), bmc1, now - 3 * DAY);
  change.run(g, "bmc.drives", JSON.stringify(drivesBefore), JSON.stringify(drivesNow), bmc1, now - 3 * DAY);
  address.run(g, "eth0", "198.51.100.2", "3c:ec:ef:00:12:10", "ssh");
  address.run(g, "eth1", "192.0.2.66", "3c:ec:ef:00:12:11", "ssh");
  neighbor.run(g, "eth0", "3c:ec:ef:aa:00:01", "sw-a1-tor", "Ethernet1", "gpu002 eth0", "192.0.2.200", "ssh");
  neighbor.run(g, "eth1", "3c:ec:ef:aa:00:01", "sw-a1-tor", "Ethernet5", "gpu002 eth1", "192.0.2.200", "ssh");
  neighbor.run(g, "eth2", "3c:ec:ef:aa:00:02", "sw-a2-tor", "Ethernet39", "", "192.0.2.201", "ssh");
  const probe = [
    "@@dcimsum probe 0 q7f2@@", "version=1", "uid=1001", "user=dcimsum", "root=sudo",
    "@@dcimsum hostname 0 q7f2@@", "gpu002",
    "@@dcimsum fqdn 0 q7f2@@", "gpu002.hall-a.example.net",
    "@@dcimsum os-release 0 q7f2@@", 'PRETTY_NAME="Ubuntu 24.04.1 LTS"', 'NAME="Ubuntu"', 'VERSION_ID="24.04"', 'VERSION="24.04.1 LTS (Noble Numbat)"', "ID=ubuntu",
    "@@dcimsum dmidecode-system 0 q7f2@@", "System Information", "\tManufacturer: Supermicro", "\tProduct Name: SYS-421GE-TNRT", "\tSerial Number: SN100074", "\tUUID: 6d1f9b2e-0b4a-4c1e-9a53-2f7c5e8d0002",
    "@@dcimsum lscpu 0 q7f2@@", "Architecture:            x86_64", "CPU(s):                  224", "Model name:              Intel(R) Xeon(R) Platinum 8480+", "Thread(s) per core:      2", "Core(s) per socket:      56", "Socket(s):               2",
    "@@dcimsum meminfo 0 q7f2@@", "MemTotal:       2112278528 kB", "MemFree:        1840331264 kB",
    "@@dcimsum nvidia-smi absent q7f2@@",
    "@@dcimsum ip-addr 0 q7f2@@", "2: eth0: <BROADCAST,MULTICAST,UP,LOWER_UP> mtu 9000", "    link/ether 3c:ec:ef:00:12:10", "    inet 198.51.100.2/24 scope global eth0",
    "@@dcimsum lldp 0 q7f2@@", "lldp.eth0.chassis.name=sw-a1-tor", "lldp.eth0.port.ifname=Ethernet1", "lldp.eth1.chassis.name=sw-a1-tor", "lldp.eth1.port.ifname=Ethernet5", "lldp.eth2.chassis.name=sw-a2-tor", "lldp.eth2.port.ifname=Ethernet39",
    "@@dcimsum smartctl 2 q7f2@@", "smartctl: /dev/sda: Permission denied",
    "@@dcimsum end 0 q7f2@@", "",
  ].join("\n");
  raw.run(g, "ssh", ssh2, now - 6 * HOUR + 6000, gzipSync(probe));
  const redfish = JSON.stringify({ "@odata.id": "/redfish/v1/Systems/1", Manufacturer: "Supermicro", Model: "SYS-421GE-TNRT", SerialNumber: "SN100074", PowerState: "On", Status: { Health: "Warning", State: "Enabled" }, ProcessorSummary: { Count: 2, Model: "Intel(R) Xeon(R) Platinum 8480+" }, MemorySummary: { TotalSystemMemoryGiB: 2048 } }, null, 2);
  raw.run(g, "redfish", bmc2, now - 4 * MIN, gzipSync(redfish));

  // cn013: its board was swapped, and the new one says another serial and hostname.
  const d1 = runAt(drifted.id, "ssh", now - 6 * HOUR + 9000, 3500, "ok", doneJob);
  for (const [k, v] of Object.entries({ "os.hostname": "cn-spare-07", "system.manufacturer": "Dell Inc.", "system.product": "PowerEdge R760", "system.serial": "7Q2K9X3", "os.name": "Rocky Linux 9.4 (Blue Onyx)", "cpu.model": "Intel(R) Xeon(R) Gold 6430", "memory.total_bytes": 549755813888 }))
    fact.run(drifted.id, k, JSON.stringify(v), "ssh", d1, now - 6 * HOUR, now - 6 * HOUR);
  address.run(drifted.id, "eno1", "198.51.100.13", "", "ssh");
  // cn014: answers on another address than the one on record.
  const d2 = runAt(moved.id, "ssh", now - 6 * HOUR + 12000, 3300, "ok", doneJob);
  for (const [k, v] of Object.entries({ "os.hostname": "cn014", "system.manufacturer": "Dell Inc.", "system.product": "PowerEdge R760", "system.serial": "SN100518" }))
    fact.run(moved.id, k, JSON.stringify(v), "ssh", d2, now - 6 * HOUR, now - 6 * HOUR);
  address.run(moved.id, "eno1", "198.51.100.114", "", "ssh");
  address.run(moved.id, "eno2", "192.0.2.114", "", "ssh");
  // cn015: refuses the sign-in, and its BMC does not answer.
  runAt(failed.id, "ssh", now - 6 * HOUR + 15000, 1800, "failed", doneJob, "auth", "ssh: handshake failed: unable to authenticate, attempted methods [none publickey]");
  runAt(failed.id, "redfish", now - 6 * HOUR + 16000, 10000, "failed", doneJob, "unreachable", "dial tcp 192.0.2.15:443: connect: no route to host");
  // gpu003: read without root, so a few values are missing.
  const p1 = runAt(partial.id, "ssh", now - 6 * HOUR + 18000, 3900, "partial", doneJob, "", "", 0);
  for (const [k, v] of Object.entries({ "os.hostname": "gpu003", "system.manufacturer": "Supermicro", "system.product": "SYS-421GE-TNRT", "os.name": "Ubuntu 24.04.1 LTS" }))
    fact.run(partial.id, k, JSON.stringify(v), "ssh", p1, now - 6 * HOUR, now - 6 * HOUR);
  missing.run(partial.id, "system.serial", "needs_root", "ssh", p1);
  const special = [g, drifted.id, moved.id, failed.id, never.id, partial.id];
  // A few more machines of the first rack see its switch, at ports without a cable on record (admin.mjs
  // has one at each eth0).
  for (const [i, n] of ["gpu004", "gpu005", "gpu006"].entries()) neighbor.run(by(n).id, "eth1", "3c:ec:ef:aa:00:01", "sw-a1-tor.hall-a.example.net", `Ethernet${21 + i}`, "", "192.0.2.200", "ssh");
  // The rest of the done job, and the start of the running one.
  for (const d of doneIDs) if (!special.includes(d)) runAt(d, "ssh", now - 6 * HOUR + 20000 + (d % 7) * 1000, 3000 + (d % 5) * 400, "ok", doneJob);
  for (const [i, d] of hallIDs.filter((d) => !special.includes(d)).slice(0, 18).entries()) runAt(d, "redfish", now - 38_000 + i * 2000, 1500 + (d % 4) * 300, i === 5 ? "failed" : "ok", runningJob, i === 5 ? "timeout" : "", i === 5 ? "redfish: GET /redfish/v1/Systems: context deadline exceeded" : "");
  q("INSERT INTO auth_strikes (device_id, credential_id, failures, last_at) VALUES (?, ?, 3, ?)").run(failed.id, ops.id, now - 6 * HOUR + 15000);
  db.exec("COMMIT");
  db.close();

  // Through the API: notes, tags and a recorded hostname, and cables. Each edit makes the server
  // work out the drift of the device from what was written above.
  const put = async (d, changes) => {
    const cur = await api("GET", `/devices/${d.id}`);
    const body = Object.fromEntries(inputFields.map((k) => [k, cur[k]]));
    await api("PUT", `/devices/${d.id}`, { ...body, ...changes }, { "If-Match": `"${cur.version}"` });
  };
  await put(gpu, {
    description: "Training node of the vision group. Fan 3 replaced in November; PSU3 waits for a spare.",
    asset_tag: "AT-20418",
    tags: ["gpu", "h100", "training"],
    recorded_hostname: "gpu002",
  });
  await put(drifted, { recorded_hostname: "cn013", tags: ["cpu", "rocky"] });
  await put(moved, { tags: ["cpu"] });
  await put(partial, { tags: ["gpu", "h100"] });
  // The cables page's pictures plug every server of the first two racks into its switch, some
  // into the ports used here. Those are unplugged first, so that both sets of pictures can be
  // taken in one run.
  const free = async (d, port) => {
    const list = await api("GET", `/cables?device_id=${d.id}&limit=1000`);
    for (const c of list.items) {
      const here = (end) => end.device_id === d.id && end.port === port;
      if (here(c.a) || here(c.b)) await api("DELETE", `/cables/${c.id}`, undefined, { "If-Match": `"${c.version}"` });
    }
  };
  const cable = async (a, ap, b, bp, extra) => {
    await free(a, ap);
    await free(b, bp);
    return api("POST", "/cables", { a: { device_id: a.id, port: ap }, b: { device_id: b.id, port: bp }, kind: "dac", status: "connected", ...extra });
  };
  await cable(gpu, "eth0", tor1, "Ethernet1", { label: "A01-002-0", length_m: 2 });
  await cable(gpu, "eth1", tor1, "Ethernet2", { label: "A01-002-1", length_m: 2 });
  // Not Ethernet3: the cables page opens the cable that is plugged in there.
  await cable(gpu, "eth3", tor1, "Ethernet44", { status: "planned", kind: "fiber", color: "aqua" });
  await cable(gpu, "ib0", tor2, "Ethernet40", { kind: "infiniband", label: "IB-A01-002", length_m: 5 });
  await cable(drifted, "eno1", tor2, "Ethernet13", { label: "A02-013-0", length_m: 3, kind: "copper" });
}

export async function run({ page, base, width, ko, shot }) {
  const go = async (path, ready) => {
    await page.goto(base + path);
    await page.locator("main h1").waitFor();
    if (ready) await page.locator(ready).locator("visible=true").first().waitFor();
  };
  const g = `/devices/${at.gpu}`;
  await go(g, "main table");
  await shot("device-overview", true);
  await go(`${g}/hardware`, "main dl");
  await shot("device-hardware", true);
  await go(`${g}/network`, "main table");
  await shot("device-network", true);
  await go(`${g}/bmc`, "main table");
  await shot("device-bmc", true);
  await go(`${g}/history`, "main table");
  await shot("device-history", true);
  await go(`${g}/raw`, "main pre");
  await shot("device-raw");
  const menu = page.getByRole("button", { name: ko ? "더 보기" : "More", exact: true });
  await menu.click();
  await shot("device-more");
  // The picture is measured further down the page too, which closes the menu.
  if (!(await page.getByRole("menuitem").first().isVisible().catch(() => false))) await menu.click();
  await page.getByRole("menuitem", { name: ko ? "삭제" : "Delete" }).click();
  await page.getByRole("alertdialog").waitFor();
  await shot("device-delete");
  // With its cables left on, the server refuses and says which cables are in the way.
  const dialog = page.getByRole("alertdialog");
  await dialog.locator("input:not([type=checkbox])").last().fill("gpu002");
  await dialog.getByRole("button", { name: ko ? "삭제" : "Delete" }).click();
  await dialog.locator(".dot-bad").first().waitFor();
  await shot("device-delete-blocked");
  await page.keyboard.press("Escape");
  // The pointer would stay on the delete button, lit, in the next pictures.
  await page.mouse.move(1, 1);

  // The states of a device that was never collected, or whose collection failed; then the
  // "collect now" of this server, which does not collect.
  await go(`/devices/${at.failed}/hardware`);
  await shot("device-failed");
  await go(`/devices/${at.failed}`, "main table");
  await page.locator("main .dot-bad").first().waitFor();
  await shot("device-paused");
  await go(`/devices/${at.drifted}`, "main table");
  await shot("device-drifted");
  await go(`/devices/${at.never}`);
  await shot("device-never", true);
  if (width >= 1000) {
    await page.getByRole("button", { name: ko ? "지금 수집" : "Collect now" }).first().click();
    await page.waitForTimeout(400);
    await shot("device-collect-off");
  }
  await go(`/devices/${at.spare}`);
  await page.getByText(ko ? "수집할 주소 없음" : "No address to collect from").waitFor();
  await shot("device-no-address");

  // The switch of the first rack, which nothing is collected from: its ports from its cables and
  // from what the machines plugged into it see.
  await go(`/devices/${at.tor}/network`, "main table");
  await shot("device-switch-ports", true);

  await go("/drift", "main table");
  await shot("drift", true);
  // A cable recorded from a difference, filled in with what LLDP sees; then all the links at once.
  await page.getByRole("button", { name: ko ? "케이블 편집" : "Edit cable" }).locator("visible=true").first().click();
  await page.locator("aside[role=dialog]").waitFor();
  await shot("drift-cable-form");
  await page.keyboard.press("Escape");
  await page.locator("aside[role=dialog]").waitFor({ state: "detached" });
  await page.getByRole("button", { name: ko ? /장비 간 링크 \d+개 등록/ : /^Record \d+ device links?$/ }).click();
  await page.locator("aside[role=dialog] table").waitFor();
  await shot("links-sheet");
  await page.keyboard.press("Escape");
  await go("/drift?kind=cable", "main table");
  await shot("drift-cable");

  await go("/jobs", "main table");
  await shot("jobs");
  await go(`/jobs/${at.doneJob}`, "main table");
  await shot("job-done", true);
  await go(`/jobs/${at.runningJob}`, "main table");
  await shot("job-running", true);
  // The list before any job, as a server that never collected has it.
  const list = (url) => url.pathname === "/api/v1/jobs";
  await page.route(list, (r) => r.fulfill({ json: { items: [], total: 0 } }));
  await go("/jobs");
  await shot("jobs-empty");
  await page.unroute(list);
}
