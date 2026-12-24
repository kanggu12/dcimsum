// The sheet that gives a list of devices as a file: for a spreadsheet, or as ssh and Ansible read
// hosts. Opened from the device list, with the filter that is on, and from Import and export.
import { Download } from "lucide-react";
import { useT } from "../i18n";
import { Sheet } from "./Layer";
import { base } from "../lib/base";

type Query = Record<string, string | number | boolean | readonly (string | number)[] | undefined>;

// fileHref is the address of a file with a list's filters; what is not set is left out.
export function fileHref(path: string, query: Query): string {
  const p = new URLSearchParams();
  for (const [k, v] of Object.entries(query)) {
    if (v === undefined || v === "" || v === false) continue;
    // The filters by custom fields are one each: their values may have commas.
    if (k === "field" && Array.isArray(v)) {
      for (const x of v) p.append(k, String(x));
      continue;
    }
    // A field of several values is written comma-separated, as the API reads it.
    p.set(k, Array.isArray(v) ? v.join(",") : String(v));
  }
  const q = p.toString();
  return `${base}/api/v1${path}${q ? `?${q}` : ""}`;
}

// n is how many devices the filter finds, when the page knows it. The host files name the jump
// hosts, so they are an operator's.
export function DevicesFile({ query, n, operator, onClose }: { query: Query; n?: number; operator: boolean; onClose: () => void }) {
  const { t } = useT();
  const files = [
    { key: "xlsx", href: fileHref("/devices/export", { format: "xlsx", ...query }) },
    { key: "csv", href: fileHref("/devices/export", { format: "csv", ...query }) },
    ...(operator
      ? [
          { key: "ssh", href: fileHref("/export/ssh-config", query) },
          { key: "ansible", href: fileHref("/export/ansible", query) },
        ]
      : []),
  ];
  return (
    <FileList
      title={t("devices.file.title")}
      subtitle={n === undefined ? undefined : t("devices.file.n", { n })}
      onClose={onClose}
      files={files.map((f) => ({ name: t(`devices.file.${f.key}`), body: t(`devices.file.${f.key}.body`), href: f.href }))}
    />
  );
}

// FileList is a list as the files it can be taken as, each with what is in it.
export function FileList({ title, subtitle, files, onClose }: { title: string; subtitle?: string; files: { name: string; body: string; href: string }[]; onClose: () => void }) {
  const { t } = useT();
  return (
    <Sheet title={title} subtitle={subtitle} onClose={onClose} width={460}>
      <ul className="border border-line">
        {files.map((f) => (
          <li key={f.href} className="flex items-center gap-4 border-b border-line px-4 py-3 last:border-b-0">
            <span className="min-w-0 flex-1">
              <span className="block font-medium">{f.name}</span>
              <span className="block text-ink-2">{f.body}</span>
            </span>
            {/* A plain link: the browser saves the answer under the name the server gives it. */}
            <a className="btn flex-none" href={f.href} download aria-label={`${t("devices.file.get")}: ${f.name}`}>
              <Download size={14} /> {t("devices.file.get")}
            </a>
          </li>
        ))}
      </ul>
    </Sheet>
  );
}
