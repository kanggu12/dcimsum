import { describe, expect, it } from "vitest";
import spec from "../../../api/openapi.json?raw";
import { curl, example, fieldsOf, limits, operationsOf, search, typeText, type Doc } from "./apidoc";

// The description as it is checked in, which a test of the server keeps current.
const doc = JSON.parse(spec) as Doc;
const ops = operationsOf(doc);
const op = (id: string) => {
  const o = ops.find((x) => x.id === id);
  if (!o) throw new Error(`no operation ${id}`);
  return o;
};

describe("operationsOf", () => {
  it("has every operation with a subject and a summary", () => {
    expect(ops.length).toBe(Object.values(doc.paths).reduce((n, m) => n + Object.keys(m).length, 0));
    expect(ops.filter((o) => !o.tag || !o.summary || !o.status)).toEqual([]);
  });
  it("takes the role out of the description", () => {
    expect(op("listAudit").role).toBe("operator");
    expect(op("listAudit").description).not.toContain("Needs the");
    expect(op("listDevices").description).toBe("");
    // The only ones without a role are those that work without signing in.
    expect(ops.filter((o) => !o.role).map((o) => o.id).sort()).toEqual(["finishOpenID", "finishSAML", "getHealth", "getInfo", "getSAMLMetadata", "getSetup", "linkGateway", "login", "readCalendar", "setupAdmin", "startOpenID", "startSAML", "takeSAML"]);
  });
});

describe("search", () => {
  it("finds every word in the path, the method or the summary", () => {
    expect(search(ops, "post devices").map((o) => o.id)).toContain("createDevice");
    expect(search(ops, "post devices").every((o) => o.method === "POST")).toBe(true);
    expect(search(ops, "no such thing")).toEqual([]);
    expect(search(ops, " ")).toHaveLength(ops.length);
  });
});

describe("fieldsOf", () => {
  it("lists what a body takes", () => {
    const f = fieldsOf(doc, op("createDevice").body);
    expect(f.find((x) => x.name === "name")).toMatchObject({ type: "string", required: true });
    expect(f.find((x) => x.name === "face")).toMatchObject({ limits: "front, rear", def: "front", required: false });
    expect(f.find((x) => x.name === "host_ip")?.type).toBe("ip | null");
  });
  it("names a field inside a list by its whole path", () => {
    const names = fieldsOf(doc, op("listDuplicates").answer).map((x) => x.name);
    expect(names).toContain("total");
    expect(names).toContain("items[].value");
    expect(names).toContain("items[].devices[].name");
  });
  it("stops in a schema that holds itself", () => {
    const self: Doc = { paths: {}, components: { schemas: { Node: { type: "object", properties: { next: { $ref: "#/components/schemas/Node" } } } } } };
    expect(fieldsOf(self, { $ref: "#/components/schemas/Node" }).map((x) => x.name)).toEqual(["next", "next.next", "next.next.next"]);
  });
});

describe("typeText and limits", () => {
  it("says a type and its bounds", () => {
    expect(typeText(doc, { type: ["array", "null"], items: { type: "integer" } })).toBe("integer[]");
    expect(typeText(doc, { type: "string", format: "date-time" })).toBe("date-time");
    expect(limits(doc, { type: "integer", minimum: 1, maximum: 5 })).toBe("1 .. 5");
    expect(limits(doc, { type: "string", enum: ["", "on"] })).toBe('"", on');
  });
});

describe("curl", () => {
  it("is one command with the token, the version and a body that has what is required", () => {
    expect(curl(doc, op("listDevices"), "https://x/api/v1")).toBe("curl -H \"Authorization: Bearer $DCIMSUM_TOKEN\" \\\n  'https://x/api/v1/devices'");
    const del = curl(doc, op("deleteDevice"), "https://x/api/v1");
    expect(del).toContain("-X DELETE");
    expect(del).toContain(`-H 'If-Match: "1"'`);
    expect(del).toContain("/devices/1'");
    expect(curl(doc, op("login"), "")).not.toContain("Authorization");
  });
  it("has an example for every operation, whose body is JSON with the required fields", () => {
    for (const o of ops) {
      expect(curl(doc, o, "https://x"), o.id).not.toMatch(/undefined|\{\w+\}'/);
      if (!o.body) continue;
      const body = example(doc, o.body) as Record<string, unknown>;
      const required = fieldsOf(doc, o.body, 1).filter((f) => f.required).map((f) => f.name);
      expect(Object.keys(body), o.id).toEqual(expect.arrayContaining(required));
    }
  });
});
