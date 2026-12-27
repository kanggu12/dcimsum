// The photos of one rack or device on its own page: how many there are in its head, the photos
// themselves in a pane, and the ways to add some (a button, the phone's camera, a drop anywhere on
// the page, a paste). A photo is drawn anew before it is sent (lib/shrink.ts).
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { Camera, ImagePlus } from "lucide-react";
import { useCallback, useEffect, useRef, useState } from "react";
import { createPortal } from "react-dom";
import { Link, useNavigate } from "react-router";
import { ApiError, api, call, type S } from "../../api/client";
import { useT } from "../../i18n";
import { inside } from "../../lib/base";
import { base64 } from "../../lib/file";
import { shrink } from "../../lib/shrink";
import { useProblemText } from "../Bits";
import { useToast } from "../Layer";
import { SkText } from "../Skeleton";
import { PhotoRows, PhotoTile, PhotoWait } from "./Tiles";
import { PhotoLayer, useShown } from "./Viewer";

type Of = { device_id: number } | { rack_id: number };

// How many stand in the pane; the rest are a press away.
const SHOWN = 24;

export type Album = {
  of: Of;
  name: string;
  operator: boolean;
  photos: S["Photo"][] | undefined;
  total: number;
  // sending is how many of those being added are done.
  sending: { done: number; total: number } | null;
  add: (files: File[]) => void;
  pick: () => void;
  shoot: () => void;
  show: (id: number) => void;
};

// What is wrong with the one file, so that the next may do; anything else stops them all.
const ofTheFile = ["not_a_picture", "picture_too_large"];

// touch is whether this is a phone or a tablet, which has its camera at hand.
const touch = () => window.matchMedia("(pointer: coarse)").matches;

// useAlbum reads the photos of a thing and adds to them. name is what the page calls it.
export function useAlbum(of: Of, name: string, operator: boolean): { album: Album; layers: React.ReactNode } {
  const { t } = useT();
  const toast = useToast();
  const problem = useProblemText();
  const qc = useQueryClient();
  const nav = useNavigate();
  const { show } = useShown();
  const id = "device_id" in of ? of.device_id : of.rack_id;
  const home = `/${"device_id" in of ? "devices" : "racks"}/${id}`;
  // The note that photos were added stays when the person goes on to another page: from there its
  // button comes back to this one.
  const write = useRef<(photo: number) => void>(() => {});
  write.current = (photo) => (`${inside(window.location.pathname)}/`.startsWith(`${home}/`) ? show(photo, true) : void nav(`${home}?photo=${photo}`, { state: { opened: true, writing: true } }));
  const list = useQuery({ queryKey: ["photos", of], queryFn: () => call(api.GET("/photos", { params: { query: { ...of, limit: 200 } } })), enabled: id > 0 });
  const [sending, setSending] = useState<Album["sending"]>(null);
  // One after another, also when more are dropped while some are on their way: a phone has the memory
  // for one drawn photo at a time, and they come out in the order they were given in.
  const queue = useRef<File[]>([]);
  const busy = useRef(false);
  const add = async (files: File[]) => {
    if (!files.length) return;
    queue.current.push(...files);
    setSending((s) => ({ done: s?.done ?? 0, total: (s?.total ?? 0) + files.length }));
    if (busy.current) return;
    busy.current = true;
    const added: S["Photo"][] = [];
    while (queue.current.length) {
      const f = queue.current[0]!;
      let small: Blob | null = null;
      try {
        small = await shrink(f);
      } catch {
        toast(t("photos.unreadable", { name: f.name }), "bad");
      }
      try {
        if (small) added.push(await call(api.POST("/photos", { body: { ...of, file: await base64(small) } })));
      } catch (e) {
        if (e instanceof ApiError && ofTheFile.includes(e.code)) toast(t("photos.failed", { name: f.name, why: problem(e) }), "bad");
        else {
          // The rack has as many as it can, the server is gone or the session is over.
          toast(t("photos.stopped", { n: queue.current.length, why: problem(e) }), "bad");
          queue.current.length = 0;
          break;
        }
      }
      queue.current.shift();
      setSending((s) => s && { ...s, done: s.done + 1 });
      await qc.invalidateQueries({ queryKey: ["photos"] });
    }
    busy.current = false;
    setSending(null);
    // What is on them is known best right after they were taken.
    if (added.length) toast(t("photos.added", { n: added.length }), "ok", { action: { label: t("photos.caption.write"), run: () => write.current(added[0]!.id) } });
  };
  const files = useRef<HTMLInputElement>(null);
  const camera = useRef<HTMLInputElement>(null);
  const album: Album = {
    of,
    name,
    operator,
    photos: list.data?.items,
    total: list.data?.total ?? 0,
    sending,
    add: (f) => void add(f),
    pick: () => files.current?.click(),
    shoot: () => camera.current?.click(),
    show,
  };
  const taken = (e: React.ChangeEvent<HTMLInputElement>) => {
    void add([...(e.target.files ?? [])]);
    // The same file can be given again.
    e.target.value = "";
  };
  return {
    album,
    layers: (
      <>
        {operator && (
          <>
            <input ref={files} type="file" multiple accept="image/*" className="hidden" aria-label={t("photos.add")} onChange={taken} />
            <input ref={camera} type="file" accept="image/*" capture="environment" className="hidden" aria-label={t("photos.shoot")} onChange={taken} />
            <DropZone name={name} onFiles={album.add} />
          </>
        )}
        <PhotoLayer photos={list.data?.items} operator={operator} />
      </>
    ),
  };
}

// DropZone takes image files dropped anywhere on the page, and those that are pasted. Not while a
// form or a photo is open over it, and no paste into a field.
function DropZone({ name, onFiles }: { name: string; onFiles: (f: File[]) => void }) {
  const { t } = useT();
  const toast = useToast();
  const [over, setOver] = useState(false);
  const give = useRef(onFiles);
  give.current = onFiles;
  const images = useCallback(
    (list: FileList | null | undefined) => {
      const all = [...(list ?? [])];
      const good = all.filter((f) => f.type.startsWith("image/"));
      const other = all.find((f) => !good.includes(f));
      if (other) toast(t("photos.unreadable", { name: other.name }), "bad");
      return good;
    },
    [t, toast],
  );
  useEffect(() => {
    const free = () => !document.querySelector("[aria-modal=true]");
    const held = (e: DragEvent) => !!e.dataTransfer?.types.includes("Files") && free();
    // dragover comes many times a second while a file is over the page and stops when it has left
    // the window, which dragleave tells of every element it crosses.
    let gone = 0;
    const onOver = (e: DragEvent) => {
      if (!held(e)) return;
      e.preventDefault();
      e.dataTransfer!.dropEffect = "copy";
      setOver(true);
      window.clearTimeout(gone);
      gone = window.setTimeout(() => setOver(false), 300);
    };
    const onDrop = (e: DragEvent) => {
      if (!held(e)) return;
      e.preventDefault();
      window.clearTimeout(gone);
      setOver(false);
      give.current(images(e.dataTransfer?.files));
    };
    const onPaste = (e: ClipboardEvent) => {
      if (!free() || (e.target as HTMLElement)?.closest?.("input, textarea, [contenteditable]")) return;
      const files = e.clipboardData?.files;
      if (!files?.length) return;
      e.preventDefault();
      give.current(images(files));
    };
    window.addEventListener("dragover", onOver);
    window.addEventListener("drop", onDrop);
    window.addEventListener("paste", onPaste);
    return () => {
      window.clearTimeout(gone);
      window.removeEventListener("dragover", onOver);
      window.removeEventListener("drop", onDrop);
      window.removeEventListener("paste", onPaste);
    };
  }, [images]);
  if (!over) return null;
  return createPortal(
    <div className="pointer-events-none fixed inset-x-0 top-12 bottom-0 z-40 grid place-items-center veil [animation:fade-in_120ms]">
      <div className="glass-sheet flex items-center gap-3 rounded-[var(--r-xl)] px-5 py-4">
        <ImagePlus size={18} />
        {t("photos.drop", { name })}
      </div>
    </div>,
    document.body,
  );
}

const asLink = "tap inline-flex items-center gap-1.5 text-ink-2 underline decoration-line-2 underline-offset-2 hover:text-ink hover:decoration-[var(--ink)]";

// PhotoFact is the photos in the head of a page: how many, which opens them. On a phone the camera
// is a press away, also for a thing that has none yet.
export function PhotoFact({ album: a }: { album: Album }) {
  const { t } = useT();
  // Its place is kept while the photos are asked for: on a phone it is a line of the head, and what
  // is under the head would move.
  if (!a.photos) return a.operator && touch() ? <SkText w={64} /> : null;
  if (a.sending) return <span className="inline-flex items-center gap-1.5">{t("photos.sending", { done: Math.min(a.sending.done + 1, a.sending.total), total: a.sending.total })}</span>;
  // Elsewhere the menu of the page has what adds the first ones: alone it was a line of the head.
  if (!a.total && !(a.operator && touch())) return null;
  return (
    <span className="inline-flex items-center gap-x-4">
      {a.total > 0 ? (
        <button type="button" className={asLink} onClick={() => a.show(a.photos![0]!.id)}>
          {t("photos.count", { n: a.total })}
        </button>
      ) : (
        <button type="button" className={asLink} onClick={a.pick}>
          {t("photos.add")}
        </button>
      )}
      {a.operator && touch() && (
        <button type="button" className={asLink} onClick={a.shoot}>
          <Camera size={14} /> {t("photos.shoot")}
        </button>
      )}
    </span>
  );
}

// PhotoPane is the photos on the page, and nothing at all for a thing without any.
export function PhotoPane({ album: a, className = "" }: { album: Album; className?: string }) {
  const { t } = useT();
  if (!a.photos || (!a.total && !a.sending)) return null;
  const left = a.sending ? a.sending.total - a.sending.done : 0;
  return (
    <section className={`panel ${className}`} aria-label={t("photos.title")}>
      <div className="pane-head">
        <h2 className="min-w-0 flex-1">
          {t("photos.title")}
          {a.total > 0 && <span className="ml-2 font-normal text-ink-3 tabular-nums">{a.total}</span>}
        </h2>
        {a.operator && (
          <span className="flex gap-2.5">
            {touch() && (
              <button type="button" className="btn btn-sm" onClick={a.shoot}>
                <Camera size={14} /> {t("photos.shoot")}
              </button>
            )}
            {/* On a phone the words of the first are what it is for there, and the title keeps its number. */}
            <button type="button" className={`btn btn-sm ${touch() ? "btn-icon-phone" : ""}`} aria-label={t("photos.add")} onClick={a.pick}>
              <ImagePlus size={14} /> <span className={touch() ? "max-sm:hidden" : ""}>{t("photos.add")}</span>
            </button>
          </span>
        )}
      </div>
      <PhotoRows className="border-t border-line px-4 pt-4 pb-3 sm:px-5 sm:pt-5 sm:pb-4">
        {Array.from({ length: left }, (_, i) => (
          <PhotoWait key={i} i={i} />
        ))}
        {a.photos.slice(0, SHOWN).map((p) => (
          // Of a rack's photos some are of a device in it: those say which.
          <PhotoTile key={p.id} photo={p} place={"rack_id" in a.of ? p.device_name : ""} onOpen={() => a.show(p.id)} />
        ))}
      </PhotoRows>
      {a.total > SHOWN && (
        <div className="border-t border-line px-4 py-3 sm:px-5">
          <Link className="underline decoration-line-2 underline-offset-2 hover:decoration-[var(--ink)]" to={"device_id" in a.of ? `/photos?device=${a.of.device_id}` : `/photos?rack=${a.of.rack_id}`}>
            {t("photos.all", { n: a.total })}
          </Link>
        </div>
      )}
    </section>
  );
}
