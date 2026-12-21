// A device's graphical console, in the whole window: what its BMC's KVM shows, drawn by noVNC,
// which is loaded only here. dcimsum has signed in to the BMC already; the page speaks RFB with the
// server over a WebSocket, and the console ends when the page closes.
import { useQuery } from "@tanstack/react-query";
import type RFB from "@novnc/novnc";
import { Monitor } from "lucide-react";
import { useEffect, useRef, useState } from "react";
import { useNavigate, useParams } from "react-router";
import { api, call, type S } from "../api/client";
import { ErrorNote } from "../components/Bits";
import { Toggle } from "../components/Fields";
import { useT } from "../i18n";
import { at } from "../lib/base";

// loadViewer is noVNC, apart from the rest of the pages.
export const loadViewer = () => import("@novnc/novnc");

const url = (id: string) => `${window.location.protocol === "https:" ? "wss" : "ws"}://${window.location.host}${at(`/api/v1/kvm/${encodeURIComponent(id)}/stream`)}`;

// The reasons a console ends that have words of their own; another is a lost connection.
const whys = new Set(["device", "person", "left", "idle", "off", "stopping", "signed_out", "lost"]);

type State = "connecting" | "on" | "ended";

export default function ScreenWindow(_: { me: S["Me"] }) {
  const { t } = useT();
  const { id = "" } = useParams();
  const navigate = useNavigate();
  const mine = useQuery({ queryKey: ["kvm", id], queryFn: () => call(api.GET("/kvm")), refetchOnWindowFocus: false, staleTime: Infinity });
  const found = mine.data?.items.find((s) => s.id === id);
  // Kept once found: the list no longer has it after it ends, and the page still says what it was.
  const [screen, setScreen] = useState<S["Screen"] | null>(null);
  useEffect(() => {
    if (found) setScreen((was) => was ?? found);
  }, [found]);
  const [state, setState] = useState<State>("connecting");
  const [why, setWhy] = useState("");
  const [fit, setFit] = useState(true);
  const box = useRef<HTMLDivElement>(null);
  const rfb = useRef<RFB | null>(null);
  const fitNow = useRef(fit);
  fitNow.current = fit;

  useEffect(() => {
    if (screen) document.title = `${screen.device}, ${t("screen.menu")}`;
  }, [screen, t]);

  useEffect(() => {
    if (!screen) return;
    let gone = false;
    let viewer: RFB | null = null;
    const end = (reason: string) => {
      if (gone) return;
      setWhy(whys.has(reason) ? reason : "lost");
      setState("ended");
    };
    loadViewer().then(
      ({ default: Viewer }) => {
        if (gone || !box.current) return;
        // The page's own WebSocket, so that the server's reason for closing it can be read.
        const ws = new WebSocket(url(screen.id), ["binary"]);
        ws.addEventListener("close", (e) => end(e.reason));
        viewer = new Viewer(box.current, ws, { shared: true });
        viewer.scaleViewport = fitNow.current;
        viewer.background = "#000";
        viewer.addEventListener("connect", () => {
          if (gone) return;
          setState("on");
          viewer?.focus();
        });
        rfb.current = viewer;
      },
      () => end("lost"),
    );
    return () => {
      gone = true;
      viewer?.disconnect();
      rfb.current = null;
    };
  }, [screen]);

  useEffect(() => {
    if (rfb.current) rfb.current.scaleViewport = fit;
  }, [fit]);

  const back = () => navigate(screen ? `/devices/${screen.device_id}/bmc` : "/");
  const finish = () => {
    if (!screen) return back();
    // Ended by the request, which writes the audit entry; the page goes back whatever the answer.
    void call(api.DELETE("/kvm/{id}", { params: { path: { id: screen.id } } })).finally(back);
  };

  if (!screen) {
    return (
      <div className="mx-auto max-w-[480px] px-4 pt-24">
        {mine.error ? (
          <ErrorNote error={mine.error} retry={() => mine.refetch()} />
        ) : (
          mine.data && (
            <div className="panel p-5">
              <p>{t("screen.gone")}</p>
              <a className="btn mt-4" href={at("/")}>
                {t("console.window.home")}
              </a>
            </div>
          )
        )}
      </div>
    );
  }
  return (
    <main className="dock fixed inset-0 flex flex-col">
      <div className="flex min-h-10 flex-none flex-wrap items-center gap-x-3 gap-y-1 border-b border-line py-1 pr-3 pl-3">
        <Monitor size={16} className="flex-none text-ink-2" />
        <h1 className="min-w-0 truncate text-[14px]">{screen.device}</h1>
        <span className="min-w-0 flex-1 truncate text-ink-2">{[t("screen.menu"), screen.account].filter(Boolean).join(", ")}</span>
        {state !== "ended" && (
          <>
            <Toggle checked={fit} onChange={setFit} label={t("screen.fit")} />
            <button type="button" className="btn btn-sm" disabled={state !== "on"} aria-label={t("screen.keys.label")} title={t("screen.keys.label")} onClick={() => rfb.current?.sendCtrlAltDel()}>
              {t("screen.keys")}
            </button>
            <button type="button" className="btn btn-sm" onClick={finish}>
              {t("screen.end")}
            </button>
          </>
        )}
      </div>
      <div className="relative min-h-0 flex-1 bg-black">
        {/* noVNC draws its canvas into this box and scales it to the box when asked. */}
        <div ref={box} className="absolute inset-0" data-screen={state} />
        {state === "connecting" && (
          <div className="absolute inset-0 grid place-items-center p-4 text-[#d4d4d4]" role="status">
            <span className="inline-flex items-center gap-2.5">
              <span className="dot dot-info dot-wait" />
              {t("screen.connecting", { name: screen.device })}
            </span>
          </div>
        )}
        {state === "ended" && (
          <div className="absolute inset-0 grid place-items-center p-4">
            <div className="panel max-w-[480px] p-5" role="status">
              <p>{t(`screen.end.${why}`)}</p>
              <button type="button" className="btn mt-4" onClick={back}>
                {t("screen.back")}
              </button>
            </div>
          </div>
        )}
      </div>
    </main>
  );
}
