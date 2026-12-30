import { renderToStaticMarkup } from "react-dom/server";
import { expect, test } from "vitest";
import { itemOf, statementText, type Rma } from "../../lib/rma";
import { StatementPaper } from "./Statement";

// Each thing that a statement can say, under a word of its own.
const item = {
  ...itemOf({ id: 3, name: "NAME" }),
  device_model: "BOXMODEL", device_serial: "BOXSERIAL", asset_tag: "TAG", place: "PLACE", warranty_ends: "2029-06-30", part: "disk", slot: "SLOT",
  manufacturer: "MAKER", model: "MODEL", part_number: "PARTNO", serial: "SERIAL", firmware: "FIRMWARE", fault: "FAULT", evidence: "EVIDENCE",
};
const rma = { id: 1, vendor: "VENDOR", kind: "advance", case_number: "CASE", rma_number: "NUMBER", contract: "CONTRACT", contact: "OURS", vendor_contact: "THEIRS", ship_to: "SHIPTO", return_to: "RETURNTO", requested_on: null, note: "NOTE" };
const words = ["VENDOR", "CASE", "NUMBER", "CONTRACT", "OURS", "THEIRS", "SHIPTO", "RETURNTO", "NOTE", "2027-01-02", "NAME", "BOXMODEL", "BOXSERIAL", "TAG", "PLACE", "2029-06-30", "SLOT", "MAKER", "MODEL", "PARTNO", "SERIAL", "FIRMWARE", "FAULT", "EVIDENCE"];

test("the paper and its text say the same, for each kind and for a whole device", () => {
  const t = (key: string) => key;
  for (const kind of ["advance", "repair", "onsite", "credit"])
    for (const part of ["disk", "device"]) {
      // What is said of a whole device is that of the part too.
      const whole = part === "device" ? { slot: "", part_number: "", manufacturer: "", model: item.device_model, serial: item.device_serial } : {};
      const r = { ...rma, kind, items: [{ ...item, ...whole, part }] } as unknown as Rma;
      const paper = renderToStaticMarkup(<StatementPaper r={r} t={t} lang="en" today="2027-01-02" />);
      const text = statementText(t, r, "2027-01-02", "en");
      const has = (s: string) => words.filter((w) => new RegExp(`(^|[^A-Z])${w}([^A-Z]|$)`).test(s));
      expect(has(paper), `${kind} of a ${part}`).toEqual(has(text));
      expect(has(text).length).toBeGreaterThan(part === "disk" ? 22 : 17);
    }
});
