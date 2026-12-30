// A paper that goes out of the house: seen as it will be printed, in either language whatever that of the pages is, and
// from there printed, taken along as text, or saved as a sheet.
import { Copy, Download, Printer } from "lucide-react";
import { useEffect, useState, type ReactNode } from "react";
import { createPortal } from "react-dom";
import { loadWords, translate, useT, type Locale, type Vars } from "../i18n";
import { copyText } from "../lib/copy";
import { Segmented } from "./Fields";
import { Dialog, useToast } from "./Layer";
import { MoreMenu } from "./MoreMenu";

export type Say = (key: string, vars?: Vars) => string;

export function PaperDialog({ title, name, text, files = [], children, onClose }: {
  title: string;
  // name is what the browser offers as the name of the file when it prints to one.
  name: string;
  text?: (t: Say, locale: Locale) => string;
  files?: { label: string; run: () => Promise<void> }[];
  children: (t: Say, locale: Locale) => ReactNode;
  onClose: () => void;
}) {
  const { t, locale } = useT();
  const toast = useToast();
  const [lang, setLang] = useState<Locale>(locale);
  const [printing, setPrinting] = useState(false);
  const pick = (to: Locale) => loadWords(to).then(() => setLang(to), () => toast(t("error.offline"), "bad"));
  const say: Say = (key, vars) => translate(lang, key, vars);
  useEffect(() => {
    if (!printing) return;
    const was = document.title;
    document.title = name;
    const done = () => setPrinting(false);
    window.addEventListener("afterprint", done);
    window.print();
    return () => {
      document.title = was;
      window.removeEventListener("afterprint", done);
    };
  }, [printing, name]);
  return (
    <Dialog
      title={title}
      width={920}
      onClose={onClose}
      cross
      actions={
        <>
          {files.length > 0 && <MoreMenu label={t("paper.file")} icon={Download} actions={files.map((f) => ({ label: f.label, icon: Download, run: () => void f.run().catch(() => toast(t("error.offline"), "bad")) }))} />}
          {text && (
            <button className="btn" onClick={() => void copyText(text(say, lang)).then((ok) => toast(t(ok ? "paper.copied" : "paper.not_copied"), ok ? undefined : "bad"))}>
              <Copy size={14} /> {t("paper.copy")}
            </button>
          )}
          <button className="btn btn-primary" onClick={() => setPrinting(true)}>
            <Printer size={14} /> {t("paper.print")}
          </button>
        </>
      }
    >
      <div className="mb-3">
        <Segmented<Locale>
          value={lang}
          onChange={(v) => void pick(v)}
          label={t("paper.language")}
          options={[
            { value: "ko", label: "한국어" },
            { value: "en", label: "English" },
          ]}
        />
      </div>
      <div className="paper" lang={lang}>
        {children(say, lang)}
      </div>
      {printing &&
        createPortal(
          <div className="print-sheet" lang={lang}>
            {children(say, lang)}
          </div>,
          document.body,
        )}
    </Dialog>
  );
}

// Facts are the lines of a paper, each with its name; one with nothing to say is left out.
export function Facts({ of }: { of: [string, ReactNode][] }) {
  return (
    <dl>
      {of
        .filter(([, v]) => v)
        .map(([k, v]) => (
          <div key={k}>
            <dt>{k}</dt>
            <dd>{v}</dd>
          </div>
        ))}
    </dl>
  );
}
