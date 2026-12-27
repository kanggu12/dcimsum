// The plate of a person: the first letters of the name on a small square, whose face says what they may do. An admin's is
// filled, an operator's has a full edge, a viewer's a faint one.
import { lettersOf } from "../lib/letters";

export function Plate({ name, role, off, large }: { name: string; role: string; off?: boolean; large?: boolean }) {
  const face = off ? "border-dashed border-line-2 text-ink-3" : role === "admin" ? "border-transparent bg-[var(--primary)] text-[var(--on-primary)]" : role === "operator" ? "border-ink-3 text-ink" : "border-line-2 text-ink-2";
  return (
    <span aria-hidden="true" className={`inline-grid flex-none place-items-center rounded-xs border ${large ? "h-9 w-10 text-sm" : "h-[22px] w-[26px] text-[10px]"} leading-none font-[650] tracking-normal ${face}`}>
      {lettersOf(name)}
    </span>
  );
}
