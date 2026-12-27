// The pages that look after the installation: cables, addresses, access, the audit log, users,
// settings and your own account, with their sheets, confirmations and refusals.
//
// Host keys, BMC certificates and LLDP findings come from collection, which these pictures do
// not run, so those three lists are answered in the browser with made-up entries in the
// documentation ranges. Everything else is real data put in through the API.
import { createHash, generateKeyPairSync } from "node:crypto";

// What seed made, for run to find again: both run in the same process.
const made = { devices: {}, prefixes: {}, users: {} };

export async function seed({ api, ids }) {
  const list = await api("GET", "/devices?limit=1000&sort=name");
  for (const d of list.items) made.devices[d.name] = d;
  const dev = (name) => made.devices[name].id;

  // Cables: each server of the first two racks to its top-of-rack switch, and the two switches
  // to each other.
  const names = Object.keys(made.devices);
  const inRack = (rack) => names.filter((n) => made.devices[n].rack_id === rack && made.devices[n].kind === "server").sort();
  const kinds = ["dac", "dac", "copper", "aoc"];
  const colors = ["#2f6fb3", "#2f6fb3", "#d6a21c", "#9a4fb5"];
  for (const [ri, rack] of ids.racks.slice(0, 2).entries()) {
    const sw = `sw-a${ri + 1}-tor`;
    for (const [i, n] of inRack(rack).entries()) {
      await api("POST", "/cables", {
        a: { device_id: dev(n), port: "eth0" },
        b: { device_id: dev(sw), port: `Ethernet${i + 1}` },
        kind: kinds[i % kinds.length],
        color: colors[i % colors.length],
        length_m: i % 3 === 0 ? 3 : 2,
        label: `A0${ri + 1}-${String(i + 1).padStart(2, "0")}`,
        status: i === 7 ? "planned" : i === 9 ? "decommissioning" : "connected",
      });
    }
  }
  for (const port of ["Ethernet49", "Ethernet50"]) {
    await api("POST", "/cables", {
      a: { device_id: dev("sw-a1-tor"), port },
      b: { device_id: dev("sw-a2-tor"), port },
      kind: "fiber",
      color: "aqua",
      length_m: 5,
      label: `UP-${port.slice(-2)}`,
      status: "connected",
    });
  }

  // Networks, and reservations in them: one keeps an address for a device while another device
  // has it, which is a conflict.
  made.prefixes.bmc = await api("POST", "/prefixes", { cidr: "192.0.2.0/24", name: "BMC", vlan: 10, site_id: ids.site });
  made.prefixes.hosts = await api("POST", "/prefixes", {
    cidr: "198.51.100.0/24", name: "Hosts", vlan: 20, vlan_name: "hosts", site_id: ids.site,
    gateway: "198.51.100.1", dhcp_start: "198.51.100.200", dhcp_end: "198.51.100.230", dns: ["192.0.2.53", "2001:db8:20::53"],
  });
  made.prefixes.storage = await api("POST", "/prefixes", { cidr: "203.0.113.0/24", name: "Storage", vlan: 30, site_id: ids.site });
  await api("POST", "/prefixes", { cidr: "2001:db8:20::/64", name: "Hosts v6", vlan: 20 });
  await api("POST", "/reservations", { address: "192.0.2.250", name: "Spare switch", description: "For the next row" });
  await api("POST", "/reservations", { address: "198.51.100.5", name: "Next GPU node", device_id: dev("spare-1") });
  await api("POST", "/reservations", { address: "198.51.100.240", name: "Uplink", device_id: dev("sw-a1-tor") });
  await api("POST", "/reservations", { address: "198.51.100.210", name: "Printer" });
  // One in a network nobody recorded: listed under the networks.
  await api("POST", "/reservations", { address: "10.40.0.9", name: "Old console server" });

  // Credentials of each kind, rules that hand them out, and two paths through jump hosts.
  const key = generateKeyPairSync("ed25519", { privateKeyEncoding: { format: "pem", type: "pkcs8" }, publicKeyEncoding: { format: "pem", type: "spki" } }).privateKey;
  const root = await api("POST", "/credentials", { name: "root on compute", kind: "ssh_password", username: "root", secret: "made-up-password-1", sudo: "none" });
  const ops = await api("POST", "/credentials", { name: "ops key", kind: "ssh_key", username: "ops", secret: key, sudo: "nopasswd" });
  const bmc = await api("POST", "/credentials", { name: "BMC admin", kind: "bmc", username: "ADMIN", secret: "made-up-password-2" });
  const snmp = await api("POST", "/credentials", { name: "switch community", kind: "snmp_v2c", secret: "made-up-community" });
  await api("POST", "/credentials", { name: "monitoring v3", kind: "snmp_v3", username: "monitor" });
  await api("POST", "/credential-rules", { purpose: "ssh", match: "all", credential_id: root.id, priority: 0 });
  await api("POST", "/credential-rules", { purpose: "ssh", match: "role", value: String(ids.roles.GPU), credential_id: ops.id, priority: 10 });
  await api("POST", "/credential-rules", { purpose: "ssh", match: "name_glob", value: "cn0[0-4]*", credential_id: ops.id, priority: 5 });
  await api("POST", "/credential-rules", { purpose: "bmc", match: "all", credential_id: bmc.id, priority: 0 });
  await api("POST", "/credential-rules", { purpose: "snmp", match: "tag", value: "tor", credential_id: snmp.id, priority: 0 });
  await api("POST", "/access-paths", { name: "Through the bastion", hops: [{ host: "192.0.2.240", port: 22, credential_id: ops.id }] });
  await api("POST", "/access-paths", {
    name: "Lab behind two hosts",
    hops: [
      { host: "192.0.2.240", port: 22, credential_id: ops.id },
      { host: "198.51.100.250", port: 2222, credential_id: root.id },
    ],
  });

  // People: an operator, a viewer who reads in Korean, and an account turned off.
  made.users.riley = await api("POST", "/users", { username: "riley", display_name: "Riley Operator", password: "made-up-password-3", role: "operator" });
  await api("POST", "/users", { username: "sam", display_name: "Sam Viewer", password: "made-up-password-4", role: "viewer", locale: "ko" });
  const casey = await api("POST", "/users", { username: "casey", display_name: "Casey Contractor", password: "made-up-password-5", role: "viewer" });
  await api("PUT", `/users/${casey.id}`, { display_name: casey.display_name, role: "viewer", disabled: true }, { "If-Match": `"${casey.version}"` });

  // Tokens of the admin: two that work and one revoked.
  await api("POST", "/tokens", { name: "Nightly export", scope: "viewer", expires_days: 90 });
  await api("POST", "/tokens", { name: "Grafana", scope: "operator" });
  const old = await api("POST", "/tokens", { name: "Old script", scope: "admin", expires_days: 30 });
  await api("DELETE", `/tokens/${old.token.id}`);

  // One setting changed from its default, besides the name and zone the first run set.
  const st = await api("GET", "/settings");
  await api("PUT", "/settings", { values: { "collect.ssh_interval_min": 60 } }, { "If-Match": `"${st.version}"` });

  // Two backups made by hand; the daily one is not due on a new installation.
  await api("POST", "/backups");
  await api("POST", "/backups");
}

// Made-up keys and findings, as collection would report them.
const fp = (s) => "SHA256:" + createHash("sha256").update(s).digest("base64").replace(/=+$/, "");
const ago = (h) => new Date(Date.now() - h * 3600_000).toISOString();
function hostKeys() {
  const items = [];
  for (let i = 2; i < 12; i++) {
    const changed = i === 4 || i === 9;
    // The last two are the same private address behind two different jump hosts.
    const behind = i >= 10;
    items.push({
      id: i,
      via: behind ? `203.0.113.${i - 9}:22` : "",
      address: behind ? "10.20.0.5" : `198.51.100.${i}`,
      port: 22,
      key_type: i % 3 ? "ssh-ed25519" : "ecdsa-sha2-nistp256",
      fingerprint: fp(`host ${i}`),
      first_seen_at: ago(24 * 40 + i),
      last_seen_at: ago(changed ? 30 : 2),
      state: changed ? "changed" : "trusted",
      offered_fingerprint: changed ? fp(`host ${i} again`) : null,
      offered_at: changed ? ago(i === 4 ? 3 : 26) : null,
    });
  }
  return { items, total: items.length };
}
function tlsPins() {
  const items = [];
  for (let i = 2; i < 8; i++) {
    const changed = i === 6;
    items.push({
      id: i,
      via: "",
      address: `192.0.2.${i}`,
      port: 443,
      fingerprint: fp(`bmc ${i}`),
      subject: `CN=bmc-${i}, O=Supermicro`,
      first_seen_at: ago(24 * 40 + i),
      last_seen_at: ago(changed ? 6 : 1),
      state: changed ? "changed" : "trusted",
      offered_fingerprint: changed ? fp(`bmc ${i} again`) : null,
      offered_subject: changed ? `CN=bmc-${i}, O=Supermicro` : null,
      offered_at: changed ? ago(5) : null,
    });
  }
  return { items, total: items.length };
}
function drift() {
  const sw = made.devices["sw-a1-tor"];
  const items = [
    { device_id: sw.id, device_name: sw.name, kind: "cable", field: "Ethernet3", recorded: "gpu010 eth0", observed: "gpu014 eth0", since: ago(20) },
    { device_id: sw.id, device_name: sw.name, kind: "neighbor", field: "Ethernet40", recorded: "", observed: "cn077 eth1", since: ago(20) },
  ];
  // The cable page asks for the cable kind only, and the server filters.
  const cables = items.filter((x) => x.kind === "cable");
  return { items: cables, total: 1, all: { items: items.length, devices: 1, kinds: { identity: 0, hostname: 0, address: 0, cable: 1, neighbor: 1 } } };
}
// hall is the cabling of a room of 8 racks of 16 servers, each rack with its switch under two
// spines: more devices than the seeded rooms hold, so that its racks start closed.
function hall() {
  const devices = [];
  const cables = [];
  const add = (name, kind, rack, u) => devices.push({ id: devices.length + 1, name, kind, status: "active", room_name: "Hall A", rack_name: rack, rack_id: rack ? Number(rack.slice(1)) : null, position_u: u }) && devices.length;
  const cable = (kind, a, ap, b, bp, more = {}) => cables.push({ id: cables.length + 1, kind, status: "connected", a: { device_id: a, port: ap }, b: { device_id: b, port: bp }, ...more });
  const spines = ["spine1", "spine2"].map((n, i) => add(n, "switch", "A01", 40 - i));
  for (let r = 1; r <= 8; r++) {
    const rack = `A0${r}`;
    const leaf = add(`leaf-a0${r}`, "switch", rack, 42);
    for (const [i, s] of spines.entries()) cable("fiber", s, `Ethernet${r}`, leaf, `Ethernet${49 + i}`);
    for (let i = 1; i <= 16; i++) {
      const cn = add(`cn${String((r - 1) * 16 + i).padStart(3, "0")}`, "server", rack, i * 2);
      const at = r === 3 && i === 5 ? { differs: "leaf-a03 Ethernet6" } : r === 8 ? { status: "planned" } : {};
      cable("dac", leaf, `Ethernet${i}`, cn, "eth0", at);
    }
  }
  return { devices, cables };
}
const json = (body) => (route) => route.fulfill({ status: 200, contentType: "application/json", body: JSON.stringify(body) });

// The session's CSRF token, for the few changes made behind the page's back.
async function csrf(page, base) {
  return (await (await page.request.get(base + "/api/v1/auth/me")).json()).csrf;
}

export async function run({ page, base, width, ko, shot }) {
  const wide = width >= 1000;
  const h1 = () => page.locator("main h1").waitFor();
  const rows = () => page.locator("main table tbody tr").first().waitFor();
  const sheet = page.getByRole("dialog");
  const dialog = page.getByRole("alertdialog");
  const L = (en, k) => (ko ? k : en);

  // Cables, with one that LLDP sees going elsewhere.
  await page.route(/\/api\/v1\/drift(\?.*)?$/, json(drift()));
  await page.goto(base + "/cables");
  await rows();
  await shot("cables");
  if (wide) {
    await page.locator("main table tbody tr", { hasText: "A01-03" }).click();
    await sheet.waitFor();
    await shot("cables-edit");
    await page.keyboard.press("Escape");
    await page.goto(base + "/cables?kind=fiber");
    await rows();
    await shot("cables-fiber");
  }
  await page.unroute(/\/api\/v1\/drift(\?.*)?$/);

  // The diagram: the seeded room with every device drawn, one of its switches picked; then a hall
  // whose racks are closed, with one opened.
  const map = /\/api\/v1\/cables\/map(\?.*)?$/;
  const box = (name) => page.locator("main button[aria-pressed]", { hasText: name }).first();
  await page.mouse.move(0, 0);
  await page.goto(base + "/cables/map");
  await box("sw-a1-tor").waitFor();
  await shot("cables-map");
  await box("sw-a1-tor").click();
  await page.getByRole("region", { name: L("Cables", "케이블") }).waitFor();
  await page.mouse.move(0, 0);
  await shot("cables-map-picked");
  await page.route(map, json(hall()));
  await page.goto(base + "/cables/map");
  await box("leaf-a03").waitFor();
  await shot("cables-map-hall");
  await page.getByRole("button", { name: L("Open rack A03", "랙 A03 펼치기") }).click();
  await box("leaf-a03").click();
  await page.mouse.move(0, 0);
  await shot("cables-map-hall-open");
  await page.unroute(map);

  // Addresses: the networks, one network's addresses with a conflict, and a reservation.
  await page.goto(base + "/ip");
  await rows();
  await shot("ip");
  await page.goto(base + `/ip/${made.prefixes.hosts.id}`);
  await rows();
  await shot("ip-prefix");
  if (wide) {
    await page.getByRole("button", { name: L("Reserve address", "주소 예약") }).click();
    await sheet.waitFor();
    await shot("ip-reserve");
    await page.keyboard.press("Escape");
    await page.getByRole("button", { name: L("Edit network", "네트워크 편집") }).click();
    await sheet.waitFor();
    await shot("ip-edit-wiring");
    await page.keyboard.press("Escape");
    await page.goto(base + `/ip/${made.prefixes.storage.id}`);
    await h1();
    await shot("ip-prefix-empty");
    await page.getByRole("button", { name: L("Edit network", "네트워크 편집") }).click();
    await sheet.waitFor();
    await shot("ip-edit");
    await page.keyboard.press("Escape");
  }

  // Access: credentials, rules, paths and keys.
  await page.goto(base + "/access/credentials");
  await rows();
  await shot("access-credentials");
  // The same with two credentials the devices refuse, which only collection can bring about.
  const onto = (id, name, names) => names.map((n, i) => ({ credential_id: id, name, device_id: made.devices[n].id, device_name: n, failures: 3, last_at: ago(5 + i) }));
  const servers = Object.keys(made.devices).filter((n) => made.devices[n].kind === "server").sort();
  const refused = [...onto(1, "root on compute", servers.slice(0, 14)), ...onto(3, "BMC admin", servers.slice(20, 22))];
  await page.route(/\/api\/v1\/credentials\/paused$/, json({ items: refused, total: refused.length }));
  await page.goto(base + "/access/credentials");
  await rows();
  await page.getByRole("region", { name: L("Paused credentials", "사용이 중단된 자격증명") }).waitFor();
  await shot("access-paused");
  await page.unroute(/\/api\/v1\/credentials\/paused$/);
  if (wide) {
    await page.locator("main table tbody tr", { hasText: "ops key" }).click();
    await sheet.waitFor();
    await shot("access-credential-edit");
    await page.keyboard.press("Escape");
    // A credential that rules and paths still use cannot go: the refusal says which.
    await page.locator("main table tbody tr", { hasText: "root on compute" }).click();
    await sheet.waitFor();
    await sheet.getByRole("button", { name: L("Delete", "삭제") }).click();
    await dialog.getByRole("textbox").fill("root on compute");
    await dialog.getByRole("button", { name: L("Delete", "삭제") }).click();
    await dialog.getByRole("alert").waitFor();
    await shot("access-credential-in-use");
    // Refused, the dialog has nothing to press again: Cancel reads Close.
    await dialog.getByRole("button", { name: L("Close", "닫기") }).click();
    await page.keyboard.press("Escape");
  }
  await page.goto(base + "/access/rules");
  await rows();
  await shot("access-rules");
  await page.locator("main table tbody tr", { hasText: "cn0[0-4]*" }).click();
  await sheet.waitFor();
  await sheet.getByText(L("Will use this credential", "이 자격증명을 사용할 장비")).waitFor();
  // The preview is under the fields: on a phone it is scrolled to.
  await sheet.getByRole("heading", { name: L("Matching devices", "적용 대상 장비") }).scrollIntoViewIfNeeded();
  await shot("access-rule-edit");
  if (wide) {
    await page.keyboard.press("Escape");
  }
  await page.goto(base + "/access/paths");
  await rows();
  await shot("access-paths");
  if (wide) {
    await page.locator("main table tbody tr", { hasText: "Lab behind two hosts" }).click();
    await sheet.waitFor();
    await shot("access-path-edit");
    await page.keyboard.press("Escape");
  }
  await page.route(/\/api\/v1\/host-keys(\?.*)?$/, json(hostKeys()));
  await page.route(/\/api\/v1\/tls-pins(\?.*)?$/, json(tlsPins()));
  await page.goto(base + "/access/keys");
  await rows();
  await shot("access-keys", true);
  if (wide) {
    await page.getByRole("button", { name: L("Trust new key", "새 키 신뢰") }).first().click();
    await dialog.waitFor();
    await shot("access-keys-accept");
    await page.keyboard.press("Escape");
  }
  await page.unroute(/\/api\/v1\/host-keys(\?.*)?$/);
  await page.unroute(/\/api\/v1\/tls-pins(\?.*)?$/);

  // The audit log, and one entry's changes.
  await page.goto(base + "/audit");
  await rows();
  await shot("audit");
  // Narrowed to what was done, with a word to find.
  await page.goto(base + "/audit?action=create&q=ri");
  await page.locator("main table").waitFor();
  await page.waitForTimeout(400);
  await shot("audit-find");
  if (wide) {
    // The first run's steps, each named by its step, and the rooms' records, where a saved plan
    // is named by its room with how many things moved (after the first round's plan scenes).
    await page.goto(base + "/audit?entity=settings");
    await rows();
    await shot("audit-settings");
    await page.goto(base + "/audit?entity=room");
    await rows();
    await shot("audit-rooms");
    // A change to a person, with fields before and after.
    // Changes to people only: after many passes the log's first page is all newer entries.
    // The action's cell is clicked, not the middle of the row: on some widths the middle is the
    // link to the person, which goes to their page instead.
    await page.goto(base + "/audit?entity=user");
    await rows();
    const changed = page.getByRole("cell", { name: L("Changed", "변경"), exact: true });
    await page.locator("main table tbody tr", { hasText: "casey" }).filter({ has: changed }).first().locator(changed).click();
    await sheet.waitFor();
    await shot("audit-entry");
    await page.keyboard.press("Escape");
  }

  // Users: the list, your own account refusing to be deleted, and an edit someone else beat.
  await page.goto(base + "/users");
  await rows();
  await shot("users");
  if (wide) {
    await page.getByRole("button", { name: L("Add user", "사용자 추가") }).click();
    await sheet.waitFor();
    await shot("users-add");
    await page.keyboard.press("Escape");
    await page.locator("main table tbody tr", { hasText: "admin" }).first().click();
    await sheet.waitFor();
    await sheet.getByRole("button", { name: L("Delete", "삭제") }).click();
    await dialog.getByRole("textbox").fill("admin");
    await dialog.getByRole("button", { name: L("Delete", "삭제") }).click();
    await dialog.getByRole("alert").waitFor();
    await shot("users-delete-self");
    await dialog.getByRole("button", { name: L("Close", "닫기") }).click();
    await page.keyboard.press("Escape");

    await page.locator("main table tbody tr", { hasText: "riley" }).click();
    await sheet.waitFor();
    await sheet.getByLabel(L("Display name", "표시 이름")).fill("Riley O.");
    // Someone gives the same user another name first.
    const cur = await (await page.request.get(base + `/api/v1/users/${made.users.riley.id}`)).json();
    await page.request.put(base + `/api/v1/users/${cur.id}`, {
      headers: { "X-CSRF-Token": await csrf(page, base), "Content-Type": "application/json", "If-Match": `"${cur.version}"` },
      data: { display_name: `Riley Operator (${Date.now() % 1000})`, role: cur.role, disabled: cur.disabled },
    });
    await sheet.getByRole("button", { name: L("Save", "저장") }).click();
    await dialog.waitFor();
    await shot("users-conflict");
    await dialog.getByRole("button", { name: L("Load the newer version", "새 내용 불러오기") }).click();
  }

  // Settings: the tiles, and the backups.
  await page.goto(base + "/settings");
  await h1();
  await shot("settings");
  // Several servers on one database, one of them gone: the one server of the pictures has a file.
  const now = Date.now();
  const server = (name, more) => ({ id: name, name, address: `http://192.0.2.${name.slice(-1)}1:8740`, version: "0.5.0", started_at: new Date(now - 6e8).toISOString(), seen_at: new Date(now).toISOString(), alive: true, leads: false, self: false, ...more });
  await page.route("**/api/v1/servers", (r) => r.fulfill({ json: { total: 3, items: [server("dcimsum-0", { self: true }), server("dcimsum-1", { leads: true }), server("dcimsum-2", { alive: false, version: "0.4.0", seen_at: new Date(now - 12e5).toISOString() })] } }));
  await page.goto(base + "/settings");
  await page.getByText("dcimsum-1").waitFor();
  await shot("settings-servers", true);
  await page.unroute("**/api/v1/servers");
  // One that the server which answers cannot connect to.
  await page.route("**/api/v1/servers", (r) => r.fulfill({ json: { total: 2, items: [server("dcimsum-0", { self: true }), server("dcimsum-1", { leads: true, unreachable: true })] } }));
  await page.goto(base + "/settings");
  await page.getByText("dcimsum-1").waitFor();
  await shot("settings-servers-away", true);
  await page.unroute("**/api/v1/servers");
  // Their backups in one list, without those of one that does not answer.
  await page.route("**/api/v1/backups", async (r) => {
    const json = await (await r.fetch()).json();
    r.fulfill({ json: { ...json, away: ["dcimsum-2"], items: [0, 1, 2].map((n) => ({ name: `dcimsum-auto-2026120${3 - n}-030000.db`, at: new Date(now - n * 864e5).toISOString(), bytes: 4300800, automatic: true, server: `dcimsum-${n % 2}` })) } });
  });
  await page.goto(base + "/settings/backup");
  await page.getByText("dcimsum-1").first().waitFor();
  await shot("settings-backup-servers");
  await page.unroute("**/api/v1/backups");
  await page.goto(base + "/settings/backup");
  await sheet.waitFor();
  await sheet.getByRole("listitem").first().waitFor();
  await shot("settings-backup");
  await page.keyboard.press("Escape");
  // What the data of a thousand servers takes.
  await page.route("**/api/v1/storage", (r) => {
    const gb = 2 ** 30;
    const kind = (kind, bytes, rows, per_day, keep_days) => ({ kind, bytes, rows, per_day, ...(keep_days && { keep_days, setting: "retention.x_days" }) });
    r.fulfill({ json: { at: new Date(now - 5 * 36e5).toISOString(), bytes: 2.95 * gb, unused: 0.42 * gb, can_compact: true, compacting: false, days: [], per_day: 14.1 * 2 ** 20, disk_bytes: 98 * gb, disk_free: 61 * gb, backups: 7, backup_bytes: 17.3 * gb, days_left: 552,
      kinds: [kind("hours", 1.92 * gb, 7_430_000, 12.6 * 2 ** 20, 180), kind("readings", 0.41 * gb, 4_032_000, 0, 7), kind("runs", 0.09 * gb, 640_000, 40_000, 90), kind("changes", 0.05 * gb, 402_000, 900_000, 365), kind("facts", 0.03 * gb, 240_000, 0), kind("audit", 21_000_000, 58_000, 60_000, 730), kind("photos", 18_000_000, 40, 0), kind("record", 9_000_000, 31_000, 12_000), kind("issues", 2_100_000, 5_200, 4_000, 365), kind("alerts", 900_000, 1_900, 2_100, 90)] } });
  });
  await page.goto(base + "/settings/retention");
  await sheet.getByRole("heading", { name: L("Storage", "저장 공간") }).waitFor();
  await sheet.locator("table").waitFor();
  await shot("settings-retention");
  await sheet.locator("tfoot").scrollIntoViewIfNeeded();
  await shot("settings-retention-storage");
  await page.unroute("**/api/v1/storage");
  await page.keyboard.press("Escape");
  // A value out of range.
  if (wide) {
    await page.goto(base + "/settings/collect");
    await sheet.waitFor();
    await sheet.getByLabel(L("Full SSH collection interval", "SSH 전체 수집 주기")).fill("1");
    await sheet.getByRole("button", { name: L("Save", "저장") }).click();
    await sheet.locator('input[aria-invalid="true"]').waitFor();
    await shot("settings-range");
    await page.keyboard.press("Escape");
    // Leaving with the change typed asks first.
    await dialog.getByRole("button", { name: L("Leave", "나가기") }).click();
    // A long list's combo: the list as wide as its button, the filter a row of the list.
    await page.goto(base + "/settings/install");
    await sheet.waitFor();
    await sheet.getByLabel(L("Time zone", "시간대")).click();
    await page.getByRole("listbox").waitFor();
    await shot("settings-timezone");
    await page.keyboard.press("Escape");
  }

  // Your account and your tokens, with a new token shown the one time it can be.
  await page.goto(base + "/account");
  await h1();
  await shot("account");
  // The API's reference, and one operation of it.
  await page.goto(base + "/account/api");
  await rows();
  await shot("account-api");
  await page.goto(base + "/account/api?op=createCable");
  await page.locator("aside[role=dialog] dl").first().waitFor();
  await shot("account-api-one");
  await page.goto(base + "/account/tokens");
  await rows();
  await shot("account-tokens");
  if (wide) {
    // The token is made in the browser only, so that each picture's list stays the same.
    await page.route(/\/api\/v1\/tokens$/, (route) => {
      if (route.request().method() !== "POST") return route.fallback();
      const body = route.request().postDataJSON();
      const token = { id: 900, user_id: 1, username: "admin", name: body.name, prefix: "q7hx2mfa0c", scope: body.scope, created_at: new Date().toISOString(), last_used_at: null, expires_at: null, revoked_at: null };
      return json({ token, text: "dcs_q7hx2mfa0c_" + createHash("sha256").update(body.name).digest("base64url").slice(0, 43) })(route);
    });
    await page.getByRole("button", { name: L("Create token", "토큰 만들기") }).first().click();
    await sheet.waitFor();
    await sheet.getByLabel(L("Name", "이름")).fill(L("Backup check", "백업 점검"));
    await shot("account-token-make");
    await sheet.getByRole("button", { name: L("Create", "만들기"), exact: true }).click();
    await dialog.waitFor();
    await shot("account-token-reveal");
    await dialog.getByRole("button", { name: L("I have copied it", "복사 완료") }).click();
    await page.unroute(/\/api\/v1\/tokens$/);
  }
}
