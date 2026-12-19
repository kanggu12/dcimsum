// copyText puts text on the clipboard and says whether it went. On a page served over plain HTTP,
// as many installations inside a company are, the browser has no clipboard to write to, and a text
// area that is selected and copied does the same.
export async function copyText(text: string): Promise<boolean> {
  if (navigator.clipboard && window.isSecureContext) {
    try {
      await navigator.clipboard.writeText(text);
      return true;
    } catch {
      // Refused, as a browser may: the old way is tried.
    }
  }
  const was = document.activeElement as HTMLElement | null;
  const ta = document.createElement("textarea");
  ta.value = text;
  ta.style.cssText = "position:fixed;top:0;opacity:0";
  // In the open dialog, if there is one: focus that leaves it is fetched back before the copy.
  (document.querySelector("[aria-modal=true]") ?? document.body).appendChild(ta);
  ta.select();
  const ok = document.execCommand("copy");
  ta.remove();
  was?.focus({ preventScroll: true });
  return ok;
}
