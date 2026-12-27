// Addresses: the networks of the address plan with how full each is, and one network's
// addresses with who has each. "Who has it" is worked out by the server from devices' host and
// BMC addresses, what collection saw on interfaces, and reservations made here; an address two
// things claim is a conflict and is red.
import { keepPreviousData, useQuery, useQueryClient } from "@tanstack/react-query";
import { Pencil, Plus, Radar, Trash2, X } from "lucide-react";
import { Fragment, useEffect, useMemo, useState, type ReactNode } from "react";
import { Link, useParams } from "react-router";
import { ask } from "../api/ask";
import { api, call, ifMatch, type S } from "../api/client";
import { AddressMap, AddressStrip } from "../components/AddressMap";
import { Empty, ErrorNote, PageHead, lost, Under } from "../components/Bits";
import { Pager } from "../components/Pager";
import { useFew } from "../components/Few";
import { SkButton, SkText, Sk, SkeletonRows, useArrive } from "../components/Skeleton";
import { DevicePicker } from "../components/DevicePicker";
import { EditSheet, FormSection, useSave } from "../components/EditSheet";
import { Combo, Field, SearchField } from "../components/Fields";
import { can } from "../components/Header";
import { ListBox, ListFoot } from "../components/ListBox";
import { Confirm, useToast } from "../components/Layer";
import { useT } from "../i18n";
import { useAdding } from "../lib/adding";
import { MAPPED } from "../lib/addressmap";
import { inNetwork } from "../lib/ip";
import { useListQuery } from "../lib/listquery";
import { useMatch } from "../lib/match";
import { idOf, notThere, pastEnd } from "../lib/route";
import { useNavigateHere } from "../components/Leave";
import { everywhere, mayAt, noneFor } from "../lib/where";
import { Tabs } from "../components/Tabs";

export default function Addresses({ me, outside }: { me: S["Me"]; outside?: boolean }) {
  const { prefix } = useParams();
  return prefix ? <PrefixPage key={prefix} id={idOf(prefix)} me={me} /> : <PrefixList me={me} outside={outside} />;
}

// A network bigger than this is counted as "many": a /64 has more addresses than a page can
// write, and the server caps its size.
const HUGE = 2 ** 52;

// How many addresses a network's table shows at once: a /16 of a large site has tens of thousands.
const PAGE = 100;

// Use is a network's fill: a bar and "used / size". Nearly full is amber, since that is when
// someone has to plan the next network.
export function Use({ used, size, wide }: { used: number; size: number; wide?: boolean }) {
  const huge = size >= HUGE;
  const share = huge ? 0 : used / Math.max(1, size);
  return (
    <span className="flex items-center gap-3">
      {/* data-drawing: a picture of a share, its parts where the numbers put them (the layout
          checks in test/ui leave such pictures out). */}
      <span data-drawing aria-hidden="true" className={`track block h-2.5 ${wide ? "w-[96px] sm:w-[180px]" : "w-[64px] sm:w-[96px]"}`}>
        {used > 0 && !huge && <span className="block h-full" style={{ width: `${Math.max(2, 100 * share)}%`, background: share >= 0.9 ? "var(--warn-dot)" : "var(--load)" }} />}
      </span>
      <UseText used={used} size={size} />
    </span>
  );
}

// UseText is the fill in numbers: "used / size".
function UseText({ used, size }: { used: number; size: number }) {
  const { t } = useT();
  const huge = size >= HUGE;
  const full = !huge && used / Math.max(1, size) >= 0.9;
  return <span className={`whitespace-nowrap ${full ? "text-warn" : "text-ink-2"}`}>{huge ? t("ip.used_of_many", { used }) : `${used} / ${size.toLocaleString("en-US")}`}</span>;
}

function PrefixList({ me, outside: onOutside }: { me: S["Me"]; outside?: boolean }) {
  const { t } = useT();
  // Where it goes once a save or delete is answered: nowhere if the person left meanwhile.
  const nav = useNavigateHere();
  const [adding, setAdding] = useState(false);
  const list = useQuery(ask.networks());
  // Reservations that no network shows: an address set aside in a network that was never recorded,
  // or is deleted now, would be seen and freed nowhere.
  const outside = useQuery(ask.outside());
  const loose = outside.data?.items ?? [];
  const items = list.data?.items ?? [];
  const { q, text, setText } = useListQuery();
  const shown = useMemo(() => items.filter((p) => holds(p, q)), [items, q]);
  // A network is of a site.
  const operator = everywhere(me, "operator") || me.where.sites.some((x) => x.role === "operator");
  useAdding(() => setAdding(true), operator);
  const used = items.reduce((n, p) => n + p.used, 0);
  const clashes = items.reduce((n, p) => n + p.conflicts, 0);
  // The networks fade in where the skeleton stood, the first time they come.
  const arrive = useArrive(!!list.data);

  return (
    <>
      <PageHead
        title={t("ip.title")}
        facts={
          // Waiting, a block holds the line of facts, so the head is as tall and the list stays put;
          // not when the list could not be read, which is said under it and waits for nothing.
          !list.data ? (
            !list.error && <SkText w={120} />
          ) : (
            <>
              <span>{t("ip.count", { n: items.length })}</span>
              {items.length > 0 && <span>{t("ip.used_total", { n: used })}</span>}
              {clashes > 0 && <Clashes n={clashes} />}
            </>
          )
        }
        actions={
          // One primary button on a screen: with no network yet, the empty list's own is the one.
          operator &&
          !(list.data && items.length === 0) && (
            <button className="btn btn-primary" onClick={() => setAdding(true)}>
              <Plus size={14} /> {t("ip.add")}
            </button>
          )
        }
      />
      {/* Reservations of no network are few and seldom there: a tab of their own when they are. Under the networks nobody saw them. */}
      {(loose.length > 0 || onOutside) && (
        <Tabs
          label={t("ip.title")}
          items={[
            { to: "/ip", end: true, label: t("ip.tab.networks"), badge: <span className="text-xs text-ink-3">{items.length}</span> },
            { to: "/ip/outside", label: t("ip.tab.outside"), badge: <span className="text-xs text-ink-3">{loose.length}</span> },
          ]}
        />
      )}
      {onOutside ? (
        loose.length > 0 ? <Loose items={loose} operator={can(me, "operator")} /> : outside.data && <div className="panel"><Empty of="addresses" title={t("ip.outside.none")} /></div>
      ) : (
      <>
      {/* Not on an empty plan, where there is nothing to look for; waiting, its place is kept. */}
      {!(list.data && items.length === 0) && !(list.error && !list.data) && (
        <div className="mb-3 flex">
          <SearchField label={t("ip.search_networks")} text={text} setText={setText} />
        </div>
      )}
      {list.error && !list.data ? (
        <ErrorNote error={list.error} retry={() => list.refetch()} />
      ) : (
        <div className="panel overflow-clip">
          <ListBox>
            <table className="table">
              <thead>
                <tr>
                  <th>{t("ip.col.network")}</th>
                  <th className="hidden sm:table-cell">{t("ip.col.name")}</th>
                  <th className="hidden md:table-cell">{t("ip.col.vlan")}</th>
                  <th className="hidden lg:table-cell">{t("ip.col.site")}</th>
                  <th className="hidden w-[34%] md:table-cell">{t("ip.col.map")}</th>
                  <th className="num w-[1%]">{t("ip.col.use")}</th>
                </tr>
              </thead>
              <tbody className={arrive}>
                {!list.data && <SkeletonRows rows={6} cols={["", "hidden sm:table-cell", "hidden md:table-cell", "hidden lg:table-cell", "hidden md:table-cell", { w: 70 }]} />}
                {shown.map((p) => (
                  <tr key={p.id} className="cursor-default" onClick={() => nav(`/ip/${p.id}`)}>
                    <td>
                      <Link to={`/ip/${p.id}`} className="mono font-medium hover:underline" onClick={(e) => e.stopPropagation()}>
                        {p.cidr}
                      </Link>
                      {p.conflicts > 0 && (
                        <span className="ml-3 text-[12px]">
                          <Clashes n={p.conflicts} row />
                        </span>
                      )}
                    </td>
                    <td className="hidden max-w-[280px] truncate sm:table-cell">{p.name}</td>
                    <td className="hidden whitespace-nowrap text-ink-2 md:table-cell">
                      {p.vlan ?? ""}
                      {p.vlan_name && <span className={`text-ink-3 ${p.vlan != null ? "ml-2" : ""}`}>{p.vlan_name}</span>}
                    </td>
                    <td className="hidden text-ink-2 lg:table-cell">{p.site_name}</td>
                    <td className="hidden md:table-cell">
                      <AddressStrip prefix={p} />
                    </td>
                    {/* How many are left is what one comes to this list for. */}
                    <td className="num whitespace-nowrap tabular-nums">
                      <UseText used={p.used} size={p.size} />
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
            {list.data && items.length === 0 && (
              <Empty
                of="addresses"
                title={t(noneFor(me, "ip.none"))}
                action={
                  operator && (
                    <button className="btn btn-primary" onClick={() => setAdding(true)}>
                      <Plus size={14} /> {t("ip.add")}
                    </button>
                  )
                }
              />
            )}
            {items.length > 0 && shown.length === 0 && <Empty of="search" title={t("ip.none_match")} />}
          </ListBox>
        </div>
      )}
      </>
      )}
      {adding && <PrefixForm onClose={() => setAdding(false)} onSaved={(id) => nav(`/ip/${id}`)} />}
    </>
  );
}

// holds tells whether a network answers a search: by its own address, name, VLAN or site, or
// because the address that was typed is in it.
function holds(p: S["Prefix"], q: string): boolean {
  const s = q.trim().toLowerCase();
  if (!s || inNetwork(p.cidr, s)) return true;
  return [p.cidr, p.name, p.vlan_name, p.site_name, p.vlan == null ? "" : String(p.vlan)].some((x) => x?.toLowerCase().includes(s));
}

// Clashes says how many addresses more than one thing claims, in red as everywhere.
// In a row of the list, a phone has room for the number only.
function Clashes({ n, row }: { n: number; row?: boolean }) {
  const { t } = useT();
  return (
    <span className="inline-flex items-center gap-2 whitespace-nowrap text-bad" title={row ? t("ip.conflicts", { n }) : undefined}>
      <span className="dot dot-bad" />
      {row && <span className="sm:hidden">{n}</span>}
      <span className={row ? "max-sm:hidden" : ""}>{t("ip.conflicts", { n })}</span>
    </span>
  );
}

// How many of them are shown at first.
const OUTSIDE = 100;

// Loose is the reservations in no recorded network, under the networks.
function Loose({ items, operator }: { items: S["IPReservation"][]; operator: boolean }) {
  const { t } = useT();
  const [editing, setEditing] = useState<S["IPReservation"] | null>(null);
  const [freeing, setFreeing] = useState<S["IPReservation"] | null>(null);
  const { shown, more } = useFew(items, OUTSIDE);
  return (
    <>
      <section className="panel overflow-hidden" aria-label={t("ip.tab.outside")}>
        <div className="overflow-x-auto">
          <table className="table">
            <AddressHead operator={operator} />
            <tbody>
              {shown.map((r) => (
                <tr key={r.id}>
                  <td className="mono">{r.address}</td>
                  <td className="max-sm:!whitespace-normal">
                    <span className="flex py-1.5">
                      <UseOf use={{ kind: "reserved", device_id: r.device_id ?? 0, device_name: r.device_name ?? "", interface: "", name: r.name ?? "" }} />
                    </span>
                  </td>
                  {operator && <RowTools reservation={r} onEdit={setEditing} onFree={setFreeing} />}
                </tr>
              ))}
            </tbody>
          </table>
        </div>
        {more}
      </section>
      {editing && <ReserveForm key={editing.id} reservation={editing} onClose={() => setEditing(null)} />}
      {freeing && <Freeing reservation={freeing} onClose={() => setFreeing(null)} />}
    </>
  );
}

// RowTools is the end of a reserved address's row: change the reservation, or free the address.
function RowTools({ reservation: r, onEdit, onFree }: { reservation?: S["IPReservation"]; onEdit: (r: S["IPReservation"]) => void; onFree: (r: S["IPReservation"]) => void }) {
  const { t } = useT();
  return (
    <td className="text-right">
      {r && (
        <span className="inline-flex">
          <button className="btn btn-quiet btn-sm btn-icon" onClick={() => onEdit(r)} aria-label={t("ip.reserve.edit", { address: r.address })} title={t("ip.reserve.edit", { address: r.address })}>
            <Pencil size={14} />
          </button>
          <button className="btn btn-quiet btn-sm btn-icon" onClick={() => onFree(r)} aria-label={t("ip.free", { address: r.address })} title={t("ip.free", { address: r.address })}>
            <Trash2 size={14} />
          </button>
        </span>
      )}
    </td>
  );
}

// refetchPlan has everything that shows addresses ask again after a reservation changed.
function useRefetchPlan() {
  const qc = useQueryClient();
  return () => {
    for (const key of ["reservations", "addresses", "prefixes"]) qc.invalidateQueries({ queryKey: [key] });
  };
}

// Freeing asks before a reservation goes.
function Freeing({ reservation: r, onClose }: { reservation: S["IPReservation"]; onClose: () => void }) {
  const { t } = useT();
  const toast = useToast();
  const refetch = useRefetchPlan();
  return (
    <Confirm
      title={t("ip.free.title", { address: r.address })}
      body={t("ip.free.body")}
      action={t("ip.free.action")}
      onClose={onClose}
      onConfirm={async () => {
        await call(api.DELETE("/reservations/{id}", { params: { path: { id: r.id } }, headers: ifMatch(r.version) }));
        toast(t("ip.freed", { address: r.address }));
        refetch();
      }}
    />
  );
}

function PrefixPage({ id, me }: { id: number; me: S["Me"] }) {
  const { t } = useT();
  // Where it goes once a save or delete is answered: nowhere if the person left meanwhile.
  const nav = useNavigateHere();
  const [editing, setEditing] = useState(false);
  // The address a reservation is being made for: empty is the first free one.
  const [reserving, setReserving] = useState<string | null>(null);
  const [changing, setChanging] = useState<S["IPReservation"] | null>(null);
  const [freeing, setFreeing] = useState<S["IPReservation"] | null>(null);
  const operator = can(me, "operator");
  const { params, q, text, setText, offset, update, clear } = useListQuery();
  const onlyClashes = params.get("conflicts") === "1";
  // An address and who has it take a third of a wide window: the list goes on beside itself there.
  const [wide, widest] = [useMatch("(min-width: 1700px)"), useMatch("(min-width: 2400px)")];
  const query = { q: q || undefined, conflicts: onlyClashes || undefined, limit: PAGE, offset };
  const res = useQuery({
    queryKey: ["addresses", id, query],
    queryFn: () => call(api.GET("/prefixes/{id}/addresses", { params: { path: { id }, query } })),
    enabled: id > 0,
    placeholderData: keepPreviousData,
  });
  // An offset past the end goes to the last page, as on the device list.
  const past = res.data && !res.isPlaceholderData ? pastEnd(offset, PAGE, res.data.total) : null;
  useEffect(() => {
    if (past !== null) update({ offset: past }, true);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [past]);
  // Reservations by address, so that a reserved row can be changed or freed from here.
  const reservations = useQuery({ queryKey: ["reservations"], queryFn: () => call(api.GET("/reservations")) });
  const byAddress = useMemo(() => new Map((reservations.data?.items ?? []).map((r) => [r.address, r])), [reservations.data]);
  // A small network's addresses all at once, for its map: the list under it shows a page of them.
  const size = res.data?.prefix.size ?? 0;
  const whole = useQuery({
    queryKey: ["addresses", id, "map"],
    queryFn: () => call(api.GET("/prefixes/{id}/addresses", { params: { path: { id }, query: { limit: MAPPED } } })),
    enabled: size > 0 && size <= MAPPED,
    placeholderData: keepPreviousData,
  });
  // The addresses fade in where the skeleton stood, the first time they come.
  const arrive = useArrive(!!res.data);

  // An address whose id is not one (/ip/abc) is a network that is not there.
  if (!(id > 0) || lost(res)) {
    return (
      <>
        <PageHead title={<Under to="/ip" of={t("ip.title")} />} />
        <ErrorNote error={id > 0 ? res.error : notThere} retry={id > 0 ? () => res.refetch() : undefined} />
      </>
    );
  }
  const d = res.data;
  // Waiting: the head with blocks for the network and its facts, the buttons an operator will
  // have, and the table's rows, so the page stands as it will and does not move when it comes.
  if (!d) {
    return (
      <>
        <PageHead
          title={<Under to="/ip" of={t("ip.title")} waiting />}
          facts={<SkText w={280} />}
          actions={
            // Icons only on a phone, as the two buttons are there.
            operator && (
              <>
                <SkButton w={64} className="max-sm:w-[30px]!" />
                <SkButton w={136} className="max-sm:w-[30px]!" />
              </>
            )
          }
        />
        {/* The search field's place, so the table stands where it will. */}
        <Sk h={34} className="mb-3 w-full sm:w-[300px]" />
        <div className="panel overflow-clip">
          <ListBox>
            <table className="table">
              <AddressHead operator={operator} />
              <tbody>
                <SkeletonRows rows={10} cols={operator ? [{ w: 96 }, "", { w: 0 }] : [{ w: 96 }, ""]} />
              </tbody>
            </table>
          </ListBox>
        </div>
      </>
    );
  }
  const p = d.prefix;
  const items = d.items;
  const filtered = !!q || onlyClashes;
  const empty = items.length === 0 && !filtered;
  // Down the first column and then the next, as a directory is read. A short list stays in one.
  const columns = items.length <= 12 ? 1 : widest ? 3 : wide ? 2 : 1;
  const deep = Math.ceil(items.length / columns);
  const longest = Math.max(12, ...items.map((a) => a.address.length));

  return (
    <>
      <PageHead
        title={
          <Under to="/ip" of={t("ip.title")}>
            <span className="font-mono text-[20px] tracking-normal">{p.cidr}</span>
          </Under>
        }
        facts={
          <>
            {p.name && <span className="text-ink">{p.name}</span>}
            {(p.vlan != null || p.vlan_name) && (
              <span>
                {t("ip.col.vlan")} {p.vlan ?? ""} {p.vlan_name}
              </span>
            )}
            {p.site_name && <span>{p.site_name}</span>}
            <Use used={p.used} size={p.size} wide />
            {d.conflicts > 0 && <Clashes n={d.conflicts} />}
          </>
        }
        actions={
          operator && (
            <>
              {/* On a phone the two buttons keep only their icons, so the facts beside them have room. */}
              {mayAt(me, "operator", p) && (
                <button className="btn btn-icon-phone" onClick={() => setEditing(true)} aria-label={t("ip.edit")} title={t("ip.edit")}>
                  <Pencil size={14} className="sm:hidden" />
                  <span className="max-sm:hidden">{t("ip.edit")}</span>
                </button>
              )}
              {/* What answers in this network, for one small enough to be looked at whole. */}
              {can(me, "admin") && p.size <= 4096 && (
                <Link to={`/devices/find?targets=${encodeURIComponent(p.cidr)}`} className="btn btn-icon-phone" aria-label={t("find.title")} title={t("find.title")}>
                  <Radar size={14} /> <span className="max-sm:hidden">{t("find.title")}</span>
                </Link>
              )}
              {/* With no address in use yet, the empty list's own button is the one. */}
              {!empty && (
                <button className="btn btn-primary btn-icon-phone" onClick={() => setReserving("")} aria-label={t("ip.reserve")} title={t("ip.reserve")}>
                  <Plus size={14} /> <span className="max-sm:hidden">{t("ip.reserve")}</span>
                </button>
              )}
            </>
          )
        }
      />
      <Wiring prefix={p} />
      {whole.data && (
        <AddressMap
          prefix={p}
          used={whole.data.items}
          onTake={operator ? setReserving : undefined}
          // One device has it: there. More, or something without a page: its row in the list.
          onOpen={(c) => {
            const ids = [...new Set(c.use!.uses.map((u) => u.device_id).filter(Boolean))];
            if (ids.length === 1) nav(`/devices/${ids[0]}`);
            else setText(c.address);
          }}
        />
      )}
      {!empty && (
        <div className="mb-3 flex flex-wrap items-center gap-2.5">
          <SearchField label={t("ip.search")} text={text} setText={setText} />
          {(d.conflicts > 0 || onlyClashes) && (
            <button className="btn" aria-pressed={onlyClashes} onClick={() => update({ conflicts: onlyClashes ? null : 1 })}>
              {t("ip.only_conflicts")}
            </button>
          )}
          {filtered && (
            <button className="btn btn-quiet" onClick={clear}>
              <X size={14} /> {t("devices.clear_filters")}
            </button>
          )}
        </div>
      )}
      <div className="panel overflow-clip">
        <ListBox>
          {/* One table for all columns: a row that is higher, as of an address two things claim, is so in all of
              them, and the columns are alike. */}
          <table className={`table ${columns > 1 ? "table-fixed" : ""}`}>
            {columns > 1 && (
              <colgroup>
                {Array.from({ length: columns }, (_, c) => (
                  <Fragment key={c}>
                    <col style={{ width: longest * 8 + 24 }} />
                    <col />
                    {operator && <col style={{ width: 84 }} />}
                  </Fragment>
                ))}
              </colgroup>
            )}
            <AddressHead operator={operator} columns={columns} />
            <tbody className={`${arrive} ${res.isPlaceholderData ? "opacity-60 transition-opacity" : ""}`}>
              {items.slice(0, deep).map((first, r) => (
                <tr key={first.address}>
                  {Array.from({ length: columns }, (_, c) => {
                    const a = items[c * deep + r];
                    const edge = c > 0 ? "border-l border-l-line" : "";
                    // The last column may be shorter than the others.
                    if (!a) return <td key={c} colSpan={operator ? 3 : 2} className={edge} />;
                    return (
                      <Fragment key={a.address}>
                        <td className={`mono ${edge} ${a.conflict ? "text-bad" : ""}`}>{a.address}</td>
                        {/* What an address is for goes on under itself on a phone: beside it are two buttons. */}
                        <td className="max-sm:!whitespace-normal">
                          <span className="flex flex-wrap items-center gap-x-4 gap-y-0.5 py-1.5">
                            {a.conflict && <span className="tag tag-bad">{t("ip.conflict")}</span>}
                            {(a.uses ?? []).map((u, i) => (
                              <UseOf key={i} use={u} />
                            ))}
                            {/* An address fixed by hand that the DHCP server may hand to another machine. */}
                            {a.dhcp && <span className="tag">{t("ip.in_dhcp")}</span>}
                          </span>
                        </td>
                        {operator && <RowTools reservation={byAddress.get(a.address)} onEdit={setChanging} onFree={setFreeing} />}
                      </Fragment>
                    );
                  })}
                </tr>
              ))}
            </tbody>
          </table>
          {items.length === 0 && filtered && past === null && <Empty of="search" title={t("ip.none_match_address")} />}
          {empty && past === null && (
            <Empty
              of="addresses"
              title={t("ip.empty")}
              action={
                operator && (
                  <button className="btn btn-primary" onClick={() => setReserving("")}>
                    <Plus size={14} /> {t("ip.reserve")}
                  </button>
                )
              }
            />
          )}
        </ListBox>
        {d.total > PAGE && (
          <ListFoot>
            <Pager offset={offset} limit={PAGE} total={d.total} onChange={(o) => update({ offset: o }, true)} />
          </ListFoot>
        )}
      </div>
      {editing && <PrefixForm prefix={p} onClose={() => setEditing(false)} onDeleted={() => nav("/ip")} />}
      {reserving !== null && <ReserveForm key={reserving} suggest={reserving || d.first_free} first={d.first_free} prefix={p} onClose={() => setReserving(null)} />}
      {changing && <ReserveForm key={changing.id} reservation={changing} prefix={p} onClose={() => setChanging(null)} />}
      {freeing && <Freeing reservation={freeing} onClose={() => setFreeing(null)} />}
    </>
  );
}

// Wiring is what a machine in the network is set up with: its gateway, resolvers and the range
// the DHCP server hands out. Nothing when none is on record.
function Wiring({ prefix: p }: { prefix: S["Prefix"] }) {
  const { t } = useT();
  const rows: [string, ReactNode][] = [];
  if (p.gateway) rows.push([t("ip.gateway"), p.gateway]);
  if (p.dns?.length) rows.push([t("ip.dns"), p.dns.join(", ")]);
  if (p.dhcp_start) rows.push([t("ip.dhcp"), `${p.dhcp_start} - ${p.dhcp_end}`]);
  if (!rows.length) return null;
  return (
    // On a phone the names are a column and the values another; from sm up they run in one line.
    <dl className="panel mb-4 grid grid-cols-[auto_minmax(0,1fr)] gap-x-4 gap-y-2.5 px-4 py-4 sm:flex sm:flex-wrap sm:gap-x-10 sm:px-5">
      {rows.map(([name, value]) => (
        <div key={name} className="contents sm:flex sm:items-baseline sm:gap-3">
          <dt className="whitespace-nowrap text-ink-3">{name}</dt>
          <dd className="mono">{value}</dd>
        </div>
      ))}
    </dl>
  );
}

// AddressHead is the headings of a network's table of addresses, the same waiting and filled.
function AddressHead({ operator, columns = 1 }: { operator: boolean; columns?: number }) {
  const { t } = useT();
  // In more than one the widths are given for all of them (colgroup).
  const least = columns > 1 ? "" : "w-[1%]";
  return (
    <thead>
      <tr>
        {Array.from({ length: columns }, (_, c) => (
          <Fragment key={c}>
            <th className={`${least} ${c > 0 ? "border-l border-l-line" : ""}`}>{t("ip.col.address")}</th>
            <th>{t("ip.col.used_by")}</th>
            {operator && <th className={least} />}
          </Fragment>
        ))}
      </tr>
    </thead>
  );
}


// UseOf is one thing that has an address: a device (linked) and how, or a reservation's name.
function UseOf({ use }: { use: S["AddressUser"] }) {
  const { t } = useT();
  const device: ReactNode = use.device_id ? (
    <Link to={`/devices/${use.device_id}`} className="font-medium hover:underline">
      {use.device_name}
    </Link>
  ) : null;
  const how =
    use.kind === "seen" ? t("ip.use.seen", { iface: use.interface || "?" }) : t(`ip.use.${use.kind}`);
  return (
    <span className="inline-flex flex-wrap items-baseline gap-x-1.5">
      {device}
      {use.kind === "reserved" && use.name && <span>{use.name}</span>}
      <span className="text-ink-3">{how}</span>
    </span>
  );
}

type PIn = S["PrefixInput"];
// prefixShape is what the network form holds of a network, or of a new one.
const prefixShape = (p?: S["Prefix"]): PIn => ({
  cidr: p?.cidr ?? "",
  name: p?.name ?? "",
  vlan: p?.vlan ?? null,
  vlan_name: p?.vlan_name ?? "",
  gateway: p?.gateway ?? "",
  dhcp_start: p?.dhcp_start ?? "",
  dhcp_end: p?.dhcp_end ?? "",
  dns: p?.dns ?? [],
  site_id: p?.site_id ?? null,
  description: p?.description ?? "",
});

// resolvers reads the DNS field: addresses apart by commas or spaces.
const resolvers = (text: string) => text.split(/[\s,]+/).filter(Boolean);

function PrefixForm({ prefix, onClose, onSaved, onDeleted }: { prefix?: S["Prefix"]; onClose: () => void; onSaved?: (id: number) => void; onDeleted?: () => void }) {
  const { t } = useT();
  const toast = useToast();
  const qc = useQueryClient();
  // As it was when this opened, whatever somebody else saves meanwhile: that is no change of this form.
  const [start] = useState(() => prefixShape(prefix));
  const [f, setF] = useState<PIn>(start);
  // The resolvers as they are typed: splitting them on every key took away the comma just typed.
  const [dns, setDns] = useState(() => (start.dns ?? []).join(", "));
  const [deleting, setDeleting] = useState(false);
  const sites = useQuery({ queryKey: ["sites"], queryFn: () => call(api.GET("/sites")) });
  const set = <K extends keyof PIn>(k: K, v: PIn[K]) => setF((x) => ({ ...x, [k]: v }));
  const state = useSave({
    version: prefix?.version,
    form: {
      start,
      value: f,
      set: (v) => {
        setF(v);
        setDns((v.dns ?? []).join(", "));
      },
      from: prefixShape,
    },
    run: (version, f) => {
      const body = { ...f, cidr: f.cidr.trim(), name: f.name?.trim(), vlan_name: f.vlan_name?.trim() };
      return prefix ? call(api.PUT("/prefixes/{id}", { params: { path: { id: prefix.id } }, body, headers: ifMatch(version) })) : call(api.POST("/prefixes", { body }));
    },
    done: (p) => {
      toast(prefix ? t("ip.saved") : t("ip.created"));
      qc.invalidateQueries({ queryKey: ["prefixes"] });
      qc.invalidateQueries({ queryKey: ["addresses"] });
      onClose();
      onSaved?.(p.id);
    },
    words: (field, code) => {
      if (field === "cidr") return code === "taken" ? t("ip.error.cidr_taken") : t("ip.error.cidr");
      if (field === "vlan") return t("ip.error.vlan");
      if (field === "gateway" || field === "dhcp_start" || field === "dhcp_end") {
        if (code === "outside") return t("ip.error.outside");
        if (code === "required") return t("ip.error.dhcp_half");
        // A range the wrong way round has two addresses that are right by themselves.
        if (field === "dhcp_end" && inNetwork(f.cidr, f.dhcp_end ?? "") !== null) return t("ip.error.dhcp_order");
        return t("ip.error.address");
      }
      if (field === "dns") return t("ip.error.dns");
      return undefined;
    },
  });
  const siteOptions = [{ value: null as number | null, label: t("ip.no_site") }, ...(sites.data?.items ?? []).map((s) => ({ value: s.id as number | null, label: s.name }))];
  return (
    <EditSheet
      title={prefix ? <span className="mono">{prefix.cidr}</span> : t("ip.add")}
      onClose={onClose}
      dirty={JSON.stringify(f) !== JSON.stringify(start)}
      state={state}
      canSave={f.cidr.trim().length >= 3}
      creating={!prefix}
      footerStart={
        prefix && (
          <button className="btn btn-quiet btn-danger" onClick={() => setDeleting(true)}>
            <Trash2 size={14} /> {t("action.delete")}
          </button>
        )
      }
    >
      <FormSection>
        <Field label={t("ip.col.network")} hint={t("ip.cidr.hint")} error={state.fe("cidr")}>
          {(id) => (
            <input id={id} className="field mono" autoFocus={!prefix} spellCheck={false} placeholder="10.0.0.0/24" value={f.cidr} onChange={(e) => set("cidr", e.target.value)} aria-invalid={!!state.fe("cidr")} />
          )}
        </Field>
        <Field label={t("ip.col.vlan")} error={state.fe("vlan")} optional>
          {(id) => (
            <input
              id={id}
              className="field mono"
              type="number"
              min={1}
              max={4094}
              value={f.vlan ?? ""}
              onChange={(e) => set("vlan", e.target.value === "" ? null : Number(e.target.value))}
              aria-invalid={!!state.fe("vlan")}
            />
          )}
        </Field>
        <Field label={t("ip.col.name")} optional>
          {(id) => <input id={id} className="field" placeholder={t("ip.name.placeholder")} value={f.name ?? ""} onChange={(e) => set("name", e.target.value)} />}
        </Field>
        <Field label={t("ip.vlan_name")} optional>
          {(id) => <input id={id} className="field" maxLength={100} value={f.vlan_name ?? ""} onChange={(e) => set("vlan_name", e.target.value)} />}
        </Field>
        <Field label={t("ip.col.site")} className="col-span-2">
          {(id) => <Combo id={id} value={f.site_id ?? null} onChange={(v) => set("site_id", v)} options={siteOptions} />}
        </Field>
        <Field label={t("device.description")} optional className="col-span-2">
          {(id) => <textarea id={id} className="field" rows={3} value={f.description ?? ""} onChange={(e) => set("description", e.target.value)} />}
        </Field>
      </FormSection>
      <FormSection title={t("ip.wiring")}>
        <Field label={t("ip.gateway")} error={state.fe("gateway")} optional className="col-span-2">
          {(id) => <input id={id} className="field mono" spellCheck={false} value={f.gateway ?? ""} onChange={(e) => set("gateway", e.target.value)} aria-invalid={!!state.fe("gateway")} />}
        </Field>
        <Field label={t("ip.dns")} error={state.fe("dns")} optional className="col-span-2">
          {(id) => (
            <input
              id={id}
              className="field mono"
              spellCheck={false}
              value={dns}
              onChange={(e) => {
                setDns(e.target.value);
                set("dns", resolvers(e.target.value));
              }}
              aria-invalid={!!state.fe("dns")}
            />
          )}
        </Field>
        <Field label={t("ip.dhcp_start")} hint={t("ip.dhcp.hint")} error={state.fe("dhcp_start")} optional>
          {(id) => <input id={id} className="field mono" spellCheck={false} value={f.dhcp_start ?? ""} onChange={(e) => set("dhcp_start", e.target.value)} aria-invalid={!!state.fe("dhcp_start")} />}
        </Field>
        <Field label={t("ip.dhcp_end")} error={state.fe("dhcp_end")} optional>
          {(id) => <input id={id} className="field mono" spellCheck={false} value={f.dhcp_end ?? ""} onChange={(e) => set("dhcp_end", e.target.value)} aria-invalid={!!state.fe("dhcp_end")} />}
        </Field>
      </FormSection>
      {deleting && prefix && (
        <Confirm
          title={t("ip.delete.title", { cidr: prefix.cidr })}
          body={t("ip.delete.body")}
          action={t("action.delete")}
          onClose={() => setDeleting(false)}
          onConfirm={async () => {
            await call(api.DELETE("/prefixes/{id}", { params: { path: { id: prefix.id } }, headers: ifMatch(prefix.version) }));
            toast(t("ip.deleted", { cidr: prefix.cidr }));
            qc.invalidateQueries({ queryKey: ["prefixes"] });
            onClose();
            onDeleted?.();
          }}
        />
      )}
    </EditSheet>
  );
}

type RIn = S["IPReservationInput"];
// reserveShape is what the reservation form holds of a reservation.
const reserveShape = (r: S["IPReservation"]): RIn => ({ address: r.address, name: r.name ?? "", description: r.description ?? "", device_id: r.device_id ?? null });

// ReserveForm sets an address aside, or changes what one is set aside for. From a network's page
// it keeps to that network: an address outside it would be saved and not be on the page.
// suggest is the address it opens with, the one pressed on the map or the first that is free, which
// first is.
function ReserveForm({ reservation, suggest = "", first, prefix, onClose }: { reservation?: S["IPReservation"]; suggest?: string; first?: string; prefix?: S["Prefix"]; onClose: () => void }) {
  const { t } = useT();
  const toast = useToast();
  const refetch = useRefetchPlan();
  // The address suggested when the form opened: a refetch that suggests another one (someone
  // took it) does not make the form look changed.
  const [start] = useState<RIn>(() => (reservation ? reserveShape(reservation) : { address: suggest, name: "", description: "", device_id: null }));
  const [f, setF] = useState<RIn>(start);
  const set = <K extends keyof RIn>(k: K, v: RIn[K]) => setF((x) => ({ ...x, [k]: v }));
  const state = useSave({
    version: reservation?.version,
    form: { start, value: f, set: setF, from: reserveShape },
    run: (version, f) => {
      const body = { ...f, address: f.address.trim(), name: f.name?.trim() };
      return reservation
        ? call(api.PUT("/reservations/{id}", { params: { path: { id: reservation.id } }, body, headers: ifMatch(version) }))
        : call(api.POST("/reservations", { body }));
    },
    done: (r) => {
      toast(reservation ? t("ip.reserve.saved") : t("ip.reserved", { address: r.address }));
      refetch();
      onClose();
    },
    words: (field, code) => {
      if (field === "address") return code === "taken" ? t("ip.error.address_taken") : t("ip.error.address");
      if (field === "device_id") return t("cables.error.device");
      return undefined;
    },
  });
  const outside = !!prefix && inNetwork(prefix.cidr, f.address) === false;
  const addressError = outside ? t("ip.error.not_in", { cidr: prefix.cidr }) : state.fe("address");
  return (
    <EditSheet
      title={reservation ? <span className="mono">{reservation.address}</span> : t("ip.reserve")}
      subtitle={prefix && <span className="mono">{prefix.cidr}</span>}
      onClose={onClose}
      dirty={JSON.stringify(f) !== JSON.stringify(start)}
      state={state}
      canSave={f.address.trim() !== "" && !outside}
      creating={!reservation}
      saveLabel={reservation ? undefined : t("ip.reserve.action")}
    >
      <FormSection>
        <Field label={t("ip.col.address")} hint={first && f.address === first && !reservation ? t(prefix?.dhcp_start ? "ip.address.first_free_dhcp" : "ip.address.first_free") : undefined} error={addressError}>
          {(id) => <input id={id} className="field mono" autoFocus={!reservation && !suggest} spellCheck={false} value={f.address} onChange={(e) => set("address", e.target.value)} aria-invalid={!!addressError} />}
        </Field>
        <Field label={t("ip.col.name")} optional>
          {(id) => <input id={id} className="field" autoFocus={!reservation && !!suggest} placeholder={t("ip.reserve.name.placeholder")} value={f.name ?? ""} onChange={(e) => set("name", e.target.value)} />}
        </Field>
        <Field label={t("ip.reserve.device")} hint={t("ip.reserve.device.hint")} optional className="col-span-2">
          {(id) => <DevicePicker id={id} value={f.device_id ?? null} onChange={(v) => set("device_id", v)} placeholder={t("ip.reserve.no_device")} clearable />}
        </Field>
        <Field label={t("device.description")} optional className="col-span-2">
          {(id) => <textarea id={id} className="field" rows={3} value={f.description ?? ""} onChange={(e) => set("description", e.target.value)} />}
        </Field>
      </FormSection>
    </EditSheet>
  );
}
