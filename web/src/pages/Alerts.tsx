// Alerts: where issues are told to people who are not looking at these pages. Two parts under one
// head: the channels with what each tells of, and the log of what was sent. Admins change them, as the
// addresses decide where what is wrong with the site goes; operators read what is told and when.
import { useQuery } from "@tanstack/react-query";
import { Plus } from "lucide-react";
import { useState } from "react";
import { Navigate, Route, Routes, useLocation } from "react-router";
import { api, call, type S } from "../api/client";
import { PageHead } from "../components/Bits";
import { can } from "../components/Header";
import { SkButton } from "../components/Skeleton";
import { Tabs } from "../components/Tabs";
import { useT } from "../i18n";
import { Channels } from "./alerts/Channels";
import { Sends } from "./alerts/Sends";

export default function Alerts({ me }: { me: S["Me"] }) {
  const admin = can(me, "admin");
  const { t } = useT();
  const onLog = useLocation().pathname.startsWith("/alerts/log");
  const [adding, setAdding] = useState(false);
  const list = useQuery({ queryKey: ["alert-channels"], queryFn: () => call(api.GET("/alert-channels")) });
  const items = list.data?.items ?? [];
  // A channel whose last message did not get through is what needs someone here.
  const failing = items.filter((c) => c.enabled && c.last_error).length;
  return (
    <>
      <PageHead
        title={t("alerts.title")}
        facts={
          failing > 0 && (
            <span className="inline-flex items-center gap-2 text-bad">
              <span className="dot dot-bad" />
              {t("alerts.failing", { n: failing })}
            </span>
          )
        }
        actions={
          // As on the access page: the empty list has the button itself, and while the list is on
          // its way a block holds its place.
          admin && !onLog &&
          (!list.data
            ? !list.error && <SkButton w={110} />
            : items.length > 0 && (
                <button className="btn btn-primary" onClick={() => setAdding(true)}>
                  <Plus size={14} /> {t("alerts.add")}
                </button>
              ))
        }
      />
      <Tabs
        label={t("alerts.title")}
        items={[
          { to: "/alerts", end: true, label: t("alerts.tab.channels"), badge: items.length > 0 && <span className="text-xs text-ink-3">{items.length}</span> },
          { to: "/alerts/log", label: t("alerts.tab.log") },
        ]}
      />
      <Routes>
        <Route index element={<Channels list={list} adding={adding} onAdd={() => setAdding(true)} onAdded={() => setAdding(false)} admin={admin} />} />
        <Route path="log" element={<Sends channels={items} admin={admin} />} />
        <Route path="*" element={<Navigate to="/alerts" replace />} />
      </Routes>
    </>
  );
}
