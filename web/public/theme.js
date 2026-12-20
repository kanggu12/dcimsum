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
