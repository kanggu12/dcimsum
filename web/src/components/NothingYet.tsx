// NothingYet stands on a page that lives on what is collected while nothing has been: the next step
// is a device, and once there is one, the access to it. A new installation was told that its
// devices had no faults, and offered the access before there was anything to reach.
import { Link } from "react-router";
import type { S } from "../api/client";
import { useT } from "../i18n";
import { Empty } from "./Bits";
import { can } from "./Header";
import { noneFor } from "../lib/where";

export function NothingYet({ me, devices, words }: { me: S["Me"]; devices: number; words: string }) {
  const { t } = useT();
  if (devices === 0)
    return (
      <Empty
        of="devices"
        title={t(noneFor(me, "devices.none"))}
        action={
          <Link to="/devices" className="btn">
            {t("jobs.to_devices")}
          </Link>
        }
      />
    );
  return (
    <Empty
      of="readings"
      title={words}
      action={
        // The access pages are an admin's to change.
        can(me, "admin") ? (
          <Link to="/access" className="btn">
            {t("detail.state.access")}
          </Link>
        ) : undefined
      }
    />
  );
}
