// The API's description (/api/v1/openapi.json) read into what its page shows: the operations by
// subject, and the fields each takes and gives, with one command line that calls it.

// The parts of OpenAPI 3.1 that the description uses.
export type Schema = {
  $ref?: string;
  type?: string | string[];
  format?: string;
  enum?: unknown[];
  description?: string;
  default?: unknown;
  minimum?: number;
  maximum?: number;
  minLength?: number;
  maxLength?: number;
  maxItems?: number;
  items?: Schema;
  properties?: Record<string, Schema>;
  additionalProperties?: boolean | Schema;
  required?: string[];
};
type Content = Record<string, { schema?: Schema }>;
type Parameter = { name: string; in: string; required?: boolean; description?: string; schema?: Schema };
type Described = {
  operationId: string;
  summary?: string;
  description?: string;
  tags?: string[];
  parameters?: Parameter[];
  requestBody?: { content?: Content; required?: boolean };
  responses?: Record<string, { content?: Content }>;
};
export type Doc = { paths: Record<string, Record<string, Described>>; components: { schemas: Record<string, Schema> } };

// Operation is one thing the API does.
export type Operation = {
  id: string;
  tag: string;
  method: string;
  path: string;
  summary: string;
  description: string;
  // Who may: "" for an operation that needs no sign-in.
  role: string;
  params: Parameter[];
  body?: Schema;
  // What it answers with: the number, the kind of content, and the fields when it is JSON.
  status: string;
  type: string;
  answer?: Schema;
};

// The role is the first sentence of every description that needs one.
const needs = /^Needs the (\w+) role\.\s*/;

// operationsOf lists the operations in the order of the description, which is that of the paths.
export function operationsOf(doc: Doc): Operation[] {
  return Object.entries(doc.paths).flatMap(([path, methods]) =>
    Object.entries(methods).map(([method, o]) => {
      const [status, answer] = Object.entries(o.responses ?? {}).find(([k]) => k !== "default") ?? ["", {}];
      const types = Object.keys(answer.content ?? {});
      return {
        id: o.operationId,
        tag: o.tags?.[0] ?? "",
        method: method.toUpperCase(),
        path,
        summary: o.summary ?? o.operationId,
        description: (o.description ?? "").replace(needs, ""),
        role: needs.exec(o.description ?? "")?.[1] ?? "",
        params: o.parameters ?? [],
        body: o.requestBody?.content?.["application/json"]?.schema,
        status,
        type: types.join(", "),
        answer: answer.content?.["application/json"]?.schema,
      };
    }),
  );
}

// search keeps the operations that have every word somewhere in their path, name or summary.
export function search(ops: Operation[], q: string): Operation[] {
  const words = q.toLowerCase().split(/\s+/).filter(Boolean);
  return ops.filter((o) => {
    const text = `${o.method} ${o.path} ${o.id} ${o.summary} ${o.tag}`.toLowerCase();
    return words.every((w) => text.includes(w));
  });
}

// resolve follows a reference to the schema it names.
function resolve(doc: Doc, s: Schema | undefined): Schema {
  for (let n = 0; s?.$ref && n < 5; n++) s = doc.components.schemas[s.$ref.split("/").pop() ?? ""];
  return s ?? {};
}

const typesOf = (s: Schema) => (Array.isArray(s.type) ? s.type : s.type ? [s.type] : []);

// typeText names a type as a person would: "number", "text or null", "list of numbers".
export function typeText(doc: Doc, schema: Schema): string {
  const s = resolve(doc, schema);
  const names = typesOf(s).filter((x) => x !== "null");
  const kind = names[0] ?? "any";
  const one = kind === "array" ? `${typeText(doc, s.items ?? {})}[]` : kind === "string" && s.format ? s.format : kind;
  return typesOf(s).includes("null") && kind !== "array" ? `${one} | null` : one;
}

// limits are the bounds and the choices of a value, in one line; "" for one with none.
export function limits(doc: Doc, schema: Schema): string {
  const s = resolve(doc, schema);
  const of = s.enum ?? resolve(doc, s.items).enum;
  if (of) return of.map((x) => (x === "" ? '""' : String(x))).join(", ");
  const range = (a?: number, b?: number) => (a !== undefined && b !== undefined ? `${a} .. ${b}` : a !== undefined ? `>= ${a}` : b !== undefined ? `<= ${b}` : "");
  return range(s.minimum, s.maximum);
}

// FieldDoc is one field of a body or an answer; a field inside another has its whole path.
export type FieldDoc = { name: string; type: string; limits: string; required: boolean; doc: string; def?: unknown };

// fieldsOf lists the fields of a schema, those inside a list or another object after the one that
// holds them, as "items[].name", deep levels down.
export function fieldsOf(doc: Doc, schema: Schema | undefined, deep = 3, under = ""): FieldDoc[] {
  const s = resolve(doc, schema);
  if (typesOf(s).includes("array")) return fieldsOf(doc, s.items, deep, `${under}[]`);
  const out: FieldDoc[] = [];
  for (const [name, p] of Object.entries(s.properties ?? {})) {
    const full = under ? `${under}.${name}` : name;
    out.push({ name: full, type: typeText(doc, p), limits: limits(doc, p), required: !!s.required?.includes(name), doc: p.description ?? "", def: resolve(doc, p).default });
    if (deep > 1) out.push(...fieldsOf(doc, p, deep - 1, full));
  }
  return out;
}

// example makes up a value that fits a schema: of an object its required fields alone.
export function example(doc: Doc, schema: Schema | undefined, depth = 0): unknown {
  const s = resolve(doc, schema);
  if (s.default !== undefined) return s.default;
  if (s.enum) return s.enum.find((x) => x !== "") ?? "";
  const kind = typesOf(s)[0];
  if (kind === "object") return depth > 3 ? {} : Object.fromEntries((s.required ?? []).map((k) => [k, example(doc, s.properties?.[k], depth + 1)]));
  if (kind === "array") return depth > 3 ? [] : [example(doc, s.items, depth + 1)];
  if (kind === "integer" || kind === "number") return s.minimum ?? 1;
  if (kind === "boolean") return true;
  if (s.format === "date-time") return "2026-01-31T09:00:00Z";
  return kind === "null" ? null : "text";
}

// curl is one command that calls an operation, for a shell that has a token in DCIMSUM_TOKEN.
export function curl(doc: Doc, op: Operation, server: string): string {
  const parts = [op.method === "GET" ? "curl" : `curl -X ${op.method}`];
  if (op.role) parts.push('-H "Authorization: Bearer $DCIMSUM_TOKEN"');
  if (op.params.some((p) => p.name === "If-Match")) parts.push(`-H 'If-Match: "1"'`);
  if (op.body) {
    parts.push("-H 'Content-Type: application/json'");
    // A quote in a value would end the shell's own.
    parts.push(`-d '${JSON.stringify(example(doc, op.body)).replaceAll("'", "'\\''")}'`);
  }
  if (op.type && op.type !== "application/json") parts.push(op.type === "text/event-stream" ? "-N" : "-OJ");
  const path = op.path.replace(/\{(\w+)\}/g, (_, name: string) => {
    const p = op.params.find((x) => x.name === name && x.in === "path");
    return encodeURIComponent(String(example(doc, p?.schema)));
  });
  const query = op.params.filter((p) => p.in === "query" && p.required).map((p) => `${p.name}=${encodeURIComponent(String(example(doc, p.schema)))}`);
  parts.push(`'${server}${path}${query.length ? `?${query.join("&")}` : ""}'`);
  // The first header stands beside curl, the rest on lines of their own.
  return (op.method === "GET" && op.role ? [parts.slice(0, 2).join(" "), ...parts.slice(2)] : parts).join(" \\\n  ");
}
