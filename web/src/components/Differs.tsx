// Differs is a collected value beside the recorded one: what the two have in common stands back, and what is unlike is said.
import { unlikeIn } from "../lib/differ";

export function Differs({ seen, recorded }: { seen: string; recorded: string }) {
  const { head, unlike, tail } = unlikeIn(seen, recorded);
  if (!head && !tail) return <>{seen}</>;
  return (
    <>
      <span className="text-ink-2">{head}</span>
      {unlike}
      <span className="text-ink-2">{tail}</span>
    </>
  );
}
