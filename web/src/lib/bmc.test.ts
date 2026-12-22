import { expect, test } from "vitest";
import { behindHosts, deviceMaker, makerOf, vncPort, webPage } from "./bmc";

test("a BMC's maker is told from what it says, and from the record when it says nothing", () => {
  expect([makerOf("Dell Inc."), makerOf("HPE"), makerOf("Hewlett Packard Enterprise"), makerOf("LENOVO"), makerOf("OpenBMC")]).toEqual(["dell", "hpe", "hpe", "lenovo", "openbmc"]);
  expect([makerOf(undefined, "", "Dell"), makerOf("OpenBMC", "Lenovo"), makerOf("Supermicro"), makerOf("Sharp"), makerOf()]).toEqual(["dell", "openbmc", undefined, undefined, undefined]);
  const d = { observed: { manufacturer: "" }, recorded_manufacturer: "Lenovo" } as Parameters<typeof deviceMaker>[0];
  expect([deviceMaker(d), deviceMaker(d, "OpenBMC")]).toEqual(["lenovo", "openbmc"]);
});

test("VNC is where the maker has it", () => {
  expect([vncPort("dell"), vncPort("hpe"), vncPort(undefined)]).toEqual([5901, 5900, 5900]);
});

test("the BMC's own page, and whether a browser gets there", () => {
  expect(webPage({ bmc_address: "192.0.2.4:623", bmc_protocol: "ipmi" })).toBe("https://192.0.2.4");
  expect(webPage({ bmc_address: "192.0.2.4:8443", bmc_protocol: "redfish" })).toBe("https://192.0.2.4:8443");
  expect(webPage({ bmc_address: "2001:db8::4", bmc_protocol: "auto" })).toBe("https://[2001:db8::4]");
  expect([behindHosts({ bmc_access_path_id: 3 }), behindHosts({ bmc_access_path_id: null })]).toEqual([true, false]);
});
