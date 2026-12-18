import { describe, expect, it } from "vitest";
import { fetchAll } from "./pages";

// server is a list of n things, paged as the API pages it.
function server(n: number) {
  const asked: number[] = [];
  const page = async (offset: number, limit: number) => {
    asked.push(offset);
    const items = Array.from({ length: Math.max(0, Math.min(limit, n - offset)) }, (_, i) => ({ id: offset + i + 1 }));
    return { items, total: n };
  };
  return { page, asked };
}

describe("fetchAll", () => {
  it("reads every page of a hall larger than a page", async () => {
    const s = server(7680);
    const all = await fetchAll(s.page, 5000);
    expect(all.items).toHaveLength(7680);
    expect(all.total).toBe(7680);
    expect(new Set(all.items.map((d) => d.id)).size).toBe(7680);
    expect(s.asked.sort((a, b) => a - b)).toEqual([0, 5000]);
  });

  it("asks once when one page holds everything", async () => {
    const s = server(120);
    expect((await fetchAll(s.page, 5000)).items).toHaveLength(120);
    expect(s.asked).toEqual([0]);
  });

  it("keeps a thing once when the pages overlap", async () => {
    // A device deleted between the two requests moves the second page back by one.
    const page = async (offset: number) => ({ items: offset === 0 ? [{ id: 1 }, { id: 2 }] : [{ id: 2 }, { id: 3 }], total: 4 });
    expect((await fetchAll(page, 2)).items.map((d) => d.id)).toEqual([1, 2, 3]);
  });
});
