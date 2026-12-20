// The press that puts the selected devices beside each other, in the bar of what can be done with
// them. With one device, or more than fit beside each other, it is off and says what it takes.
import { Columns2 } from "lucide-react";
import { Link } from "react-router";
import { useT } from "../i18n";
import { MOST, comparePath } from "../lib/compare";

export function CompareButton({ ids, className = "", iconClass = "" }: { ids: number[]; className?: string; iconClass?: string }) {
  const { t } = useT();
  const inside = (
    <>
      <Columns2 size={14} className={iconClass} /> {t("compare.action")}
    </>
  );
  if (ids.length < 2 || ids.length > MOST)
    return (
      <button className={`btn ${className}`} disabled title={t("compare.action.few")}>
        {inside}
      </button>
    );
  return (
    <Link to={comparePath(ids)} className={`btn ${className}`}>
      {inside}
    </Link>
  );
}
