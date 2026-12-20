// The identity providers: where people sign in who have an account elsewhere, what is asked there,
// and how many have come from it. A row opens the provider; the button in it tries it out.
import { useMutation } from "@tanstack/react-query";
import { PlugZap, Plus } from "lucide-react";
import { useState } from "react";
import { api, call, type S } from "../../api/client";
import { Empty, ErrorNote, useProblemText } from "../../components/Bits";
import { useToast } from "../../components/Layer";
import { ListBox } from "../../components/ListBox";
import { SkeletonRows, useArrive } from "../../components/Skeleton";
import { useT } from "../../i18n";
import type { ListQ } from "../access/Credentials";
import { ProviderForm } from "./ProviderForm";
import { variantOf, whereOf } from "./provider";

export function useProviderTest() {
  const { t } = useT();
  const toast = useToast();
  const problem = useProblemText();
  return useMutation({
    mutationFn: (p: { id: number; name: string }) => call(api.POST("/identity-providers/{id}/test", { params: { path: { id: p.id } }, body: {} })),
    onSuccess: (r, p) => (r.ok ? toast(t("idp.test.ok", { name: p.name })) : toast(t("idp.test.bad", { name: p.name, why: r.detail ?? "" }), "bad")),
    onError: (e) => toast(problem(e), "bad"),
  });
}

export function Providers({ list, adding, onAdd, onAdded }: { list: ListQ<S["IdentityProvider"]>; adding: boolean; onAdd: () => void; onAdded: () => void }) {
  const { t } = useT();
  const [editing, setEditing] = useState<S["IdentityProvider"] | null>(null);
  const test = useProviderTest();
  const arrive = useArrive(!!list.data);
  const items = list.data?.items ?? [];
  if (list.error && !list.data) return <ErrorNote error={list.error} retry={() => list.refetch()} />;
  return (
    <>
      <div className="panel overflow-hidden">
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
                    <span className="flex items-center gap-2">
                      <span className={`font-medium ${p.enabled ? "" : "text-ink-2"}`}>{p.name}</span>
                      {!p.enabled && <span className="tag">{t("idp.off")}</span>}
                    </span>
                  </td>
                  <td className="hidden text-ink-2 sm:table-cell">{t(`idp.kind.${variantOf(p)}`)}</td>
                  <td className="mono hidden max-w-[360px] truncate lg:table-cell">{whereOf(p)}</td>
                  <td className="num">{p.users}</td>
                  <td className="text-right">
                    <button
                      className="btn btn-sm btn-icon-phone"
                      aria-label={t("idp.test")}
                      disabled={test.isPending}
                      onClick={(e) => {
                        e.stopPropagation();
                        test.mutate(p);
                      }}
                    >
                      <PlugZap size={14} /> <span className="max-sm:hidden">{t("idp.test")}</span>
                    </button>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
          {list.data && items.length === 0 && (
            <Empty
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
          provider={editing ?? undefined}
          onClose={() => {
            setEditing(null);
            onAdded();
          }}
        />
      )}
    </>
  );
}
