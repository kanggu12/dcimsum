// Before the page is drawn: the theme last chosen in this browser (the app keeps it here as
// well as with the account), or the system's, so a reload does not flash the other one. A file
// of its own: the pages allow no script written into them.
(function () {
  try {
    var v = localStorage.getItem("dcimsum.theme");
    var dark = v === "dark" || (v !== "light" && window.matchMedia("(prefers-color-scheme: dark)").matches);
    document.documentElement.dataset.theme = dark ? "dark" : "light";
  } catch (e) {
    // No storage (a locked-down browser): the light desk, and the app sets the rest.
  }
})();
