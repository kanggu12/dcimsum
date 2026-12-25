// Access: how dcimsum gets into devices. Seven parts under one head: the credentials it signs in
// with, the rules that give credentials to devices, the hosts it goes through, the gateways in other networks, the host keys and
// certificates it trusts, the stores that secrets may be in, and how SNMP devices of other makers are read. Operators read all of it; only admins change it.
import { useQuery } from "@tanstack/react-query";
import { Plus } from "lucide-react";
import { useEffect, useState } from "react";
import { Link, Navigate, Route, Routes, useLocation, useNavigate } from "react-router";
import { api, call, type S } from "../api/client";
import { PageHead } from "../components/Bits";
import { SkButton } from "../components/Skeleton";
import { can } from "../components/Header";
import { Tabs } from "../components/Tabs";
import { useT } from "../i18n";
import { Credentials, purposes } from "./access/Credentials";
import { Gateways } from "./access/Gateways";
import { Keys } from "./access/Keys";
import { Paths } from "./access/Paths";
import { Paused, usePaused } from "./access/Paused";
import { Rules } from "./access/Rules";
import { Definitions, ImportButton } from "./access/Definitions";
import { Stores } from "./access/Stores";
import type { Input as DefinitionInput } from "../lib/snmpdefs";

const parts = ["credentials", "rules", "paths", "gateways", "keys", "stores", "snmp"] as const;
type Part = (typeof parts)[number];

// Count is a quiet number beside a tab's name.
function Count({ n }: { n?: number }) {
  return n ? <span className="text-xs text-ink-3">{n}</span> : null;
}

export default function Access({ me }: { me: S["Me"] }) {
  const { t } = useT();
  const loc = useLocation();
  const part: Part = parts.find((p) => loc.pathname.startsWith(`/access/${p}`)) ?? "credentials";
  const [adding, setAdding] = useState<Part | null>(null);
  // A definition out of a file, which opens the form of a new one.
  const [given, setGiven] = useState<DefinitionInput | null>(null);
  const admin = can(me, "admin");
  const nav = useNavigate();
  // A link from elsewhere (a device that has no credential) opens the new one of its part with
  // ?new=1, a new rule aimed at that device with &device= and &purpose=. Closing it takes the
  // words out of the address, so that going back does not open it again.
  const search = new URLSearchParams(loc.search);
  const aim = { device: Number(search.get("device")) || 0, purpose: purposes.find((w) => w === search.get("purpose")) ?? "ssh" };
  useEffect(() => {
    if (admin && search.get("new") === "1" && part !== "keys") setAdding(part);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [loc.search, part]);
  const added = () => {
    setAdding(null);
    if (loc.search) nav(loc.pathname, { replace: true });
  };

  const creds = useQuery({ queryKey: ["credentials"], queryFn: () => call(api.GET("/credentials")) });
  const rules = useQuery({ queryKey: ["credential-rules"], queryFn: () => call(api.GET("/credential-rules")) });
  const paths = useQuery({ queryKey: ["access-paths"], queryFn: () => call(api.GET("/access-paths")) });
  const gateways = useQuery({ queryKey: ["gateways"], queryFn: () => call(api.GET("/gateways")) });
  const hostKeys = useQuery({ queryKey: ["host-keys"], queryFn: () => call(api.GET("/host-keys")) });
  const stores = useQuery({ queryKey: ["secret-stores"], queryFn: () => call(api.GET("/secret-stores")) });
  const definitions = useQuery({ queryKey: ["snmp-definitions"], queryFn: () => call(api.GET("/snmp/definitions")) });
  const pins = useQuery({ queryKey: ["tls-pins"], queryFn: () => call(api.GET("/tls-pins")) });
  // A changed key stops collection from its address until an admin decides: it is the one
  // thing on these pages that needs someone, so it is said in the head of every part.
  const changed = (hostKeys.data?.items ?? []).filter((k) => k.state === "changed").length + (pins.data?.items ?? []).filter((k) => k.state === "changed").length;
  // So does a credential its devices refuse: the collection that stopped for it is not a failure
  // anyone sees, as nothing is tried.
  const paused = usePaused().data?.items ?? [];
  const pausedOn = new Set(paused.map((p) => p.device_id)).size;
  // A store that does not give what credentials have in it stops the collection with them.
  const silent = (stores.data?.items ?? []).filter((x) => x.error).length;
  // A gateway that is away keeps the devices behind it from being read.
  const away = (gateways.data?.items ?? []).filter((g) => !g.linked && g.devices > 0).length;
  // The list of the part open, whose length decides the head's button.
  const partList = part === "credentials" ? creds : part === "rules" ? rules : part === "stores" ? stores : part === "snmp" ? definitions : part === "gateways" ? gateways : paths;

  return (
    <>
      <PageHead
        title={t("access.title")}
        facts={
          (changed > 0 || (pausedOn > 0 && part !== "credentials")) && <>
            {changed > 0 && (
              <Link to="/access/keys" className="inline-flex items-start gap-2 text-bad hover:underline">
                <span className="dot dot-bad mt-1.5" />
                {t("access.keys_changed", { n: changed })}
              </Link>
            )}
            {pausedOn > 0 && part !== "credentials" && (
              <Link to="/access/credentials" className="inline-flex items-start gap-2 text-warn hover:underline">
                <span className="dot dot-warn mt-1.5" />
                {t("access.paused.head", { n: pausedOn })}
              </Link>
            )}
          </>
        }
        actions={
          // One primary button on a screen: with nothing in this part yet, the empty list's own
          // button is the one. Shown once the list is read: shown while it was on its way, it
          // went again when the list came back empty.
          // While it is on its way, a button's place holds the head's height on a phone, where
          // the button goes under the title: it is not a button, and nothing can be pressed.
          admin &&
          part !== "keys" &&
          (!partList.data ? (
            // Not when it could not be read: the part says so, and there is nothing to wait for.
            !partList.error && <SkButton w={140} />
          ) : (
            partList.data.items.length > 0 && (
              <>
                {part === "snmp" && <ImportButton onRead={setGiven} />}
                <button className="btn btn-primary" onClick={() => setAdding(part)}>
                  <Plus size={14} /> {t(`access.add.${part}`)}
                </button>
              </>
            )
          ))
        }
      />
      <Tabs
        pairs
        label={t("access.title")}
        items={[
          { to: "/access/credentials", label: t("access.tab.credentials"), badge: <Count n={creds.data?.items.length} /> },
          { to: "/access/rules", label: t("access.tab.rules"), badge: <Count n={rules.data?.items.length} /> },
          { to: "/access/paths", label: t("access.tab.paths"), badge: <Count n={paths.data?.items.length} /> },
          { to: "/access/gateways", label: t("access.tab.gateways"), badge: away > 0 ? <span className="tag tag-bad">{away}</span> : <Count n={gateways.data?.items.length} /> },
          {
            to: "/access/keys",
            label: t("access.tab.keys"),
            badge: changed > 0 ? <span className="tag tag-bad">{changed}</span> : <Count n={(hostKeys.data?.items.length ?? 0) + (pins.data?.items.length ?? 0)} />,
          },
          {
            to: "/access/stores",
            label: t("access.tab.stores"),
            badge: silent > 0 ? <span className="tag tag-bad">{silent}</span> : <Count n={stores.data?.items.length} />,
          },
          { to: "/access/snmp", label: t("access.tab.snmp"), badge: <Count n={definitions.data?.items.length} /> },
        ]}
      />
      {part === "credentials" && paused.length > 0 && <Paused items={paused} />}
      <Routes>
        <Route index element={<Navigate to="credentials" replace />} />
        <Route path="credentials" element={<Credentials me={me} list={creds} adding={adding === "credentials"} onAdded={added} onAdd={() => setAdding("credentials")} />} />
        <Route
          path="rules"
          element={
            <Rules
              me={me}
              list={rules}
              creds={creds.data?.items ?? []}
              // A rule gives a credential: with none there is nothing it could give, and the first step is one.
              onFirst={creds.data?.items.length === 0 ? () => (setAdding("credentials"), nav("/access/credentials")) : undefined}
              adding={adding === "rules"}
              aim={aim.device ? aim : undefined}
              onAdded={added}
              onAdd={() => setAdding("rules")}
            />
          }
        />
        <Route path="paths" element={<Paths me={me} list={paths} gateways={gateways.data?.items ?? []} creds={creds.data?.items ?? []} adding={adding === "paths"} onAdded={() => setAdding(null)} onAdd={() => setAdding("paths")} />} />
        <Route path="gateways" element={<Gateways me={me} list={gateways} adding={adding === "gateways"} onAdded={() => setAdding(null)} onAdd={() => setAdding("gateways")} />} />
        <Route path="stores" element={<Stores me={me} list={stores} adding={adding === "stores"} onAdded={() => setAdding(null)} onAdd={() => setAdding("stores")} />} />
        <Route
          path="snmp"
          element={
            <Definitions me={me} device={aim.device} list={definitions} adding={adding === "snmp"} given={given} onAdd={() => setAdding("snmp")} onImport={<ImportButton onRead={setGiven} />} onAdded={() => (setAdding(null), setGiven(null))} />
          }
        />
        <Route path="keys" element={<Keys me={me} hostKeys={hostKeys} pins={pins} />} />
        <Route path="*" element={<Navigate to="/access/credentials" replace />} />
      </Routes>
    </>
  );
}
