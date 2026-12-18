// Addresses: the networks of the address plan with how full each is, and one network's
// addresses with who has each. "Who has it" is worked out by the server from devices' host and
// BMC addresses, what collection saw on interfaces, and reservations made here; an address two
// things claim is a conflict and is red.
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { Pencil, Plus, Trash2 } from "lucide-react";
import { useMemo, useState, type ReactNode } from "react";
import { Link, useParams } from "react-router";
import { api, call, ifMatch, type S } from "../api/client";
import { Empty, ErrorNote, PageHead } from "../components/Bits";
import { SkButton, SkText, Sk, SkeletonRows, useArrive } from "../components/Skeleton";
import { DevicePicker } from "../components/DevicePicker";
import { EditSheet, FormSection, useSave } from "../components/EditSheet";
import { Combo, Field } from "../components/Fields";
import { can } from "../components/Header";
import { Confirm, useToast } from "../components/Layer";
import { useT } from "../i18n";
import { idOf, notThere } from "../lib/route";
import { useNavigateHere } from "../components/Leave";

export default function Addresses({ me }: { me: S["Me"] }) {
  const { prefix } = useParams();
  return prefix ? <PrefixPage key={prefix} id={idOf(prefix)} me={me} /> : <PrefixList me={me} />;
}

// A network bigger than this is counted as "many": a /64 has more addresses than a page can
// write, and the server caps its size.
const HUGE = 2 ** 52;

// Use is a network's fill: a bar and "used / size". Nearly full is amber, since that is when
// someone has to plan the next network.
export function Use({ used, size, wide }: { used: number; size: number; wide?: boolean }) {
  const { t } = useT();
  const huge = size >= HUGE;
  const share = huge ? 0 : used / Math.max(1, size);
  const full = share >= 0.9;
  return (
    <span className="flex items-center gap-3">
      {/* data-drawing: a picture of a share, its parts where the numbers put them (the layout
          checks in test/ui leave such pictures out). */}
      <span data-drawing className={`flex h-2 overflow-hidden rounded-xs bg-[var(--hover)] ${wide ? "w-[96px] sm:w-[180px]" : "w-[96px]"}`}>
        {used > 0 && !huge && (
          <span
            className={`h-full origin-left [animation:grow_500ms_ease-out] ${full ? "bg-[var(--warn-dot)]" : "bg-[var(--ink-2)]"}`}
            style={{ width: `${Math.max(2, 100 * share)}%` }}
          />
        )}
      </span>
      <span className={`mono whitespace-nowrap ${full ? "text-warn" : "text-ink-2"}`}>
        {huge ? t("ip.used_of_many", { used }) : `${used} / ${size.toLocaleString("en-US")}`}
      </span>
    </span>
  );
}

function PrefixList({ me }: { me: S["Me"] }) {
  const { t } = useT();
  // Where it goes once a save or delete is answered: nowhere if the person left meanwhile.
  const nav = useNavigateHere();
  const [adding, setAdding] = useState(false);
  const list = useQuery({ queryKey: ["prefixes"], queryFn: () => call(api.GET("/prefixes")) });
  const items = list.data?.items ?? [];
  const operator = can(me, "operator");
  const used = items.reduce((n, p) => n + p.used, 0);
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
            </>
          )
        }
        actions={
          // One primary button on a screen: with no network yet, the empty list's own is the one.
          operator &&
          !(list.data && items.length === 0) && (
            <button className="btn btn-primary" onClick={() => setAdding(true)}>
              <Plus size={15} /> {t("ip.add")}
            </button>
          )
        }
      />
      {list.error ? (
        <ErrorNote error={list.error} retry={() => list.refetch()} />
      ) : (
        <div className="panel overflow-hidden">
          <div className="overflow-x-auto">
            <table className="table">
              <thead>
                <tr>
                  <th>{t("ip.col.network")}</th>
                  <th className="hidden sm:table-cell">{t("ip.col.name")}</th>
                  <th className="num hidden md:table-cell">{t("ip.col.vlan")}</th>
                  <th className="hidden lg:table-cell">{t("ip.col.site")}</th>
                  <th className="w-[1%]">{t("ip.col.use")}</th>
                </tr>
              </thead>
              <tbody className={arrive}>
                {!list.data && <SkeletonRows rows={6} cols={["", "hidden sm:table-cell", "num hidden md:table-cell", "hidden lg:table-cell", { w: 170 }]} />}
                {items.map((p) => (
                  <tr key={p.id} className="cursor-default" onClick={() => nav(`/ip/${p.id}`)}>
                    <td>
                      <Link to={`/ip/${p.id}`} className="mono font-medium hover:underline" onClick={(e) => e.stopPropagation()}>
                        {p.cidr}
                      </Link>
                    </td>
                    <td className="hidden max-w-[280px] truncate sm:table-cell">{p.name}</td>
                    <td className="num mono hidden text-ink-2 md:table-cell">{p.vlan ?? ""}</td>
                    <td className="hidden text-ink-2 lg:table-cell">{p.site_name}</td>
                    <td>
                      <Use used={p.used} size={p.size} />
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
            {list.data && items.length === 0 && (
              <Empty
                title={t("ip.none")}
                action={
                  operator && (
                    <button className="btn btn-primary" onClick={() => setAdding(true)}>
                      <Plus size={15} /> {t("ip.add")}
                    </button>
                  )
                }
              />
            )}
          </div>
        </div>
      )}
      {adding && <PrefixForm onClose={() => setAdding(false)} onSaved={(id) => nav(`/ip/${id}`)} />}
    </>
  );
}

// v4 reads an IPv4 address as a number, or null for anything else.
function v4(text: string): number | null {
  const m = /^(\d{1,3})\.(\d{1,3})\.(\d{1,3})\.(\d{1,3})$/.exec(text);
  if (!m) return null;
  const [a = 0, b = 0, c = 0, d = 0] = m.slice(1).map(Number);
  if ([a, b, c, d].some((x) => x > 255)) return null;
  return ((a << 24) >>> 0) + (b << 16) + (c << 8) + d;
}
const v4text = (n: number) => [n >>> 24, (n >>> 16) & 255, (n >>> 8) & 255, n & 255].join(".");

// firstFree is the lowest address of an IPv4 network that nothing has, past the network's own
// address and short of its broadcast, as the address to offer for a new reservation.
export function firstFree(cidr: string, taken: string[]): string {
  const [addr = "", bits = ""] = cidr.split("/");
  const base = v4(addr);
  const b = Number(bits);
  if (base === null || !(b >= 0 && b <= 32)) return "";
  const size = 2 ** (32 - b);
  const used = new Set(taken.map(v4).filter((x): x is number => x !== null));
  const [from, to] = size <= 2 ? [0, size] : [1, size - 1];
  // A huge network is not walked to the end: the first free address is near the start.
  for (let i = from; i < Math.min(to, 65536); i++) {
    if (!used.has(base + i)) return v4text(base + i);
  }
  return "";
}

function PrefixPage({ id, me }: { id: number; me: S["Me"] }) {
  const { t } = useT();
  const toast = useToast();
  const qc = useQueryClient();
  // Where it goes once a save or delete is answered: nowhere if the person left meanwhile.
  const nav = useNavigateHere();
  const [editing, setEditing] = useState(false);
  const [reserving, setReserving] = useState(false);
  const [freeing, setFreeing] = useState<S["IPReservation"] | null>(null);
  const operator = can(me, "operator");
  const res = useQuery({ queryKey: ["addresses", id], queryFn: () => call(api.GET("/prefixes/{id}/addresses", { params: { path: { id } } })), enabled: id > 0 });
  // Reservations by address, so that a reserved row can be freed from here.
  const reservations = useQuery({ queryKey: ["reservations"], queryFn: () => call(api.GET("/reservations")) });
  const byAddress = useMemo(() => new Map((reservations.data?.items ?? []).map((r) => [r.address, r])), [reservations.data]);
  // The addresses fade in where the skeleton stood, the first time they come.
  const arrive = useArrive(!!res.data);

  // An address whose id is not one (/ip/abc) is a network that is not there.
  if (!(id > 0) || res.error) {
    return (
      <>
        <PageHead title={<Crumb />} />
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
          title={<Crumb waiting />}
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
        <div className="panel overflow-hidden">
          <div className="overflow-x-auto">
            <table className="table">
              <AddressHead operator={operator} />
              <tbody>
                <SkeletonRows rows={10} cols={operator ? [{ w: 96 }, "", { w: 0 }] : [{ w: 96 }, ""]} />
              </tbody>
            </table>
          </div>
        </div>
      </>
    );
  }
  const p = d.prefix;
  const items = d.items;

  return (
    <>
      <PageHead
        title={<Crumb cidr={p.cidr} />}
        facts={
          <>
            {p.name && <span className="text-ink">{p.name}</span>}
            {p.vlan != null && (
              <span>
                {t("ip.col.vlan")} <span className="mono">{p.vlan}</span>
              </span>
            )}
            {p.site_name && <span>{p.site_name}</span>}
            <Use used={p.used} size={p.size} wide />
            {d.conflicts > 0 && (
              <span className="inline-flex items-center gap-2 text-bad">
                <span className="dot dot-bad" />
                {t("ip.conflicts", { n: d.conflicts })}
              </span>
            )}
          </>
        }
        actions={
          operator && (
            <>
              {/* On a phone the two buttons keep only their icons, so the facts beside them have room. */}
              <button className="btn max-sm:w-[30px] max-sm:px-0" onClick={() => setEditing(true)} aria-label={t("ip.edit")} title={t("ip.edit")}>
                <Pencil size={14} className="sm:hidden" />
                <span className="max-sm:hidden">{t("ip.edit")}</span>
              </button>
              {/* With no address in use yet, the empty list's own button is the one. */}
              {items.length > 0 && (
                <button className="btn btn-primary max-sm:w-[30px] max-sm:px-0" onClick={() => setReserving(true)} aria-label={t("ip.reserve")} title={t("ip.reserve")}>
                  <Plus size={15} /> <span className="max-sm:hidden">{t("ip.reserve")}</span>
                </button>
              )}
            </>
          )
        }
      />
      <div className="panel overflow-hidden">
        <div className="overflow-x-auto">
          <table className="table">
            <AddressHead operator={operator} />
            <tbody className={arrive}>
              {items.map((a) => {
                const uses = a.uses ?? [];
                const clash = conflicting(uses);
                const reserved = byAddress.get(a.address);
                return (
                  <tr key={a.address}>
                    <td className={`mono ${clash ? "text-bad" : ""}`}>{a.address}</td>
                    <td>
                      <span className="flex flex-wrap items-center gap-x-4 gap-y-0.5 py-1.5">
                        {clash && <span className="tag tag-bad">{t("ip.conflict")}</span>}
                        {uses.map((u, i) => (
                          <UseOf key={i} use={u} />
                        ))}
                      </span>
                    </td>
                    {operator && (
                      <td className="text-right">
                        {reserved && (
                          <button className="btn btn-quiet btn-sm btn-icon" onClick={() => setFreeing(reserved)} aria-label={t("ip.free", { address: a.address })} title={t("ip.free", { address: a.address })}>
                            <Trash2 size={14} />
                          </button>
                        )}
                      </td>
                    )}
                  </tr>
                );
              })}
            </tbody>
          </table>
          {items.length === 0 && (
            <Empty
              title={t("ip.empty")}
              action={
                operator && (
                  <button className="btn btn-primary" onClick={() => setReserving(true)}>
                    <Plus size={15} /> {t("ip.reserve")}
                  </button>
                )
              }
            />
          )}
        </div>
      </div>
      {editing && <PrefixForm prefix={p} onClose={() => setEditing(false)} onDeleted={() => nav("/ip")} />}
      {reserving && <ReserveForm suggest={firstFree(p.cidr, items.map((a) => a.address))} cidr={p.cidr} onClose={() => setReserving(false)} />}
      {freeing && (
        <Confirm
          title={t("ip.free.title", { address: freeing.address })}
          body={t("ip.free.body")}
          action={t("ip.free.action")}
          onClose={() => setFreeing(null)}
          onConfirm={async () => {
            await call(api.DELETE("/reservations/{id}", { params: { path: { id: freeing.id } }, headers: ifMatch(freeing.version) }));
            toast(t("ip.freed", { address: freeing.address }));
            qc.invalidateQueries({ queryKey: ["reservations"] });
            qc.invalidateQueries({ queryKey: ["addresses"] });
            qc.invalidateQueries({ queryKey: ["prefixes"] });
          }}
        />
      )}
    </>
  );
}

// AddressHead is the headings of a network's table of addresses, the same waiting and filled.
function AddressHead({ operator }: { operator: boolean }) {
  const { t } = useT();
  return (
    <thead>
      <tr>
        <th className="w-[1%]">{t("ip.col.address")}</th>
        <th>{t("ip.col.used_by")}</th>
        {operator && <th className="w-[1%]" />}
      </tr>
    </thead>
  );
}

// Crumb is the way back to the networks and the network's own address; waiting, a block stands
// where the address will be.
function Crumb({ cidr, waiting }: { cidr?: string; waiting?: boolean }) {
  const { t } = useT();
  return (
    <span className="flex flex-wrap items-baseline gap-x-2">
      <Link to="/ip" className="text-ink-3 hover:text-ink">
        {t("ip.title")}
      </Link>
      <span className="text-ink-3">/</span>
      {cidr && <span className="font-mono text-[19px] tracking-normal">{cidr}</span>}
      {/* On the words' baseline, about as wide and tall as an address in the title's size. */}
      {waiting && <Sk w={150} h={20} className="self-center" />}
    </span>
  );
}

// conflicting is the server's rule, read the same way here: two devices, or two reservations,
// for one address. A device that has it and was also seen with it is one use.
function conflicting(uses: S["AddressUser"][]) {
  const devices = new Set<number>();
  let reserved = 0;
  for (const u of uses) {
    if (u.kind === "reserved") reserved++;
    if (u.device_id) devices.add(u.device_id);
  }
  return devices.size > 1 || reserved > 1;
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
    use.kind === "seen" ? t("ip.use.seen", { iface: use.interface || "?" }) : use.kind === "reserved" ? t("ip.use.reserved") : t(`ip.use.${use.kind}`);
  return (
    <span className="inline-flex items-baseline gap-1.5 whitespace-nowrap">
      {device}
      {use.kind === "reserved" && use.name && <span>{use.name}</span>}
      <span className="text-ink-3">{how}</span>
    </span>
  );
}

type PIn = S["PrefixInput"];
// prefixShape is what the network form holds of a network, or of a new one.
const prefixShape = (p?: S["Prefix"]): PIn => ({ cidr: p?.cidr ?? "", name: p?.name ?? "", vlan: p?.vlan ?? null, site_id: p?.site_id ?? null, description: p?.description ?? "" });
function PrefixForm({ prefix, onClose, onSaved, onDeleted }: { prefix?: S["Prefix"]; onClose: () => void; onSaved?: (id: number) => void; onDeleted?: () => void }) {
  const { t } = useT();
  const toast = useToast();
  const qc = useQueryClient();
  const start = useMemo(() => prefixShape(prefix), [prefix]);
  const [f, setF] = useState<PIn>(start);
  const [deleting, setDeleting] = useState(false);
  const sites = useQuery({ queryKey: ["sites"], queryFn: () => call(api.GET("/sites")) });
  const set = <K extends keyof PIn>(k: K, v: PIn[K]) => setF((x) => ({ ...x, [k]: v }));
  const state = useSave({
    version: prefix?.version,
    form: { start, value: f, set: setF, from: prefixShape },
    run: (version, f) => {
      const body = { ...f, cidr: f.cidr.trim(), name: f.name?.trim() };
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
        <Field label={t("ip.col.name")} optional className="col-span-2">
          {(id) => <input id={id} className="field" placeholder={t("ip.name.placeholder")} value={f.name ?? ""} onChange={(e) => set("name", e.target.value)} />}
        </Field>
        <Field label={t("ip.col.site")} className="col-span-2">
          {(id) => <Combo id={id} value={f.site_id ?? null} onChange={(v) => set("site_id", v)} options={siteOptions} />}
        </Field>
        <Field label={t("device.description")} optional className="col-span-2">
          {(id) => <textarea id={id} className="field" rows={3} value={f.description ?? ""} onChange={(e) => set("description", e.target.value)} />}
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
function ReserveForm({ suggest, cidr, onClose }: { suggest: string; cidr: string; onClose: () => void }) {
  const { t } = useT();
  const toast = useToast();
  const qc = useQueryClient();
  // The address suggested when the form opened: a refetch that suggests another one (someone
  // took it) does not make the form look changed.
  const [start] = useState<RIn>(() => ({ address: suggest, name: "", description: "", device_id: null }));
  const [f, setF] = useState<RIn>(start);
  const set = <K extends keyof RIn>(k: K, v: RIn[K]) => setF((x) => ({ ...x, [k]: v }));
  const state = useSave({
    run: () => call(api.POST("/reservations", { body: { ...f, address: f.address.trim(), name: f.name?.trim() } })),
    done: (r) => {
      toast(t("ip.reserved", { address: r.address }));
      qc.invalidateQueries({ queryKey: ["reservations"] });
      qc.invalidateQueries({ queryKey: ["addresses"] });
      qc.invalidateQueries({ queryKey: ["prefixes"] });
      onClose();
    },
    words: (field, code) => {
      if (field === "address") return code === "taken" ? t("ip.error.address_taken") : t("ip.error.address");
      if (field === "device_id") return t("cables.error.device");
      return undefined;
    },
  });
  return (
    <EditSheet
      title={t("ip.reserve")}
      subtitle={<span className="mono">{cidr}</span>}
      onClose={onClose}
      dirty={JSON.stringify(f) !== JSON.stringify(start)}
      state={state}
      canSave={f.address.trim() !== ""}
      saveLabel={t("ip.reserve.action")}
    >
      <FormSection>
        <Field label={t("ip.col.address")} hint={suggest && f.address === suggest ? t("ip.address.first_free") : undefined} error={state.fe("address")}>
          {(id) => <input id={id} className="field mono" autoFocus spellCheck={false} value={f.address} onChange={(e) => set("address", e.target.value)} aria-invalid={!!state.fe("address")} />}
        </Field>
        <Field label={t("ip.col.name")} optional>
          {(id) => <input id={id} className="field" placeholder={t("ip.reserve.name.placeholder")} value={f.name ?? ""} onChange={(e) => set("name", e.target.value)} />}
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
