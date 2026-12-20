// The plan of a room taken along: as a picture that stays sharp at any size (SVG), as one every
// program takes (PNG), or on paper. The server draws it (GET /rooms/{id}/plan.svg) as the room is
// stored, with the racks' names and the legend, painted as the page is now and without what is
// out of sight on it. Or as a file of the room alone, for another dcimsum to take in.
import { Download, FileBraces, FileImage, Printer } from "lucide-react";
import { useState, type ReactNode } from "react";
import { api, call } from "../../api/client";
import { useProblemText } from "../../components/Bits";
import { Drop } from "../../components/Drop";
import { useToast } from "../../components/Layer";
import { useT } from "../../i18n";
import { nameOf, save } from "../../lib/file";
import type { Layer } from "./layers";
import type { Paint } from "./paint";
import { base } from "../../lib/base";

// The longest side of a PNG: past it some browsers give an empty picture.
const PNG_SIDE = 8000;

// loaded is an SVG as an image, at the size it says it has. done lets go of it.
async function loaded(svg: string): Promise<{ img: HTMLImageElement; done: () => void }> {
  const img = new Image();
  img.src = URL.createObjectURL(new Blob([svg], { type: "image/svg+xml" }));
  const done = () => URL.revokeObjectURL(img.src);
  try {
    await img.decode();
  } catch (e) {
    done();
    throw e;
  }
  return { img, done };
}

// asPNG draws it twice as large as its size on a screen, so that the names read on paper too.
async function asPNG(svg: string): Promise<Blob> {
  const { img, done } = await loaded(svg);
  const k = Math.min(2, PNG_SIDE / Math.max(img.naturalWidth, img.naturalHeight));
  const c = document.createElement("canvas");
  c.width = Math.round(img.naturalWidth * k);
  c.height = Math.round(img.naturalHeight * k);
  c.getContext("2d")!.drawImage(img, 0, 0, c.width, c.height);
  done();
  return new Promise((ok, no) => c.toBlob((b) => (b ? ok(b) : no(new Error("no picture"))), "image/png"));
}

// onPaper prints it alone on a page, whole, the way round it fits better. It is kept until the
// printing is over: the browser draws the page while its own window is open.
async function onPaper(svg: string) {
  const { img, done } = await loaded(svg);
  document.querySelector("[data-print]")?.remove();
  const sheet = document.createElement("div");
  sheet.dataset.print = "";
  const way = document.createElement("style");
  way.textContent = `@page { size: ${img.naturalWidth > img.naturalHeight ? "landscape" : "portrait"}; margin: 8mm; }`;
  sheet.append(way, img);
  document.body.append(sheet);
  window.addEventListener("afterprint", () => (sheet.remove(), done()), { once: true });
  window.print();
}

// usePlanPicture is what can be done with the plan as a picture, and whether it is being made.
export function usePlanPicture(roomId: number, paint: Paint, hidden: ReadonlySet<Layer>) {
  const { t, locale } = useT();
  const toast = useToast();
  const problem = useProblemText();
  const [busy, setBusy] = useState(false);
  const make = async (use: (svg: string, name: string) => unknown) => {
    if (busy) return;
    setBusy(true);
    try {
      // The cables are of the rack picked, which is of the moment.
      const hide = [...hidden].flatMap((l) => (l === "cables" ? [] : [l]));
      const got = api.GET("/rooms/{id}/plan.svg", { params: { path: { id: roomId }, query: { paint, lang: locale, hide } }, parseAs: "text" });
      const svg = String(await call(got));
      await use(svg, nameOf((await got).response, "plan.svg"));
    } catch (e) {
      toast(e instanceof DOMException || (e instanceof Error && e.message === "no picture") ? t("plan.export.failed") : problem(e), "bad");
    } finally {
      setBusy(false);
    }
  };
  return {
    busy,
    svg: () => make((svg, name) => save(new Blob([svg], { type: "image/svg+xml" }), name)),
    png: () => make(async (svg, name) => save(await asPNG(svg), name.replace(/\.svg$/, ".png"))),
    print: () => make(onPaper),
  };
}

const LINE = "flex h-8 w-full items-center gap-2.5 px-3 text-left outline-none hover:bg-[var(--hover)] focus-visible:bg-[var(--hover)] pointer-coarse:h-11";

// file is whether the file of the room is offered: its devices' addresses are in it, so it is for
// who may edit.
export function ExportMenu({ roomId, picture, file, small }: { roomId: number; picture: ReturnType<typeof usePlanPicture>; file: boolean; small: boolean }) {
  const { t } = useT();
  const line = (icon: ReactNode, words: string, run: () => void, close: () => void, keys?: string) => (
    <button
      type="button"
      className={LINE}
      onClick={() => {
        close();
        run();
      }}
    >
      <span className="flex w-4 flex-none justify-center">{icon}</span>
      <span className="flex-1">{words}</span>
      {keys && <span className="mono flex-none text-xs text-ink-2 pointer-coarse:hidden">{keys}</span>}
    </button>
  );
  return (
    <Drop
      name={t("plan.export")}
      title={t("plan.export")}
      className={small ? "btn-icon" : ""}
      need={180}
      button={
        <>
          <Download size={14} /> {!small && t("plan.export")}
        </>
      }
    >
      {(close) => (
        <div className="-mx-3 -my-1.5">
          {line(<FileImage size={14} />, t("plan.export.png"), picture.png, close)}
          {line(<FileImage size={14} />, t("plan.export.svg"), picture.svg, close)}
          {line(<Printer size={14} />, t("plan.export.print"), picture.print, close, "Ctrl+P")}
          {file && (
            // A plain link: the browser saves the answer under the name the server gives it.
            <a className={`${LINE} mt-1.5 border-t border-line`} href={`${base}/api/v1/export?room_id=${roomId}`} download onClick={close}>
              <span className="flex w-4 flex-none justify-center">
                <FileBraces size={14} />
              </span>
              {t("plan.export.file")}
            </a>
          )}
        </div>
      )}
    </Drop>
  );
}
