// The plan's side panel: docked to the right edge of the window beside the drawing (at the
// bottom on a phone), opaque, as everything read is. Its head holds the save of the plan when
// moves wait to be saved, so the button is always in the same place and never floats over the
// drawing; its body is what is picked: a rack with its numbers and a small elevation, a floor
// object, or several things.
import {
  AlignCenterHorizontal,
  AlignCenterVertical,
  AlignEndHorizontal,
  AlignEndVertical,
  AlignStartHorizontal,
  AlignStartVertical,
  ChevronUp,
  Columns3,
  Copy,
  Lock,
  LockOpen,
  Plus,
  RotateCw,
  Trash2,
  X,
} from "lucide-react";
import { useEffect, useMemo, useRef, useState, type ReactNode } from "react";
import { Link, useNavigate } from "react-router";
import type { S } from "../../api/client";
import { Status } from "../../components/Bits";
import { Combo, Field, Segmented, TagInput } from "../../components/Fields";
import { Elevation } from "../../components/Elevation";
import { useKept } from "../../components/kept";
import { can } from "../../components/Header";
import { PlaceTrend } from "../../components/PlaceTrend";
import { useT } from "../../i18n";
import { changeOf, isLocked, isNew, keyFor, type Draft, type Item, type Look, type TextSize } from "../../lib/draft";
import { alignments, readingOrder, type Align, type Point, type Rotation } from "../../lib/draw";
import { footprint, type Pos } from "../../lib/floor";
import { fitRack, othersIn, type Face } from "../../lib/rackfit";
import { condition, said, sumUp } from "../../lib/rackview";
import { inOrder } from "../../lib/text";
import { besidePath, MOST } from "../rack/Beside";
import { RackVitals } from "../rack/Vitals";
import { Facing, NumField, WordField } from "./Choice";
import { statuses } from "./forms";
import { standsFor, UnitBody, type Unit } from "./plant";
import { nameOf, rowName, rowsOf } from "./Drawing";
import type { Links } from "./links";
import { icons } from "./Rail";
import { racksRun, runs, type ObjectKind } from "./tools";
import type { RackStats } from "./paint";

// What the panel can do to what is picked, while editing. All of it is a step of the drawing that
// can be taken back.
export type Acts = {
  // set gives one thing a new look.
  set: (key: string, to: Partial<Look>) => void;
  // all gives each of the racks picked the same look.
  all: (to: Partial<Look>) => void;
  // tag puts tags on each of the racks picked, and takes others off.
  tag: (on: string[], off: string[]) => void;
  // corner moves one thing so that the corner of the floor it covers is there.
  corner: (key: string, to: Partial<Point>) => void;
  // face turns each of the racks picked where it stands.
  face: (r: Rotation) => void;
  // inside brings what stands past the room's walls back to them.
  inside: () => void;
  align: (how: Align) => void;
  // spread evens out the spaces between things, or sets each to the one given.
  spread: (gap?: number) => void;
  // number names the racks in their order from a first name, or back from the other end.
  number: (first: string, back: boolean) => void;
  // lock holds what is picked where it is, or lets it go.
  lock: (on: boolean) => void;
  turn: () => void;
  copy: () => void;
  remove: () => void;
};

const textSizes: TextSize[] = ["small", "normal", "large", "huge"];

const aligns: Record<Align, typeof AlignStartVertical> = {
  left: AlignStartVertical,
  center: AlignCenterVertical,
  right: AlignEndVertical,
  top: AlignStartHorizontal,
  middle: AlignCenterHorizontal,
  bottom: AlignEndHorizontal,
};

export function SidePanel({
  me,
  narrow,
  low,
  onRaise,
  width,
  editing,
  picked,
  stats,
  devices,
  sought,
  links,
  units,
  items,
  posOf,
  onPickAll,
  count,
  changes,
  edits,
  gone,
  same,
  over,
  outside,
  saving,
  acts,
  tool,
  naming,
  onNamed,
  onSave,
  onDiscard,
  onClose,
  onEditRack,
  onAddDevice,
  onPick,
}: {
  me: S["Me"];
  narrow: boolean;
  // low is the panel of a phone while something is dragged on the drawing: one line at the foot, with
  // the save, that onRaise brings up.
  low: boolean;
  onRaise: () => void;
  width: number;
  editing: boolean;
  picked: Item[];
  stats: Map<number, RackStats>;
  devices: S["Device"][];
  // sought is the device the plan was opened for, marked in its rack.
  sought: number | null;
  // links is what the rack picked is cabled to; null until that is known.
  links: Links | null;
  // units are the UPSes and cooling units that room objects stand for, by the objects' ids.
  units: ReadonlyMap<number, Unit>;
  // items is everything on the plan, and where each stands.
  items: Item[];
  posOf: (i: Item) => Pos;
  onPickAll: (keys: string[]) => void;
  // count is how many things the drawing changes; changes are those still on the plan, gone the
  // names of those taken off it.
  count: number;
  changes: Item[];
  // edits is the changes themselves, by the keys of those.
  edits: Draft["edits"];
  gone: string[];
  // same is the racks that share their name with another: the server takes a name once.
  same: Item[];
  // over is what stands where something else does: what is in the way of the one thing picked, or
  // those of the many picked, or of the whole plan with nothing picked, that stand on another.
  over: Item[];
  // outside is what stands past the room's walls, of those picked or of the whole plan.
  outside: Item[];
  saving: boolean;
  acts: Acts;
  // tool is the tool in hand and what it can be set to; it takes the panel while it is.
  tool: { title: string; body: ReactNode } | null;
  // naming is the thing whose words are to be typed next; onNamed, that the caret is there.
  naming: string | null;
  onNamed: () => void;
  onSave: () => void;
  onDiscard: () => void;
  onClose: () => void;
  onEditRack: (r: S["Rack"]) => void;
  onAddDevice: (r: S["Rack"]) => void;
  onPick: (key: string) => void;
}) {
  const { t } = useT();
  const operator = can(me, "operator");
  const one = picked.length === 1 ? picked[0]! : null;

  let title: ReactNode;
  let under: ReactNode = null;
  let body: ReactNode;
  let foot: ReactNode = null;
  if (tool) {
    title = tool.title;
    body = tool.body;
  } else if (one?.rack) {
    title = (
      <span className="flex items-center gap-2.5">
        <span className="mono text-[15px]">{one.rack.name}</span>
        {editing && isLocked(one) && <Lock size={14} className="text-ink-2" aria-label={t("plan.locked")} />}
      </span>
    );
    body = (
      <>
        {/* Fields of their own for each thing: what is half typed for one is not the next one's. */}
        {editing && <RackFields key={one.key} item={one} acts={acts} onMore={() => onEditRack(one.rack!)} />}
        {/* A rack not saved yet has nothing in it to show. */}
        {!isNew(one) && (
          <div className={editing ? "mt-5 border-t border-line pt-5" : undefined}>
            <RackBody rack={one.rack} stats={stats.get(one.rack.id)} devices={devices} sought={sought} links={links} editing={editing} onPick={onPick} />
          </div>
        )}
      </>
    );
    under = editing ? null : rackFacts(one.rack, t);
    // What can be done with it stays at the foot of the panel, however long the panel is.
    if (!isNew(one))
      foot = (
        <>
          {/* Filled while looking, framed while editing: then Save is the one filled button. */}
          <Link to={`/racks/${one.rack.id}`} className={`btn ${editing ? "" : "btn-primary"}`}>
            {t("plan.rack.open")}
          </Link>
          {operator && (
            <button className="btn" onClick={() => onAddDevice(one.rack!)}>
              <Plus size={14} /> {t("devices.add")}
            </button>
          )}
          {/* While editing, its fields and their buttons stand above. */}
          {operator && !editing && (
            <button className="btn" onClick={() => onEditRack(one.rack!)}>
              {t("action.edit")}
            </button>
          )}
        </>
      );
  } else if (one?.obj) {
    const o = one.obj;
    title = (
      <span className="flex items-center gap-2.5">
        <span className="truncate">{o.label || t(`plan.obj.${o.kind}`)}</span>
        {editing && isLocked(one) && <Lock size={14} className="flex-none text-ink-2" aria-label={t("plan.locked")} />}
      </span>
    );
    body = editing ? (
      <ThingFields key={one.key} item={one} acts={acts} naming={naming === one.key} onNamed={onNamed} />
    ) : (
      <>
        <dl className="grid grid-cols-[110px_1fr] gap-x-4 gap-y-2.5">
          <dt className="text-ink-3">{t("plan.obj.kind")}</dt>
          <dd>{t(`plan.obj.${o.kind}`)}</dd>
          <dt className="text-ink-3">{t("plan.size")}</dt>
          <dd>{t("plan.mm", { w: o.w_mm, d: o.d_mm })}</dd>
        </dl>
        {/* A UPS or a cooling unit says what its device reads, and which device that is. */}
        {standsFor(o.kind) && !isNew(one) && <UnitBody key={one.key} obj={o} unit={units.get(o.id)} operator={operator} />}
      </>
    );
  } else if (picked.length > 1) {
    title = t("plan.picked", { n: picked.length });
    body = (
      <>
        {editing && <ManyFields picked={picked} acts={acts} />}
        <ul className={`flex flex-wrap gap-2.5 ${editing ? "mt-5 border-t border-line pt-5" : ""}`}>
          {picked.slice(0, 60).map((i) => (
            <li key={i.key}>
              <button className="tag mono hover:border-line-2 hover:text-ink" onClick={() => onPick(i.key)}>
                {nameOf(i, t)}
              </button>
            </li>
          ))}
          {/* The rest of a whole hall picked at once, counted instead of listed. */}
          {picked.length > 60 && <li className="text-ink-2">{t("plan.picked.more", { n: picked.length - 60 })}</li>}
        </ul>
      </>
    );
    // Racks that are stored have pages, on which these stand beside each other.
    const stored = picked.filter((i) => i.rack && !isNew(i)).map((i) => i.id);
    if (stored.length > 1 && stored.length <= MOST)
      foot = (
        <Link to={besidePath(stored)} className={`btn ${editing ? "" : "btn-primary"}`}>
          <Columns3 size={14} /> {t("rack.beside.these")}
        </Link>
      );
  } else if (count === 0) {
    // Editing with nothing picked: the panel lists what is on the floor, to be picked from here
    // too. On a bare floor it says how one begins.
    title = t("plan.edit");
    body = items.length ? <Placed items={items} posOf={posOf} onPickAll={onPickAll} /> : <p className="text-ink-2">{t("plan.panel.draw")}</p>;
  } else {
    title = t("plan.changes");
    body = (
      // The names in one column and what was done to each in the next.
      <ul className="grid grid-cols-[fit-content(60%)_minmax(0,1fr)] gap-x-4 gap-y-1.5">
        {changes.slice(0, 200).map((i) => (
          <li key={i.key} className="contents">
            <button className="mono min-w-0 truncate text-left hover:underline" onClick={() => onPick(i.key)}>
              {nameOf(i, t)}
            </button>
            <span className="text-ink-2">{isNew(i) ? t("plan.changes.new") : edits[i.key] && changeOf(edits[i.key]!).map((w) => t(`plan.changes.${w}`)).join(", ")}</span>
          </li>
        ))}
        {gone.map((name, n) => (
          <li key={`gone${n}`} className="contents">
            <span className="mono min-w-0 truncate text-ink-2 line-through">{name}</span>
            <span className="text-ink-2">{t("plan.changes.gone")}</span>
          </li>
        ))}
      </ul>
    );
  }

  // The save of the plan, at the head of the panel. On a phone, over the drawing, it is all there is
  // of the panel until it is asked for.
  const save = (
    <div className={low ? "px-5 py-2.5" : "border-b border-line bg-[var(--panel-2)] px-5 py-2.5"}>
      <div className="flex items-center gap-2.5">
        {count > 0 ? (
          <>
            <span className="dot dot-info" />
            <span className="min-w-0 flex-1 truncate">{t("plan.unsaved", { n: count })}</span>
            <button className="btn btn-sm" onClick={onDiscard} disabled={saving}>
              {t("plan.discard")}
            </button>
            <button className="btn btn-sm btn-primary" onClick={() => onSave()} disabled={saving || same.length > 0}>
              {saving ? t("action.saving") : t("action.save")}
            </button>
          </>
        ) : (
          <span className="min-w-0 flex-1 truncate">{one ? nameOf(one, t) : t("plan.picked", { n: picked.length })}</span>
        )}
        {low && (
          <button className="btn btn-sm btn-icon" onClick={onRaise} aria-label={t("plan.panel.open")} title={t("plan.panel.open")}>
            <ChevronUp size={14} />
          </button>
        )}
      </div>
      {same.length > 0 && count > 0 && (
        <div className="mt-2 pb-0.5" role="alert">
          <Trouble says={t("plan.same_name")} items={same} onPick={onPick} />
        </div>
      )}
    </div>
  );
  if (low)
    return (
      <aside className="glass-side fixed inset-x-3 bottom-[calc(var(--dock)+var(--sill)+12px)] z-20 rounded-[var(--r-lg)] border border-line" style={{ boxShadow: "var(--shadow)" }} aria-label={t("plan.panel")}>
        {save}
      </aside>
    );
  return (
    <aside
      className={`glass-side z-20 flex flex-col [animation:sheet-in_160ms_ease-out] ${
        narrow ? "fixed inset-x-0 bottom-[var(--dock)] pb-[var(--sill)] max-h-[52dvh] border-t border-line" : "relative my-3 mr-3 flex-none self-stretch overflow-hidden rounded-[var(--r-lg)] border border-line"
      }`}
      style={{ width: narrow ? undefined : width, boxShadow: narrow ? "var(--shadow)" : undefined }}
      aria-label={t("plan.panel")}
    >
      {editing && count > 0 && save}
      {/* 19 px over the name: its baseline then stands on the line of the room's name in the
          bar over the plan beside it (top 12, padding 10, a 20 px line). */}
      <header className="flex items-start gap-3 px-5 pt-[19px] pb-3">
        {/* What is picked names the panel at a size of its own, over the panel's 13 px rows. */}
        <div className="min-w-0 flex-1">
          <h2 className="truncate leading-6">{title}</h2>
          {under && <p className="mt-0.5 text-ink-2">{under}</p>}
        </div>
        {(picked.length > 0 || tool || narrow) && (
          <button className="btn btn-quiet btn-icon -mt-1 -mr-2" onClick={onClose} aria-label={t("action.close")} title={t("action.close")}>
            <X size={16} />
          </button>
        )}
      </header>
      {over.length > 0 && !tool && (
        <div className="px-5 pb-4">
          <Trouble says={t(one ? "plan.overlaps" : "plan.overlapping")} items={over} onPick={onPick} />
        </div>
      )}
      {outside.length > 0 && !tool && (
        <div className="px-5 pb-4">
          {/* The one picked is named over it already. */}
          <Trouble says={t(one ? "plan.outside.one" : "plan.outside")} items={one ? [] : outside} onPick={onPick} />
          {editing && (
            <button className="btn mt-2.5" onClick={acts.inside} disabled={saving}>
              {t("plan.outside.back")}
            </button>
          )}
        </div>
      )}
      {/* Nothing in it can be changed while the plan is being saved, as on the drawing. */}
      <div className="min-h-0 flex-1 overflow-y-auto px-5 pb-5" inert={saving}>
        {body}
      </div>
      {foot && <div className="flex flex-wrap gap-3 border-t border-line px-5 py-3">{foot}</div>}
    </aside>
  );
}

// Trouble says what is wrong on the plan and names the things it is about, each to be picked.
function Trouble({ says, items, onPick }: { says: string; items: Item[]; onPick: (key: string) => void }) {
  const { t } = useT();
  return (
    <div className="flex items-start gap-2 text-bad">
      <span className="dot dot-bad mt-1.5" />
      <span className="min-w-0">
        {says}{" "}
        {items.slice(0, 8).map((i, n) => (
          <span key={i.key}>
            {n > 0 && ", "}
            <button className="mono underline underline-offset-2" onClick={() => onPick(i.key)}>
              {nameOf(i, t)}
            </button>
          </span>
        ))}
        {items.length > 8 && ` ${t("plan.picked.more", { n: items.length - 8 })}`}
      </span>
    </div>
  );
}

// Buttons are what can be done to anything picked: turn it, copy it, lock it, take it away.
// locked is whether all of it is: then only a copy can be made of it until it is unlocked.
function Buttons({ acts, locked }: { acts: Acts; locked: boolean }) {
  const { t } = useT();
  return (
    <div className="grid grid-cols-2 gap-2.5">
      <button className="btn" onClick={acts.turn} disabled={locked}>
        <RotateCw size={14} /> {t("plan.turn")}
      </button>
      <button className="btn" onClick={acts.copy}>
        <Copy size={14} /> {t("plan.copy")}
      </button>
      <button className="btn" onClick={() => acts.lock(!locked)}>
        {locked ? <LockOpen size={14} /> : <Lock size={14} />} {t(locked ? "plan.unlock" : "plan.lock")}
      </button>
      <button className="btn btn-danger" onClick={acts.remove} disabled={locked}>
        <Trash2 size={14} /> {t("action.delete")}
      </button>
    </div>
  );
}

// Held keeps the fields of a locked thing's place and size from being typed in, and takes no
// place of its own in the grid they stand in.
function Held({ locked, children }: { locked: boolean; children: ReactNode }) {
  return (
    <fieldset disabled={locked} className="contents">
      {children}
    </fieldset>
  );
}

// far is how far from the room a thing may be put by typing, well within what the server takes:
// a number typed with a digit too many was taken, and the whole plan refused for it.
const far = { min: -900_000, max: 1_900_000 };

// Places are where a thing is, from the room's left and top wall to the floor it covers.
function Places({ item, acts }: { item: Item; acts: Acts }) {
  const { t } = useT();
  const b = footprint(item.pos, item.size);
  return (
    <>
      <NumField label={t("plan.place.x")} {...far} step={100} value={b.x} onSet={(x) => acts.corner(item.key, { x })} />
      <NumField label={t("plan.place.y")} {...far} step={100} value={b.y} onSet={(y) => acts.corner(item.key, { y })} />
    </>
  );
}

function RackFields({ item, acts, onMore }: { item: Item; acts: Acts; onMore: () => void }) {
  const { t } = useT();
  const r = item.rack!;
  return (
    <div className="flex flex-col gap-5">
      <div className="grid grid-cols-2 gap-4">
        <WordField label={t("plan.rack.name")} value={r.name} needed onSet={(name) => acts.set(item.key, { name })} />
        <WordField label={t("plan.rack.row")} optional max={50} value={r.row_label ?? ""} onSet={(row) => acts.set(item.key, { row })} />
        <Held locked={isLocked(item)}>
          <Places item={item} acts={acts} />
        </Held>
        {/* The three sizes on one line: in twos the height stood beside an empty place. */}
        <div className="col-span-2 grid grid-cols-3 gap-4">
          <Held locked={isLocked(item)}>
            <NumField label={t("plan.rack.width")} min={100} max={3000} value={item.size.w} onSet={(w) => acts.set(item.key, { w })} />
            <NumField label={t("plan.rack.depth")} min={100} max={3000} value={item.size.d} onSet={(d) => acts.set(item.key, { d })} />
          </Held>
          <NumField label={t("plan.rack.height")} unit="U" min={1} max={100} step={1} value={r.height_u} onSet={(height) => acts.all({ height })} />
        </div>
        <RackState value={r.status} onSet={(status) => acts.all({ status })} />
        <NumField label={t("plan.rack.budget")} unit="W" min={0} max={1_000_000} step={500} none={t("plan.rack.budget.none")} value={r.power_budget_w ?? 0} onSet={(budget) => acts.all({ budget })} />
        <NumField label={t("plan.rack.max_weight")} unit="kg" min={0} max={100_000} step={50} digits={1} none={t("plan.rack.budget.none")} value={r.max_weight_kg ?? 0} onSet={(maxWeight) => acts.all({ maxWeight })} />
      </div>
      <Held locked={isLocked(item)}>
        <Facing label={t("plan.face")} value={item.pos.rotation} onSet={acts.face} />
      </Held>
      <Buttons acts={acts} locked={isLocked(item)} />
      {/* The rest of a rack (tags, notes) has a form of its own. */}
      <button className="btn" onClick={onMore}>
        {t("plan.rack.more")}
      </button>
    </div>
  );
}

function ThingFields({ item, acts, naming, onNamed }: { item: Item; acts: Acts; naming: boolean; onNamed: () => void }) {
  const { t } = useT();
  const o = item.obj!;
  const b = footprint(item.pos, item.size);
  const long = b.w >= b.d;
  // A wall, a tray and an arrow are as long as they run and as thick as they are across, whichever
  // way they were stored.
  const wall = (length: number | null, thick: number | null) => {
    const side = (v: number | null, was: number) => v ?? was;
    const w = long ? side(length, b.w) : side(thick, b.w);
    const d = long ? side(thick, b.d) : side(length, b.d);
    const turn = item.pos.rotation === 90 || item.pos.rotation === 270;
    acts.set(item.key, turn ? { w: d, d: w } : { w, d });
  };
  return (
    <div className="flex flex-col gap-5">
      <div className="grid grid-cols-2 gap-4">
        <WordField className="col-span-2" label={t("plan.obj.name")} optional={o.kind !== "label"} mono={false} value={o.label ?? ""} placeholder={t(`plan.obj.${o.kind}.example`)} focus={naming} onFocused={onNamed} onSet={(name) => acts.set(item.key, { name })} />
        <Held locked={isLocked(item)}>
          <Places item={item} acts={acts} />
          {runs(o.kind) ? (
            <>
              <NumField label={t("plan.wall.length")} min={10} max={1_000_000} step={100} value={long ? b.w : b.d} onSet={(v) => wall(v, null)} />
              <NumField label={t(o.kind === "wall" ? "plan.wall.thick" : "plan.obj.width")} min={10} max={2000} value={long ? b.d : b.w} onSet={(v) => wall(null, v)} />
            </>
          ) : o.kind === "door" ? (
            <NumField label={t("plan.obj.width")} min={300} max={5000} value={item.size.w} onSet={(w) => acts.set(item.key, { w, d: w })} />
          ) : (
            <>
              <NumField label={t("plan.obj.width")} min={10} max={1_000_000} value={item.size.w} onSet={(w) => acts.set(item.key, { w })} />
              <NumField label={t("plan.obj.depth")} min={10} max={1_000_000} value={item.size.d} onSet={(d) => acts.set(item.key, { d })} />
            </>
          )}
        </Held>
      </div>
      {(o.kind === "label" || o.kind === "zone") && (
        <div>
          <div className="mb-1.5 text-ink-2">{t("plan.text_size")}</div>
          <Segmented value={o.text_size ?? "normal"} options={textSizes.map((x) => ({ value: x, label: t(`plan.text_size.${x}`) }))} onChange={(text) => acts.set(item.key, { text })} />
        </div>
      )}
      <Buttons acts={acts} locked={isLocked(item)} />
    </div>
  );
}

// ManyFields is what is done to several things at once: lined up, spread, faced and numbered.
function ManyFields({ picked, acts }: { picked: Item[]; acts: Acts }) {
  const { t } = useT();
  const racks = picked.filter((i) => i.rack);
  const order = readingOrder(
    racks.map((i) => footprint(i.pos, i.size)),
    racksRun(racks),
  );
  // The lowest name is where the numbers begin, whichever end of the row it stands at.
  const first = racks.map((i) => i.rack!.name).sort((a, b) => a.localeCompare(b, "en", { numeric: true }))[0] ?? "";
  const forward = racks[order[0] ?? 0]?.rack?.name === first;
  const faces = new Set(racks.map((i) => i.pos.rotation));
  return (
    <div className="flex flex-col gap-5">
      <div>
        <div className="mb-1.5 text-ink-2">{t("plan.align")}</div>
        <div className="flex flex-wrap gap-2.5">
          {alignments.map((how) => {
            const Icon = aligns[how];
            return (
              <button key={how} className="btn btn-icon" onClick={() => acts.align(how)} aria-label={t(`plan.align.${how}`)} title={t(`plan.align.${how}`)}>
                <Icon size={16} />
              </button>
            );
          })}
        </div>
      </div>
      <div className="flex flex-wrap gap-2.5">
        {/* Two things have one space between them: nothing to even out. */}
        <button className="btn" onClick={() => acts.spread()} disabled={picked.length < 3}>
          {t("plan.spread")}
        </button>
        <button className="btn" onClick={() => acts.spread(0)}>
          {t("plan.close_up")}
        </button>
      </div>
      {racks.length > 1 && (
        <>
          <div className="border-t border-line pt-5">
            <WordField label={t("plan.number")} value={first} needed again onSet={(name) => acts.number(name, false)} />
            <p className="mt-1.5 text-ink-2">{t("plan.number.hint")}</p>
            <div className="mt-2.5 flex flex-wrap gap-2.5">
              {/* From the name they begin with now: closes the gaps a deleted rack left. */}
              <button className="btn" onClick={() => acts.number(first, false)}>
                {t("plan.number.go")}
              </button>
              <button className="btn" onClick={() => acts.number(first, forward)}>
                {t("plan.number.back")}
              </button>
            </div>
          </div>
          <Facing label={t("plan.face")} value={faces.size === 1 ? [...faces][0]! : null} onSet={acts.face} />
          <AlikeFields racks={racks.map((i) => i.rack!)} acts={acts} />
        </>
      )}
      <Buttons acts={acts} locked={picked.every(isLocked)} />
    </div>
  );
}

// RackState picks the status of a rack, or of several: none is for racks that differ.
function RackState({ value, onSet }: { value: S["Rack"]["status"] | null; onSet: (s: S["Rack"]["status"]) => void }) {
  const { t } = useT();
  return (
    <Field label={t("plan.rack.status")} className="col-span-2">
      {(id) => (
        <Combo
          id={id}
          value={value}
          placeholder={t("plan.mixed")}
          onChange={(v) => v && onSet(v)}
          options={statuses.map((x) => ({ value: x as S["Rack"]["status"] | null, label: <Status status={x} />, text: t(`status.${x}`) }))}
        />
      )}
    </Field>
  );
}

// AlikeFields are what many racks mostly have alike. A field they do not says so, and what is
// given in it goes for all of them; what is left alone stays as each has it.
function AlikeFields({ racks, acts }: { racks: S["Rack"][]; acts: Acts }) {
  const { t } = useT();
  const same = <T,>(of: (r: S["Rack"]) => T): T | null => (racks.every((r) => of(r) === of(racks[0]!)) ? of(racks[0]!) : null);
  const status = same((r) => r.status);
  const row = same((r) => r.row_label ?? "");
  const mixed = t("plan.mixed");
  const on = (r: S["Rack"]) => r.tags ?? [];
  const tags = on(racks[0]!).filter((x) => racks.every((r) => on(r).includes(x)));
  const some = [...new Set(racks.flatMap(on))].filter((x) => !tags.includes(x));
  return (
    <div className="grid grid-cols-2 gap-4 border-t border-line pt-5">
      <div className="col-span-2 text-ink-2">{t("plan.many.racks", { n: racks.length })}</div>
      <RackState value={status} onSet={(status) => acts.all({ status })} />
      <div className="col-span-2 grid grid-cols-3 gap-4">
        <NumField label={t("plan.rack.width")} min={100} max={3000} value={same((r) => r.width_mm)} onSet={(w) => acts.all({ w })} />
        <NumField label={t("plan.rack.depth")} min={100} max={3000} value={same((r) => r.depth_mm)} onSet={(d) => acts.all({ d })} />
        <NumField label={t("plan.rack.height")} unit="U" min={1} max={100} step={1} value={same((r) => r.height_u)} onSet={(height) => acts.all({ height })} />
      </div>
      <NumField label={t("plan.rack.budget")} unit="W" min={0} max={1_000_000} step={500} none={t("plan.rack.budget.none")} value={same((r) => r.power_budget_w ?? 0)} onSet={(budget) => acts.all({ budget })} />
      <NumField label={t("plan.rack.max_weight")} unit="kg" min={0} max={100_000} step={50} digits={1} none={t("plan.rack.budget.none")} value={same((r) => r.max_weight_kg ?? 0)} onSet={(maxWeight) => acts.all({ maxWeight })} />
      <WordField className="col-span-2" label={t("plan.rack.row")} optional max={50} value={row ?? ""} placeholder={row === null ? mixed : undefined} onSet={(v) => acts.all({ row: v })} />
      <Field label={t("device.tags")} className="col-span-2" hint={some.length ? t("plan.many.tags_some", { tags: some.slice(0, 8).join(", ") }) : t("device.tags.hint")}>
        {(id) => <TagInput id={id} value={tags} onChange={(to) => acts.tag(to.filter((x) => !tags.includes(x)), tags.filter((x) => !to.includes(x)))} />}
      </Field>
    </div>
  );
}

// LinkedRacks are the racks this one is cabled to, each with its number of cables and their kinds.
// One of this room is picked by its name; one of another is on that room's plan.
function LinkedRacks({ links, room, onPick }: { links: Links; room: number; onPick: (key: string) => void }) {
  const { t } = useT();
  const { racks, inside, loose, open } = links;
  // A rack without any cable recorded has nothing to say here.
  if (!racks.length && !inside && !loose && !open) return null;
  const rest = [inside && t("plan.links.inside", { n: inside }), loose && t("plan.links.loose", { n: loose }), open && t("plan.links.open", { n: open })].filter(Boolean);
  return (
    <div className="mt-5" data-links="">
      <div className="mb-1.5 text-ink-2">{t("plan.links")}</div>
      {racks.length ? (
        <ul className="flex flex-col">
          {racks.slice(0, 12).map((l) => (
            <li key={l.rack} className="flex h-7 items-center gap-3">
              {l.room === room ? (
                <button className="mono min-w-0 truncate hover:underline" onClick={() => onPick(keyFor("rack", l.rack))}>
                  {l.name}
                </button>
              ) : (
                <Link className="min-w-0 truncate hover:underline" to={`/plan/${l.room}?rack=${l.rack}`}>
                  {l.roomName} <span className="mono">{l.name}</span>
                </Link>
              )}
              <span className="ml-auto flex-none text-ink-2">{l.kinds.map(([k, n]) => t("plan.links.kinds", { kind: t(`cables.kind.${k}`), n })).join(", ")}</span>
            </li>
          ))}
          {racks.length > 12 && <li className="text-ink-2">{t("plan.links.more", { n: racks.length - 12 })}</li>}
        </ul>
      ) : (
        <p className="text-ink-2">{t("plan.links.none")}</p>
      )}
      {rest.length > 0 && <p className="mt-1 text-ink-2">{rest.join(", ")}</p>}
    </div>
  );
}

// Unwell names the devices of a rack that something is wrong with, the worst first, and what it
// is: the light of a rack says that there is one, and here is which.
function Unwell({ devices }: { devices: S["Device"][] }) {
  const { t } = useT();
  const ill = devices
    .map((d) => ({ d, c: condition(d) }))
    .filter((x) => x.c.trouble)
    .sort((a, b) => Number(b.c.trouble === "critical") - Number(a.c.trouble === "critical") || inOrder(a.d.name, b.d.name));
  if (!ill.length) return null;
  return (
    <section className="mt-5">
      <h3 className="mb-1.5 font-normal text-ink-3">{t("plan.rack.unwell")}</h3>
      <ul className="flex flex-col gap-1.5">
        {ill.slice(0, 6).map(({ d, c }) => (
          <li key={d.id} className="flex min-w-0 items-baseline gap-2">
            <span className={`dot ${c.light} flex-none`} role="img" aria-label={t(c.word)} title={t(c.word)} />
            <Link to={`/devices/${d.id}`} className="max-w-[55%] flex-none truncate hover:underline">
              {d.name}
            </Link>
            <span className="min-w-0 truncate text-ink-2">{said("issues", d, sumUp([]), t).text || t(c.word)}</span>
          </li>
        ))}
        {ill.length > 6 && <li className="text-ink-2">{t("plan.picked.more", { n: ill.length - 6 })}</li>}
      </ul>
    </section>
  );
}

// rackFacts is what a rack is, in one line under its name: its row, its size, how many devices
// stand in it and, when it is not simply in use, that.
export function rackFacts(r: S["Rack"], t: ReturnType<typeof useT>["t"]): string {
  return [r.row_label && t("plan.rack.in_row", { row: r.row_label }), t("plan.rack.size", { w: r.width_mm, d: r.depth_mm, u: r.height_u }), t("plan.rack.holds", { n: r.devices }), r.team && t("where.team", { name: r.team.name }), r.status !== "active" && t(`status.${r.status}`)]
    .filter(Boolean)
    .join(", ");
}

// RackBody is a rack at a glance, what is asked first at the top: how full it is, its power and
// its air, what is wrong in it, then its face with every machine by name, and the racks it is
// cabled to. While the plan is drawn only its numbers and its cables.
function RackBody({ rack, stats, devices, sought, links, editing, onPick }: { rack: S["Rack"]; stats?: RackStats; devices: S["Device"][]; sought: number | null; links: Links | null; editing: boolean; onPick: (key: string) => void }) {
  const { t } = useT();
  const go = useNavigate();
  const [face, setFace] = useState<Face>("front");
  // The device that was looked for is marked where it stands, on the face it is mounted on, and
  // brought into sight where the panel is too low for the whole rack.
  const inside = useRef<HTMLElement>(null);
  const found = sought === null ? undefined : devices.find((d) => d.id === sought && d.rack_id === rack.id);
  const [foundId, foundFace] = [found?.id, found?.face];
  useEffect(() => {
    if (foundFace) setFace(foundFace);
  }, [foundId, foundFace]);
  useEffect(() => {
    if (foundId) inside.current?.querySelector(`[data-plate="${foundId}"]`)?.scrollIntoView({ block: "nearest" });
  }, [foundId, face]);
  const mine = useMemo(() => devices.filter((d) => d.rack_id === rack.id), [devices, rack.id]);
  const kept = useKept(rack.id).all;
  const fit = useMemo(() => fitRack(rack.height_u, [...mine, ...othersIn(rack.taken)]), [rack.height_u, mine, rack.taken]);
  const byId = useMemo(() => new Map(mine.map((d) => [d.id, d])), [mine]);
  const drift = stats?.drift ?? 0;
  return (
    <>
      <RackVitals rack={rack} sum={{ watts: stats?.watts ?? null, inlet: stats?.inlet ?? null, kg: stats?.kg ?? null, unweighed: stats?.unweighed ?? 0 }} plain />
      {!editing && <Unwell devices={mine} />}
      {!editing && drift > 0 && (
        <p className="mt-5 text-ink-2">
          <Link to={`/racks/${rack.id}?view=drift`} className="hover:underline">
            {t("plan.rack.drifts", { n: drift })}
          </Link>
        </p>
      )}
      {!editing && (mine.length > 0 || kept.length > 0) && (
        <section ref={inside} className="mt-5">
          <div className="mb-2 flex items-center justify-between">
            <h3 className="font-normal text-ink-3">{t("plan.rack.inside")}</h3>
            <Segmented label={t("plan.rack.inside")} value={face} onChange={setFace} options={(["front", "rear"] as const).map((f) => ({ value: f, label: t(`rack.${f}`) }))} />
          </div>
          {/* High enough for the names; a machine opens its page. */}
          <Elevation height={rack.height_u} fit={fit} devices={byId} face={face} uh={15} compact fold hot={foundId} kept={kept} onPick={(d) => void go(`/devices/${d.id}`)} />
        </section>
      )}
      {links && <LinkedRacks links={links} room={rack.room_id} onPick={onPick} />}
      {/* How its power and its air went, while the plan is looked at and not drawn. */}
      {!editing && (
        <div className="mt-5 empty:hidden">
          <PlaceTrend place={{ rack: rack.id }} budget={rack.power_budget_w} stacked />
        </div>
      )}
    </>
  );
}

// Placed is the list of what stands in the room, while the plan is drawn and nothing is picked:
// the rows of racks, then the rest by kind. A line picks what it names, wherever it is on the
// floor, also what lies under something else or is too small to be hit.
function Placed({ items, posOf, onPickAll }: { items: Item[]; posOf: (i: Item) => Pos; onPickAll: (keys: string[]) => void }) {
  const { t } = useT();
  const Rack = icons.rack;
  const rows = useMemo(() => {
    const out = rowsOf(items, posOf)
      .map((r) => ({ name: r.name, keys: items.filter((i) => i.rack && rowName(i) === r.name).map((i) => i.key) }))
      .sort((a, b) => inOrder(a.name, b.name));
    const named = new Set(out.flatMap((r) => r.keys));
    const loose = items.filter((i) => i.rack && !named.has(i.key)).map((i) => ({ name: i.rack!.name, keys: [i.key] }));
    return [...out, ...loose];
  }, [items, posOf]);
  const kinds = useMemo(() => {
    const out = new Map<ObjectKind, Item[]>();
    for (const i of items) if (i.obj) out.set(i.obj.kind, [...(out.get(i.obj.kind) ?? []), i]);
    return [...out];
  }, [items]);
  const line = "flex h-7 w-full items-center gap-3 px-2 -mx-2 box-content text-left hover:bg-[var(--hover)]";
  return (
    <div data-placed="">
      {rows.length > 0 && (
        <section>
          <h3 className="mb-1 font-normal text-ink-3">{t("plan.placed.racks")}</h3>
          <ul>
            {rows.slice(0, 80).map((r) => (
              <li key={r.keys[0]}>
                <button className={line} onClick={() => onPickAll(r.keys)}>
                  <Rack size={14} className="flex-none text-ink-3" />
                  <span className="mono min-w-0 flex-1 truncate">{r.name}</span>
                  <span className="text-ink-2">{t("plan.placed.n", { n: r.keys.length })}</span>
                </button>
              </li>
            ))}
          </ul>
        </section>
      )}
      {kinds.length > 0 && (
        <section className={rows.length ? "mt-5" : ""}>
          <h3 className="mb-1 font-normal text-ink-3">{t("plan.placed.things")}</h3>
          <ul>
            {kinds.flatMap(([kind, list]) => {
              const Icon = icons[kind];
              // Each by its own name; those without one are one line, by what they are.
              return [...list.filter((i) => i.obj!.label).map((i) => ({ key: i.key, name: i.obj!.label, kind, keys: [i.key] })), ...(list.some((i) => !i.obj!.label) ? [{ key: kind, name: "", kind, keys: list.filter((i) => !i.obj!.label).map((i) => i.key) }] : [])].map((l) => (
                <li key={l.key}>
                  <button className={line} onClick={() => onPickAll(l.keys)}>
                    <Icon size={14} className="flex-none text-ink-3" />
                    <span className="min-w-0 flex-1 truncate">{l.name || t(`plan.obj.${kind}`)}</span>
                    <span className="flex-none text-ink-2">{l.name ? t(`plan.obj.${kind}`) : t("plan.placed.n", { n: l.keys.length })}</span>
                  </button>
                </li>
              ));
            })}
          </ul>
        </section>
      )}
    </div>
  );
}
