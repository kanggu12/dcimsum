// What the labels can look like, as cards with a label of each: those that were made here first, then those that dcimsum has
// by itself, which are copied to be changed.
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { CircleCheck, Copy, Pencil, Plus, Trash2 } from "lucide-react";
import { useState } from "react";
import { api, call, ifMatch, type S } from "../../api/client";
import { useProblemText } from "../../components/Bits";
import { Confirm, useToast } from "../../components/Layer";
import { MoreMenu } from "../../components/MoreMenu";
import { Sk } from "../../components/Skeleton";
import { useT } from "../../i18n";
import { picture } from "../../lib/zpl";
import { Design, type Entity, type Template, type Thing } from "./Design";

// idOf is what a request names a template by.
export const idOf = (x: Template) => x.key || String(x.id);

// useTemplateName gives a template's name: those of dcimsum's own are in the language of whoever reads.
export function useTemplateName() {
  const { t } = useT();
  return (x: Template) => (x.key ? t(`labels.own.${x.key}`) : x.name);
}

const inputOf = (x: Template): S["LabelTemplateInput"] => ({ name: x.name, entity: x.entity, width_mm: x.width_mm, height_mm: x.height_mm, lines: x.lines, qr: x.qr, qr_side: x.qr_side, barcode: x.barcode, logo: x.logo, logo_side: x.logo_side, align: x.align, font: x.font, border: x.border, repeat: x.repeat, standard: x.standard });
const blank = (entity: Entity): S["LabelTemplateInput"] => ({ name: "", entity, width_mm: 50, height_mm: 25, lines: [{ text: "{name}", size: "large", bold: true }], qr_side: "left", logo_side: "left", align: "left", font: "sans", repeat: 1 });

export function Templates({ entity, list, value, onPick, things, write }: { entity: Entity; list?: Template[]; value?: Template; onPick: (id: string) => void; things: Thing[]; write: boolean }) {
  const { t } = useT();
  const called = useTemplateName();
  const toast = useToast();
  const problem = useProblemText();
  const qc = useQueryClient();
  const [open, setOpen] = useState<{ of?: Template; from: S["LabelTemplateInput"] } | null>(null);
  const [gone, setGone] = useState<Template | null>(null);
  const again = () => Promise.all([qc.invalidateQueries({ queryKey: ["label-templates"] }), qc.invalidateQueries({ queryKey: ["labels"] })]);
  const standard = useMutation({
    mutationFn: (x: Template) => call(api.PUT("/label-templates/{id}", { params: { path: { id: x.id } }, body: { ...inputOf(x), standard: !x.standard }, headers: ifMatch(x.version) })),
    onError: (e) => toast(problem(e), "bad"),
    onSettled: again,
  });
  const edit = (x: Template) => setOpen({ of: x, from: inputOf(x) });
  const copy = (x: Template) => setOpen({ from: { ...inputOf(x), name: t("labels.template.copy_of", { name: called(x) }), standard: false } });
  const shown = list?.filter((x) => x.entity === entity);
  return (
    <>
      <div className="label-cards" role="radiogroup" aria-label={t("labels.templates")}>
        {!shown && Array.from({ length: 5 }, (_, i) => <Sk key={i} h="124px" />)}
        {shown?.map((x) => {
          const on = !!value && idOf(value) === idOf(x);
          return (
            <div key={idOf(x)} className="label-card" data-on={on || undefined} data-template={idOf(x)}>
              <button type="button" role="radio" aria-checked={on} className="label-card-face" onClick={() => onPick(idOf(x))}>
                <span className="label-card-drawn">{x.svg && <img src={picture(x.svg)} alt="" />}</span>
                <span className="label-card-words">
                  <span className="label-card-name">{called(x)}</span>
                  <span className="label-card-size">
                    {x.width_mm} x {x.height_mm} mm{x.standard && <span className="text-ink-2">, {t("labels.standard")}</span>}
                  </span>
                </span>
              </button>
              {write && (
                <span className="label-card-more">
                  <MoreMenu
                    label={t("labels.template.more", { name: called(x) })}
                    bare
                    className="btn-sm btn-icon"
                    actions={
                      x.key
                        ? [{ label: t("labels.template.copy"), icon: Copy, run: () => copy(x) }]
                        : [
                            { label: t("labels.template.edit"), icon: Pencil, run: () => edit(x) },
                            { label: t("labels.template.copy"), icon: Copy, run: () => copy(x) },
                            { label: t("labels.standard.use"), icon: CircleCheck, run: () => standard.mutate(x), on: !!x.standard },
                            { label: t("action.delete"), icon: Trash2, run: () => setGone(x), danger: true, rule: true },
                          ]
                    }
                  />
                </span>
              )}
            </div>
          );
        })}
        {shown && write && (
          <button type="button" className="label-card label-card-new" onClick={() => setOpen({ from: blank(entity) })}>
            <Plus size={16} />
            {t("labels.template.new")}
          </button>
        )}
      </div>
      {open && <Design key={open.of?.id ?? 0} of={open.of} from={open.from} things={things} onClose={() => setOpen(null)} onSaved={(x) => onPick(idOf(x))} onDelete={open.of && (() => setGone(open.of!))} />}
      {gone && (
        <Confirm
          title={t("labels.template.delete", { name: gone.name })}
          action={t("action.delete")}
          onConfirm={async () => {
            await call(api.DELETE("/label-templates/{id}", { params: { path: { id: gone.id } }, headers: ifMatch(gone.version) }));
            toast(t("labels.template.deleted", { name: gone.name }));
            setOpen(null);
            await again();
          }}
          onClose={() => setGone(null)}
        />
      )}
    </>
  );
}
