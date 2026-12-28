// What a rack on the plan is painted by. Each way reads the devices in the rack as the device
// list has them, so the plan needs no API of its own: health, status, role, team, power, weight, inlet
// temperature, drift, units used and what the clusters say of them. A rack stays graphite whatever it is painted by, and says it with a light:
// a strip along its front in the colour at full strength, and its outline too where something is
// wrong. Mixed into the graphite, the status colours went to mud (red to brick, yellow to olive
// and brass), and matched nothing else in the app.
import type { S } from "../../api/client";
import { nodeState, nodeStates, type NodeState } from "../../lib/cluster";
import { toneOf, usualHeat, type Heat } from "../../lib/heat";
import { heatOf, shadeOf } from "../../lib/hues";
import { othersIn, plateOf } from "../../lib/rackfit";
import { kilos } from "../../lib/weight";

export const paints = ["health", "status", "role", "team", "power", "weight", "temp", "drift", "fill", "cluster"] as const;
export type Paint = (typeof paints)[number];

// The worst status first: a rack shows the worst of its devices.
const worstFirst = ["failed", "decommissioning", "offline", "staged", "planned", "active"] as const;
type Status = (typeof worstFirst)[number];

// rackState is the status a rack shows: the worst of its devices, or its own where that is
// trouble and worse. A rack given up as failed was painted active while one device in it was, and
// the legend counted it so, while the room's card showed it in red.
export function rackState(own: string, worst: string | null | undefined): Status {
  const rank = (s: string) => worstFirst.indexOf(s as Status);
  if (!worst) return own as Status;
  return rank(own) <= rank("offline") && rank(own) < rank(worst) ? (own as Status) : (worst as Status);
}

export type RackStats = {
  devices: S["Device"][];
  worst: Status | null;
  failed: number;
  // How many have a critical issue open or are out of order, how many a warning and nothing
  // worse, how many are well, and of those in service how many nothing is known of.
  critical: number;
  warning: number;
  ok: number;
  unknown: number;
  drift: number;
  // How many were read at least once: only those can be as recorded.
  read: number;
  on: number;
  off: number;
  watts: number | null;
  inlet: number | null;
  // What those whose weight is recorded weigh together, and how many others there are.
  kg: number | null;
  unweighed: number;
  // The role whose devices take the most units, and its id; null when no device has a role.
  role: number | null;
  // How many are a node of a cluster, by the state it says they are in.
  nodes: Partial<Record<NodeState, number>>;
};

// rackHealth is how the devices of a rack are doing together: the worst of them. A rack out of
// order is critical itself; one in which nothing is in service says that and not "unknown", as
// nobody expects to hear from it.
export type Health = "critical" | "warning" | "ok" | "unknown" | "idle" | "planned" | "empty";
export function rackHealth(own: string, s: RackStats | undefined): Health {
  if (own === "failed" || (s && s.critical > 0)) return "critical";
  if (!s) return own === "active" ? "empty" : own === "planned" ? "planned" : "idle";
  if (s.warning > 0) return "warning";
  if (s.ok > 0) return "ok";
  if (s.unknown > 0) return "unknown";
  return s.worst === "planned" ? "planned" : "idle";
}

// rackTrouble is what is wrong in a rack, as far as a list of racks says it without their devices:
// the same as rackHealth comes to with them.
export function rackTrouble(r: S["Rack"]): "critical" | "warning" | null {
  // What is open on the rack itself (its check at the rack overdue) counts as the devices' does.
  if (r.status === "failed" || r.worst_status === "failed" || r.worst_health === "critical" || r.own_health === "critical") return "critical";
  return r.worst_health === "warning" || r.own_health === "warning" ? "warning" : null;
}

// racks are those whose PDUs may measure what they draw, which is then their power.
export function rackStats(devices: S["Device"][], racks: S["Rack"][] = []): Map<number, RackStats> {
  const out = new Map<number, RackStats>();
  const units = new Map<number, Map<number, number>>();
  for (const d of devices) {
    if (d.rack_id == null) continue;
    let s = out.get(d.rack_id);
    if (!s) {
      s = { devices: [], worst: null, failed: 0, critical: 0, warning: 0, ok: 0, unknown: 0, drift: 0, read: 0, on: 0, off: 0, watts: null, inlet: null, kg: null, unweighed: 0, role: null, nodes: {} };
      out.set(d.rack_id, s);
    }
    s.devices.push(d);
    const st = d.status as Status;
    if (s.worst === null || worstFirst.indexOf(st) < worstFirst.indexOf(s.worst)) s.worst = st;
    if (st === "failed") s.failed++;
    if (st === "failed" || d.health === "critical") s.critical++;
    else if (d.health === "warning") s.warning++;
    else if (d.health === "ok") s.ok++;
    else if (st === "active") s.unknown++;
    if (d.drift_count > 0) s.drift++;
    const said = nodeState(d.nodes);
    if (said) s.nodes[said] = (s.nodes[said] ?? 0) + 1;
    if (d.observed.last_ssh_at || d.observed.last_bmc_at) s.read++;
    if (d.observed.power_state === "on") s.on++;
    if (d.observed.power_state === "off") s.off++;
    // What a BMC said before it stopped answering is not what is drawn now.
    if (d.observed.power_watts != null) s.watts = (s.watts ?? 0) + d.observed.power_watts;
    if (d.observed.inlet_c != null && !d.observed.power_stale) s.inlet = Math.max(s.inlet ?? -Infinity, d.observed.inlet_c);
    if (d.weight_kg == null) s.unweighed++;
    else s.kg = kilos((s.kg ?? 0) + d.weight_kg);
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
  for (const r of racks) {
    const s = out.get(r.id);
    if (s && r.pdu_power_w != null) s.watts = r.pdu_power_w;
  }
  return out;
}

// lit is a rack's light in one of the app's colours; ring is whether its outline takes the colour
// too, for trouble. What is fine has the strip alone.
const lit = (v: string, ring = false) => ({ mark: `var(${v})`, ring });
// The light of devices that nothing is known of.
const unsaid = { mark: "var(--ink-3)", dashes: true };
// What the second half of a light in two halves is: those that are off.
export const OFF_HALF = "var(--off-dot)";
const some = { ...lit("--fine"), half: true };
// The level of a measure stands at the side of a rack in the colour of what it is: units in clear
// blue, power in gold, weight in steel, air in the colour of its degrees. The part past 90 % of what there is
// to be had is the deeper gold of a warning.
export const FULL = 0.9;

// Roles without a colour of their own get one of these, in the order of the roles, so the plan
// can still tell them apart. They are muted, and not the status colours.
// No violet, magenta, navy or orange among them: an ice blue, a soft gold, a deep ice blue, a rose and a
// leaf green, in an order whose neighbours stay apart for colour-blind eyes too (checked with
// the dataviz palette check, dark and light). The rack's legend names each one in words.
const spare = ["oklch(0.7 0.11 226)", "oklch(0.695 0.112 87)", "oklch(0.51 0.115 240)", "oklch(0.69 0.13 10)", "oklch(0.55 0.12 135)"];

// Kind is what has a colour and a name in the legend: a role, or a team when the racks are painted by whose they are.
export type Kind = Pick<S["DeviceRole"], "id" | "name"> & { color?: string };

export function roleColour(roles: Kind[], id: number): string {
  const i = roles.findIndex((r) => r.id === id);
  const own = roles[i]?.color;
  return own ? own : spare[Math.max(0, i) % spare.length]!;
}

// teamKinds are the teams with the colour of each. A team keeps its colour while others are added: it goes by the order they
// were made in, and not by their names. With more teams than colours two have the same, and the plan writes the short name
// of each beside it.
export function teamKinds(teams: { id: number; name: string }[]): Kind[] {
  const slot = new Map<number, number>();
  for (const { id } of [...teams].sort((a, b) => a.id - b.id)) {
    let at = (id - 1) % spare.length;
    const taken = new Set(slot.values());
    while (taken.has(at) && taken.size < spare.length) at = (at + 1) % spare.length;
    slot.set(id, at);
  }
  return teams.map((x) => ({ id: x.id, name: x.name, color: spare[slot.get(x.id)!] }));
}

// What a paint with a level measures of a rack, and the rack's own limit of it.
const limited = (paint: Paint, rack: S["Rack"], s: RackStats | undefined) =>
  paint === "weight" ? { value: s?.kg ?? null, limit: rack.max_weight_kg || null } : { value: s?.watts ?? null, limit: rack.power_budget_w || null };

// Scale is what the level of a rack's power or weight is of: its own limit when every rack with a
// value has one, or else the most that a rack of the room has. Some racks filled to their limit
// and others to the room's most could not be told apart by eye.
export type Scale = { by: "limit" } | { by: "most"; most: number };
export function scaleOf(paint: Paint, racks: S["Rack"][], stats: Map<number, RackStats>): Scale | null {
  const read = racks.map((r) => limited(paint, r, stats.get(r.id))).filter((x) => x.value !== null);
  if (!read.length) return null;
  if (read.every((x) => x.limit)) return { by: "limit" };
  return { by: "most", most: Math.max(1, ...read.map((x) => x.value!)) };
}

// The level of an inlet temperature runs from the coldest air a room's racks are likely to take in
// to where it is critical, so that a rack two degrees warmer than its row stands out of it from
// across the hall, where its number is too small to be drawn.
export const COLD = 15;
export const topOf = (h: Heat) => Math.max(h.hot, COLD + 10);

// Look is how one rack is drawn: its light (the colour of the strip along its front, and whether
// its outline takes it), whether its outline is dashed (not real yet), the legend entry it counts
// under, a short note under its name, and how high its gauge stands: the units used, the power or
// the temperature. Past FULL the gauge is the gold of a warning, but for a plain one, whose end means
// nothing of the kind.
// A light is in two halves where some of the devices are on and some are off, and a row of dashes
// where there are devices and nothing is known of them: with none at all they looked like a rack
// that stands empty.
export type Look = { mark?: string; half?: boolean; dashes?: boolean; ring?: boolean; dashed?: boolean; key: string; note?: string; noteTone?: "warn" | "bad"; gauge?: number; tint?: string; heat?: boolean; plain?: boolean };

// levels is the share of a rack its gauge fills in the colour of a measure, and the share over it
// in that gold.
export const levels = (l: Look) => ({ base: Math.min(l.gauge ?? 0, l.plain ? 1 : FULL), over: l.plain ? 0 : Math.max(0, (l.gauge ?? 0) - FULL) });

export function look(paint: Paint, rack: S["Rack"], s: RackStats | undefined, roles: Kind[], scale: Scale | null = null, heat: Heat = usualHeat): Look {
  const l = painted(paint, rack, s, roles, scale, heat);
  // A planned rack with nothing to be painted by is the dashed outline of a plan whatever the room
  // is painted by: by power or by role it was drawn like one that stands there empty.
  const bare = ["empty", "unknown", "none"].includes(l.key);
  return bare && paint !== "health" && rackState(rack.status, s?.worst) === "planned" ? { key: "planned", dashed: true, note: l.note } : l;
}

function painted(paint: Paint, rack: S["Rack"], s: RackStats | undefined, roles: Kind[], scale: Scale | null, heat: Heat): Look {
  switch (paint) {
    case "health": {
      const key = rackHealth(rack.status, s);
      const n = s ? s.critical + s.warning : 0;
      return { ...conditionLight[key], dashed: key === "planned", key, note: n > 0 ? String(n) : undefined, noteTone: key === "critical" ? "bad" : "warn" };
    }
    case "status": {
      const w = s?.worst ?? null;
      // An empty rack shows its own status: a planned rack is the dashed outline of a plan.
      const st = rackState(rack.status, w);
      return {
        ...(w === null && rack.status === "active" ? {} : statusLight[st]),
        dashed: st === "planned",
        // Counted as it is drawn: an empty rack out of order has the red outline of "failed".
        key: w === null && rack.status === "active" ? "empty" : st,
        note: s && s.failed > 0 ? String(s.failed) : undefined,
        noteTone: "bad",
      };
    }
    case "role": {
      if (!s) return { key: "empty" };
      if (s.role === null) return { ...unsaid, key: "none" };
      return { mark: roleColour(roles, s.role), key: `role-${s.role}` };
    }
    case "team":
      // The rack's own, also of one with nothing in it.
      return rack.team ? { mark: roleColour(roles, rack.team.id), key: `team-${rack.team.id}`, note: roles.length > spare.length ? rack.team.mark : undefined } : { ...unsaid, key: "none" };
    case "power":
    case "weight": {
      if (!s || s.devices.length === 0) return { key: "empty" };
      const { value, limit } = limited(paint, rack, s);
      const note = value === null ? undefined : paint === "weight" ? kgNote(value) : kwNote(value);
      const full = scale?.by === "limit" ? limit : scale?.most;
      const level = value !== null && full ? { gauge: Math.min(1, value / full), tint: paint === "weight" ? "var(--steel)" : "var(--watt)", plain: scale?.by === "most" } : {};
      if (value !== null && limit && value > limit) return { ...lit("--bad-dot", true), ...level, key: "over", note, noteTone: "bad" };
      if (paint === "weight") {
        if (value === null) return { ...unsaid, key: "unknown" };
        // Half a light where the sum is of a part of the devices alone.
        return s.unweighed > 0 ? { ...some, ...level, key: "some", note } : { ...lit("--fine"), ...level, key: "weighed", note };
      }
      if (s.on === 0 && s.off === 0) return { ...unsaid, ...level, key: "unknown", note };
      if (s.off === 0) return { ...lit("--fine"), ...level, key: "on", note };
      if (s.on === 0) return { ...lit("--off-dot", true), ...level, key: "off", note };
      return { ...some, ...level, key: "some", note };
    }
    case "temp": {
      if (!s) return { key: "empty" };
      if (s.inlet === null) return { ...unsaid, key: "unknown" };
      const note = `${degrees(s.inlet, heat)} °C`;
      // At least a sliver of it: an inlet at 15 degrees has a reading, as one without has not.
      const level = { gauge: Math.min(1, Math.max(0.04, (s.inlet - COLD) / (topOf(heat) - COLD))), tint: heatOf(s.inlet, { low: COLD, ...heat }).css, heat: true, plain: true };
      const tone = toneOf(s.inlet, heat);
      if (tone === "bad") return { ...lit("--bad-dot", true), ...level, key: "hot", note, noteTone: "bad" };
      if (tone === "warn") return { ...lit("--warn-dot", true), ...level, key: "warm", note, noteTone: "warn" };
      return { ...lit("--fine"), ...level, key: "ok", note };
    }
    case "drift": {
      if (!s || s.devices.length === 0) return { key: "empty" };
      if (s.drift > 0) return { ...lit("--warn-dot", true), key: "drift", note: String(s.drift), noteTone: "warn" };
      if (s.read === 0) return { ...unsaid, key: "unknown" };
      return { ...lit("--fine"), key: "same" };
    }
    case "cluster": {
      // The worst state a node of the rack is in, and how many are in it where that is one to look at.
      const state = nodeStates.find((x) => s?.nodes[x]);
      if (!state) return { key: "none" };
      const note = state === "ready" || state === "unknown" ? undefined : String(s!.nodes[state]);
      return { ...nodeLights[state], key: state, note, noteTone: state === "down" ? "bad" : state === "firing" ? "warn" : undefined };
    }
    case "fill": {
      const share = rack.height_u > 0 ? Math.min(1, rack.used_u / rack.height_u) : 0;
      const full = share >= FULL;
      return {
        key: rack.used_u === 0 ? "empty" : full ? "full" : "part",
        note: `${Math.round(share * 100)}%`,
        noteTone: full ? "warn" : undefined,
        gauge: share,
        tint: "var(--room)",
      };
    }
  }
}

// What is written on a rack of its power and of its weight.
const kwNote = (w: number) => `${w < 10_000 ? (w / 1000).toFixed(1) : Math.round(w / 1000)} kW`;
const kgNote = (kg: number) => `${kg < 10 ? (Math.round(kg * 10) / 10).toFixed(1) : Math.round(kg)} kg`;

// The lights of the statuses, trouble outlined.
export const statusLight: Record<string, { mark?: string; ring?: boolean }> = {
  failed: lit("--bad-dot", true),
  decommissioning: lit("--warn-dot", true),
  offline: lit("--off-dot", true),
  staged: lit("--teal-dot"),
  planned: {},
  active: lit("--fine"),
};
// The lights of how the devices in a rack are doing. What is not in service has the grey of what
// is off.
export const conditionLight: Record<Health, { mark?: string; ring?: boolean }> = {
  critical: lit("--bad-dot", true),
  warning: lit("--warn-dot", true),
  ok: lit("--fine"),
  unknown: unsaid,
  idle: lit("--off-dot"),
  planned: {},
  empty: {},
};

// The lights of what the clusters say of their nodes. One that was set aside is no fault: its light is
// a plain white, and no outline takes it.
const nodeLights: Record<NodeState, { mark?: string; ring?: boolean; dashes?: boolean }> = {
  down: lit("--bad-dot", true),
  firing: lit("--warn-dot", true),
  drained: lit("--ink-2"),
  unknown: unsaid,
  ready: lit("--fine"),
};

// LegendRow is one line of the legend: a swatch like the racks it counts (its light, dashed for
// a plan, or the gauge's level), its words and how many racks it has. devices is of one without a rack: how many devices.
export type LegendRow = { key: string; label: string; mark?: string; half?: boolean; dashes?: boolean; ring?: boolean; dashed?: boolean; gauge?: number; tint?: string; count: number; devices?: number };

// legend lists the entries of a paint in a fixed order, with the racks counted under each;
// entries no rack has are left out, so the legend says only what the plan shows.
export function legend(
  paint: Paint,
  racks: S["Rack"][],
  stats: Map<number, RackStats>,
  roles: Kind[],
  t: (k: string, v?: Record<string, string | number>) => string,
  heat: Heat = usualHeat,
): LegendRow[] {
  const counts = new Map<string, number>();
  for (const r of racks) {
    const k = look(paint, r, stats.get(r.id), roles, null, heat).key;
    counts.set(k, (counts.get(k) ?? 0) + 1);
  }
  let rows: Omit<LegendRow, "count">[] = [];
  switch (paint) {
    case "health":
      rows = [
        ...(["critical", "warning", "ok", "unknown"] as const).map((k) => ({ key: k, label: t(`health.${k}`), ...conditionLight[k] })),
        { key: "idle", label: t("plan.paint.idle"), ...conditionLight.idle },
        { key: "planned", label: t("status.planned"), dashed: true },
        { key: "empty", label: t("plan.paint.empty") },
      ];
      break;
    case "status":
      rows = [
        { key: "failed", label: t("status.failed"), ...statusLight.failed },
        { key: "decommissioning", label: t("status.decommissioning"), ...statusLight.decommissioning },
        { key: "offline", label: t("status.offline"), ...statusLight.offline },
        { key: "staged", label: t("status.staged"), ...statusLight.staged },
        { key: "planned", label: t("status.planned"), dashed: true },
        { key: "active", label: t("status.active"), ...statusLight.active },
        { key: "empty", label: t("plan.paint.empty") },
      ];
      break;
    case "role":
      rows = [
        ...roles.map((r) => ({ key: `role-${r.id}`, label: r.name, mark: roleColour(roles, r.id) })),
        { key: "none", label: t("plan.paint.no_role"), ...unsaid },
        { key: "empty", label: t("plan.paint.empty") },
      ];
      break;
    case "team":
      rows = [...roles.map((r) => ({ key: `team-${r.id}`, label: r.name, mark: roleColour(roles, r.id) })), { key: "none", label: t("teams.none"), ...unsaid }, { key: "empty", label: t("plan.paint.empty") }];
      break;
    case "power":
      rows = [
        { key: "over", label: t("plan.paint.over"), ...lit("--bad-dot", true) },
        { key: "on", label: t("plan.paint.on"), ...lit("--fine") },
        { key: "some", label: t("plan.paint.some_off"), ...some },
        { key: "off", label: t("plan.paint.off"), ...lit("--off-dot", true) },
        { key: "unknown", label: t("plan.paint.no_reading"), ...unsaid },
        { key: "empty", label: t("plan.paint.empty") },
      ];
      break;
    case "weight":
      rows = [
        { key: "over", label: t("plan.paint.over_weight"), ...lit("--bad-dot", true) },
        { key: "weighed", label: t("plan.paint.weighed"), ...lit("--fine") },
        { key: "some", label: t("plan.paint.some_unweighed"), ...some },
        { key: "unknown", label: t("plan.paint.unweighed"), ...unsaid },
        { key: "empty", label: t("plan.paint.empty") },
      ];
      break;
    case "temp":
      rows = [
        { key: "hot", label: t("plan.paint.hot", { n: heat.hot }), ...lit("--bad-dot", true) },
        { key: "warm", label: t("plan.paint.warm", { from: heat.warm, to: heat.hot }), ...lit("--warn-dot", true) },
        { key: "ok", label: t("plan.paint.cool", { n: heat.warm }), ...lit("--fine") },
        { key: "unknown", label: t("plan.paint.no_reading"), ...unsaid },
        { key: "empty", label: t("plan.paint.empty") },
      ];
      break;
    case "drift":
      rows = [
        { key: "drift", label: t("plan.paint.differs"), ...lit("--warn-dot", true) },
        { key: "same", label: t("plan.paint.same"), ...lit("--fine") },
        { key: "unknown", label: t("plan.paint.no_reading"), ...unsaid },
        { key: "empty", label: t("plan.paint.empty") },
      ];
      break;
    case "cluster":
      rows = [...nodeStates.map((k) => ({ key: k, label: t(`node.state.${k}`), ...nodeLights[k] })), { key: "none", label: t("plan.paint.no_node") }];
      break;
    case "fill":
      rows = [
        { key: "full", label: t("plan.paint.full"), gauge: 1, tint: "var(--room)" },
        { key: "part", label: t("plan.paint.part"), gauge: 0.5, tint: "var(--room)" },
        { key: "empty", label: t("plan.paint.empty") },
      ];
      break;
  }
  // A team without a rack in the room has devices in those of others, and they have its colour as well.
  const theirs = new Map<string, number>();
  if (paint === "team") for (const r of racks) for (const d of stats.get(r.id)?.devices ?? []) if (d.team && !counts.has(`team-${d.team.id}`)) theirs.set(`team-${d.team.id}`, (theirs.get(`team-${d.team.id}`) ?? 0) + 1);
  if (paint !== "health" && paint !== "status") rows.splice(-1, 0, { key: "planned", label: t("status.planned"), dashed: true });
  return rows.map((r) => ({ ...r, count: counts.get(r.key) ?? 0, devices: theirs.get(r.key) })).filter((r) => r.count > 0 || r.devices);
}

// Slat is a device in its rack as the 3D view stands it: where it is, as shares of the rack's
// height and of its width from the left of the face that is looked at, and its colour. One that is
// seen from the other side of the rack is behind.
export type Slat = { id: number; name: string; says?: string; lo: number; hi: number; x: number; w: number; css: string; behind: boolean };

// deviceTint is the colour of one device by what the racks are painted by. What is fine is quiet,
// so that what is not stands out of a row of racks; what nothing is known of is grey.
export function deviceTint(paint: Paint, d: S["Device"], roles: Kind[], most: number, heat: Heat = usualHeat): string {
  const o = d.observed;
  const grey = "var(--off-dot)";
  switch (paint) {
    case "health":
      if (d.status === "failed" || d.health === "critical") return "var(--bad-dot)";
      if (d.health === "warning") return "var(--warn-dot)";
      // As the server counts it, whatever the device is recorded as: one colour here and on the wall.
      return d.health === "ok" ? "var(--fine)" : grey;
    case "status":
      return statusLight[d.status]?.mark ?? grey;
    case "role":
      return d.role_id != null ? roleColour(roles, d.role_id) : grey;
    case "team":
      return d.team ? roleColour(roles, d.team.id) : grey;
    case "power":
      if ((o.power_state === "off" && !o.power_stale) || o.power_watts == null) return grey;
      return shadeOf("watt", o.power_watts / Math.max(1, d.height_u) / Math.max(1, most)).css;
    case "weight":
      return d.weight_kg == null || most <= 0 ? grey : shadeOf("steel", d.weight_kg / Math.max(1, d.height_u) / most).css;
    case "temp":
      return o.inlet_c == null || o.power_stale ? grey : heatOf(o.inlet_c, { low: COLD, ...heat }).css;
    case "drift":
      return d.drift_count > 0 ? "var(--warn-dot)" : o.last_ssh_at || o.last_bmc_at ? "var(--fine)" : grey;
    case "cluster": {
      const state = nodeState(d.nodes);
      // What is no node is dimmer than any of them, as the paint says nothing of it.
      return !state ? "var(--line-2)" : state === "unknown" ? grey : nodeLights[state].mark!;
    }
    case "fill":
      return "var(--room)";
  }
}

// degrees writes a temperature whole, or, where rounding would carry it over a limit it is not
// over, with the digit that says so: "28 °C" stood in the colour of one under 28. Rounded down
// then, as is done in internal/plandraw.
export function degrees(v: number, heat: Heat): string {
  const whole = Math.round(v);
  return [heat.warm, heat.hot].some((l) => l !== undefined && v >= l !== whole >= l) ? (Math.floor(v * 10) / 10).toFixed(1) : String(whole);
}

// ownShare is what is written at the end of a machine's slat close by: its own part of what the
// racks are painted by.
function ownShare(paint: Paint, d: S["Device"], heat: Heat): string | undefined {
  const o = d.observed;
  if (paint === "weight") return d.weight_kg == null ? undefined : kgNote(d.weight_kg);
  if (paint === "power") return o.power_watts != null ? `${Math.round(o.power_watts)} W` : undefined;
  if (o.power_stale) return undefined;
  return paint === "temp" && o.inlet_c != null ? `${degrees(o.inlet_c, heat)} °C` : undefined;
}

// slatsOf is the devices of a rack on its front and on its rear. most is the most watts that a
// device of the room draws for each of its units, or the most kilograms it has for each. taken are the units of
// devices of others, which who is signed in does not see: not free, and of no colour that says something.
export function slatsOf(paint: Paint, height: number, devices: S["Device"][], roles: Kind[], most: number, heat: Heat = usualHeat, taken: S["Rack"]["taken"] = []): { front: Slat[]; rear: Slat[] } {
  const out: { front: Slat[]; rear: Slat[] } = { front: [], rear: [] };
  for (const d of othersIn(taken))
    for (const face of ["front", "rear"] as const) {
      const p = plateOf(d, face, height);
      if (p) out[face].push({ id: d.id, name: d.name, lo: (p.bottom - 1) / height, hi: Math.min(1, p.top / height), x: p.x, w: p.w, css: "var(--line-2)", behind: !p.mounted });
    }
  for (const d of devices) {
    if (d.position_u == null || d.height_u < 1) continue;
    const css = deviceTint(paint, d, roles, most, heat);
    const says = ownShare(paint, d, heat);
    for (const face of ["front", "rear"] as const) {
      const p = plateOf(d, face, height);
      if (p) out[face].push({ id: d.id, name: d.name, says, lo: (p.bottom - 1) / height, hi: Math.min(1, p.top / height), x: p.x, w: p.w, css, behind: !p.mounted });
    }
  }
  return out;
}

// densest is the most watts a device of these draws for each unit it takes, or the most kilograms it
// has for each when racks are painted by weight.
export const densest = (paint: Paint, devices: readonly S["Device"][]): number =>
  devices.reduce((most, d) => {
    const v = paint === "weight" ? d.weight_kg : d.observed.power_watts;
    return v != null && d.height_u > 0 ? Math.max(most, v / d.height_u) : most;
  }, 0);
