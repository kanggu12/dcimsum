// Cables: every recorded cable as a dense table, both ends first, since "what is plugged into
// this port" is the question people bring here. A cable whose port LLDP sees something else at
// is marked amber at that end. Filters live in the address bar, like the device list's.
import { keepPreviousData, useQuery, useQueryClient } from "@tanstack/react-query";
import { Plus, Search, Trash2, X } from "lucide-react";
import { useEffect, useMemo, useState } from "react";
import { Link, useSearchParams } from "react-router";
import { api, call, ifMatch, type S } from "../api/client";
import { Empty, ErrorNote, PageHead, Pager } from "../components/Bits";
import { DevicePicker } from "../components/DevicePicker";
import { EditSheet, FormSection, useSave } from "../components/EditSheet";
import { Combo, Field, useDebounced } from "../components/Fields";
import { can } from "../components/Header";
import { Confirm, useToast } from "../components/Layer";
import { SkText, SkeletonRows, useArrive } from "../components/Skeleton";
import { useT } from "../i18n";
import { nearestName } from "../lib/colour";
import { pastEnd } from "../lib/route";

const kinds = ["copper", "fiber", "dac", "aoc", "infiniband", "power", "other"] as const;
const statuses = ["connected", "planned", "decommissioning"] as const;
type Kind = (typeof kinds)[number];
const PAGE = 50;

// The light a cable's status shows, in the devices' LED words: connected is lit, planned is a
// dashed ring (not real yet), decommissioning is half lit.
const led: Record<string, string> = { connected: "led-active", planned: "led-planned", decommissioning: "led-decommissioning" };

export function CableStatus({ status }: { status: string }) {
  const { t } = useT();
  return (
    <span className="inline-flex items-center gap-2">
      <span className={`dot ${led[status] ?? ""}`} />
      {t(`cables.status.${status}`)}
    </span>
  );
}

export default function Cables({ me }: { me: S["Me"] }) {
  const { t } = useT();
  const [params, setParams] = useSearchParams();
  const [text, setText] = useState(params.get("q") ?? "");
  const typed = useDebounced(text.trim(), 250);
  // As on the device list: the list asks with the address bar's text, and an address changed by
  // other means puts its text in the field.
  const q = params.get("q") ?? "";
  useEffect(() => {
    if (q !== typed) setText(q);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [q]);
  const [editing, setEditing] = useState<S["Cable"] | "new" | null>(null);
  const operator = can(me, "operator");

  const device = Number(params.get("device")) || 0;
  const kind = (params.get("kind") ?? "") as Kind | "";
  const offset = Number(params.get("offset")) || 0;
  const update = (changes: Record<string, string | number | null>, keepPage = false) => {
    const next = new URLSearchParams(params);
    for (const [k, v] of Object.entries(changes)) {
      if (v === null || v === "" || v === 0) next.delete(k);
      else next.set(k, String(v));
    }
    if (!keepPage) next.delete("offset");
    setParams(next, { replace: true });
  };
  useEffect(() => {
    if (typed !== q) update({ q: typed });
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [typed]);

  const query = { q: q || undefined, device_id: device || undefined, kind: kind || undefined, limit: PAGE, offset };
  const list = useQuery({
    queryKey: ["cables", query],
    queryFn: () => call(api.GET("/cables", { params: { query } })),
    placeholderData: keepPreviousData,
  });
  // An offset past the end goes to the last page, as on the device list.
  const past = list.data && !list.isPlaceholderData ? pastEnd(offset, PAGE, list.data.total) : null;
  useEffect(() => {
    if (past !== null) update({ offset: past }, true);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [past]);
  // What LLDP saw differently at a recorded cable's port, by device and port.
  // Only the cable kind, filtered on the server: every difference was megabytes on a large site.
  const drift = useQuery({ queryKey: ["drift", { kind: "cable" }], queryFn: () => call(api.GET("/drift", { params: { query: { kind: "cable" } } })) });
  const differs = useMemo(() => {
    const m = new Map<string, string>();
    for (const d of drift.data?.items ?? []) m.set(`${d.device_id}|${d.field}`, d.observed);
    return m;
  }, [drift.data]);
  const driftCount = drift.data?.items.length ?? 0;

  const items = list.data?.items ?? [];
  const total = list.data?.total ?? 0;
  // The rows fade in where the skeleton stood, the first time they come (not on paging).
  const arrive = useArrive(!!list.data);
  const filtered = !!(q || device || kind);

  return (
    <>
      <PageHead
        title={t("cables.title")}
        facts={
          // Waiting, a block holds the line of facts, so the head is as tall and the list stays put;
          // not when the list could not be read, which is said under it and waits for nothing.
          !list.data ? (
            !list.error && <SkText w={120} />
          ) : (
            <>
              <span>{t(filtered ? "cables.count_match" : "cables.count", { n: total })}</span>
              {driftCount > 0 && (
                <span className="inline-flex items-center gap-2 text-warn">
                  <span className="dot dot-warn" />
                  {t("cables.differ_count", { n: driftCount })}
                </span>
              )}
            </>
          )
        }
        actions={
          // One primary button on a screen: with no cable yet, the empty list's own is the one.
          operator &&
          !(list.data && items.length === 0 && !filtered) && (
            <button className="btn btn-primary" onClick={() => setEditing("new")}>
              <Plus size={15} /> {t("cables.add")}
            </button>
          )
        }
      />

      <div className="mb-3 flex flex-wrap items-center gap-2">
        <div className="relative w-full sm:w-[300px]">
          <Search size={14} className="pointer-events-none absolute top-1/2 left-2.5 -translate-y-1/2 text-ink-3" />
          <input className="field pl-8" placeholder={t("cables.search")} value={text} onChange={(e) => setText(e.target.value)} aria-label={t("cables.search")} />
        </div>
        {/* On a phone the two pickers share a row; from sm up each has its own width. */}
        <DevicePicker className="min-w-0 flex-1 sm:w-[200px] sm:flex-none" value={device || null} onChange={(id) => update({ device: id })} placeholder={t("cables.any_device")} clearable />
        <div className="min-w-0 flex-1 sm:w-[150px] sm:flex-none">
          <Combo value={kind} onChange={(v) => update({ kind: v })} options={[{ value: "" as Kind | "", label: t("cables.any_kind") }, ...kinds.map((k) => ({ value: k as Kind | "", label: t(`cables.kind.${k}`) }))]} />
        </div>
        {filtered && (
          <button
            className="btn btn-quiet"
            onClick={() => {
              setText("");
              setParams(new URLSearchParams(), { replace: true });
            }}
          >
            <X size={14} /> {t("devices.clear_filters")}
          </button>
        )}
      </div>

      {list.error && !list.data ? (
        <ErrorNote error={list.error} retry={() => list.refetch()} />
      ) : (
        <div className="panel overflow-hidden">
          <div className="max-h-[calc(100dvh-236px)] overflow-auto">
            <table className="table">
              <thead>
                <tr>
                  <th>{t("cables.col.a")}</th>
                  <th>{t("cables.col.b")}</th>
                  <th className="hidden md:table-cell">{t("cables.col.kind")}</th>
                  <th className="num hidden lg:table-cell">{t("cables.col.length")}</th>
                  <th className="hidden lg:table-cell">{t("cables.col.color")}</th>
                  <th className="hidden md:table-cell">{t("cables.col.label")}</th>
                  <th>{t("cables.col.status")}</th>
                </tr>
              </thead>
              <tbody className={`${arrive} ${list.isPlaceholderData ? "opacity-60 transition-opacity" : ""}`}>
                {/* The first time only: the next page keeps the last one's rows, dimmed, meanwhile. */}
                {!list.data && <SkeletonRows rows={12} cols={["", "", "hidden md:table-cell", "num hidden lg:table-cell", "hidden lg:table-cell", "hidden md:table-cell", ""]} />}
                {items.map((c) => (
                  <tr
                    key={c.id}
                    className={operator ? "cursor-default" : ""}
                    onClick={operator ? () => setEditing(c) : undefined}
                    tabIndex={operator ? 0 : undefined}
                    onKeyDown={operator ? (e) => e.key === "Enter" && setEditing(c) : undefined}
                  >
                    <td>
                      <End end={c.a} differs={differs.get(`${c.a.device_id}|${c.a.port}`)} />
                    </td>
                    <td>
                      <End end={c.b} differs={differs.get(`${c.b.device_id}|${c.b.port}`)} />
                    </td>
                    <td className="hidden text-ink-2 md:table-cell">{t(`cables.kind.${c.kind}`)}</td>
                    <td className="num hidden lg:table-cell">{c.length_m != null ? `${c.length_m} m` : ""}</td>
                    <td className="hidden lg:table-cell">{c.color && <Swatch color={c.color} />}</td>
                    <td className="mono hidden max-w-[220px] truncate md:table-cell">{c.label}</td>
                    <td>
                      <CableStatus status={c.status} />
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
            {list.data && items.length === 0 && past === null && (
              <Empty
                title={filtered ? t("cables.none_match") : t("cables.none")}
                action={
                  !filtered && operator ? (
                    <button className="btn btn-primary" onClick={() => setEditing("new")}>
                      <Plus size={15} /> {t("cables.add")}
                    </button>
                  ) : undefined
                }
              />
            )}
          </div>
          {total > PAGE && (
            <div className="flex justify-end border-t border-line px-3 py-2">
              <Pager offset={offset} limit={PAGE} total={total} onChange={(o) => update({ offset: o }, true)} />
            </div>
          )}
        </div>
      )}

      {editing && <CableForm cable={editing === "new" ? undefined : editing} from={device || undefined} onClose={() => setEditing(null)} />}
    </>
  );
}

// End is one end of a cable: the device, linked, and its port. A port where LLDP sees another
// neighbour carries an amber note with what it sees.
function End({ end, differs }: { end: S["CableEnd"]; differs?: string }) {
  const { t } = useT();
  return (
    // On a phone the port is a line under its device: side by side, the B end and the cable's status
    // ran out over the table's edge.
    <span className="flex items-center gap-x-2 max-sm:flex-wrap max-sm:py-1.5">
      <Link to={`/devices/${end.device_id}`} className="font-medium hover:underline max-sm:w-full" onClick={(e) => e.stopPropagation()}>
        {end.device_name}
      </Link>
      <span className={`mono ${differs ? "text-warn" : "text-ink-2"}`}>{end.port}</span>
      {differs && (
        <span className="tag tag-warn" title={t("cables.lldp_sees", { what: differs })}>
          <span className="hidden xl:inline">{t("cables.lldp_sees", { what: differs })}</span>
          <span className="xl:hidden">LLDP</span>
        </span>
      )}
    </span>
  );
}

// Swatch is a cable's colour as written on record, with a chip of it when it is a colour the
// browser knows; a word it does not know shows the word alone. A code ("#2f6fb3") reads as the
// name of the colour nearest it, the code itself on hover.
function Swatch({ color }: { color: string }) {
  const { t } = useT();
  const known = typeof CSS !== "undefined" && CSS.supports("color", color);
  const near = nearestName(color);
  return (
    <span className="inline-flex items-center gap-2" title={near ? color : undefined}>
      {known && <span className="h-2.5 w-2.5 flex-none rounded-xs border border-line-2" style={{ background: color }} />}
      <span className="text-ink-2">{near ? t(`cables.colour.${near}`) : color}</span>
    </span>
  );
}

type In = S["CableInput"];
const blank = (from?: number): In => ({
  kind: "copper",
  status: "connected",
  length_m: null,
  color: "",
  label: "",
  description: "",
  a: { device_id: from ?? 0, port: "" },
  b: { device_id: 0, port: "" },
});
const inputOf = (c: S["Cable"]): In => ({
  kind: c.kind,
  status: c.status,
  length_m: c.length_m ?? null,
  color: c.color ?? "",
  label: c.label ?? "",
  description: c.description ?? "",
  a: { device_id: c.a.device_id, port: c.a.port },
  b: { device_id: c.b.device_id, port: c.b.port },
});

function CableForm({ cable, from, onClose }: { cable?: S["Cable"]; from?: number; onClose: () => void }) {
  const { t } = useT();
  const toast = useToast();
  const qc = useQueryClient();
  const start = useMemo(() => (cable ? inputOf(cable) : blank(from)), [cable, from]);
  const [f, setF] = useState<In>(start);
  const [names, setNames] = useState({ a: cable?.a.device_name ?? "", b: cable?.b.device_name ?? "" });
  const [deleting, setDeleting] = useState(false);
  const dirty = JSON.stringify(f) !== JSON.stringify(start);
  const set = <K extends keyof In>(k: K, v: In[K]) => setF((x) => ({ ...x, [k]: v }));
  const setEnd = (side: "a" | "b", v: Partial<S["CableEnd"]>) => setF((x) => ({ ...x, [side]: { ...x[side], ...v } }));

  const state = useSave({
    version: cable?.version,
    form: { start, value: f, set: setF, from: inputOf },
    run: (version, f) => {
      const body = { ...f, a: { ...f.a, port: f.a.port.trim() }, b: { ...f.b, port: f.b.port.trim() }, label: f.label?.trim(), color: f.color?.trim() };
      return cable
        ? call(api.PUT("/cables/{id}", { params: { path: { id: cable.id } }, body, headers: ifMatch(version) }))
        : call(api.POST("/cables", { body }));
    },
    done: () => {
      toast(cable ? t("cables.saved") : t("cables.created"));
      qc.invalidateQueries({ queryKey: ["cables"] });
      onClose();
    },
    words: (field, code) => {
      if (field.endsWith(".port") && code === "taken") return t("cables.error.port_taken");
      if (field === "b.port" && code === "invalid") return t("cables.error.same_port");
      if (field.endsWith(".device_id")) return t("cables.error.device");
      if (field === "length_m") return t("cables.error.length");
      return undefined;
    },
  });
  const fe = state.fe;
  const ready = f.a.device_id > 0 && f.b.device_id > 0 && f.a.port.trim() !== "" && f.b.port.trim() !== "";

  const end = (side: "a" | "b") => (
    <>
      <Field label={t(`cables.end.${side}`)} error={fe(`${side}.device_id`)}>
        {(id) => (
          <DevicePicker
            id={id}
            value={f[side].device_id || null}
            name={names[side]}
            onChange={(v, name) => {
              setEnd(side, { device_id: v ?? 0 });
              setNames((n) => ({ ...n, [side]: name }));
            }}
            placeholder={t("cables.pick_device")}
            invalid={!!fe(`${side}.device_id`)}
          />
        )}
      </Field>
      <Field label={t("cables.port")} error={fe(`${side}.port`)}>
        {(id) => (
          <input
            id={id}
            className="field mono"
            spellCheck={false}
            placeholder={side === "a" ? "eno1" : "Ethernet1/1"}
            value={f[side].port}
            onChange={(e) => setEnd(side, { port: e.target.value })}
            aria-invalid={!!fe(`${side}.port`)}
          />
        )}
      </Field>
    </>
  );

  return (
    <EditSheet
      title={cable ? `${cable.a.device_name} ${cable.a.port}` : t("cables.add")}
      subtitle={cable ? `${cable.b.device_name} ${cable.b.port}` : undefined}
      onClose={onClose}
      dirty={dirty}
      state={state}
      canSave={ready}
      creating={!cable}
      footerStart={
        cable && (
          <button className="btn btn-quiet btn-danger" onClick={() => setDeleting(true)}>
            <Trash2 size={14} /> {t("action.delete")}
          </button>
        )
      }
    >
      <FormSection title={t("cables.section.ends")}>
        {end("a")}
        {end("b")}
      </FormSection>
      <FormSection title={t("cables.section.cable")}>
        <Field label={t("cables.col.kind")}>
          {(id) => <Combo id={id} value={f.kind} onChange={(v) => set("kind", v)} options={kinds.map((k) => ({ value: k, label: t(`cables.kind.${k}`) }))} />}
        </Field>
        <Field label={t("cables.col.status")}>
          {(id) => (
            <Combo id={id} value={f.status} onChange={(v) => set("status", v)} options={statuses.map((s) => ({ value: s, label: <CableStatus status={s} />, text: t(`cables.status.${s}`) }))} />
          )}
        </Field>
        <Field label={t("cables.col.length")} error={fe("length_m")} optional>
          {(id) => (
            <div className="with-unit">
              <input
                id={id}
                className="field"
                type="number"
                min={0}
                step="0.1"
                value={f.length_m ?? ""}
                onChange={(e) => set("length_m", e.target.value === "" ? null : Number(e.target.value))}
                aria-invalid={!!fe("length_m")}
              />
              <span className="unit">m</span>
            </div>
          )}
        </Field>
        <Field label={t("cables.col.color")} optional>
          {(id) => <input id={id} className="field" value={f.color ?? ""} placeholder={t("cables.color.placeholder")} onChange={(e) => set("color", e.target.value)} />}
        </Field>
        <Field label={t("cables.col.label")} hint={t("cables.label.hint")} optional className="col-span-2">
          {(id) => <input id={id} className="field mono" spellCheck={false} value={f.label ?? ""} onChange={(e) => set("label", e.target.value)} />}
        </Field>
        <Field label={t("device.description")} optional className="col-span-2">
          {(id) => <textarea id={id} className="field" rows={3} value={f.description ?? ""} onChange={(e) => set("description", e.target.value)} />}
        </Field>
      </FormSection>
      {deleting && cable && (
        <Confirm
          title={t("cables.delete.title")}
          body={t("cables.delete.body", { a: `${cable.a.device_name} ${cable.a.port}`, b: `${cable.b.device_name} ${cable.b.port}` })}
          action={t("action.delete")}
          onClose={() => setDeleting(false)}
          onConfirm={async () => {
            await call(api.DELETE("/cables/{id}", { params: { path: { id: cable.id } }, headers: ifMatch(cable.version) }));
            toast(t("cables.deleted"));
            qc.invalidateQueries({ queryKey: ["cables"] });
            onClose();
          }}
        />
      )}
    </EditSheet>
  );
}
