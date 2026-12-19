// Deleting devices from the record, one or several. It asks for the device's name, or how many
// they are, and whether their cables go too: devices with cables are not deleted without them, and
// the server says which are in the way.
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { ApiError, api, call, type S } from "../api/client";
import { useT } from "../i18n";
import { ErrorNote } from "./Bits";
import { Toggle } from "./Fields";
import { Confirm, useToast } from "./Layer";

// The most cables named in a refusal: more of them push the question out of the window.
const NAMED = 12;

export function DeleteDevices({ devices, onClose, onDeleted }: { devices: S["Device"][]; onClose: () => void; onDeleted: () => void }) {
  const { t } = useT();
  const toast = useToast();
  const qc = useQueryClient();
  const [withCables, setWithCables] = useState(false);
  const [err, setErr] = useState<unknown>(null);
  const one = devices.length === 1 ? devices[0]! : undefined;
  const n = devices.length;
  const cables = useQuery({
    queryKey: ["cables", { device_id: one?.id }],
    queryFn: () => call(api.GET("/cables", { params: { query: { device_id: one!.id, limit: 1000 } } })),
    enabled: !!one,
  });
  const held = cables.data?.total ?? 0;
  const blocked = err instanceof ApiError && err.code === "in_use" && !withCables ? (err.problem.blockers ?? []) : null;
  return (
    <Confirm
      title={one ? t("detail.delete.title", { name: one.name }) : t("devices.delete.title", { n })}
      action={t("action.delete")}
      name={one ? one.name : String(n)}
      nameLabel={one ? undefined : t("power.type_n", { n })}
      ownError
      again={withCables}
      onClose={onClose}
      onConfirm={async () => {
        setErr(null);
        try {
          await call(api.POST("/devices/delete", { body: { items: devices.map((d) => ({ id: d.id, version: d.version })), with_cables: withCables } }));
        } catch (e) {
          setErr(e);
          throw e;
        }
        toast(one ? t("detail.delete.done", { name: one.name }) : t("devices.delete.done", { n }));
        for (const d of devices) qc.removeQueries({ queryKey: ["device", d.id] });
        for (const k of ["devices", "racks", "rack", "uplinks", "cables", "overview"]) void qc.invalidateQueries({ queryKey: [k] });
        onDeleted();
      }}
      body={
        <div className="flex flex-col gap-3">
          <p>{one ? t("detail.delete.body") : t("devices.delete.body")}</p>
          {!one && <p className="max-h-[26vh] overflow-y-auto text-ink [overflow-wrap:anywhere]">{devices.map((d) => d.name).join(", ")}</p>}
          {/* Of one device it is known whether it has any; of several the server says. */}
          {(held > 0 || !one) && <Toggle checked={withCables} onChange={(v) => (setWithCables(v), setErr(null))} label={one ? t("detail.delete.cables", { n: held }) : t("devices.delete.cables")} />}
          {blocked ? (
            // Cables in the way: say which, and that the switch above takes them along.
            <div className="flex items-start gap-2.5">
              <span className="dot dot-bad mt-1.5" />
              <span className="min-w-0 [overflow-wrap:anywhere]">
                {t("detail.delete.blocked")}{" "}
                <span className="text-ink-2">
                  {blocked
                    .slice(0, NAMED)
                    .map((b) => b.name)
                    .join(", ")}
                  {blocked.length > NAMED && ` ${t("devices.delete.more", { n: blocked.length - NAMED })}`}
                </span>
              </span>
            </div>
          ) : (
            err != null && <ErrorNote error={err} />
          )}
        </div>
      }
    />
  );
}
