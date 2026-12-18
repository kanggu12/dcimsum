// What a rack on the plan is painted by. Each way reads the devices in the rack as the device
// list has them, so the plan needs no API of its own: status, role, power, inlet temperature,
// drift and units used. Colours are the status colours of the app, mixed into the paper, so the
// plan stays quiet where nothing is wrong.
import type { S } from "../../api/client";

export const paints = ["health", "role", "power", "temp", "drift", "fill"] as const;
export type Paint = (typeof paints)[number];

// The worst status first: a rack shows the worst of its devices.
const worstFirst = ["failed", "decommissioning", "offline", "staged", "planned", "active"] as const;
type Status = (typeof worstFirst)[number];

// Inlet temperatures, in degrees Celsius: ASHRAE's recommended range for air-cooled equipment
// ends at 27, and 32 is the top of its allowable class A1.
export const WARM = 27;
export const HOT = 32;

export type RackStats = {
  devices: S["Device"][];
  worst: Status | null;
  failed: number;
  drift: number;
  on: number;
  off: number;
  watts: number | null;
  inlet: number | null;
  // The role whose devices take the most units, and its id; null when no device has a role.
  role: number | null;
};

export function rackStats(devices: S["Device"][]): Map<number, RackStats> {
  const out = new Map<number, RackStats>();
  const units = new Map<number, Map<number, number>>();
  for (const d of devices) {
    if (d.rack_id == null) continue;
    let s = out.get(d.rack_id);
    if (!s) {
      s = { devices: [], worst: null, failed: 0, drift: 0, on: 0, off: 0, watts: null, inlet: null, role: null };
      out.set(d.rack_id, s);
    }
    s.devices.push(d);
    const st = d.status as Status;
    if (s.worst === null || worstFirst.indexOf(st) < worstFirst.indexOf(s.worst)) s.worst = st;
    if (st === "failed") s.failed++;
    if (d.drift_count > 0) s.drift++;
    if (d.observed.power_state === "on") s.on++;
    if (d.observed.power_state === "off") s.off++;
    if (d.observed.power_watts != null) s.watts = (s.watts ?? 0) + d.observed.power_watts;
    if (d.observed.inlet_c != null) s.inlet = Math.max(s.inlet ?? -Infinity, d.observed.inlet_c);
    if (d.role_id != null) {
      const m = units.get(d.rack_id) ?? new Map<number, number>();
      m.set(d.role_id, (m.get(d.role_id) ?? 0) + Math.max(1, d.height_u));
      units.set(d.rack_id, m);
    }
  }
  for (const [rack, m] of units) {
    let best: number | null = null;
    let most = 0;
    for (const [role, n] of m) {
      if (n > most) {
        best = role;
        most = n;
      }
    }
    out.get(rack)!.role = best;
  }
  return out;
}

// A colour mixed into the paper: strong for trouble, light for what is fine.
const tint = (v: string, pct: number) => `color-mix(in oklab, var(${v}) ${pct}%, var(--panel))`;

// Roles without a colour of their own get one of these, in the order of the roles, so the plan
// can still tell them apart. They are muted, and not the status colours.
const spare = ["oklch(0.62 0.09 285)", "oklch(0.64 0.09 200)", "oklch(0.66 0.08 120)", "oklch(0.62 0.1 330)", "oklch(0.66 0.07 60)", "oklch(0.6 0.05 240)"];

export function roleColour(roles: S["DeviceRole"][], id: number): string {
  const i = roles.findIndex((r) => r.id === id);
  const own = roles[i]?.color;
  return own ? own : spare[Math.max(0, i) % spare.length]!;
}

// Look is how one rack is drawn: the fill, whether its outline is dashed (not real yet), the
// legend entry it counts under, a short note under its name, and how much of it a gauge fills.
export type Look = { fill: string; dashed?: boolean; key: string; note?: string; noteTone?: "warn" | "bad"; gauge?: number; gaugeFill?: string };

export function look(paint: Paint, rack: S["Rack"], s: RackStats | undefined, roles: S["DeviceRole"][]): Look {
  const plain = "var(--panel)";
  switch (paint) {
    case "health": {
      const w = s?.worst ?? null;
      // An empty rack shows its own status: a planned rack is the dashed outline of a plan.
      const st = w ?? rack.status;
      const fill = {
        failed: tint("--bad-dot", 42),
        decommissioning: tint("--warn-dot", 38),
        offline: tint("--off-dot", 40),
        staged: tint("--teal-dot", 26),
        planned: plain,
        active: tint("--ok-dot", 18),
      }[st];
      return {
        fill: w === null && rack.status === "active" ? plain : fill,
        dashed: st === "planned",
        key: w === null ? (rack.status === "planned" ? "planned" : "empty") : st,
        note: s && s.failed > 0 ? String(s.failed) : undefined,
        noteTone: "bad",
      };
    }
    case "role": {
      if (!s || s.role === null) return { fill: plain, key: s ? "none" : "empty" };
      return { fill: `color-mix(in oklab, ${roleColour(roles, s.role)} 38%, var(--panel))`, key: `role-${s.role}` };
    }
    case "power": {
      if (!s || s.devices.length === 0) return { fill: plain, key: "empty" };
      const kw = s.watts != null ? s.watts / 1000 : null;
      const note = kw != null ? `${kw < 10 ? kw.toFixed(1) : Math.round(kw)} kW` : undefined;
      if (s.watts != null && rack.power_budget_w && s.watts > rack.power_budget_w) return { fill: tint("--bad-dot", 40), key: "over", note, noteTone: "bad" };
      if (s.on === 0 && s.off === 0) return { fill: plain, key: "unknown", note };
      if (s.off === 0) return { fill: tint("--ok-dot", 24), key: "on", note };
      if (s.on === 0) return { fill: tint("--off-dot", 42), key: "off", note };
      return { fill: tint("--ok-dot", 10), key: "some", note };
    }
    case "temp": {
      if (!s || s.inlet === null) return { fill: plain, key: s?.devices.length ? "unknown" : "empty" };
      const note = `${Math.round(s.inlet)} °C`;
      if (s.inlet > HOT) return { fill: tint("--bad-dot", 40), key: "hot", note, noteTone: "bad" };
      if (s.inlet > WARM) return { fill: tint("--warn-dot", 36), key: "warm", note, noteTone: "warn" };
      return { fill: tint("--ok-dot", 18), key: "ok", note };
    }
    case "drift": {
      if (!s || s.devices.length === 0) return { fill: plain, key: "empty" };
      if (s.drift > 0) return { fill: tint("--warn-dot", 36), key: "drift", note: String(s.drift), noteTone: "warn" };
      return { fill: plain, key: "same" };
    }
    case "fill": {
      const share = rack.height_u > 0 ? Math.min(1, rack.used_u / rack.height_u) : 0;
      const full = share >= 0.9;
      return {
        fill: plain,
        key: rack.used_u === 0 ? "empty" : full ? "full" : "part",
        note: `${Math.round(share * 100)}%`,
        noteTone: full ? "warn" : undefined,
        gauge: share,
        // Amber when nearly full, mixed so the rack's name in light ink still reads on it.
        gaugeFill: full ? tint("--warn-dot", 42) : "color-mix(in oklab, var(--ink-3) 30%, var(--panel))",
      };
    }
  }
}

// LegendRow is one line of the legend: a swatch like the racks it counts, its words and how
// many racks it has.
export type LegendRow = { key: string; label: string; fill: string; dashed?: boolean; gauge?: string; count: number };

// legend lists the entries of a paint in a fixed order, with the racks counted under each;
// entries no rack has are left out, so the legend says only what the plan shows.
export function legend(
  paint: Paint,
  racks: S["Rack"][],
  stats: Map<number, RackStats>,
  roles: S["DeviceRole"][],
  t: (k: string, v?: Record<string, string | number>) => string,
): LegendRow[] {
  const counts = new Map<string, number>();
  for (const r of racks) {
    const k = look(paint, r, stats.get(r.id), roles).key;
    counts.set(k, (counts.get(k) ?? 0) + 1);
  }
  const plain = "var(--panel)";
  let rows: Omit<LegendRow, "count">[] = [];
  switch (paint) {
    case "health":
      rows = [
        { key: "failed", label: t("status.failed"), fill: tint("--bad-dot", 42) },
        { key: "decommissioning", label: t("status.decommissioning"), fill: tint("--warn-dot", 38) },
        { key: "offline", label: t("status.offline"), fill: tint("--off-dot", 40) },
        { key: "staged", label: t("status.staged"), fill: tint("--teal-dot", 26) },
        { key: "planned", label: t("status.planned"), fill: plain, dashed: true },
        { key: "active", label: t("status.active"), fill: tint("--ok-dot", 18) },
        { key: "empty", label: t("plan.paint.empty"), fill: plain },
      ];
      break;
    case "role":
      rows = [
        ...roles.map((r) => ({ key: `role-${r.id}`, label: r.name, fill: `color-mix(in oklab, ${roleColour(roles, r.id)} 38%, var(--panel))` })),
        { key: "none", label: t("plan.paint.no_role"), fill: plain },
        { key: "empty", label: t("plan.paint.empty"), fill: plain },
      ];
      break;
    case "power":
      rows = [
        { key: "over", label: t("plan.paint.over"), fill: tint("--bad-dot", 40) },
        { key: "on", label: t("plan.paint.on"), fill: tint("--ok-dot", 24) },
        { key: "some", label: t("plan.paint.some_off"), fill: tint("--ok-dot", 10) },
        { key: "off", label: t("plan.paint.off"), fill: tint("--off-dot", 42) },
        { key: "unknown", label: t("plan.paint.no_reading"), fill: plain },
        { key: "empty", label: t("plan.paint.empty"), fill: plain },
      ];
      break;
    case "temp":
      rows = [
        { key: "hot", label: t("plan.paint.hot", { n: HOT }), fill: tint("--bad-dot", 40) },
        { key: "warm", label: t("plan.paint.warm", { from: WARM, to: HOT }), fill: tint("--warn-dot", 36) },
        { key: "ok", label: t("plan.paint.cool", { n: WARM }), fill: tint("--ok-dot", 18) },
        { key: "unknown", label: t("plan.paint.no_reading"), fill: plain },
        { key: "empty", label: t("plan.paint.empty"), fill: plain },
      ];
      break;
    case "drift":
      rows = [
        { key: "drift", label: t("plan.paint.differs"), fill: tint("--warn-dot", 36) },
        { key: "same", label: t("plan.paint.same"), fill: plain },
        { key: "empty", label: t("plan.paint.empty"), fill: plain },
      ];
      break;
    case "fill":
      rows = [
        { key: "full", label: t("plan.paint.full"), fill: plain, gauge: tint("--warn-dot", 55) },
        { key: "part", label: t("plan.paint.part"), fill: plain, gauge: "color-mix(in oklab, var(--ink-3) 30%, var(--panel))" },
        { key: "empty", label: t("plan.paint.empty"), fill: plain },
      ];
      break;
  }
  return rows.map((r) => ({ ...r, count: counts.get(r.key) ?? 0 })).filter((r) => r.count > 0);
}
