// The field for every text that people write: a note, a report, what was done. It is the editor (components/editor), whose code
// comes when the first such field is opened; until then the text stands there as it is read, in the same place.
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
);
