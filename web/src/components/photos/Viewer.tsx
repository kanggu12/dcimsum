// One photo over the whole window, the next and the one before a key away: to look closer, to say
// what is on it, to open the file itself and to delete it. Which one is open is in the address, so
// that a link shows the same photo to someone else, and the back button closes it.
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { ChevronLeft, ChevronRight, ExternalLink, Trash2, X, ZoomIn, ZoomOut } from "lucide-react";
import { useCallback, useEffect, useLayoutEffect, useRef, useState } from "react";
import { createPortal } from "react-dom";
import { Link, useLocation, useNavigate, useSearchParams } from "react-router";
import { useBy } from "../By";
import { api, ApiError, call, ifMatch, type S } from "../../api/client";
import { formatTime, useT } from "../../i18n";
import { bytes } from "../../lib/format";
import { closer, fitOf, kept, whole, type Look } from "../../lib/zoom";
import { lost, useProblemText } from "../Bits";
import { Confirm, useEscape, useFocusLayer, useToast } from "../Layer";
import { composing } from "../listKeys";
import { fileOf, thumbOf, titleOf } from "./Tiles";

// useShown is which photo the address names. Opening one is a step of its own, going to the next is
// not, and closing goes back to where it was opened from.
export function useShown() {
  const [params, setParams] = useSearchParams();
  const { state } = useLocation() as { state: { opened?: boolean; writing?: boolean } | null };
  const nav = useNavigate();
  const id = Number(params.get("photo")) || 0;
  const go = (to: number, writing = false) =>
    setParams(
      (p) => {
        p.set("photo", String(to));
        return p;
      },
      { replace: id > 0, state: { opened: id > 0 ? state?.opened : true, writing }, preventScrollReset: true },
    );
  const close = () => {
    if (state?.opened) return void nav(-1);
    setParams(
      (p) => {
        p.delete("photo");
        return p;
      },
      { replace: true },
    );
  };
  return { id, writing: !!state?.writing, show: go, close };
}

// PhotoLayer shows the photo the address names, among those of the page. One that is not among them
// (a link to one further back) is read and shown by itself.
export function PhotoLayer({ photos: now, operator }: { photos: S["Photo"][] | undefined; operator: boolean }) {
  const { t } = useT();
  const toast = useToast();
  const { id, writing, show, close } = useShown();
  // The photos as they were when one was asked to be deleted, until the next is shown: the news of it can come before
  // its answer, and it was taken for one that somebody else had deleted.
  const [kept, setKept] = useState<S["Photo"][] | null>(null);
  useEffect(() => setKept(null), [id]);
  const photos = kept ?? now;
  const among = photos?.some((p) => p.id === id);
  const one = useQuery({ queryKey: ["photo", id], queryFn: () => call(api.GET("/photos/{id}", { params: { path: { id } } })), enabled: id > 0 && !!photos && !among });
  const gone = id > 0 && !!photos && !among && lost(one);
  const shut = useRef(close);
  shut.current = close;
  useEffect(() => {
    if (!gone) return;
    toast(t("photos.gone"), "info");
    shut.current();
  }, [gone, toast, t]);
  if (!id || gone) return null;
  const all = among ? photos! : one.data ? [one.data] : [];
  const at = all.findIndex((p) => p.id === id);
  if (at < 0) return null;
  return <Viewer photos={all} at={at} writing={writing} operator={operator} onShow={show} onClose={close} onHold={(on) => setKept(on ? all : null)} />;
}

type Shown = { photos: S["Photo"][]; at: number; writing: boolean; operator: boolean; onShow: (id: number) => void; onClose: () => void; onHold: (on: boolean) => void };

function Viewer({ photos, at, writing, operator, onShow, onClose, onHold }: Shown) {
  const ctx = useT();
  const by = useBy();
  const { t } = ctx;
  const p = photos[at]!;
  const panel = useRef<HTMLDivElement>(null);
  const onTab = useFocusLayer(panel);
  useEscape(onClose);
  const [deleting, setDeleting] = useState(false);
  const z = useZoom(p);
  const to = (by: number) => {
    const next = photos[at + by];
    if (next) onShow(next.id);
  };
  // The neighbours are fetched while this one is looked at.
  useEffect(() => {
    for (const n of [photos[at + 1], photos[at - 1]]) if (n) new Image().src = fileOf(n);
  }, [photos, at]);
  const onKey = (e: React.KeyboardEvent) => {
    onTab(e);
    if (e.defaultPrevented || e.ctrlKey || e.metaKey || e.altKey || (e.target as HTMLElement).closest("input") || !panel.current?.contains(e.target as Node)) return;
    const does: Record<string, () => void> = { ArrowLeft: () => to(-1), ArrowRight: () => to(1), "+": () => z.by(1.5), "=": () => z.by(1.5), "-": () => z.by(1 / 1.5), "0": z.reset, "1": z.actual };
    const run = does[e.key];
    if (!run) return;
    e.preventDefault();
    run();
  };
  const swipe = useHands(z, to);
  const where = [p.rack_name, p.room_name].filter(Boolean).join(", ");
  const home = p.device_id ? `/devices/${p.device_id}` : `/racks/${p.rack_id}`;
  const side = (way: -1 | 1) => {
    const Icon = way < 0 ? ChevronLeft : ChevronRight;
    const words = t(way < 0 ? "photos.prev" : "photos.next");
    return (
      // Larger than the buttons of a bar: it is pressed again and again, by a thumb too.
      <button
        type="button"
        className={`absolute top-1/2 z-10 grid size-10 -translate-y-1/2 place-items-center rounded-xs border border-line-2 bg-[var(--button)] transition-colors hover:bg-[#323233] disabled:opacity-50 disabled:hover:bg-[var(--button)] ${way < 0 ? "left-3" : "right-3"}`}
        disabled={!photos[at + way]}
        onClick={() => to(way)}
        aria-label={words}
        title={words}
      >
        <Icon size={18} />
      </button>
    );
  };
  return createPortal(
    <div ref={panel} tabIndex={-1} role="dialog" aria-modal="true" aria-label={t("photos.at", { n: at + 1, total: photos.length })} onKeyDown={onKey} className="stage fixed inset-0 z-[55] flex flex-col text-ink outline-none [animation:fade-in_160ms]">
      <header className="flex h-12 flex-none items-center gap-3 px-3 sm:px-5">
        <span className="flex min-w-0 flex-1 items-baseline gap-3">
          {photos.length > 1 && (
            <span className="flex-none text-ink-3 tabular-nums">
              {at + 1} / {photos.length}
            </span>
          )}
          <Link to={home} className="truncate font-medium hover:underline">
            {p.device_name || p.rack_name}
          </Link>
          <span className="truncate text-ink-3 max-sm:hidden">{p.device_id ? where : p.room_name}</span>
        </span>
        {/* Two fingers do it on a phone. */}
        <span className="flex items-center gap-1 max-sm:hidden">
          <button type="button" className="btn btn-quiet btn-icon" disabled={z.look.scale <= 1} onClick={() => z.by(1 / 1.5)} aria-label={t("photos.farther")} title={t("photos.farther")}>
            <ZoomOut size={16} />
          </button>
          <button type="button" className="btn btn-quiet w-16 justify-center tabular-nums" onClick={z.look.scale > 1 ? z.reset : z.actual} title={t(z.look.scale > 1 ? "photos.whole" : "photos.size")}>
            {Math.round(z.look.scale * z.fit * 100)}%
          </button>
          <button type="button" className="btn btn-quiet btn-icon" disabled={z.most} onClick={() => z.by(1.5)} aria-label={t("photos.closer")} title={t("photos.closer")}>
            <ZoomIn size={16} />
          </button>
        </span>
        <span className="flex items-center gap-1">
          <a href={fileOf(p)} target="_blank" rel="noreferrer" className="btn btn-quiet btn-icon" aria-label={t("photos.original")} title={t("photos.original")}>
            <ExternalLink size={16} />
          </a>
          {operator && (
            <button type="button" className="btn btn-quiet btn-icon" onClick={() => setDeleting(true)} aria-label={t("photos.delete")} title={t("photos.delete")}>
              <Trash2 size={16} />
            </button>
          )}
          <button type="button" className="btn btn-quiet btn-icon" onClick={onClose} aria-label={t("action.close")} title={t("action.close")}>
            <X size={18} />
          </button>
        </span>
      </header>
      <div className="relative min-h-0 flex-1">
        <div
          ref={z.stage}
          data-drawing
          className={`absolute inset-0 touch-none overflow-hidden select-none ${z.look.scale > 1 ? "cursor-grab active:cursor-grabbing" : ""}`}
          {...swipe.hands}
        >
          {z.ready && (
            // The small one at once, and the photo over it as soon as it is there.
            <div
              key={p.id}
              className="absolute top-1/2 left-1/2"
              style={{ width: p.w_px * z.fit, height: p.h_px * z.fit, transform: `translate(-50%, -50%) translate(${z.look.x + swipe.pull}px, ${z.look.y}px) scale(${z.look.scale})` }}
            >
              <img src={thumbOf(p)} alt="" draggable={false} className="absolute inset-0 h-full w-full" />
              <img src={fileOf(p)} alt={titleOf(p)} draggable={false} className="absolute inset-0 h-full w-full" />
            </div>
          )}
        </div>
        {photos.length > 1 && side(-1)}
        {photos.length > 1 && side(1)}
      </div>
      <footer className="flex flex-none flex-wrap items-center gap-x-6 gap-y-1.5 px-3 pt-3 pb-4 sm:px-5">
        <div className="min-w-0 flex-[1_1_280px]">
          {operator ? <Caption key={p.id} photo={p} writing={writing} onDone={() => panel.current?.focus()} /> : <p className="[overflow-wrap:anywhere]">{p.caption}</p>}
        </div>
        <p className="text-ink-3" title={p.created_by || undefined}>
          {[by(p.created_by), formatTime(ctx, p.created_at), `${p.w_px} x ${p.h_px}`, bytes(p.bytes)].filter(Boolean).join(", ")}
        </p>
      </footer>
      {deleting && <DeletePhoto photo={p} onClose={() => setDeleting(false)} onHold={onHold} onGone={() => (photos[at + 1] ? to(1) : photos[at - 1] ? to(-1) : onClose())} />}
    </div>,
    document.body,
  );
}

// useZoom measures the stage and keeps how the photo lies on it. Another photo is in whole again.
function useZoom(p: S["Photo"]) {
  const stage = useRef<HTMLDivElement>(null);
  const [size, setSize] = useState({ w: 0, h: 0 });
  const [look, setLook] = useState<Look>(whole);
  useLayoutEffect(() => {
    const el = stage.current!;
    const measure = () => setSize({ w: el.clientWidth, h: el.clientHeight });
    measure();
    const seen = new ResizeObserver(measure);
    seen.observe(el);
    return () => seen.disconnect();
  }, []);
  useEffect(() => setLook(whole), [p.id]);
  const photo = { w: p.w_px, h: p.h_px };
  const fit = fitOf(size, photo);
  const now = useRef({ size, photo });
  now.current = { size, photo };
  // about is the point that stays where it is, from the middle of the stage.
  const about = useCallback((by: number, at = { x: 0, y: 0 }) => setLook((l) => closer(l, by, at, now.current.size, now.current.photo)), []);
  // from is a point of the window as about takes it.
  const from = useCallback((x: number, y: number) => {
    const r = stage.current!.getBoundingClientRect();
    return { x: x - r.left - r.width / 2, y: y - r.top - r.height / 2 };
  }, []);
  // Listened to by hand: the page's own zoom by the wheel is to be stopped, which React's cannot.
  useEffect(() => {
    const el = stage.current!;
    const onWheel = (e: WheelEvent) => {
      e.preventDefault();
      about(Math.exp(-e.deltaY * (e.ctrlKey ? 0.01 : 0.0018)), from(e.clientX, e.clientY));
    };
    el.addEventListener("wheel", onWheel, { passive: false });
    return () => el.removeEventListener("wheel", onWheel);
  }, [about, from]);
  return {
    stage,
    look: kept(look, size, photo),
    fit,
    ready: size.w > 0,
    most: closer(look, 1.01, { x: 0, y: 0 }, size, photo).scale <= look.scale,
    by: about,
    from,
    move: (x: number, y: number) => setLook((l) => kept({ ...l, x: l.x + x, y: l.y + y }, size, photo)),
    reset: () => setLook(whole),
    // One point of the photo on one of the screen; a photo that is so already is made twice as large.
    actual: () => setLook(closer(whole, fit < 0.95 ? 1 / fit : 2, { x: 0, y: 0 }, size, photo)),
  };
}

// How far a finger goes sideways for the next photo, in pixels.
const SWIPE = 56;

// useHands is what the pointer does on the photo: a drag moves one that is enlarged, and with a
// finger goes to the next one otherwise; two fingers enlarge; two presses go close and back.
function useHands(z: ReturnType<typeof useZoom>, to: (by: number) => void) {
  const down = useRef(new Map<number, { x: number; y: number }>());
  const [pull, setPull] = useState(0);
  const lift = (e: React.PointerEvent) => {
    if (!down.current.delete(e.pointerId)) return;
    if (Math.abs(pull) > SWIPE && e.type === "pointerup") to(pull < 0 ? 1 : -1);
    setPull(0);
  };
  return {
    pull,
    hands: {
      onPointerDown: (e: React.PointerEvent) => {
        if (e.button !== 0) return;
        e.currentTarget.setPointerCapture(e.pointerId);
        down.current.set(e.pointerId, { x: e.clientX, y: e.clientY });
        if (down.current.size > 1) setPull(0);
      },
      onPointerMove: (e: React.PointerEvent) => {
        const was = down.current.get(e.pointerId);
        if (!was) return;
        const now = { x: e.clientX, y: e.clientY };
        const other = [...down.current].find(([id]) => id !== e.pointerId)?.[1];
        down.current.set(e.pointerId, now);
        if (other) {
          // As far apart as the fingers are, about the middle between them.
          const apart = (q: { x: number; y: number }) => Math.max(1, Math.hypot(q.x - other.x, q.y - other.y));
          z.by(apart(now) / apart(was), z.from((now.x + other.x) / 2, (now.y + other.y) / 2));
        } else if (z.look.scale > 1) z.move(now.x - was.x, now.y - was.y);
        else if (e.pointerType === "touch") setPull((x) => x + now.x - was.x);
      },
      onPointerUp: lift,
      onPointerCancel: lift,
      onDoubleClick: (e: React.MouseEvent) => (z.look.scale > 1 ? z.reset() : z.by(z.fit < 0.6 ? 1 / z.fit : 2.5, z.from(e.clientX, e.clientY))),
    },
  };
}

// Caption is what is said of the photo, changed where it stands: Enter or leaving the field saves
// it, Escape puts back what was there.
function Caption({ photo: p, writing, onDone }: { photo: S["Photo"]; writing: boolean; onDone: () => void }) {
  const { t } = useT();
  const toast = useToast();
  const problem = useProblemText();
  const qc = useQueryClient();
  const [text, setText] = useState(p.caption);
  const field = useRef<HTMLInputElement>(null);
  // What the field began with: the words as they were when it was entered, and their version. What
  // someone else writes meanwhile is not written over: with the version of now, the old words in the
  // field went over the new ones as soon as it was left.
  const began = useRef({ caption: p.caption, version: p.version });
  const typed = useRef(p.caption);
  typed.current = text;
  const now = useRef(p);
  now.current = p;
  const sending = useRef(false);
  // What someone else wrote meanwhile is shown, though not over words that are being typed, are on
  // their way or could not be saved, nor what was read before the last save was made.
  useEffect(() => {
    if (sending.current || typed.current !== began.current.caption || p.version < began.current.version) return;
    began.current = { caption: p.caption, version: p.version };
    setText(p.caption);
  }, [p.caption, p.version]);
  // One after the other: the second needs the version that the first made.
  const line = useRef(Promise.resolve());
  const save = () => (line.current = line.current.then(send));
  const send = async () => {
    const caption = typed.current.trim();
    const was = began.current;
    if (caption === was.caption) return;
    // Sent once, also when the field is left as the photo closes.
    began.current = { caption, version: was.version };
    sending.current = true;
    try {
      const { version } = await call(api.PUT("/photos/{id}", { params: { path: { id: p.id } }, body: { caption }, headers: ifMatch(was.version) }));
      // Without it the next edit, made before the photo was read again, was refused as someone else's.
      began.current = { caption, version };
      toast(t("photos.caption.saved"));
    } catch (e) {
      toast(problem(e), "bad");
      if (e instanceof ApiError && e.status === 409) {
        // Someone else's words are shown.
        began.current = now.current;
        setText(now.current.caption);
      } else {
        // Not saved, as without a connection: what was typed stays in the field, to be sent again.
        began.current = was;
        return;
      }
    } finally {
      sending.current = false;
    }
    await Promise.all([qc.invalidateQueries({ queryKey: ["photos"] }), qc.invalidateQueries({ queryKey: ["photo", p.id] })]);
  };
  // Back closes the photo with the field still in use, and a field that is taken away is not left.
  const last = useRef(save);
  last.current = save;
  useEffect(() => () => void last.current(), []);
  return (
    <input
      ref={field}
      className="field"
      value={text}
      maxLength={500}
      autoFocus={writing}
      placeholder={t("photos.caption.hint")}
      aria-label={t("photos.caption")}
      onChange={(e) => setText(e.target.value)}
      onBlur={() => void save()}
      onKeyDown={(e) => {
        if (composing(e)) return;
        if (e.key === "Enter") onDone();
        // The first Escape is the field's; the next one closes the photo.
        if (e.key === "Escape") {
          e.stopPropagation();
          began.current = { caption: p.caption, version: p.version };
          setText(p.caption);
          // Once the field has the old words again, so that leaving it saves nothing.
          window.setTimeout(onDone);
        }
      }}
    />
  );
}

function DeletePhoto({ photo: p, onClose, onHold, onGone }: { photo: S["Photo"]; onClose: () => void; onHold: (on: boolean) => void; onGone: () => void }) {
  const { t } = useT();
  const toast = useToast();
  const qc = useQueryClient();
  return (
    <Confirm
      title={t("photos.delete.title")}
      body={t("photos.delete.body")}
      action={t("action.delete")}
      onClose={onClose}
      onConfirm={async () => {
        onHold(true);
        try {
          await call(api.DELETE("/photos/{id}", { params: { path: { id: p.id } }, headers: ifMatch(p.version) }));
        } catch (e) {
          onHold(false);
          throw e;
        }
        // On to the next before this one leaves the list, or the page would look for it.
        onGone();
        toast(t("photos.deleted"));
        await qc.invalidateQueries({ queryKey: ["photos"] });
      }}
    />
  );
}
