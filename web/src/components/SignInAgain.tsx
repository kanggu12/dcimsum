// The sign-in over what is being written, when the session ended under it: the same person signs in here, and what was typed is
// still there to be saved. Another person has the sign-in page, and pages of their own.
import { useQueryClient } from "@tanstack/react-query";
import { useEffect, useState } from "react";
import { ApiError, api, call, type S } from "../api/client";
import { useInfo } from "../api/queries";
import { useT } from "../i18n";
import { base } from "../lib/base";
import { Field, PasswordField } from "./Fields";
import { Dialog } from "./Layer";
import { CodeField, useSecondLogin } from "./Second";

// watching is for a screen that nobody works at: there is nothing on it to save.
export function SignInAgain({ me, onOther, onClose, watching }: { me: S["Me"]; onOther: () => void; onClose: (done?: boolean) => void; watching?: boolean }) {
  const { t } = useT();
  const qc = useQueryClient();
  const { code, setCode, said } = useSecondLogin();
  const way = useInfo().data?.sign_in?.find((w) => w.id === me.user.provider_id);
  const [password, setPassword] = useState("");
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  // other is who came back from the provider in this one's place.
  const [other, setOther] = useState("");
  // Everything that was refused meanwhile is asked for again.
  const back = async () => {
    await qc.invalidateQueries();
    onClose(true);
  };
  const go = async (code?: string) => {
    if (busy || !password) return;
    setBusy(true);
    setError("");
    try {
      await call(api.POST("/auth/login", { body: { username: me.user.username, password, code } }));
      await back();
    } catch (err) {
      setError(said(err));
      if (err instanceof ApiError && err.code === "bad_login") setPassword("");
      setBusy(false);
    }
  };
  // The provider has a tab of its own, and back in this one it is seen whether it let them in.
  useEffect(() => {
    if (!way) return;
    const look = () => {
      if (document.visibilityState !== "visible") return;
      void call(api.GET("/auth/me")).then(
        (now) => (now.user.id === me.user.id ? void back() : setOther(now.user.display_name || now.user.username)),
        () => {},
      );
    };
    document.addEventListener("visibilitychange", look);
    window.addEventListener("focus", look);
    return () => {
      document.removeEventListener("visibilitychange", look);
      window.removeEventListener("focus", look);
    };
    // eslint-disable-next-line react-hooks/exhaustive-deps -- of one way and one person
  }, [way?.id]);
  return (
    <Dialog
      title={t("session.again")}
      onClose={() => onClose()}
      hold={() => busy}
      actions={
        <>
          <button className="btn btn-quiet mr-auto -ml-[13px]" onClick={onOther} disabled={busy}>
            {t("session.again.other")}
          </button>
          <button className="btn" onClick={() => onClose()} disabled={busy}>
            {t("action.cancel")}
          </button>
          {way ? (
            <a className="btn btn-primary" target="_blank" rel="noopener" href={`${base}/api/v1/auth/${way.kind}/${way.id}/start?next=/`}>
              {t("login.with", { name: way.name })}
            </a>
          ) : (
            // Of the form, so that Enter in it is a press of this.
            <button type="submit" form="sign-in-again" className="btn btn-primary" disabled={busy || !password || code === ""}>
              {t("login.submit")}
            </button>
          )}
        </>
      }
    >
      <div className="flex flex-col gap-4 pt-1">
        <p className="text-ink-2">{t(watching ? (way ? "session.again.watch_way" : "session.again.watch") : way ? "session.again.way" : "session.again.body")}</p>
        {other && (
          <p role="alert" className="flex items-start gap-2.5">
            <span className="dot dot-bad mt-1.5" />
            {t("session.again.not", { other, name: me.user.display_name || me.user.username })}
          </p>
        )}
        {!way && (
          <form
            id="sign-in-again"
            className="flex flex-col gap-4"
            onSubmit={(e) => {
              e.preventDefault();
              void go(code ?? undefined);
            }}
          >
            <Field label={t("login.username")}>{(id) => <input id={id} className="field" readOnly tabIndex={-1} autoComplete="username" value={me.user.username} />}</Field>
            <Field label={t("login.password")} error={code === null ? error : undefined}>
              {(id) => <PasswordField id={id} autoFocus autoComplete="current-password" value={password} onChange={(e) => setPassword(e.target.value)} aria-invalid={code === null && !!error} />}
            </Field>
            {code !== null && <CodeField value={code} onChange={setCode} onWhole={(v) => void go(v)} error={error} either focus busy={busy} />}
          </form>
        )}
      </div>
    </Dialog>
  );
}
