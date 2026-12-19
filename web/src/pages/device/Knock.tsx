// Trying the connections to a device without signing in to it: whether the network, rather than
// a password or the machine's software, is why nothing is read from it.
import { useMutation } from "@tanstack/react-query";
import { api, ApiError, call, type S } from "../../api/client";
import { useT } from "../../i18n";
import { useProblemText } from "../../components/Bits";

const names = { ssh: "SSH", redfish: "Redfish", ipmi: "IPMI" } as const;

// portOf is the port of an address that may be IPv6 in brackets.
const portOf = (address: string) => address.slice(address.lastIndexOf(":") + 1);

// Knock is the button and, once it was pressed, a line for each way in.
export function Knock({ id }: { id: number }) {
  const { t } = useT();
  const problem = useProblemText();
  const run = useMutation({ mutationFn: () => call(api.POST("/devices/{id}/check", { params: { path: { id } } })) });
  return (
    // 5 px under the button, the last of its panel: a button fills its line to the edge, where
    // words leave air of their own.
    <div className="flex flex-col items-start gap-2 pb-[5px]">
      {run.data && (
        <ul className="grid grid-cols-[auto_minmax(0,1fr)] gap-x-3 gap-y-1.5" aria-live="polite">
          {run.data.items.map((c) => (
            <Line key={c.source} c={c} />
          ))}
        </ul>
      )}
      {/* 503 is a server that does not collect at all: how it is set, not a failure. */}
      {run.error &&
        (run.error instanceof ApiError && run.error.status === 503 ? (
          <p className="text-ink-2">{t("devices.collect.off")}</p>
        ) : (
          <p className="text-bad">{problem(run.error)}</p>
        ))}
      <button className="btn btn-sm" onClick={() => run.mutate()} disabled={run.isPending}>
        {t(run.isPending ? "knock.trying" : run.data ? "knock.again" : "knock.try")}
      </button>
    </div>
  );
}

// Line is one way in: where, whether it opened, and what to make of it when it did not.
function Line({ c }: { c: S["ConnCheck"] }) {
  const { t } = useT();
  const open = c.state === "open";
  return (
    <li className="contents">
      <span className="text-ink-2">
        {names[c.source]} <span className="num text-ink-3">{portOf(c.address)}</span>
      </span>
      <span className="min-w-0">
        <span className="inline-flex items-center gap-2">
          <span className={`dot ${open ? "dot-ok" : "dot-bad"}`} />
          {t(`knock.state.${c.state}`)}
          {open && <span className="num text-ink-3">{c.took_ms} ms</span>}
        </span>
        {/* An SSH server's own name, without the protocol's number in front of it. */}
        {c.says && <span className="ml-2 break-words text-ink-3">{c.says.replace(/^SSH-[\d.]+-/, "")}</span>}
        {!open && (
          <span className="block text-ink-2">
            {t(`knock.why.${c.state as Exclude<S["ConnCheck"]["state"], "open">}`, { hosts: c.via.join(", ") })}
          </span>
        )}
        {c.detail && c.state === "jump_host" && <span className="block break-words text-ink-3">{c.detail}</span>}
      </span>
    </li>
  );
}
