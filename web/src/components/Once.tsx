// Something that is shown one time only, a new token or address: the whole of it in sight, with a
// button that copies it.
import { Check, Copy } from "lucide-react";
import { useLayoutEffect, useRef, useState } from "react";
import { useT } from "../i18n";
import { copyText } from "../lib/copy";

export function Once({ text, label }: { text: string; label: string }) {
  const { t } = useT();
  const field = useRef<HTMLTextAreaElement>(null);
  // All of it in sight, over as many lines as it needs here: a one-line field showed less than half, and
  // a phone needs twice the lines of a wide window.
  useLayoutEffect(() => {
    const fit = () => {
      const f = field.current;
      if (!f) return;
      f.style.height = "auto";
      f.style.height = `${f.scrollHeight + f.offsetHeight - f.clientHeight}px`;
    };
    fit();
    window.addEventListener("resize", fit);
    return () => window.removeEventListener("resize", fit);
  }, [text]);
  const [copied, setCopied] = useState(false);
  const copy = async () => {
    if (await copyText(text)) setCopied(true);
    // Where the browser lets nothing be copied, the field is selected for Ctrl+C instead.
    else field.current?.select();
  };
  return (
    <div className="mt-3 flex items-start gap-3">
      <textarea ref={field} className="field mono resize-none overflow-hidden [word-break:break-all]" rows={1} readOnly value={text} onFocus={(e) => e.target.select()} aria-label={label} />
      <button type="button" className="btn flex-none" onClick={copy} autoFocus>
        {copied ? <Check size={14} /> : <Copy size={14} />} {copied ? t("action.copied") : t("action.copy")}
      </button>
    </div>
  );
}
