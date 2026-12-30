// The hardware, software and BMC tabs: facts by their group in the catalog, with the empty state of
// collection when there are none yet.
import { useQuery } from "@tanstack/react-query";
import type { ReactNode } from "react";
import { Link } from "react-router";
import { ask } from "../../api/ask";
import { ErrorNote, PowerMark } from "../../components/Bits";
import { EventLog } from "../../components/EventLog";
import { SkeletonSections, useArrive } from "../../components/Skeleton";
import { useT } from "../../i18n";
import { driftByFact } from "../../lib/drift";
import { hardwareGroups, toneOf, useCatalog, valueText, withUnit } from "../../lib/facts";
import { hasWay, systemWay } from "../../lib/ways";
import { Feeds } from "../chain/parts";
import { BmcControl } from "./BmcControl";
import { FactSections, Toned } from "./Facts";
import { Instruments } from "./Instruments";
import { CollectState, Outcome, Section, Since, StaleNote, useDevice, useFacts, useRuns } from "./parts";
import { Strains } from "./Strains";

// useTabData is what a tab of facts waits for: the facts, the runs and the catalog.
function useTabData() {
  const { device } = useDevice();
  const facts = useFacts(device.id);
  const runs = useRuns(device.id);
  const catalog = useCatalog();
  const error = facts.data && catalog.data ? null : facts.error || catalog.error;
  const retry = () => (facts.refetch(), catalog.refetch());
  // The tab fades in where its skeleton stood, when it had to wait for the facts.
  const arrive = useArrive(!!facts.data && !!catalog.data);
  return { facts: facts.data, runs: runs.data?.items, catalog: catalog.data, error, retry, arrive };
}

// The list of every PCI device is long and looked at last: under the system it pushed the
// processors, memory and disks a screen down.
const pci = ["pci.devices"];

// HardwareTab is where the device's power comes from (the faults of power point there), then its
// hardware as it was read.
export function HardwareTab() {
  const { device: d } = useDevice();
  return (
    <>
      <Feeds device={d} />
      <HardwareFacts />
    </>
  );
}

function HardwareFacts() {
  const { device: d } = useDevice();
  const { facts, runs, catalog, error, retry, arrive } = useTabData();
  const off = useQuery(ask.firmwareOff(d.id)).data?.items;
  if (error) return <ErrorNote error={error} retry={retry} />;
  // Waiting: sections of lines where the groups of facts will be.
  if (!facts || !catalog) return <SkeletonSections />;
  const groups = new Set<string>(hardwareGroups);
  const keys = new Set(catalog.filter((c) => groups.has(c.group)).map((c) => c.key));
  const any = facts.facts.some((f) => keys.has(f.key)) || facts.missing.some((m) => keys.has(m.key));
  return (
    <div className={`panel ${arrive}`}>
      {!any ? (
        <CollectState source="any" runs={runs} />
      ) : (
        <>
          <StaleNote source={systemWay(d)} runs={runs} />
          <FactSections groups={hardwareGroups} data={facts} catalog={catalog} drift={driftByFact(facts.drift, facts.facts)} off={off} last={pci} />
        </>
      )}
    </div>
  );
}

// Drawn above the facts, each as what it is.
const strained = new Set(["kernel.errors"]);

// SoftwareTab is the machine as its operating system tells it: what it had to wait for and what its kernel met, then what
// failed, containers, processes, open ports, services, scheduled work and the settings files.
export function SoftwareTab() {
  const { t } = useT();
  const { device: d } = useDevice();
  const { facts, runs, catalog, error, retry, arrive } = useTabData();
  if (error) return <ErrorNote error={error} retry={retry} />;
  if (!facts || !catalog) return <SkeletonSections />;
  const keys = new Set(catalog.filter((c) => c.group === "software").map((c) => c.key));
  const any = facts.facts.some((f) => keys.has(f.key)) || facts.missing.some((m) => keys.has(m.key));
  if (!any)
    return (
      <div className={`panel ${arrive}`}>
        <CollectState source="ssh" runs={runs} />
      </div>
    );
  // The words of the kernel need a right of their own on many machines: why they are not there stands where they would.
  const unread = facts.missing.some((m) => m.key === "kernel.errors");
  return (
    <div className={arrive}>
      <div className="panel @container mb-4 overflow-hidden empty:hidden">
        <StaleNote source="ssh" runs={runs} />
        <Strains value={(k) => facts.facts.find((f) => f.key === k)?.value} />
      </div>
      {!unread && <EventLog source="os" title={t("monitor.os.log")} device={d.id} className="mb-4" />}
      <div className="panel">
        <FactSections groups={["software"]} data={facts} catalog={catalog} skip={unread ? undefined : strained} splitTables />
      </div>
    </div>
  );
}

// The BMC facts the tab shows by hand; the rest are drawn from the catalog.
const headline = new Set(["bmc.power_state", "bmc.inlet_temp_c", "bmc.power_watts", "bmc.health", "bmc.sensors", "bmc.sel"]);

export function BmcTab() {
  const { t, locale } = useT();
  const { device: d } = useDevice();
  const { facts, runs, catalog, error, retry, arrive } = useTabData();
  const off = useQuery(ask.firmwareOff(d.id)).data?.items;
  if (error) return <ErrorNote error={error} retry={retry} />;
  // Waiting: sections of lines where the BMC's readings and facts will be.
  if (!facts || !catalog) return <SkeletonSections />;
  const value = (k: string) => facts.facts.find((f) => f.key === k)?.value;
  const any = facts.facts.some((f) => f.key.startsWith("bmc.")) || facts.missing.some((m) => m.key.startsWith("bmc."));
  if (!any) {
    return (
      <div className={`panel ${arrive}`}>
        {/* A switch or a PDU has no BMC, and says over SNMP of itself what one would: its parts
            and sensors stand with its hardware. */}
        {hasWay(d, "snmp") && !hasWay(d, "bmc") ? (
          <p className="px-6 py-14 text-center text-ink-2">
            {t("detail.bmc.snmp")}{" "}
            <Link to={`/devices/${d.id}/hardware`} className="whitespace-nowrap text-ink underline decoration-line-2 underline-offset-2 hover:decoration-[var(--ink)]">
              {t("detail.tab.hardware")}
            </Link>
          </p>
        ) : (
          // In line with the sections under it, which are there before anything was read.
          <Section title={t("detail.collection")} unlisted>
            <CollectState source="bmc" runs={runs} compact />
          </Section>
        )}
        <BmcControl />
      </div>
    );
  }
  // The BMC's health words (ok, warning, critical) in the page's language.
  const power = value("bmc.power_state");
  const inlet = value("bmc.inlet_temp_c");
  const watts = value("bmc.power_watts");
  const health = value("bmc.health");
  const cells: [string, ReactNode][] = [
    [
      t("fact.bmc.power_state"),
      power === "on" || power === "off" ? (
        <span className="inline-flex items-center gap-2">
          <PowerMark state={power} sign size={16} />
          {t(`power.${power}`)}
        </span>
      ) : (
        <span className="text-ink-3">{t("power.unknown")}</span>
      ),
    ],
    [t("fact.bmc.inlet_temp_c"), typeof inlet === "number" ? withUnit(locale, inlet, "celsius") : <span className="text-ink-3">-</span>],
    [t("fact.bmc.power_watts"), typeof watts === "number" ? withUnit(locale, watts, "watts") : <span className="text-ink-3">-</span>],
    [
      t("fact.bmc.health"),
      typeof health === "string" && health ? (
        <Toned tone={toneOf("health", health)}>{valueText(health, "string", undefined, locale, t)}</Toned>
      ) : (
        <span className="text-ink-3">-</span>
      ),
    ],
    [
      t("device.last_bmc"),
      d.observed.last_bmc_at ? (
        <span className="flex flex-wrap items-center gap-x-2 text-[13px] font-normal">
          <Outcome outcome={d.observed.last_bmc} cls={d.observed.last_bmc_error} />
          <Since at={d.observed.last_bmc_at} className="text-ink-3" />
        </span>
      ) : (
        <span className="text-[13px] font-normal text-ink-3">{t("detail.never")}</span>
      ),
    ],
  ];
  return (
    <div className={arrive}>
     <div className="panel mb-4">
      <StaleNote source="bmc" runs={runs} />
      {/* No rule of its own at the foot: the section under it starts with one. */}
      {/* Each cell draws the line at its right and its foot into the gap; the last ones' fall
          outside and are cut. */}
      <dl className="grid grid-cols-2 gap-px overflow-hidden sm:grid-cols-5">
        {cells.map(([label, v], i) => (
          // The names share a row and the values the next: a name of two lines, as on a tablet in English,
          // does not push its value under the others'.
          <div
            key={label}
            className={`row-span-2 grid grid-rows-subgrid gap-y-0 px-4 py-3 shadow-[1px_0_0_var(--line),0_1px_0_var(--line)] sm:px-5 ${i === cells.length - 1 ? "col-span-2 sm:col-span-1" : ""}`}
          >
            <dt className="text-ink-3">{label}</dt>
            {/* A row of its own for the value: set in a line of text, a word with a light before it
                stood on the light's foot, 3 px under the numbers beside it. */}
            <dd className="mt-1 flex min-h-7 items-center self-start text-[20px] leading-7 font-semibold tracking-tight tabular-nums">{v}</dd>
          </div>
        ))}
      </dl>
      <Instruments value={value} catalog={catalog} />
     </div>
      <EventLog source="bmc" title={t("monitor.bmc.log")} device={d.id} span="720" className="mb-4" />
      <div className="panel">
        <BmcControl />
        <FactSections groups={["bmc"]} data={facts} catalog={catalog} skip={headline} off={off} splitTables />
      </div>
    </div>
  );
}
