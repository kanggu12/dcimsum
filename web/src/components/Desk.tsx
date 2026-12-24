// The desk behind the page's glass. Each part of the app has a picture of its own, all of one
// clay and one light (web/art/desk.py): the overview the round trays, the machines long slabs like
// a rack's units, cables, power and addresses lines that run side by side, the plan sheets of paper
// lying straight to the drawing. The trays are the page's own background (app.css), and are there
// before anyone has signed in; the others lie over them and fade in as their part is opened.
import { useEffect, useState } from "react";
import { useLocation } from "react-router";

const kinds = ["units", "lines", "sheets"] as const;

// By the first part of the address; what is not named keeps the trays.
const deskOf: Record<string, (typeof kinds)[number]> = { devices: "units", racks: "units", drift: "units", monitor: "lines", power: "lines", cables: "lines", ip: "lines", plan: "sheets" };

export function Desk() {
  const { pathname, search } = useLocation();
  const now = deskOf[pathname.split("/")[1] ?? ""];
  // While a plan is edited its sheets step back, so that nothing but the drawing has lines.
  const quiet = now === "sheets" && new URLSearchParams(search).get("edit") === "1";
  // The pictures of the other parts are fetched once the first page has had its turn: fetched
  // only as a part is opened, its desk came after its panes.
  const [rest, setRest] = useState(false);
  useEffect(() => {
    const id = window.setTimeout(() => setRest(true), 1500);
    return () => window.clearTimeout(id);
  }, []);
  return kinds.map((k) => (rest || k === now) && <div key={k} aria-hidden="true" className="desk" data-desk={k} data-on={k === now || undefined} data-quiet={(k === now && quiet) || undefined} />);
}
