// A small picture of what kind of thing a device is, in the colour of the words beside it: kinds
// are told apart by shape, as colour says how a device is doing.
import { Box, Cable, Database, EthernetPort, Plug, Server, type LucideIcon } from "lucide-react";
import { useT } from "../i18n";

const icons: Record<string, LucideIcon> = { server: Server, switch: EthernetPort, storage: Database, pdu: Plug, patch_panel: Cable, other: Box };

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
