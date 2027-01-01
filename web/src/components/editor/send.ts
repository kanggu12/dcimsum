// Pictures that are put into a text: drawn smaller where they are larger than a screen needs, sent, and shown in their place.
import { type EditorView } from "prosemirror-view";
import { type RefObject } from "react";
import { api, call } from "../../api/client";
import { useT } from "../../i18n";
import { base64 } from "../../lib/file";
import { shrink } from "../../lib/shrink";
import { useProblemText } from "../Bits";
import { useToast } from "../Layer";
import { schema } from "./schema";
import { place, placeOf, put, sending } from "./setup";

// useSend gives what sends files one after another, as a phone has the memory to draw one large photo at a time. at is where
// they were dropped; without it they go to where the cursor is.
export function useSend(view: RefObject<EditorView | null>) {
  const { t } = useT();
  const toast = useToast();
  const problem = useProblemText();
  return async (files: File[], at?: number) => {
    for (const f of files) {
      const v = view.current;
      if (!v) return;
      const id = {};
      const el = document.createElement("span");
      el.className = "write-sending skeleton";
      el.setAttribute("role", "status");
      el.setAttribute("aria-label", t("write.picture.sending"));
      v.dispatch(v.state.tr.setMeta(sending, { add: { id, pos: at ?? v.state.selection.to, el } }));
      let src = "";
      try {
        const small = await shrink(f).catch(() => null);
        if (small) src = (await call(api.POST("/pictures", { body: { file: await base64(small) } }))).src;
        else toast(t("photos.unreadable", { name: f.name }), "bad");
      } catch (e) {
        toast(t("photos.failed", { name: f.name, why: problem(e) }), "bad");
      }
      // The sheet may be closed by now.
      if (v.isDestroyed) return;
      const pos = placeOf(v.state, id);
      const here = pos !== null && v.state.selection.empty && v.state.selection.from === pos;
      const away = v.state.tr.setMeta(sending, { remove: id });
      if (!src || pos === null) {
        v.dispatch(away);
        // One that could not be stored stops the rest: the next would fail for the same reason.
        if (!src) return;
        continue;
      }
      const node = schema.nodes.picture.create({ src });
      v.dispatch(away);
      if (here) v.dispatch(put(v.state, node));
      else {
        // Whoever writes on elsewhere meanwhile stays there.
        const tr = v.state.tr;
        place(tr, pos, node);
        v.dispatch(tr);
      }
    }
  };
}
