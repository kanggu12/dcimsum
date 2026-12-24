// A small NetBox for the flows and the pictures: it answers the lists that internal/importer/netbox.go
// asks for, in the shape NetBox 4.7.7 has them (see internal/importer/testdata/netbox), to one token.
// What it has is in `data`, for a test to change between two runs.
import { createServer } from "node:http";

export const netboxToken = "nbt_k3yForTests.made-up-token-of-a-reader-of-dcim-ipam";

const site = { id: 1, name: "Seoul", slug: "seoul" };
// Whose the second rack is, with all in it.
const tenant = { id: 61, name: "Storage", slug: "storage", description: "Backups and archives" };
const hall = { id: 5, name: "Hall 1", slug: "hall-1" };

// machine is a device of it: a 1U server in a rack of its own list.
export const machine = (id, name, rack, position, more = {}) => ({
  id,
  name,
  device_type: { id: 1, model: "SYS-1029U", slug: "sys-1029u", manufacturer: { id: 1, name: "Supermicro", slug: "supermicro" } },
  role: { id: 1, name: "Compute", slug: "compute" },
  status: { value: "active", label: "Active" },
  site,
  rack: { id: rack, name: `N0${rack}` },
  position,
  face: { value: "front", label: "Front" },
  primary_ip4: { id: 100 + id, address: `198.51.100.${id}/24` },
  primary_ip6: null,
  oob_ip: null,
  serial: `NB-${1000 + id}`,
  asset_tag: null,
  parent_device: null,
  device_bay_count: 0,
  description: "",
  tags: [],
  custom_fields: { cost_center: null },
  ...more,
});

const end = (id, device, port) => [{ object_type: "dcim.interface", object_id: id * 10, object: { id: id * 10, name: port, display: port, device: { id, name: device } } }];

export async function netbox(port = 0) {
  const data = {
    "dcim/sites": [{ ...site, description: "" }],
    "dcim/locations": [{ ...hall, site, parent: null, description: "" }],
    "dcim/racks": [1, 2].map((id) => ({ id, name: `N0${id}`, site, location: hall, status: { value: "active" }, u_height: 42, starting_unit: 1, desc_units: false, description: "", tags: [], tenant: id === 2 ? tenant : null })),
    "tenancy/tenants": [tenant],
    "dcim/device-roles": [{ id: 1, name: "Compute", slug: "compute", color: "607d8b", description: "" }],
    "dcim/device-types": [{ id: 1, slug: "sys-1029u", model: "SYS-1029U", manufacturer: { id: 1, name: "Supermicro" }, u_height: 1, is_full_depth: true }],
    "dcim/devices": [
      machine(11, "nb01", 1, 10, { custom_fields: { cost_center: "CC-4711" } }),
      machine(12, "nb02", 1, 11),
      machine(13, "nb03", 1, 12),
      machine(14, "nb04", 2, 10),
      // One that nobody named cannot be a device here.
      machine(15, null, 2, 11, { serial: "", primary_ip4: null }),
    ],
    // No patch panels: no front or rear ports.
    "dcim/front-ports": [],
    "dcim/rear-ports": [],
    "dcim/cables": [{ id: 31, type: "cat6a", status: { value: "connected" }, a_terminations: end(11, "nb01", "eth0"), b_terminations: end(12, "nb02", "eth0"), label: "N-001", color: "", length: 3, length_unit: { value: "m" }, description: "" }],
    "ipam/prefixes": [{ id: 41, prefix: "198.51.100.0/24", vrf: null, scope_type: "dcim.site", scope: site, vlan: { id: 1, vid: 20, name: "servers" }, description: "" }],
    "ipam/ip-addresses": [],
    "extras/custom-fields": [
      { id: 51, name: "cost_center", label: "Cost center", type: { value: "text", label: "Text" }, description: "", object_types: ["dcim.device"], weight: 100, group_name: "", choice_set: null, status: { value: "active", label: "Active" } },
    ],
    "extras/custom-field-choice-sets": [],
  };
  const answer = { token: netboxToken };
  const server = createServer((req, res) => {
    const say = (status, body) => res.writeHead(status, { "Content-Type": "application/json" }).end(JSON.stringify(body));
    if (req.headers.authorization !== `Bearer ${answer.token}`) return say(403, { detail: "Invalid v2 token" });
    const url = new URL(req.url, "http://x");
    if (url.pathname === "/api/status/") return say(200, { "netbox-version": "4.7.7" });
    const list = data[url.pathname.replace(/^\/api\/|\/$/g, "")];
    if (!list) return res.writeHead(404, { "Content-Type": "text/html" }).end("<!DOCTYPE html><title>Page Not Found | NetBox</title>");
    return say(200, { count: list.length, next: null, previous: null, results: list });
  });
  await new Promise((r) => server.listen(port, "127.0.0.1", r));
  // It does not keep the tests from ending.
  server.unref();
  return { url: `http://127.0.0.1:${server.address().port}`, data, answer, device: (name) => data["dcim/devices"].find((d) => d.name === name), close: () => server.close() };
}
