// A small picture of what kind of thing a device is, in the colour of the words beside it: kinds
// are told apart by shape, as colour says how a device is doing.
import { Box, Cable, Database, EthernetPort, Plug, Server, type LucideIcon } from "lucide-react";
import { useT } from "../i18n";

const icons: Record<string, LucideIcon> = { server: Server, switch: EthernetPort, storage: Database, pdu: Plug, patch_panel: Cable, other: Box };

export function KindIcon({ kind, size = 13, className = "" }: { kind: string; size?: number; className?: string }) {
  const { t } = useT();
  const Icon = icons[kind] ?? Box;
  return (
    <span className={`inline-flex flex-none items-center ${className}`} title={t(`kind.${kind}`)}>
      <Icon size={size} aria-hidden="true" />
    </span>
  );
}
