// The theme: light, dark, or the system's. The choice is the user's (kept on the server with
// their account) and, before sign-in, the browser's.
import { useEffect } from "react";

export type Theme = "" | "light" | "dark";

export function storedTheme(): Theme {
  const v = localStorage.getItem("dcimsum.theme");
  return v === "light" || v === "dark" ? v : "";
}

export function useTheme(theme: Theme) {
  useEffect(() => {
    const media = window.matchMedia("(prefers-color-scheme: dark)");
    const apply = () => {
      const dark = theme === "dark" || (theme === "" && media.matches);
      document.documentElement.dataset.theme = dark ? "dark" : "light";
    };
    apply();
    media.addEventListener("change", apply);
    return () => media.removeEventListener("change", apply);
  }, [theme]);
}
