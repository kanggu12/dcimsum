// The steps of a way in, over its sheet.
import { Check } from "lucide-react";

// Steps is where a wizard is: the names of its steps, the done ones ticked. On a phone the
// lines between them are short, so that three names keep to one line each.
export function Steps({ names, at }: { names: string[]; at: number }) {
  return (
    <ol className="mb-4 flex items-center gap-2 whitespace-nowrap sm:gap-3">
      {names.map((name, i) => (
        <li key={name} className="flex items-center gap-2">
          {i > 0 && <span className="h-px w-3 flex-none bg-[var(--line-2)] sm:w-6" />}
          <span
            className={`grid h-5 w-5 flex-none place-items-center rounded-xs border text-xs ${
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
