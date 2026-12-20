import { describe, expect, test } from "vitest";
import { currentView, filtersOf, viewPath, type View } from "./views";

const view = (id: number, query: string, page: View["page"] = "devices") => ({ id, page, query, name: `v${id}`, user_id: 1, owner: "Admin", shared: false, version: 1, created_at: "", updated_at: "" }) as View;

describe("saved views", () => {
  test("the same filters are the same text", () => {
    expect(filtersOf("?kind=server&q=gpu%200&offset=50&view=3")).toBe("kind=server&q=gpu+0");
    expect(filtersOf("q=gpu+0&kind=server&sort=name&status=")).toBe("kind=server&q=gpu+0");
    // The server writes ~ and * in other ways than the browser.
    expect(filtersOf("q=a%2Ab~")).toBe(filtersOf("q=a*b%7E"));
    expect(filtersOf("sort=name&offset=50")).toBe("");
  });
  test("the view an address shows", () => {
    const all = [view(1, "kind=server"), view(2, "health=critical&kind=server")];
    expect(currentView(all, "kind=server").view?.id).toBe(1);
    expect(currentView(all, "kind=server&health=critical&offset=50")).toMatchObject({ view: { id: 2 }, changed: false });
    expect(currentView(all, "kind=switch").view).toBeUndefined();
    // Opened as one, and changed since: it stays that one, also when it now equals another.
    expect(currentView(all, "kind=server&view=2")).toMatchObject({ view: { id: 2 }, changed: true });
    expect(currentView(all, "kind=server&health=critical&view=2")).toMatchObject({ view: { id: 2 }, changed: false });
    // One that is gone, or is somebody else's, is an address like any other.
    expect(currentView(all, "kind=server&view=9").view?.id).toBe(1);
    // With nothing filtered it is the whole list.
    expect(currentView(all, "view=2")).toEqual({ changed: false, filters: "" });
    expect(viewPath(all[1]!)).toBe("/devices?health=critical&kind=server&view=2");
  });
});
