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
  Copy,
  Lock,
  LockOpen,
  Plus,
  RotateCw,
  Trash2,
  X,
} from "lucide-react";
import { useMemo, type ReactNode } from "react";
import { Link } from "react-router";
import type { S } from "../../api/client";
import { Level, Status } from "../../components/Bits";
import { Combo, Field, Segmented, TagInput } from "../../components/Fields";
import { Elevation } from "../../components/Elevation";
import { can } from "../../components/Header";
import { PlaceTrend } from "../../components/PlaceTrend";
import { useT } from "../../i18n";
import { isLocked, isNew, keyFor, type Item, type Look, type TextSize } from "../../lib/draft";
import { alignments, readingOrder, type Align, type Point, type Rotation } from "../../lib/draw";
import { footprint } from "../../lib/floor";
import { inkOf, toneOf, useHeat } from "../../lib/heat";
import { fitRack } from "../../lib/rackfit";
import { condition, said, sumUp } from "../../lib/rackview";
import { inOrder } from "../../lib/text";
import { Facing, NumField, WordField } from "./Choice";
import { statuses } from "./forms";
import { nameOf } from "./Drawing";
import type { Links } from "./links";
import { racksRun, runs } from "./tools";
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
  width,
  editing,
  picked,
  stats,
  devices,
  links,
  count,
  changes,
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
  width: number;
  editing: boolean;
  picked: Item[];
  stats: Map<number, RackStats>;
  devices: S["Device"][];
  // links is what the rack picked is cabled to; null until that is known.
  links: Links | null;
  // count is how many things the drawing changes; changes are those still on the plan, gone the
  // names of those taken off it.
  count: number;
  changes: Item[];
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
  let body: ReactNode;
  if (tool) {
    title = tool.title;
    body = tool.body;
  } else if (one?.rack) {
    title = (
      <span className="flex items-center gap-2.5">
        <span className="mono text-[17px]">{one.rack.name}</span>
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
            <RackBody rack={one.rack} stats={stats.get(one.rack.id)} devices={devices} links={links} editing={editing} operator={operator} onEdit={onEditRack} onAdd={onAddDevice} onPick={onPick} />
          </div>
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
      <dl className="grid grid-cols-[110px_1fr] gap-x-4 gap-y-2.5">
        <dt className="text-ink-3">{t("plan.obj.kind")}</dt>
        <dd>{t(`plan.obj.${o.kind}`)}</dd>
        <dt className="text-ink-3">{t("plan.size")}</dt>
        <dd>{t("plan.mm", { w: o.w_mm, d: o.d_mm })}</dd>
      </dl>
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
  } else if (count === 0) {
    // Editing with nothing picked: the panel says what picking does, and keeps its place.
    title = t("plan.edit");
    body = (
      <div className="flex flex-col gap-2 text-ink-2">
        <p>{t("plan.panel.draw")}</p>
        <p>{t("plan.panel.none")}</p>
        <p>{t("plan.panel.none_many")}</p>
      </div>
    );
  } else {
    title = t("plan.changes");
    body = (
      <ul className="flex flex-col gap-1.5">
        {changes.slice(0, 200).map((i) => (
          <li key={i.key} className="flex items-baseline gap-3">
            <button className="mono min-w-0 truncate text-left hover:underline" onClick={() => onPick(i.key)}>
              {nameOf(i, t)}
            </button>
            {isNew(i) && <span className="text-ink-2">{t("plan.changes.new")}</span>}
          </li>
        ))}
        {gone.map((name, n) => (
          <li key={`gone${n}`} className="flex items-baseline gap-3">
            <span className="mono text-ink-2 line-through">{name}</span>
            <span className="text-ink-2">{t("plan.changes.gone")}</span>
          </li>
        ))}
      </ul>
    );
  }

  return (
    <aside
      className={`glass-side z-20 flex flex-col [animation:sheet-in_160ms_ease-out] ${
        narrow ? "fixed inset-x-0 bottom-0 max-h-[52dvh] border-t border-line" : "relative h-full flex-none border-l border-line"
      }`}
      style={{ width: narrow ? undefined : width, boxShadow: narrow ? "var(--shadow)" : undefined }}
      aria-label={t("plan.panel")}
    >
      {editing && count > 0 && (
        // The save of the plan, at the head of the panel.
        <div className="border-b border-line bg-[var(--panel-2)] px-5 py-2.5">
          <div className="flex items-center gap-2">
            <span className="dot dot-info" />
            <span className="min-w-0 flex-1 truncate">{t("plan.unsaved", { n: count })}</span>
            <button className="btn btn-sm" onClick={onDiscard} disabled={saving}>
              {t("plan.discard")}
            </button>
            <button className="btn btn-sm btn-primary" onClick={() => onSave()} disabled={saving || same.length > 0}>
              {saving ? t("action.saving") : t("action.save")}
            </button>
          </div>
          {same.length > 0 && (
            <div className="mt-2 pb-0.5" role="alert">
              <Trouble says={t("plan.same_name")} items={same} onPick={onPick} />
            </div>
          )}
        </div>
      )}
      {/* 19 px over the name: its baseline then stands on the line of the room's name in the
          bar over the plan beside it (top 12, padding 10, a 20 px line). */}
      <header className="flex items-start gap-3 px-5 pt-[19px] pb-3">
        {/* What is picked names the panel at a size of its own, over the panel's 13 px rows. */}
        <h2 className="min-w-0 flex-1 truncate text-[17px] leading-6">{title}</h2>
        {(picked.length > 0 || tool) && (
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
    <div className="flex flex-wrap gap-2.5">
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
          <NumField label={t("plan.rack.width")} min={100} max={3000} value={item.size.w} onSet={(w) => acts.set(item.key, { w })} />
          <NumField label={t("plan.rack.depth")} min={100} max={3000} value={item.size.d} onSet={(d) => acts.set(item.key, { d })} />
        </Held>
      </div>
      <Held locked={isLocked(item)}>
        <Facing label={t("plan.face")} value={item.pos.rotation} onSet={acts.face} />
      </Held>
      <Buttons acts={acts} locked={isLocked(item)} />
      {/* The rest of a rack (height, status, budget, tags, notes) has a form of its own. */}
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
                <Icon size={15} />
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
      <Field label={t("plan.rack.status")} className="col-span-2">
        {(id) => (
          <Combo
            id={id}
            value={status}
            placeholder={mixed}
            onChange={(v) => v && acts.all({ status: v })}
            options={statuses.map((x) => ({ value: x as (typeof statuses)[number] | null, label: <Status status={x} />, text: t(`status.${x}`) }))}
          />
        )}
      </Field>
      <NumField label={t("plan.rack.height")} unit="U" min={1} max={100} step={1} value={same((r) => r.height_u)} onSet={(height) => acts.all({ height })} />
      <NumField label={t("plan.rack.budget")} unit="W" min={0} max={1_000_000} step={500} none={t("plan.rack.budget.none")} value={same((r) => r.power_budget_w ?? 0)} onSet={(budget) => acts.all({ budget })} />
      <NumField label={t("plan.rack.width")} min={100} max={3000} value={same((r) => r.width_mm)} onSet={(w) => acts.all({ w })} />
      <NumField label={t("plan.rack.depth")} min={100} max={3000} value={same((r) => r.depth_mm)} onSet={(d) => acts.all({ d })} />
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

// RackBody is a rack at a glance: its state, its numbers, its two faces small, and the way to
// its own page.
function RackBody({
  rack,
  stats,
  devices,
  links,
  editing,
  operator,
  onEdit,
  onAdd,
  onPick,
}: {
  rack: S["Rack"];
  stats?: RackStats;
  devices: S["Device"][];
  links: Links | null;
  editing: boolean;
  operator: boolean;
  onEdit: (r: S["Rack"]) => void;
  onAdd: (r: S["Rack"]) => void;
  onPick: (key: string) => void;
}) {
  const { t } = useT();
  const heat = useHeat();
  const mine = useMemo(() => devices.filter((d) => d.rack_id === rack.id), [devices, rack.id]);
  const fit = useMemo(() => fitRack(rack.height_u, mine), [rack.height_u, mine]);
  const byId = useMemo(() => new Map(mine.map((d) => [d.id, d])), [mine]);
  const pct = rack.height_u ? Math.round((100 * rack.used_u) / rack.height_u) : 0;
  // Small enough that the whole rack fits beside the plan without scrolling much.
  const uh = Math.max(4, Math.min(8, Math.floor(330 / rack.height_u)));
  const rows: [string, ReactNode][] = [
    [t("plan.rack.status"), <Status status={rack.status} />],
    // While editing, the row and the size are fields above.
    [t("plan.rack.row"), rack.row_label && !editing ? <span className="mono">{rack.row_label}</span> : null],
    [t("plan.size"), editing ? null : <span>{t("plan.rack.size", { w: rack.width_mm, d: rack.depth_mm, u: rack.height_u })}</span>],
    [t("plan.rack.devices"), <span>{rack.devices}</span>],
    [t("plan.rack.critical"), stats && stats.critical > 0 ? <span className="text-bad">{stats.critical}</span> : null],
    [t("plan.rack.warning"), stats && stats.warning > 0 ? <span className="text-warn">{stats.warning}</span> : null],
    [t("plan.rack.drift"), stats && stats.drift > 0 ? <span className="tag tag-warn">{stats.drift}</span> : null],
    [
      t("plan.rack.power"),
      stats?.watts != null ? (
        <span>
          {(stats.watts / 1000).toFixed(1)} kW{rack.power_budget_w ? <span className="text-ink-3"> / {(rack.power_budget_w / 1000).toFixed(1)} kW</span> : null}
        </span>
      ) : rack.power_budget_w ? (
        <span className="text-ink-3">{t("plan.rack.budget_only", { kw: (rack.power_budget_w / 1000).toFixed(1) })}</span>
      ) : null,
    ],
    [
      t("plan.rack.inlet"),
      stats?.inlet != null ? <span className={inkOf(toneOf(stats.inlet, heat))}>{Math.round(stats.inlet)} °C</span> : null,
    ],
  ];
  return (
    <>
      <div className="mb-4">
        <div className="mb-1.5 flex items-baseline justify-between text-ink-2">
          <span>{t("plan.rack.units")}</span>
          <span className="text-ink">
            {rack.used_u} / {rack.height_u} U
          </span>
        </div>
        <div className="track flex h-1.5" role="img" aria-label={t("plan.units.share", { pct })}>
          <Level pct={pct} />
        </div>
      </div>
      <dl className="grid grid-cols-[110px_1fr] gap-x-4 gap-y-2">
        {rows
          .filter(([, v]) => v != null)
          .map(([k, v]) => (
            <div key={k} className="contents">
              <dt className="text-ink-3">{k}</dt>
              <dd className="min-w-0">{v}</dd>
            </div>
          ))}
      </dl>
      {!editing && <Unwell devices={mine} />}
      {links && <LinkedRacks links={links} room={rack.room_id} onPick={onPick} />}
      {/* How its power and its air went, while the plan is looked at and not drawn. */}
      {!editing && (
        <div className="mt-5 empty:hidden">
          <PlaceTrend place={{ rack: rack.id }} hours={24} stacked />
        </div>
      )}
      <div className="mt-5 grid grid-cols-2 gap-3">
        {(["front", "rear"] as const).map((face) => (
          <div key={face}>
            <div className="mb-1.5 text-ink-3">{t(`rack.${face}`)}</div>
            <Elevation height={rack.height_u} fit={fit} devices={byId} face={face} uh={uh} compact scale="none" />
          </div>
        ))}
      </div>
      <div className="mt-5 flex flex-wrap gap-2">
        {/* Filled while looking, framed while editing: then Save is the one filled button. */}
        <Link to={`/racks/${rack.id}`} className={`btn ${editing ? "" : "btn-primary"}`}>
          {t("plan.rack.open")}
        </Link>
        {operator && (
          <button className="btn" onClick={() => onAdd(rack)}>
            <Plus size={14} /> {t("devices.add")}
          </button>
        )}
        {/* While editing, its fields and their buttons stand above. */}
        {operator && !editing && (
          <button className="btn" onClick={() => onEdit(rack)}>
            {t("action.edit")}
          </button>
        )}
      </div>
    </>
  );
}
