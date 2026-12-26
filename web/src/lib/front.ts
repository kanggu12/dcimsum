// What the front and the back of a device look like, drawn from what kind of device it is and how
// high it is: the disks of a server, the ports of a switch, the sleds of a storage machine. A plate
// in a rack is told from the next by its shape before its name is read, as in the room itself.
// Nothing here is a reading: no port or disk is drawn as failed, as a rack's list does not know it. Only the outlets of a
// power strip are counted, where the record says how many there are. Where the lights of a machine at work are is said
// beside it (lampsOf): they are lit over the drawing (components/Lamps.tsx).
export type Kind = "server" | "switch" | "storage" | "pdu" | "ups" | "cooling" | "sensor" | "patch_panel" | "other";

// Art is two paths, so that a rack full of devices stays a light drawing: what is cut into the
// plate, and the small raised parts on it (latches, handles).
export type Art = { cut: string; rim: string };

const n1 = (v: number) => (Number.isInteger(v) ? String(v) : v.toFixed(1));
const box = (x: number, y: number, w: number, h: number) => `M${n1(x)} ${n1(y)}h${n1(w)}v${n1(h)}h${n1(-w)}Z`;
const ring = (cx: number, cy: number, r: number) => `M${n1(cx - r)} ${n1(cy)}a${n1(r)} ${n1(r)} 0 1 0 ${n1(2 * r)} 0a${n1(r)} ${n1(r)} 0 1 0 ${n1(-2 * r)} 0Z`;

// Lamp is a light on a front: of a disk, or of a port, which is the n-th of the device.
export type Lamp = { x: number; y: number; w: number; h: number; port?: number };

// vents is a field of upright slits, in rows with a bar between them.
function vents(x: number, y: number, w: number, h: number): string {
  const rows = Math.max(1, Math.round(h / 18));
  const each = (h - (rows - 1) * 3) / rows;
  let d = "";
  for (let r = 0; r < rows; r++) for (let i = 0; i + 2 <= w; i += 5) d += box(x + i, Math.round(y + r * (each + 3)), 2, Math.round(each));
  return d;
}

// slots is a row of disks, upright when they are slim, each with its latch, and with its light at the end of that.
function slots(x: number, y: number, w: number, h: number, n: number, gap = 2): Art & { lamps: Lamp[] } {
  const each = (w + gap) / n;
  let cut = "";
  let rim = "";
  const lamps: Lamp[] = [];
  for (let i = 0; i < n; i++) {
    const a = Math.round(x + i * each);
    const wide = Math.max(2, Math.round(x + (i + 1) * each) - gap - a);
    cut += box(a, y, wide, h);
    // An upright disk has its latch at the foot, one that lies flat at its right end.
    rim += wide < h ? box(a + 1, y + h - 4, Math.max(1, wide - 2), 2) : box(a + wide - 4, y + 2, 2, h - 4);
    lamps.push(wide < h ? { x: a + 1, y: y + h - 4, w: Math.min(2, Math.max(1, wide - 2)), h: 2 } : { x: a + wide - 4, y: y + 2, w: 2, h: 2 });
  }
  return { cut, rim, lamps };
}

// frontOf draws the front of a device in a field so many pixels wide and high. u is how many units
// it takes, bays how many such devices stand side by side in its chassis, gpu whether it is a machine of accelerators, whose front is mostly air.
type With = { gpu?: boolean; outlets?: number | null; bays?: number };
export const frontOf = (kind: string, u: number, w: number, h: number, o: With = {}): Art => {
  const { cut, rim } = drawn(kind, u, w, h, o);
  return { cut, rim };
};
// lampsOf is where the lights of that front are: at the latches of its disks and in its ports. What has neither has none.
export const lampsOf = (kind: string, u: number, w: number, h: number, o: With = {}): Lamp[] => drawn(kind, u, w, h, o).lamps ?? [];

function drawn(kind: string, u: number, w: number, h: number, o: With): Art & { lamps?: Lamp[] } {
  const none = { cut: "", rim: "" };
  if (w < 40 || h < 8) return none;
  // The field's margin: more on a higher plate.
  const m = h < 24 ? 4 : 6;
  const ih = h - 2 * m;
  switch (kind) {
    case "switch":
    case "patch_panel": {
      // Rows of ports, two to a unit, in blocks of six as they are moulded; on a switch the larger
      // ones for the way up at the end.
      const rows = Math.max(1, Math.min(8, Math.round(u || 1) * 2));
      // On a narrow front there is no room left for them.
      const up = kind === "switch" && w >= 90 ? Math.round(w * 0.16) : 0;
      const gap = 1.5;
      const ph = Math.max(2, (ih - (rows - 1) * gap) / rows);
      const cols = w > 150 ? 24 : 12;
      const block = 4;
      const pw = Math.max(2, (w - up - (cols / 6 - 1) * block - (cols - 1) * gap) / cols);
      let cut = "";
      let rim = "";
      const lamps: Lamp[] = [];
      // Counted as they are on a switch: down a column, and then the next one. Its light is in the port's upper corner.
      const lamp = (x: number, y: number, wide: number, port: number) => lamps.push({ x: Math.round(x + wide) - 2, y: Math.round(y), w: 2, h: Math.min(2, Math.max(1, Math.round(ph) - 1)), port });
      for (let r = 0; r < rows; r++) {
        const y = m + r * (ph + gap);
        for (let c = 0; c < cols; c++) {
          const x = c * (pw + gap) + Math.floor(c / 6) * block;
          cut += box(x, y, pw, ph);
          lamp(x, y, pw, c * rows + r);
        }
      }
      if (up) {
        const uw = (up - 8 - 2) / 2;
        for (let r = 0; r < rows; r++)
          for (let c = 0; c < 2; c++) {
            rim += box(w - up + 8 + c * (uw + 2), m + r * (ph + gap), uw, ph);
            lamp(w - up + 8 + c * (uw + 2), m + r * (ph + gap), uw, (cols + c) * rows + r);
          }
      }
      return { cut, rim, ...(kind === "switch" ? { lamps } : {}) };
    }
    case "storage": {
      // Sleds lying flat, four across, as many rows as there is height for.
      const rows = Math.max(1, Math.round(ih / 13));
      const each = (ih + 2) / rows;
      const out = { cut: "", rim: "", lamps: [] as Lamp[] };
      for (let r = 0; r < rows; r++) {
        const y = Math.round(m + r * each);
        const s = slots(0, y, w, Math.max(3, Math.round(m + (r + 1) * each) - 2 - y), 4, 3);
        out.cut += s.cut;
        out.rim += s.rim;
        out.lamps.push(...s.lamps);
      }
      return out;
    }
    case "ups": {
      // The display at the left, as on the front of a UPS, and air over the rest.
      const dw = Math.min(44, Math.round(w * 0.22));
      return { cut: box(0, m, dw, ih) + vents(dw + 8, m, w - dw - 8, ih), rim: "" };
    }
    case "cooling": {
      // Fans across the whole front, each with its hub.
      const r = ih / 2;
      const n = Math.max(1, Math.min(8, Math.floor((w + 6) / (ih + 6))));
      const step = (w - 2 * r) / Math.max(1, n - 1);
      let cut = "";
      let rim = "";
      for (let i = 0; i < n; i++) {
        const cx = n === 1 ? w / 2 : r + i * step;
        cut += ring(cx, m + r, r);
        rim += ring(cx, m + r, Math.max(1, r * 0.3));
      }
      return { cut, rim };
    }
    case "sensor": {
      // The sockets its probes are plugged into, and the grille of its own sensor at the right.
      const r = Math.min(4, ih / 2);
      const part = Math.round(w * 0.7);
      const n = Math.max(3, Math.min(12, Math.floor(part / (2 * r + 5))));
      const step = (part - 2 * r) / (n - 1);
      let cut = "";
      for (let i = 0; i < n; i++) cut += ring(r + i * step, m + ih / 2, r);
      return { cut: cut + vents(part + 8, m, w - part - 8, ih), rim: "" };
    }
    case "pdu": {
      // Outlets in a row, as many as it is said to have.
      const n = Math.max(2, Math.min(24, o.outlets || 8));
      const s = Math.min(ih, (w - (n - 1) * 3) / n);
      let cut = "";
      for (let i = 0; i < n; i++) cut += box((i * (w - s)) / (n - 1), m + (ih - s) / 2, s, s);
      return { cut, rim: "" };
    }
    case "server": {
      if (o.gpu || u >= 3) {
        // Air over most of the front, and a row of disks under it.
        const disks = Math.min(16, Math.round(ih * 0.36));
        const s = slots(0, h - m - disks, w, disks, 8, 3);
        return { cut: vents(0, m, w, ih - disks - 4) + s.cut, rim: s.rim, lamps: s.lamps };
      }
      if (u >= 2) {
        // Slim disks side by side over the whole width, with the ear that has the button.
        return slots(0, m, w, ih, Math.max(6, Math.min(Math.round(24 / Math.max(1, o.bays ?? 1)), Math.floor(w / 8))), 2);
      }
      // One unit: disks that lie flat, then air.
      const part = Math.round(w * 0.66);
      const s = slots(0, m, part, ih, Math.max(3, Math.min(8, Math.floor(part / 18))), 2);
      return { cut: s.cut + vents(part + 6, m, w - part - 6, ih), rim: s.rim, lamps: s.lamps };
    }
  }
  return { cut: vents(0, m, w, ih), rim: "" };
}

// standOf is the face of a strip that stands along a rack: its outlets one over the other, as many
// as it is said to have.
export function standOf(outlets: number | null | undefined, w: number, h: number): string {
  const n = Math.max(2, Math.min(48, outlets || 24, Math.floor(h / 5)));
  const s = Math.max(2, Math.min(w, h / n - 3));
  let d = "";
  for (let i = 0; i < n; i++) d += box((w - s) / 2, (i * (h - s)) / (n - 1), s, s);
  return d;
}

// backOf draws what is seen of a device from behind: its power supplies and its fans; of one with
// ports on the back or no works of its own, nothing.
export function backOf(kind: string, u: number, w: number, h: number): Art {
  if (w < 60 || h < 14 || kind === "patch_panel" || kind === "pdu") return { cut: "", rim: "" };
  const m = h < 24 ? 4 : 6;
  const ih = h - 2 * m;
  // Two power supplies at the right, over each other where there is height for it.
  const stacked = ih >= 26;
  const pw = Math.min(54, Math.round(w * 0.2));
  const ph = Math.min(34, stacked ? (ih - 3) / 2 : ih);
  let cut = "";
  let rim = "";
  for (let i = 0; i < 2; i++) {
    const x = w - pw - (stacked ? 0 : i * (pw + 3));
    const y = m + (stacked ? i * (ph + 3) : 0);
    cut += box(x, y, pw, ph);
    // Its handle.
    rim += box(x + 4, y + ph / 2 - 1, Math.min(14, pw - 8), 2);
  }
  // Fans over the rest, in rows of circles as large as the height lets them be.
  const room = w - (stacked ? pw : 2 * pw + 3) - 8;
  const rows = Math.max(1, Math.round(ih / 40));
  const size = Math.min(34, (ih - (rows - 1) * 3) / rows);
  const n = Math.max(1, Math.min(u > 2 ? 5 : 6, Math.floor((room + 4) / (size + 4))));
  for (let r = 0; r < rows; r++)
    for (let i = 0; i < n; i++) {
      const cx = room - size / 2 - i * (size + 4);
      const cy = m + size / 2 + r * (size + 3);
      cut += ring(cx, cy, size / 2);
      rim += ring(cx, cy, Math.max(1, size / 8));
    }
  return { cut, rim };
}
