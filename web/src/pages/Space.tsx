// Finding a place for new devices: what comes at the left, and the racks that take it at the right, the
// best first, each with the units drawn and what is left of its limits. What was asked is in the
// address, so it can be sent to someone. From a rack the units are reserved, the devices added, or the
// work planned.
import { keepPreviousData, useQuery } from "@tanstack/react-query";
import { ClipboardList, Plus } from "lucide-react";
import { useCallback, useEffect, useRef, useState } from "react";
import { Link, useSearchParams } from "react-router";
import { api, call, type S } from "../api/client";
import { Empty, ErrorNote, PageHead, Under } from "../components/Bits";
import { Segmented, useDebounced } from "../components/Fields";
import { can } from "../components/Header";
import { MoreRow } from "../components/Pager";
import { useT } from "../i18n";
import { useRoom } from "../lib/fit";
import { useWindow } from "../lib/match";
import { within } from "../lib/beside";
import type { Found, Wish } from "../lib/reserve";
import { addressOf, askedOf, queryOf, reasonsShown, whyText, type Asked } from "../lib/space";
import { useRooms } from "./rack/AddRacks";
import { FoundRack, unitOf } from "./space/FoundRack";
import { LevelsKey } from "./space/Levels";
import { Take, type Taking } from "./space/Take";
import { useAskedDevices, WishForm } from "./space/WishForm";

// How many racks are drawn at first, and how many more with each press.
const PAGE = 12;
// In a number of columns that twelve divide into, so that a page of them has no hole at its end.
const columns = "@min-[640px]:grid-cols-2 @min-[1000px]:grid-cols-3 @min-[1320px]:grid-cols-4 @min-[2000px]:grid-cols-6";

// useAsked is what was asked, as the fields have it, and settled a moment later as the server is asked
// and the address has it. A link to another question, or the back button, sets the fields.
function useAsked(): [Asked, Asked, (v: Partial<Asked>) => void] {
  const [params, setParams] = useSearchParams();
  const here = params.toString();
  const [f, setF] = useState(() => askedOf(params));
  const settled = useDebounced(f, 300);
  const wrote = useRef(here);
  useEffect(() => {
    if (here === wrote.current) return;
    wrote.current = here;
    setF(askedOf(params));
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [here]);
  useEffect(() => {
    const next = addressOf(settled).toString();
    if (next === wrote.current) return;
    wrote.current = next;
    setParams(next, { replace: true });
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [settled]);
  const set = useCallback((v: Partial<Asked>) => setF((x) => ({ ...x, ...v })), []);
  return [f, settled, set];
}

export default function Space({ me }: { me: S["Me"] }) {
  const { t } = useT();
  const operator = can(me, "operator");
  const [f, asked, set] = useAsked();
  const [limit, setLimit] = useState(PAGE);
  const [taking, setTaking] = useState<Taking | null>(null);
  const rooms = useRooms(true);
  const devices = useAskedDevices(asked.devices);
  const query = queryOf(asked, limit);
  // Another question starts from the first racks again.
  const key = addressOf(asked).toString();
  useEffect(() => setLimit(PAGE), [key]);
  const q = useQuery({ queryKey: ["space", query], queryFn: () => call(api.GET("/space", { params: { query } })), placeholderData: keepPreviousData });
  const a = q.data;
  const picked = asked.devices.length > 0;
  return (
    <>
      <PageHead
        title={
          <Under to="/racks" of={t("racks.title")}>
            {t("space.title")}
          </Under>
        }
      />
      <div className="panel grid overflow-clip lg:grid-cols-[320px_minmax(0,1fr)]">
        <div className="border-b border-line lg:border-r lg:border-b-0">
          {/* It stays beside a long list of racks, where a change of it is seen at once. */}
          <div ref={within} className="lg:sticky">
            <WishForm asked={f} set={set} wish={a?.wish} devices={devices} rooms={rooms} />
          </div>
        </div>
        <div className={`min-w-0 transition-opacity ${q.isPlaceholderData ? "opacity-60" : ""}`} data-answer={a && !q.isPlaceholderData ? key || "1" : undefined}>
          {q.error && !a ? (
            <div className="p-4 sm:p-5">
              <ErrorNote error={q.error} retry={() => q.refetch()} />
            </div>
          ) : a ? (
            <Answer key={key} a={a} picked={picked} operator={operator} onTake={setTaking} onSpread={() => set({ spread: true })} onMore={() => setLimit((n) => n + 2 * PAGE)} />
          ) : (
            <Waiting />
          )}
        </div>
      </div>
      {taking && a && <Take taking={taking} wish={a.wish} devices={picked ? devices : undefined} onClose={() => setTaking(null)} />}
    </>
  );
}

function Answer({ a, picked, operator, onTake, onSpread, onMore }: { a: S["SpaceAnswer"]; picked: boolean; operator: boolean; onTake: (v: Taking) => void; onSpread: () => void; onMore: () => void }) {
  const { t } = useT();
  const { racks, wish, spread } = a;
  // The racks that do not take them are a choice beside those that do: under them they were four screens down.
  const [no, setNo] = useState(false);
  // As many as the window has room for, and the others when they are asked for. Racks that take the devices together are all
  // of the answer.
  const { body, room } = useRoom();
  const [all, setAll] = useState(false);
  const shown = spread || all ? racks : racks.slice(0, room.whole);
  // Two rows of them go into the window.
  const uh = useWindow(({ h }) => Math.max(4, Math.min(unitOf(racks), Math.floor(((h - 330) / 2 - 96) / Math.max(20, ...racks.map((r) => r.height_u))))));
  const tall = Math.max(0, ...racks.map((r) => r.height_u)) * uh + 2;
  const refused = a.reasons.reduce((n, r) => n + r.racks, 0);
  if (!a.total && !refused && !racks.length)
    return (
      <Empty
        of="racks"
        title={t("space.no_racks")}
        action={
          <Link to="/plan" className="btn btn-primary">
            {t("racks.to_plan")}
          </Link>
        }
      />
    );
  const placed = racks.reduce((n, r) => n + r.devices, 0);
  const most = a.refused.reduce<S["SpaceNo"] | undefined>((x, r) => (r.takes > (x?.takes ?? 0) ? r : x), undefined);
  const say = racks.length === 0 ? t("space.takes.none") : spread ? (racks.length === 1 ? t("space.spread.one", { n: placed }) : t("space.spread.takes", { n: placed, racks: racks.length })) : t("space.takes", { n: a.total });
  // Of devices that go into racks together, the whole is taken; else each rack has its own.
  const acts = (of: Found[], first: boolean) =>
    operator && (
      <>
        <button className={`btn ${first ? "btn-primary" : ""}`} onClick={() => onTake({ racks: of, as: "reserve" })}>
          {t("space.act.reserve")}
        </button>
        <button className="btn" onClick={() => onTake({ racks: of, as: picked ? "put" : "add" })}>
          <Plus size={14} /> {t(picked ? "space.act.put" : "space.act.add")}
        </button>
        <button className="btn" onClick={() => onTake({ racks: of, as: "work" })}>
          <ClipboardList size={14} /> {t("space.act.work")}
        </button>
      </>
    );
  return (
    <div className="flex flex-col">
      <div className="flex flex-wrap items-center gap-x-6 gap-y-2 border-b border-line px-4 py-3 sm:px-5">
        {racks.length > 0 && refused > 0 ? (
          <>
            <h2 className="sr-only" aria-live="polite">{say}</h2>
            <Segmented value={no ? "no" : "yes"} onChange={(v) => setNo(v === "no")} label={t("space.title")} options={[{ value: "yes", label: say }, { value: "no", label: t("space.no", { n: refused }) }]} />
          </>
        ) : (
          <h2 aria-live="polite">{say}</h2>
        )}
        {a.missing > 0 && racks.length > 0 && <span className="text-warn">{t("space.spread.missing", { n: a.missing })}</span>}
        {racks.length > 0 && !no && (
          <span className="sm:ml-auto">
            <LevelsKey fails={racks.some((r) => r.feeds.length > 0)} />
          </span>
        )}
        {spread && racks.length > 0 && !no && <div className="flex basis-full flex-wrap gap-2.5 pb-1">{acts(racks, true)}</div>}
      </div>
      {racks.length === 0 && (
        <div className="flex flex-col items-start gap-3 px-4 py-4 sm:px-5">
          <p className="text-ink-2">{most ? t("space.takes.none.hint", { rack: most.rack_name, n: most.takes }) : t("space.takes.none.at_all")}</p>
          {!spread && wish.count > 1 && most && (
            <button className="btn btn-primary" onClick={onSpread}>
              {t("space.spread.try")}
            </button>
          )}
        </div>
      )}
      {racks.length > 0 && !no && (
        // Lines between the racks and none at the edges: each cell draws its right and its lower one, and the
        // region cuts off those that lie on its edge.
        <div className="@container overflow-hidden">
          <div ref={body} className={`-mr-px -mb-px grid ${columns} [&>*]:border-r [&>*]:border-b [&>*]:border-line`}>
            {shown.map((r, i) => (
              <FoundRack key={r.rack_id} found={r} wish={wish} uh={uh} tall={tall} first={i === 0} spread={spread}>
                {!spread && acts([r], i === 0)}
              </FoundRack>
            ))}
          </div>
        </div>
      )}
      {!spread && !no && a.total > shown.length && (
        <div className="border-t border-line">
          <MoreRow onClick={shown.length < racks.length ? () => setAll(true) : onMore}>{t("space.more")}</MoreRow>
        </div>
      )}
      {a.refused.length > 0 && (no || racks.length === 0) && <Refused a={a} n={refused} wish={wish} />}
    </div>
  );
}

// Refused are the racks that do not take them, those that are nearest to it first, each with what is
// missing in numbers.
function Refused({ a, n, wish }: { a: S["SpaceAnswer"]; n: number; wish: Wish }) {
  const { t, locale } = useT();
  return (
    <section className="border-t border-line" aria-label={t("space.no.title")}>
      <div className="flex flex-wrap items-baseline gap-x-6 gap-y-1 px-4 pt-4 pb-2 sm:px-5">
        <h2>{t("space.no", { n })}</h2>
        <span className="flex flex-wrap gap-x-4 gap-y-1 text-ink-2">
          {a.reasons.map((r) => (
            <span key={r.code}>
              {t(`space.reason.${r.code}`)} <span className="tabular-nums">{r.racks}</span>
            </span>
          ))}
        </span>
      </div>
      <div className="overflow-x-auto">
        <table className="table [&_td:first-child]:pl-4 sm:[&_td:first-child]:pl-5 [&_td:last-child]:pr-4 sm:[&_td:last-child]:pr-5">
          <tbody>
            {a.refused.map((r) => (
              <tr key={r.rack_id}>
                <td className="w-[1%] whitespace-nowrap">
                  <Link to={`/racks/${r.rack_id}`} className="mono font-medium hover:underline">
                    {r.rack_name}
                  </Link>
                </td>
                <td className="hidden w-[1%] whitespace-nowrap text-ink-3 md:table-cell">{r.room_name}</td>
                <td className="py-2 whitespace-normal">
                  {reasonsShown(r.reasons).map((x, i) => (
                    <span key={i} className="mr-5 inline-block">
                      <span className="text-ink">{t(`space.reason.${x.code}`)}</span> <span className="text-ink-2">{whyText(t, locale, x)}</span>
                    </span>
                  ))}
                </td>
                {wish.count > 1 && <td className="num whitespace-nowrap text-ink-2">{r.takes > 0 ? t("space.no.takes", { n: r.takes }) : t("space.no.takes.none")}</td>}
              </tr>
            ))}
          </tbody>
        </table>
      </div>
      {n > a.refused.length && <p className="px-4 py-3 text-ink-3 sm:px-5">{t("space.no.more", { n: n - a.refused.length })}</p>}
    </section>
  );
}

// Waiting stands where the racks will be, as high as they are.
function Waiting() {
  return (
    <div aria-hidden="true" className="@container">
      <div className="border-b border-line px-4 py-3 sm:px-5">
        <span className="skeleton block h-5 w-48" />
      </div>
      <div className={`grid ${columns}`}>
        {[0, 1, 2, 3].map((i) => (
          <div key={i} className="p-4 sm:p-5">
            <span className="skeleton block h-5 w-32" />
            <span className="skeleton mt-4 block h-[254px] w-[112px]" />
          </div>
        ))}
      </div>
    </div>
  );
}
