// What comes to the front of the page while a layer lies over it, as a console that is opened from a device's sheet: the
// layer gives way, or it went on lying over what had just been asked for.
import { useEffect, useRef } from "react";

const layers = new Set<() => void>();

// toFront has every open layer that gives way go.
export const toFront = () => [...layers].forEach((go) => go());

// useGiveWay is what a layer does then.
export function useGiveWay(go: () => void) {
  const latest = useRef(go);
  latest.current = go;
  useEffect(() => {
    const mine = () => latest.current();
    layers.add(mine);
    return () => void layers.delete(mine);
  }, []);
}
