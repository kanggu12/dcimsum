// What is asked when somebody else saved the same thing first, and both changed the same of it. Where each changed something else, the
// two go together with nobody asked, and it is said that they did.
import { useEffect, useRef } from "react";
import { useT } from "../i18n";
import { Dialog, useToast } from "./Layer";

// onKeep says whether it was saved.
export function Conflict({ asks, onKeep, onTake, onClose }: { asks: boolean; onKeep: () => Promise<boolean>; onTake: () => void; onClose: () => void }) {
  const { t } = useT();
  const toast = useToast();
  const kept = useRef(false);
  useEffect(() => {
    if (asks || kept.current) return;
    kept.current = true;
    void onKeep().then((saved) => saved && toast(t("conflict.merged")));
    // eslint-disable-next-line react-hooks/exhaustive-deps -- once for each time that it is there
  }, [asks]);
  if (!asks) return null;
  return (
    // Escape or a click beside it only closes the question: taking the newer version threw away what was typed, on a key that
    // means "not now".
    <Dialog
      title={t("conflict.title")}
      onClose={onClose}
      actions={
        <>
          <button className="btn" onClick={onTake}>
            {t("action.take_theirs")}
          </button>
          <button className="btn btn-primary" onClick={() => void onKeep()}>
            {t("action.keep_mine")}
          </button>
        </>
      }
    >
      {t("conflict.body")}
    </Dialog>
  );
}
