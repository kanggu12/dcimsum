// ShellCopy copies the command that opens a shell on the device: as the user and through the hosts
// collection goes by. Who those are is told to operators only; a viewer's has the address alone.
import { useQuery } from "@tanstack/react-query";
import { SquareTerminal } from "lucide-react";
import { api, call, type S } from "../api/client";
import { useMe } from "../api/queries";
import { useT } from "../i18n";
import { copyText } from "../lib/copy";
import { sshCommand } from "../lib/ssh";
import { everywhere } from "../lib/where";
import { useToast } from "./Layer";

export function ShellCopy({ device: d, operator: asks }: { device: S["Device"]; operator: boolean }) {
  const { t } = useT();
  // The accounts and the hosts on the way are of no place.
  const me = useMe().data;
  const operator = asks && everywhere(me, "operator");
  const toast = useToast();
  const own = useQuery({ queryKey: ["device-credentials", d.id], queryFn: () => call(api.GET("/devices/{id}/credentials", { params: { path: { id: d.id } } })), enabled: operator });
  const creds = useQuery({ queryKey: ["credentials"], queryFn: () => call(api.GET("/credentials")), enabled: operator });
  const paths = useQuery({ queryKey: ["access-paths"], queryFn: () => call(api.GET("/access-paths")), enabled: operator && d.access_path_id != null });
  const userOf = (id: number | null | undefined) => creds.data?.items.find((c) => c.id === id)?.username || undefined;
  const hops = d.access_path_id == null ? [] : (paths.data?.items.find((p) => p.id === d.access_path_id)?.hops ?? []);
  // A gateway passes on what the server opens and no ssh of a person's: the address leads nowhere from where they are. The
  // path stands there, as beside the address of a BMC.
  if (d.gateways.some((g) => g.host)) return <span className="min-w-0 truncate font-sans text-xs text-ink-3" title={t("bmcctl.web.via", { path: d.access_path_name })}>{t("bmcctl.web.via", { path: d.access_path_name })}</span>;
  const text = sshCommand(
    { host: d.host_ip!, port: d.ssh_port ?? 22, user: userOf(own.data?.items.find((c) => c.purpose === "ssh")?.credential_id) },
    hops.map((h) => ({ host: h.host, port: h.port ?? 22, user: userOf(h.credential_id) })),
  );
  return (
    <button
      type="button"
      className="-my-0.5 flex size-5 flex-none items-center justify-center rounded-xs text-ink-3 hover:bg-[var(--hover)] hover:text-ink"
      onClick={() => void copyText(text).then((ok) => ok && toast(t("detail.ssh.copied", { command: text })))}
      aria-label={t("detail.ssh.copy")}
      title={`${t("detail.ssh.copy")}\n${text}`}
    >
      <SquareTerminal size={14} />
    </button>
  );
}
