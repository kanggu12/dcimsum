// What became of each device in a job of orders to BMCs: how it ended, why it did not, and what
// the power was before and after.
import { keepPreviousData, useQuery } from "@tanstack/react-query";
import { Fragment, useState } from "react";
import { Link } from "react-router";
import { api, call, type S } from "../../api/client";
import { ErrorNote } from "../../components/Bits";
import { Pager } from "../../components/Pager";
import { ListBox } from "../../components/ListBox";
import { StepList, useSteps } from "../../components/PowerNodes";
import { OrderEnd } from "../../components/PowerWords";
import { SkeletonRows, useArrive } from "../../components/Skeleton";
import { formatTime, useT } from "../../i18n";
import { Dash, Section } from "../device/parts";

const PAGE = 50;

// PowerWord is the power as the BMC said it, or a dash where it said nothing.
function PowerWord({ state }: { state: string }) {
  const { t } = useT();
  if (state === "on" || state === "off") return <>{t(`power.${state}`)}</>;
  if (state === "turning_on" || state === "turning_off") return <>{t(`job.power.power.${state}`)}</>;
  return <Dash />;
}

// steps: a job of orders shows what it did besides switching under its results ("also"); one that
// only puts nodes back has nothing else ("only").
export function PowerResults({ job, steps = "also" }: { job: number; steps?: "also" | "only" }) {
  if (steps === "only") return <JobSteps job={job} />;
  return (
    <>
      <Orders job={job} />
      <JobSteps job={job} />
    </>
  );
}

// JobSteps are the steps of a job, under the name of the device each was for (PowerNodes.tsx).
function JobSteps({ job }: { job: number }) {
  const { t } = useT();
  const steps = useSteps({ job_id: job });
  if (!steps?.length) return null;
  return (
    <Section title={t("ops.steps")}>
      <StepList steps={steps} named />
    </Section>
  );
}

function Orders({ job }: { job: number }) {
  const ctx = useT();
  const { t } = ctx;
  const [offset, setOffset] = useState(0);
  const list = useQuery({
    queryKey: ["power", "job", job, offset],
    queryFn: () => call(api.GET("/power/actions", { params: { query: { job_id: job, limit: PAGE, offset } } })),
    placeholderData: keepPreviousData,
  });
  const arrive = useArrive(!!list.data);
  const items: S["PowerAction"][] = list.data?.items ?? [];
  return (
    <Section title={t("job.results")} extra={list.data ? t("job.devices", { n: list.data.total }) : undefined}>
      {list.data && list.data.total > PAGE && (
        <div className="mb-3 flex justify-end">
          <Pager offset={offset} limit={PAGE} total={list.data.total} onChange={setOffset} />
        </div>
      )}
      {list.error && !list.data ? (
        <ErrorNote error={list.error} retry={() => list.refetch()} />
      ) : list.data && items.length === 0 ? (
        <p className="text-ink-2">{t("job.power.none")}</p>
      ) : (
        <ListBox of="" className="-mx-2.5">
          <table className="table">
            <thead>
              <tr>
                <th>{t("job.col.device")}</th>
                <th>{t("detail.history.result")}</th>
                <th className="max-sm:hidden">{t("job.power.was")}</th>
                <th className="max-sm:hidden">{t("job.power.now")}</th>
                <th className="max-md:hidden">{t("job.power.sent")}</th>
              </tr>
            </thead>
            <tbody className={arrive}>
              {!list.data && <SkeletonRows rows={4} cols={["", "", "", "", ""]} />}
              {items.map((o) => (
                <Fragment key={o.id}>
                  <tr className={o.error_detail ? "[&>td]:border-b-0" : ""}>
                    <td>
                      <Link to={`/devices/${o.device_id}/bmc`} className="font-medium hover:underline">
                        {o.device_name}
                      </Link>
                    </td>
                    <td className="whitespace-normal">
                      <OrderEnd o={o} />
                    </td>
                    <td className="max-sm:hidden">
                      <PowerWord state={o.power_before} />
                    </td>
                    <td className="max-sm:hidden">
                      <PowerWord state={o.power_after} />
                    </td>
                    <td className="tabular-nums max-md:hidden">{o.sent_at ? formatTime(ctx, o.sent_at, "long") : <Dash />}</td>
                  </tr>
                  {/* What the BMC or the server said, whole, on a line of its own under the result. */}
                  {o.error_detail && (
                    <tr>
                      <td colSpan={5} className="!h-auto !pt-0 !pb-2.5 whitespace-normal [overflow-wrap:anywhere]">
                        <span className="mono text-xs text-ink-3">{o.error_detail}</span>
                      </td>
                    </tr>
                  )}
                </Fragment>
              ))}
            </tbody>
          </table>
        </ListBox>
      )}
    </Section>
  );
}
