// The chain of power of a whole room in one go: the sources, their panels, and a circuit with a PDU for every rack and side.
// What is typed (useBuild), its fields (BuildFields) and what would come of it as the server says (useBuildAhead) are the
// wizard's as well (setup/PowerStep.tsx); BuildSheet is all of it over the power page.
import { keepPreviousData, useQuery } from "@tanstack/react-query";
import { Map as MapIcon } from "lucide-react";
import { useMemo, useState } from "react";
import { Link } from "react-router";
import { ApiError, api, call, type S } from "../../api/client";
import { ask } from "../../api/ask";
import { Empty, ErrorNote, useProblemText } from "../../components/Bits";
import { EditSheet, FormSection, useSave } from "../../components/EditSheet";
import { Combo, Field, Segmented, Toggle, useDebounced } from "../../components/Fields";
import { useToast } from "../../components/Layer";
import { useT } from "../../i18n";
import { inOrder } from "../../lib/text";
import { typedNumber } from "../../lib/typed";
import { unread } from "../setup/Foot";
import { NumberField, useAgain } from "./forms";

type Side = { source: string; kind: "ups" | "utility"; panel: string };
export type Build = { ways: 1 | 2; sides: Side[]; volts: string; amps: string; phases: 1 | 3; rated: string; pdus: boolean; outlets: string };

// The two sides of a rack, as most rooms call them.
export const SIDES = ["A", "B"] as const;

// blankBuild is what a room most often has: two UPSes, a panel on each, and circuits of 32 A in the voltage of the place.
export const blankBuild = (korean: boolean): Build => ({
  ways: 2,
  sides: SIDES.map((s) => ({ source: `UPS-${s}`, kind: "ups", panel: `PDP-${s}` })),
  volts: korean ? "220" : "230",
  amps: "32",
  phases: 1,
  rated: "",
  pdus: true,
  outlets: "",
});

export function useBuild() {
  const { locale } = useT();
  const [start] = useState(() => blankBuild(locale === "ko"));
  const [build, setBuild] = useState(start);
  return { build, set: (v: Partial<Build>) => setBuild((b) => ({ ...b, ...v })), dirty: JSON.stringify(build) !== JSON.stringify(start) };
}

// bodyOf is what the server is asked, or null while something typed is missing or is no such number.
export function bodyOf(b: Build, room: number, racks?: number[]): S["BuildInputBody"] | null {
  const [volts, amps] = [typedNumber(b.volts, 1, 1000), typedNumber(b.amps, 1, 1000)];
  const [rated, outlets] = [typedNumber(b.rated, 0.001, 100000, true), typedNumber(b.outlets, 1, 200)];
  const sides = b.sides.slice(0, b.ways);
  if (!room || volts.value == null || amps.value == null || rated.wrong || (b.pdus && outlets.wrong) || sides.some((s) => !s.source.trim() || !s.panel.trim())) return null;
  return {
    room_id: room,
    rack_ids: racks,
    sides: sides.map((s, i) => ({
      // One way alone has no other to be told from.
      side: b.ways > 1 ? SIDES[i] : undefined,
      source: s.source.trim(),
      source_kind: s.kind,
      // What is rated is a UPS: a feed from the utility is what the building has.
      rated_w: rated.value && s.kind === "ups" ? Math.round(rated.value * 1000) : undefined,
      panel: s.panel.trim(),
    })),
    volts: volts.value,
    amps: amps.value,
    phases: b.phases,
    outlets: b.pdus ? (outlets.value ?? undefined) : undefined,
    no_pdus: !b.pdus,
  };
}

// refusal is an answer that stays the same until something is changed: not a network that is away or a server that is busy.
const refusal = (e: unknown) => e instanceof ApiError && e.status >= 400 && e.status < 500 && e.status !== 429;

// useBuildAhead is what the server says would come of it, asked again once the typing settles.
export function useBuildAhead(body: S["BuildInputBody"] | null) {
  const asked = useDebounced(JSON.stringify(body), 300);
  const q = useQuery({
    queryKey: ["power-build", asked],
    queryFn: () => call(api.POST("/power/build", { body: { ...(JSON.parse(asked) as S["BuildInputBody"]), dry_run: true } })),
    enabled: asked !== "null",
    placeholderData: keepPreviousData,
    retry: false,
    // Asked again by itself until it is answered: nothing on the page would ask once more, and the button waits for it.
    refetchInterval: (q) => (q.state.error && !refusal(q.state.error) ? 3000 : false),
    // What is there may have changed since the sheet was open last.
    gcTime: 0,
  });
  const settled = asked === JSON.stringify(body);
  return { ahead: body && !q.error ? q.data : undefined, refused: body && settled && q.error instanceof ApiError ? q.error : null, settled: settled && !!q.data && !q.isPlaceholderData && !q.error };
}

// useBuildWords says what would be made, or that nothing would, and what the server refuses it for.
export function useBuildWords() {
  const { t } = useT();
  const problem = useProblemText();
  return {
    words: (field: string, code: string) => {
      if (/^sides\[\d+\]\.panel$/.test(field)) return code === "invalid" ? t("chain.build.error.panel") : code === "taken" ? t("chain.build.error.twice") : undefined;
      if (field === "room_id") return t("chain.build.error.racks");
      return undefined;
    },
    // done is once it was made.
    sum: (b: S["PowerBuilt"], done?: boolean) => {
      const parts = [
        b.sources.length > 0 && t("chain.sources", { n: b.sources.length }),
        b.panels.length > 0 && t("chain.panels", { n: b.panels.length }),
        b.circuits > 0 && t("chain.circuits", { n: b.circuits }),
        b.pdus > 0 && t("chain.pdus", { n: b.pdus }),
      ].filter(Boolean);
      if (!parts.length && !b.plugged) return t("chain.build.nothing");
      // A number and what it counts stay on one line.
      return [parts.length > 0 && t(done ? "chain.build.done" : "chain.build.sum", { parts: parts.map((p) => p && p.replaceAll(" ", "\u00a0")).join(", ") }), b.plugged > 0 && t(done ? "chain.build.plugged.done" : "chain.build.plugged", { n: b.plugged })].filter(Boolean).join(" ");
    },
    problem,
  };
}

// BuildFields are the fields in a grid of six columns. ink is the colour each side has in a picture beside them.
// focus puts the keyboard into the first of them.
export function BuildFields({ build, set, fe, ink, focus }: { build: Build; set: (v: Partial<Build>) => void; fe: (field: string) => string | undefined; ink?: readonly string[]; focus?: boolean }) {
  const { t } = useT();
  const side = (i: number, v: Partial<Side>) => set({ sides: build.sides.map((s, k) => (k === i ? { ...s, ...v } : s)) });
  return (
    <div className="grid grid-cols-6 gap-x-4 gap-y-4">
      <Field label={t("chain.build.ways")} className="col-span-6">
        {() => (
          <Segmented<"1" | "2">
            label={t("chain.build.ways")}
            value={String(build.ways) as "1" | "2"}
            onChange={(v) => set({ ways: Number(v) as 1 | 2 })}
            options={[
              { value: "2", label: t("chain.build.ways.two") },
              { value: "1", label: t("chain.build.ways.one") },
            ]}
          />
        )}
      </Field>
      {build.sides.slice(0, build.ways).map((s, i) => {
        const of = (label: string) => (
          <>
            {/* The line of the side in the picture, where there is one. */}
            {ink && <span aria-hidden="true" className="mr-1.5 inline-block h-[2px] w-3 align-[4px]" style={{ background: ink[i] }} />}
            {build.ways > 1 ? `${SIDES[i]} ${label}` : label}
          </>
        );
        return (
          <div key={SIDES[i]} role="group" aria-label={SIDES[i]} className="col-span-6 grid grid-cols-subgrid items-start gap-y-3">
            <Field label={of(t("chain.level.source"))} error={fe(`sides[${i}].source`)} className="col-span-3 sm:col-span-2">
              {(id) => <input id={id} className="field mono" autoFocus={focus && i === 0} autoComplete="off" spellCheck={false} maxLength={100} value={s.source} onChange={(e) => side(i, { source: e.target.value })} aria-invalid={!!fe(`sides[${i}].source`)} />}
            </Field>
            <Field label={t("chain.form.kind")} className="col-span-3 sm:col-span-2">
              {(id) => <Combo<Side["kind"]> id={id} value={s.kind} onChange={(kind) => side(i, { kind })} options={(["ups", "utility"] as const).map((k) => ({ value: k, label: t(`chain.kind.${k}`) }))} />}
            </Field>
            <Field label={t("chain.level.panel")} error={fe(`sides[${i}].panel`)} className="col-span-6 sm:col-span-2">
              {(id) => <input id={id} className="field mono" autoComplete="off" spellCheck={false} maxLength={100} value={s.panel} onChange={(e) => side(i, { panel: e.target.value })} aria-invalid={!!fe(`sides[${i}].panel`)} />}
            </Field>
          </div>
        );
      })}
      <div className="col-span-6 h-px bg-[var(--line-soft)]" />
      <div className="col-span-3 sm:col-span-2">
        <NumberField label={t("chain.form.volts")} value={build.volts} onChange={(volts) => set({ volts })} max={1000} error={fe("volts")} />
      </div>
      <div className="col-span-3 sm:col-span-2">
        <NumberField label={t("chain.form.amps")} value={build.amps} onChange={(amps) => set({ amps })} max={1000} error={fe("amps")} />
      </div>
      <Field label={t("chain.form.phases")} className="col-span-6 sm:col-span-2">
        {(id) => <Combo<1 | 3> id={id} value={build.phases} onChange={(phases) => set({ phases })} options={([1, 3] as const).map((p) => ({ value: p, label: t(`device.pdu_phases.${p}`) }))} />}
      </Field>
      <div className="col-span-3">
        <NumberField label={t("chain.build.rated")} value={build.rated} onChange={(rated) => set({ rated })} max={100000} parts optional error={fe("sides[0].rated_w")} />
      </div>
      <div className="col-span-3">
        <NumberField label={t("chain.build.outlets")} value={build.pdus ? build.outlets : ""} onChange={(outlets) => set({ outlets })} max={200} optional disabled={!build.pdus} error={fe("outlets")} />
      </div>
      <div className="col-span-6">
        <Toggle checked={build.pdus} onChange={(pdus) => set({ pdus })} label={t("chain.build.pdus")} />
      </div>
    </div>
  );
}

// BuildSheet does it for a room that is there, or one row of its racks. What feeds a rack already stays as it is.
export function BuildSheet({ room: at, onDone, onClose }: { room?: number; onDone: (room: number) => void; onClose: () => void }) {
  const { t } = useT();
  const toast = useToast();
  const again = useAgain();
  const { build, set, dirty } = useBuild();
  const halls = useQuery(ask.rooms());
  const rooms = halls.data?.items;
  const [picked, setPicked] = useState<number | null>(at ?? null);
  const all = useQuery({ queryKey: ["racks", {}], queryFn: () => call(api.GET("/racks")) });
  const racks = all.data?.items;
  // The rooms with racks: in another there is nothing to feed.
  const with_ = useMemo(() => (rooms ?? []).filter((r) => racks?.some((k) => k.room_id === r.id)), [rooms, racks]);
  const room = picked ?? with_[0]?.id ?? 0;
  const failed = unread([halls, all]);
  const none = !!rooms && !!racks && !racks.length;
  const mine = useMemo(() => (racks ?? []).filter((r) => r.room_id === room), [racks, room]);
  const rows = useMemo(() => {
    const of = new Map<string, number[]>();
    for (const r of mine) if (r.row_label) of.set(r.row_label, [...(of.get(r.row_label) ?? []), r.id]);
    return [...of].sort((a, b) => inOrder(a[0], b[0]));
  }, [mine]);
  const [row, setRow] = useState("");
  const some = rows.find(([name]) => name === row)?.[1];
  const body = bodyOf(build, room, some);
  const { ahead, refused, settled } = useBuildAhead(body);
  const { words, sum, problem } = useBuildWords();
  const state = useSave<S["PowerBuilt"]>({
    run: () => call(api.POST("/power/build", { body: body! })),
    done: (b) => {
      toast(sum(b, true), "ok");
      again();
      onDone(room);
    },
    words,
  });
  // What the look ahead was refused for is said at its field before anything is pressed.
  const early = refused?.problem.fields ?? [];
  const fe = (field: string) => {
    const p = early.find((x) => x.field === field);
    return state.fe(field) ?? (p && (words(field, p.code) ?? t("admin.field.invalid")));
  };
  const nothing = !!ahead && !ahead.circuits && !ahead.pdus && !ahead.plugged && !ahead.sources.length && !ahead.panels.length;
  return (
    <EditSheet
      title={t("chain.build")}
      onClose={onClose}
      dirty={dirty}
      state={state}
      canSave={settled && !nothing}
      creating
      saveLabel={t("chain.build.go")}
      // What it makes is said beside the button that makes it, in sight however far the form is scrolled.
      // It takes the room up to the buttons, which the space that the foot has there would halve.
      footerStart={
        <p className={`min-w-0 flex-[99_1_0] text-balance ${refused ? "text-bad" : "text-ink-2"}`} role="status">
          {refused ? (early.length ? "" : problem(refused)) : ahead ? sum(ahead) : ""}
        </p>
      }
      width={600}
    >
      {failed ? (
        <ErrorNote bare error={failed.error} retry={failed.retry} />
      ) : none ? (
        <Empty
          of="racks"
          title={t("chain.build.none")}
          action={
            <Link className="btn btn-primary" to="/plan">
              <MapIcon size={14} /> {t("guide.racks.go")}
            </Link>
          }
        />
      ) : (
        <>
          <FormSection>
            <Field label={t("chain.form.room")} error={fe("room_id")}>
              {(id) => <Combo<number> id={id} value={room} onChange={(v) => (setPicked(v), setRow(""))} options={with_.map((r) => ({ value: r.id, label: r.name, text: `${r.name} ${r.site_name}`, hint: r.site_name }))} invalid={!!fe("room_id")} />}
            </Field>
            <Field label={t("chain.racks")}>
              {(id) => (
                <Combo<string>
                  id={id}
                  value={row}
                  onChange={setRow}
                  options={[{ value: "", label: t("chain.build.racks.all", { n: mine.length }) }, ...rows.map(([name, of]) => ({ value: name, label: t("chain.build.racks.row", { row: name, n: of.length }), text: name }))]}
                />
              )}
            </Field>
          </FormSection>
          <section className="pt-4 pb-5">
            <BuildFields build={build} set={set} fe={fe} />
          </section>
          {ahead && !nothing && <Ahead built={ahead} sides={build.ways} />}
        </>
      )}
    </EditSheet>
  );
}

// SHOWN is how many racks are listed: they are alike, and the rest is counted.
const SHOWN = 6;

// Ahead is what each of the first racks gets: its circuit, and the PDU on it, new or there already.
function Ahead({ built, sides }: { built: S["PowerBuilt"]; sides: number }) {
  const { t } = useT();
  const cell = (f: S["PowerBuiltFeed"] | undefined) =>
    // One whose PDU this account does not see has it all the same.
    !f || (f.pdu && !f.pdu.name) ? (
      <span className="text-ink-3">{t("chain.build.kept")}</span>
    ) : (
      <span className="flex items-center gap-2">
        <span className="mono min-w-0 truncate">{f.pdu?.name || t("chain.build.no_pdu")}</span>
        {!f.new_pdu && f.pdu && <span className="tag">{t("chain.build.there")}</span>}
      </span>
    );
  return (
    <div className="-mx-5 overflow-x-auto border-t border-line px-2.5">
      <table className="table">
        <thead>
          <tr>
            <th>{t("chain.racks.col.rack")}</th>
            {SIDES.slice(0, sides).map((s) => (
              <th key={s}>{sides > 1 ? `${s} PDU` : "PDU"}</th>
            ))}
          </tr>
        </thead>
        <tbody>
          {built.racks.slice(0, SHOWN).map((r) => (
            <tr key={r.rack_id}>
              <td className="mono">{r.rack_name}</td>
              {SIDES.slice(0, sides).map((s) => (
                <td key={s}>{cell(sides > 1 ? r.feeds.find((f) => f.side === s) : r.feeds[0])}</td>
              ))}
            </tr>
          ))}
          {built.racks.length > SHOWN && (
            <tr>
              <td colSpan={sides + 1} className="text-ink-3">
                {t("chain.build.more", { n: built.racks.length - SHOWN })}
              </td>
            </tr>
          )}
        </tbody>
      </table>
    </div>
  );
}
