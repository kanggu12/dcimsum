// The tools the plan is drawn with, in a rail at the left of the drawing, and what each can be
// set to, in the side panel. On a phone the rail is a strip under the toolbar that scrolls.
import { AirVent, ArrowRight, BatteryCharging, Box as BoxIcon, BrickWall, Columns3, DoorOpen, Fan, Grip, Image as ImageIcon, MousePointer2, PanelsTopLeft, Pilcrow, Radar, RulerDimensionLine, SquareDashed, SquareX, TrainTrack, TrendingUp } from "lucide-react";
import { memo, useEffect, useRef, type ReactNode } from "react";
import { Status } from "../../components/Bits";
import { Combo, Field, Toggle } from "../../components/Fields";
import { useT } from "../../i18n";
import { Facing, NumField, WordField } from "./Choice";
import { statuses } from "./forms";
import { runs, tools, type Choices, type ObjectKind, type RackChoice, type ThingChoice, type ToolId } from "./tools";

// toolWord is the name of a tool; one that draws a thing is named by the thing.
export const toolWord = (id: ToolId) => (id === "select" || id === "rack" || id === "measure" || id === "picture" ? `plan.tool.${id}` : `plan.obj.${id}`);

export const icons: Record<ToolId, typeof BoxIcon> = {
  select: MousePointer2,
  rack: Columns3,
  wall: BrickWall,
  zone: SquareDashed,
  door: DoorOpen,
  column: SquareX,
  cooling: AirVent,
  ups: BatteryCharging,
  other: BoxIcon,
  label: Pilcrow,
  tile: Grip,
  tray: TrainTrack,
  panel: PanelsTopLeft,
  fan: Fan,
  sensor: Radar,
  ramp: TrendingUp,
  arrow: ArrowRight,
  measure: RulerDimensionLine,
  picture: ImageIcon,
};

// high is the room the tools have: in a low window their lines stand closer, and in one lower yet
// the tools are signs two by two, as the last of them were cut off with nothing to say so.
export const Rail = memo(function Rail({ tool, onTool, strip, high = Infinity }: { tool: ToolId; onTool: (t: ToolId) => void; strip: boolean; high?: number }) {
  const { t } = useT();
  const list = useRef<HTMLDivElement>(null);
  // In the strip the tool in hand is kept in sight, whichever way it was taken up.
  useEffect(() => {
    if (strip) list.current?.querySelector('[aria-pressed="true"]')?.scrollIntoView({ block: "nearest", inline: "nearest" });
  }, [tool, strip]);
  const line = Math.min(30, Math.floor(high / tools.length));
  const pairs = !strip && line < 22;
  return (
    <div
      ref={list}
      role="group"
      aria-label={t("plan.tools")}
      className={strip ? // The edge fades, as more tools stand past it; the last one scrolls clear of the fade.
        "-mx-2.5 flex basis-[calc(100%+20px)] gap-1 overflow-x-auto pr-9 pl-2.5 [mask-image:linear-gradient(90deg,#000_calc(100%-32px),transparent)] [scrollbar-width:none]" : pairs ? "grid grid-cols-2 gap-x-1" : "flex flex-col"}
    >
      {tools.map(({ id, key }) => {
        const Icon = icons[id];
        const on = tool === id;
        return (
          <button
            key={id}
            type="button"
            aria-pressed={on}
            onClick={() => onTool(id)}
            aria-label={pairs ? t(toolWord(id)) : undefined}
            title={pairs ? t(toolWord(id)) : undefined}
            // The tool in hand is a block of ink, as the page one is on is in the menu.
            style={{ height: strip ? 30 : pairs ? Math.min(30, Math.floor(high / Math.ceil(tools.length / 2))) : line }}
            className={`flex flex-none items-center gap-2.5 px-2.5 text-left whitespace-nowrap transition-colors duration-150 ${strip ? "" : "w-full"} ${
              on ? "bg-[var(--ink)] font-semibold text-[var(--desk)]" : "text-ink hover:bg-[var(--hover)]"
            }`}
          >
            <Icon size={16} className="flex-none" />
            {pairs ? <span className="flex-1" /> : <span className="flex-1">{t(toolWord(id))}</span>}
            {!strip && <span className={`mono text-xs ${on ? "" : "text-ink-2"}`}>{key || (id === "select" ? "Esc" : "")}</span>}
          </button>
        );
      })}
    </div>
  );
});

// ToolPanel is what the tool in hand is set to: how to use it in a line, its sizes, the name the
// next thing gets, and a button that puts one down without a drag.
export function ToolPanel({
  tool,
  choices,
  first,
  label,
  onRack,
  onThing,
  onPlace,
}: {
  tool: ToolId;
  choices: Choices;
  // first is the name the next rack gets, and label the words of the next thing.
  first: string;
  label: string;
  onRack: (c: Partial<RackChoice>) => void;
  onThing: (kind: ObjectKind, c: Partial<ThingChoice>) => void;
  onPlace: () => void;
}) {
  const { t } = useT();
  const how = (key: string): ReactNode => <p className="text-ink-2">{t(key)}</p>;
  if (tool === "measure") return how("plan.how.measure");
  // The picture's is PicturePanel.
  if (tool === "select" || tool === "picture") return null;
  if (tool === "rack") {
    const c = choices.rack;
    return (
      <div className="flex flex-col gap-5">
        {how("plan.how.rack")}
        <div className="grid grid-cols-2 gap-4">
          <WordField label={t("plan.rack.first")} value={first} onSet={(name) => onRack({ name })} />
          <NumField label={t("plan.rack.count")} unit={t("plan.rack.count.unit")} min={1} max={200} step={1} value={c.count} onSet={(count) => onRack({ count })} />
        </div>
        <button type="button" className="btn" onClick={onPlace}>
          {t("plan.rack.place", { n: c.count })}
        </button>
        <div className="grid grid-cols-2 gap-4 border-t border-line pt-5">
          <NumField label={t("plan.rack.width")} min={100} max={3000} value={c.size.w} onSet={(w) => onRack({ size: { ...c.size, w } })} />
          <NumField label={t("plan.rack.depth")} min={100} max={3000} value={c.size.d} onSet={(d) => onRack({ size: { ...c.size, d } })} />
          <NumField label={t("plan.rack.height")} unit="U" min={1} max={100} step={1} value={c.height} onSet={(height) => onRack({ height })} />
          <NumField label={t("plan.rack.gap")} min={0} max={5000} value={c.gap} onSet={(gap) => onRack({ gap })} />
          <NumField label={t("plan.rack.aisle")} min={0} max={10000} step={100} value={c.aisle} onSet={(aisle) => onRack({ aisle })} />
          <Field label={t("plan.rack.status")}>
            {(id) => <Combo id={id} value={c.status ?? "active"} onChange={(status) => onRack({ status })} options={statuses.map((x) => ({ value: x, label: <Status status={x} />, text: t(`status.${x}`) }))} />}
          </Field>
        </div>
        <Facing label={t("plan.face")} value={c.rotation} onSet={(rotation) => onRack({ rotation })} />
        <Toggle checked={c.pair} onChange={(pair) => onRack({ pair })} label={t("plan.rack.pair")} />
      </div>
    );
  }
  const c = choices.things[tool];
  return (
    <div className="flex flex-col gap-5">
      {how(tool === "wall" ? "plan.how.wall" : tool === "tray" ? "plan.how.tray" : tool === "arrow" ? "plan.how.arrow" : tool === "label" ? "plan.how.label" : "plan.how.thing")}
      {tool !== "wall" && tool !== "column" && tool !== "arrow" && <WordField label={t("plan.obj.name")} optional={tool !== "label"} mono={false} value={label} placeholder={t(`plan.obj.${tool}.example`)} onSet={(v) => onThing(tool, { label: v })} />}
      <div className="grid grid-cols-2 gap-4">
        {runs(tool) ? (
          <>
            <NumField label={t("plan.wall.length")} min={100} max={100000} value={c.size.w} onSet={(w) => onThing(tool, { size: { ...c.size, w } })} />
            <NumField label={t(tool === "wall" ? "plan.wall.thick" : "plan.obj.width")} min={10} max={2000} value={c.size.d} onSet={(d) => onThing(tool, { size: { ...c.size, d } })} />
          </>
        ) : tool === "door" ? (
          // A leaf is as deep as it is wide: it sweeps that much floor.
          <NumField label={t("plan.obj.width")} min={300} max={5000} value={c.size.w} onSet={(w) => onThing(tool, { size: { w, d: w } })} />
        ) : (
          <>
            <NumField label={t("plan.obj.width")} min={10} max={100000} value={c.size.w} onSet={(w) => onThing(tool, { size: { ...c.size, w } })} />
            <NumField label={t("plan.obj.depth")} min={10} max={100000} value={c.size.d} onSet={(d) => onThing(tool, { size: { ...c.size, d } })} />
          </>
        )}
      </div>
      <button type="button" className="btn" onClick={onPlace}>
        {t("plan.place")}
      </button>
    </div>
  );
}
