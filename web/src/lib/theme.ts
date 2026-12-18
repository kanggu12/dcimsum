// The theme: light, dark, or the system's. The choice is the user's (kept on the server with
// their account) and, before sign-in, the browser's.
import { useEffect } from "react";
import { recall } from "./keep";

export type Theme = "" | "light" | "dark";

export function storedTheme(): Theme {
  const v = recall("theme");
  return v === "light" || v === "dark" ? v : "";
}

// A change of theme fades the whole page from the one to the other, where the browser can
// (a view transition); the first one, as the page opens, is just set.
export function useTheme(theme: Theme) {
  useEffect(() => {
    const media = window.matchMedia("(prefers-color-scheme: dark)");
    const apply = () => {
      const next = theme === "dark" || (theme === "" && media.matches) ? "dark" : "light";
      const root = document.documentElement;
      if (root.dataset.theme === next) return;
      const set = () => void (root.dataset.theme = next);
      const fade = root.dataset.theme && "startViewTransition" in document && !window.matchMedia("(prefers-reduced-motion: reduce)").matches;
      if (fade) (document as Document & { startViewTransition: (f: () => void) => unknown }).startViewTransition(set);
      else set();
    };
    apply();
    media.addEventListener("change", apply);
    return () => media.removeEventListener("change", apply);
  }, [theme]);
}
