// The ways into a machine that are left where its shell does not answer: the serial port and the screen, which its BMC has. Somebody
// who is told at night that SSH is gone is looking for just these.
import { useQuery } from "@tanstack/react-query";
import { Monitor } from "lucide-react";
import { ask } from "../../api/ask";
import { useT } from "../../i18n";
import { hasWay } from "../../lib/ways";
import { useConsoles } from "./Dock";
import { kindIcon } from "./Pane";
import { ScreenOpen, useScreen } from "./ScreenOpen";

export function OtherWays({ device }: { device: number }) {
  const { t } = useT();
  const consoles = useConsoles();
  const d = useQuery(ask.device(device)).data;
  const screen = useScreen({ id: device });
  if (!consoles || !d || !hasWay(d, "bmc")) return null;
  const Serial = kindIcon.serial;
  return (
    <>
      {/* IPMI goes through no jump host. */}
      {!d.bmc_behind_hosts && (
        <button className="btn" onClick={() => consoles.open(d, "serial")}>
          <Serial size={14} /> {t("console.kind.serial")}
        </button>
      )}
      <button className="btn" disabled={screen.busy} onClick={() => screen.open()}>
        <Monitor size={14} /> {t("console.go.screen")}
      </button>
      {screen.asking && <ScreenOpen device={d} error={screen.error} onClose={screen.close} />}
    </>
  );
}
