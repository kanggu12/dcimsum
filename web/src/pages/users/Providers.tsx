// The identity providers: where people sign in who have an account elsewhere, what is asked there,
// and how many have come from it. A row opens the provider; the button in it tries it out.
import { useMutation } from "@tanstack/react-query";
import { LogIn, PlugZap, Plus } from "lucide-react";
import { useEffect, useState } from "react";
import { useSearchParams } from "react-router";
import { api, call, type S } from "../../api/client";
import { Empty, ErrorNote, useProblemText } from "../../components/Bits";
import { useToast } from "../../components/Layer";
import { ListBox } from "../../components/ListBox";
import { SkeletonRows, useArrive } from "../../components/Skeleton";
import { useT } from "../../i18n";
import type { ListQ } from "../access/Credentials";
import { ProviderForm } from "./ProviderForm";
import { endOf, lastEnd, useTry } from "./Saml";
import { variantOf, whereOf } from "./provider";

// useProviderTest tries a provider. Of a SAML one the server alone can only read the metadata, which says nothing of who
// gets in: there it is a sign-in, for which the browser goes to the provider.
export function useProviderTest() {
  const { t } = useT();
  const toast = useToast();
  const problem = useProblemText();
  const signIn = useTry();
  const asked = useMutation({
    mutationFn: (p: Pick<S["IdentityProvider"], "id" | "name">) => call(api.POST("/identity-providers/{id}/test", { params: { path: { id: p.id } }, body: {} })),
    onSuccess: (r, p) => (r.ok ? toast(t("idp.test.ok", { name: p.name })) : toast(t("idp.test.bad", { name: p.name, why: r.detail ?? "" }), "bad")),
    onError: (e) => toast(problem(e), "bad"),
  });
  return {
    busy: asked.isPending || signIn.isPending,
    words: (p: Pick<S["IdentityProvider"], "kind">) => t(p.kind === "saml" ? "idp.saml.try" : "idp.test"),
    run: (p: Pick<S["IdentityProvider"], "id" | "name" | "kind">) => (p.kind === "saml" ? signIn.mutate(p.id, { onError: (e) => toast(problem(e), "bad") }) : asked.mutate(p)),
  };
}

export function Providers({ list, adding, onAdd, onAdded }: { list: ListQ<S["IdentityProvider"]>; adding: boolean; onAdd: () => void; onAdded: () => void }) {
  const { t } = useT();
  const [editing, setEditing] = useState<S["IdentityProvider"] | null>(null);
  const test = useProviderTest();
  const arrive = useArrive(!!list.data);
  const items = list.data?.items ?? [];
  // Back from a try of a SAML provider: its sheet opens with what came.
  const [params, setParams] = useSearchParams();
  const tried = params.get("try") ?? undefined;
  const of = tried && items.find((p) => String(p.id) === params.get("provider"));
  useEffect(() => void (of && setEditing(of)), [of && of.id]); // eslint-disable-line react-hooks/exhaustive-deps
  if (list.error && !list.data) return <ErrorNote error={list.error} retry={() => list.refetch()} />;
  return (
    <>
      <div className="panel overflow-clip">
        <ListBox>
          <table className="table">
            <thead>
              <tr>
                <th>{t("idp.col.name")}</th>
                <th className="hidden sm:table-cell">{t("idp.col.kind")}</th>
                <th className="hidden lg:table-cell">{t("idp.col.where")}</th>
                <th className="num">{t("idp.col.users")}</th>
                <th />
              </tr>
            </thead>
            <tbody className={arrive}>
              {!list.data && <SkeletonRows rows={2} cols={["", "hidden sm:table-cell", "hidden lg:table-cell", "num", ""]} />}
              {items.map((p) => (
                <tr key={p.id} className="cursor-default" onClick={() => setEditing(p)} tabIndex={0} onKeyDown={(e) => e.key === "Enter" && e.target === e.currentTarget && setEditing(p)}>
                  <td>
                    <span className="flex flex-wrap items-center gap-x-2 py-1.5">
                      <span className={`font-medium ${p.enabled ? "" : "text-ink-2"}`}>{p.name}</span>
                      {!p.enabled && <span className="tag">{t("idp.off")}</span>}
                      <EndTag provider={p} />
                    </span>
                  </td>
                  <td className="hidden text-ink-2 sm:table-cell">{t(`idp.kind.${variantOf(p)}`)}</td>
                  <td className="mono hidden max-w-[360px] truncate lg:table-cell">{whereOf(p)}</td>
                  <td className="num">{p.users}</td>
                  <td className="text-right">
                    <button
                      className="btn btn-sm btn-icon-phone"
                      aria-label={test.words(p)}
                      disabled={test.busy}
                      onClick={(e) => {
                        e.stopPropagation();
                        test.run(p);
                      }}
                    >
                      {p.kind === "saml" ? <LogIn size={14} /> : <PlugZap size={14} />} <span className="max-sm:hidden">{test.words(p)}</span>
                    </button>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
          {list.data && items.length === 0 && (
            <Empty
              of="people"
              title={t("idp.none")}
              action={
                <button className="btn btn-primary" onClick={onAdd}>
                  <Plus size={14} /> {t("idp.add")}
                </button>
              }
            />
          )}
        </ListBox>
      </div>
      {(adding || editing) && (
        <ProviderForm
          key={editing?.version}
          provider={editing ?? undefined}
          tried={editing && of && editing.id === of.id ? tried : undefined}
          // With an answer on the sheet it stays: the same answer is read again with what was saved.
          onSaved={setEditing}
          onClose={() => {
            setEditing(null);
            if (tried) setParams({}, { replace: true });
            onAdded();
          }}
        />
      )}
    </>
  );
}

// EndTag says that a SAML provider's last certificate is over, or will be within a month: nobody signs in
// with the provider then.
function EndTag({ provider }: { provider: S["IdentityProvider"] }) {
  const { t } = useT();
  const c = lastEnd(provider.saml?.certificates ?? []);
  const state = c && endOf(c);
  if (!c || state === "ok") return null;
  return (
    <span className="flex items-center gap-1.5 text-ink-2">
      <span className={`dot dot-${state}`} /> {t(state === "bad" ? "idp.saml.over" : "idp.saml.soon", { day: c.not_after.slice(0, 10) })}
    </span>
  );
}
