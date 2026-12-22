import { expect, test } from "vitest";
import common from "../i18n/areas/common";
import jobs from "../i18n/areas/jobs";
import work from "../i18n/areas/work";
import { main, more } from "./Header";

test("the work at the racks is in the bar, and what the server did is in the menu beside it", () => {
  // Who came to plan an install pressed "Jobs" in the bar and found a list of collections; the work
  // orders were in the menu, among the users and the settings.
  expect(main.map((i) => i.to)).toContain("/work");
  expect(main.map((i) => i.to)).not.toContain("/jobs");
  expect(more.map((i) => i.to)).toContain("/jobs");
});

test("a page is headed as the menu calls it", () => {
  for (const l of ["en", "ko"] as const) {
    expect((jobs[l] as Record<string, string>)["jobs.title"]).toBe((common[l] as Record<string, string>)["nav.jobs"]);
    expect((work[l] as Record<string, string>)["work.title"]).toBe((work[l] as Record<string, string>)["nav.work"]);
  }
});
