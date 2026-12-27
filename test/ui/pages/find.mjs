// Finding machines on the network. The server here sends nothing to any network (--no-collect),
// so what a look found is made up, in the shape the server gives, and the browser gets it in
// place of the real answers.

// side is the find of one address, as the server writes it.
let next = 1;
const side = (kind, address, extra = {}) => ({
  id: next++,
  side: kind,
  address,
  port: kind === "ssh" ? 22 : 443,
  name: "",
  banner: kind === "ssh" ? "SSH-2.0-OpenSSH_9.6" : "",
  redfish: kind === "bmc" ? "1.17.0" : "",
  ipmi: kind === "bmc",
  key_type: kind === "ssh" ? "ssh-ed25519" : "",
  fingerprint: kind === "ssh" ? "SHA256:mXb1nq0Wm0dZt6uUyJ0oJ6kq3mV8b2xQe4sRr1cT7aA" : "9c:41:f0:7e:22:5b:aa:13:c8:6d:0f:94:3e:b7:51:28:e6:0a:7d:c2:19:88:f3:4b:65:d0:ae:17:9f:02:7c:3d",
  subject: kind === "bmc" ? "CN=bmc" : "",
  sign_in: "ok",
  sign_in_detail: "",
  manufacturer: "",
  model: "",
  serial: "",
  uuid: "",
  hostname: "",
  os: kind === "ssh" ? "Rocky Linux 9.4" : "",
  macs: [],
  ...extra,
});

// found makes the machines of the pictures: servers with both sides told, some with one, one on
// record, one that moved, and one that shares its serial.
function found(devices) {
  next = 1;
  const list = [];
  const add = (ssh, bmc, m) =>
    list.push({ ssh, bmc, also: [], name: "", hostname: "", manufacturer: "", model: "", serial: "", state: "new", device: null, by: "", changes: [], twins: [], ...m });
  for (let i = 1; i <= 24; i++) {
    const who = { manufacturer: "Dell Inc.", model: "PowerEdge R760", serial: `EX7${String(4100 + i * 13)}` };
    const hostname = `cn${String(200 + i)}.example.net`;
    const macs = [`02:00:5e:10:00:${i.toString(16).padStart(2, "0")}`];
    const more = { ...who, uuid: `4c4c4544-0031-4a10-8054-b${String(1000 + i)}4e3733`, hostname, macs };
    const ssh = side("ssh", `203.0.113.${10 + i}`, more);
    const bmc = side("bmc", `203.0.113.${110 + i}`, { ...more, hostname: "", macs: [`02:00:5e:20:00:${i.toString(16).padStart(2, "0")}`] });
    if (i === 3) Object.assign(ssh, { sign_in: "refused", sign_in_detail: "ssh: unable to authenticate", hostname: "", macs: [], os: "", manufacturer: "", model: "", serial: "", uuid: "" });
    if (i === 3) add(ssh, null, { name: ssh.address });
    else if (i === 5) add(null, bmc, { name: bmc.address, ...who });
    else if (i === 7) add(ssh, bmc, { name: hostname, hostname, ...who, state: "recorded", device: devices[0], by: "serial" });
    else if (i === 8) add(ssh, bmc, { name: hostname, hostname, ...who, state: "moved", device: devices[1], by: "serial", changes: [{ field: "host_ip", from: "198.51.100.212", to: ssh.address, in_use: null }] });
    else if (i === 9) add(ssh, bmc, { name: hostname, hostname, ...who, state: "moved", device: devices[2], by: "serial", changes: [{ field: "bmc_address", from: "", to: bmc.address, in_use: null }] });
    else if (i === 12) add(ssh, null, { name: hostname, hostname, ...who, serial: "0123456789", twins: [devices[3]] });
    else add(ssh, bmc, { name: hostname, hostname, ...who, also: i === 2 ? ["203.0.113.212"] : [] });
  }
  return list;
}

const scanOf = (extra) => ({
  id: 4,
  job_id: 812,
  targets: "203.0.113.0/24",
  ssh: true,
  ssh_port: 22,
  bmc: true,
  access_path_id: null,
  ssh_credential_id: null,
  bmc_credential_id: null,
  addresses: 254,
  unresolved: [],
  state: "done",
  actor: "admin",
  created_at: new Date(Date.now() - 9 * 60000).toISOString(),
  finished_at: new Date(Date.now() - 8 * 60000).toISOString(),
  done: 254,
  error: "",
  access_path_name: "",
  ssh_credential_name: "node password",
  bmc_credential_name: "BMC operator",
  ...extra,
});

export async function run({ page, base, ko, width, shot }) {
  const say = (en, k) => (ko ? k : en);
  // Four devices of the made-up data centre, as the ones on record.
  const items = (await (await page.request.get(base + "/api/v1/devices?limit=4&kind=server")).json()).items;
  const machines = found(items.map((d) => ({ entity: "device", id: d.id, name: d.name })));
  let report = { scan: null, machines: [], waiting: 0 };
  await page.route(/\/api\/v1\/scan$/, (route) => {
    if (route.request().method() === "GET") return route.fulfill({ json: report });
    const bad = /nonsense/.test(route.request().postData() ?? "");
    if (bad) return route.fulfill({ status: 422, contentType: "application/problem+json", json: { title: "Unprocessable Entity", status: 422, code: "validation", detail: "", fields: [{ field: "targets", code: "bad_target", message: "nonsense/99 is not a network" }] } });
    route.fulfill({ json: { addresses: 254, scan: null } });
  });
  // The add sheet's list, as a dry run answers it: numbered or by hostname, two in the way.
  await page.route(/\/api\/v1\/scan\/add$/, (route) => {
    const body = JSON.parse(route.request().postData());
    let at = body.naming.start ?? 31;
    const rows = body.items.map((it, i) => {
      const m = machines.find((x) => (x.ssh?.id ?? 0) === it.ssh && (x.bmc?.id ?? 0) === it.bmc);
      const name =
        it.name ||
        (body.naming.from === "number" ? `${body.naming.prefix}${String(at++).padStart(body.naming.digits, "0")}` : m.hostname.split(".")[0] || (m.ssh ?? m.bmc).address);
      const problems = [];
      if (i === 1) problems.push({ code: "name_taken", field: "name", message: "", device: { entity: "device", id: 1, name } });
      if (i === 4) problems.push({ code: "address_taken", field: "host_ip", message: "", device: { entity: "device", id: 2, name: items[0].name } });
      return {
        ...it,
        name,
        problems,
        // What the library has of the model the machine said.
        ...((m.ssh ?? m.bmc).model ? { manufacturer: "Dell", model: "PowerEdge R760", height_u: 2, weight_kg: 25.1 } : { height_u: null, weight_kg: null }),
        device_id: null,
        ssh_credential: m.ssh ? (m.ssh.sign_in === "ok" ? { id: 1, name: "node password", from: "rule" } : null) : null,
        bmc_credential: m.bmc ? { id: 2, name: "BMC operator", from: "scan" } : null,
      };
    });
    route.fulfill({ json: { items: rows, added: 0, unconfirmed: 0, job_id: null } });
  });

  // The credentials a scan can sign in with; one without its secret is not offered.
  const credential = (id, name, kind, username, has_secret = true) => ({ id, name, kind, username, has_secret, uses: 1, version: 1, created_at: "2026-01-01T00:00:00Z", updated_at: "2026-01-01T00:00:00Z" });
  await page.route(/\/api\/v1\/credentials$/, (route) =>
    route.fulfill({ json: { items: [credential(1, "node password", "ssh_password", "dcimsum"), credential(2, "BMC operator", "bmc", "operator"), credential(3, "old key", "ssh_key", "root", false)] } }),
  );

  await page.goto(base + "/devices/find");
  await page.getByText(say("Devices that respond are listed here.", "응답한 장비가 여기에 표시됩니다.")).waitFor();
  await page.getByLabel(say("Targets", "검색 대상"), { exact: true }).fill("203.0.113.0/24, nonsense/99");
  await page.locator("form .error-text").waitFor();
  await shot("find-first");

  // At work: some found, the rest to come.
  report = { scan: scanOf({ state: "running", done: 97, finished_at: null, ssh_credential_id: 1, bmc_credential_id: 2 }), machines: machines.slice(0, 5).map((m) => ({ ...m, pending: true })), waiting: 2 };
  await page.goto(base + "/devices/find");
  await page.locator("table tbody tr").nth(4).waitFor();
  await shot("find-running");

  // Done, with the machines ticked that can be added or put right.
  report = { scan: scanOf({ unresolved: ["web07"], ssh_credential_id: 1, bmc_credential_id: 2 }), machines, waiting: 0 };
  await page.goto(base + "/devices/find");
  await page.locator("table tbody tr").nth(20).waitFor();
  await shot("find-done");
  await page.locator("thead input[type=checkbox]").check();
  await shot("find-ticked");
  await page.getByRole("button", { name: say("Update 2 addresses", "주소 2개 변경") }).click();
  await page.getByRole("alertdialog").waitFor();
  await shot("find-fix");
  await page.keyboard.press("Escape");
  await page.getByRole("button", { name: /^Add \d+ devices$|^장비 \d+대 추가$/ }).click();
  await page.locator("aside table input").first().waitFor();
  await shot("find-add");
  if (width < 1000) await page.locator("aside table").scrollIntoViewIfNeeded();
  await page.getByRole("radio", { name: say("Prefix and number", "접두어와 번호") }).click();
  await page.waitForTimeout(500);
  await shot("find-add-number");
  await page.keyboard.press("Escape");
  // The other naming is a change, which is asked about.
  await page.getByRole("alertdialog").getByRole("button", { name: say("Leave", "나가기"), exact: true }).click();
  await page.locator("table tbody tr").nth(1).locator("button").click();
  await page.getByRole("dialog").waitFor();
  await shot("find-machine");
  await page.keyboard.press("Escape");

  // Nothing there, and one that was cut off.
  report = { scan: scanOf({ ssh_credential_name: "", bmc_credential_name: "" }), machines: [], waiting: 0 };
  await page.goto(base + "/devices/find");
  await page.getByText(say("None of the 254 addresses responded.", "주소 254개에서 응답한 장비가 없습니다.")).waitFor();
  await shot("find-none");
  report = { scan: scanOf({ state: "interrupted", done: 64, ssh_credential_name: "", bmc_credential_name: "" }), machines: machines.slice(0, 3), waiting: 0 };
  await page.goto(base + "/devices/find");
  await page.locator("table tbody tr").nth(2).waitFor();
  await shot("find-cut");
  // The scan as a job: what was asked and how it ended, and the way to what it found.
  const job = { id: 812, kind: "scan", state: "done", actor: "admin", total: 254, done: 254, failed: 0, created_at: report.scan.created_at, started_at: report.scan.created_at, finished_at: report.scan.finished_at };
  await page.route(/\/api\/v1\/jobs\/812$/, (route) =>
    route.fulfill({ json: { ...job, params: { targets: "203.0.113.0/24" }, summary: { machines: 24, new: 21, found: 45, ssh: 23, bmc: 22, signed_in: 44, refused: 1, held: 0 } } }),
  );
  await page.goto(base + "/jobs/812");
  await page.getByRole("link", { name: say("Devices found", "찾은 장비") }).waitFor();
  await shot("find-job");
  await page.unroute(/\/api\/v1\/jobs\/812$/);

  // The way there from a list with no device yet.
  await page.route(/\/api\/v1\/devices\?/, (route) => route.fulfill({ json: { items: [], total: 0 } }));
  await page.goto(base + "/devices");
  await page.getByRole("link", { name: say("Discover devices", "네트워크에서 장비 찾기") }).waitFor();
  await shot("find-empty-list");
  await page.unroute(/\/api\/v1\/devices\?/);
  await page.unroute(/\/api\/v1\/credentials$/);
  await page.unroute(/\/api\/v1\/scan$/);
  await page.unroute(/\/api\/v1\/scan\/add$/);
}
