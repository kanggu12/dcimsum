// The way to a BMC's own web page: a sign beside its address. Where the BMC is behind jump hosts there
// is none, as a browser goes through no host: a link there opened a page that never came. The path it is
// behind stands there instead.
import { ExternalLink } from "lucide-react";
import type { S } from "../api/client";
import { useT } from "../i18n";
import { behindHosts, webPage } from "../lib/bmc";

export function BmcPage({ device: d }: { device: S["Device"] }) {
  const { t } = useT();
  if (behindHosts(d))
    return (
      <span className="min-w-0 truncate font-sans text-xs text-ink-3" title={t("bmcctl.web.behind", { path: d.bmc_access_path_name })}>
        {t("bmcctl.web.via", { path: d.bmc_access_path_name })}
      </span>
    );
  return (
    <a
      href={webPage(d)}
      target="_blank"
      rel="noopener noreferrer"
      className="-my-0.5 flex size-5 flex-none items-center justify-center rounded-xs text-ink-3 hover:bg-[var(--hover)] hover:text-ink"
      aria-label={t("bmcctl.web")}
      title={t("bmcctl.web")}
      onClick={(e) => e.stopPropagation()}
    >
      <ExternalLink size={14} />
    </a>
  );
}

// NoBmcPage says why there is no way, in the place of it.
export function NoBmcPage({ device: d }: { device: S["Device"] }) {
  const { t } = useT();
  return behindHosts(d) ? <span className="text-ink-3">{t("bmcctl.web.behind", { path: d.bmc_access_path_name })}</span> : null;
}
