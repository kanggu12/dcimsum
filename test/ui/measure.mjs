// Layout checks for the web pages. test/ui/shots.mjs runs measure() in the page after each
// picture (page.evaluate(measure)) and gathers what it finds; scripts/shots.sh fails on any
// finding that ALLOW in shots.mjs does not name with its reason. test/ui/defects.html holds one
// planted fault for each check beside parts that are right, and shots.mjs measures it first: a
// check that misses its fault, or finds one in a right part, stops the run before any picture.
//
// What is looked for is what a person reads as a fault and a picture seen at a glance hides:
//   page-x    the page scrolls sideways
//   scroll-x  a box that scrolls sideways and is not a pane or in one (a table scrolls inside
//             its pane, nowhere else), or a table only a few pixels wider than its box
//   side      a button in a row of a table that is past the edge of the box the table scrolls in,
//             where nobody looks for it
//   spill     a box or words sticking out of the drawn box they are in
//   clip      words cut by the edge of a box, with no "..." at the cut; a field's text wider
//             than the field
//   fold      the words of a button or of a page in a menu bar on two lines, or a short name in
//             the window's bar cut with "..."
//   read      words too faint for what is behind them (under 4.5:1, or 3:1 when large), at the
//             worst of what can lie behind the glass they stand on
//   word      the name of a text in place of the text ("overview.drift.tile"): a page asks for
//             words nobody wrote, or that were taken out
//   covered   words with another box over them
//   layer     a floating layer (toast, menu, band) lying across the edge of a box under it;
//             a box wholly under the layer, one that holds the layer, what passes under a bar
//             at the window's edge, and what an open list or menu lies on are left out
//   glass     a floating layer over the page whose glass is too thin to read on (blur under
//             12 px or a face under .5)
//   scrim     what waits behind a dialog or sheet still in focus: a blur under 10 px, or a shade under .3
//   near      two parallel edges 1 to 9 px apart; panes side by side on a wide window 1 to 11.
//             Left out: the parts of one control, buttons of one group or tags of one list
//             6 to 8 px apart (or touching), a tag or small control 4 px or more from the lines over and under
//             it, cells of a ruled grid (one hairline between them), and a scrolled page
//             against the bar it passes under
//   label     the words of a button, tag or key more than 0.5 px off the middle of its frame,
//             up or down (the capitals, or the Korean ink, against the frame inside its
//             border), or the content of a centred button off its middle sideways
//   sign      a sign (an icon) of an odd size: in a box of an even height it stands half a pixel off
//             and looks blurred
//   pad       a pane whose padding is not the same on its four sides (the words' capitals at
//             the top and baseline at the foot; sides with content flush on the edge, a box or a
//             table run to it, left out;
//             the foot of a pane stretched to its neighbours' height counts only when it is
//             the tightest side; content set in the middle is held to its top and foot)
//   tight     the words of a table's cell nearer than 7 px to the line over or under their row
//             (their capitals at the top, their baseline at the foot)
//   row       panes on one row of unequal height
//   align     panes on one row whose lines across (a rule or a box's edge over most of the
//             pane's width) stand 1 to 40 px off each other, or whose headings 1 to 24 px off:
//             two lines meant as one that missed
//   hole      a grid of panes with empty cells on one side of its last row
//   level     things side by side on one line at different heights: words whose baselines and whose
//             middles both miss each other, a sign off the middle of the words beside it, or two
//             fields or buttons beside each other whose tops do
//   gap       panes over one another, or beside one another, with gaps of different sizes between them
//   start     a row of words with no faces (a page's tabs, a choice of a few, a quiet button at the start
//             of a sheet's foot) whose first word or sign begins off the edge of what is over it
//   column    rows over one another whose parts are the same and stand under nothing: the choices of two choices of a few,
//             or the buttons at the ends of the rows of a list
// It also returns facts compared across pictures afterwards: the height and side padding of
// each kind of button and the size of the sign in it (sizes), and the boxes that scroll sideways (scrolls).
//
// Drawings (svg, what carries data-drawing such as the rack elevation, pictures and progress
// bars) are left out: their parts stand where the thing they show puts them.
export function measure() {
  // Of the window as far as a page goes in it: what is kept for a scroll bar is no part of that, also where there is none.
  const W = Math.min(document.documentElement.clientWidth, Math.round(document.documentElement.getBoundingClientRect().width));
  const H = window.innerHeight;
  const wideWindow = W >= 1024;
  const findings = [];
  const keys = new Map();
  const sizes = [];
  const scrolls = [];

  // ---- naming, for the report
  const short = (e) => {
    if (!e || e.nodeType !== 1) return String(e);
    let s = e.tagName.toLowerCase();
    if (e.id) s += "#" + e.id;
    // Tailwind's variant and arbitrary classes (hover:..., w-[...]) say little here.
    const cls = typeof e.className === "string" ? e.className.trim().split(/\s+/).filter((c) => c && !/[:[\]/()]/.test(c)) : [];
    if (cls.length) s += "." + cls.slice(0, 4).join(".");
    const role = e.getAttribute("role");
    if (role) s += `[role=${role}]`;
    return s;
  };
  const path = (e) => {
    const p = e && e.parentElement;
    return (p && p !== document.body ? short(p) + " > " : "") + short(e);
  };
  const said = (e) => ((e && (e.innerText || e.textContent)) || "").trim().replace(/\s+/g, " ").slice(0, 40);
  // One finding per fault: the same pair in fifty rows of a table is one line with a count.
  const add = (check, what, detail, x, y) => {
    const key = check + "|" + what + "|" + detail;
    const had = keys.get(key);
    if (had) {
      had.n++;
      return;
    }
    const f = { check, what, detail, n: 1 };
    if (x !== undefined) f.at = [Math.round(x), Math.round(y + window.scrollY)];
    keys.set(key, f);
    findings.push(f);
  };

  // ---- styles and colours
  const styles = new Map();
  const cs = (e) => {
    let s = styles.get(e);
    if (!s) styles.set(e, (s = faced(e, getComputedStyle(e))));
    return s;
  };
  // The glass of the bar, of a pane with a list, of the list's foot and of the parts under the header is a sheet of its own
  // under what stands in them: to the eye it is their own face.
  const faced = (e, own) => {
    if (!e.matches(".bar, .panel, .list-foot, .jump")) return own;
    const sheet = getComputedStyle(e, "::before");
    if (sheet.content === "none" || sheet.position !== "absolute" || sheet.zIndex !== "-1") return own;
    const get = (s, k) => (k === "backgroundColor" || k === "backdropFilter" ? sheet[k] : typeof s[k] === "function" ? s[k].bind(s) : s[k]);
    return new Proxy(own, { get });
  };
  const px = (v) => parseFloat(v) || 0;
  // Any CSS colour (oklch, color-mix, color()) as sRGB and alpha, read back from a canvas.
  const cv = document.createElement("canvas");
  cv.width = cv.height = 1;
  const cx = cv.getContext("2d", { willReadFrequently: true });
  const colours = new Map();
  const rgba = (c) => {
    if (!c || c === "transparent" || c === "none") return [0, 0, 0, 0];
    let v = colours.get(c);
    if (v) return v;
    cx.clearRect(0, 0, 1, 1);
    cx.fillStyle = "rgba(0, 0, 0, 0)";
    cx.fillStyle = c;
    cx.fillRect(0, 0, 1, 1);
    const d = cx.getImageData(0, 0, 1, 1).data;
    v = [d[0], d[1], d[2], d[3] / 255];
    colours.set(c, v);
    return v;
  };
  const over = (top, under) => [0, 1, 2].map((i) => top[i] * top[3] + under[i] * (1 - top[3]));
  const far = (a, b) => Math.max(Math.abs(a[0] - b[0]), Math.abs(a[1] - b[1]), Math.abs(a[2] - b[2]));
  // A line or face is seen when it differs from what is behind it by this much in a channel
  // (the hairlines here differ by 15 or more; a hover wash by 10).
  const SEEN = 6;
  const desk = rgba(cs(document.documentElement).backgroundColor);
  const darkDesk = (desk[0] + desk[1] + desk[2]) / 3 < 128;
  const faces = new Map();
  // faceOf is the colour an element shows, laid over its parent's (glass taken as its tint).
  const faceOf = (e) => {
    if (!e || e === document.documentElement) return desk.slice(0, 3);
    let f = faces.get(e);
    if (f) return f;
    f = over(rgba(cs(e).backgroundColor), faceOf(e.parentElement));
    faces.set(e, f);
    return f;
  };
  const alphaOf = (e) => rgba(cs(e).backgroundColor)[3];
  // The shade under a menu, as the browser writes it.
  const softShade = (() => {
    const e = document.createElement("i");
    e.style.background = "var(--scrim-soft)";
    document.body.append(e);
    const c = getComputedStyle(e).backgroundColor;
    e.remove();
    return c;
  })();

  // ---- what is seen
  const shownCache = new Map();
  const shown = (e) => {
    if (!e || e === document.documentElement || e === document.body) return true;
    let v = shownCache.get(e);
    if (v !== undefined) return v;
    const s = cs(e);
    v = s.display !== "none" && s.visibility !== "hidden" && s.visibility !== "collapse" && px(s.opacity) > 0.02 && shown(e.parentElement);
    if (v && e.parentElement && e.parentElement.tagName === "DETAILS" && !e.parentElement.open && e.tagName !== "SUMMARY") v = false;
    shownCache.set(e, v);
    return v;
  };
  // (A meter drawn as a few boxes is one picture too: role=img says so.)
  const DRAWING = "svg, [data-drawing], [role=img], [role=progressbar]";
  const drawing = (e) => !!e.closest(DRAWING);
  const fixedish = (e) => cs(e).position === "fixed";
  // Where an element can be seen: inside every box around it that hides or scrolls what is
  // past its edges, and inside the window. A fixed element leaves the boxes around it.
  const windows = new Map();
  const VIEW = { l: 0, t: 0, r: W, b: H, sx: null, sy: null };
  // As wide as the page: a scroll bar beside it is left out (--scroll).
  const FULL = W - (parseFloat(getComputedStyle(document.documentElement).getPropertyValue("--scroll")) || 0) - 1;
  const windowOf = (e) => {
    if (!e || e === document.documentElement || e === document.body) return VIEW;
    let w = windows.get(e);
    if (w) return w;
    if (fixedish(e)) w = VIEW;
    else w = windowOf(e.parentElement);
    const s = cs(e);
    const x = s.overflowX !== "visible";
    const y = s.overflowY !== "visible";
    if (x || y) {
      const r = e.getBoundingClientRect();
      const bl = px(s.borderLeftWidth);
      const bt = px(s.borderTopWidth);
      w = {
        l: x ? Math.max(w.l, r.left + bl) : w.l,
        r: x ? Math.min(w.r, r.left + bl + e.clientWidth) : w.r,
        t: y ? Math.max(w.t, r.top + bt) : w.t,
        b: y ? Math.min(w.b, r.top + bt + e.clientHeight) : w.b,
        sx: x && s.overflowX !== "hidden" && s.overflowX !== "clip" && e.scrollWidth > e.clientWidth + 1 ? e : w.sx,
        sy: y && s.overflowY !== "hidden" && s.overflowY !== "clip" && e.scrollHeight > e.clientHeight + 1 ? e : w.sy,
      };
    }
    windows.set(e, w);
    return w;
  };
  const cut = (r, w) => ({ left: Math.max(r.left, w.l), right: Math.min(r.right, w.r), top: Math.max(r.top, w.t), bottom: Math.min(r.bottom, w.b) });
  // A line past the fold of a text cut at so many lines (line-clamp) is not drawn, though its box
  // is still there.
  const folded = (l, top) => {
    for (let e = l.host; e && e !== top; e = e.parentElement) {
      if (cs(e).webkitLineClamp !== "none" && l.r.top + l.r.height / 2 > e.getBoundingClientRect().bottom) return true;
    }
    return false;
  };
  const area = (r) => Math.max(0, r.right - r.left) * Math.max(0, r.bottom - r.top);
  const inside = (a, b, slack = 0.5) => a.left >= b.left - slack && a.right <= b.right + slack && a.top >= b.top - slack && a.bottom <= b.bottom + slack;
  const meets = (a, b) => Math.min(a.right, b.right) - Math.max(a.left, b.left) > 0.5 && Math.min(a.bottom, b.bottom) - Math.max(a.top, b.top) > 0.5;

  // Hit testing must see every box, also those that let clicks through (the toast's frame).
  const pe = document.createElement("style");
  pe.textContent = "*, *::before, *::after { pointer-events: auto !important; }";
  document.head.append(pe);

  const all = [...document.body.querySelectorAll("*")].filter((e) => !["SCRIPT", "STYLE", "LINK", "META", "TEMPLATE", "NOSCRIPT"].includes(e.tagName));
  const live = all.filter((e) => shown(e) && !drawing(e.parentElement || e));

  // ---- drawn: a box shows a face of its own or a border, else it is only a frame for others
  const drawnSides = (e) => {
    const s = cs(e);
    const behind = faceOf(e.parentElement);
    const mine = faceOf(e);
    const face = far(mine, behind) >= SEEN;
    const sides = {};
    for (const [k, K] of [["top", "Top"], ["bottom", "Bottom"], ["left", "Left"], ["right", "Right"]]) {
      const w = px(s["border" + K + "Width"]);
      const line = w > 0 && s["border" + K + "Style"] !== "none" && s["border" + K + "Style"] !== "hidden" && far(over(rgba(s["border" + K + "Color"]), behind), behind) >= SEEN;
      sides[k] = { face, line, w: line ? w : 0 };
    }
    // A shadow with no blur that only drops a line under or over the box (the 1px ground)
    // makes that edge one pixel thicker.
    if (s.boxShadow !== "none") {
      for (const one of s.boxShadow.split(/,(?![^(]*\))/)) {
        if (/inset/.test(one)) continue;
        const nums = one.replace(/(?:rgba?|oklch|oklab|color|hsla?)\([^)]*\)/g, "").trim().split(/\s+/).map(px);
        const [x, y, blur = 0, spread = 0] = nums;
        if (x || blur > 0.5 || spread || !y || Math.abs(y) > 3) continue;
        const c = (one.match(/(?:rgba?|oklch|oklab|color|hsla?)\([^)]*\)/) || ["transparent"])[0];
        if (far(over(rgba(c), behind), behind) < SEEN) continue;
        const k = y > 0 ? "bottom" : "top";
        sides[k] = { ...sides[k], line: true, shadow: Math.abs(y) };
      }
    }
    return sides;
  };
  const isDrawn = (sides) => Object.values(sides).some((v) => v.face || v.line);
  const round = (e, r) => {
    const s = cs(e);
    return px(s.borderTopLeftRadius) >= Math.min(r.width, r.height) / 2 - 0.5 && Math.min(r.width, r.height) > 0;
  };
  const CONTROL = ".btn, button, input, select, textarea, .field, .switch, .check, [role=switch], [role=tab], [role=option], [role=radio], kbd, .tag, summary";
  const control = (e) => e.closest(CONTROL);
  // A pane: a drawn box with a border on every side, big enough to hold a group of things.
  const paneCache = new Map();
  const pane = (e) => {
    let v = paneCache.get(e);
    if (v !== undefined) return v;
    v = false;
    if (!control(e) && !["TR", "TD", "TH", "TABLE", "TBODY", "THEAD", "LI"].includes(e.tagName)) {
      const r = e.getBoundingClientRect();
      if (r.width >= 120 && r.height >= 40) {
        const d = drawnSides(e);
        v = ["top", "bottom", "left", "right"].every((k) => d[k].line) || (d.top.face && e.classList.contains("panel"));
      }
    }
    paneCache.set(e, v);
    return v;
  };

  // ---- layers: what floats over the page (fixed, or placed with a z-index, or glass)
  const layerRoots = [];
  for (const e of live) {
    const s = cs(e);
    const z = parseInt(s.zIndex, 10);
    const glass = s.backdropFilter && s.backdropFilter !== "none";
    let kind = null;
    if (s.position === "fixed") kind = "fixed";
    else if (s.position === "sticky" && !e.closest("table")) kind = "sticky";
    else if (s.position === "absolute" && ((z >= 20 && !Number.isNaN(z)) || glass)) kind = "absolute";
    if (kind) layerRoots.push({ el: e, kind });
  }
  // A layer's pieces are what of it is drawn: the root when it has a face or edge, else its
  // drawn children (a stack of toasts in a frame that has none).
  const layers = [];
  for (const L of layerRoots) {
    // (A shade is a piece however little it darkens: on a dark page black differs little.)
    const lr = L.el.getBoundingClientRect();
    const shade = alphaOf(L.el) > 0.05 && lr.width >= FULL && lr.height >= H * 0.6;
    // The line of the parts draws its glass wider than itself, behind it.
    const parts = L.el.matches(".jump[data-stuck]");
    const pieces = L.el.matches(".foot-bar") ? [L.el.querySelector(".foot-bar-box")] : shade || parts || isDrawn(drawnSides(L.el)) || (cs(L.el).backdropFilter || "none") !== "none" ? [L.el] : [...L.el.children].filter((c) => shown(c) && isDrawn(drawnSides(c)));
    for (const p of pieces) {
      const r = p.getBoundingClientRect();
      if (r.width < 1 || r.height < 1) continue;
      const vis = cut(r, VIEW);
      if (area(vis) < 1) continue;
      // A bar runs across the whole window at its top or foot: what scrolls passes under it. One
      // at the foot may be a list of a few rows, under the half of the window.
      // So does the foot of a list, from side to side of its pane, for as long as it stands there.
      const bar = p.matches(".list-foot[data-stuck], .foot-bar-box, .jump[data-stuck], .dock") || r.width >= FULL && ((r.top <= 0.5 && r.height <= 140) || (r.bottom >= H - 0.5 && r.height <= Math.max(140, H * 0.45)));
      // A scrim shades the window behind a dialog, sheet or menu.
      const scrim = r.width >= FULL && r.height >= H * 0.6 && alphaOf(p) > 0.05 && alphaOf(p) < 0.95;
      layers.push({ root: L.el, el: p, kind: L.kind, rect: vis, bar, scrim });
    }
  }
  const bars = layers.filter((l) => l.bar);
  // A layer that lies within a bar is part of it where it is seen: a toast in the header bar.
  const inBar = (L) => L.bar || bars.some((b) => b.el !== L.el && inside(L.rect, b.rect));
  // The bar an element is in, if any.
  const barOf = (e) => bars.find((b) => b.root.contains(e)) || layers.find((L) => L.root.contains(e) && inBar(L)) || null;
  // The first element at a point that paints something there: a face, glass, a picture, a
  // field, or words of its own. A frame with nothing of its own lets what is under it show.
  const paints = (h, x, y) => {
    if (!shown(h)) return false;
    const s = cs(h);
    if (alphaOf(h) > 0.05 || (s.backdropFilter && s.backdropFilter !== "none")) return true;
    if (["IMG", "CANVAS", "VIDEO", "INPUT", "TEXTAREA", "SELECT", "svg"].includes(h.tagName)) return true;
    if (h.closest("svg")) return true;
    for (const n of h.childNodes) {
      if (n.nodeType !== 3 || !n.textContent.trim()) continue;
      const rg = document.createRange();
      rg.selectNodeContents(n);
      for (const r of rg.getClientRects()) if (x >= r.left && x <= r.right && y >= r.top && y <= r.bottom) return true;
    }
    return false;
  };
  const topAt = (x, y) => {
    for (const h of document.elementsFromPoint(x, y)) {
      if (h === pe) continue;
      if (paints(h, x, y)) return h;
    }
    return null;
  };
  // An element is under a layer when one that is not around it covers all that is seen of it
  // and is the top at its middle: a page behind a dialog's or sheet's shade, for one.
  const underCache = new Map();
  const visibleRect = (e) => {
    const r = cut(e.getBoundingClientRect(), windowOf(e.parentElement || e));
    if (fixedish(e)) return r;
    // What passes under a bar is not seen there.
    for (const b of bars) {
      if (b.root.contains(e) || e.contains(b.root)) continue;
      // The parts stand right under the header, and are not the foot of anything.
      const parts = b.el.matches(".jump");
      if (parts && !bars.some((h) => h.rect.top <= 0.5 && Math.abs(h.rect.bottom - b.rect.top) <= 1.5)) continue;
      if (parts || b.rect.top <= 0.5) r.top = Math.max(r.top, b.rect.bottom);
      else r.bottom = Math.min(r.bottom, b.rect.top);
    }
    return r;
  };
  const under = (e) => {
    let v = underCache.get(e);
    if (v !== undefined) return v;
    v = null;
    const r = visibleRect(e);
    if (area(r) >= 1) {
      for (const l of layers) {
        if (l.root.contains(e) || e.contains(l.root) || l.bar) continue;
        if (!inside(r, l.rect)) continue;
        // The layer is above the element at its middle: the first of the two met from the top.
        // Another layer may be above both (a sheet over its own shade).
        const stack = document.elementsFromPoint((r.left + r.right) / 2, (r.top + r.bottom) / 2).filter((h) => h !== pe);
        const li = stack.findIndex((h) => l.root.contains(h) && paints(h, (r.left + r.right) / 2, (r.top + r.bottom) / 2));
        const ei = stack.findIndex((h) => e.contains(h) || h.contains(e));
        if (li >= 0 && (ei < 0 || li < ei)) {
          v = l;
          break;
        }
      }
    }
    underCache.set(e, v);
    return v;
  };
  const dimmed = (e) => {
    for (let p = e; p && p !== document.body; p = p.parentElement) if (under(p)) return true;
    return false;
  };

  // ---- page-x and scroll-x
  if (document.documentElement.scrollWidth > W + 0.5) {
    // The box that reaches furthest, of those no box around them cuts at the side.
    const wide = live.filter((e) => !fixedish(e) && e.getBoundingClientRect().right > W + 0.5 && windowOf(e.parentElement).r >= W - 0.5).sort((a, b) => b.getBoundingClientRect().right - a.getBoundingClientRect().right);
    add("page-x", wide[0] ? path(wide[0]) : "html", `the page is ${document.documentElement.scrollWidth} px wide in a ${W} px window`);
  }
  for (const e of live) {
    const s = cs(e);
    if (!(s.overflowX === "auto" || s.overflowX === "scroll") || e.scrollWidth <= e.clientWidth + 1 || dimmed(e)) continue;
    scrolls.push({ what: path(e), width: e.clientWidth, content: e.scrollWidth, of: [...e.querySelectorAll("th")].map(said).filter(Boolean).slice(0, 6).join(", ") });
    // A row of racks stands on the page itself, as the one rack does, and scrolls where it stands.
    if (e.hasAttribute("data-strip")) continue;
    let p = e;
    while (p && p !== document.body && !pane(p) && !p.classList.contains("panel")) p = p.parentElement;
    if (!p || p === document.body) add("scroll-x", path(e), `scrolls sideways (${e.scrollWidth} px in ${e.clientWidth}) outside any pane`);
    const table = e.querySelector("table");
    if (!table) continue;
    // A few pixels more than the box: nothing tells that there is more, and what is cut is the room
    // beside the last column. A box that fades at the side there is more of (app.css) tells it.
    const fades = ["--fade-l", "--fade-r"].some((v) => parseFloat(getComputedStyle(e).getPropertyValue(v)) > 0);
    if (!fades && e.scrollWidth - e.clientWidth <= 24) add("scroll-x", path(e), `the table is ${e.scrollWidth - e.clientWidth} px wider than its box of ${e.clientWidth}`);
    const at = e.getBoundingClientRect();
    // The names of the columns go aside with their columns; what is done to a row must not.
    const past = [...table.querySelectorAll("td :is(button, a.btn, input)")].find((b) => shown(b) && b.getBoundingClientRect().width > 0 && b.getBoundingClientRect().right > at.right + 0.5);
    const heads = [...table.querySelectorAll("th")].map(said).filter(Boolean).slice(0, 6).join(", ");
    if (past) add("side", path(e), `"${said(past) || past.getAttribute("aria-label")}" is past the edge of the table (${heads}), ${e.scrollWidth} px in ${e.clientWidth}`);
  }

  // ---- the words: every line of text, with the box it belongs to
  // The names of the texts begin with one of these (web/src/i18n/areas).
  const KEY = /^(access|account|action|admin|alerts|apidoc|audit|backup|bmcctl|broken|cables|calendar|changes|clusters|collect|combo|common|compare|confirm|conflict|console|detail|devices?|drift|error|fact|factcol|factgroup|factval|field|find|guide|health|idp|ip|issues?|jobs?|kind|knock|links|login|look|menu|model|netbox|nav|node|now|overview|pager|pdu|photos|place|plan|power|quiet|racks?|reach|role|runs|session|settings|setup|status|toast|transfer|trends|unsaved|users|views|volume|wall|watch)(\.[a-z0-9_]+)+$/;
  const lines = [];
  const walker = document.createTreeWalker(document.body, NodeFilter.SHOW_TEXT);
  for (let n = walker.nextNode(); n; n = walker.nextNode()) {
    const host = n.parentElement;
    if (!host || !n.textContent.trim() || !shown(host) || drawing(host) || host.closest("script, style, textarea, select, option, [aria-hidden=true]")) continue;
    if (rgba(cs(host).color)[3] < 0.05) continue;
    const text = n.textContent;
    if (KEY.test(text.trim()) && !/\.(csv|json|xlsx)$/.test(text.trim())) add("word", path(host), `"${text.trim()}" is the name of a text`, 0, 0);
    // Words for a screen reader alone, kept in a box of one pixel, are not looked at.
    if (host.offsetWidth === 1 && host.offsetHeight === 1) continue;
    const rg = document.createRange();
    rg.setStart(n, text.length - text.trimStart().length);
    rg.setEnd(n, text.trimEnd().length);
    // Where line breaks are kept, the space at which a line was folded hangs over the edge of its box, unseen.
    const hangs = cs(host).whiteSpace === "pre-wrap" && host.getBoundingClientRect().right - px(cs(host).paddingRight) - px(cs(host).borderRightWidth);
    for (let r of rg.getClientRects()) {
      if (r.width < 2 || r.height < 2) continue;
      if (hangs && r.right > hangs && r.right - hangs < 6) r = new DOMRect(r.left, r.top, hangs - r.left, r.height);
      lines.push({ node: n, host, r });
    }
  }

  // ---- fold
  for (const e of live) {
    if (!e.matches(".btn, nav a, nav button") || dimmed(e)) continue;
    const tops = new Map();
    for (const l of lines) if (e.contains(l.host)) tops.set(l.node, [...(tops.get(l.node) ?? []), l.r.top]);
    if ([...tops.values()].some((t) => Math.max(...t) - Math.min(...t) > 6)) add("fold", path(e), `"${said(e)}" takes two lines`);
  }
  for (const e of document.querySelectorAll("header .truncate")) {
    if (shown(e) && said(e).length <= 12 && e.scrollWidth > e.clientWidth + 1) add("fold", path(e), `"${said(e)}" is cut, ${e.scrollWidth} px in ${e.clientWidth}`);
  }

  // ---- read: the contrast of every word against what is behind it, 4.5:1 and 3:1 for large
  // words. Behind a pane is the desk, a picture: its darkest and its lightest tone both count.
  // Behind a layer (a bar, a menu, a sheet) is whatever of the page lies there, blurred: from
  // nearly the black of a row of cabinets to white in the light theme, and up to the grey that
  // a blurred white button gives in the dark one.
  {
    const channel = (v) => ((v /= 255) <= 0.04045 ? v / 12.92 : ((v + 0.055) / 1.055) ** 2.4);
    const light = (c) => 0.2126 * channel(c[0]) + 0.7152 * channel(c[1]) + 0.0722 * channel(c[2]);
    const ratio = (a, b) => (Math.max(light(a), light(b)) + 0.05) / (Math.min(light(a), light(b)) + 0.05);
    const token = (name) => rgba(cs(document.documentElement).getPropertyValue(name).trim());
    // The desk is brighter through a pane than beside it.
    const lift = Number(cs(document.documentElement).getPropertyValue("--glass-lift")) || 1;
    const desk = [token("--desk-low"), token("--desk-high")];
    const behindPane = desk.map((c) => c.map((v, i) => (i < 3 ? Math.min(255, v * lift) : v)));
    const behindLayer = darkDesk ? [[0, 0, 0], [144, 144, 144]] : [[32, 32, 32], [255, 255, 255]];
    // Through a dialog's glass comes what the shade over the page leaves of it.
    const veil = layers.find((l) => l.scrim && cs(l.el).backgroundColor !== softShade);
    const behindDialog = veil ? behindLayer.map((b) => over(rgba(cs(veil.el).backgroundColor), b)) : behindLayer;
    const roots = new Map(layers.filter((l) => !l.scrim).map((l) => [l.root, veil && l.el.matches(".glass-sheet") ? behindDialog : behindLayer]));
    // The faces an element is laid over, from its own outwards, to the first that hides the rest.
    const stack = (e) => {
      const up = [];
      let behind = desk;
      for (let p = e; p && p !== document.documentElement; p = p.parentElement) {
        const c = rgba(cs(p).backgroundColor);
        if (c[3] > 0) up.push(c);
        if (c[3] === 1) break;
        if (p.matches(".panel")) behind = behindPane;
        // A block drawn under it but beside it in the page (the bar's, which slides from word
        // to word).
        const r = p.getBoundingClientRect();
        const block = [...(p.parentElement?.children ?? [])].find((b) => b !== p && cs(b).position === "absolute" && rgba(cs(b).backgroundColor)[3] === 1 && inside(r, b.getBoundingClientRect(), 1) && b.compareDocumentPosition(p) & 4);
        if (block) {
          up.push(rgba(cs(block).backgroundColor));
          break;
        }
        if (roots.has(p)) {
          behind = roots.get(p);
          break;
        }
      }
      return behind.map((b) => up.reduceRight((under, c) => over(c, under), b));
    };
    const least = (e, colour, what) => {
      // What cannot be used is drawn faint on purpose.
      if (e.closest(":disabled, [aria-disabled=true]")) return;
      let seen = 1;
      for (let p = e; p && p !== document.body; p = p.parentElement) seen *= parseFloat(cs(p).opacity);
      const s = cs(e);
      const size = px(s.fontSize);
      const need = size >= 24 || (size >= 18.6 && Number(s.fontWeight) >= 700) ? 3 : 4.5;
      const c = rgba(colour);
      const r = Math.min(...stack(e).map((b) => ratio(over([c[0], c[1], c[2], c[3] * seen], b), b)));
      if (r < need - 0.01) add("read", path(e), `"${what}" has ${r.toFixed(2)}:1 at the worst, ${need} at least`);
    };
    const once = new Set();
    for (const l of lines) {
      if (once.has(l.host) || dimmed(l.host)) continue;
      once.add(l.host);
      least(l.host, cs(l.host).color, said(l.host));
    }
    for (const f of live.filter((e) => e.matches("input:not([type=checkbox]):not([type=radio]):not([type=file]):not([type=range]), textarea"))) {
      if (dimmed(f) || !(f.value || f.placeholder)) continue;
      const colour = f.value ? cs(f).color : getComputedStyle(f, "::placeholder").color;
      // What a field is for is said in it only where no heading stands over it: elsewhere it is not drawn.
      if (f.value || rgba(colour)[3] > 0) least(f, colour, (f.value || f.placeholder).slice(0, 40));
    }
  }

  // ---- clip: words cut by an edge, with no "..." there
  for (const l of lines) {
    if (dimmed(l.host)) continue;
    // Once a box scrolls the words or ends them with "...", the boxes further out are not
    // where they are cut: that side is done.
    let doneX = false;
    let doneY = false;
    for (let a = l.host; a && a !== document.body; a = a.parentElement) {
      const s = cs(a);
      const x = s.overflowX !== "visible" && !doneX;
      const y = s.overflowY !== "visible" && !doneY;
      if (x || y) {
        const r = a.getBoundingClientRect();
        const box = { left: r.left + px(s.borderLeftWidth), top: r.top + px(s.borderTopWidth) };
        box.right = box.left + a.clientWidth;
        box.bottom = box.top + a.clientHeight;
        const over = (lo, hi, rlo, rhi) => (rlo < lo - 0.5 || rhi > hi + 0.5) && rhi > lo + 1 && rlo < hi - 1;
        if (x && over(box.left, box.right, l.r.left, l.r.right)) {
          const scrolls = s.overflowX !== "hidden" && s.overflowX !== "clip" && a.scrollWidth > a.clientWidth + 1;
          if (!scrolls && s.textOverflow !== "ellipsis") add("clip", path(l.host), `"${said(l.host)}" is cut at the side by ${short(a)}`, l.r.left, l.r.top);
          doneX = true;
        }
        if (y && over(box.top, box.bottom, l.r.top + 2, l.r.bottom - 2)) {
          const scrolls = s.overflowY !== "hidden" && s.overflowY !== "clip" && a.scrollHeight > a.clientHeight + 1;
          if (!scrolls && s.webkitLineClamp === "none") add("clip", path(l.host), `"${said(l.host)}" is cut at the top or foot by ${short(a)}`, l.r.left, l.r.top);
          doneY = true;
        }
        // Words outside a box that hides them, or no more than a pixel in it, are not seen at all.
        if ((x && (l.r.right <= box.left + 1 || l.r.left >= box.right - 1)) || (y && (l.r.bottom <= box.top || l.r.top >= box.bottom))) break;
      }
      if (fixedish(a)) break;
    }
  }
  // A field's words (what is typed, or the example in it) wider than the field.
  for (const f of live.filter((e) => e.matches("input:not([type=checkbox]):not([type=radio]):not([type=file]):not([type=range]), textarea"))) {
    if (dimmed(f)) continue;
    const s = cs(f);
    // Not its clientWidth, which newer browsers give without the padding.
    const room = f.getBoundingClientRect().width - px(s.borderLeftWidth) - px(s.borderRightWidth) - px(s.paddingLeft) - px(s.paddingRight);
    const words = f.value || f.placeholder;
    if (!words || f.tagName === "TEXTAREA") continue;
    cx.font = `${s.fontStyle} ${s.fontWeight} ${s.fontSize} ${s.fontFamily}`;
    const need = cx.measureText(words).width;
    if (need > room + 1) add("clip", path(f), `"${words.slice(0, 40)}" needs ${Math.round(need)} px in a field with ${Math.round(room)}`);
  }

  // ---- covered: words with another box over them
  for (const l of lines) {
    if (dimmed(l.host)) continue;
    const w = windowOf(l.host);
    const y = (l.r.top + l.r.bottom) / 2;
    if (y < w.t || y > w.b || y < 0 || y > H) continue;
    for (const x of [l.r.left + 2, (l.r.left + l.r.right) / 2, l.r.right - 2]) {
      if (x < w.l || x > w.r || x < 0 || x > W) continue;
      const hit = topAt(x, y);
      if (!hit || hit === l.host || l.host.contains(hit) || hit.contains(l.host)) continue;
      // What scrolls passes under a bar at the window's edge, and a page under a dialog's
      // shade is not read: neither is a fault here.
      const lay = layers.find((L) => L.root.contains(hit));
      if (lay && !lay.root.contains(l.host) && (inBar(lay) || inside(l.host.getBoundingClientRect(), lay.rect))) continue;
      // Also where the foot of the page looks out from under the dialog by a pixel: all of it is in the shade.
      if (lay && layers.some((L) => L.scrim && inside(l.host.getBoundingClientRect(), L.rect)) && !layers.some((L) => L.root.contains(l.host))) continue;
      if (lay && lay.kind === "sticky" && !lay.root.contains(l.host)) continue;
      // Nor is a list or a menu that a person has just opened over it.
      if (hit.closest(".drop") && !l.host.closest(".drop")) continue;
      // The same goes for the rows of a table that scrolls under its own head or first column.
      const head = hit.closest("th");
      const table = head && cs(head.closest("thead") && cs(head.closest("thead")).position === "sticky" ? head.closest("thead") : head).position === "sticky" && head.closest("table");
      if (table && table.contains(l.host)) continue;
      add("covered", path(l.host), `"${said(l.host)}" is under ${path(hit)}`, x, y);
      break;
    }
  }

  // ---- spill: a box or words out of the drawn box they are in
  const drawnParent = (e) => {
    for (let p = e.parentElement; p && p !== document.body; p = p.parentElement) {
      if (fixedish(p) && !isDrawn(drawnSides(p))) return null;
      const s = cs(p);
      // A box that hides or scrolls what is past it: the clip check sees the rest. A panel that
      // clips only to keep its round corners (overflow: clip) still has its edge drawn, and what
      // sticks past it is cut there: a spill all the same.
      const keeps = (v) => v === "visible" || v === "clip";
      if (!keeps(s.overflowX) || !keeps(s.overflowY)) return null;
      if (isDrawn(drawnSides(p)) && !control(p) || pane(p)) return p;
      if (s.position === "fixed" || s.position === "absolute") return null;
    }
    return null;
  };
  for (const e of live) {
    if (dimmed(e) || drawing(e) || ["TR", "TD", "TH", "TBODY", "THEAD"].includes(e.tagName)) continue;
    const s = cs(e);
    if (s.position === "absolute" || s.position === "fixed") continue;
    const r = e.getBoundingClientRect();
    if (r.width < 1 || r.height < 1) continue;
    if (!isDrawn(drawnSides(e)) && !control(e)) continue;
    const p = drawnParent(e);
    if (!p) continue;
    const pr = p.getBoundingClientRect();
    const by = Math.max(pr.left - r.left, r.right - pr.right, pr.top - r.top, r.bottom - pr.bottom);
    // A diamond is a square on its corner: what is measured of it is its box, which reaches 1.5 px past.
    if (by > (e.classList.contains("dot") ? 1.6 : 0.75)) add("spill", path(e), `sticks ${by.toFixed(1)} px out of ${short(p)}`, r.left, r.top);
  }
  for (const l of lines) {
    if (dimmed(l.host) || control(l.host)) continue;
    // Words in a box that scrolls them sideways (raw output in a <pre>) are that box's.
    if (cs(l.host).overflowX !== "visible") continue;
    const p = isDrawn(drawnSides(l.host)) ? l.host : drawnParent(l.host);
    if (!p || p.closest(CONTROL) !== control(l.host)) continue;
    const pr = p.getBoundingClientRect();
    const by = Math.max(pr.left - l.r.left, l.r.right - pr.right);
    if (by > 0.75) add("spill", path(l.host), `"${said(l.host)}" runs ${by.toFixed(1)} px out of ${short(p)}`, l.r.left, l.r.top);
  }
  // A layer that runs out of the window.
  for (const L of layers) {
    const r = L.el.getBoundingClientRect();
    if (L.bar || L.scrim) continue;
    // The tools of a text go along with it in a form that scrolls: further down than is seen they are not out of the window.
    const sides = Math.max(-r.left, r.right - W);
    const by = cs(L.el).position === "sticky" ? sides : Math.max(sides, -r.top, r.bottom - H);
    if (by > 0.75) add("spill", path(L.el), `runs ${by.toFixed(1)} px out of the window`, r.left, r.top);
  }

  // ---- layer, glass, scrim
  const boxes = live.filter((e) => !control(e.parentElement || e) && isDrawn(drawnSides(e)));
  for (const L of layers) {
    // What drops down from a field or a button lies over what is under that, for as long as it is
    // open.
    if (L.bar || L.scrim || L.el.matches(".drop")) continue;
    for (const B of boxes) {
      if (L.root.contains(B) || B.contains(L.root)) continue;
      // The plan's key floats over the drawing as the layer does: a menu of the toolbar over a
      // corner of it is one card over another, gone with the next press.
      if (B.closest("[data-legend]")) continue;
      const vr = visibleRect(B);
      if (area(vr) < 1 || !meets(vr, L.rect) || inside(vr, L.rect)) continue;
      const br = B.getBoundingClientRect();
      // A box that holds the layer where it is seen (the bar a toast sits in).
      if (inside(L.rect, cut(br, VIEW))) continue;
      if (dimmed(B)) continue;
      // The layer is over the box where they meet, not under it.
      const m = cut(vr, { l: L.rect.left, r: L.rect.right, t: L.rect.top, b: L.rect.bottom });
      // The line over the foot of a list laid on the line under its last row: the two are one.
      if (m.bottom - m.top <= 1.25) continue;
      const top = topAt((m.left + m.right) / 2, (m.top + m.bottom) / 2);
      if (!top || !L.root.contains(top)) continue;
      add("layer", path(L.el), `lies across the edge of ${path(B)} "${said(B)}"`, m.left, m.top);
    }
  }
  for (const L of layers) {
    const s = cs(L.el);
    const a = alphaOf(L.el);
    if (L.scrim) {
      // A menu's shade is only there to set it apart: the page is to show through its glass.
      if (s.backgroundColor === softShade) continue;
      const soft = px((/blur\(([^)]*)\)/.exec(s.backdropFilter) || [])[1]);
      if (a < 0.295 || !(soft >= 10)) add("scrim", path(L.el), `shade of ${a.toFixed(2)} with ${soft || 0} px blur, .3 and 10 at least`);
      continue;
    }
    const glass = s.backdropFilter && s.backdropFilter !== "none";
    if (!glass || dimmed(L.el)) continue;
    // Only glass with the page passing under it: a toast on the bar has the bar's glass under.
    const onBar = bars.some((b) => b.el !== L.el && inside(L.rect, b.rect));
    if (onBar) continue;
    const blur = px((/blur\(([^)]*)\)/.exec(s.backdropFilter) || [])[1]);
    if (a < 0.5 || blur < 12) add("glass", path(L.el), `glass is ${a.toFixed(2)} with ${blur} px blur, .5 and 12 at least`);
  }

  // ---- near: parallel edges 1 to 9 px apart (panes on a wide window: 1 to 11)
  const edges = [];
  const push = (way, a, b, s, e, el, part) => {
    const w = windowOf(el.parentElement || el);
    const [lo, hi, from, to] = way === "h" ? [w.l, w.r, w.t, w.b] : [w.t, w.b, w.l, w.r];
    s = Math.max(s, lo, 0);
    e = Math.min(e, hi, way === "h" ? W : H);
    if (e - s < 20 || b < Math.max(from, 0) - 0.5 || a > Math.min(to, way === "h" ? H : W) + 0.5) return;
    edges.push({ way, a, b, s, e, el, part });
  };
  for (const e of live) {
    if (["TD", "TH", "THEAD", "TBODY", "TABLE"].includes(e.tagName) || drawing(e) || dimmed(e)) continue;
    // The glass under the parts goes on past them to both sides of the window: it has no edge where they begin.
    if (e.matches(".jump")) continue;
    const r = e.getBoundingClientRect();
    if (r.width < 8 || r.height < 1) continue;
    if (e.tagName === "TR") {
      // A row's rule is drawn by its cells: one line from the first ruled cell to the last.
      const cells = [...e.children].filter((c) => c.getBoundingClientRect().width > 0);
      const behind = faceOf(e);
      const ruled = cells.filter((c) => px(cs(c).borderBottomWidth) > 0 && far(over(rgba(cs(c).borderBottomColor), behind), behind) >= SEEN);
      if (ruled.length) push("h", r.bottom - 1, r.bottom, ruled[0].getBoundingClientRect().left, ruled[ruled.length - 1].getBoundingClientRect().right, e, "rule");
      // A row with a face of its own: its top and foot, where the row beside it has another
      // (two rows of one face read as one band, with no edge between them).
      if (far(faceOf(e), faceOf(e.parentElement)) >= SEEN) {
        const other = (x) => !x || far(faceOf(x), faceOf(e)) >= SEEN;
        if (other(e.previousElementSibling)) push("h", r.top, r.top, r.left, r.right, e, "top");
        if (other(e.nextElementSibling)) push("h", r.bottom, r.bottom, r.left, r.right, e, "foot");
      }
      continue;
    }
    if (round(e, r)) continue;
    const d = drawnSides(e);
    if (!isDrawn(d)) continue;
    if (d.top.face || d.top.line) push("h", r.top, r.top + d.top.w, r.left, r.right, e, "top");
    if (d.bottom.face || d.bottom.line) push("h", r.bottom - d.bottom.w, r.bottom + (d.bottom.shadow || 0), r.left, r.right, e, "foot");
    if (d.left.face || d.left.line) push("v", r.left, r.left + d.left.w, r.top, r.bottom, e, "left");
    if (d.right.face || d.right.line) push("v", r.right - d.right.w, r.right, r.top, r.bottom, e, "right");
  }
  const SMALL = ".tag, kbd, .btn-sm, .check, .switch, [role=switch], .dot";
  const small = (e) => e.closest(SMALL) || (control(e) && e.getBoundingClientRect().height <= 30 ? control(e) : null);
  for (const way of ["h", "v"]) {
    const list = edges.filter((x) => x.way === way).sort((p, q) => p.a - q.a);
    for (let i = 0; i < list.length; i++) {
      const p = list[i];
      for (let j = i + 1; j < list.length && list[j].a - p.b < 12; j++) {
        const q = list[j];
        const gap = q.a - p.b;
        if (gap < 0.75 || p.el === q.el) continue;
        if (Math.min(p.e, q.e) - Math.max(p.s, q.s) < 20) continue;
        const panes = pane(p.el) && pane(q.el) && !p.el.contains(q.el) && !q.el.contains(p.el);
        const least = panes && wideWindow ? 12 : 10;
        if (gap >= least - 0.25) continue;
        // Cells of a ruled grid: one hairline of their frame shows between them. That is one
        // line, not two edges.
        const bare = (x) => px(cs(x.el)[{ top: "borderTopWidth", foot: "borderBottomWidth", left: "borderLeftWidth", right: "borderRightWidth" }[x.part]] ?? "0") === 0;
        if (gap <= 1.25 && p.el.parentElement === q.el.parentElement && bare(p) && bare(q)) continue;
        // A page scrolled under the bar: where its edges stand to the bar's is where the
        // scrolling stopped, not how the page is laid out.
        if (window.scrollY > 0 && !barOf(p.el) !== !barOf(q.el)) continue;
        // Nor how the rows of a list stand to its head and its foot, while those stand at the window's edges.
        const headOf = (x) => x.el.closest(".list-rows[data-stuck] thead, .list-foot[data-stuck]");
        if (headOf(p) !== headOf(q)) continue;
        const cp = control(p.el);
        const cq = control(q.el);
        if (cp && cp === cq) continue;
        // Buttons of one group, or tags of one list: 6 to 8 px between them, or touching.
        const gp = cp || small(p.el);
        const gq = cq || small(q.el);
        if (gp && gq && !gp.contains(gq) && !gq.contains(gp) && (gap <= 2.25 || (gap >= 5.75 && gap <= 8.25))) continue;
        // A tag or a small control in a line, 4 px or more from the lines over and under it.
        if (way === "h" && (small(p.el) || small(q.el)) && gap >= 3.75) continue;
        // What scrolls in a box passes that box's edges, and what stands beside it.
        const sp = windowOf(p.el.parentElement);
        const sq = windowOf(q.el.parentElement);
        if (way === "h" && sp.sy !== sq.sy) continue;
        if (way === "v" && sp.sx !== sq.sx) continue;
        // A layer over the page: the layer check sees how it stands to what is under it.
        const lp = layerRoots.find((L) => L.el.contains(p.el) && L.kind !== "sticky");
        const lq = layerRoots.find((L) => L.el.contains(q.el) && L.kind !== "sticky");
        if ((lp && lp.el) !== (lq && lq.el)) continue;
        const at = way === "h" ? [Math.max(p.s, q.s), p.a] : [p.a, Math.max(p.s, q.s)];
        add("near", `${path(p.el)} (${p.part}) / ${path(q.el)} (${q.part})`, `${gap.toFixed(gap % 1 ? 1 : 0)} px apart`, at[0], at[1]);
      }
    }
  }

  // ---- label: the words in the middle of their frame
  const inks = new Map();
  const ink = (s, text) => {
    const font = `${s.fontStyle} ${s.fontWeight} ${s.fontSize} ${s.fontFamily}`;
    const hangul = /[\uac00-\ud7a3]/.test(text);
    const key = font + (hangul ? "|ko" : "");
    let v = inks.get(key);
    if (v) return v;
    cx.font = font;
    // Korean is read by the band its syllables fill, top stroke to the foot of a final
    // consonant (one word's own ink, a syllable or two, is no measure of where the face sets
    // its words); Latin by its capitals (descenders hang below).
    const m = cx.measureText(hangul ? "\ud55c\uae00\ub799\ubcfc" : "H");
    v = hangul ? { up: m.actualBoundingBoxAscent, down: m.actualBoundingBoxDescent } : { up: m.actualBoundingBoxAscent, down: 0 };
    // The face's own ascent and descent: a line's box is as tall as they are.
    v.asc = m.fontBoundingBoxAscent;
    v.desc = m.fontBoundingBoxDescent;
    inks.set(key, v);
    return v;
  };
  const LABEL = ".btn, .tag, kbd, [data-label]";
  for (const e of live.filter((x) => x.matches(LABEL))) {
    if (dimmed(e) || drawing(e)) continue;
    const r = e.getBoundingClientRect();
    if (r.height > 48 || r.height < 12 || r.width < 8) continue;
    const s = cs(e);
    // The first line of words in it, and where its baseline lies (a probe set on it).
    const tw = document.createTreeWalker(e, NodeFilter.SHOW_TEXT);
    let n = tw.nextNode();
    while (n && (!n.textContent.trim() || !shown(n.parentElement) || rgba(cs(n.parentElement).color)[3] < 0.05)) n = tw.nextNode();
    if (n) {
      const rg = document.createRange();
      rg.selectNodeContents(n);
      const rects = rg.getClientRects();
      if (rects.length === 1) {
        const wrap = document.createElement("span");
        const probe = document.createElement("span");
        probe.style.cssText = "display:inline-block;width:0;height:0;margin:0;padding:0;border:0;vertical-align:baseline";
        n.before(wrap);
        wrap.append(probe, n);
        const base = probe.getBoundingClientRect().bottom;
        wrap.before(n);
        wrap.remove();
        const k = ink(cs(n.parentElement), n.textContent.trim());
        const mid = base - (k.up - k.down) / 2;
        const frame = (r.top + px(s.borderTopWidth) + r.bottom - px(s.borderBottomWidth)) / 2;
        // In layout units (1/64 px): a box moved by a fraction of a pixel otherwise gives an
        // offset a hair over its true one.
        const off = Math.round((mid - frame) * 64) / 64;
        if (Math.abs(off) > 0.5) add("label", path(e), `"${said(e)}" sits ${Math.abs(off).toFixed(1)} px ${off > 0 ? "low" : "high"}`, r.left, r.top);
      }
    }
    // Sideways, for a centred button: what it holds against its frame.
    if (e.matches(".btn") && s.justifyContent === "center" && e.scrollWidth <= e.clientWidth + 1) {
      let lo = Infinity;
      let hi = -Infinity;
      for (const c of e.querySelectorAll("*")) {
        if (!shown(c) || cs(c).position === "absolute") continue;
        const cr = c.getBoundingClientRect();
        if (cr.width < 1) continue;
        lo = Math.min(lo, cr.left);
        hi = Math.max(hi, cr.right);
      }
      const tw2 = document.createTreeWalker(e, NodeFilter.SHOW_TEXT);
      for (let t = tw2.nextNode(); t; t = tw2.nextNode()) {
        if (!t.textContent.trim() || !shown(t.parentElement)) continue;
        const rg = document.createRange();
        rg.setStart(t, t.textContent.length - t.textContent.trimStart().length);
        rg.setEnd(t, t.textContent.trimEnd().length);
        for (const tr of rg.getClientRects()) {
          lo = Math.min(lo, tr.left);
          hi = Math.max(hi, tr.right);
        }
      }
      if (lo < hi) {
        const left = lo - (r.left + px(s.borderLeftWidth));
        const right = r.right - px(s.borderRightWidth) - hi;
        const off = (left - right) / 2;
        if (Math.abs(off) > 1 && Math.min(left, right) >= -0.5) add("label", path(e), `"${said(e)}" sits ${Math.abs(off).toFixed(1)} px to the ${off > 0 ? "right" : "left"}`, r.left, r.top);
      }
    }
    // The size of each kind of button, compared across all pictures afterwards. One that shows
    // only its icon (a word hidden at this width) is of the icon kind, square, whatever its class. The tools of a text
    // stand in their bar, as low as its others that are no buttons.
    if (e.matches(".btn:not(.write-tool)")) {
      const bare = !e.classList.contains("btn-icon") && !lines.some((l) => e.contains(l.host)) && e.querySelector("svg");
      const kind = ["btn", ...[...e.classList].filter((c) => /^btn-/.test(c)), ...(bare ? ["btn-icon"] : [])].sort().join(".");
      sizes.push({ kind, height: Math.round(r.height * 10) / 10, side: s.paddingLeft + " " + s.paddingRight, what: said(e) || short(e) });
      // A sign with a size class of its own is meant to be another.
      const sign = [...e.querySelectorAll("svg.lucide")].find((g) => shown(g) && !/(^| )size-/.test(g.getAttribute("class")));
      if (sign) sizes.push({ kind: kind + " sign", sign: Math.round(sign.getBoundingClientRect().width), what: said(e) || short(e) });
    }
  }

  // ---- sign: icons of an odd size
  for (const g of live.filter((e) => e.matches("svg.lucide"))) {
    const r = g.getBoundingClientRect();
    if (!dimmed(g) && Math.round(r.width) % 2) add("sign", path(g), `"${said(g.parentElement)}" has a sign of ${Math.round(r.width)} px`, r.left, r.top);
  }

  // ---- tight: a row of a table whose words reach the line over or under it
  // The words of each cell together, so a cell of two lines is one finding.
  const cells = new Map();
  for (const l of lines) {
    const cell = l.host.closest("td, th");
    if (!cell || dimmed(cell) || folded(l, cell)) continue;
    const k = ink(cs(l.host), l.node.textContent);
    const base = l.r.top + (l.r.height - k.asc - k.desc) / 2 + k.asc;
    const had = cells.get(cell) ?? { top: Infinity, foot: -Infinity };
    cells.set(cell, { top: Math.min(had.top, base - k.up), foot: Math.max(had.foot, base) });
  }
  // Only a line that is drawn counts: on a phone a fact's name and its value are two rows with
  // none between them. A line is the cell's or the row's own, or that of the row beside it, and
  // past the first and the last row stands the edge of what the table is in.
  const rows = new Map();
  const ruled = (cell, side) => {
    const tr = cell.parentElement;
    const table = cell.closest("table");
    if (!rows.has(table)) rows.set(table, [...table.rows].filter(shown));
    const all = rows.get(table);
    const beside = all[all.indexOf(tr) + (side === "Top" ? -1 : 1)];
    const other = side === "Top" ? "Bottom" : "Top";
    const has = (e, s) => px(cs(e)[`border${s}Width`]) > 0 && rgba(cs(e)[`border${s}Color`])[3] > 0;
    return !beside || has(cell, side) || has(tr, side) || [beside, ...beside.cells].some((e) => has(e, other));
  };
  for (const [cell, v] of cells) {
    const r = cell.getBoundingClientRect();
    const over = ruled(cell, "Top") ? v.top - r.top : Infinity;
    const under = ruled(cell, "Bottom") ? r.bottom - v.foot : Infinity;
    if (Math.min(over, under) < 7) add("tight", path(cell), `"${said(cell)}" stands ${over < under ? Math.round(over) + " px under the line over" : Math.round(under) + " px over the line under"} its row`, r.left, r.top);
  }

  // ---- pad, row and hole: how panes hold their content and stand beside one another
  for (const p of live.filter((e) => pane(e))) {
    if (dimmed(p) || drawing(p) || layerRoots.some((L) => L.el === p)) continue;
    const r = p.getBoundingClientRect();
    if (r.bottom > H || r.top < 0) continue;
    const s = cs(p);
    const box = { left: r.left + px(s.borderLeftWidth), right: r.right - px(s.borderRightWidth), top: r.top + px(s.borderTopWidth), bottom: r.bottom - px(s.borderBottomWidth) };
    // A table run across the top of the pane, with more under it (a list's head over its empty
    // state), is a band: what is under it is held by the band's foot and the other three sides.
    let band = null;
    for (const tb of p.querySelectorAll("table")) {
      if (!shown(tb)) continue;
      const tr = tb.getBoundingClientRect();
      if (tr.top - box.top <= 1.5 && tr.left - box.left <= 1.5 && box.right - tr.right <= 1.5 && box.bottom - tr.bottom > 1.5) {
        band = tb;
        box.top = tr.bottom;
        break;
      }
    }
    const ext = { left: Infinity, right: -Infinity, top: Infinity, bottom: -Infinity };
    // What sets each side, to say in a finding.
    const by = {};
    const grow = (side, v, e, more) => {
      if (more ? v > ext[side] : v < ext[side]) {
        ext[side] = v;
        by[side] = e;
      }
    };
    // Boxes drawn in it reach to their edges; words to their capitals and baseline. A box with
    // only a rule or two (a line over a block) reaches to its rules, and its words are counted
    // as words: its other edges are not seen.
    const marked = [...p.querySelectorAll("*")].filter((c) => shown(c) && !(band && band.contains(c)) && !drawing(c.parentElement || c) && (isDrawn(drawnSides(c)) || c.matches("svg, [role=img]")));
    const whole = (c) => {
      if (c.matches("svg, [role=img]")) return true;
      const d = drawnSides(c);
      return d.top.face || (d.top.line && d.bottom.line && d.left.line && d.right.line);
    };
    const kids = marked.filter(whole);
    // Whether a thing is set against the right side, so that where it ends is padding: a block
    // that fills the width, a cell, the last of a row pushed to the right (by the row's
    // justification or a part before it that grows), words set to the right. What is set to
    // the left ends where it ends, as a line of words does, and leaves no padding there.
    // Content is set against the right only when it and every box it sits in, up to the pane,
    // run to the right end of their room: a field of limited width, a row of buttons that ends
    // where its buttons end, are set at the left, and the room after them is not padding.
    const setRight = (c) => {
      for (let n = c; n && n !== p; n = n.parentElement) {
        const par = n.parentElement;
        if (!par) return true;
        const pr = par.getBoundingClientRect();
        const qs = cs(par);
        if (n.getBoundingClientRect().right < pr.right - px(qs.borderRightWidth) - px(qs.paddingRight) - 1.5) return false;
      }
      return true;
    };
    // What a list in the pane has scrolled out of sight stands where nobody sees it: the box of a row
    // under the fold came near the foot of the pane, behind what is there.
    const away = (at, from) => {
      for (let e = from; e && e !== p; e = e.parentElement) {
        const er = e.getBoundingClientRect();
        if (/auto|scroll|hidden/.test(cs(e).overflowY) && (at.top >= er.bottom - 1 || at.bottom <= er.top + 1)) return true;
      }
      return false;
    };
    for (const c of kids) {
      if (away(c.getBoundingClientRect(), c.parentElement) || kids.some((k) => k !== c && k.contains(c))) continue;
      const cr = c.getBoundingClientRect();
      grow("left", cr.left, c);
      if (setRight(c)) grow("right", cr.right, c, true);
      grow("top", cr.top, c);
      grow("bottom", cr.bottom, c, true);
    }
    for (const c of marked) {
      if (whole(c) || kids.some((k) => k.contains(c))) continue;
      const cr = c.getBoundingClientRect();
      const d = drawnSides(c);
      if (d.top.line || d.bottom.line) {
        grow("left", cr.left, c);
        grow("right", cr.right, c, true);
      }
      if (d.left.line || d.right.line) {
        grow("top", cr.top, c);
        grow("bottom", cr.bottom, c, true);
      }
      if (d.top.line) grow("top", cr.top, c);
      if (d.bottom.line) grow("bottom", cr.bottom, c, true);
      if (d.left.line) grow("left", cr.left, c);
      if (d.right.line) grow("right", cr.right, c, true);
    }
    for (const l of lines) {
      if (!p.contains(l.host) || (band && band.contains(l.host)) || kids.some((k) => k.contains(l.host))) continue;
      if (folded(l, p) || away(l.r, l.host)) continue;
      const k = ink(cs(l.host), "H");
      const base = l.r.top + (l.r.height - k.asc - k.desc) / 2 + k.asc;
      grow("left", l.r.left, l.host);
      grow("top", base - k.up, l.host);
      grow("bottom", base, l.host, true);
      // Words reach the right side only when they end at the end of their box (set to the
      // right, or a box as wide as its words) and that box reaches the side.
      const hs = cs(l.host);
      const hr = l.host.getBoundingClientRect();
      const end = hr.right - px(hs.borderRightWidth) - px(hs.paddingRight);
      if ((hs.textAlign === "right" || hs.textAlign === "end" || l.r.right >= end - 1.5) && setRight(l.host)) {
        // Words cut short with an ellipsis end where their box does, not where they would without it.
        grow("right", hs.textOverflow === "ellipsis" ? Math.min(l.r.right, hr.right) : l.r.right, l.host, true);
      }
    }
    // A table run to an edge of the pane is flush there, as a box is: its rows' own padding is
    // not the pane's.
    for (const tb of p.querySelectorAll("table")) {
      if (!shown(tb) || tb === band || kids.some((k) => k.contains(tb))) continue;
      const tr = tb.getBoundingClientRect();
      if (box.bottom - tr.bottom <= 1.5) grow("bottom", tr.bottom, tb, true);
      if (tr.top - box.top <= 1.5) grow("top", tr.top, tb);
      if (tr.left - box.left <= 1.5) grow("left", tr.left, tb);
      if (box.right - tr.right <= 1.5) grow("right", tr.right, tb, true);
    }
    if (ext.left === Infinity) continue;
    // A pane stretched to the height of one beside it, or grown to fill a column, has its
    // room at the foot: the foot counts only when it is the tightest side.
    const mate = [...(p.parentElement?.children ?? [])].some((c) => c !== p && pane(c) && Math.abs(c.getBoundingClientRect().top - r.top) <= 1 && Math.abs(c.getBoundingClientRect().height - r.height) <= 1);
    const ps = p.parentElement ? cs(p.parentElement) : null;
    const grown = px(s.flexGrow) > 0 && ps && ps.display.includes("flex") && ps.flexDirection.startsWith("column");
    // Content set in the middle (an empty state): its sides are what the middle leaves, so
    // only its top and foot are compared.
    const mid = (e) => {
      const t = cs(e);
      return t.textAlign === "center" || (t.display.includes("flex") && t.flexDirection.startsWith("column") && t.alignItems === "center");
    };
    // (What is under a band: the pane's parts but the band, looking through a frame around both.)
    let rest = [...p.children].filter(shown);
    while (band && rest.length === 1 && rest[0] !== band && rest[0].contains(band)) rest = [...rest[0].children].filter(shown);
    rest = rest.filter((c) => !(band && c.contains(band)) && !c.matches(".list-glass"));
    const centred = mid(p) || (rest.length === 1 && mid(rest[0]));
    const foot = box.bottom - ext.bottom;
    const pads = {
      top: ext.top - box.top,
      bottom: (mate || grown) && foot > ext.top - box.top - 3 ? null : foot,
      left: centred ? null : ext.left - box.left,
      right: centred || ext.right === -Infinity ? null : box.right - ext.right,
    };
    const real = Object.entries(pads).filter(([, v]) => v !== null && v > 1.5);
    if (real.length < 2) continue;
    const vals = real.map(([, v]) => v);
    const tight = real.reduce((a, b) => (b[1] < a[1] ? b : a))[0];
    // On a phone the sides of a pane are 16 px, for the room, and its top and foot the 20 they are elsewhere.
    const phone = W < 640 ? real.map(([k, v]) => (k === "left" || k === "right" ? v + 4 : v)) : vals;
    if (Math.max(...vals) - Math.min(...vals) > 3 && Math.max(...phone) - Math.min(...phone) > 3) add("pad", path(p), `padding ${real.map(([k, v]) => k + " " + Math.round(v)).join(", ")} (${tight} set by ${short(by[tight] || p)})`, r.left, r.top);
  }
  for (const parent of live) {
    if (dimmed(parent) || drawing(parent)) continue;
    // Cards that float over a drawing, each at its own corner, are not a row of panes.
    const kids = [...parent.children].filter((c) => shown(c) && pane(c) && cs(c).position !== "absolute");
    if (kids.length < 2) continue;
    const rows = new Map();
    for (const c of kids) {
      const top = Math.round(c.getBoundingClientRect().top);
      const key = [...rows.keys()].find((k) => Math.abs(k - top) <= 1) ?? top;
      if (!rows.has(key)) rows.set(key, []);
      rows.get(key).push(c);
    }
    for (const row of rows.values()) {
      if (row.length < 2) continue;
      const hs = row.map((c) => c.getBoundingClientRect().height);
      if (Math.max(...hs) - Math.min(...hs) > 1.5) add("row", path(parent), `panes on one row are ${hs.map((h) => Math.round(h)).join(", ")} px tall`, row[0].getBoundingClientRect().left, row[0].getBoundingClientRect().top);
      // align: the lines across each pane (a rule, or a box's edge, over 60% of its width or
      // more) and the top of its first heading, against the pane beside it. A line with one
      // 1 to 40 px off it in the next pane is a line that was meant to run on and missed.
      const across = (c) => {
        const r = c.getBoundingClientRect();
        return edges
          .filter((x) => x.way === "h" && x.el !== c && c.contains(x.el) && Math.min(x.e, r.right) - Math.max(x.s, r.left) >= 0.6 * r.width)
          .map((x) => x.a)
          .filter((y) => y > r.top + 2 && y < r.bottom - 2);
      };
      const heading = (c) => {
        const h = [...c.querySelectorAll("h1, h2, h3")].find((x) => shown(x));
        return h ? h.getBoundingClientRect().top : null;
      };
      const side = [...row].sort((a, b) => a.getBoundingClientRect().left - b.getBoundingClientRect().left);
      for (let i = 0; i + 1 < side.length; i++) {
        const [A, B] = [side[i], side[i + 1]];
        // While a list goes by under its own head, its lines are beside others at every moment.
        if (window.scrollY > 0 && [A, B].some((c) => c.querySelector("[data-stuck]"))) continue;
        const la = across(A);
        const lb = across(B);
        let worst = 0;
        // Two lines are a pair when each is the nearest to the other: a list that goes on past
        // the end of the one beside it has lines there that were never meant as one.
        const nearest = (list, y) => list.reduce((a, b) => (Math.abs(b - y) < Math.abs(a - y) ? b : a));
        for (const y of lb.length ? la : []) {
          const z = nearest(lb, y);
          const d = Math.abs(z - y);
          if (d > 1 && d <= 40 && nearest(la, z) === y) worst = Math.max(worst, d);
        }
        const ha = heading(A);
        const hb = heading(B);
        const hd = ha !== null && hb !== null ? Math.abs(ha - hb) : 0;
        if (worst) add("align", `${path(A)} / ${path(B)}`, `a line across stands ${Math.round(worst)} px off the one beside it`, B.getBoundingClientRect().left, B.getBoundingClientRect().top);
        else if (hd > 1 && hd <= 24) add("align", `${path(A)} / ${path(B)}`, `headings ${Math.round(hd)} px off each other`, B.getBoundingClientRect().left, B.getBoundingClientRect().top);
      }
    }
    const s = cs(parent);
    if (s.display === "grid" || s.display === "inline-grid") {
      const cols = s.gridTemplateColumns.split(/\s+/).filter((x) => /px$/.test(x)).length;
      if (cols >= 2 && kids.length >= 2) {
        const pr = parent.getBoundingClientRect();
        const lastTop = Math.max(...kids.map((c) => c.getBoundingClientRect().top));
        const last = kids.filter((c) => Math.abs(c.getBoundingClientRect().top - lastTop) <= 1);
        const right = Math.max(...last.map((c) => c.getBoundingClientRect().right));
        const colW = pr.width / cols;
        if (pr.right - px(s.paddingRight) - right > colW * 0.5) add("hole", path(parent), `the last row of ${cols} columns has ${Math.round((pr.right - right) / colW)} empty`, right, lastTop);
      }
    }
  }

  // ---- level: what stands side by side on one line
  // Where the words of one line stand: their baseline, and the middle of their capitals.
  const stand = (l) => {
    const k = ink(cs(l.host), l.node.textContent);
    const base = l.r.top + (l.r.height - k.asc - k.desc) / 2 + k.asc;
    return { base, mid: base - (k.up - k.down) / 2, big: k.up - k.down };
  };
  const byHost = new Map();
  for (const l of lines) {
    if (!byHost.has(l.host)) byHost.set(l.host, []);
    byHost.get(l.host).push(l);
  }
  // Which of them stand in an element, in the order of the page. Each element asked of all of them took minutes on a page
  // of ten thousand.
  const nth = new Map([...byHost.keys()].map((host, i) => [host, i]));
  const hostsIn = (e) => [e, ...e.querySelectorAll("*")].filter((x) => nth.has(x)).sort((a, b) => nth.get(a) - nth.get(b));
  const FRAME = ".btn, .field, .tag, .switch, .check, kbd, [role=switch], [role=radio], input, select, textarea";
  // What an item of a row is to the eye: a frame, a sign, or one line of words. Anything else, as a
  // paragraph or a column of its own, is not held to its neighbours.
  const partOf = (e) => {
    if (drawing(e) || !shown(e) || cs(e).position === "absolute") return null;
    const r = e.getBoundingClientRect();
    if (r.width < 2 || r.height < 2) return null;
    if (e.matches(FRAME)) return { is: "frame", mid: (r.top + r.bottom) / 2, r, e };
    if (e.matches("svg.lucide, .dot")) return { is: "sign", mid: (r.top + r.bottom) / 2, r, e };
    const mine = [];
    for (const host of hostsIn(e)) mine.push(...byHost.get(host));
    if (e.querySelector(FRAME)) {
      const one = [...e.querySelectorAll(FRAME)].filter((x) => shown(x) && !x.parentElement.closest(FRAME));
      const loose = mine.filter((l) => !l.host.closest(FRAME));
      // The one frame that a wrapper is for, also when the wrapper is taller; with words of its own beside
      // it, it is a line of words.
      if (one.length === 1 && !loose.length) {
        const f = one[0].getBoundingClientRect();
        return f.height <= 40 ? { is: "frame", mid: (f.top + f.bottom) / 2, r: f, e: one[0] } : null;
      }
      if (!loose.length) return null;
      mine.splice(0, mine.length, ...loose);
    }
    if (!mine.length) return null;
    const tall = Math.max(...mine.map((l) => l.r.height));
    const at = mine.map((l) => l.r.top + l.r.height / 2);
    if (Math.max(...at) - Math.min(...at) > tall / 2) return null;
    const big = mine.reduce((a, b) => (b.r.height > a.r.height ? b : a));
    return { is: "words", ...stand(big), r: big.r, e };
  };
  for (const row of live) {
    if (dimmed(row) || drawing(row)) continue;
    const s = cs(row);
    if (!/flex|grid/.test(s.display) || (/flex/.test(s.display) && /column/.test(s.flexDirection))) continue;
    // One on purpose over the line of its neighbours says so (a sign on the first line of a paragraph).
    const parts = [...row.children].map(partOf);
    for (let i = 0; i + 1 < parts.length; i++) {
      const [a, b] = [parts[i], parts[i + 1]];
      if (!a || !b || b.r.left < a.r.right - 2 || b.r.left - a.r.right > (/grid/.test(s.display) ? 400 : 48)) continue;
      const meet = Math.min(a.r.bottom, b.r.bottom) - Math.max(a.r.top, b.r.top);
      if (meet < Math.min(a.r.height, b.r.height) * 0.5) continue;
      const mids = Math.abs(a.mid - b.mid);
      const words = a.is === "words" && b.is === "words";
      const off = words ? Math.min(mids, Math.abs(a.base - b.base)) : mids;
      const least = words ? 1 : 1.6;
      // Two boxes that begin at one height, one of them taller, stand on one line too.
      const tops = Math.abs(a.e.getBoundingClientRect().top - b.e.getBoundingClientRect().top) <= 1 && (a.is === "frame" || b.is === "frame") && Math.max(a.e.getBoundingClientRect().height, b.e.getBoundingClientRect().height) >= 40;
      if (off > least && !tops) add("level", path(row), `"${said(a.e) || short(a.e)}" and "${said(b.e) || short(b.e)}" stand ${off.toFixed(1)} px off one line`, b.r.left, b.r.top);
    }
  }
  // The figures of cells beside each other: large numbers stand on one baseline.
  const large = [...byHost].filter(([host]) => px(cs(host).fontSize) >= 18);
  for (const grid of live) {
    const s = cs(grid);
    if (!large.length || !/flex|grid/.test(s.display) || drawing(grid) || dimmed(grid)) continue;
    const figures = [];
    for (const cell of grid.children) {
      if (!shown(cell)) continue;
      let best = null;
      for (const [host, ls] of large) {
        if (!cell.contains(host)) continue;
        for (const l of ls) if (/\d/.test(l.node.textContent) && (!best || l.r.top < best.r.top)) best = l;
      }
      if (best) figures.push({ ...stand(best), r: best.r, cell });
    }
    for (let i = 0; i + 1 < figures.length; i++) {
      const [a, b] = [figures[i], figures[i + 1]];
      const off = Math.abs(a.base - b.base);
      if (b.r.left > a.r.right && Math.abs(a.cell.getBoundingClientRect().top - b.cell.getBoundingClientRect().top) <= 1 && off > 1 && off < 24)
        add("level", path(grid), `the figures of "${said(a.cell).slice(0, 24)}" and "${said(b.cell).slice(0, 24)}" stand ${off.toFixed(1)} px off one baseline`, b.r.left, b.r.top);
    }
  }
  // Two fields or buttons beside each other, whatever holds them: their tops meet.
  // What a page has under a bar that stays, or under a sheet, passes by it.
  const stays = (e) => {
    for (let p = e; p && p !== document.body; p = p.parentElement) {
      const s = cs(p);
      // What scrolls in a box of its own passes by what stands beside that box.
      if (["fixed", "sticky"].includes(s.position) || (/auto|scroll/.test(s.overflowY) && p.scrollHeight > p.clientHeight + 1)) return p;
    }
    return null;
  };
  const frames = live.filter((e) => e.matches(".field, .btn") && !e.matches("textarea") && !dimmed(e) && !drawing(e) && !e.parentElement.closest(".field, .btn")).map((e) => ({ e, r: e.getBoundingClientRect() }));
  for (const a of frames) {
    let next = null;
    for (const b of frames) {
      const gap = b.r.left - a.r.right;
      if (b === a || gap < 0 || gap > 40 || stays(a.e) !== stays(b.e) || Math.min(a.r.bottom, b.r.bottom) - Math.max(a.r.top, b.r.top) < 6) continue;
      if (!next || gap < next.r.left - a.r.right) next = b;
    }
    if (!next || Math.abs(a.r.height - next.r.height) > 6) continue;
    const off = Math.abs((a.r.top + a.r.bottom) / 2 - (next.r.top + next.r.bottom) / 2);
    if (off > 1 && off < 24 && Math.abs(a.r.top - next.r.top) > 1) add("level", path(a.e), `"${said(a.e) || a.e.getAttribute("aria-label") || short(a.e)}" and "${said(next.e) || next.e.getAttribute("aria-label") || short(next.e)}" stand ${off.toFixed(1)} px off one line`, next.r.left, next.r.top);
  }

  // ---- start: the first word or sign of a row that has no faces stands on the row's edge, as a button
  // or a field with a frame has its frame there.
  for (const row of live) {
    const foot = row.matches("[data-foot]");
    if (!(foot || row.matches("[role=radiogroup], main nav > div")) || dimmed(row) || !/flex/.test(cs(row).display)) continue;
    // One in a frame of its own stands where that does.
    if (drawnSides(row).left.line) continue;
    const first = [...row.children].find((c) => shown(c));
    if (!first || (foot && !first.matches(".btn-quiet"))) continue;
    // Beside its name it has no edge to stand on: what is before it on the line has that.
    const lead = row.previousElementSibling;
    if (!foot && lead && shown(lead) && lead.getBoundingClientRect().bottom > row.getBoundingClientRect().top + 4) continue;
    // One with a face, or a line at its side, is a box: its edge is what the eye takes.
    const side = drawnSides(first).left;
    if (side.face || side.line) continue;
    // A choice of a few and a tab have a line under them only, which begins with their words.
    if (!foot && !/^(a|button)$/i.test(first.tagName)) continue;
    // One drawn out by the padding of what is in it begins where its words do.
    const edge = row.getBoundingClientRect().left + px(cs(row).paddingLeft) - Math.min(0, parseFloat(cs(row).marginLeft) || 0);
    const at = [...first.querySelectorAll("svg.lucide")].filter(shown).map((g) => g.getBoundingClientRect().left);
    for (const l of lines) if (first.contains(l.host)) at.push(l.r.left);
    if (!at.length) continue;
    const off = Math.min(...at) - edge;
    if (Math.abs(off) > 1) add("start", path(row), `"${said(first) || short(first)}" begins ${off.toFixed(1)} px ${off > 0 ? "in from" : "past"} the edge of its row`, Math.min(...at), row.getBoundingClientRect().top);
  }

  // ---- column: rows over one another are columns too. Two parts are in one where their left edges, their right edges or
  // their middles are on one line.
  const inColumn = (a, b) => [a.left - b.left, a.right - b.right, (a.left + a.right - b.left - b.right) / 2].some((d) => Math.abs(d) <= 1);
  const offColumn = (upper, lower, what, name) => {
    for (let i = 0; i < Math.min(upper.length, lower.length); i++) {
      const [a, b] = [upper[i], lower[i]].map((e) => e.getBoundingClientRect());
      if (!inColumn(a, b)) return add("column", what, `${name} "${said(lower[i]) || short(lower[i])}" stands ${(b.left - a.left).toFixed(1)} px off "${said(upper[i]) || short(upper[i])}" over it`, b.left, b.top);
    }
  };
  // The choices of a few: the ones on the first line of each, of two that nothing but words is between.
  const picks = live
    .filter((e) => e.matches("[role=radiogroup]") && !dimmed(e) && !drawing(e))
    .map((e) => ({ e, r: e.getBoundingClientRect(), all: [...e.querySelectorAll("[role=radio]")].filter(shown) }))
    .filter((g) => g.all.length > 1)
    .map((g) => ({ ...g, all: g.all.filter((o) => Math.abs(o.getBoundingClientRect().top - g.all[0].getBoundingClientRect().top) < 4) }))
    .filter((g) => g.all.length > 1);
  for (const g of picks) {
    const under = picks.filter((o) => o !== g && o.r.top >= g.r.bottom - 1 && o.r.top - g.r.bottom <= 90 && Math.min(o.r.right, g.r.right) - Math.max(o.r.left, g.r.left) > 1 && stays(o.e) === stays(g.e)).sort((a, b) => a.r.top - b.r.top)[0];
    if (!under) continue;
    const between = live.some((e) => {
      if (!e.matches(".field, .btn, .switch, h2, h3") || g.e.contains(e) || under.e.contains(e)) return false;
      const r = e.getBoundingClientRect();
      return r.top >= g.r.bottom - 1 && r.bottom <= under.r.top + 1 && Math.min(r.right, g.r.right) - Math.max(r.left, g.r.left) > 1;
    });
    // Only of two that begin or end on one line: others are not one block.
    const [a, b] = [g.all, under.all].map((all) => [all[0].getBoundingClientRect(), all[all.length - 1].getBoundingClientRect()]);
    if (!between && (Math.abs(a[0].left - b[0].left) <= 1 || Math.abs(a[1].right - b[1].right) <= 1)) offColumn(g.all, under.all, path(under.e), "the choice");
  }
  // The buttons of the rows of a list: the first of each row, where it comes after words.
  for (const list of live) {
    if (!list.matches("dl, ul, ol, tbody") || dimmed(list) || drawing(list)) continue;
    const rows = [...list.children].filter(shown);
    for (let i = 0; i + 1 < rows.length; i++) {
      const [a, b] = [rows[i], rows[i + 1]].map((row) => {
        const all = [...row.querySelectorAll(".btn:not(.btn-quiet)")].filter((e) => shown(e) && !drawing(e));
        const at = row.getBoundingClientRect();
        return all.length && all[0].getBoundingClientRect().left > at.left + 40 && all.every((e) => Math.abs(e.getBoundingClientRect().top - all[0].getBoundingClientRect().top) < 4) ? all : null;
      });
      // By their first or by their last: buttons at the right edge are flush there, however many there are.
      if (a && b && !inColumn(a[a.length - 1].getBoundingClientRect(), b[b.length - 1].getBoundingClientRect())) offColumn([a[0]], [b[0]], path(rows[i + 1]), "the button");
    }
  }

  // ---- gap: the gaps between panes in one stack or one row
  for (const parent of live) {
    if (dimmed(parent) || drawing(parent)) continue;
    const kids = [...parent.children].filter((c) => shown(c) && pane(c) && !["absolute", "fixed", "sticky"].includes(cs(c).position)).map((e) => ({ e, r: e.getBoundingClientRect() }));
    if (kids.length < 3) continue;
    const between = (sorted, from, to, meet) => {
      const out = [];
      for (let i = 0; i + 1 < sorted.length; i++) {
        const gap = sorted[i + 1].r[from] - sorted[i].r[to];
        // Only neighbours with nothing else between them.
        if (gap >= 0 && gap <= 64 && meet(sorted[i].r, sorted[i + 1].r) && sorted[i].e.nextElementSibling === sorted[i + 1].e) out.push(gap);
      }
      return out;
    };
    const down = between(kids, "top", "bottom", (a, b) => Math.min(a.right, b.right) - Math.max(a.left, b.left) > Math.min(a.width, b.width) * 0.5);
    const across = between(kids, "left", "right", (a, b) => Math.min(a.bottom, b.bottom) - Math.max(a.top, b.top) > 8);
    for (const [way, gaps] of [["over one another", down], ["side by side", across]])
      if (gaps.length > 1 && Math.max(...gaps) - Math.min(...gaps) > 1.5) add("gap", path(parent), `panes ${way} have gaps of ${gaps.map((g) => Math.round(g)).join(", ")} px`, kids[1].r.left, kids[1].r.top);
  }

  pe.remove();
  // ---- texts: every look that words have here, by size, weight, face and colour, with where it is
  const texts = {};
  for (const l of lines) {
    const s = cs(l.host);
    const svg = l.host.closest("svg");
    const scaled = svg ? parseFloat(s.fontSize) * (svg.getScreenCTM()?.a ?? 1) : parseFloat(s.fontSize);
    const key = [Math.round(scaled * 10) / 10, s.fontWeight, s.fontFamily.split(",")[0].replace(/["']/g, ""), (svg ? s.fill : s.color).replace(/\s+/g, "")].join("|");
    (texts[key] ??= { n: 0, at: path(l.host), said: said(l.host).slice(0, 40) }).n++;
  }
  return { findings, sizes, scrolls, texts, width: W, height: H };
}
