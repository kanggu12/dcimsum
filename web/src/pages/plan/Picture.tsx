// The picture under the plan: an architect's drawing or a photo of the floor, to draw the room
// over. It is the room's and not a part of the drawing: what is done to it is stored at once, and
// taken back with a step of its own.
import { useQueryClient } from "@tanstack/react-query";
import { ImagePlus, RulerDimensionLine, Trash2, Undo2 } from "lucide-react";
import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { api, call, ifMatch, type S } from "../../api/client";
import { useProblemText } from "../../components/Bits";
import { Field } from "../../components/Fields";
import { useToast } from "../../components/Layer";
import { useT } from "../../i18n";
import { lengthText, type Point } from "../../lib/draw";
import { base64 } from "../../lib/file";
import { fitIn, isDrawn, scaleAbout, type Place } from "../../lib/picture";
import { NumField } from "./Choice";
import { base } from "../../lib/base";

// The largest file the server takes.
const MAX_BYTES = 8 << 20;

// Under is a picture as the drawing needs it: its place, its depth on the floor, its address, and
// whether it is a drawing (lines on paper, or on nothing) rather than a photo.
export type Under = Place & { depth: number; url: string; drawn: boolean };

// useDrawn reads off a small copy of a picture whether it is lines on an even ground.
function useDrawn(url: string | null): boolean {
  const [drawn, setDrawn] = useState(false);
  useEffect(() => {
    setDrawn(false);
    if (!url) return;
    const img = new Image();
    img.onload = () => {
      const c = document.createElement("canvas");
      c.width = c.height = 64;
      const g = c.getContext("2d", { willReadFrequently: true });
      if (!g) return;
      g.drawImage(img, 0, 0, 64, 64);
      setDrawn(isDrawn(g.getImageData(0, 0, 64, 64).data));
    };
    img.src = url;
    return () => void (img.onload = null);
  }, [url]);
  return drawn;
}

// Was is the picture at one time: its place, and its file where that went with it.
type Was = Place & { file?: string };
// kept is as many steps back as are held: fifty places, and no more than three files, which are
// some megabytes each.
const kept = (all: Was[]) => {
  const files = all.filter((x) => x.file);
  return all.slice(files.length > 3 ? all.indexOf(files.at(-3)!) : 0).slice(-50);
};

export type Pictured = ReturnType<typeof usePicture>;

// usePicture is the picture of a room and what can be done to it. hold moves it under the hand
// without storing it, settle stores where it was let go of, and drop puts it back.
export function usePicture(room: S["Room"] | undefined) {
  const qc = useQueryClient();
  const toast = useToast();
  const problem = useProblemText();
  const { t } = useT();
  const id = room?.id ?? 0;
  const stored = room?.picture;
  const [held, setHeld] = useState<Place | null>(null);
  const [reading, setReading] = useState(false);
  // Where it has been since the page was opened, the newest last, to go back to; with the file
  // where another picture came in its place, or none.
  const [past, setPast] = useState<Was[]>([]);
  const place = useMemo<Place | null>(() => (stored ? (held ?? { x: stored.x_mm, y: stored.y_mm, width: stored.width_mm, opacity: stored.opacity }) : null), [stored, held]);
  // What is shown now, for the calls that come between two renders.
  const now = useRef(place);
  now.current = place;
  // Where it was when a hand took it, until it is let go of.
  const from = useRef<Place | null>(null);
  const timer = useRef(0);
  // One request after the other, each made from the version the one before left.
  const queue = useRef<Promise<unknown>>(Promise.resolve());
  const waiting = useRef(0);
  // send says whether it was stored.
  const send = (body: S["PictureBody"] | null): Promise<boolean> => {
    waiting.current++;
    const sent = queue.current
      .then(async () => {
        const was = qc.getQueryData<S["Room"]>(["room", id])?.picture;
        const path = { params: { path: { id } } };
        let out: S["RoomPicture"] | undefined;
        if (body) out = await call(api.PUT("/rooms/{id}/picture", { ...path, body, headers: was && ifMatch(was.version) }));
        else if (was) await call(api.DELETE("/rooms/{id}/picture", { ...path, headers: ifMatch(was.version) }));
        qc.setQueryData<S["Room"]>(["room", id], (r) => r && { ...r, picture: out });
        return true;
      })
      .catch(async (e) => {
        toast(problem(e), "bad");
        // Moved by someone else, or gone: what is stored is shown again.
        await qc.invalidateQueries({ queryKey: ["room", id] });
        return false;
      })
      .finally(() => {
        if (--waiting.current === 0 && !from.current) setHeld(null);
      });
    queue.current = sent;
    return sent;
  };
  const put = (p: Place) => send({ x_mm: Math.round(p.x), y_mm: Math.round(p.y), width_mm: Math.round(p.width), opacity: Math.round(p.opacity) });
  const hold = (to: Partial<Place>) => {
    if (!now.current) return;
    from.current ??= now.current;
    now.current = { ...now.current, ...to };
    setHeld(now.current);
  };
  const settle = () => {
    window.clearTimeout(timer.current);
    const was = from.current;
    from.current = null;
    if (!was || !now.current) return;
    setPast((p) => kept([...p, was]));
    void put(now.current);
  };
  // For what comes in a run of small steps, a slider or a held arrow: stored once it has stopped.
  const settleSoon = () => {
    window.clearTimeout(timer.current);
    timer.current = window.setTimeout(settle, 400);
  };
  const last = useRef(settle);
  last.current = settle;
  // What was still to be stored when the page is left goes out then.
  useEffect(() => () => last.current(), [id]);
  // was is the picture as it is now, with its file: read before it is taken away.
  const was = async (): Promise<Was | null> => {
    const place = from.current ?? now.current;
    if (!place || !url) return null;
    try {
      return { ...place, file: await base64(await (await fetch(url)).blob()) };
    } catch {
      return null;
    }
  };
  const back = (all: Was[]) => {
    const to = all.at(-1);
    if (!to) return;
    const { file, ...place } = to;
    setPast(all.slice(0, -1));
    if (file) return void send({ file, x_mm: Math.round(to.x), y_mm: Math.round(to.y), width_mm: Math.round(to.width), opacity: Math.round(to.opacity) });
    now.current = place;
    setHeld(place);
    void put(place);
  };
  const url = stored ? `${base}/api/v1/rooms/${id}/picture?v=${stored.hash}` : null;
  const drawn = useDrawn(url);
  return {
    place,
    under: useMemo<Under | null>(
      () => (place && stored && url ? { ...place, depth: (place.width * stored.h_px) / stored.w_px, url, drawn } : null),
      [place, stored, url, drawn],
    ),
    reading,
    hold,
    settle,
    settleSoon,
    // set is a change made at once: a number typed, a button.
    set: (to: Partial<Place>) => (hold(to), settle()),
    drop: () => {
      from.current = null;
      setHeld(null);
    },
    back: past.length ? () => back(past) : null,
    take: async (f: File) => {
      if (f.size > MAX_BYTES) return toast(t("error.picture_too_large"), "bad");
      setReading(true);
      const before = await was();
      // One that was refused leaves the one before where it is.
      if ((await send({ file: await base64(f) })) && before) setPast((p) => kept([...p, before]));
      setReading(false);
    },
    remove: async () => {
      const before = await was();
      if (!(await send(null))) return;
      const all = before ? kept([...past, before]) : [];
      setPast(all);
      toast(t("plan.pic.removed"), "ok", before ? { action: { label: t("plan.undo"), run: () => back(all) } } : undefined);
    },
  };
}

// PicturePanel is what the side panel says of the picture while its tool is in hand.
export function PicturePanel({
  room,
  pic,
  tape,
  scaling,
  onScaling,
}: {
  room: S["Room"];
  pic: Pictured;
  // tape is what was measured on the picture, while scaling asks for a length on it.
  tape: { a: Point; b: Point } | null;
  scaling: boolean;
  onScaling: (on: boolean) => void;
}) {
  const { t } = useT();
  const input = useRef<HTMLInputElement>(null);
  const p = pic.place;
  const pick = useCallback(() => input.current?.click(), []);
  const choose = (
    <>
      <button type="button" className="btn" onClick={pick} disabled={pic.reading}>
        <ImagePlus size={14} /> {t(pic.reading ? "plan.pic.reading" : p ? "plan.pic.other" : "plan.pic.choose")}
      </button>
      <input
        ref={input}
        type="file"
        accept="image/png,image/jpeg,image/webp"
        aria-label={t("plan.pic.choose")}
        className="hidden"
        onChange={(e) => {
          const f = e.target.files?.[0];
          if (f) void pic.take(f);
          // The same file can be chosen again after it was taken off.
          e.target.value = "";
        }}
      />
    </>
  );
  if (!p || !pic.under)
    return (
      <div className="flex flex-col items-start gap-5">
        <p className="text-ink-2">{t("plan.pic.none")}</p>
        <div className="flex flex-wrap gap-2.5">
          {choose}
          {pic.back && (
            <button type="button" className="btn" onClick={pic.back}>
              <Undo2 size={14} /> {t("plan.undo")}
            </button>
          )}
        </div>
      </div>
    );
  const depth = pic.under.depth;
  const measured = tape ? Math.hypot(tape.b.x - tape.a.x, tape.b.y - tape.a.y) : 0;
  return (
    <div className="flex flex-col gap-5">
      <p className="text-ink-2">{t("plan.pic.move")}</p>
      <Field label={t("plan.pic.opacity")}>
        {(id) => (
          <div className="flex items-center gap-3">
            <input
              id={id}
              type="range"
              className="slider min-w-0 flex-1"
              min={5}
              max={100}
              value={p.opacity}
              style={{ ["--at" as string]: `${((p.opacity - 5) / 95) * 100}%` }}
              onChange={(e) => (pic.hold({ opacity: Number(e.target.value) }), pic.settleSoon())}
            />
            <span className="mono w-10 text-right text-ink-2">{p.opacity}%</span>
          </div>
        )}
      </Field>
      <div className="grid grid-cols-2 gap-4">
        <NumField label={t("plan.place.x")} value={p.x} onSet={(x) => pic.set({ x })} />
        <NumField label={t("plan.place.y")} value={p.y} onSet={(y) => pic.set({ y })} />
        <NumField label={t("plan.obj.width")} min={10} max={2000000} value={p.width} onSet={(width) => pic.set({ width })} />
        <NumField label={t("plan.obj.depth")} min={10} max={2000000} value={depth} onSet={(d) => pic.set({ width: (p.width * d) / depth })} />
      </div>
      <div className="flex flex-col items-start gap-3 border-t border-line pt-5">
        <button type="button" className={`btn ${scaling ? "!bg-[var(--press)]" : ""}`} aria-pressed={scaling} onClick={() => onScaling(!scaling)}>
          <RulerDimensionLine size={14} /> {t("plan.pic.scale")}
        </button>
        {scaling && <p className="text-ink-2">{measured > 0 ? t("plan.pic.measured", { length: lengthText(measured) }) : t("plan.pic.measure")}</p>}
        {scaling && tape && measured > 0 && (
          <NumField
            key={`${tape.a.x},${tape.a.y},${tape.b.x},${tape.b.y}`}
            className="w-full"
            label={t("plan.pic.real")}
            min={10}
            max={1000000}
            value={null}
            placeholder={String(Math.round(measured))}
            onSet={(real) => {
              pic.set(scaleAbout(p, tape.a, real / measured));
              onScaling(false);
            }}
          />
        )}
      </div>
      <div className="flex flex-wrap gap-2.5 border-t border-line pt-5">
        <button type="button" className="btn" onClick={() => pic.back?.()} disabled={!pic.back}>
          <Undo2 size={14} /> {t("plan.undo")}
        </button>
        <button type="button" className="btn" onClick={() => pic.set(fitIn({ w: room.width_mm, d: room.depth_mm }, p.width / depth))}>
          {t("plan.pic.fit")}
        </button>
        {choose}
        <button type="button" className="btn btn-danger" onClick={() => void pic.remove()}>
          <Trash2 size={14} /> {t("plan.pic.remove")}
        </button>
      </div>
    </div>
  );
}
