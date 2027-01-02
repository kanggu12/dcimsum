// The field for every text that people write: a note, a report, what was done. It is the editor (components/editor), whose code
// comes a moment after the first page; until then the text stands there as it is read, in the same place.
import { later } from "./Later";
import { Prose } from "./Prose";

export type WriteProps = {
  id?: string;
  value: string;
  onChange: (text: string) => void;
  // max is the most letters the server takes.
  max?: number;
  // label names it where no label of a form does.
  label?: string;
  placeholder?: string;
  describedBy?: string;
  invalid?: boolean;
  autoFocus?: boolean;
  // rows is how many lines it has room for before it grows.
  rows?: number;
};

// Write is that field. Who may only read has the text in its place, without the tools.
export function Write({ disabled, ...p }: WriteProps & { disabled?: boolean }) {
  if (!disabled) return <Editor {...p} />;
  return (
    <div id={p.id} className="write" data-disabled="" role="group" aria-label={p.label} aria-labelledby={p.label ? undefined : `${p.id}-label`} style={{ "--rows": p.rows ?? 3 } as React.CSSProperties}>
      <div className="write-slot">
        <Prose text={p.value} className="write-page" />
      </div>
    </div>
  );
}

const Editor = later<WriteProps>(
  () => import("./editor/Editor"),
  (p) => (
    <div className="write" data-waiting="" style={{ "--rows": p.rows ?? 3 } as React.CSSProperties}>
      <div className="write-slot">
        <Prose text={p.value} className="write-page" />
      </div>
      <div className="write-bar" />
    </div>
  ),
  (p) => <Plain {...p} />,
);

// Plain is the field where the editor does not come, as on a tab that was open while the server was upgraded: the Markdown itself.
function Plain({ id, value, onChange, max = 10_000, label, placeholder, describedBy, invalid, autoFocus, rows = 3 }: WriteProps) {
  return (
    <div className="write" data-invalid={invalid || undefined} style={{ "--rows": rows } as React.CSSProperties}>
      <textarea id={id} className="write-plain" value={value} onChange={(e) => onChange(e.target.value)} maxLength={max} placeholder={placeholder} autoFocus={autoFocus} aria-label={label} aria-invalid={invalid || undefined} aria-describedby={describedBy} />
    </div>
  );
}

// loadEditor brings the editor ahead of the first field.
export const loadEditor = () => Editor.load();
