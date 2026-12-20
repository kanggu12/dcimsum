// The steps of a way in, over its sheet.
import { Check } from "lucide-react";

// Steps is where a wizard is: the names of its steps, the done ones ticked.
export function Steps({ names, at }: { names: string[]; at: number }) {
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
