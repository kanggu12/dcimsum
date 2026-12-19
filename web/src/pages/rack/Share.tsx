// What can be taken away from a rack's page: its drawing as a file, a printed sheet for its door,
// and the page's address as a QR code for a phone.
import { useEffect, useState } from "react";
import { createPortal } from "react-dom";
import { api, call, type S } from "../../api/client";
import { Dialog, useToast } from "../../components/Layer";
import { formatTime, useT, type Locale } from "../../i18n";
import { qr, qrPath } from "../../lib/qr";

// drawing is the rack's two faces as the server draws them, for paper: dark on white, whatever
// the theme of the page.
async function drawing(id: number, lang: Locale, name = true): Promise<string> {
  return await call(api.GET("/racks/{id}/image", { params: { path: { id }, query: { face: "both", lang, name } }, parseAs: "text" }) as unknown as Promise<{ data?: string; error?: unknown; response: Response }>);
}

// save hands a file to the browser to keep.
function save(blob: Blob, name: string) {
  const url = URL.createObjectURL(blob);
  const a = document.createElement("a");
  a.href = url;
  a.download = name;
  a.click();
  // The download reads it after the click returns.
  window.setTimeout(() => URL.revokeObjectURL(url), 10_000);
}

// pictureOf draws an SVG at twice its size, sharp on a dense screen and on paper.
async function pictureOf(svg: string): Promise<Blob> {
  const url = URL.createObjectURL(new Blob([svg], { type: "image/svg+xml" }));
  try {
    const img = new Image();
    img.src = url;
    await img.decode();
    const canvas = document.createElement("canvas");
    canvas.width = img.naturalWidth * 2;
    canvas.height = img.naturalHeight * 2;
    const ctx = canvas.getContext("2d")!;
    ctx.drawImage(img, 0, 0, canvas.width, canvas.height);
    return await new Promise((ok, no) => canvas.toBlob((b) => (b ? ok(b) : no(new Error("no picture"))), "image/png"));
  } finally {
    URL.revokeObjectURL(url);
  }
}

// useRackImage saves a rack's drawing as a file named after the rack.
export function useRackImage(rack: S["Rack"] | undefined) {
  const { t, locale } = useT();
  const toast = useToast();
  return async (kind: "svg" | "png") => {
    if (!rack) return;
    // What a file name may not have on some system becomes a dash.
    const name = `${rack.room_name}-${rack.name}`.replace(/[\\/:*?"<>|\s]+/g, "-");
    try {
      const svg = await drawing(rack.id, locale);
      save(kind === "svg" ? new Blob([svg], { type: "image/svg+xml" }) : await pictureOf(svg), `${name}.${kind}`);
    } catch {
      toast(t("rack.image.failed"), "bad");
    }
  };
}

// here is the address of a rack's page, as this browser reached the server.
const here = (id: number) => `${window.location.origin}/racks/${id}`;

// Code is an address as a QR code, dark on white in either theme, as a reader wants it.
function Code({ text, size }: { text: string; size: number }) {
  const code = qr(text);
  if (!code) return null;
  const { d, side } = qrPath(code);
  return (
    <svg viewBox={`0 0 ${side} ${side}`} width={size} height={size} shapeRendering="crispEdges" role="img" aria-label={text}>
      <rect width={side} height={side} fill="#fff" />
      <path d={d} fill="#000" />
    </svg>
  );
}

export function QrDialog({ rack, onClose }: { rack: S["Rack"]; onClose: () => void }) {
  const { t } = useT();
  const toast = useToast();
  const url = here(rack.id);
  return (
    <Dialog
      title={t("rack.qr")}
      onClose={onClose}
      actions={
        <>
          {/* A page served over plain HTTP has no clipboard; the address is there to select. */}
          {navigator.clipboard && (
            <button
              className="btn"
              onClick={() =>
                navigator.clipboard.writeText(url).then(
                  () => toast(t("rack.qr.copied")),
                  () => {},
                )
              }
            >
              {t("rack.qr.copy")}
            </button>
          )}
          <button className="btn btn-primary" onClick={onClose} autoFocus>
            {t("action.close")}
          </button>
        </>
      }
    >
      <p>{t("rack.qr.body")}</p>
      <div className="mt-4 flex flex-col items-center gap-3">
        <Code text={url} size={220} />
        <span className="mono text-center text-ink select-all [overflow-wrap:anywhere]">{url}</span>
      </div>
    </Dialog>
  );
}

// PrintRack is the sheet that is printed in place of the page: the rack's name and place, its
// drawing, every device in it, and the QR code of its page. It prints once the drawing has come,
// and goes when the browser's print window closes.
export function PrintRack({ rack, devices, onClose }: { rack: S["Rack"]; devices: S["Device"][]; onClose: () => void }) {
  const ctx = useT();
  const { t, locale } = ctx;
  const toast = useToast();
  const [src, setSrc] = useState("");
  useEffect(() => {
    let url = "";
    let gone = false;
    // The sheet has the name over it already.
    drawing(rack.id, locale, false).then(
      (svg) => {
        if (gone) return;
        url = URL.createObjectURL(new Blob([svg], { type: "image/svg+xml" }));
        setSrc(url);
      },
      () => {
        if (gone) return;
        toast(t("rack.image.failed"), "bad");
        onClose();
      },
    );
    window.addEventListener("afterprint", onClose);
    return () => {
      gone = true;
      window.removeEventListener("afterprint", onClose);
      URL.revokeObjectURL(url);
    };
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);
  const listed = [...devices].sort((a, b) => (b.position_u ?? 0) - (a.position_u ?? 0) || a.bay - b.bay || a.name.localeCompare(b.name));
  return createPortal(
    <div className="print-sheet">
      <header>
        <div>
          <h1>{rack.name}</h1>
          <p>
            {rack.room_name}
            {rack.row_label && `, ${t("rack.row", { row: rack.row_label })}`}
          </p>
          <p>
            {t("racks.sum.units", { used: rack.used_u, total: rack.height_u })}, {t("plan.racks.devices", { n: rack.devices })}
          </p>
          <p>{t("rack.print.made", { when: formatTime(ctx, new Date().toISOString()) })}</p>
        </div>
        <Code text={here(rack.id)} size={92} />
      </header>
      {src && <img src={src} alt="" onLoad={() => window.print()} />}
      <table>
        <thead>
          <tr>
            <th>{t("rack.print.unit")}</th>
            <th>{t("device.name")}</th>
            <th>{t("device.kind")}</th>
            <th>{t("device.model")}</th>
            <th>{t("device.serial")}</th>
            <th>{t("device.host_ip")}</th>
          </tr>
        </thead>
        <tbody>
          {listed.map((d) => (
            <tr key={d.id}>
              <td>
                {d.position_u ? `U${d.position_u}${d.height_u > 1 ? `-${d.position_u + d.height_u - 1}` : ""}` : ""}
                {d.position_u && d.bays > 1 ? ` ${d.bay}/${d.bays}` : ""}
                {d.position_u && d.face === "rear" ? ` ${t("rack.rear")}` : ""}
              </td>
              <td>{d.name}</td>
              <td>{t(`kind.${d.kind}`)}</td>
              <td>{d.observed.model || d.recorded_model}</td>
              <td>{d.observed.serial || d.recorded_serial}</td>
              <td>{d.host_ip}</td>
            </tr>
          ))}
        </tbody>
      </table>
    </div>,
    document.body,
  );
}
