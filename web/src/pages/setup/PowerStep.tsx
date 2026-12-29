// How power comes to the racks of the first room: two sides or one, each with its source and its panel, and a circuit with a
// PDU for every rack, drawn over the room as they are typed. It is made in one go, and can be passed over; the power page does
// the same for any room later (chain/Build.tsx).
import { useQueryClient } from "@tanstack/react-query";
import { useState, type FormEvent } from "react";
import { ApiError, api, call } from "../../api/client";
import { ErrorNote } from "../../components/Bits";
import { useFieldText } from "../../components/EditSheet";
import { useT } from "../../i18n";
import { bodyOf, BuildFields, SIDES, useBuild, useBuildAhead, useBuildWords } from "../chain/Build";
import { Blueprint, sideInk } from "./Blueprint";
import { Foot } from "./Foot";
import { useMade } from "./made";
import { Split } from "./Split";

type Ways = { next: () => void; over: () => void; back: () => void };

export function PowerStep(ways: Ways) {
  const { t } = useT();
  const made = useMade();
  // While it is being made the form stays, though its panels are there before all of it was read again.
  const [making, setMaking] = useState(false);
  if (made.error)
    return (
      <div className="flex flex-col gap-4">
        <ErrorNote error={made.error} retry={made.retry} />
        <Foot back={ways.back}>
          <button type="button" className="btn" onClick={ways.over}>
            {t("setup.skip")}
          </button>
        </Foot>
      </div>
    );
  if (!made.ready) return <div className="min-h-[470px]" aria-busy="true" />;
  // Nothing to feed: the room was passed over, or has no racks.
  if (!made.room || !made.racks.length)
    return (
      <div className="flex flex-col gap-4">
        <p className="text-ink-2">{t("setup.power.none")}</p>
        <Foot back={ways.back}>
          <button className="btn btn-primary" onClick={ways.over} autoFocus>
            {t("action.next")}
          </button>
        </Foot>
      </div>
    );
  return made.panels.length && !making ? <Made made={made} {...ways} /> : <NewPower made={made} busy={making} setBusy={setMaking} {...ways} />;
}

// Made is the step for someone who comes back to it.
function Made({ made, next, back }: Ways & { made: ReturnType<typeof useMade> }) {
  const { t } = useT();
  const feeds = made.panels.map((p) => p.name).slice(0, 4);
  return (
    <div className="flex flex-col gap-4">
      <Split picture={<Blueprint className="flex-1" room={made.room!} racks={made.racks} feeds={feeds.length === 2 ? SIDES : feeds} />}>
        <dl className="grid grid-cols-[auto_minmax(0,1fr)] gap-x-6 gap-y-2.5">
          {made.panels.map((p) => (
            <div key={p.id} className="contents">
              <dt className="mono text-ink-3">{p.source_name}</dt>
              <dd className="mono truncate">{p.name}</dd>
            </div>
          ))}
          <dt className="text-ink-3">{t("chain.level.circuit")}</dt>
          <dd className="tabular-nums">{made.circuits}</dd>
        </dl>
      </Split>
      <Foot back={back}>
        <button className="btn btn-primary" onClick={next} autoFocus>
          {t("action.next")}
        </button>
      </Foot>
    </div>
  );
}

function NewPower({ made, busy, setBusy, next, over, back }: Ways & { made: ReturnType<typeof useMade>; busy: boolean; setBusy: (on: boolean) => void }) {
  const { t } = useT();
  const qc = useQueryClient();
  const { build, set } = useBuild();
  const body = bodyOf(build, made.room!.id);
  const { ahead, refused, settled } = useBuildAhead(body);
  const { words, sum, problem } = useBuildWords();
  const [err, setErr] = useState<ApiError | null>(null);
  const shown = err ?? refused;
  const { fe, stray } = useFieldText(shown, words);
  const save = async (e: FormEvent) => {
    e.preventDefault();
    if (!body || !settled || busy) return;
    setBusy(true);
    setErr(null);
    try {
      await call(api.POST("/power/build", { body }));
      await Promise.all(["power-panels", "power-circuits", "power-sources", "power-chain", "overview"].map((k) => qc.invalidateQueries({ queryKey: [k] })));
      next();
    } catch (e) {
      setErr(e instanceof ApiError ? e : new ApiError(0, { status: 0, title: "", code: "internal", detail: String(e) }));
      setBusy(false);
    }
  };
  const fields = <BuildFields build={build} set={(v) => (setErr(null), set(v))} fe={fe} ink={sideInk} focus />;
  const others = stray();
  return (
    <form onSubmit={save} className="flex flex-col gap-4">
      <Split picture={<Blueprint className="flex-1" room={made.room!} racks={made.racks} feeds={SIDES.slice(0, build.ways)} />}>
        {fields}
        <p className={`mt-4 min-h-5 ${shown ? "text-bad" : "text-ink-3"}`} role="status">
          {shown ? others.map((x) => x.text).join(" ") || (shown.problem.fields?.length ? "" : problem(shown)) : ahead ? sum(ahead) : ""}
        </p>
      </Split>
      <Foot back={back} busy={busy}>
        <button type="button" className="btn btn-quiet" disabled={busy} onClick={over}>
          {t("setup.skip")}
        </button>
        <button className="btn btn-primary" disabled={!body || !settled || busy}>
          {t("setup.power.make")}
        </button>
      </Foot>
    </form>
  );
}
