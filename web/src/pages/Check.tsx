// A check of a rack at the rack, for a phone held in one hand: the device in view large in the
// middle, the rack's devices top to bottom under it, and at the foot, under the thumb, what was
// found of the one in view. A mark moves on to the next device not marked yet. Two people at the
// rack work in one check; the second to mark a device is told what the first said.
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { ArrowLeft, Camera, Check as CheckIcon, Plus, Trash2, Undo2, X } from "lucide-react";
import { useEffect, useRef, useState } from "react";
import { Link, useNavigate, useParams, useSearchParams } from "react-router";
import { useBy } from "../components/By";
import { ApiError, api, call, ifMatch, type S } from "../api/client";
import { Empty, ErrorNote, PageHead, useProblemText } from "../components/Bits";
import { useFieldText } from "../components/EditSheet";
import { Field } from "../components/Fields";
import { FootBar } from "../components/FootBar";
import { Confirm, Dialog, Sheet, useToast } from "../components/Layer";
import { MoreMenu } from "../components/MoreMenu";
import { SkText, SkeletonPanel } from "../components/Skeleton";
import { useUnsaved } from "../components/Unsaved";
import { Write } from "../components/Write";
import { Prose } from "../components/Prose";
import { ago, formatTime, useT } from "../i18n";
import { base64 } from "../lib/file";
import { idOf } from "../lib/route";
import { useSending } from "../lib/sending";
import { shrink } from "../lib/shrink";
import { ReadSerial, units, VerdictWord, Where } from "./rack/Checked";
import { mayAt } from "../lib/where";
import { slat } from "../lib/slat";
import { plain } from "../lib/markdown";

type Check = S["RackCheck"];
type Item = S["RackCheckItem"];
type Device = S["CheckDevice"];
type Verdict = "as_recorded" | "missing" | "different";

// Every query a mark changes: the check, the lists of checks, and the racks' last checks.
const touched = ["rack-check", "rack-checks", "racks-checked", "issues"];

// Row is a line of the rack as the check goes through it: a device on record, marked or not, or
// one that was added. key is what the address names it by: a device keeps its own when it is
// marked, by whoever, and when a mark is taken back.
type Row = { key: string; device?: number; name: string; pos: number | null; height: number; bays: number; bay: number; item?: Item; recorded?: Device };

// rowsOf are the rack's devices and what was added, top to bottom, those in no unit last.
function rowsOf(c: Check): Row[] {
  const rows: Row[] = [
    ...(c.items ?? []).map((i) => ({ key: i.device_id ? `d${i.device_id}` : `i${i.id}`, device: i.device_id ?? undefined, name: i.name, pos: i.position_u ?? null, height: i.height_u, bays: i.bays, bay: i.bay, item: i })),
    ...(c.to_check ?? []).map((d) => ({ key: `d${d.id}`, device: d.id, name: d.name, pos: d.position_u ?? null, height: d.height_u, bays: d.bays, bay: d.bay, recorded: d })),
  ];
  const top = (r: Row) => (r.pos == null ? -1 : r.pos + Math.max(1, r.height) - 1);
  return rows.sort((a, b) => top(b) - top(a) || (b.pos ?? -1) - (a.pos ?? -1) || a.bay - b.bay || a.name.localeCompare(b.name));
}

// useCheckProblem is why something of a check was refused, in words. Somebody else may have ended it
// meanwhile, for which the server has one word with work orders.
function useCheckProblem() {
  const { t } = useT();
  const said = useProblemText();
  return (e: unknown) => (e instanceof ApiError && e.code === "closed" ? t("check.closed") : said(e));
}

function useCheck(id: number) {
  return useQuery({ queryKey: ["rack-check", id], queryFn: () => call(api.GET("/rack-checks/{id}", { params: { path: { id } } })) });
}

export default function CheckPage({ me }: { me: S["Me"] }) {
  const { id } = useParams();
  const n = idOf(id);
  // Another check is another page: nothing that is open on one of them stays over the next.
  return n ? <Check key={id} id={n} me={me} /> : <NoCheck />;
}

// NoCheck says that a check is not there, with the way to the racks.
function NoCheck() {
  const { t } = useT();
  return <Empty of="gone" title={t("check.gone")} action={<Link to="/racks" className="btn">{t("check.to_racks")}</Link>} />;
}

function Check({ id, me }: { id: number; me: S["Me"] }) {
  const ctx = useT();
  const by = useBy();
  const { t } = ctx;
  const q = useCheck(id);
  const qc = useQueryClient();
  const toast = useToast();
  const problem = useCheckProblem();
  const nav = useNavigate();
  const [params, setParams] = useSearchParams();
  const [busy, setBusy] = useState(false);
  // The device whose difference is being said, by its id: its line is the one the check has now, so
  // that after somebody else marked it first another try is made from their mark.
  const [differing, setDiffering] = useState<number | null>(null);
  const [adding, setAdding] = useState(false);
  const [ending, setEnding] = useState(false);
  const [dropping, setDropping] = useState(false);
  const [unmarking, setUnmarking] = useState<Item | null>(null);

  const c = q.data;
  const rack = useQuery({ queryKey: ["rack", c?.rack_id], queryFn: () => call(api.GET("/racks/{id}", { params: { path: { id: c!.rack_id } } })), enabled: !!c }).data;
  const rows = c ? rowsOf(c) : [];
  // The device in view is in the address, so that a reload stays on it; at first it is the top
  // one not marked yet.
  const asked = params.get("at");
  const firstOpen = rows.find((r) => !r.item);
  // With every device marked, none is in view until one is picked from the list to mark again.
  const row = rows.find((r) => r.key === asked) ?? firstOpen;
  const goTo = (r?: Row) => setParams(r ? { at: r.key } : {}, { replace: true });
  // The one shown first is written there at once: two people at one rack both begin at its top, and
  // once one had marked that device the other had the next one in view, under the thumb.
  useEffect(() => {
    if (c && !c.ended_at && row && row.key !== asked) goTo(row);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [row?.key, asked, c]);
  // The device in view when an answer comes: the person may have gone to another one meanwhile, and
  // stays there.
  const viewing = useRef<string | undefined>(undefined);
  viewing.current = row?.key;
  // Each device from the top of the page: on a phone the list under it may be scrolled.
  useEffect(() => void window.scrollTo({ top: 0 }), [row?.key]);

  if (q.error && !c)
    return q.error instanceof ApiError && q.error.status === 404 ? <NoCheck /> : <ErrorNote error={q.error} retry={() => q.refetch()} />;
  if (!c)
    return (
      <div className="mx-auto flex max-w-[560px] flex-col gap-4 pt-4">
        <SkText w={120} />
        <SkeletonPanel lines={5} />
      </div>
    );

  const open = !c.ended_at;
  const operator = mayAt(me, "operator", rack) && open;
  const marked = (c.items ?? []).filter((i) => i.device_id != null || i.verdict !== "added").length;
  // An ended check left the devices nobody marked as they were: they count, though not listed.
  const total = marked + (open ? (c.to_check ?? []).length : c.unmarked);
  const refresh = () => Promise.all(touched.map((k) => qc.invalidateQueries({ queryKey: [k] })));

  // mark says what was found of a device; the second of two people is told what the first said.
  const mark = async (r: Row, verdict: Verdict, extra: { serial?: string; note?: string; photo_id?: number } = {}) => {
    if (!r.device) return;
    setBusy(true);
    try {
      const body = { verdict, serial: extra.serial ?? "", note: extra.note ?? "", photo_id: extra.photo_id };
      const headers = r.item ? ifMatch(r.item.version) : {};
      const out = await call(api.PUT("/rack-checks/{id}/marks/{device}", { params: { path: { id, device: r.device } }, body, headers }));
      toast(t("check.mark.saved", { name: out.name, verdict: t(`check.verdict.${out.verdict}`) }));
      // On to the next device not marked yet below this one, or the first above it; with none
      // left, to none, where the page says so. Gone to before the check is read again: read first, the
      // device's line had another key, and the page followed the device there instead.
      const rest = rows.filter((x) => !x.item && x.key !== r.key);
      const at = rows.findIndex((x) => x.key === r.key);
      if (viewing.current === r.key) goTo(rest.find((x) => rows.indexOf(x) > at) ?? rest[0]);
      setDiffering(null);
      await refresh();
    } catch (e) {
      if (e instanceof ApiError && e.code === "version_conflict") {
        const cur = e.problem.current as Item | undefined;
        toast(t("check.mark.taken", { name: r.name, verdict: t(`check.verdict.${cur?.verdict ?? "as_recorded"}`) }), "bad");
        await refresh();
      } else toast(problem(e), "bad");
      throw e;
    } finally {
      setBusy(false);
    }
  };
  const tap = (v: Verdict) => () => {
    if (!row) return;
    if (v === "different") setDiffering(row.device ?? null);
    else void mark(row, v).catch(() => {});
  };

  const back = (
    <Link to={`/racks/${c.rack_id}`} className="btn btn-quiet -ml-[13px] self-start">
      <ArrowLeft size={14} /> {c.rack_name}
    </Link>
  );
  const facts = open ? t("check.begun_by", { who: by(c.started_by), when: ago(ctx, c.created_at) }) : t("check.ended_by", { who: by(c.ended_by), when: formatTime(ctx, c.ended_at) });
  const found = c.missing + c.different + c.added;
  // A check ended with devices not marked is partial, which it says beside who ended it: it does
  // not count as the rack checked.
  const partial = !open && c.unmarked > 0;
  const different = differing ? rows.find((r) => r.device === differing) : undefined;
  return (
    <div className="mx-auto flex max-w-[560px] flex-col gap-4 pt-4">
      {back}
      {/* Its actions are the buttons at the foot of the list: a menu here repeated them, and took a
          row of its own on a phone. */}
      <div className="-mt-[29px] -mb-4">
        {/* The head has room over and under it for a page that begins with it: here it stands 8 px under
            the way back and, as the panes do, 16 px over what comes next. */}
        <PageHead
          title={t("check.title", { rack: c.rack_name })}
          facts={
            <>
              <span>{facts}</span>
              {partial && <span className="tag tag-warn">{t("check.partial", { n: c.unmarked })}</span>}
            </>
          }
        />
      </div>
      {/* How far: a bar across, the share of the rack's devices marked. */}
      <div>
        <div className="mb-1.5 flex items-baseline justify-between text-ink-2">
          <span className="tabular-nums">{t("check.marked", { done: marked, n: total })}</span>
          {!open && <span>{found ? t("check.found.some", { n: found }) : partial ? t("check.nothing_found") : t("check.clean")}</span>}
        </div>
        <span data-drawing className="track block h-1.5" aria-hidden="true">
          <span className="in-grow block h-full bg-[var(--data)]" style={{ width: slat(total ? (100 * marked) / total : 100) }} />
        </span>
      </div>

      {open && row && (
        <section className="panel px-4 pt-4 pb-3.5 sm:px-5 sm:pb-4" aria-live="polite">
          <div className="text-ink-2">
            <Where pos={row.pos} height={row.height} bays={row.bays} bay={row.bay} />
          </div>
          <div className="mt-1 text-lg font-semibold [overflow-wrap:anywhere]">{row.name || t("check.verdict.added")}</div>
          <dl className="mt-3 grid grid-cols-[auto_minmax(0,1fr)] gap-x-4 gap-y-2.5">
            {(row.recorded?.model || row.item?.model) && (
              <>
                {/* A device not on record has the model read off it, the others the one recorded. */}
                <dt className="text-ink-2">{t(row.item?.verdict === "added" ? "check.found.model" : "check.recorded_model")}</dt>
                <dd className="[overflow-wrap:anywhere]">{row.recorded?.model || row.item?.model}</dd>
              </>
            )}
            {(row.recorded?.serial || row.item?.recorded_serial) && (
              <>
                <dt className="text-ink-2">{t("check.recorded_serial")}</dt>
                <dd className="mono [overflow-wrap:anywhere]">{row.recorded?.serial || row.item?.recorded_serial}</dd>
              </>
            )}
            {row.recorded?.asset_tag && (
              <>
                <dt className="text-ink-2">{t("check.asset_tag")}</dt>
                <dd className="mono">{row.recorded.asset_tag}</dd>
              </>
            )}
            {row.item && (
              <>
                <dt className="text-ink-2">{t("check.col.found")}</dt>
                <dd className="flex flex-col gap-0.5">
                  <VerdictWord verdict={row.item.verdict} />
                  {row.item.serial && <span className="text-ink-2"><ReadSerial serial={row.item.serial} /></span>}
                  {row.item.note && <Prose text={row.item.note} className="text-ink-2" />}
                </dd>
              </>
            )}
          </dl>
          {/* A mark made in error is taken back here; a device added in error goes with it. */}
          {operator && row.item && (
            <button className="btn btn-sm btn-quiet mt-3 -ml-2.5" disabled={busy} onClick={() => setUnmarking(row.item!)}>
              <Undo2 size={14} /> {t("check.unmark")}
            </button>
          )}
        </section>
      )}
      {open && !firstOpen && (
        <section className="panel flex flex-col gap-3 px-4 py-4 sm:px-5">
          <p className="flex items-center gap-2.5">
            <span className="dot dot-ok" aria-hidden="true" />
            {t("check.all_marked")}
          </p>
          <p className="text-ink-2">{t("check.all_marked.body")}</p>
          {operator && (
            <button className="btn btn-primary self-start" onClick={() => setEnding(true)}>
              {t("check.end")}
            </button>
          )}
        </section>
      )}
      {!open && found > 0 && (
        <Link to="/drift/checks" className="btn self-start">
          {t("check.to_drift")}
        </Link>
      )}

      {/* The rack top to bottom, each line what was found of it; a line brings that device into view. */}
      <section className="panel overflow-hidden">
        <table className="table">
          <thead>
            <tr>
              <th className="w-[84px]">{t("check.col.unit")}</th>
              <th>{t("check.col.device")}</th>
              {/* Found holds what was read off a device: held to its share, it left the names no room. */}
              <th className="w-[45%]">{t("check.col.found")}</th>
            </tr>
          </thead>
          <tbody>
            {/* What was found of a device can take several lines: its unit and its name stand on the first. */}
            {rows.map((r) => (
              <tr key={r.key} className={open ? "cursor-pointer" : ""} aria-current={open && r.key === row?.key ? "true" : undefined} onClick={open ? () => goTo(r) : undefined}>
                <td className="pt-2 pb-[7px] align-top text-ink-2">
                  <Where pos={r.pos} height={r.height} bays={r.bays} bay={r.bay} />
                </td>
                <td className="pt-2 pb-[7px] align-top !whitespace-normal [overflow-wrap:anywhere]">
                  {open ? (
                    <button className={`text-left hover:underline ${r.key === row?.key ? "font-semibold" : ""}`} onClick={(e) => (e.stopPropagation(), goTo(r))}>
                      {r.name || r.item?.model || t("check.verdict.added")}
                    </button>
                  ) : r.device ? (
                    <Link to={`/devices/${r.device}`} className="hover:underline">
                      {r.name}
                    </Link>
                  ) : (
                    r.name || r.item?.model || t("check.verdict.added")
                  )}
                </td>
                {/* What was read off a device and said of it, under the mark, so that an ended
                    check keeps it in sight. */}
                <td className="pt-2 pb-[7px] align-top !whitespace-normal">
                  <span className="flex flex-col gap-0.5">
                    <VerdictWord verdict={r.item?.verdict} />
                    {r.item?.serial && <span className="text-xs leading-4 text-ink-2"><ReadSerial serial={r.item.serial} /></span>}
                    {r.item?.note && <span className="text-xs leading-4 text-ink-2 [overflow-wrap:anywhere]">{plain(r.item.note)}</span>}
                  </span>
                </td>
              </tr>
            ))}
            {rows.length === 0 && (
              <tr>
                <td colSpan={3} className="text-ink-2">
                  {t("rack.empty")}
                </td>
              </tr>
            )}
          </tbody>
        </table>
      </section>
      {operator && (
        <div className="flex flex-wrap gap-2.5">
          <button className="btn" onClick={() => setAdding(true)}>
            <Plus size={14} /> {t("check.add_found")}
          </button>
          {firstOpen && (
            <button className="btn" onClick={() => setEnding(true)}>
              {t("check.end")}
            </button>
          )}
          {/* Deleting the check, apart at the row's end: the one thing here that is not taken back. */}
          <span className="ml-auto">
            <MoreMenu label={t("action.more")} bare className="btn-icon" actions={[{ label: t("check.delete"), icon: Trash2, run: () => setDropping(true), danger: true }]} />
          </span>
        </div>
      )}

      {/* The thumb's bar: fixed at the foot, what was found of the device in view. */}
      {operator && row?.device && (
        <FootBar still>
          <div className="mx-auto grid max-w-[592px] grid-cols-3 gap-2.5 px-4 py-3">
            <button className="btn justify-center" disabled={busy} onClick={tap("missing")}>
              <X size={14} /> {t("check.verdict.missing")}
            </button>
            <button className="btn justify-center" disabled={busy} onClick={tap("different")}>
              {t("check.verdict.different")}
            </button>
            {/* The bar's own short word: the verdict's own ran over the button's edge on a phone. */}
            <button className="btn btn-primary justify-center" disabled={busy} onClick={tap("as_recorded")}>
              <CheckIcon size={14} /> {t("check.bar.as_recorded")}
            </button>
          </div>
        </FootBar>
      )}

      {different && <Different key={different.key} row={different} onClose={() => setDiffering(null)} onSave={(x) => mark(different, "different", x)} />}
      {unmarking && (
        <Confirm
          title={t("check.unmark")}
          body={`${unmarking.name || unmarking.model || t("check.verdict.added")}, ${units(t, unmarking.position_u, unmarking.height_u, unmarking)}: ${t(`check.verdict.${unmarking.verdict}`)}`}
          action={t("check.unmark")}
          danger={false}
          onClose={() => setUnmarking(null)}
          onConfirm={async () => {
            await call(api.DELETE("/rack-checks/{id}/items/{item}", { params: { path: { id, item: unmarking.id } }, headers: ifMatch(unmarking.version) }));
            await refresh();
            // The device stays in view, to be marked again; one that was added is gone.
            if (!unmarking.device_id) goTo(undefined);
          }}
        />
      )}
      {adding && <Found check={c} onClose={() => setAdding(false)} onDone={refresh} />}
      {ending && (
        <EndCheck
          left={firstOpen ? (c.to_check ?? []).length : 0}
          onClose={() => setEnding(false)}
          onEnd={async (rest) => {
            const out = await call(api.POST("/rack-checks/{id}/end", { params: { path: { id } }, body: { rest } }));
            const n = out.missing + out.different + out.added;
            const what = n ? t("check.found.some", { n }) : out.unmarked ? t("check.found.nothing") : t("check.found.none");
            toast(out.unmarked ? t("check.ended.partial", { n: out.unmarked, found: what }) : t("check.ended", { found: what }));
            await refresh();
            setParams({}, { replace: true });
          }}
        />
      )}
      {dropping && (
        <Confirm
          title={t("check.delete.title")}
          body={t("check.delete.body", { rack: c.rack_name })}
          action={t("action.delete")}
          onClose={() => setDropping(false)}
          onConfirm={async () => {
            await call(api.DELETE("/rack-checks/{id}", { params: { path: { id } }, headers: ifMatch(c.version) }));
            toast(t("check.deleted"));
            await refresh();
            void nav(`/racks/${c.rack_id}`);
          }}
        />
      )}
    </div>
  );
}

// EndCheck ends the check. With devices not marked yet it asks what of them, as two choices that
// say what each does: left not marked, first, which makes the check partial; or marked as there
// as recorded, which says that someone looked at each. The button under them stays short: the
// choices' own words in it pushed the dialog past a phone's edge.
function EndCheck({ left, onClose, onEnd }: { left: number; onClose: () => void; onEnd: (rest: "leave" | "as_recorded") => Promise<void> }) {
  const { t } = useT();
  const toast = useToast();
  const problem = useCheckProblem();
  const [rest, setRest] = useState<"leave" | "as_recorded">("leave");
  const [busy, setBusy] = useState(false);
  const go = async () => {
    setBusy(true);
    try {
      await onEnd(rest);
      onClose();
    } catch (e) {
      // What went wrong is told; the dialog stays for another try.
      toast(problem(e), "bad");
      setBusy(false);
    }
  };
  const ways = [
    { value: "leave" as const, title: t("check.end.leave_go", { n: left }), body: t("check.end.leave_hint") },
    { value: "as_recorded" as const, title: t("check.end.mark_go"), body: t("check.end.mark_hint") },
  ];
  // The arrows go from one choice to the other, as in any group of choices; Tab goes past both.
  const move = (e: React.KeyboardEvent<HTMLDivElement>) => {
    const by = { ArrowDown: 1, ArrowRight: 1, ArrowUp: -1, ArrowLeft: -1 }[e.key];
    if (!by) return;
    e.preventDefault();
    const next = (ways.findIndex((w) => w.value === rest) + by + ways.length) % ways.length;
    setRest(ways[next]!.value);
    e.currentTarget.querySelectorAll<HTMLElement>("[role=radio]")[next]?.focus();
  };
  return (
    <Dialog
      title={t("check.end.title")}
      onClose={onClose}
      hold={() => busy}
      actions={
        <>
          <button className="btn" onClick={onClose} disabled={busy}>
            {t("action.cancel")}
          </button>
          <button className="btn btn-primary" onClick={() => void go()} disabled={busy} autoFocus={left === 0}>
            {t("check.end")}
          </button>
        </>
      }
    >
      {left > 0 && (
        <div className="flex flex-col gap-3">
          <p>{t("check.end.left", { n: left })}</p>
          <div role="radiogroup" aria-label={t("check.end.title")} className="flex flex-col gap-2" onKeyDown={move}>
            {ways.map((w) => {
              const on = rest === w.value;
              return (
                <button
                  key={w.value}
                  type="button"
                  role="radio"
                  aria-checked={on}
                  tabIndex={on ? 0 : -1}
                  autoFocus={on}
                  onClick={() => setRest(w.value)}
                  className={`rounded-[var(--r-md)] border px-3.5 py-2.5 text-left transition-colors duration-150 ${on ? "border-[var(--accent)] bg-[var(--accent-soft)]" : "border-line-2 hover:border-[var(--ink-3)]"}`}
                >
                  <span className="block font-semibold text-ink">{w.title}</span>
                  <span className="mt-0.5 block text-ink-2">{w.body}</span>
                </button>
              );
            })}
          </div>
        </div>
      )}
    </Dialog>
  );
}

// Different asks what is not as recorded: the serial on the label, a note, and a photo, which
// goes to the device's photos first. Left without saving it asks first when something was typed,
// and a photo taken in it goes again: the mark it was for was not made.
function Different({ row, onClose, onSave }: { row: Row; onClose: () => void; onSave: (x: { serial: string; note: string; photo_id?: number }) => Promise<unknown> }) {
  const { t } = useT();
  const toast = useToast();
  const problem = useCheckProblem();
  const [serial, setSerial] = useState(row.item?.serial ?? "");
  const [note, setNote] = useState(row.item?.note ?? "");
  const [photo, setPhoto] = useState<number | undefined>(row.item?.photo_id ?? undefined);
  // The photo taken here, with its version, which goes when the sheet is left without saving.
  const [taken, setTaken] = useState<{ id: number; version: number } | null>(null);
  const [sending, setSending] = useState(false);
  const [busy, setBusy] = useState(false);
  const saved = useRef(false);
  const camera = useRef<HTMLInputElement>(null);
  const ok = !!(serial.trim() || note.trim() || photo);
  const dirty = serial !== (row.item?.serial ?? "") || note !== (row.item?.note ?? "") || !!taken;
  const leave = () => {
    if (taken && !saved.current) void api.DELETE("/photos/{id}", { params: { path: { id: taken.id } }, headers: ifMatch(taken.version) });
    onClose();
  };
  // A picture that is on its way into the note, beside the photo of the device.
  const noting = useSending();
  const { hold, close, question } = useUnsaved(dirty || noting, busy || sending, leave, () => saved.current);
  const take = async (f?: File) => {
    if (!f || !row.device) return;
    setSending(true);
    try {
      const small = await shrink(f);
      const p = await call(api.POST("/photos", { body: { device_id: row.device, caption: note.trim().slice(0, 200), file: await base64(small) } }));
      // A second photo takes the place of the first, which goes then.
      if (taken) void api.DELETE("/photos/{id}", { params: { path: { id: taken.id } }, headers: ifMatch(taken.version) });
      setTaken({ id: p.id, version: p.version });
      setPhoto(p.id);
      toast(t("check.different.photo_added"));
    } catch (e) {
      toast(problem(e), "bad");
    } finally {
      setSending(false);
    }
  };
  const save = async () => {
    setBusy(true);
    try {
      // Saved before the page moves on to the next device, which the sheet would ask about.
      saved.current = true;
      await onSave({ serial: serial.trim(), note: note.trim(), photo_id: photo });
    } catch {
      saved.current = false;
      // What went wrong was told; the sheet stays for another try.
    } finally {
      setBusy(false);
    }
  };
  return (
    <Sheet
      title={t("check.different.title", { name: row.name })}
      subtitle={units(t, row.pos, row.height, row)}
      onClose={leave}
      hold={hold}
      width={420}
      footer={
        <>
          <button className="btn" onClick={close}>
            {t("action.cancel")}
          </button>
          <button className="btn btn-primary" disabled={!ok || busy || sending || noting} onClick={() => void save()}>
            {busy ? t("action.saving") : t("check.verdict.different")}
          </button>
        </>
      }
    >
      <div className="grid gap-4">
        <Field label={t("check.different.serial")} hint={row.recorded?.serial ? `${t("check.recorded_serial")}: ${row.recorded.serial}` : undefined}>
          {(id) => <input id={id} className="field mono" autoFocus maxLength={200} autoCapitalize="characters" autoComplete="off" spellCheck={false} value={serial} onChange={(e) => setSerial(e.target.value)} />}
        </Field>
        <Field label={t("check.different.note")} optional>
          {(id) => <Write id={id} rows={4} value={note} onChange={setNote} />}
        </Field>
        <Field label={t("check.different.photo")} optional>
          {() => (
            <div className="flex items-center gap-2.5">
              <button type="button" className="btn" disabled={sending} onClick={() => camera.current?.click()}>
                <Camera size={14} /> {sending ? t("action.saving") : t("check.different.take")}
              </button>
              {photo && (
                <span className="flex items-center gap-2 text-ink-2">
                  <span className="dot dot-ok" aria-hidden="true" />
                  {t("check.different.photo_added")}
                </span>
              )}
              <input ref={camera} type="file" accept="image/*" capture="environment" className="hidden" onChange={(e) => (void take(e.target.files?.[0]), (e.target.value = ""))} />
            </div>
          )}
        </Field>
        {!ok && <p className="text-ink-3">{t("check.different.need")}</p>}
      </div>
      {question}
    </Sheet>
  );
}

// Found adds a device that is in the rack and not on record: where it is, and what its label says.
function Found({ check, onClose, onDone }: { check: Check; onClose: () => void; onDone: () => Promise<unknown> }) {
  const { t } = useT();
  const toast = useToast();
  const problem = useCheckProblem();
  const [unit, setUnit] = useState("");
  const [height, setHeight] = useState("1");
  const [model, setModel] = useState("");
  const [serial, setSerial] = useState("");
  const [note, setNote] = useState("");
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState<ApiError | null>(null);
  const saved = useRef(false);
  // What was typed is asked about before the sheet is left without adding it.
  const dirty = !!(unit || height !== "1" || model || serial || note);
  const noting = useSending();
  const { hold, close, question } = useUnsaved(dirty || noting, busy, onClose, () => saved.current);
  const pos = unit.trim() ? Number(unit) : null;
  const tall = Number(height) || 1;
  const save = async () => {
    setBusy(true);
    setErr(null);
    try {
      const out = await call(api.POST("/rack-checks/{id}/found", { params: { path: { id: check.id } }, body: { position_u: pos, height_u: tall, model: model.trim(), serial: serial.trim(), note } }));
      toast(t("check.found.added", { where: units(t, out.position_u, out.height_u) }));
      saved.current = true;
      await onDone();
      onClose();
    } catch (e) {
      if (e instanceof ApiError) setErr(e);
      toast(problem(e), "bad");
    } finally {
      setBusy(false);
    }
  };
  // In the page's language: the server's own words for a field are English.
  const { fe } = useFieldText(err, (field) => (field === "position_u" ? t("error.out_of_rack") : undefined));
  return (
    <Sheet
      title={t("check.found.title")}
      subtitle={check.rack_name}
      onClose={onClose}
      hold={hold}
      width={420}
      problem={err}
      footer={
        <>
          <button className="btn" onClick={close}>
            {t("action.cancel")}
          </button>
          <button className="btn btn-primary" disabled={busy || noting || (pos != null && !(pos >= 1))} onClick={() => void save()}>
            {busy ? t("action.saving") : t("action.add")}
          </button>
        </>
      }
    >
      <div className="grid grid-cols-2 gap-4">
        <Field label={t("check.found.unit")} hint={t("check.found.unit.hint")} error={fe("position_u")}>
          {(id) => <input id={id} className="field" inputMode="numeric" autoFocus value={unit} onChange={(e) => setUnit(e.target.value.replace(/\D/g, ""))} aria-invalid={!!fe("position_u")} />}
        </Field>
        <Field label={t("check.found.height")} error={fe("height_u")}>
          {(id) => <input id={id} className="field" inputMode="numeric" value={height} onChange={(e) => setHeight(e.target.value.replace(/\D/g, ""))} />}
        </Field>
        <Field label={t("check.found.model")} className="col-span-2" optional>
          {(id) => <input id={id} className="field" maxLength={200} value={model} onChange={(e) => setModel(e.target.value)} />}
        </Field>
        <Field label={t("check.found.serial")} className="col-span-2" optional>
          {(id) => <input id={id} className="field mono" maxLength={200} autoCapitalize="characters" autoComplete="off" spellCheck={false} value={serial} onChange={(e) => setSerial(e.target.value)} />}
        </Field>
        <Field label={t("check.found.note")} className="col-span-2" optional>
          {(id) => <Write id={id} value={note} onChange={setNote} />}
        </Field>
      </div>
      {question}
    </Sheet>
  );
}
