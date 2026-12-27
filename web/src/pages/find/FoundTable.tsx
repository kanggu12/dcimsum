// The machines a look found, a row each: where each answered, what it said it is, and what it is
// to the records. A row opens what more is known of the machine; a tick takes it into what is
// done with several at once.
import { Link } from "react-router";
import type { Col } from "../../components/Skeleton";
import { useT } from "../../i18n";
import { canPick, idOfMachine, type Machine } from "../../lib/found";

// The columns as the table hides them on narrower windows, for its blocks while it loads.
export const foundCols: Col[] = ["!pr-2.5", "", "hidden sm:table-cell", "hidden md:table-cell", "hidden lg:table-cell", "hidden xl:table-cell", "", "hidden lg:table-cell"];

export function FoundTable({
  machines,
  arrive,
  signed,
  picked,
  all,
  some,
  anyPick,
  onAll,
  onToggle,
  onOpen,
  body,
}: {
  body: (el: HTMLElement | null) => void;
  machines: readonly Machine[];
  arrive: string;
  // signed is whether the look had a credential: without one there is no signing in to tell of.
  signed: boolean;
  picked: Set<number>;
  all: boolean;
  some: boolean;
  anyPick: boolean;
  onAll: () => void;
  onToggle: (id: number) => void;
  onOpen: (m: Machine) => void;
}) {
  const { t } = useT();
  return (
    <table className="table">
      <thead>
        <tr>
          <th className="w-[1%] !pr-2.5">
            <input
              type="checkbox"
              className="check"
              disabled={!anyPick}
              ref={(el) => {
                if (el) el.indeterminate = some && !all;
              }}
              checked={all}
              onChange={onAll}
              aria-label={t("find.select_all")}
            />
          </th>
          <th>{t("find.col.machine")}</th>
          <th className="hidden sm:table-cell">{t("find.col.host")}</th>
          <th className="hidden md:table-cell">{t("find.col.bmc")}</th>
          <th className="hidden lg:table-cell">{t("device.model")}</th>
          <th className="hidden xl:table-cell">{t("device.serial")}</th>
          <th>{t("find.col.record")}</th>
          {signed && <th className="hidden lg:table-cell">{t("find.col.sign")}</th>}
        </tr>
      </thead>
      <tbody ref={body} className={arrive}>
        {machines.map((m) => {
          const id = idOfMachine(m);
          const model = [m.manufacturer, m.model].filter(Boolean).join(" ");
          return (
            <tr key={id} aria-selected={picked.has(id)} className="cursor-default" onClick={() => onOpen(m)}>
              <td className="!pr-2.5" onClick={(e) => e.stopPropagation()}>
                {/* One that is recorded as it was found has nothing to be done with it here, and one that is still to be
                    signed in to not yet. */}
                {canPick(m) && <input type="checkbox" className="check" checked={picked.has(id)} onChange={() => onToggle(id)} aria-label={t("find.select", { name: m.name })} />}
              </td>
              <td className="max-sm:py-2">
                <button
                  className="max-w-[260px] truncate text-left font-medium hover:underline max-sm:max-w-[150px]"
                  onClick={(e) => {
                    e.stopPropagation();
                    onOpen(m);
                  }}
                >
                  {m.name}
                </button>
                {/* On a phone the addresses go under the name, where their columns are not shown. */}
                <div className="mono text-[12px] text-ink-3 sm:hidden">
                  {[m.ssh?.address, m.bmc?.address]
                    .filter((a) => a && a !== m.name)
                    .map((a) => (
                      <div key={a}>{a}</div>
                    ))}
                </div>
              </td>
              <td className="mono hidden sm:table-cell">{m.ssh ? `${m.ssh.address}${m.ssh.port === 22 ? "" : `:${m.ssh.port}`}` : <Dash />}</td>
              <td className="mono hidden md:table-cell">{m.bmc ? m.bmc.address : <Dash />}</td>
              <td className="hidden max-w-[260px] truncate text-ink-2 lg:table-cell">{model || <Dash />}</td>
              <td className="mono hidden xl:table-cell">{m.serial || <Dash />}</td>
              <td className="max-sm:py-2 max-sm:whitespace-normal">
                <RecordWord m={m} />
              </td>
              {signed && (
                <td className="hidden lg:table-cell">
                  <SignWord m={m} />
                </td>
              )}
            </tr>
          );
        })}
      </tbody>
    </table>
  );
}

const Dash = () => <span className="text-ink-3">-</span>;

// RecordWord is what a machine is to the records: new, a device, or a device with other addresses.
export function RecordWord({ m }: { m: Machine }) {
  const { t } = useT();
  if (!m.device)
    return (
      <span className="inline-flex flex-wrap items-center gap-x-2">
        <span className="tag">{t("find.record.new")}</span>
        {m.twins.length > 0 && <span className="text-warn">{t("find.record.twins", { names: m.twins.map((d) => d.name).join(", ") })}</span>}
      </span>
    );
  return (
    <span className="inline-flex flex-wrap items-center gap-x-2">
      <Link to={`/devices/${m.device.id}`} className="font-medium hover:underline" onClick={(e) => e.stopPropagation()}>
        {m.device.name}
      </Link>
      {m.state === "moved" &&
        m.changes.map((c) => (
          <span key={c.field} className="text-warn">
            {c.from ? t("find.record.was", { from: c.from }) : t(`find.record.lacks.${c.field}`)}
          </span>
        ))}
    </span>
  );
}

// SignWord is how signing in came out. When both sides were tried and differ, each is named.
export function SignWord({ m }: { m: Machine }) {
  const { t } = useT();
  const sides = [
    { name: "SSH", state: m.ssh?.sign_in },
    { name: "BMC", state: m.bmc?.sign_in },
  ].filter((s): s is { name: string; state: NonNullable<typeof s.state> } => !!s.state);
  // Before the scan signs in nothing is said of either side.
  if (sides.length === 0) return m.pending ? <span className="text-ink-3">{t("find.sign.waiting")}</span> : <Dash />;
  const same = sides.every((s) => s.state === sides[0]!.state);
  return (
    <span className="inline-flex flex-wrap gap-x-3">
      {(same ? sides.slice(0, 1) : sides).map((s) => (
        <span key={s.name} className={s.state === "ok" ? "text-ink-2" : s.state === "refused" || s.state === "failed" || s.state === "key_changed" ? "text-warn" : "text-ink-3"}>
          {!same && `${s.name}: `}
          {t(`find.sign.${s.state}`)}
        </span>
      ))}
    </span>
  );
}
