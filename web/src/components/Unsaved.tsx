// The question a form asks before it is closed with changes that are not saved: by its Cancel, by
// Escape, by a link or the back button, and by the choice of another form in its place.
import { useState, type ReactNode } from "react";
import { useT } from "../i18n";
import { Dialog } from "./Layer";
import { useLeaveGuard } from "./Leave";

export type Unsaved = {
  // hold keeps the form open while its save is on its way, and asks first when it has changes.
  hold: () => boolean;
  // close closes it, after the question where there is something to lose.
  close: () => void;
  // swap puts something else in its place, after the same question.
  swap: (go: () => void) => void;
  question: ReactNode;
};

// useUnsaved is that question for a form. ended says that the form was saved: the page may go to
// what was saved without asking.
export function useUnsaved(dirty: boolean, busy: boolean, onClose: () => void, ended?: () => boolean): Unsaved {
  const { t } = useT();
  // go and stay are set when a link or the back button asked, and carry on or stop that navigation.
  const [leaving, setLeaving] = useState<{ go?: () => void; stay?: () => void; swap?: boolean } | null>(null);
  // While the save is on its way nothing asks: whether to leave without saving was a question
  // about a save that went through anyway.
  useLeaveGuard(
    () => dirty && !busy && !ended?.(),
    (go, stay) => setLeaving({ go, stay }),
    { saving: () => busy },
  );
  const hold = () => {
    if (busy) return true;
    if (dirty) setLeaving({});
    return dirty;
  };
  const stay = () => (leaving?.stay?.(), setLeaving(null));
  return {
    hold,
    close: () => {
      if (!hold()) onClose();
    },
    swap: (go) => (dirty ? setLeaving({ go, swap: true }) : go()),
    question: leaving && (
      <Dialog
        title={t("unsaved.title")}
        onClose={stay}
        actions={
          <>
            <button className="btn" onClick={stay} autoFocus>
              {t("unsaved.stay")}
            </button>
            <button className="btn btn-primary btn-danger" onClick={() => (setLeaving(null), leaving.go?.(), !leaving.swap && onClose())}>
              {t("unsaved.leave")}
            </button>
          </>
        }
      >
        {t("unsaved.body")}
      </Dialog>
    ),
  };
}
