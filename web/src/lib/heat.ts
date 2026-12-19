// Where an inlet temperature is a warning and critical: the limits of the settings, so that a rack
// is coloured by the same as it is reported by. The colours had limits of their own before, and a
// rack stood in red on the plan with nothing wrong in any list.
import { useQuery } from "@tanstack/react-query";
import { useMemo } from "react";
import { api, call } from "../api/client";

export type Heat = { warm: number; hot: number };

// What the settings are at first, until they are read.
export const usualHeat: Heat = { warm: 32, hot: 40 };

// toneOf is the tone of an inlet temperature.
export const toneOf = (c: number, h: Heat): "warn" | "bad" | undefined => (c >= h.hot ? "bad" : c >= h.warm ? "warn" : undefined);

// inkOf is the text colour of a tone; what is fine has none.
export const inkOf = (tone: "warn" | "bad" | undefined): string | undefined => (tone === "bad" ? "text-bad" : tone === "warn" ? "text-warn" : undefined);

// useHeat is the limits as the settings have them.
export function useHeat(): Heat {
  const settings = useQuery({ queryKey: ["settings"], queryFn: () => call(api.GET("/settings")) });
  return useMemo(() => {
    const of = (key: string, usual: number) => {
      const v = settings.data?.items.find((s) => s.key === key)?.value;
      return typeof v === "number" ? v : usual;
    };
    return { warm: of("health.inlet_warning_c", usualHeat.warm), hot: of("health.inlet_critical_c", usualHeat.hot) };
  }, [settings.data]);
}
