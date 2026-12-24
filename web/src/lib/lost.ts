// The scripts that did not come, as on a line that was gone for a moment.
//
// Safari keeps that answer beyond the page: read again, by its own button too, the page was told without a word to the
// server that the script is not there, until the browser was closed. Asked for past what is kept, that answer goes.
const lost = new Set<string>();

// How long after each try the next one is, for whoever has the page read again with the browser's button. A script that
// an upgrade of the server took away does not come at all, and three are enough.
const waits = [2_000, 10_000, 30_000];

// watchLost begins to write down what does not come. Vite asks for every script and what it needs with a link first.
export function watchLost() {
  window.addEventListener(
    "error",
    ({ target }) => {
      if (!(target instanceof HTMLLinkElement) || target.rel !== "modulepreload") return;
      if (!lost.size) wait(0);
      lost.add(target.href);
    },
    // The error of a link does not rise to the window; it passes it on its way down.
    true,
  );
}

function wait(i: number) {
  setTimeout(() => void askAgain().then(() => lost.size > 0 && i + 1 < waits.length && wait(i + 1)), waits[i]);
}

// askAgain asks for all of them, and is done when each has its answer or has let somebody wait long enough.
export async function askAgain(): Promise<void> {
  const one = async (address: string) => {
    if ((await fetch(address, { cache: "reload", signal: AbortSignal.timeout(5_000) })).ok) lost.delete(address);
  };
  await Promise.allSettled([...lost].map(one));
}
