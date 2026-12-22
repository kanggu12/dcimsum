// The shortcuts of the whole site, opened with "?" from any page or from the account menu. The plan
// has a list of its own there, with what each tool does; here are the few that bring one to it.
import { Fragment, type ReactNode } from "react";
import type { S } from "../api/client";
import { useT } from "../i18n";
import { can } from "./Header";
import { Dialog } from "./Layer";

// Keys that do the same stand apart with "or" between; keys pressed together share one keycap.
export function Shortcuts({ me, onClose }: { me: S["Me"]; onClose: () => void }) {
  const { t } = useT();
  const arrows = t("keys.arrows");
  const groups: [string, [string[], ReactNode][]][] = [
    [
      t("keys.anywhere"),
      [
        [["/", "Ctrl+K"], t("nav.search")],
        [["?"], t("keys.this")],
        [["Esc"], t("keys.close")],
      ],
    ],
    [
      t("keys.lists"),
      [
        [["Tab"], t("keys.next")],
        [["Enter"], t("keys.open")],
        [[arrows], t("keys.pick")],
      ],
    ],
    [
      t("nav.plan"),
      [
        [["V"], t("keys.plan.view")],
        [["F"], t("keys.plan.fit")],
        [["+", "-"], t("keys.plan.zoom")],
        [[arrows], t("keys.plan.rack")],
        ...(can(me, "operator") ? ([[["E"], t("keys.plan.edit")]] as [string[], ReactNode][]) : []),
        [["?"], t("keys.plan.all")],
      ],
    ],
    [
      t("photos.title"),
      [
        [["←", "→"], t("keys.photo.step")],
        [["+", "-", "0"], t("keys.photo.zoom")],
      ],
    ],
    // Devices are moved by those who may change them.
    ...(can(me, "operator")
      ? ([
          [
            t("nav.racks"),
            [
              [[arrows], t("keys.rack.move")],
              [["Enter"], t("keys.rack.drop")],
              [["Ctrl+Z"], t("keys.rack.undo")],
            ],
          ],
        ] as [string, [string[], ReactNode][]][])
      : []),
  ];
  // Two columns in a wide window: in one, the last group was below the bottom of the window.
  const columns = [groups.filter((_, i) => i !== 2 && i !== 4), groups.filter((_, i) => i === 2 || i === 4)];
  return (
    <Dialog
      title={t("keys.title")}
      onClose={onClose}
      width={820}
      actions={
        <button className="btn" onClick={onClose}>
          {t("action.close")}
        </button>
      }
    >
      {/* On a phone, where the two stand one under the other, they share one grid, so that what the keys
          do starts on one line all the way down. */}
      <div className="mt-3 grid grid-cols-[auto_minmax(0,1fr)] gap-x-5 gap-y-2.5 md:grid-cols-2 md:gap-x-12">
        {columns.map((column, c) => (
          <div key={c} className="col-span-2 grid grid-cols-subgrid content-start items-center gap-y-2.5 text-ink md:col-span-1 md:grid-cols-[auto_minmax(0,1fr)] md:gap-x-5">
            {column.map(([title, rows], g) => (
              <Fragment key={title}>
                {/* A line between groups; between the columns on a phone, too, where they stand one under the other. */}
                <h3 className={`col-span-2 text-ink-2 ${g ? "mt-3 border-t border-line pt-4" : c ? "mt-3 border-t border-line pt-4 md:mt-0 md:border-t-0 md:pt-0" : ""}`}>{title}</h3>
                {rows.map(([keys, what], n) => (
                  <Fragment key={n}>
                    <span className="flex items-center gap-1.5">
                      {keys.map((k, i) => (
                        <Fragment key={k}>
                          {i > 0 && <span className="text-ink-3">{t("keys.or")}</span>}
                          <kbd>{k}</kbd>
                        </Fragment>
                      ))}
                    </span>
                    <span>{what}</span>
                  </Fragment>
                ))}
              </Fragment>
            ))}
          </div>
        ))}
      </div>
    </Dialog>
  );
}
