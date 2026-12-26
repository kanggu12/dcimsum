// Before the page is drawn: the theme last chosen in this browser (the app keeps it here as
// well as with the account), or the system's, so a reload does not flash the other one. A file
// of its own: the pages allow no script written into them.
(function () {
  var chosen = null;
  try {
    chosen = localStorage.getItem("dcimsum.theme");
  } catch (e) {
    // No storage (a locked-down browser): the system's theme, as for anyone who chose none.
  }
  var dark = chosen === "dark" || (chosen !== "light" && window.matchMedia("(prefers-color-scheme: dark)").matches);
  document.documentElement.dataset.theme = dark ? "dark" : "light";
})();

// Whether anything moves (src/lib/motion.ts), before the splash does.
(function () {
  var picked = null;
  try {
    picked = localStorage.getItem("dcimsum.motion");
  } catch (e) {
    // As the system asks, then.
  }
  if (picked === "off" || (picked !== "on" && window.matchMedia("(prefers-reduced-motion: reduce)").matches)) document.documentElement.dataset.calm = "";
})();

// The words of the language that will be shown, asked for at once: the app's script would come to it last.
(function () {
  var at = document.currentScript.dataset, l;
  try { l = localStorage.getItem("dcimsum.locale"); } catch (e) {}
  if (l !== "en" && l !== "ko") l = navigator.language.toLowerCase().indexOf("ko") === 0 ? "ko" : "en";
  if (!at[l]) return;
  var link = document.createElement("link");
  link.rel = "modulepreload";
  link.crossOrigin = "";
  link.href = at[l];
  document.head.appendChild(link);
})();
