// Import and export: a few tiles, each for one way in or out, and a stepped sheet at the
// window's edge for the ways in. A spreadsheet goes file, columns, check; a dcimsum file goes
// file, check; a NetBox goes connect, check. Every import is checked first (a dry run on the server) and stores all or nothing,
// so the last step shows exactly what was or would be done, row by row where something is wrong.
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { Check, Download, FileUp, Network } from "lucide-react";
import { useRef, useState, type ReactNode } from "react";
import { useNavigate } from "react-router";
import { ApiError, api, call, type S } from "../api/client";
import { PageHead, useProblemText } from "../components/Bits";
import { DevicesFile } from "../components/DevicesFile";
import { Combo, Field, Segmented, Toggle } from "../components/Fields";
import { can } from "../components/Header";
import { Confirm, Sheet, useToast } from "../components/Layer";
import { useT } from "../i18n";
import { base64 } from "../lib/file";
import { base } from "../lib/base";

type Result = S["ImportResult"];
type Preview = S["TablePreview"];
type Mode = "create" | "update";

// The kinds of things in the order an import goes through them, for listing counts.
const entities = ["site", "room", "room_object", "room_picture", "photo", "role", "rack", "credential", "access_path", "credential_rule", "device", "cluster", "cable", "prefix", "reservation"];

export default function Transfer({ me }: { me: S["Me"] }) {
  const { t } = useT();
  const [open, setOpen] = useState<"" | "sheet" | "file" | "netbox" | "devices">("");
  const admin = can(me, "admin");
  return (
    <>
      <PageHead title={t("transfer.title")} />
      {/* What comes in and what goes out, apart: two groups, each with its name, 16 px between
          tiles as on every page of tiles and 24 px between the groups. */}
      <div className="flex flex-col gap-6">
        <Group title={t("transfer.group.in")}>
          <Tile title={t("transfer.sheet.title")} body={t("transfer.sheet.body")}>
            <button className="btn btn-primary" onClick={() => setOpen("sheet")}>
              <FileUp size={14} />
              {t("transfer.sheet.open")}
            </button>
          </Tile>
          {admin && (
            <Tile title={t("transfer.file.title")} body={t("transfer.file.body")}>
              <button className="btn" onClick={() => setOpen("file")}>
                <FileUp size={14} />
                {t("transfer.file.open")}
              </button>
            </Tile>
          )}
          {admin && (
            <Tile title={t("transfer.netbox.title")} body={t("transfer.netbox.body")}>
              <button className="btn" onClick={() => setOpen("netbox")}>
                <Network size={14} />
                {t("transfer.netbox.open")}
              </button>
            </Tile>
          )}
          {admin && <ExampleTile />}
        </Group>
        <Group title={t("transfer.group.out")}>
          <ExportTile />
          <Tile title={t("transfer.devices.title")} body={t("transfer.devices.body")}>
            <button className="btn" onClick={() => setOpen("devices")}>
              <Download size={14} />
              {t("devices.file.open")}
            </button>
          </Tile>
        </Group>
      </div>
      {open === "sheet" && <SheetImport onClose={() => setOpen("")} />}
      {open === "file" && <FileImport onClose={() => setOpen("")} />}
      {open === "netbox" && <NetBoxImport onClose={() => setOpen("")} />}
      {open === "devices" && <DevicesFile query={{}} operator onClose={() => setOpen("")} />}
    </>
  );
}

// Group is a named row of tiles: three across on a wide screen, or as many as there are of two or
// four, and two on a middle one, where an odd last tile is as wide as the row.
function Group({ title, children }: { title: string; children: ReactNode }) {
  return (
    <section>
      <h2 className="mb-3 text-ink-2">{title}</h2>
      <div className="grid gap-4 md:grid-cols-2 md:max-xl:[&>*:last-child:nth-child(odd):not(:only-child)]:col-span-2 xl:grid-cols-3 xl:has-[>:nth-child(2):last-child]:grid-cols-2 xl:has-[>:nth-child(4)]:grid-cols-4">{children}</div>
    </section>
  );
}

function Tile({ title, body, children }: { title: string; body: ReactNode; children: ReactNode }) {
  return (
    <section className="panel flex flex-col gap-3 px-5 pt-4 pb-5">
      <h2>{title}</h2>
      <p className="flex-1 text-ink-2">{body}</p>
      <div className="flex flex-wrap gap-2">{children}</div>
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
    <Tile title={t("transfer.export.title")} body={t("transfer.export.body")}>
      {items.length > 1 && (
        <div className="basis-full">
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
  const example = useQuery({ queryKey: ["example"], queryFn: () => call(api.GET("/example")), retry: false });
  const counts = example.data?.counts ?? {};
  if (!example.data || Object.keys(counts).length === 0) return null;
  const n = (k: string) => counts[k]?.deleted ?? 0;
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
    <Tile title={t("transfer.example.title")} body={t("transfer.example.body", { devices: n("device"), racks: n("rack"), cables: n("cable") })}>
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

// Steps is where a wizard is: the names of its steps, the done ones ticked.
function Steps({ names, at }: { names: string[]; at: number }) {
  return (
    <ol className="mb-5 flex items-center gap-3">
      {names.map((name, i) => (
        <li key={name} className="flex items-center gap-2">
          {i > 0 && <span className="h-px w-6 bg-[var(--line-2)]" />}
          <span
            className={`grid h-5 w-5 place-items-center rounded-xs border text-xs ${
              i < at ? "border-[var(--primary)] bg-[var(--primary)] text-[var(--on-primary)]" : i === at ? "border-[var(--accent)]" : "border-line-2 text-ink-3"
            }`}
          >
            {i < at ? <Check size={12} /> : i + 1}
          </span>
          <span className={i === at ? "font-semibold" : "text-ink-2"}>{name}</span>
        </li>
      ))}
    </ol>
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
          {error}
        </div>
      )}
    </div>
  );
}

function SheetImport({ onClose }: { onClose: () => void }) {
  const { t } = useT();
  const qc = useQueryClient();
  const nav = useNavigate();
  const problem = useProblemText();
  const [step, setStep] = useState(0);
  const [busy, setBusy] = useState(false);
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
  const [result, setResult] = useState<Result | null>(null);
  // Which file was read: a file picked again, even one of the same name, is a new one.
  const [gen, setGen] = useState(0);
  // What a passed check was of. Import is on only while everything it reads is as it was then:
  // a flag turned off by hand at each change missed going back and picking another file, and
  // the other file was imported unchecked.
  const now = JSON.stringify([gen, sheet, mapping, mode, missing, site.trim(), room.trim()]);
  const [checkedAt, setCheckedAt] = useState<string | null>(null);
  const checked = checkedAt === now;
  const rooms = useQuery({ queryKey: ["rooms"], queryFn: () => call(api.GET("/rooms")) });
  const roomList = rooms.data?.items ?? [];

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
  const run = async (dry: boolean) => {
    if (!file) return;
    const at = now;
    setBusy(true);
    setStoring(!dry);
    setError("");
    try {
      const out = await call(
        api.POST("/import/table", {
          body: {
            filename: file.name,
            file: file.data,
            sheet: sheet || undefined,
            mapping,
            mode,
            dry_run: dry,
            create_missing: missing,
            site: site.trim() || undefined,
            room: room.trim() || undefined,
          },
        }),
      );
      setResult(out.result ?? null);
      setCheckedAt(dry && !!out.result && out.result.problems.length === 0 ? at : null);
      if (out.result?.applied) {
        toast(t("transfer.outcome.done"));
        await qc.invalidateQueries();
        setStep(3);
      }
    } catch (e) {
      setError(problem(e));
    } finally {
      setBusy(false);
      setStoring(false);
    }
  };

  const names = [t("transfer.step.file"), t("transfer.step.columns"), t("transfer.step.check")];
  const cols = preview?.columns ?? [];
  // The first value under a column, to show what a choice would read.
  const sample = (c: number) => preview?.rows.find((r) => (r?.[c] ?? "") !== "")?.[c] ?? "";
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
        <button className="btn" onClick={() => setStep(1)}>
          {t("action.back")}
        </button>
        <button className="btn" disabled={busy} onClick={() => run(true)}>
          {t(result ? "transfer.check_again" : "transfer.check")}
        </button>
        <button className="btn btn-primary" disabled={busy || !checked} onClick={() => run(false)}>
          {t("transfer.import")}
        </button>
      </>
    ) : step === 3 ? (
      <>
        <button className="btn" onClick={() => nav("/devices")}>
          {t("transfer.open_devices")}
        </button>
        <button className="btn btn-primary" onClick={onClose}>
          {t("action.done")}
        </button>
      </>
    ) : undefined;

  return (
    <Sheet title={t("transfer.sheet.title")} subtitle={file?.name} onClose={onClose} hold={() => storing} footer={footer} width={640}>
      <Steps names={names} at={Math.min(step, 2) + (step === 3 ? 1 : 0)} />
      {step === 0 && <Pick accept=".csv,.tsv,.txt,.xlsx" busy={busy} error={error} onFile={async (f) => read(f.name, await base64(f))} />}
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
              table past the sheet; on a phone the first values give their room to the choices. */}
          <table className="table table-fixed">
            <thead>
              <tr>
                <th className="w-[34%]">{t("transfer.columns.field")}</th>
                <th>{t("transfer.columns.column")}</th>
                <th className="hidden w-[30%] sm:table-cell">{t("transfer.columns.sample")}</th>
              </tr>
            </thead>
            <tbody>
              {preview.fields.map((f) => {
                const c = mapping[f];
                return (
                  <tr key={f}>
                    <td>
                      {t(`transfer.field.${f}`)}
                      {f === "name" && <span className="ml-1 text-bad">*</span>}
                    </td>
                    <td className="py-1">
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
        </div>
      )}
      {step === 2 && (
        <div className="flex flex-col gap-5">
          <Options mode={mode} setMode={(m) => (setMode(m), setCheckedAt(null))} missing={missing} setMissing={(v) => (setMissing(v), setCheckedAt(null))} />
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
          {error && (
            <div className="error-text" role="alert">
              {error}
            </div>
          )}
          {result ? <Outcome result={result} canMake={!missing} /> : <p className="text-ink-2">{t("transfer.check.lead")}</p>}
        </div>
      )}
      {step === 3 && result && <Outcome result={result} />}
    </Sheet>
  );
}

function Options({ mode, setMode, missing, setMissing }: { mode: Mode; setMode: (m: Mode) => void; missing: boolean; setMissing: (v: boolean) => void }) {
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
              { value: "update", label: t("transfer.mode.update") },
            ]}
          />
        )}
      </Field>
      <Toggle checked={missing} onChange={setMissing} label={t("transfer.missing")} />
    </>
  );
}

// Outcome is what an import did or would do: a line of counts, then every problem.
// canMake: the import may be told to make what is missing, and was not.
function Outcome({ result, canMake }: { result: Result; canMake?: boolean }) {
  const { t } = useT();
  const rows = entities.filter((e) => result.counts[e]).map((e) => [e, result.counts[e]!] as const);
  const problems = result.problems ?? [];
  return (
    <div className="flex flex-col gap-4">
      <div className={`flex items-center gap-2 ${problems.length ? "text-bad" : result.applied ? "text-ok" : ""}`}>
        <span className={`dot ${problems.length ? "dot-bad" : "dot-ok"}`} />
        {problems.length
          ? t("transfer.outcome.problems", { n: problems.length })
          : result.applied
            ? t("transfer.outcome.done")
            : t("transfer.outcome.ready")}
      </div>
      {rows.length > 0 && (
        <table className="table">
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
      {canMake && problems.some((p) => p.code === "not_found" && ["site", "room", "rack", "role"].includes(p.field ?? "")) && <p className="text-ink-2">{t("transfer.problem.make_missing")}</p>}
      {problems.length > 0 && <Problems problems={problems} />}
    </div>
  );
}

// The kinds of field a refused value can be in, by the field's name (the last part of a path
// such as interfaces[2].address): each has a sentence of its own on the page.
const addressFields = new Set(["host_ip", "bmc_address", "snmp_address", "address", "mgmt_address", "network"]);
const choiceFields = new Set(["kind", "status", "face", "bay", "bmc_protocol", "pdu_phases", "bmc_tls", "purpose", "match", "side", "snmp_enabled", "auth_protocol", "priv_protocol"]);
const numberFields = new Set(["position_u", "height_u", "bays", "pdu_volts", "pdu_amps", "pdu_outlets", "u_height", "ssh_port", "length_m", "priority", "collect_interval_min", "x", "y", "width", "depth"]);
function fieldKind(field: string): "address" | "choice" | "number" | "text" {
  const last = field.split(".").pop()!.replace(/\[\d+\]$/, "");
  return addressFields.has(last) ? "address" : choiceFields.has(last) ? "choice" : numberFields.has(last) ? "number" : "text";
}

// The page's own words for a problem, by its code; the server's English is kept under it where
// it carries what the words cannot (what is in the way). A refused value is said by the kind
// of its field, with the value itself beside it.
function useProblemWords() {
  const { t } = useT();
  return (p: S["ImportProblem"]): { text: string; detail?: string; value?: string } => {
    const own = (key: string) => (t(key) === key ? "" : t(key));
    // What NetBox could not give is said in the page's words for its code, and always with the
    // server's words under it: they name what to put right in NetBox (where a device with no name
    // is, the other end of a cable, the id of the one with the same name), which the page's words
    // cannot. Said as a sheet's rows are, a device with no name was a row with no name, and a
    // cable to a circuit had a value too long.
    if (p.entity === "netbox") {
      const text =
        p.code === "invalid" && p.field === "name"
          ? t("transfer.problem.no_name_netbox")
          : p.code === "not_found"
            ? t("transfer.problem.netbox_gone")
            : own(`error.${p.code}`) || t("admin.field.invalid");
      return { text, detail: p.message };
    }
    switch (p.code) {
      case "required":
        // No name given and none there: the row needs one.
        if (p.field === "room" || p.field === "site") return { text: t(`transfer.problem.no_${p.field}`) };
        return { text: t("error.required"), detail: p.message };
      case "not_found":
        return { text: p.field ? t("transfer.problem.no_such") : t("error.not_found"), value: p.value || undefined };
      case "duplicate": {
        // A sheet's rows with one name: which the others are.
        const rows = p.message.match(/ on row ([\d, ]+)$/)?.[1];
        return { text: rows ? t("transfer.problem.same_name", { rows }) : t("transfer.problem.ambiguous"), value: p.value || undefined, detail: p.value ? undefined : p.message };
      }
      case "ambiguous":
        return { text: p.field === "room" || p.field === "site" ? t(`transfer.problem.which_${p.field}`) : t("transfer.problem.ambiguous"), value: p.value || undefined };
      case "in_use": {
        // "...: device cn02, device my-box" names what is in the way.
        const names = p.message.includes(": ") ? p.message.slice(p.message.indexOf(": ") + 2) : "";
        return { text: t("error.in_use"), detail: names || undefined };
      }
      case "invalid":
        // A name that is not there: a device's name has a word of its own, and a site or a rack
        // of a file was said to be a row with no device name.
        if (p.field === "name" && !p.value) return { text: t(p.entity === "device" ? "transfer.problem.no_name" : "transfer.problem.no_name_other") };
        if (!p.field) return { text: t("error.invalid"), detail: p.message };
        // A text refused without its value (too long, say) keeps the server's words.
        return { text: t(`transfer.problem.invalid.${fieldKind(p.field)}`), value: p.value || undefined, detail: p.value ? undefined : p.message };
      default: {
        // A code with no words of its own is still said in the page's language; the server's
        // English goes under it, as for a value that is not right.
        const words = own(`error.${p.code}`);
        if (!words) return { text: t("admin.field.invalid"), detail: p.message };
        return { text: words };
      }
    }
  };
}

// NetBox things are named by the server kind first, as NetBox names them ("device cn01 (id 5)"):
// the kind is said in the page's language, the names and ids as they are. Shown as sent, the
// column of where was in English on a Korean page.
const netboxKinds = ["IP address", "device", "rack", "cable", "prefix", "site"] as const;
function useNetboxKey() {
  const { t } = useT();
  return (key: string) => {
    const k = netboxKinds.find((x) => key === x || key.startsWith(x + " "));
    return k ? t(`transfer.netbox.kind.${k === "IP address" ? "ip" : k}`) + key.slice(k.length) : key;
  };
}

// How many places of one problem are named before "and n more".
const PLACES = 8;

function Problems({ problems }: { problems: S["ImportProblem"][] }) {
  const { t } = useT();
  const words = useProblemWords();
  const netboxKey = useNetboxKey();
  const fieldWords = (p: S["ImportProblem"]) => {
    const device = p.entity === "device" || (p.entity === "netbox" && p.key.startsWith("device"));
    const key = p.field === "name" && !device ? "transfer.field.name_other" : `transfer.field.${p.field}`;
    return t(key) === key ? p.field : t(key);
  };
  // Where: a sheet's row by its number, the rest by their names.
  const where = (p: S["ImportProblem"]) => {
    const row = p.key.match(/^row (\d+)$/)?.[1];
    return row ? t("transfer.problem.row", { row }) : p.entity === "netbox" ? netboxKey(p.key) : p.key || t(`transfer.entity.${p.entity}`);
  };
  // One thing wrong in many places is said once, with the places: a rack that is not there was
  // the same sentence for every device of a sheet.
  const groups = new Map<string, S["ImportProblem"][]>();
  for (const p of problems) {
    const id = JSON.stringify([p.entity, p.field, p.code, p.value || p.message]);
    groups.set(id, [...(groups.get(id) ?? []), p]);
  }
  return (
    <table className="table">
      <thead>
        <tr>
          <th className="w-[34%]">{t("transfer.problem.where")}</th>
          <th>{t("transfer.problem.what")}</th>
        </tr>
      </thead>
      <tbody>
        {[...groups.values()].map((same, i) => {
          const p = same[0]!;
          return (
            <tr key={i} className="[&>td]:py-1.5 [&>td]:break-words [&>td]:whitespace-normal">
              <td className="align-top">
                <div>
                  {same.slice(0, PLACES).map(where).join(", ")}
                  {same.length > PLACES && <span className="text-ink-3"> {t("detail.more", { n: same.length - PLACES })}</span>}
                </div>
                {/* The field, in the page's words when it is one of a sheet's. A device's name has
                    a word of its own; the name of anything else is a name. */}
                {p.field && <div className="text-xs text-ink-3">{fieldWords(p)}</div>}
              </td>
              <td className="align-top">
                {(() => {
                  const w = words(p);
                  return (
                    <>
                      <div>{w.text}</div>
                      {w.value && <div className="mono break-all text-ink-2">{w.value}</div>}
                      {w.detail && <div className="mono text-xs text-ink-3">{w.detail}</div>}
                    </>
                  );
                })()}
              </td>
            </tr>
          );
        })}
      </tbody>
    </table>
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
      setDoc({ name: f.name, body });
      setGen((g) => g + 1);
      setResult(null);
      setStep(1);
    } catch (e) {
      setError(e instanceof SyntaxError ? t("transfer.file.not_json") : (e as Error).message);
    }
  };
  const run = async (dry: boolean) => {
    if (!doc) return;
    const at = now;
    setBusy(true);
    setStoring(!dry);
    setError("");
    try {
      const out = await call(api.POST("/import", { params: { query: { mode, dry_run: dry, create_missing: missing } }, body: doc.body }));
      setResult(out);
      setCheckedAt(dry && out.problems.length === 0 ? at : null);
      if (out.applied) {
        toast(t("transfer.outcome.done"));
        await qc.invalidateQueries();
        setStep(2);
      }
    } catch (e) {
      setError(problem(e));
    } finally {
      setBusy(false);
      setStoring(false);
    }
  };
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
        <button className="btn" onClick={() => setStep(0)}>
          {t("action.back")}
        </button>
        <button className="btn" disabled={busy} onClick={() => run(true)}>
          {t(result ? "transfer.check_again" : "transfer.check")}
        </button>
        <button className="btn btn-primary" disabled={busy || !checked} onClick={() => run(false)}>
          {t("transfer.import")}
        </button>
      </>
    ) : step === 2 ? (
      <button className="btn btn-primary" onClick={onClose}>
        {t("action.done")}
      </button>
    ) : undefined;
  return (
    <Sheet title={t("transfer.file.title")} subtitle={doc?.name} onClose={onClose} hold={() => storing} footer={footer} width={640}>
      <Steps names={[t("transfer.step.file"), t("transfer.step.check")]} at={step} />
      {step === 0 && <Pick accept=".json,application/json" busy={busy} error={error} onFile={read} />}
      {step >= 1 && doc && (
        <div className="flex flex-col gap-5">
          <p className="text-ink-2">{holds || t("transfer.holds.nothing")}</p>
          {step === 1 && (
            <Options mode={mode} setMode={(m) => (setMode(m), setCheckedAt(null))} missing={missing} setMissing={(v) => (setMissing(v), setCheckedAt(null))} />
          )}
          {error && (
            <div className="error-text" role="alert">
              {error}
            </div>
          )}
          {result ? <Outcome result={result} canMake={!missing} /> : <p className="text-ink-2">{t("transfer.check.lead")}</p>}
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
  const [step, setStep] = useState(0);
  const [busy, setBusy] = useState(false);
  // While an import is being stored the sheet stays: closed by a slipped key, nobody was told
  // whether it had gone in. A check stores nothing and may be left.
  const [storing, setStoring] = useState(false);
  const toast = useToast();
  const [error, setError] = useState("");
  const [fields, setFields] = useState<Record<string, string>>({});
  const [url, setUrl] = useState("");
  const [token, setToken] = useState("");
  const [insecure, setInsecure] = useState(false);
  const [mode, setMode] = useState<Mode>("create");
  const [missing, setMissing] = useState(false);
  const [skip, setSkip] = useState(false);
  const [out, setOut] = useState<S["NetBoxResult"] | null>(null);
  // As for a file: Import is on only while the address, token and options are those checked.
  const now = JSON.stringify([url.trim(), token.trim(), insecure, mode, missing, skip]);
  const [checkedAt, setCheckedAt] = useState<string | null>(null);
  const checked = checkedAt === now;

  const run = async (dry: boolean) => {
    const at = now;
    setBusy(true);
    setStoring(!dry);
    setError("");
    setFields({});
    try {
      const res = await call(
        api.POST("/import/netbox", {
          body: { url: url.trim(), token: token.trim(), insecure_tls: insecure, mode, dry_run: dry, create_missing: missing, skip_problems: skip },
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
      // words first, then the server's, which name what NetBox answered (in English only).
      const f = e instanceof ApiError ? (e.problem.fields ?? []) : [];
      const at = Object.fromEntries(f.filter((x) => x.field === "url" || x.field === "token").map((x) => [x.field, `${t(`transfer.netbox.error.${x.field}`)} ${x.message}`]));
      if (Object.keys(at).length) {
        setFields(at);
        setStep(0);
      } else setError(problem(e));
    } finally {
      setBusy(false);
      setStoring(false);
    }
  };
  const again = () => setCheckedAt(null);
  // What NetBox has, by kind, for the line under the steps.
  const has = out
    ? (
        [
          ["sites", "sites"],
          ["locations", "rooms"],
          ["racks", "racks"],
          ["devices", "devices"],
          ["cables", "cables"],
          ["prefixes", "prefixes"],
          ["ip_addresses", "addresses"],
        ] as const
      )
        .filter(([k]) => (out.read[k] ?? 0) > 0)
        .map(([k, w]) => t(`transfer.holds.${w}`, { n: out.read[k] ?? 0 }))
        .join(", ")
    : "";
  const footer =
    step === 0 ? (
      <button className="btn btn-primary" disabled={busy || !url.trim() || !token.trim()} onClick={() => run(true)}>
        {t("transfer.netbox.read")}
      </button>
    ) : step === 1 ? (
      <>
        <button className="btn" disabled={busy} onClick={() => setStep(0)}>
          {t("action.back")}
        </button>
        <button className="btn" disabled={busy} onClick={() => run(true)}>
          {t(out ? "transfer.check_again" : "transfer.check")}
        </button>
        <button className="btn btn-primary" disabled={busy || !checked} onClick={() => run(false)}>
          {t("transfer.import")}
        </button>
      </>
    ) : (
      <button className="btn btn-primary" onClick={onClose}>
        {t("action.done")}
      </button>
    );
  return (
    <Sheet title={t("transfer.netbox.title")} subtitle={step > 0 ? url : undefined} onClose={onClose} hold={() => storing} footer={footer} width={640}>
      <Steps names={[t("transfer.step.connect"), t("transfer.step.check")]} at={step} />
      {step === 0 && (
        <div className="flex flex-col gap-5">
          <Field label={t("transfer.netbox.url")} hint={t("transfer.netbox.url.hint")} error={fields.url}>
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
          <Field label={t("transfer.netbox.token")} hint={t("transfer.netbox.token.hint")} error={fields.token}>
            {(id) => <input id={id} className="field mono" type="password" autoComplete="off" aria-invalid={!!fields.token} value={token} onChange={(e) => setToken(e.target.value)} />}
          </Field>
          <Toggle checked={insecure} onChange={setInsecure} label={t("transfer.netbox.insecure")} />
        </div>
      )}
      {step >= 1 && out && (
        <div className="flex flex-col gap-5">
          <p className="text-ink-2">{t("transfer.netbox.has", { version: out.netbox_version, what: has || t("transfer.netbox.empty") })}</p>
          {step === 1 && (
            <>
              <Options mode={mode} setMode={(m) => (setMode(m), again())} missing={missing} setMissing={(v) => (setMissing(v), again())} />
              <Toggle checked={skip} onChange={(v) => (setSkip(v), again())} label={t("transfer.netbox.skip")} />
            </>
          )}
          {out.result && <Outcome result={out.result} />}
          {out.left_out.length > 0 && (
            <details className="flex flex-col gap-2">
              <summary className="cursor-pointer text-ink-2">{t("transfer.netbox.left_out", { n: out.left_out.length })}</summary>
              <div className="mt-2">
                <Problems problems={out.left_out} />
              </div>
            </details>
          )}
          {out.notes.length > 0 && (
            <details>
              <summary className="cursor-pointer text-ink-2">{t("transfer.netbox.notes", { n: out.notes.length })}</summary>
              <table className="table mt-2">
                <tbody>
                  {out.notes.map((n, i) => (
                    <tr key={i} className="[&>td]:py-1.5 [&>td]:break-words [&>td]:whitespace-normal">
                      <td className="w-[34%] align-top">{netboxKey(n.key)}</td>
                      <td className="mono align-top text-xs text-ink-2">{n.message}</td>
                    </tr>
                  ))}
                </tbody>
              </table>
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
