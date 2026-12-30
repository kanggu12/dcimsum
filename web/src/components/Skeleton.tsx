// Skeletons: while a page waits for the server, soft blocks stand where its parts will be, so a
// reload or a first visit shows the page's shape at once and nothing jumps when it comes. The
// light passing over them is app.css's .skeleton; what replaces them fades in (useArrive).
//
// The shapes of whole pages live here, not in the pages: the shell shows them while a page's
// code is still loading (App.tsx), and a page shows the same one while its data is on the way,
// so the two waits look like one. Kept here, they do not pull the pages into the first download.
import { useMemo, useState, type CSSProperties, type ReactNode } from "react";
import { useLocation } from "react-router";
import { useMe } from "../api/queries";
import { useT } from "../i18n";
import { dealt } from "../lib/columns";
import type { View } from "../lib/rackview";
import { useUnit } from "../lib/unit";
import { PageHead } from "./Bits";
import { useWidth } from "./Chart";
import { can } from "./Header";

// How long the blocks on the page have stood there, in ms. They are seen only after a moment (.skeleton in app.css), and
// those that take the place of others (a page's own, of what stood there while its code came) go on where those were:
// begun anew they went out and came again. Read once for all that are drawn together.
let clock = { read: -Infinity, ran: 0 };
function ran(): number {
  const now = performance.now();
  if (now - clock.read < 8) return clock.ran;
  const el = [...document.querySelectorAll<HTMLElement>(".skeleton")].find((x) => x.offsetWidth > 0);
  const fade = el?.getAnimations().find((a) => (a as CSSAnimation).animationName === "fade-in");
  clock = { read: now, ran: !el ? 0 : fade ? Number(fade.currentTime) || 0 : 1000 };
  return clock.ran;
}
const useWaited = (): CSSProperties | undefined => {
  const [since] = useState(ran);
  return since > 0 ? { animationDelay: `${Math.round(160 - since)}ms` } : undefined;
};

// Sk is one block. w and h are CSS lengths; a number is pixels. Its corners are .skeleton's small
// ones; r rounds it otherwise, only for what is round itself (a status dot).
export function Sk({ w = "100%", h = 12, r, className = "", style }: { w?: number | string; h?: number | string; r?: number | string; className?: string; style?: CSSProperties }) {
  const waited = useWaited();
  return <span aria-hidden="true" className={`skeleton ${className}`} style={{ width: w, height: h, borderRadius: r, ...waited, ...style }} />;
}

// SkText is a block in a line of words. The line keeps the height of the words it stands for
// (whatever line height it is in), so a line of facts is as tall while it waits as when filled:
// a bare block of 10 px made the head 10 px shorter, and the page under it jumped.
export function SkText({ w = 120, h = 10, className = "" }: { w?: number | string; h?: number; className?: string }) {
  return (
    // A line of its own: in a flex row it is the item, and its line box the height of the words.
    <span aria-hidden="true" className={`block min-w-0 ${className}`}>
      {/* An inline block in that line: the line stays as tall as its text would be round it. */}
      <Sk w={w} h={h} style={{ display: "inline-block", verticalAlign: "middle", maxWidth: "100%" }} />
    </span>
  );
}

// SkButton is a button's place: as tall as a button, so a head whose buttons wrap under the title
// on a phone is as tall waiting as with them. The height is .btn's own (and .btn-sm's, and
// .btn-icon's width), so it follows the buttons wherever app.css sets them, a touch screen
// included; .skeleton, written outside the layers, gives it its fill and its small corners over
// the button's, and the edge is made clear. Nothing to press: the pointer goes through.
export function SkButton({ w = 96, small = false, icon = false, className = "" }: { w?: number | string; small?: boolean; icon?: boolean; className?: string }) {
  const waited = useWaited();
  // The button's classes for its size, then the block's look over them.
  const size = `btn ${small ? "btn-sm" : ""} ${icon ? "btn-icon" : ""}`;
  // An icon button is as wide as .btn-icon makes it; any other as wide as asked.
  return <span aria-hidden="true" className={`${size} skeleton pointer-events-none flex-none border-transparent ${className}`} style={{ width: icon ? undefined : w, ...waited }} />;
}

// SkField is a field's place: as tall as .field makes a field, the same way SkButton is a button's.
export function SkField({ w = 180, className = "" }: { w?: number | string; className?: string }) {
  const waited = useWaited();
  return <span aria-hidden="true" className={`field skeleton pointer-events-none flex-none border-transparent ${className}`} style={{ width: w, ...waited }} />;
}

// arrive fades in what took a skeleton's place (lib/enter.ts). Once in, the part's own opacity is its own again: a list is
// dimmed while its next page comes.
const arrive = "arrive";

// useArrive gives the class that fades in a part once its data has come: only when the part was
// first drawn waiting, so a page whose data was already kept comes in with the page and not a
// beat after it, and only once, since the class then stays and its animation does not run again.
export function useArrive(ready: boolean): string {
  // Read once, when the part is first drawn: was it waiting then?
  const [waited] = useState(!ready);
  // Faded in when it waited and has come; otherwise nothing to add.
  return waited && ready ? arrive : "";
}

// Widths that differ from row to row and column to column, so the rows read as text and not
// as a grid of bars; fixed, so a reload draws the same shape.
const widths = [72, 56, 84, 64, 48, 78, 60, 88, 52, 70];
const width = (row: number, col: number) => `${widths[(row * 3 + col * 7) % widths.length]}%`;

// A column of skeleton rows: its cell's class, and a width in pixels for a column that is only as
// wide as what is in it (w-[1%]), where a block as a share of the column would be nothing. A
// width of 0 leaves the cell empty: a column of buttons only some rows have.
export type Col = string | { cls?: string; w: number };

// SkeletonRows fills a table's body while its rows are on their way: rows as tall as real ones,
// a block in each cell. Put it in the <tbody> for as long as the query has no data. cols is the
// number of columns, or each column's cell class: a column the table hides on a phone
// ("hidden md:table-cell") is hidden here too, so the blocks stand under their headings, and a
// column of numbers ("num") has its block at the right.
export function SkeletonRows({ cols, rows = 8 }: { cols: number | Col[]; rows?: number }) {
  const { t } = useT();
  // One class (and width, when given) per column; a bare count is that many plain columns.
  const cells = (typeof cols === "number" ? Array.from({ length: cols }, () => "") : cols).map((c) => (typeof c === "string" ? { cls: c, w: undefined } : { cls: c.cls ?? "", w: c.w }));
  return (
    <>
      {Array.from({ length: rows }, (_, r) => (
        // Not a row to point at: no hover light on what is not there yet.
        <tr key={r} aria-hidden={r > 0 ? "true" : undefined} className="pointer-events-none">
          {cells.map(({ cls, w }, c) => (
            <td key={c} className={cls}>
              {/* The first cell says it, once, for a screen reader. */}
              {r === 0 && c === 0 && <span className="sr-only">{t("loading")}</span>}
              {/* A number stands at the right of its column, so its block does too. */}
              {w !== 0 && <Sk w={w ?? width(r, c)} h={10} className={`max-w-[220px] ${cls.split(" ").includes("num") ? "ml-auto" : ""}`} />}
            </td>
          ))}
        </tr>
      ))}
    </>
  );
}

// SkeletonHead is a page's head while it waits: PageHead itself (components/Bits.tsx) with blocks
// in it, so it is as tall and spaced as the head that follows, whatever PageHead becomes: the
// title's line, the line of facts under it, and the buttons on the right, which go under the
// title on a phone as the real ones do. title is a width for a block, or the title
// itself when the page knows it before its data. narrow is what a phone has of the facts on a
// second line: the way to take photos, which only a pointer of a finger has (photos/album.tsx).
export function SkeletonHead({ title = 220, facts = 300, narrow, actions = [] }: { title?: number | ReactNode; facts?: number | false; narrow?: number; actions?: (number | string)[] }) {
  return (
    <PageHead
      title={
        typeof title === "number" ? (
          // A block in the title's line, which keeps the height of its words whatever their size.
          <SkText w={title} h={18} className="max-w-full" />
        ) : (
          title
        )
      }
      // The facts' line keeps the height of its words.
      facts={
        facts !== false && (
          <>
            <SkText w={facts} />
            {narrow && matchMedia("(pointer: coarse)").matches && <SkText w={narrow} className="sm:hidden" />}
          </>
        )
      }
      // The buttons' places, as wide as the buttons that come.
      actions={actions.length > 0 && actions.map((w, i) => <SkButton key={i} w={w} />)}
    />
  );
}

// SkeletonPanel is a panel of lines: a heading, then rows of text.
export function SkeletonPanel({ lines = 5, className = "" }: { lines?: number; className?: string }) {
  return (
    <div className={`panel p-5 ${className}`}>
      <Sk w={140} h={14} />
      <div className="mt-4 flex flex-col gap-3">
        {Array.from({ length: lines }, (_, i) => (
          <Sk key={i} w={width(i, 1)} h={10} />
        ))}
      </div>
    </div>
  );
}

// longTabs are the tabs of a device that are longer than the window, with their parts in a line over them (Jump.tsx), and SkJump
// is that line while the page waits.
export const longTabs: ReadonlySet<string> = new Set(["overview", "trends", "hardware", "software", "network", "bmc"]);
export const SkJump = () => (
  <div className="jump" aria-hidden="true">
    <span className="flex items-center gap-6">
      {[56, 72, 48, 64].map((w) => (
        <Sk key={w} w={w} h={10} />
      ))}
    </span>
  </div>
);

// SkeletonTabs is the row of a page's tabs (components/Tabs.tsx): 36 px words over a hairline.
function SkeletonTabs({ n = 4 }: { n?: number }) {
  return (
    <div className="mb-4 flex items-center gap-6 border-b border-line">
      {Array.from({ length: n }, (_, i) => (
        // Each as tall as a tab, so the row and its line stand where the tabs' will.
        <span key={i} className="flex h-9 items-center">
          <Sk w={i === 0 ? 84 : 64} h={10} />
        </span>
      ))}
    </div>
  );
}

// SkeletonFilters is a list's row of search and filters: fields, 12 px over the list.
function SkeletonFilters() {
  return (
    <div className="mb-3 flex flex-wrap items-center gap-2.5">
      {/* The search, the whole row on a phone as most lists have it. */}
      <SkField w={300} className="max-sm:w-full!" />
      {/* Two filters beside it from sm up; on a phone they are in a sheet or the next row. */}
      <span className="hidden gap-2 sm:flex">
        <SkField w={180} />
        <SkField w={150} />
      </span>
    </div>
  );
}

// SkeletonTable is a list's panel with a table in it: headings and rows. The first three
// columns at any width and the others from md up, as the lists drop their side columns on a
// phone.
function SkeletonTable({ cols, rows = 12 }: { cols: number; rows?: number }) {
  const cells = Array.from({ length: cols }, (_, c) => (c < 3 ? "" : "hidden md:table-cell"));
  return (
    <div className="panel overflow-hidden">
      <table className="table">
        <thead>
          <tr>
            {cells.map((cls, c) => (
              <th key={c} className={cls}>
                <Sk w={c === 0 ? 80 : 56} h={8} />
              </th>
            ))}
          </tr>
        </thead>
        <tbody>
          <SkeletonRows cols={cells} rows={rows} />
        </tbody>
      </table>
    </div>
  );
}

// TileColumns stands tiles of names and values in as many columns as there is room for, each
// as tall as its lines; the last of a column goes on to where the longest column ends. lines is how
// many lines a tile has: its head, padding and frame are 65 px, and a line 30 with the gap over it.
const TILE = 330;
export function TileColumns({ tiles }: { tiles: { key: string; lines: number; tile: ReactNode }[] }) {
  const [box, width] = useWidth<HTMLDivElement>();
  // Five make the longest tile the length of a column: more would only leave the others empty.
  const n = Math.max(1, Math.min(5, Math.ceil(tiles.length / 2), Math.floor((width + 16) / (TILE + 16))));
  const tall = tiles.map((x) => x.lines).join();
  const columns = useMemo(() => dealt(tall ? tall.split(",").map((x) => 65 + 30 * Number(x)) : [], n), [tall, n]);
  return (
    <div ref={box} data-flow className="grid gap-4" style={{ gridTemplateColumns: `repeat(${n}, minmax(0, 1fr))` }}>
      {width > 0 && columns.map((c, n) => (
        <div key={n} className="flex min-w-0 flex-col gap-4">
          {c.map((i) => (
            <div key={tiles[i]!.key} data-flow-key={tiles[i]!.key} className="flex flex-col last:flex-1">
              {tiles[i]!.tile}
            </div>
          ))}
        </div>
      ))}
    </div>
  );
}

// SkeletonTiles are the tiles of the settings page: a heading with its button, then lines of names and
// values, as many as each of its groups has, and the way to the import under them.
const settingsLines = [2, 12, 3, 3, 3, 18, 12, 5, 3];
export function SkeletonTiles() {
  const tile = (i: number, lines: number, className = "") => (
    <div className={`panel flex flex-col px-4 pt-5 pb-[15px] sm:px-5 ${className}`}>
      {/* The heading and the small Edit button, 12 px over the lines. */}
      <div className="mb-3 flex items-center gap-3">
        <span className="flex-1">
          <Sk w={110} h={14} />
        </span>
        <SkButton w={41} small />
      </div>
      <div className="grid grid-cols-[1fr_auto] gap-x-4 gap-y-2.5">
        {Array.from({ length: lines }, (_, r) => (
          <div key={r} className="contents">
            <SkText w={width(r, i)} />
            <SkText w={48} />
          </div>
        ))}
      </div>
    </div>
  );
  return (
    <>
      <TileColumns tiles={settingsLines.map((lines, i) => ({ key: String(i), lines, tile: tile(i, lines, "flex-1") }))} />
      {tile(settingsLines.length, 1, "mt-4")}
    </>
  );
}

// SkeletonRooms is the plan's list of rooms: a site's heading and its rooms as cards, each a
// floor drawn small over its name and fill (pages/plan/Rooms.tsx).
export function SkeletonRooms() {
  return (
    <section>
      {/* The site's name and count, 12 px over its cards. */}
      <div className="mb-3 flex h-[22px] items-center gap-3">
        <Sk w={120} h={14} />
        <Sk w={56} h={10} />
      </div>
      {/* Three cards, in the columns three rooms have there. */}
      <ul className="grid gap-4 sm:grid-cols-2 xl:grid-cols-3">
        {Array.from({ length: 3 }, (_, i) => (
          <li key={i} className="panel flex flex-col">
            {/* The floor on its desk: 150 px, as three rooms draw it, with 16 px round it. */}
            <div className="border-b border-line bg-[var(--desk)] p-4">
              <Sk h={150} />
            </div>
            {/* The name and size, the racks and units, and the fill bar. */}
            <div className="flex flex-col gap-2.5 px-4 pt-3 pb-4">
              <SkText w={width(i, 0)} />
              <SkText w={width(i, 2)} />
              <Sk h={6} />
            </div>
          </li>
        ))}
      </ul>
    </section>
  );
}

// SkeletonElevation is a rack face while its devices come: a block as tall as the drawing will
// be, beside the scale's column. On a phone the page folds each run of three or more empty units
// into one row, so the drawing is shorter than the rack, by how its devices stand, which is not
// known yet. folded is the rows guessed for it then: by default a dozen.
export function SkeletonElevation({ height, folded = 12 }: { height: number; folded?: number }) {
  // As high as the drawing will have its units.
  const uh = useUnit(height);
  // The drawing's height, its units (or rows) and its frame's two edges, wide and on a phone.
  const tall = { "--rack-h": `${height * uh + 2}px`, "--fold-h": `${Math.min(height, folded) * uh + 2}px` } as CSSProperties;
  return (
    <div className="flex items-start">
      {/* The unit numbers' column: the face lines up under its heading as the drawing does. */}
      <div className="w-7 flex-none" />
      <span aria-hidden="true" className="skeleton h-(--fold-h) min-w-0 flex-1 lg:h-(--rack-h)" style={tall} />
    </div>
  );
}

// SkeletonRackList is the list beside a rack's faces while the devices come: a row per device,
// each a light and a name, as tall as the rows will be.
export function SkeletonRackList({ rows = 8 }: { rows?: number }) {
  return (
    <ul className="min-h-0 flex-1 pb-2" aria-hidden="true">
      {Array.from({ length: rows }, (_, i) => (
        // 32 px, as a device's row there.
        <li key={i} className="flex h-8 items-center gap-2.5 px-4">
          {/* The status dot: round, as the dot itself is. */}
          <Sk w={8} h={8} r={999} />
          <Sk w={width(i, 0)} h={10} className="max-w-[160px]" />
        </li>
      ))}
    </ul>
  );
}

// What the plates of a rack can say (views in lib/rackview.ts, which the first download does not
// need).
const rackViews = ["model", "issues", "load", "power", "temp", "weight", "role", "drift"] as const satisfies readonly View[];

// SkeletonRack is a rack's page before the rack is read: its head, the front and the rear as
// tall as a rack of `height` units, and the list of devices beside them.
export function SkeletonRack({ operator = false, height = 42 }: { operator?: boolean; height?: number }) {
  const { t } = useT();
  return (
    <>
      {/* The buttons: more, and for an operator Collect, Edit and Add device. An operator with a phone or
          a tablet has the way to take photos among the facts. */}
      <SkeletonHead title={150} facts={380} narrow={operator ? 64 : undefined} actions={operator ? [80, 118, 84, 118] : [80]} />
      {/* The row that chooses what the plates say, and the search of the devices. The choices are
          known before the rack, so they stand there at once, in rows of four on a phone as the row
          itself (Segmented in Fields.tsx) has them. */}
      <div className="mb-4 flex flex-wrap items-center gap-x-6 gap-y-3">
        <div className="grid w-full grid-cols-4 gap-x-2 gap-y-1 text-ink-3 sm:inline-flex sm:w-auto sm:gap-x-4">
          {rackViews.map((v) => (
            <span key={v} className="flex h-7 items-center justify-center border-b-2 border-transparent">
              {t(`rack.view.${v}`)}
            </span>
          ))}
        </div>
        {/* This rack or its row: which of the two comes with the rack. */}
        <div className="flex items-center text-ink-3 max-sm:w-full">
          {(["one", "row"] as const).map((s) => (
            <span key={s} className="btn btn-quiet">
              {t(`rack.scope.${s}`)}
            </span>
          ))}
        </div>
        {/* Undo and redo stand before the search for an operator. */}
        <div className="flex w-full items-center gap-1 sm:ml-auto sm:w-auto" aria-hidden="true">
          {operator && [0, 1].map((i) => <span key={i} className="btn btn-icon invisible flex-none" />)}
          <SkField w={300} className="max-sm:w-full!" />
        </div>
      </div>
      <SkJump />
      {/* The grid of pages/Rack.tsx: two faces and the list. */}
      <div className="grid items-start gap-6 lg:grid-cols-[minmax(260px,1fr)_minmax(260px,1fr)_300px] 3xl:w-[calc(50%-12px)]">
        {(["front", "rear"] as const).map((face) => (
          <section key={face}>
            {/* The face's name is known before the rack; how much is free is not. */}
            <div className="mb-2 flex items-baseline gap-3 pl-7">
              <h2>{t(`rack.${face}`)}</h2>
              <SkText w={56} />
            </div>
            <SkeletonElevation height={height} />
          </section>
        ))}
        {/* The list, level with the drawings' top on a wide screen. */}
        <aside className="panel flex flex-col self-stretch lg:mt-[30px]">
          <h2 className="px-4 pt-3 pb-2">{t("rack.list")}</h2>
          <SkeletonRackList />
          {/* The legend at its foot: three small marks and words, 16 px lines. */}
          <div className="flex gap-x-4 border-t border-line px-4 py-3 text-xs">
            <SkText w={88} />
            <SkText w={72} />
            <SkText w={40} />
          </div>
        </aside>
      </div>
    </>
  );
}

// The tabs of a device's page (pages/Device.tsx), the last for operators only.
const deviceTabs = ["overview", "trends", "hardware", "software", "network", "bmc", "history", "raw"] as const;

// SkeletonDeviceTabs is the device page's row of tabs, drawn as there: their names are known
// before the device is, so they stand in their places at once, the open one underlined.
function SkeletonDeviceTabs({ tab, operator }: { tab: string; operator: boolean }) {
  const { t } = useT();
  return (
    <div className="mb-4 grid grid-cols-4 border-b border-line sm:flex sm:gap-6" aria-hidden="true">
      {deviceTabs
        .filter((x) => x !== "raw" || operator)
        .map((x) => (
          // The classes of the page's own tab, without the hover: nothing to press yet.
          <span
            key={x}
            className={`relative -mb-px flex h-9 min-w-0 items-center justify-center gap-1.5 border-b-2 sm:flex-none sm:justify-start ${
              x === tab ? "border-[var(--accent)] text-ink" : "border-transparent text-ink-2 after:absolute after:inset-x-0 after:-bottom-0.5 after:h-px after:bg-line sm:after:hidden"
            }`}
          >
            {t(`detail.tab.${x}`)}
          </span>
        ))}
    </div>
  );
}

// SkeletonPairs is a panel of names and values under its heading, as the device's Collection
// and About panels: the heading is known, the values are not.
function SkeletonPairs({ title, lines, wide = false }: { title: string; lines: number; wide?: boolean }) {
  return (
    <section className={`panel ${wide ? "mt-4" : "grow"}`}>
      <div className="pane-head">
        <h2>{title}</h2>
      </div>
      {/* Their grid: names in a column of 136 px, lines 10 px apart, three to a row where it goes from
          side to side. */}
      <div className={`grid grid-cols-[136px_minmax(0,1fr)] gap-x-4 gap-y-2.5 border-t border-line px-4 py-4 sm:px-5 ${wide ? "md:grid-cols-[repeat(2,136px_minmax(0,1fr))] xl:grid-cols-[repeat(3,136px_minmax(0,1fr))]" : ""}`}>
        {Array.from({ length: lines }, (_, i) => (
          <div key={i} className="contents">
            <SkText w={72} />
            <SkText w={width(i, 1)} />
          </div>
        ))}
      </div>
    </section>
  );
}

// SkeletonDeviceOverview is a device's first tab while it waits: the record beside what was
// seen on the left, its place and collection on the right, and the notes under both
// (pages/device/OverviewTab.tsx).
export function SkeletonDeviceOverview() {
  const { t } = useT();
  return (
    <>
    {/* What it is doing now, over the two columns: six cells in two rows, as most servers have
        (pages/device/Now.tsx). */}
    <section className="panel mb-4 overflow-hidden">
      <div className="pane-head">
        <h2>{t("now.title")}</h2>
      </div>
      <ul className="-mr-px -mb-px grid border-t border-line-soft sm:grid-cols-2 xl:grid-cols-3">
        {Array.from({ length: 6 }, (_, i) => (
          <li key={i} className="flex h-[180px] flex-col border-r border-b border-line-soft px-4 pt-3.5 pb-4 sm:px-5">
            <span className="flex h-5 items-center">
              <Sk w={56} h={10} />
            </span>
            <span className="mt-0.5 flex h-8 items-center">
              <Sk w={72} h={18} />
            </span>
            {/* The picture of it, at the foot of the cell. */}
            <Sk h={48} className="mt-auto" />
          </li>
        ))}
      </ul>
    </section>
    <div className="grid gap-4 lg:grid-cols-[minmax(0,3fr)_minmax(300px,2fr)] xl:grid-cols-[minmax(0,2fr)_minmax(340px,1fr)]">
      <div className="flex min-w-0 flex-col gap-4">
        <section className="panel grow">
          <div className="pane-head">
            <h2>{t("detail.compare")}</h2>
          </div>
          {/* The table's head and its ten rows, 37 px each with the hairline over it. */}
          <div>
            {Array.from({ length: 11 }, (_, i) => (
              <div key={i} className="flex h-[37px] items-center gap-3 border-t border-line px-4 sm:px-5">
                {/* The name column from sm up, a quarter of the width; on a phone the name is over its values. */}
                <span className="hidden w-[24%] flex-none sm:block">{i > 0 && <Sk w="70%" h={10} />}</span>
                <span className="flex-1">
                  <Sk w={i ? width(i, 1) : 64} h={i ? 10 : 8} className="max-w-[200px]" />
                </span>
                <span className="flex-1">
                  <Sk w={i ? width(i, 2) : 48} h={i ? 10 : 8} className="max-w-[200px]" />
                </span>
              </div>
            ))}
          </div>
        </section>
      </div>
      <div className="flex min-w-0 flex-col gap-4">
        {/* Where it stands: the rack's drawing, 126 px high, beside its front. */}
        <section className="panel">
          <div className="pane-head">
            <h2>{t("detail.seat")}</h2>
          </div>
          <div className="flex gap-5 border-t border-line px-4 pt-4 pb-5 sm:px-5">
            <Sk w={60} h={126} className="flex-none" />
            <div className="flex min-w-0 flex-1 flex-col justify-between">
              <SkText w={90} />
              <Sk h={52} />
              <SkText w={90} />
            </div>
          </div>
        </section>
        <SkeletonPairs title={t("detail.collection")} lines={6} />
      </div>
    </div>
    <SkeletonPairs title={t("detail.about")} lines={12} wide />
    </>
  );
}

// SkeletonSections is one panel of sections, as a device's tabs of facts and a job's page are
// made (Section in pages/device/parts.tsx): each a title on the left (above on a phone) and
// lines beside it.
export function SkeletonSections({ n = 3, lines = 4 }: { n?: number; lines?: number }) {
  return (
    <div className="panel">
      {Array.from({ length: n }, (_, s) => (
        // Section's own frame: 16 px round, a hairline between sections, the title's column 200 px.
        <section key={s} className="border-t border-line px-4 pt-4 pb-4 first:border-t-0 sm:px-5 side:grid side:grid-cols-[200px_minmax(0,1fr)] side:gap-6">
          {/* The title, in a line as tall as h2's. */}
          <div className="mb-3 flex h-[22px] items-center side:mb-0">
            <Sk w={110} h={12} />
          </div>
          {/* The lines, 10 px apart. */}
          <div className="flex min-w-0 flex-col gap-2.5 side:mt-px">
            {Array.from({ length: lines }, (_, i) => (
              <SkText key={i} w={width(i, s)} />
            ))}
          </div>
        </section>
      ))}
    </div>
  );
}

// SkeletonDevice is a device's page before the device is read: its head with the buttons an
// operator has, its tabs, and the open tab's shape.
export function SkeletonDevice({ tab = "overview", operator = false }: { tab?: string; operator?: boolean }) {
  return (
    <>
      {/* Collect now, Edit and Delete for an operator; nothing for a viewer. */}
      <SkeletonHead title={200} facts={400} actions={operator ? [112, 64, 88] : []} />
      <SkeletonDeviceTabs tab={tab} operator={operator} />
      {longTabs.has(tab) && <SkJump />}
      {tab === "overview" ? <SkeletonDeviceOverview /> : <SkeletonSections />}
    </>
  );
}

// SkeletonPaper is the room's paper while the plan waits: one big soft block where the floor
// will be drawn, inset from the area as the drawing fits the room (pages/plan/Editor.tsx). top
// and bottom are how far the drawing's room starts from the area's top and ends from its foot.
export function SkeletonPaper({ top, bottom, left, right }: { top: number; bottom: number; left: number; right: number }) {
  return (
    <div className={`pointer-events-none absolute ${paperIn}`} style={{ top, bottom, left, right }}>
      <Paper />
    </div>
  );
}

// Paper is the block itself, about a room's shape: as wide as the window, it was a slab that
// shrank to a room. paperIn sets it in its place: at the top on a phone, in the middle on a
// wider screen, as the plan sets a room.
const paperIn = "flex items-start justify-center min-[1000px]:items-center";
const Paper = () => (
  <div className="aspect-[4/3] max-h-full w-full min-[1000px]:h-full min-[1000px]:w-auto min-[1000px]:max-w-full">
    <Sk h="100%" />
  </div>
);

// SkeletonLegend is the plan's legend at its place: a card at the left under the toolbar, where
// most rooms have it, or the bar at the bottom left, as tall as the bar with its field. Over the
// shortcuts' strip on a wide screen, at the foot when narrow; narrow says which, or, left out, the
// window's 1000 px, as the plan's.
export function SkeletonLegend({ narrow, aside, top }: { narrow?: boolean; aside?: boolean; top?: number }) {
  if (aside)
    return (
      <div className="glass pointer-events-none absolute left-3 flex w-[220px] flex-col gap-3 rounded-[var(--r-lg)] p-3.5" style={{ top }}>
        <Sk w={56} h={10} />
        <SkField w="100%" />
        {[0, 1, 2, 3].map((i) => (
          <Sk key={i} w="100%" h={18} className="my-[7px]" />
        ))}
      </div>
    );
  const foot = narrow === undefined ? "bottom-3 min-[1000px]:bottom-15" : narrow ? "bottom-3" : "bottom-15";
  return (
    <div className={`glass pointer-events-none absolute left-3 flex items-center gap-4 rounded-[var(--r-lg)] py-2.5 pr-3 pl-3 ${foot}`}>
      {/* The words and the 164 px field, then two entries of the legend. */}
      <Sk w={64} h={10} />
      <SkField w={164} />
      {/* Hidden on a phone with !: .skeleton's own display is written outside the layers. */}
      <Sk w={72} h={10} className="max-sm:hidden!" />
      <Sk w={72} h={10} className="max-sm:hidden!" />
    </div>
  );
}

// SkeletonPlan is a room's plan while its page's code loads: the window under the header, the
// toolbar at the top left, the paper, the legend and the strip of shortcuts, where the plan
// (pages/plan/Editor.tsx) puts them before its room has come. The plan is narrow under 1000 px of
// window (its side panel's 360 px and 640 px of room), so the shape changes there, not at lg.
function SkeletonPlan({ operator }: { operator: boolean }) {
  // A short vertical rule between groups of the toolbar, as the plan's own.
  const sep = <span className="mx-1 h-5 w-px flex-none bg-[var(--glass-line)]" aria-hidden="true" />;
  return (
    <div className="fixed inset-x-0 top-12 bottom-[var(--dock)]">
      {/* A column: the toolbar, then the paper under it, so the paper starts where the toolbar
          ends, however tall its buttons make it. */}
      <div className="pointer-events-none absolute inset-0 flex flex-col">
        {/* The toolbar, in the plan's own frame and 12 px in: one line wide, two when narrow. */}
        <div className="glass m-3 mb-0 flex max-w-[calc(100%-24px)] flex-wrap items-center gap-1.5 self-start rounded-[var(--r-lg)] p-2.5">
          {/* The way back. */}
          <SkButton icon />
          {/* The room's name and size, in lines of the plan's sizes, so the bar is as tall. */}
          <div className="mr-2 min-w-0 leading-tight">
            <div className="text-[15px] leading-5">
              <SkText w={96} h={11} />
            </div>
            <div className="text-xs">
              <SkText w={140} h={8} />
            </div>
          </div>
          {sep}
          {/* 2D and 3D. */}
          <SkButton w={92} />
          {/* Narrow, the rest goes to a second line; wide, a rule, the zoom and Fit. */}
          <div className="h-0 basis-full min-[1000px]:hidden" />
          {/* A flex box, so the rule in it keeps its size (in a plain span it would be inline). */}
          <span className="flex max-[1000px]:hidden">{sep}</span>
          <SkButton w={120} className="max-[1000px]:hidden!" />
          <SkButton w={64} className="max-[1000px]:hidden!" />
          <SkButton icon className="min-[1000px]:hidden!" />
          {/* Edit plan, an operator's. */}
          {operator && (
            <>
              {sep}
              <SkButton w={84} />
            </>
          )}
        </div>
        {/* The paper fills the rest, as the plan fits a room under that toolbar: 12 px under it,
            then 28 px round (56 wide), clear of the legend and the shortcuts below. */}
        <div className={`mx-7 mt-10 mb-[148px] min-h-0 flex-1 min-[1000px]:mr-[46px] min-[1000px]:ml-[290px] min-[1000px]:mt-[58px] min-[1000px]:mb-[106px] ${paperIn}`}>
          <Paper />
        </div>
      </div>
      {/* Where most rooms have the legend: a card at the left of a wide window, the bar at the foot
          of a narrow one. */}
      <div className="min-[1000px]:hidden">
        <SkeletonLegend narrow />
      </div>
      <div className="max-[1000px]:hidden">
        <SkeletonLegend aside top={74} />
      </div>
      {/* The strip of shortcuts along the foot, when the plan is wide. */}
      <div className="glass absolute inset-x-3 bottom-3 hidden h-9 items-center gap-5 rounded-[var(--r-lg)] px-3.5 min-[1000px]:flex">
        {[90, 70, 60, 90, 80].map((w, i) => (
          <Sk key={i} w={w} h={8} />
        ))}
      </div>
    </div>
  );
}

// The shape of each page that loads when first visited, by its address: what kind of page, its
// title when it has one before its data, and its columns for a list.
type Shape =
  // tabs is how many the page has over its list.
  | { kind: "list"; title?: string; filters?: boolean; tabs?: number; cols: number }
  | { kind: "rooms" | "tiles" | "rack" | "plan" | "sections" | "form"; title?: string; tabs?: boolean }
  | { kind: "device"; tab: string };

// shapeOf reads the shape from the address, as App.tsx's routes do.
function shapeOf(path: string, t: (k: string) => string): Shape {
  const [, first = "", second = "", third = ""] = path.split("/");
  switch (first) {
    case "plan":
      return second ? { kind: "plan" } : { kind: "rooms", title: t("nav.plan") };
    case "racks":
      return second ? { kind: "rack" } : { kind: "list", title: t("racks.title"), tabs: 2, filters: true, cols: 8 };
    case "devices":
      return second ? { kind: "device", tab: third || "overview" } : { kind: "list", title: t("devices.title"), tabs: 2, filters: true, cols: 9 };
    case "cables":
      return { kind: "list", title: t("cables.title"), filters: true, cols: 7 };
    case "ip":
      return second ? { kind: "list", cols: 3 } : { kind: "list", title: t("ip.title"), cols: 5 };
    case "drift":
      return { kind: "list", title: t("drift.title"), filters: true, cols: 5 };
    case "jobs":
      return second ? { kind: "sections" } : { kind: "list", title: t("jobs.title"), cols: 9 };
    case "access":
      return { kind: "list", title: t("access.title"), tabs: 4, cols: 6 };
    case "audit":
      return { kind: "list", title: t("audit.title"), filters: true, cols: 4 };
    case "users":
      return { kind: "list", title: t("users.title"), cols: 4 };
    case "settings":
      return { kind: "tiles", title: t("settings.title") };
    case "account":
      return { kind: "form", title: t("account.title"), tabs: true };
    case "import":
      return { kind: "form", title: t("transfer.title") };
  }
  return { kind: "list", cols: 6 };
}

// SkeletonPage is a whole page while it waits. Without a kind it is the page at the address,
// for the shell to show while that page's code loads; with one it is a plain page of that kind.
export function SkeletonPage({ kind, cols = 6 }: { kind?: "table" | "cards" | "detail"; cols?: number }) {
  const { t } = useT();
  const path = useLocation().pathname;
  const me = useMe().data;
  // An operator's pages have buttons in their heads that a viewer's do not.
  const operator = can(me, "operator");
  // A kind asked for is drawn as such; otherwise the address says.
  const shape: Shape = kind === "table" ? { kind: "list", cols } : kind === "cards" ? { kind: "rooms" } : kind === "detail" ? { kind: "sections" } : shapeOf(path, t);
  // The title when the page has one before its data; a block otherwise.
  const title = "title" in shape && shape.title ? shape.title : 220;
  let body: ReactNode;
  switch (shape.kind) {
    case "list":
      body = (
        <>
          <SkeletonHead title={title} facts={120} />
          {shape.tabs && <SkeletonTabs n={shape.tabs} />}
          {shape.filters && <SkeletonFilters />}
          <SkeletonTable cols={shape.cols} />
        </>
      );
      break;
    case "rooms":
      // The site and room buttons are an operator's.
      body = (
        <>
          <SkeletonHead title={title} facts={240} actions={operator ? [84, 112] : []} />
          <SkeletonRooms />
        </>
      );
      break;
    case "tiles":
      body = (
        <>
          <SkeletonHead title={title} facts={260} />
          <SkeletonTiles />
        </>
      );
      break;
    case "rack":
      body = <SkeletonRack operator={operator} />;
      break;
    case "device":
      body = <SkeletonDevice tab={shape.tab} operator={operator} />;
      break;
    case "plan":
      body = <SkeletonPlan operator={operator} />;
      break;
    case "sections":
      body = (
        <>
          <SkeletonHead title={title} facts={320} />
          <SkeletonSections n={2} />
        </>
      );
      break;
    case "form":
      body = (
        <>
          <SkeletonHead title={title} facts={shape.tabs ? 120 : false} />
          {shape.tabs && <SkeletonTabs n={2} />}
          <SkeletonPanel lines={6} />
        </>
      );
      break;
  }
  return (
    // Said once to a screen reader; the blocks themselves are hidden from it.
    <div role="status" aria-live="polite">
      <span className="sr-only">{t("loading")}</span>
      {body}
    </div>
  );
}
