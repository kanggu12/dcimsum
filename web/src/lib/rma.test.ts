import { expect, test } from "vitest";
import { loadWords, translate } from "../i18n";
import { faultLine, type Fault } from "./health";
import { endOf, faultOf, forIssue, guess, issueOf, itemOf, modelOf, newRma, repairable, statementText, stepsOf, type Part } from "./rma";

const part = (p: Partial<Part>): Part => ({ kind: "disk", ...p }) as Part;
const t = (key: string) => key;

test("the part of an issue is the one it names, or of its kind the one that is not well", () => {
  const list = [part({ kind: "disk", slot: "sda (Bay 3)", serial: "A1", bad: true }), part({ kind: "disk", slot: "sdb (Bay 4)", serial: "B2" }), part({ kind: "power_supply", slot: "PSU1", serial: "P1" }), part({ kind: "power_supply", slot: "PSU2", serial: "P2", bad: true })];
  expect(guess(list, "drive", "sdb")?.serial).toBe("B2");
  expect(guess(list, "drive", "b2")?.serial).toBe("B2");
  expect(guess(list, "drive", "")?.serial).toBe("A1");
  expect(guess(list, "psu", "PSU2")?.serial).toBe("P2");
  expect(guess(list, "psu", "elsewhere")?.serial).toBe("P2");
  // Nothing of the kind is known to be at fault: nothing is picked for the person.
  expect(guess(list, "dimm", "DIMM_A1")).toBeUndefined();
  expect(guess(list, "filesystem", "/")).toBeUndefined();
  // An issue out of a log is of no kind of part, and of one where it names it.
  expect(guess(list, "kernel.hardware", "sdb")).toBeUndefined();
  const nvme = [...list, part({ kind: "disk", slot: "nvme1n1 (Bay 1)", serial: "N1" })];
  expect(guess(nvme, "kernel.hardware", "nvme1n1")?.serial).toBe("N1");
  expect(guess(nvme, "bmc.log", "PSU 2")?.serial).toBe("P2");
  // A number alone could be that of any of them.
  expect(guess(nvme, "sensor", "3")).toBeUndefined();
  expect(guess(nvme, "kernel.hardware", "")).toBeUndefined();
});

test("an issue has the return that was begun from it, or that is of the part it names", () => {
  const rma = (id: number, item: object) => ({ id, items: [{ device_id: 3, issue_id: null, ...item }] }) as never;
  const open = [rma(1, { part: "power_supply", slot: "PSU2" }), rma(2, { part: "disk", slot: "Bay 3", serial: "A1" }), rma(3, { part: "gpu", slot: "Slot 6", issue_id: 9 })];
  const of = (id: number, code: string, subject: string, device = 3) => forIssue(open, device, { id, code, subject })?.id;
  expect(of(9, "gpu_lost", "")).toBe(3);
  expect(of(5, "psu", "PSU2")).toBe(1);
  expect(of(5, "bmc.log", "PSU 2")).toBe(1);
  expect(of(5, "array", "md0")).toBe(2);
  // The second issue of a disk names it by a word of its slot, and is of the same return.
  const disk = [rma(4, { part: "disk", slot: "nvme1n1 (Bay 1)", serial: "N1" })];
  for (const code of ["drive", "kernel.hardware"]) expect(forIssue(disk, 3, { id: 5, code, subject: "nvme1n1" })?.id).toBe(4);
  expect(forIssue(disk, 3, { id: 5, code: "kernel.hardware", subject: "nvme2n1" })).toBeUndefined();
  expect(forIssue(disk, 3, { id: 5, code: "psu", subject: "1" })).toBeUndefined();
  // Another one of the same kind is not on its way.
  expect(of(5, "psu", "PSU1")).toBeUndefined();
  expect(of(5, "psu", "PSU2", 4)).toBeUndefined();
});

test("only what a maker replaces leads to a return", () => {
  expect(repairable("psu")).toBe(true);
  expect(repairable("gpu_lost")).toBe(true);
  expect(repairable("filesystem")).toBe(false);
  expect(repairable("service")).toBe(false);
});

test("a form is begun from a device, a part of it or an issue", () => {
  expect(newRma({ device: 3 })).toBe("/rma?add=1&device=3");
  expect(newRma({ device: 3, serial: "A/1", issue: 9 })).toBe("/rma?add=1&device=3&serial=A%2F1&issue=9");
});

test("a model that begins with its maker does not say it twice", () => {
  expect(modelOf({ manufacturer: "Example", model: "Example Flash S4" })).toBe("Example Flash S4");
  expect(modelOf({ manufacturer: "Example", model: "S4" })).toBe("Example S4");
  expect(modelOf({ model: "S4" })).toBe("S4");
});

test("the statement as text leaves out what is not known", () => {
  const of = (more: object) => ({ vendor: "Example", kind: "advance", ship_to: "Hall A\nDock 2", return_to: "Dock 9", items: [{ ...itemOf({ id: 3, name: "cn01" }, part({ slot: "Bay 3", serial: "A1", model: "S4" })), fault: "Failed", warranty_ends: "2029-06-30" }], note: "Thank you", ...more }) as never;
  const text = (more: object) => statementText(t, of(more), "2027-01-02", "en");
  expect(text({})).toBe(
    ["rma.doc.vendor: Example", "rma.field.kind: rma.kind.advance", "rma.doc.on: 2027-01-02", "rma.field.ship_to: \nHall A\nDock 2", "rma.field.return_to: Dock 9", "", "[1]", "rma.doc.device: cn01", "devices.col.warranty: 2029-06-30", "rma.doc.part: rma.part.disk Bay 3", "device.model: S4", "device.serial: A1", "rma.field.fault: Failed", "", "Thank you"].join("\n"),
  );
  expect(text({ requested_on: "2026-12-30" })).toContain("rma.doc.on: 2026-12-30");
  // Nothing comes for a credit, and who comes takes the old part along.
  expect(text({ kind: "credit" })).not.toContain("Dock 2");
  expect(text({ kind: "onsite" })).not.toContain("Dock 9");
});

test("what an issue said is said in the language of the paper, and what somebody wrote as they wrote it", async () => {
  await Promise.all([loadWords("en"), loadWords("ko")]);
  const issue: Fault = { code: "psu", subject: "PSU2", level: "critical", value: null, limit: null, unit: "", detail: "failed" };
  const said = (l: "en" | "ko") => faultLine((k, v) => translate(l, k, v), l, issue);
  expect(said("ko")).not.toBe(said("en"));
  // As the server gives it back: what is empty is left out.
  const kept = JSON.parse(JSON.stringify(issueOf(issue)).replace(/,"unit":""/, ""));
  const it = { ...itemOf({ id: 3 }), fault: said("ko"), issue: kept };
  expect(faultOf(it, "en")).toBe(said("en"));
  expect(faultOf(it, "ko")).toBe(said("ko"));
  expect(faultOf({ ...it, fault: "It smells" }, "en")).toBe("It smells");
  expect(faultOf({ ...it, issue: undefined }, "en")).toBe(said("ko"));
});

test("a return ends as its kind does", () => {
  expect((["advance", "repair", "onsite", "credit"] as const).map(endOf)).toEqual(["replaced", "repaired", "replaced", "credited"]);
});

test("every kind begins with the request and ends closed", () => {
  for (const steps of Object.values(stepsOf)) {
    expect(steps[0]).toBe("requested");
    expect(steps.at(-1)).toBe("closed");
  }
});
