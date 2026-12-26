// What dcimsum is, at the foot of every page and of the account's menu: the mark and the version that runs, its license,
// and the way to where it is made.
import type { ReactNode } from "react";
import { useInfo } from "../api/queries";
import { useT } from "../i18n";
import { project } from "../lib/project";
import { Logo } from "./Logo";

// GitHub's own mark, which it gives for links to what is there.
export function GitHubMark({ size = 16 }: { size?: number }) {
  return (
    <svg width={size} height={size} viewBox="0 0 98 98" aria-hidden="true" className="flex-none">
      <path
        fill="currentColor"
        fillRule="evenodd"
        clipRule="evenodd"
        d="M48.854 0C21.839 0 0 22 0 49.217c0 21.756 13.993 40.172 33.405 46.69 2.427.49 3.316-1.059 3.316-2.362 0-1.141-.08-5.052-.08-9.127-13.59 2.934-16.42-5.867-16.42-5.867-2.184-5.704-5.42-7.17-5.42-7.17-4.448-3.015.324-3.015.324-3.015 4.934.326 7.523 5.052 7.523 5.052 4.367 7.496 11.404 5.378 14.235 4.074.404-3.178 1.699-5.378 3.074-6.6-10.839-1.141-22.243-5.378-22.243-24.283 0-5.378 1.94-9.778 5.014-13.2-.485-1.222-2.184-6.275.486-13.038 0 0 4.125-1.304 13.426 5.052a46.97 46.97 0 0 1 12.214-1.63c4.125 0 8.33.571 12.213 1.63 9.302-6.356 13.427-5.052 13.427-5.052 2.67 6.763.97 11.816.485 13.038 3.155 3.422 5.015 7.822 5.015 13.2 0 18.905-11.404 23.06-22.324 24.283 1.78 1.548 3.316 4.481 3.316 9.126 0 6.6-.08 11.897-.08 13.526 0 1.304.89 2.853 3.316 2.364 19.412-6.52 33.405-24.935 33.405-46.691C97.707 22 75.788 0 48.854 0z"
      />
    </svg>
  );
}

// Out is a link that leaves the app, in a tab of its own: what is open here stays.
export const Out = ({ to, className = "", title, children }: { to: string; className?: string; title?: string; children: ReactNode }) => (
  <a href={to} target="_blank" rel="noopener noreferrer" className={className} title={title} aria-label={title}>
    {children}
  </a>
);

// Footer is the last line of every page. It stands at the window's foot under a short page.
export function Footer() {
  const { t } = useT();
  const version = useInfo().data?.version;
  const link = "whitespace-nowrap transition-colors duration-150 hover:text-ink";
  return (
    <footer className="frame flex-none">
      <div className="foot flex min-h-12 flex-wrap items-center gap-x-5 gap-y-1.5 border-t border-line-soft py-3 text-xs text-ink-3">
        <span className="flex items-center gap-2">
          {/* Pulled back by what the mark keeps clear in its box: its baskets stand on the page's left edge, as in the bar. */}
          <span className="-ml-[2px] flex-none">
            <Logo size={18} />
          </span>
          <span className="font-semibold tracking-tight text-ink-2">dcimsum</span>
          {version && (
            <Out to={project.notes(version)} className={`mono ${link}`} title={t("project.notes_of", { version })}>
              {version}
            </Out>
          )}
        </span>
        <Out to={project.license} className={link}>
          {t("project.license")}
        </Out>
        <span className="flex flex-wrap items-center gap-x-5 gap-y-1.5 sm:ml-auto">
          <Out to={project.docs} className={link}>
            {t("project.docs")}
          </Out>
          <Out to={project.bug} className={link}>
            {t("project.bug")}
          </Out>
          <Out to={project.repo} className={`flex items-center gap-1.5 ${link}`}>
            <GitHubMark size={14} /> GitHub
          </Out>
        </span>
      </div>
    </footer>
  );
}

// Imprint is the same in one line in the middle, for a page before anyone has signed in.
export function Imprint() {
  const { t } = useT();
  const version = useInfo().data?.version;
  const link = "whitespace-nowrap transition-colors duration-150 hover:text-ink";
  return (
    <footer className="flex flex-wrap items-center justify-center gap-x-5 gap-y-1.5 px-4 py-5 text-xs text-ink-3">
      <span className="flex items-baseline gap-2">
        <span className="font-semibold tracking-tight text-ink-2">dcimsum</span>
        {version && <span className="mono">{version}</span>}
      </span>
      <Out to={project.license} className={link}>
        {t("project.license")}
      </Out>
      <Out to={project.repo} className={`flex items-center gap-1.5 ${link}`}>
        <GitHubMark size={14} /> GitHub
      </Out>
    </footer>
  );
}

// About is the same at the foot of the account's menu: a band of its own from side to side of the card.
export function About() {
  const { t } = useT();
  const version = useInfo().data?.version;
  return (
    <div className="about -mx-2.5 mt-2 -mb-2.5 flex items-center gap-3 border-t border-line px-[22px] py-3.5">
      <span className="-ml-[3px] flex-none">
        <Logo size={32} />
      </span>
      <div className="min-w-0 flex-1 leading-[18px]">
        <div className="flex items-baseline gap-2">
          <span className="font-semibold tracking-tight">dcimsum</span>
          {version && <span className="mono truncate text-xs text-ink-2">{version}</span>}
        </div>
        <div className="flex gap-x-2.5 text-xs text-ink-3">
          {version && (
            <Out to={project.notes(version)} className="whitespace-nowrap hover:text-ink">
              {t("project.notes")}
            </Out>
          )}
          <Out to={project.license} className="whitespace-nowrap hover:text-ink">
            {t("project.license")}
          </Out>
        </div>
      </div>
      <Out to={project.repo} className="btn btn-icon flex-none" title={t("project.repo")}>
        <GitHubMark size={16} />
      </Out>
    </div>
  );
}
