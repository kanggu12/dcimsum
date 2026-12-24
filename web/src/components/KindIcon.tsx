// A small picture of what kind of thing a device is, in the colour of the words beside it: kinds
// are told apart by shape, as colour says how a device is doing.
import { AirVent, BatteryCharging, Box, Cable, Database, EthernetPort, Plug, Radar, Server, type LucideIcon } from "lucide-react";
import { useT } from "../i18n";

// A UPS, a cooling unit and a sensor have the pictures they have on the plan.
const icons: Record<string, LucideIcon> = { server: Server, switch: EthernetPort, storage: Database, pdu: Plug, ups: BatteryCharging, cooling: AirVent, sensor: Radar, patch_panel: Cable, other: Box };

// With plain it has no words of its own: the kind's name stands beside it.
export function KindIcon({ kind, size = 14, className = "", plain }: { kind: string; size?: number; className?: string; plain?: boolean }) {
  const { t } = useT();
  const Icon = icons[kind] ?? Box;
  return (
    <span className={`inline-flex flex-none items-center ${className}`} title={plain ? undefined : t(`kind.${kind}`)}>
      <Icon size={size} aria-hidden="true" />
    </span>
  );
}
