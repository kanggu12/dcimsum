// What the API can do, beside the tokens that call it: every operation by subject, each opening to
// what it takes and gives and a command that calls it. Read from the description this server
// answers with, so it is always this version's; the words of the operations are English, as the
// API's are.
import { useQuery } from "@tanstack/react-query";
import { Check, Copy, Download } from "lucide-react";
import { Fragment, useMemo, useState, type ReactNode } from "react";
import { useSearchParams } from "react-router";
import { Empty, ErrorNote } from "../../components/Bits";
import { Combo, SearchField } from "../../components/Fields";
import { Sheet } from "../../components/Layer";
import { SkeletonRows, useArrive } from "../../components/Skeleton";
import { useT } from "../../i18n";
import { copyText } from "../../lib/copy";
import { curl, fieldsOf, limits, operationsOf, search, typeText, type Doc, type FieldDoc, type Operation } from "../../lib/apidoc";
import { at } from "../../lib/base";

const ADDRESS = at("/api/v1/openapi.json");

export default function ApiDocs() {
  const { t } = useT();
  const [params, setParams] = useSearchParams();
  const [text, setText] = useState("");
  const doc = useQuery({
    queryKey: ["openapi"],
    // The same for as long as the server is: a new version reloads the page.
    staleTime: Infinity,
    queryFn: async () => {
      const r = await fetch(ADDRESS);
      if (!r.ok) throw new Error(`${r.status}`);
      return (await r.json()) as Doc;
    },
  });
  const ops = useMemo(() => (doc.data ? operationsOf(doc.data) : []), [doc.data]);
  const tags = useMemo(() => [...new Set(ops.map((o) => o.tag))].sort(), [ops]);
  const tag = params.get("about") ?? "";
  const found = useMemo(() => search(ops, text).filter((o) => !tag || o.tag === tag), [ops, text, tag]);
  const open = ops.find((o) => o.id === params.get("op"));
  const set = (k: string, v: string) => {
    const next = new URLSearchParams(params);
    if (v) next.set(k, v);
    else next.delete(k);
    setParams(next, { replace: true });
  };
  const server = window.location.origin + at("/api/v1");
  const arrive = useArrive(!!doc.data);
  if (doc.error && !doc.data) return <ErrorNote error={doc.error} retry={() => doc.refetch()} />;
  return (
    <>
      {/* The two panes share their rows: a description of one line beside one of two put the boxes
          out of line. */}
      <div className="mb-4 grid gap-4 lg:grid-cols-2">
        <CommandPane title={t("apidoc.call")} body={t("apidoc.call.body")} text={`curl -H "Authorization: Bearer $DCIMSUM_TOKEN" \\\n  '${server}/devices'`} />
        {/* The same for agents and editors, whose clients take an address and the token's header. */}
        <CommandPane title={t("apidoc.mcp")} body={t("apidoc.mcp.body")} text={`${window.location.origin}${at("/mcp")}\nAuthorization: Bearer $DCIMSUM_TOKEN`} />
      </div>
      <div className="mb-3 flex flex-wrap items-center gap-2">
        <SearchField label={t("apidoc.search")} text={text} setText={setText} className="w-full" />
        <div className="min-w-0 flex-1 sm:w-[180px] sm:flex-none">
          <Combo value={tag} onChange={(v) => set("about", v)} options={[{ value: "", label: t("apidoc.any_subject") }, ...tags.map((x) => ({ value: x, label: x, hint: ops.filter((o) => o.tag === x).length }))]} />
        </div>
        <a className="btn sm:ml-auto" href={ADDRESS} download="dcimsum-openapi.json">
          <Download size={14} /> {t("apidoc.file")}
        </a>
      </div>
      <div className="panel overflow-hidden">
        <div className="overflow-x-auto">
          <table className="table">
            <thead>
              <tr>
                <th className="w-[1%]">{t("apidoc.col.method")}</th>
                <th>{t("apidoc.col.path")}</th>
                <th className="hidden md:table-cell">{t("apidoc.col.does")}</th>
                <th className="hidden sm:table-cell">{t("apidoc.col.role")}</th>
              </tr>
            </thead>
            <tbody className={arrive}>
              {!doc.data && <SkeletonRows rows={10} cols={["", "", "hidden md:table-cell", "hidden sm:table-cell"]} />}
              {tags.map((x) => {
                const list = found.filter((o) => o.tag === x);
                return (
                  list.length > 0 && (
                    <Fragment key={x}>
                      <tr className="hover:!bg-transparent">
                        <td colSpan={4} className="!h-10 border-t-0 bg-panel-2">
                          <span className="flex items-center gap-3">
                            <span className="font-medium">{x}</span>
                            <span className="text-ink-3">{list.length}</span>
                          </span>
                        </td>
                      </tr>
                      {list.map((o) => (
                        <tr key={o.id} className="cursor-default" onClick={() => set("op", o.id)} tabIndex={0} onKeyDown={(e) => e.key === "Enter" && set("op", o.id)}>
                          <td className="mono text-ink-2 max-md:pt-2 max-md:align-top">{o.method}</td>
                          <td className="max-md:!h-auto max-md:py-2 max-md:!whitespace-normal">
                            <span className="mono [overflow-wrap:anywhere]">{o.path}</span>
                            {/* On a phone what it does stands under the path. */}
                            <span className="mt-0.5 block text-ink-2 md:hidden">{o.summary}</span>
                          </td>
                          <td className="hidden max-w-[640px] truncate md:table-cell">{o.summary}</td>
                          <td className="hidden text-ink-2 sm:table-cell">{o.role ? t(`role.${o.role}`) : t("apidoc.anyone")}</td>
                        </tr>
                      ))}
                    </Fragment>
                  )
                );
              })}
            </tbody>
          </table>
          {doc.data && found.length === 0 && <Empty title={t("apidoc.none_match")} />}
        </div>
      </div>
      {open && doc.data && <OperationSheet doc={doc.data} op={open} server={server} onClose={() => set("op", "")} />}
    </>
  );
}

// OperationSheet is one operation: who may, what it takes and gives, and a command for it.
function OperationSheet({ doc, op, server, onClose }: { doc: Doc; op: Operation; server: string; onClose: () => void }) {
  const { t } = useT();
  const given: FieldDoc[] = op.params.map((p) => ({ name: p.name, type: typeText(doc, p.schema ?? {}), limits: limits(doc, p.schema ?? {}), required: p.in === "path" || !!p.required, doc: p.description ?? "", def: p.schema?.default }));
  const body = fieldsOf(doc, op.body);
  const answer = fieldsOf(doc, op.answer);
  return (
    <Sheet
      title={op.summary}
      subtitle={
        <span className="mono [overflow-wrap:anywhere]">
          {op.method} {op.path}
        </span>
      }
      onClose={onClose}
      width={640}
    >
      <p>{op.role ? t("apidoc.needs", { role: t(`role.${op.role}`) }) : t("apidoc.needs_none")}</p>
      {op.description && <p className="mt-2 text-ink-2">{op.description}</p>}
      <div className="mt-4">
        <Command text={curl(doc, op, server)} />
      </div>
      <Fields title={t("apidoc.params")} rows={given} />
      <Fields title={t("apidoc.body")} rows={body} />
      <Fields
        title={t("apidoc.answer")}
        note={
          <span className="mono">
            {op.status}
            {op.type && op.type !== "application/json" ? ` ${op.type}` : ""}
          </span>
        }
        rows={answer}
        always
      />
    </Sheet>
  );
}

// Fields is a list of fields with their types, under a title; left out when it is empty unless
// always is set (an operation always answers, if only with a number).
function Fields({ title, note, rows, always }: { title: string; note?: ReactNode; rows: FieldDoc[]; always?: boolean }) {
  const { t } = useT();
  if (rows.length === 0 && !always) return null;
  return (
    <section className="mt-5 border-t border-line pt-4">
      <h2 className="flex items-baseline gap-2.5">
        {title}
        {note && <span className="text-[13px] font-normal text-ink-2">{note}</span>}
      </h2>
      {rows.length > 0 && (
        <dl className="mt-2">
          {rows.map((f) => (
            <div key={f.name} className="border-b border-line py-2 last:border-b-0 last:pb-0">
              <dt className="flex flex-wrap items-baseline gap-x-2.5">
                <span className="mono font-medium [overflow-wrap:anywhere]">{f.name}</span>
                <span className="mono text-ink-3">{f.type}</span>
                {f.required && title !== t("apidoc.answer") && <span className="text-xs text-warn">{t("apidoc.required")}</span>}
              </dt>
              {(f.doc || f.limits || (f.def !== undefined && f.def !== null)) && (
                <dd className="mt-0.5 text-ink-2">
                  {f.doc}
                  {f.limits && <span className="mono block text-[12.5px] [overflow-wrap:anywhere]">{f.limits}</span>}
                  {f.def !== undefined && f.def !== null && <span className="block text-ink-3">{t("apidoc.default", { v: JSON.stringify(f.def) })}</span>}
                </dd>
              )}
            </div>
          ))}
        </dl>
      )}
    </section>
  );
}

// Command is a command line to copy.
function Command({ text }: { text: string }) {
  const { t } = useT();
  const [copied, setCopied] = useState(false);
  const copy = async () => {
    if (await copyText(text)) setCopied(true);
  };
  return (
    // On a phone the button stands under the line, which needs the whole width.
    <div className="flex items-start gap-3 max-sm:flex-col max-sm:items-end max-sm:gap-2.5">
      <pre className="field mono !h-auto min-w-0 flex-1 !py-1.5 [word-break:break-all] whitespace-pre-wrap max-sm:w-full">{text}</pre>
      <button className="btn flex-none" onClick={copy}>
        {copied ? <Check size={14} /> : <Copy size={14} />} {copied ? t("action.copied") : t("action.copy")}
      </button>
    </div>
  );
}

// CommandPane is a pane with a command line to copy. Its button stands under the line, so that
// the line has the pane's whole width: beside the line, at 1024 px, it broke the token's name in
// two. Its four parts are rows of the grid it is in, so that two panes side by side line up.
function CommandPane({ title, body, text }: { title: string; body: string; text: string }) {
  const { t } = useT();
  const [copied, setCopied] = useState(false);
  const copy = async () => {
    if (await copyText(text)) setCopied(true);
  };
  return (
    <section className="panel row-span-4 grid min-w-0 grid-rows-subgrid gap-0 px-4 pt-4 pb-5 sm:px-5">
      <h2 className="mb-1">{title}</h2>
      <p className="mb-3 text-ink-2">{body}</p>
      {/* Line for line as it is copied: a line longer than the box goes on past its side, and the
          box scrolls. Broken to fit a phone, the address stood a line below its indent. */}
      <pre className="field mono !h-auto overflow-x-auto !py-1.5 whitespace-pre">{text}</pre>
      <button className="btn mt-3 justify-self-end" onClick={copy}>
        {copied ? <Check size={14} /> : <Copy size={14} />} {copied ? t("action.copied") : t("action.copy")}
      </button>
    </section>
  );
}
