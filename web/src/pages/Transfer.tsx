// Import and export: a few tiles, each for one way in or out, and a stepped sheet at the
// window's edge for the ways in. A spreadsheet goes file, columns, check; a dcimsum file goes
// file, check; a NetBox or an openDCIM goes connect, check. Every import is checked first (a dry run on the server) and stores all or nothing,
// so the last step shows exactly what was or would be done, row by row where something is wrong.
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { Download, FileUp, Network } from "lucide-react";
import { useEffect, useRef, useState, type ReactNode } from "react";
import { Link, useNavigate } from "react-router";
import { ask } from "../api/ask";
import { ApiError, api, call, type S } from "../api/client";
import { useFieldNames } from "../components/Custom";
import { PageHead, useProblemText } from "../components/Bits";
import { withCode } from "../components/Code";
import { DevicesFile } from "../components/DevicesFile";
import { Combo, Field, PasswordField, Segmented, Toggle } from "../components/Fields";
import { can } from "../components/Header";
import { Confirm, Sheet, useToast } from "../components/Layer";
import { useArrive } from "../components/Skeleton";
import { useT } from "../i18n";
import { base64, MOST_IMPORT, MOST_SHEET } from "../lib/file";
import { base } from "../lib/base";
import { nameOf } from "../lib/models";
import { kgText } from "../lib/weight";
import { NetBoxes } from "./transfer/NetBoxes";
import { OpenDCIMImport } from "./transfer/OpenDCIM";
import { changesOf, comesTo } from "./transfer/outcome";
import { Notes, Problems, useNetBoxHas, useNetboxKey } from "./transfer/Problems";
import { Steps } from "./transfer/Steps";
import { Art, type Subject } from "../components/Art";

type Result = S["ImportResult"];
type Preview = S["TablePreview"];
type Mode = "create" | "update";

// The kinds of things in the order an import goes through them, for listing counts.
// The power chain comes last, as a circuit's PDUs are devices made before it.
const entities = ["site", "room", "room_object", "room_picture", "photo", "role", "rack", "secret_store", "credential", "gateway", "access_path", "credential_rule", "custom_field", "device", "cluster", "cable", "prefix", "reservation", "power_source", "power_panel", "power_circuit", "pdu_circuit"];

export default function Transfer({ me }: { me: S["Me"] }) {
  const { t } = useT();
  const [open, setOpen] = useState<"" | "sheet" | "file" | "netbox" | "opendcim" | "devices">("");
  const admin = can(me, "admin");
  // The tiles come once it is known whether the example's is one of them: coming after the others it moved them all.
  const example = useQuery({ ...ask.example(), enabled: admin });
  // Once it was answered, also by an error: its tile asks again as it comes, which takes the error away until the next answer,
  // and a page that stood on the error came and went as fast as the server refused.
  const known = !admin || example.isFetched;
  const arrive = useArrive(known);
  return (
    <>
      <PageHead title={t("transfer.title")} />
      {/* What comes in and what goes out, apart: two groups, each with its name, 16 px between
          tiles as on every page of tiles and 24 px between the groups. */}
      {known && (
        <div className={`flex flex-col gap-6 ${arrive}`}>
          <Group title={t("transfer.group.in")}>
            <Tile of="sheet" title={t("transfer.sheet.title")} body={t("transfer.sheet.body")}>
              <button className="btn btn-primary" onClick={() => setOpen("sheet")}>
                <FileUp size={14} />
                {t("transfer.sheet.open")}
              </button>
            </Tile>
            {admin && (
              <Tile of="file" title={t("transfer.file.title")} body={t("transfer.file.body")}>
                <button className="btn" onClick={() => setOpen("file")}>
                  <FileUp size={14} />
                  {t("transfer.file.open")}
                </button>
              </Tile>
            )}
            {/* NetBox and openDCIM in one tile: both are another DCIM read over its API, and a tile
                each made the row five long while the example is there. */}
            {admin && (
              <Tile of="compare" title={t("opendcim.tile.title")} body={t("opendcim.tile.body")}>
                <button className="btn" onClick={() => setOpen("netbox")}>
                  <Network size={14} />
                  {t("transfer.netbox.open")}
                </button>
                <button className="btn" onClick={() => setOpen("opendcim")}>
                  <Network size={14} />
                  {t("opendcim.open")}
                </button>
              </Tile>
            )}
            {admin && <ExampleTile />}
          </Group>
          <Group title={t("transfer.group.out")}>
            <ExportTile />
            <Tile of="devices" title={t("transfer.devices.title")} body={t("transfer.devices.body")}>
              <button className="btn" onClick={() => setOpen("devices")}>
                <Download size={14} />
                {t("devices.file.open")}
              </button>
            </Tile>
          </Group>
        </div>
      )}
      {known && admin && <NetBoxes />}
      {open === "sheet" && <SheetImport onClose={() => setOpen("")} />}
      {open === "file" && <FileImport onClose={() => setOpen("")} />}
      {open === "netbox" && <NetBoxImport onClose={() => setOpen("")} />}
      {open === "opendcim" && <OpenDCIMImport onClose={() => setOpen("")} />}
      {open === "devices" && <DevicesFile query={{}} operator onClose={() => setOpen("")} />}
    </>
  );
}

// Group is a named row of tiles: three across on a wide screen, or as many as there are of two or
// four, and two on a middle one, where an odd last tile is as wide as the row.
// The third of three has room for its two buttons in one line, or the first two would be a line taller than what they say.
function Group({ title, children }: { title: string; children: ReactNode }) {
  return (
    <section>
      {/* As tall as a row with a button, as the followed NetBoxes under these have it. */}
      <h2 className="mb-3 flex min-h-[30px] items-center text-ink-2">{title}</h2>
      <div data-flow className="grid gap-4 md:grid-cols-2 md:max-xl:[&>*:last-child:nth-child(odd):not(:only-child)]:col-span-2 xl:grid-cols-[1fr_1fr_minmax(max-content,1fr)] xl:has-[>:nth-child(2):last-child]:grid-cols-2 xl:has-[>:nth-child(4)]:grid-cols-4">{children}</div>
    </section>
  );
}

function Tile({ of, title, body, children }: { of: Subject; title: string; body: ReactNode; children: ReactNode }) {
  return (
    <section className="panel flex flex-col gap-3 px-4 pt-4 pb-5 sm:px-5">
      <div className="flex items-start justify-between gap-4">
        <h2 className="pt-0.5">{title}</h2>
        {/* What goes where, drawn: its foot hangs into the lines of the words, which stay clear of it. */}
        <span className="mt-1 -mb-3 flex-none text-ink-2">
          <Art of={of} size={40} />
        </span>
      </div>
      {/* Its words take the width there is and ask for none: the tile is as wide as its buttons at least. */}
      <p className="w-0 min-w-full flex-1 text-ink-2">{withCode(body)}</p>
      {/* 12 px: two buttons that wrap on a narrow window stand clearly apart, not 8 px close. */}
      <div className="flex flex-wrap items-end gap-3">{children}</div>
    </section>
  );
}

// The export is one file. With pictures under the plans it can be many megabytes, so those can be
// left out; the switch is there only when a room has one.
function ExportTile() {
  const { t } = useT();
  const [pictures, setPictures] = useState(true);
  const [room, setRoom] = useState(0);
  const rooms = useQuery({ queryKey: ["rooms"], queryFn: () => call(api.GET("/rooms")) });
  const items = rooms.data?.items ?? [];
  const some = items.some((r) => r.picture && (!room || r.id === room));
  const query = [room && `room_id=${room}`, some && !pictures && "pictures=false"].filter(Boolean).join("&");
  return (
    <Tile of="out" title={t("transfer.export.title")} body={t("transfer.export.body")}>
      {items.length > 1 && (
        // The button on its line, where there is room: under it, the tile beside was as much taller than what it says.
        <div className="min-w-[200px] flex-1">
          <Field label={t("transfer.export.what")}>
            {(id) => (
              <Combo
                id={id}
                value={room}
                options={[{ value: 0, label: t("transfer.export.all") }, ...items.map((r) => ({ value: r.id, label: `${r.site_name} / ${r.name}` }))]}
                onChange={setRoom}
              />
            )}
          </Field>
        </div>
      )}
      {/* A plain link: the browser saves the answer under the name the server gives it. */}
      <a className="btn" href={`${base}/api/v1/export${query && `?${query}`}`} download>
        <Download size={14} />
        {t("transfer.export.open")}
      </a>
      {some && (
        <div className="flex basis-full items-center justify-between gap-4 pt-1">
          <label htmlFor="export-pictures">{t("transfer.export.pictures")}</label>
          <Toggle id="export-pictures" checked={pictures} onChange={setPictures} />
        </div>
      )}
    </Tile>
  );
}

// The example tile shows only while something of the example is still there.
function ExampleTile() {
  const { t } = useT();
  const qc = useQueryClient();
  const toast = useToast();
  const problem = useProblemText();
  const [asking, setAsking] = useState(false);
  const [left, setLeft] = useState<Result | null>(null);
  const example = useQuery(ask.example());
  const counts = example.data?.counts ?? {};
  if (!example.data || Object.keys(counts).length === 0) return null;
  // What a removal would take out, and what of the example would stay for being changed or in use.
  const n = (k: string) => (counts[k]?.deleted ?? 0) + (counts[k]?.skipped ?? 0);
  const remove = async () => {
    try {
      const res = await call(api.POST("/example/remove"));
      if (!res.applied) {
        // Something of the person's own is in the way: nothing was deleted, and the tile
        // lists what is in the way.
        setLeft(res);
        toast(t("transfer.example.in_way", { n: res.problems.length }), "bad");
        return;
      }
      setLeft(null);
      await qc.invalidateQueries();
      toast(t("transfer.example.done"));
    } catch (e) {
      toast(problem(e), "bad");
    }
  };
  return (
    <Tile of="racks" title={t("transfer.example.title")} body={t("transfer.example.body", { devices: n("device"), racks: n("rack"), cables: n("cable") })}>
      <button className="btn btn-danger" onClick={() => setAsking(true)}>
        {t("transfer.example.remove")}
      </button>
      {left && <Problems problems={left.problems} />}
      {asking && (
        <Confirm
          title={t("transfer.example.confirm")}
          body={t("transfer.example.confirm.body")}
          action={t("transfer.example.remove")}
          onConfirm={remove}
          onClose={() => setAsking(false)}
        />
      )}
    </Tile>
  );
}

// Pick is a drop area with a button: a file dropped on it, or chosen, is handed over.
function Pick({ accept, onFile, busy, error }: { accept: string; onFile: (f: File) => void; busy: boolean; error?: string }) {
  const { t } = useT();
  const input = useRef<HTMLInputElement>(null);
  const [over, setOver] = useState(false);
  return (
    <div>
      <div
        className={`flex flex-col items-center gap-3 rounded-[var(--r-lg)] border-2 border-dashed px-6 py-10 text-center transition-colors duration-150 ${
          over ? "border-[var(--accent)] bg-[var(--hover)]" : "border-line-2"
        }`}
        onDragOver={(e) => {
          e.preventDefault();
          setOver(true);
        }}
        onDragLeave={() => setOver(false)}
        onDrop={(e) => {
          e.preventDefault();
          setOver(false);
          const f = e.dataTransfer.files[0];
          if (f) onFile(f);
        }}
      >
        <FileUp size={22} className="text-ink-3" />
        <div className="text-ink-2">{t("transfer.pick.drop")}</div>
        <button className="btn" disabled={busy} onClick={() => input.current?.click()}>
          {busy ? t("transfer.pick.reading") : t("transfer.pick.choose")}
        </button>
        <input
          ref={input}
          type="file"
          accept={accept}
          className="hidden"
          onChange={(e) => {
            const f = e.target.files?.[0];
            if (f) onFile(f);
            e.target.value = "";
          }}
        />
      </div>
      {error && (
        <div className="error-text mt-2" role="alert">
          {withCode(error)}
        </div>
      )}
    </div>
  );
}

// useReview works out what an import would do as its step opens, and again when anything it is of
// changes: the step is called Review, and asked for one more press on a button of the same name. What
// is typed waits for a pause. The one before that is not answered yet is given up.
function useReview(open: boolean, now: string, run: (signal: AbortSignal) => Promise<void>) {
  const latest = useRef(run);
  useEffect(() => {
    latest.current = run;
  });
  const begun = useRef(false);
  useEffect(() => {
    if (!open) {
      begun.current = false;
      return;
    }
    const stop = new AbortController();
    const wait = setTimeout(() => void latest.current(stop.signal), begun.current ? 300 : 0);
    begun.current = true;
    return () => {
      clearTimeout(wait);
      stop.abort();
    };
  }, [open, now]);
}

// Checking says that a review is under way, over the last one or in its place.
function Checking({ busy, children }: { busy: boolean; children?: ReactNode }) {
  const { t } = useT();
  return (
    <>
      {busy && (
        <p className="inline-flex items-center gap-2.5 text-ink-2" role="status">
          <span className="dot dot-info dot-wait" />
          {t("transfer.checking")}
        </p>
      )}
      {children && (
        <div className={busy ? "opacity-50" : ""} aria-busy={busy}>
          {children}
        </div>
      )}
    </>
  );
}

function SheetImport({ onClose }: { onClose: () => void }) {
  const { t } = useT();
  const nameOf = useFieldNames();
  const qc = useQueryClient();
  const problem = useProblemText();
  const [step, setStep] = useState(0);
  const [busy, setBusy] = useState(false);
  // Which review is the one at work.
  const turn = useRef(0);
  // While an import is being stored the sheet stays: closed by a slipped key, nobody was told
  // whether it had gone in. A check stores nothing and may be left.
  const [storing, setStoring] = useState(false);
  const toast = useToast();
  const [error, setError] = useState("");
  const [file, setFile] = useState<{ name: string; data: string } | null>(null);
  const [preview, setPreview] = useState<Preview | null>(null);
  const [sheet, setSheet] = useState("");
  const [mapping, setMapping] = useState<Record<string, number>>({});
  const [mode, setMode] = useState<Mode>("create");
  const [missing, setMissing] = useState(false);
  const [site, setSite] = useState("");
  const [room, setRoom] = useState("");
  const [newSite, setNewSite] = useState("");
  const [skip, setSkip] = useState(false);
  const [result, setResult] = useState<Result | null>(null);
  const [leftOut, setLeftOut] = useState<S["ImportProblem"][]>([]);
  // Which file was read: a file picked again, even one of the same name, is a new one.
  const [gen, setGen] = useState(0);
  // What a passed check was of. Import is on only while everything it reads is as it was then:
  // a flag turned off by hand at each change missed going back and picking another file, and
  // the other file was imported unchecked.
  const now = JSON.stringify([gen, sheet, mapping, mode, missing, skip, site.trim(), room.trim(), newSite]);
  const [checkedAt, setCheckedAt] = useState<string | null>(null);
  const checked = checkedAt === now;
  const rooms = useQuery({ queryKey: ["rooms"], queryFn: () => call(api.GET("/rooms")) });
  const roomList = rooms.data?.items ?? [];
  const sites = useQuery(ask.sites()).data?.items ?? [];
  // Rooms that the rows name and that are not there yet are made in the site of the row. A sheet that names none is asked for
  // one where there are several.
  const asksSite = missing && sites.length > 1 && "room" in mapping && !("site" in mapping);

  // read sends the file (and the sheet of a workbook) and gets the columns and the guess.
  const read = async (name: string, data: string, sheetName = "") => {
    setBusy(true);
    setError("");
    try {
      const out = await call(api.POST("/import/table", { body: { filename: name, file: data, sheet: sheetName || undefined, mode: "create" } }));
      setFile({ name, data });
      setGen((g) => g + 1);
      setPreview(out.preview);
      setSheet(out.preview.sheet ?? "");
      setMapping(out.preview.guess ?? {});
      setResult(null);
      setStep(1);
    } catch (e) {
      setError(problem(e));
    } finally {
      setBusy(false);
    }
  };
  // run checks (dry) or imports with the mapping and the options.
  const run = async (dry: boolean, signal?: AbortSignal) => {
    if (!file) return;
    const at = now;
    const mine = ++turn.current;
    setBusy(true);
    setStoring(!dry);
    setError("");
    try {
      const out = await call(
        api.POST("/import/table", {
          signal,
          body: {
            filename: file.name,
            file: file.data,
            sheet: sheet || undefined,
            mapping,
            mode,
            dry_run: dry,
            create_missing: missing,
            skip_problems: skip,
            site: site.trim() || undefined,
            room: room.trim() || undefined,
            new_room_site: asksSite && newSite ? newSite : undefined,
          },
        }),
      );
      setResult(out.result ?? null);
      setLeftOut(out.left_out);
      setCheckedAt(dry && !!out.result && out.result.problems.length === 0 ? at : null);
      if (out.result?.applied) {
        toast(t("transfer.outcome.done"));
        await qc.invalidateQueries();
        setStep(3);
      }
    } catch (e) {
      if (!signal?.aborted) setError(problem(e));
    } finally {
      // Not when the next one is at work already, which this one was given up for.
      if (mine === turn.current) {
        setBusy(false);
        setStoring(false);
      }
    }
  };
  useReview(step === 2, now, (signal) => run(true, signal));

  const names = [t("transfer.step.file"), t("transfer.step.columns"), t("transfer.step.check")];
  const cols = preview?.columns ?? [];
  // The first value under a column, to show what a choice would read.
  const sample = (c: number) => preview?.rows.find((r) => (r?.[c] ?? "") !== "")?.[c] ?? "";
  // What the sheet has and no field takes does not come over: said under the columns and at the review,
  // or whoever has it in the sheet looks for it in the records. A column with neither a name nor
  // anything in it is none.
  const used = new Set(Object.values(mapping));
  const others = cols.map((c, i) => (used.has(i) || (!c && !sample(i)) ? "" : c || t("transfer.columns.unnamed", { n: i + 1 }))).filter(Boolean);
  const unused = others.length > 0 && t("transfer.columns.unused", { names: others.join(", ") });
  const options = [{ value: -1, label: <span className="text-ink-3">{t("transfer.columns.none")}</span>, text: "" }, ...cols.map((c, i) => ({ value: i, label: c || t("transfer.columns.unnamed", { n: i + 1 }), text: c }))];
  const footer =
    step === 1 ? (
      <>
        <button className="btn" onClick={() => setStep(0)}>
          {t("action.back")}
        </button>
        <button className="btn btn-primary" disabled={mapping.name === undefined} onClick={() => setStep(2)}>
          {t("action.next")}
        </button>
      </>
    ) : step === 2 ? (
      <>
        <button className="btn" disabled={storing} onClick={() => setStep(1)}>
          {t("action.back")}
        </button>
        {/* The review runs by itself; one that got no answer is asked for again here. */}
        {error && (
          <button className="btn" disabled={busy} onClick={() => run(true)}>
            {t("transfer.check_again")}
          </button>
        )}
        {/* Nor with nothing that would come in, which the review says. */}
        <button className="btn btn-primary" disabled={busy || !checked || !result || changesOf(result) === 0} onClick={() => run(false)}>
          {t("transfer.import")}
        </button>
      </>
    ) : step === 3 ? (
      <After result={result} onClose={onClose} />
    ) : undefined;

  return (
    <Sheet title={t("transfer.sheet.title")} subtitle={file?.name} onClose={onClose} hold={() => storing} step={step} footer={footer} width={640}>
      <Steps names={names} at={Math.min(step, 2) + (step === 3 ? 1 : 0)} />
      {step === 0 && <Pick accept=".csv,.tsv,.txt,.xlsx" busy={busy} error={error} onFile={async (f) => (f.size > MOST_SHEET ? setError(t("error.too_large")) : read(f.name, await base64(f)))} />}
      {step === 1 && preview && (
        <div className="flex flex-col gap-4">
          <p className="text-ink-2">{t("transfer.columns.lead", { n: preview.row_count })}</p>
          {(preview.sheets?.length ?? 0) > 1 && file && (
            <Field label={t("transfer.columns.sheet")}>
              {(id) => (
                <Combo
                  id={id}
                  value={sheet}
                  options={(preview.sheets ?? []).map((s) => ({ value: s, label: s }))}
                  onChange={(s) => read(file.name, file.data, s)}
                  disabled={busy}
                />
              )}
            </Field>
          )}
          {/* Fixed columns, so a long first value is cut with an ellipsis instead of widening the
              table past the sheet; on a phone the first values give their room to the longest
              names (Support contract) and the choices. */}
          <table className="table table-fixed">
            <thead>
              <tr>
                <th className="w-[38%] sm:w-[34%]">{t("transfer.columns.field")}</th>
                <th>{t("transfer.columns.column")}</th>
                <th className="hidden w-[30%] sm:table-cell">{t("transfer.columns.sample")}</th>
              </tr>
            </thead>
            <tbody>
              {preview.fields.map((f) => {
                const c = mapping[f];
                return (
                  <tr key={f}>
                    {/* A long name goes on below: on a phone it ran over the choice beside it. */}
                    <td className="py-[7px] whitespace-normal">
                      {nameOf(f) ?? t(`transfer.field.${f}`)}
                      {f === "name" && <span className="ml-1 text-bad">*</span>}
                    </td>
                    <td className="py-1 pointer-coarse:py-2.5">
                      <Combo
                        value={c ?? -1}
                        options={options}
                        invalid={f === "name" && c === undefined}
                        onChange={(v) => {
                          const next = { ...mapping };
                          // A column fills one field: taking it here takes it from another.
                          for (const [k, col] of Object.entries(next)) if (col === v) delete next[k];
                          if (v === -1) delete next[f];
                          else next[f] = v;
                          setMapping(next);
                          setCheckedAt(null);
                        }}
                      />
                    </td>
                    <td className="mono hidden truncate text-ink-2 sm:table-cell">{c === undefined ? "" : sample(c)}</td>
                  </tr>
                );
              })}
            </tbody>
          </table>
          {mapping.name === undefined && <div className="error-text">{t("transfer.columns.need_name")}</div>}
          {unused && <p className="break-words text-ink-2">{unused}</p>}
        </div>
      )}
      {step === 2 && (
        <div className="flex flex-col gap-4">
          <Options mode={mode} setMode={(m) => (setMode(m), setCheckedAt(null))} missing={missing} setMissing={(v) => (setMissing(v), setCheckedAt(null))} />
          <Toggle checked={skip} onChange={(v) => (setSkip(v), setCheckedAt(null))} label={t("transfer.netbox.skip")} />
          {/* The room for rows that name a rack but no room: one of the rooms there are, or,
              with none yet, the names of the site and room to make. */}
          {roomList.length > 0 ? (
            <Field label={t("transfer.place.room")} hint={t("transfer.place.hint")}>
              {(id) => (
                <Combo
                  id={id}
                  value={`${site}\u0001${room}`}
                  options={[
                    { value: "\u0001", label: <span className="text-ink-2">{t("transfer.place.as_rows")}</span>, text: "" },
                    ...roomList.map((r) => ({ value: `${r.site_name}\u0001${r.name}`, label: r.name, text: `${r.site_name} ${r.name}`, hint: r.site_name })),
                  ]}
                  onChange={(v) => {
                    const [s, r] = v.split("\u0001");
                    setSite(s ?? "");
                    setRoom(r ?? "");
                    setCheckedAt(null);
                  }}
                />
              )}
            </Field>
          ) : (
            missing && (
              <div className="grid gap-4 sm:grid-cols-2">
                <Field label={t("transfer.place.new_site")} hint={t("transfer.place.new_hint")}>
                  {(id) => <input id={id} className="field" value={site} onChange={(e) => (setSite(e.target.value), setCheckedAt(null))} />}
                </Field>
                <Field label={t("transfer.place.new_room")}>
                  {(id) => <input id={id} className="field" value={room} onChange={(e) => (setRoom(e.target.value), setCheckedAt(null))} />}
                </Field>
              </div>
            )
          )}
          {asksSite && (
            <Field label={t("transfer.place.made_in")}>
              {(id) => <Combo id={id} value={newSite} options={[{ value: "", label: <span className="text-ink-2">{t("transfer.place.made_in.none")}</span>, text: "" }, ...sites.map((s) => ({ value: s.name, label: s.name }))]} onChange={(v) => (setNewSite(v), setCheckedAt(null))} />}
            </Field>
          )}
          {error && (
            <div className="error-text" role="alert">
              {error}
            </div>
          )}
          <Checking busy={busy && !storing}>{result && <Outcome result={result} canMake={!missing} left={leftOut.length} />}</Checking>
          <LeftOut problems={leftOut} result={result} />
          {unused && <p className="break-words text-ink-2">{unused}</p>}
        </div>
      )}
      {step === 3 && result && (
        <div className="flex flex-col gap-4">
          <Outcome result={result} left={leftOut.length} />
          <LeftOut problems={leftOut} result={result} />
        </div>
      )}
    </Sheet>
  );
}

// After are the buttons of an import that is in: to what came in, and the way out. One from another
// DCIM ended at Done alone, with nothing on the page of what it brought.
export function After({ result, onClose }: { result?: Result | null; onClose: () => void }) {
  const { t } = useT();
  const nav = useNavigate();
  const came = (...kinds: string[]) => kinds.some((k) => result?.counts[k]);
  return (
    <>
      {came("device") && (
        <button className="btn" onClick={() => nav("/devices")}>
          {t("transfer.open_devices")}
        </button>
      )}
      {came("power_source", "power_panel", "power_circuit") && (
        <button className="btn" onClick={() => nav("/power")}>
          {t("transfer.open_power")}
        </button>
      )}
      <button className="btn btn-primary" onClick={onClose}>
        {t("action.done")}
      </button>
    </>
  );
}

// LeftOut lists what an import goes on without, folded: it is known, and the counts come first. With nothing that
// comes in it is open, as why is all there is to say.
export function LeftOut({ problems, result }: { problems: S["ImportProblem"][]; result?: Result | null }) {
  const { t } = useT();
  if (problems.length === 0) return null;
  const none = !!result && result.problems.length === 0 && changesOf(result) === 0;
  return (
    <details key={String(none)} open={none}>
      <summary className="cursor-pointer text-ink-2">{t(result?.applied ? "transfer.left_out.done" : "transfer.netbox.left_out", { n: problems.length })}</summary>
      <div className="mt-2">
        <Problems problems={problems} />
      </div>
    </details>
  );
}

// update names the second choice by where the values come from: a file, unless said otherwise.
export function Options({ mode, setMode, missing, setMissing, update }: { mode: Mode; setMode: (m: Mode) => void; missing?: boolean; setMissing?: (v: boolean) => void; update?: string }) {
  const { t } = useT();
  return (
    <>
      <Field label={t("transfer.mode")}>
        {() => (
          <Segmented
            value={mode}
            onChange={setMode}
            options={[
              { value: "create", label: t("transfer.mode.create") },
              { value: "update", label: update ?? t("transfer.mode.update") },
            ]}
          />
        )}
      </Field>
      {setMissing && <Toggle checked={!!missing} onChange={setMissing} label={t("transfer.missing")} />}
    </>
  );
}

// metres is the size of a room as its plan says it.
const metres = (w: number, d: number) => ({ w: w / 1000, d: d / 1000 });

// Outcome is what an import did or would do: a line of counts, then every problem.
// canMake: the import may be told to make what is missing, and was not. left is how many things it goes on without.
export function Outcome({ result, canMake, left = 0 }: { result: Result; canMake?: boolean; left?: number }) {
  const { t, locale } = useT();
  const rows = entities.filter((e) => result.counts[e]).map((e) => [e, result.counts[e]!] as const);
  const problems = result.problems ?? [];
  const come = comesTo(result, left);
  return (
    <div className="flex flex-col gap-4">
      {/* Done is said by the dot: green words on a glass sheet fall under 4.5:1 on a light page. */}
      <div className={`flex items-center gap-2 ${problems.length ? "text-bad" : ""}`}>
        <span className={`dot dot-${come.tone}`} />
        {t(come.key, { n: come.n, left })}
      </div>
      {rows.length > 0 && (
        // On a phone a heading or a name of more words takes a second line: in one line each, the last
        // column was out of the sheet.
        <table className="table max-sm:[&_td:first-child]:py-2 max-sm:[&_td:first-child]:whitespace-normal max-sm:[&_th]:py-2 max-sm:[&_th]:leading-4 max-sm:[&_th]:whitespace-normal">
          <thead>
            <tr>
              <th />
              <th className="text-right">{t("transfer.count.created")}</th>
              <th className="text-right">{t("transfer.count.updated")}</th>
              <th className="text-right">{t("transfer.count.unchanged")}</th>
              <th className="text-right">{t("transfer.count.skipped")}</th>
            </tr>
          </thead>
          <tbody>
            {rows.map(([e, c]) => (
              <tr key={e}>
                <td>{t(`transfer.entity.${e}`)}</td>
                <td className="mono text-right">{c.created || ""}</td>
                <td className="mono text-right">{c.updated || ""}</td>
                <td className="mono text-right text-ink-2">{c.unchanged || ""}</td>
                <td className="mono text-right text-ink-2">{c.skipped || ""}</td>
              </tr>
            ))}
          </tbody>
        </table>
      )}
      {(result.grown ?? []).map((g) => (
        <p key={g.room} className="text-ink-2">
          {t("transfer.grown", { room: g.room, was: t("plan.room.size", metres(g.was_width_mm, g.was_depth_mm)), now: t("plan.room.size", metres(g.width_mm, g.depth_mm)) })}
        </p>
      ))}
      {/* What new devices got that the sheet does not say, by model. */}
      {(result.filled ?? []).length > 0 && (
        <p className="text-ink-2">
          {t("transfer.filled", {
            models: result
              .filled!.map((f) =>
                t("transfer.filled.one", {
                  model: nameOf(f),
                  n: f.devices,
                  what: [f.height_u != null && `${f.height_u}U`, f.weight_kg != null && `${kgText(locale, f.weight_kg, 2)} kg`, ...f.fields.filter((x) => x !== "height_u" && x !== "weight_kg").map((x) => t(x === "pdu_outlets" ? "device.pdu_outlets" : `transfer.field.${x}`))].filter(Boolean).join(", "),
                }),
              )
              .join(", "),
          })}
        </p>
      )}
      {(result.no_token ?? []).length > 0 && (
        <p className="text-ink-2">
          <Link to="/access/stores" className="hover:text-ink hover:underline">
            {t("transfer.no_token", { names: result.no_token!.join(", ") })}
          </Link>
        </p>
      )}
      {canMake && problems.some((p) => p.code === "not_found" && ["site", "room", "rack", "role"].includes(p.field ?? "")) && <p className="text-ink-2">{t("transfer.problem.make_missing")}</p>}
      {problems.length > 0 && <Problems problems={problems} />}
    </div>
  );
}

// A dcimsum file: read in the browser first, to say what is in it before anything is sent.
function FileImport({ onClose }: { onClose: () => void }) {
  const { t } = useT();
  const qc = useQueryClient();
  const problem = useProblemText();
  const [step, setStep] = useState(0);
  const [busy, setBusy] = useState(false);
  // While an import is being stored the sheet stays: closed by a slipped key, nobody was told
  // whether it had gone in. A check stores nothing and may be left.
  const [storing, setStoring] = useState(false);
  const turn = useRef(0);
  const toast = useToast();
  const [error, setError] = useState("");
  const [doc, setDoc] = useState<{ name: string; body: S["ImportDocument"] } | null>(null);
  const [mode, setMode] = useState<Mode>("create");
  const [missing, setMissing] = useState(false);
  const [result, setResult] = useState<Result | null>(null);
  // As for a spreadsheet: Import is on only while the file and the options are those checked.
  const [gen, setGen] = useState(0);
  const now = JSON.stringify([gen, mode, missing]);
  const [checkedAt, setCheckedAt] = useState<string | null>(null);
  const checked = checkedAt === now;

  const read = async (f: File) => {
    setError("");
    try {
      const body = JSON.parse(await f.text()) as S["ImportDocument"];
      if (body?.format !== "dcimsum") throw new Error(t("transfer.file.not_ours"));
      // As it is sent: a file written with an indent is larger than what is in it.
      if (f.size > MOST_IMPORT && new Blob([JSON.stringify(body)]).size > MOST_IMPORT) throw new Error(t("error.too_large"));
      setDoc({ name: f.name, body });
      setGen((g) => g + 1);
      setResult(null);
      setStep(1);
    } catch (e) {
      setError(e instanceof SyntaxError ? t("transfer.file.not_json") : (e as Error).message);
    }
  };
  const run = async (dry: boolean, signal?: AbortSignal) => {
    if (!doc) return;
    const at = now;
    const mine = ++turn.current;
    setBusy(true);
    setStoring(!dry);
    setError("");
    try {
      const out = await call(api.POST("/import", { signal, params: { query: { mode, dry_run: dry, create_missing: missing } }, body: doc.body }));
      setResult(out);
      setCheckedAt(dry && out.problems.length === 0 ? at : null);
      if (out.applied) {
        toast(t("transfer.outcome.done"));
        await qc.invalidateQueries();
        setStep(2);
      }
    } catch (e) {
      if (!signal?.aborted) setError(problem(e));
    } finally {
      if (mine === turn.current) {
        setBusy(false);
        setStoring(false);
      }
    }
  };
  useReview(step === 1, now, (signal) => run(true, signal));
  // What the file holds, by kind, for the line under its name.
  const holds = doc
    ? (
        [
          ["sites", doc.body.sites],
          ["rooms", doc.body.rooms],
          ["racks", doc.body.racks],
          ["devices", doc.body.devices],
          ["cables", doc.body.cables],
          ["prefixes", doc.body.prefixes],
          ["credentials", doc.body.credentials],
        ] as const
      )
        .filter(([, v]) => (v?.length ?? 0) > 0)
        .map(([k, v]) => t(`transfer.holds.${k}`, { n: v!.length }))
        .join(", ")
    : "";
  const footer =
    step === 1 ? (
      <>
        <button className="btn" disabled={storing} onClick={() => setStep(0)}>
          {t("action.back")}
        </button>
        {error && (
          <button className="btn" disabled={busy} onClick={() => run(true)}>
            {t("transfer.check_again")}
          </button>
        )}
        <button className="btn btn-primary" disabled={busy || !checked || !result || changesOf(result) === 0} onClick={() => run(false)}>
          {t("transfer.import")}
        </button>
      </>
    ) : step === 2 ? (
      <After result={result} onClose={onClose} />
    ) : undefined;
  return (
    <Sheet title={t("transfer.file.title")} subtitle={doc?.name} onClose={onClose} hold={() => storing} step={step} footer={footer} width={640}>
      <Steps names={[t("transfer.step.file"), t("transfer.step.check")]} at={step} />
      {step === 0 && <Pick accept=".json,application/json" busy={busy} error={error} onFile={read} />}
      {step >= 1 && doc && (
        <div className="flex flex-col gap-4">
          <p className="text-ink-2">{holds || t("transfer.holds.nothing")}</p>
          {step === 1 && (
            <Options mode={mode} setMode={(m) => (setMode(m), setCheckedAt(null))} missing={missing} setMissing={(v) => (setMissing(v), setCheckedAt(null))} />
          )}
          {error && (
            <div className="error-text" role="alert">
              {error}
            </div>
          )}
          <Checking busy={busy && !storing}>{result && <Outcome result={result} canMake={!missing} />}</Checking>
        </div>
      )}
    </Sheet>
  );
}

// A NetBox, read once over its API. The token stays in this sheet: it goes with each read and is
// gone when the sheet closes. Every check reads NetBox again, so what is imported is what was
// just checked.
function NetBoxImport({ onClose }: { onClose: () => void }) {
  const { t } = useT();
  const qc = useQueryClient();
  const problem = useProblemText();
  const netboxKey = useNetboxKey();
  const has = useNetBoxHas();
  const [step, setStep] = useState(0);
  const [busy, setBusy] = useState(false);
  // While an import is being stored the sheet stays: closed by a slipped key, nobody was told
  // whether it had gone in. A check stores nothing and may be left.
  const [storing, setStoring] = useState(false);
  const toast = useToast();
  const [error, setError] = useState("");
  const [fields, setFields] = useState<Record<string, string>>({});
  const [said, setSaid] = useState<Record<string, string>>({});
  const [url, setUrl] = useState("");
  const [token, setToken] = useState("");
  const [ca, setCA] = useState("");
  const [insecure, setInsecure] = useState(false);
  const [mode, setMode] = useState<Mode>("create");
  const [missing, setMissing] = useState(false);
  const [skip, setSkip] = useState(false);
  const [out, setOut] = useState<S["NetBoxResult"] | null>(null);
  // As for a file: Import is on only while the address, token and options are those checked.
  const now = JSON.stringify([url.trim(), token.trim(), ca.trim(), insecure, mode, missing, skip]);
  const [checkedAt, setCheckedAt] = useState<string | null>(null);
  const checked = checkedAt === now;

  const run = async (dry: boolean) => {
    const at = now;
    setBusy(true);
    setStoring(!dry);
    setError("");
    setFields({});
    setSaid({});
    try {
      const res = await call(
        api.POST("/import/netbox", {
          body: { url: url.trim(), token: token.trim(), ca: ca.trim() || undefined, insecure_tls: insecure, mode, dry_run: dry, create_missing: missing, skip_problems: skip },
        }),
      );
      setOut(res);
      setCheckedAt(dry && (res.result?.problems.length ?? 0) === 0 ? at : null);
      setStep(res.result?.applied ? 2 : 1);
      if (res.result?.applied) {
        toast(t("transfer.outcome.done"));
        await qc.invalidateQueries();
      }
    } catch (e) {
      // A wrong address or token is said under its field, on the first step: the page's own
      // words, and under them on demand the server's, which name what NetBox answered (in
      // English only).
      const f = e instanceof ApiError ? (e.problem.fields ?? []) : [];
      const door = f.filter((x) => x.field === "url" || x.field === "token");
      const at = Object.fromEntries(door.map((x) => [x.field, t(`transfer.netbox.error.${x.field}`)]));
      if (f.some((x) => x.field === "ca")) at.ca = t("netbox.error.ca");
      if (Object.keys(at).length) {
        setFields(at);
        setSaid(Object.fromEntries(door.map((x) => [x.field, x.message])));
        setStep(0);
      } else setError(problem(e));
    } finally {
      setBusy(false);
      setStoring(false);
    }
  };
  const again = () => setCheckedAt(null);
  const footer =
    step === 0 ? (
      <>
        <button className="btn" onClick={onClose}>
          {t("action.cancel")}
        </button>
        <button className="btn btn-primary" disabled={busy || !url.trim() || !token.trim()} onClick={() => run(true)}>
          {t("transfer.netbox.read")}
        </button>
      </>
    ) : step === 1 ? (
      <>
        <button className="btn" disabled={busy} onClick={() => setStep(0)}>
          {t("action.back")}
        </button>
        <button className="btn" disabled={busy} onClick={() => run(true)}>
          {t(out ? "transfer.check_again" : "transfer.check")}
        </button>
        <button className="btn btn-primary" disabled={busy || !checked || !out?.result || changesOf(out.result) === 0} onClick={() => run(false)}>
          {t("transfer.import")}
        </button>
      </>
    ) : (
      <After result={out?.result} onClose={onClose} />
    );
  return (
    <Sheet title={t("transfer.netbox.title")} subtitle={step > 0 ? url : undefined} onClose={onClose} hold={() => storing} step={step} footer={footer} width={640}>
      <Steps names={[t("transfer.step.connect"), t("transfer.step.check")]} at={step} />
      {step === 0 && (
        <div className="flex flex-col gap-4">
          <Field label={t("transfer.netbox.url")} hint={t("transfer.netbox.url.hint")} error={fields.url} said={said.url}>
            {(id) => (
              <input
                id={id}
                className="field mono"
                type="url"
                spellCheck={false}
                placeholder="https://netbox.example.net"
                value={url}
                autoFocus
                aria-invalid={!!fields.url}
                onChange={(e) => setUrl(e.target.value)}
              />
            )}
          </Field>
          <Field label={t("transfer.netbox.token")} hint={t("transfer.netbox.token.hint")} error={fields.token} said={said.token}>
            {(id) => <PasswordField id={id} autoComplete="off" aria-invalid={!!fields.token} value={token} onChange={(e) => setToken(e.target.value)} />}
          </Field>
          <Field label={t("netbox.form.ca")} hint={t("netbox.form.ca.hint")} error={fields.ca} optional>
            {(id) => <textarea id={id} className="field mono text-[12px] pointer-coarse:text-[16px]" rows={2} spellCheck={false} aria-invalid={!!fields.ca} value={ca} onChange={(e) => setCA(e.target.value)} />}
          </Field>
          <Toggle checked={insecure} onChange={setInsecure} label={t("transfer.netbox.insecure")} />
        </div>
      )}
      {step >= 1 && out && (
        <div className="flex flex-col gap-4">
          <p className="text-ink-2">{has(out.netbox_version, out.read)}</p>
          {step === 1 && (
            <>
              <Options mode={mode} setMode={(m) => (setMode(m), again())} missing={missing} setMissing={(v) => (setMissing(v), again())} update={t("transfer.netbox.mode.update")} />
              <Toggle checked={skip} onChange={(v) => (setSkip(v), again())} label={t("transfer.netbox.skip")} />
            </>
          )}
          {out.result && <Outcome result={out.result} left={out.left_out.length} />}
          <LeftOut problems={out.left_out} result={out.result} />
          {out.notes.length > 0 && (
            <details>
              <summary className="cursor-pointer text-ink-2">{t("transfer.netbox.notes", { n: out.notes.length })}</summary>
              <Notes notes={out.notes} where={netboxKey} />
            </details>
          )}
        </div>
      )}
      {busy && <p className="mt-4 text-ink-2">{t("transfer.netbox.reading")}</p>}
      {error && (
        <div className="error-text mt-4" role="alert">
          {error}
        </div>
      )}
    </Sheet>
  );
}
