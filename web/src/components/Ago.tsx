// Ago is how long ago something was, in words that go on by themselves: within a minute every ten seconds, and then with
// each minute. It is drawn anew when it says something else, and nothing around it is. say puts it into a sentence.
import { useSyncExternalStore } from "react";
import { ago, useT } from "../i18n";
import { onClock } from "../lib/clock";

export function Ago({ at, say }: { at: string | null | undefined; say?: (ago: string) => string }) {
  const ctx = useT();
  const text = useSyncExternalStore(onClock, () => ago(ctx, at));
  // The mark is for lists that light up what has changed (lib/alive.ts): the time going on is no change. Nor is it news to
  // a screen reader, where it stands in what one speaks of as it changes.
  return <span data-goes="" aria-live="off">{say ? say(text) : text}</span>;
}
