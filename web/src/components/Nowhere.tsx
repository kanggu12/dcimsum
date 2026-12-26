// What stands at an address that has no page for who is signed in: one that nothing is at, or a page that is not open to
// them. The address stays as it was, to be read again or asked about: the overview in its place told nobody that the link
// they were sent did not work.
import { Link, useLocation } from "react-router";
import { useT } from "../i18n";
import type { S } from "../api/client";
import { Empty, PageHead } from "./Bits";
import { mayGo, more } from "./Header";

export function Nowhere({ me, page }: { me: S["Me"]; page?: string }) {
  const { t } = useT();
  const { pathname } = useLocation();
  // A page of the menu that is not in the menu of this person. Which pages there are is no secret; what is on them is.
  const closed = page ?? more.find((i) => (pathname === i.to || pathname.startsWith(`${i.to}/`)) && !mayGo(me, i))?.key;
  return (
    <>
      <PageHead title={closed ? t(closed) : t("nowhere.title")} />
      <div className="panel">
        <Empty
          of="gone"
          title={
            <span className="flex flex-col items-center gap-1.5">
              <span className="text-ink">{t(closed ? "nowhere.closed" : "nowhere.none")}</span>
              {!closed && <span className="mono max-w-[560px] [overflow-wrap:anywhere]">{pathname}</span>}
            </span>
          }
          action={
            <Link to="/" className="btn">
              {t("nowhere.home")}
            </Link>
          }
        />
      </div>
    </>
  );
}
