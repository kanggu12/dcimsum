// The plan's side panel: docked to the right edge of the window beside the drawing (at the
// bottom on a phone), opaque, as everything read is. Its head holds the save of the plan when
// moves wait to be saved, so the button is always in the same place and never floats over the
// drawing; its body is what is picked: a rack with its numbers and a small elevation, a floor
// object, or several things.
import { RotateCw, Trash2, X } from "lucide-react";
import { useMemo, type ReactNode } from "react";
import { Link } from "react-router";
import type { S } from "../../api/client";
import { Level, Status } from "../../components/Bits";
import { Elevation } from "../../components/Elevation";
import { can } from "../../components/Header";
import { useT } from "../../i18n";
import { fitRack } from "../../lib/rackfit";
import { nameOf, type Item } from "./Drawing";
import { HOT, WARM, type RackStats } from "./paint";

export function SidePanel({
  me,
  narrow,
  width,
  editing,
  picked,
  stats,
  devices,
  changes,
  saving,
  onSave,
  onDiscard,
  onClose,
  onTurn,
  onDelete,
  onEditRack,
  onEditObject,
  onPick,
}: {
  me: S["Me"];
  narrow: boolean;
  width: number;
  editing: boolean;
  picked: Item[];
  stats: Map<number, RackStats>;
  devices: S["Device"][];
  changes: Item[];
  saving: boolean;
  onSave: () => void;
  onDiscard: () => void;
  onClose: () => void;
  onTurn: () => void;
  onDelete: () => void;
  onEditRack: (r: S["Rack"]) => void;
  onEditObject: (o: S["RoomObject"]) => void;
  onPick: (key: string) => void;
}) {
  const { t } = useT();
  const operator = can(me, "operator");
  const one = picked.length === 1 ? picked[0]! : null;

  let title: ReactNode;
  let body: ReactNode;
  if (one?.rack) {
    title = (
      <span className="flex items-center gap-2.5">
        <span className="mono text-[17px]">{one.rack.name}</span>
      </span>
    );
    body = <RackBody rack={one.rack} stats={stats.get(one.rack.id)} devices={devices} editing={editing} operator={operator} onEdit={onEditRack} onDelete={onDelete} />;
  } else if (one?.obj) {
    const o = one.obj;
    title = o.label || t(`plan.obj.${o.kind}`);
    body = (
      <>
        <dl className="grid grid-cols-[110px_1fr] gap-x-4 gap-y-2.5">
          <dt className="text-ink-3">{t("plan.obj.kind")}</dt>
          <dd>{t(`plan.obj.${o.kind}`)}</dd>
          <dt className="text-ink-3">{t("plan.size")}</dt>
          <dd>{t("plan.mm", { w: o.w_mm, d: o.d_mm })}</dd>
        </dl>
        {editing && (
          <div className="mt-5 flex gap-2">
            <button className="btn" onClick={() => onEditObject(o)}>
              {t("action.edit")}
            </button>
            <button className="btn btn-danger" onClick={onDelete}>
              {t("action.delete")}
            </button>
          </div>
        )}
      </>
    );
  } else if (picked.length > 1) {
    title = t("plan.picked", { n: picked.length });
    body = (
      <>
        <ul className="flex flex-wrap gap-1.5">
          {picked.map((i) => (
            <li key={i.key}>
              <button className="tag mono hover:border-line-2 hover:text-ink" onClick={() => onPick(i.key)}>
                {nameOf(i, t)}
              </button>
            </li>
          ))}
        </ul>
        {editing && (
          <div className="mt-5 flex gap-2">
            <button className="btn" onClick={onTurn}>
              <RotateCw size={14} /> {t("plan.turn")}
            </button>
            <button className="btn btn-danger" onClick={onDelete}>
              <Trash2 size={14} /> {t("action.delete")}
            </button>
          </div>
        )}
      </>
    );
  } else if (changes.length === 0) {
    // Editing with nothing picked: the panel says what picking does, and keeps its place.
    title = t("plan.edit");
    body = (
      <div className="flex flex-col gap-2 text-ink-2">
        <p>{t("plan.panel.none")}</p>
        <p>{t("plan.panel.none_many")}</p>
      </div>
    );
  } else {
    title = t("plan.changes");
    body = (
      <ul className="flex flex-col gap-1.5">
        {changes.map((i) => (
          <li key={i.key}>
            <button className="mono text-left hover:underline" onClick={() => onPick(i.key)}>
              {nameOf(i, t)}
            </button>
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
      {editing && changes.length > 0 && (
        // The save of the plan, at the head of the panel.
        <div className="flex items-center gap-2 border-b border-line bg-[var(--panel-2)] px-5 py-2.5">
          <span className="dot dot-info" />
          <span className="min-w-0 flex-1 truncate">{t("plan.unsaved", { n: changes.length })}</span>
          <button className="btn btn-sm" onClick={onDiscard} disabled={saving}>
            {t("plan.discard")}
          </button>
          <button className="btn btn-sm btn-primary" onClick={() => onSave()} disabled={saving}>
            {saving ? t("action.saving") : t("action.save")}
          </button>
        </div>
      )}
      {/* 19 px over the name: its baseline then stands on the line of the room's name in the
          bar over the plan beside it (top 12, padding 10, a 20 px line). */}
      <header className="flex items-start gap-3 px-5 pt-[19px] pb-3">
        {/* What is picked names the panel at a size of its own, over the panel's 13 px rows. */}
        <h2 className="min-w-0 flex-1 truncate text-[17px] leading-6">{title}</h2>
        {picked.length > 0 && (
          <button className="btn btn-quiet btn-icon -mt-1 -mr-2" onClick={onClose} aria-label={t("action.close")} title={t("action.close")}>
            <X size={16} />
          </button>
        )}
      </header>
      <div className="min-h-0 flex-1 overflow-y-auto px-5 pb-5">{body}</div>
    </aside>
  );
}

// RackBody is a rack at a glance: its state, its numbers, its two faces small, and the way to
// its own page.
function RackBody({
  rack,
  stats,
  devices,
  editing,
  operator,
  onEdit,
  onDelete,
}: {
  rack: S["Rack"];
  stats?: RackStats;
  devices: S["Device"][];
  editing: boolean;
  operator: boolean;
  onEdit: (r: S["Rack"]) => void;
  onDelete: () => void;
}) {
  const { t } = useT();
  const mine = useMemo(() => devices.filter((d) => d.rack_id === rack.id), [devices, rack.id]);
  const fit = useMemo(() => fitRack(rack.height_u, mine), [rack.height_u, mine]);
  const byId = useMemo(() => new Map(mine.map((d) => [d.id, d])), [mine]);
  const pct = rack.height_u ? Math.round((100 * rack.used_u) / rack.height_u) : 0;
  // Small enough that the whole rack fits beside the plan without scrolling much.
  const uh = Math.max(4, Math.min(8, Math.floor(330 / rack.height_u)));
  const rows: [string, ReactNode][] = [
    [t("plan.rack.status"), <Status status={rack.status} />],
    [t("plan.rack.row"), rack.row_label ? <span className="mono">{rack.row_label}</span> : null],
    [t("plan.size"), <span>{t("plan.rack.size", { w: rack.width_mm, d: rack.depth_mm, u: rack.height_u })}</span>],
    [t("plan.rack.devices"), <span>{rack.devices}</span>],
    [t("plan.rack.failed"), stats && stats.failed > 0 ? <span className="text-bad">{stats.failed}</span> : null],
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
      stats?.inlet != null ? <span className={`${stats.inlet > HOT ? "text-bad" : stats.inlet > WARM ? "text-warn" : ""}`}>{Math.round(stats.inlet)} °C</span> : null,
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
          <button className="btn" onClick={() => onEdit(rack)}>
            {t("action.edit")}
          </button>
        )}
        {operator && editing && (
          <button className="btn btn-danger" onClick={onDelete}>
            {t("action.delete")}
          </button>
        )}
      </div>
    </>
  );
}
