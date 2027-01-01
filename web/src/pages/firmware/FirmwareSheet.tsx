// One model of the list of firmware: its versions, the devices that have the one that was pressed or that are off the
// baseline, and the button that makes that version the baseline.
import { useInfiniteQuery, useMutation, useQueryClient } from "@tanstack/react-query";
import { ExternalLink } from "lucide-react";
import { Link } from "react-router";
import { api, call, ifMatch, type S } from "../../api/client";
import { ErrorNote } from "../../components/Bits";
import { MoreRows } from "../../components/Few";
import { Sheet, useToast } from "../../components/Layer";
import { SkeletonRows } from "../../components/Skeleton";
import { VersionStrip } from "../../components/VersionStrip";
import { Prose } from "../../components/Prose";
import { useT } from "../../i18n";
import { shortLink } from "../../lib/custom";
import { newestOf, type FirmwareRow, type Opened } from "../../lib/firmware";
import { Wanted } from "./Wanted";

// How many devices are asked for at a time: of a common version there are thousands.
const PAGE = 200;

export function FirmwareSheet({ row, opened, operator, onOpen, onEdit, onClose }: { row: FirmwareRow; opened: Opened; operator: boolean; onOpen: (show: Opened["show"], version?: string) => void; onEdit: (version?: string) => void; onClose: () => void }) {
  const { t } = useT();
  const toast = useToast();
  const qc = useQueryClient();
  const { want } = row;
  const picked = opened.show === "version" ? row.versions.find((v) => v.version === opened.version) : undefined;
  // What is off the baseline is nothing where there is none, or none any more.
  const differ = opened.show === "differ" && !!want;
  const query = {
    part: row.part,
    ...(row.manufacturer ? { manufacturer: row.manufacturer } : row.model ? { no_manufacturer: true } : {}),
    ...(row.model ? { model: row.model } : { no_model: true }),
    ...(picked ? { version: picked.version } : {}),
    ...(differ ? { differ } : {}),
  };
  const list = useInfiniteQuery({
    queryKey: ["firmware", "devices", query],
    queryFn: ({ pageParam }) => call(api.GET("/firmware/devices", { params: { query: { ...query, limit: PAGE, offset: pageParam } } })),
    initialPageParam: 0,
    getNextPageParam: (last, pages) => {
      const n = pages.reduce((a, p) => a + p.items.length, 0);
      return last.items.length > 0 && n < last.total ? n : undefined;
    },
  });
  const items = list.data?.pages.flatMap((p) => p.items);
  const total = list.data?.pages.at(-1)?.total ?? 0;
  // The parts have names where a device has several of them, as its disks.
  const slots = !!items?.some((d) => d.slots.length > 0);
  // One press: this version or a newer one is wanted from now on, and what was set besides stays as it was.
  const make = useMutation({
    mutationFn: async (version: string): Promise<S["FirmwareWant"]> => {
      if (!want) return call(api.POST("/firmware/wants", { body: { part: row.part, manufacturer: row.manufacturer, model: row.model, firmware: version, rule: "least" } }));
      const { note, url, tell, rule } = want;
      return call(api.PUT("/firmware/wants/{id}", { params: { path: { id: want.id } }, body: { part: want.part, manufacturer: want.manufacturer, model: want.model, firmware: version, rule, note, url, tell }, headers: ifMatch(want.version) }));
    },
    onSuccess: (w) => toast(t("firmware.made", { version: w.firmware, model: row.model })),
    onSettled: () => qc.invalidateQueries({ queryKey: ["firmware"] }),
  });
  const heading = picked ? t("firmware.piece", { version: picked.version, n: picked.devices }) : differ ? t("firmware.differ", { n: row.differ }) : t("models.devices", { n: row.devices });
  const place = (d: S["FirmwareDevice"]) => [d.rack_name || d.room_name, d.rack_name && d.position_u ? `U${d.position_u}` : ""].filter(Boolean).join(" ");
  const may = operator && !!row.model;
  const makes = may && picked && !picked.wanted ? picked.version : undefined;
  return (
    <Sheet
      title={row.model || t("firmware.no_model")}
      subtitle={[row.manufacturer, t(`firmware.part.${row.part}`)].filter(Boolean).join(", ")}
      onClose={onClose}
      hold={() => make.isPending}
      width={720}
      footer={
        may && (
          <>
            {/* On a phone each has a line of its own where both are not wide enough for one. */}
            <button className="btn flex-auto sm:flex-none" onClick={() => onEdit(want ? undefined : (picked?.version ?? newestOf(row)))} disabled={make.isPending}>
              {t(want ? "firmware.change" : "firmware.set")}
            </button>
            <span className="hidden flex-1 sm:block" />
            {makes && (
              <button className="btn btn-primary min-w-0 flex-auto sm:flex-none" onClick={() => make.mutate(makes)} disabled={make.isPending}>
                <span className="truncate">{t("firmware.make", { version: makes })}</span>
              </button>
            )}
          </>
        )
      }
    >
      {make.error != null && (
        <div className="mb-4">
          <ErrorNote error={make.error} />
        </div>
      )}
      <VersionStrip row={row} chosen={picked?.version} onPick={(v) => onOpen(v === picked?.version ? "" : "version", v)} />
      {want && (
        <dl className="mt-4 grid grid-cols-[minmax(72px,max-content)_minmax(0,1fr)] gap-x-6 gap-y-1.5">
          <dt className="text-ink-3">{t("firmware.col.baseline")}</dt>
          <dd className="break-words">
            <Wanted want={want} />
          </dd>
          {want.tell && (
            <>
              <dt className="text-ink-3">{t("firmware.form.issues")}</dt>
              <dd>{t("firmware.tells")}</dd>
            </>
          )}
          {want.note && (
            <>
              <dt className="text-ink-3">{t("firmware.form.note")}</dt>
              <dd className="min-w-0"><Prose text={want.note} /></dd>
            </>
          )}
          {want.url && (
            <>
              <dt className="text-ink-3">{t("firmware.form.url")}</dt>
              <dd className="min-w-0">
                <a href={want.url} target="_blank" rel="noreferrer noopener" title={want.url} className="inline-flex max-w-full items-baseline gap-1 text-accent hover:underline">
                  <span className="truncate">{shortLink(want.url)}</span>
                  <ExternalLink size={12} className="flex-none self-center" />
                </a>
              </dd>
            </>
          )}
        </dl>
      )}
      <div className="mt-6 mb-2 flex min-h-7 flex-wrap items-center gap-x-4 gap-y-1">
        <h2 className="w-full min-w-0 break-words sm:mr-auto sm:w-auto">{heading}</h2>
        {/* The words of the buttons stand at the edges of the panel, not their boxes. */}
        <div className="-mx-[9px] flex flex-wrap">
          {(picked || differ) && (
            <button className="btn btn-quiet btn-sm" onClick={() => onOpen("")}>
              {t("firmware.all")}
            </button>
          )}
          {row.differ > 0 && !differ && (
            <button className="btn btn-quiet btn-sm" onClick={() => onOpen("differ")}>
              {t("firmware.only_differ")}
            </button>
          )}
        </div>
      </div>
      {list.error && !items ? (
        <ErrorNote error={list.error} retry={() => list.refetch()} />
      ) : items?.length === 0 ? (
        <p className="border-t border-line pt-3 text-ink-2">{t(differ ? "firmware.in_step" : "firmware.nobody")}</p>
      ) : (
        <div className="-mx-5 overflow-x-auto border-t border-line px-2.5">
          <table className="table">
            <thead>
              <tr>
                <th>{t("device.name")}</th>
                <th>{t("devices.col.place")}</th>
                {slots && <th>{t("firmware.col.slots")}</th>}
                <th>{t("firmware.col.version")}</th>
              </tr>
            </thead>
            <tbody>
              {!items && <SkeletonRows rows={6} cols={["", "", ""]} />}
              {items?.map((d) => (
                <tr key={`${d.device_id} ${d.version}`}>
                  <td className="whitespace-normal">
                    <Link to={`/devices/${d.device_id}/${row.part === "bmc" ? "bmc" : "hardware"}`} className="font-medium break-words hover:underline">
                      {d.device_name}
                    </Link>
                  </td>
                  <td className="whitespace-normal text-ink-2">{place(d) || "-"}</td>
                  {slots && (
                    <td className="mono whitespace-normal text-ink-2">{d.slots.join(", ")}</td>
                  )}
                  <td>
                    <span className="mono inline-flex items-center gap-1.5">
                      {d.differs && <span className="dot dot-warn" />}
                      {d.version}
                    </span>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
          {items && total > items.length && <MoreRows all={total} left={total - items.length} onMore={() => void list.fetchNextPage()} />}
        </div>
      )}
    </Sheet>
  );
}
