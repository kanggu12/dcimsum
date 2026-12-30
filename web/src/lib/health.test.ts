import { describe, expect, it } from "vitest";
import { translate } from "../i18n";
import { areas } from "../i18n/areas";
import { allCodes, codes, faultDetail, faultLine, faultName, groups, issueLink, issuePath, ofIssue, portAt, rowAt, siteCodes, tabOf, type Fault } from "./health";

// Words as the pages have them, filled in the same way.
const words = Object.assign({}, ...areas.map((a) => a.en)) as Record<string, string>;
const t = (k: string, v?: Record<string, string | number>) => (words[k] ?? k).replace(/\{(\w+)\}/g, (_, n: string) => String(v?.[n] ?? ""));
const fault = (f: Partial<Fault>): Fault => ({ code: "", subject: "", level: "warning", value: null, unit: "", detail: "", ...f }) as Fault;

describe("faults in words", () => {
  it("has a name and a tab for every kind", () => {
    for (const c of codes) {
      expect(words[`issue.${c}`], c).toBeTruthy();
      // The days of a device are on its first tab, and the versions of its parts with the parts.
      expect(tabOf(c) === "overview", c).toBe(c.startsWith("cluster_") || (c.startsWith("life.") && c !== "life.firmware"));
    }
  });
  it("leads the days of a device to where they are written", () => {
    expect(issuePath(7, fault({ code: "life.warranty_ending", detail: "2027-03-31" }))).toBe("/devices/7#life");
    expect(issuePath(7, fault({ code: "life.end_of_support", subject: "Example EX-1100" }))).toBe("/devices/7#life");
  });
  it("writes a kind it does not know as its code", () => {
    expect(faultName(t, "tape_drive")).toBe("tape drive");
    expect(tabOf("tape_drive")).toBe("overview");
  });
  it("leads to the row of its part", () => {
    const at = (p: string) => p.slice(p.indexOf("#"));
    const fan = issuePath(7, fault({ code: "sensor", subject: "Fan 3/B" }));
    expect(fan).toBe("/devices/7/bmc#sensor/Fan%203%2FB");
    expect(rowAt(at(fan), "bmc.sensors", "name")?.({ name: "Fan 3/B" })).toBe(true);
    expect(rowAt(at(fan), "bmc.sensors", "name")?.({ name: "Fan 3" })).toBe(false);
    expect(rowAt(at(fan), "bmc.psus", "name")).toBeNull();
    expect(issuePath(7, fault({ code: "sensor", subject: "Fan 3" }), { snmp_enabled: true, bmc_address: "" })).toBe("/devices/7/hardware#sensor/Fan%203");
    expect(rowAt(at(issuePath(7, fault({ code: "gpu_link", subject: "GPU 2" }))), "gpu.state", "uuid")?.({ index: 2, uuid: "x" })).toBe(true);
    const gone = rowAt(at(issuePath(7, fault({ code: "gpu_lost", detail: "0000:43:00.0, 0000:91:00.0" }))), "pci.devices", "slot");
    expect(["0000:1b:00.0", "0000:43:00.0", "0000:91:00.0"].map((slot) => gone?.({ slot }))).toEqual([false, true, true]);
    expect(portAt(at(issuePath(7, fault({ code: "link", subject: "eth0" }))))).toBe("eth0");
    // The power supplies stand with the hardware, though the BMC reads them.
    expect(issuePath(7, fault({ code: "psu", subject: "PSU 2" }))).toBe("/devices/7/hardware#psu/PSU%202");
    expect(issuePath(7, fault({ code: "filesystem", subject: "/scratch" }))).toBe("/devices/7/trends#memory");
    expect(issuePath(7, fault({ code: "gpu_lost", value: 2 }))).toBe("/devices/7/hardware");
    expect(issuePath(7, fault({ code: "cluster_node", subject: "hpc" }))).toBe("/devices/7#nodes");
    expect(rowAt("#drive/%E0%A4%A", "storage.smart", "name")).toBeNull();
  });
  it("tells which part and how bad", () => {
    expect(faultDetail(t, "en", fault({ code: "gpu_link", subject: "GPU 2", value: 8, detail: "x16" }))).toEqual({ subject: "GPU 2", text: expect.stringContaining("x8") });
    expect(faultLine(t, "en", fault({ code: "filesystem", subject: "/scratch", value: 93, unit: "percent" }))).toBe(`${words["issue.filesystem"]}: /scratch 93%`);
    expect(faultLine(t, "en", fault({ code: "power_off" }))).toBe(words["issue.power_off"]);
    // The faults of the chain of power name the part, and the one whose failure would put it over.
    expect(faultLine(t, "en", fault({ code: "power.failover_over", subject: "pdu-b", value: 120, unit: "percent", detail: "UPS-A" }))).toBe(`${words["issue.power.failover_over"]}: pdu-b 120% when UPS-A fails`);
    expect(faultLine(t, "en", fault({ code: "power.single_source", subject: "pdu-a", value: 2, detail: "pdu" }))).toBe(`${words["issue.power.single_source"]}: pdu-a all 2 power cables through it`);
    expect(issuePath(7, fault({ code: "power.single_source", subject: "pdu-a" }))).toBe("/devices/7/hardware#feeds");
    // Somebody of some places is not told the name of a part elsewhere, or what it carries.
    expect(faultLine(t, "en", fault({ code: "power.single_source", value: 2, detail: "pdu" }))).toBe(`${words["issue.power.single_source"]}: a part in another place all 2 power cables through it`);
    expect(faultLine(t, "en", fault({ code: "power.failover_over", subject: "pdu-b", unit: "percent" }))).toBe(`${words["issue.power.failover_over"]}: pdu-b when a part in another place fails`);
    expect(faultLine(t, "en", fault({ code: "power.over", subject: "P1", unit: "watts", limit: 100, detail: "panel" }))).toBe(`${words["issue.power.over"]}: P1 with what it feeds in other places`);
    // A server left on one of its two by a dead power supply says which one is dead.
    expect(faultDetail(t, "en", fault({ code: "power.single_source", subject: "pdu-a", value: 2, detail: "pdu PSU 3" })).text).toBe("PSU 3 gives no power, the other 2 cables all through it");
    // A UPS says how long it has left on its battery, and how full that is.
    expect(faultLine(t, "en", fault({ code: "power.on_battery", value: 1080, unit: "seconds" }))).toBe(`${words["issue.power.on_battery"]}: 18 min left`);
    expect(faultLine(t, "en", fault({ code: "power.on_battery" }))).toBe(words["issue.power.on_battery"]);
    expect(faultLine(t, "en", fault({ code: "power.battery_low", detail: "depleted", value: 4, unit: "percent" }))).toBe(`${words["issue.power.battery_low"]}: depleted, 4% charged`);
    expect(faultLine(t, "en", fault({ code: "power.battery_low", detail: "low" }))).toBe(words["issue.power.battery_low"]);
  });
  it("leads to the leak detector and the alarm of a cooling unit", () => {
    const at = (p: string) => p.slice(p.indexOf("#"));
    const leak = issuePath(7, fault({ code: "leak.detected", subject: "Overflow Float Switch", detail: "Reservoir" }));
    expect(leak).toBe("/devices/7/bmc#leak.detected/Overflow%20Float%20Switch");
    expect(rowAt(at(leak), "bmc.leaks", "name")?.({ name: "Overflow Float Switch" })).toBe(true);
    expect(faultLine(t, "en", fault({ code: "leak.detected", subject: "Overflow Float Switch", detail: "Reservoir" }))).toBe(`${words["issue.leak.detected"]}: Overflow Float Switch Reservoir`);
    // The unit's own sensor stands with what it says over SNMP.
    expect(issuePath(7, fault({ code: "leak.detected" }), { snmp_enabled: true, bmc_address: "" })).toBe("/devices/7/hardware");
    const alarm = issuePath(7, fault({ code: "cooling.alarm", subject: "Air filter clogged" }));
    expect(alarm).toBe("/devices/7/hardware#cooling.alarm/Air%20filter%20clogged");
    expect(rowAt(at(alarm), "cooling.alarms", "alarm")?.({ alarm: "Air filter clogged" })).toBe(true);
    expect(rowAt(at(alarm), "bmc.leaks", "name")).toBeNull();
  });
});

// An issue of no device leads to where something is done about it, and says what it is of.
describe("issues of racks, rooms and dcimsum itself", () => {
  const who = (role: string) => ({ role, where: { everywhere: role, rooms: [], teams: [] } }) as unknown as Parameters<typeof issueLink>[1];
  const [admin, viewer] = [who("admin"), who("viewer")];
  const of = (i: object) => ({ device_id: 0, device_name: "", rack_id: null, rack_name: "", room_name: "", subject: "", detail: "", ...i }) as Parameters<typeof issueLink>[0];
  it("lead to their page", () => {
    expect(issueLink(of({ code: "backup.failed" }), admin)).toBe("/settings");
    expect(issueLink(of({ code: "power.over", room_name: "Hall A" }), viewer)).toBe("/power");
    expect(issueLink(of({ code: "rack.power_over", rack_id: 3, rack_name: "A01" }), viewer)).toBe("/racks/3");
    expect(issueLink(of({ code: "power.over", device_id: 5, device_name: "pdu-a", subject: "pdu-a" }), viewer)).toBe("/devices/5/hardware#feeds");
    for (const c of siteCodes) expect(issueLink(of({ code: c }), admin), c).not.toBe("/issues");
    // A page that somebody does not have sent them to the front page without a word.
    for (const c of ["gateway.offline", "secret.old", "netbox.failed", "alert.failed", "backup.failed"]) expect(issueLink(of({ code: c }), viewer), c).toBe("/issues");
  });
  it("are of something", () => {
    expect([of({}), of({ room_name: "Hall A" }), of({ room_name: "Hall A", rack_name: "A01" }), of({ device_name: "cn1", rack_name: "A01" })].map(ofIssue)).toEqual(["dcimsum", "Hall A", "A01", "cn1"]);
  });
  it("have every kind in one group", () => {
    expect(groups.flatMap((g) => g.codes).sort()).toEqual([...allCodes].sort());
  });
  it("say the limit with the reading", () => {
    const t = (k: string, v?: Record<string, string | number>) => translate("ko", k, v);
    expect(faultDetail(t, "ko", { code: "inlet", subject: "", level: "warning", value: 32.1, limit: 32, unit: "celsius", detail: "" }).text).toBe("32.1 °C (한도 32 °C)");
    expect(faultDetail(t, "ko", { code: "cluster.unreachable", subject: "k8s", level: "warning", value: null, unit: "", detail: "auth" }).text).toBe("인증 거부");
    expect(faultDetail(t, "ko", { code: "spare.low", subject: "fan", level: "warning", value: 1, limit: 3, unit: "", detail: "" }).text).toBe("1개 남음, 최소 3개");
  });
});
