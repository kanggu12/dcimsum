// The hall with light on it: the racks as cabinets with their machines in them, the units, the low
// walls and the floor with what is marked on it, drawn by the graphics card (three.js). It only
// paints: where the view looks from, what is under the pointer and the names over it stay with
// Plan3D, whose own drawing on a canvas takes over where a browser has no graphics card to give.
// Nothing here moves by itself, so it draws when it is told to and not sixty times a second, and
// the shadows, which do not depend on where one looks from, are worked out only when something in
// the room changes.
import {
  AmbientLight,
  BoxGeometry,
  BufferGeometry,
  CanvasTexture,
  Color,
  CylinderGeometry,
  DirectionalLight,
  Float32BufferAttribute,
  Group,
  HemisphereLight,
  InstancedMesh,
  LineBasicMaterial,
  LineSegments,
  type Material,
  Matrix4,
  Mesh,
  MeshBasicMaterial,
  MeshStandardMaterial,
  PCFSoftShadowMap,
  PerspectiveCamera,
  PlaneGeometry,
  Scene,
  SRGBColorSpace,
  Vector3,
  WebGLRenderer,
} from "three";

export type Side = "y1" | "x0" | "y0" | "x1";
export type RGBA = readonly [number, number, number, number];

// A box of the room in millimetres: x and y on the plan, z up from the floor.
export type Cuboid = { x0: number; y0: number; z0: number; x1: number; y1: number; z1: number };

export type HallRack = {
  x0: number;
  y0: number;
  x1: number;
  y1: number;
  h: number;
  front: Side;
  // light is the colour of its light, half what the second half of it is in, and ring whether it
  // is trouble, which takes the front of its top as well.
  light: RGBA | null;
  half: RGBA | null;
  // dashes is a light of which nothing is known: three dashes of it, as on the drawing.
  dashes: boolean;
  ring: boolean;
  // A rack that is not there yet is glass.
  ghost: boolean;
  slats: { front: HallSlat[]; rear: HallSlat[] };
};
export type HallSlat = { lo: number; hi: number; x: number; w: number; colour: RGBA; behind: boolean };
export type HallThing = Cuboid & { kind: string; front: Side; clear: boolean };

export type HallRoom = {
  W: number;
  D: number;
  dark: boolean;
  floor: RGBA;
  mass: RGBA;
  racks: HallRack[];
  things: HallThing[];
  trays: Cuboid[];
  // openings are the doors in the walls, as boxes over the wall's thickness.
  openings: { x0: number; y0: number; x1: number; y1: number }[];
  // plan is the floor seen from above with all that is marked on it.
  plan: HTMLCanvasElement;
};

// What the view is: the numbers the lens of lib/scene.ts is made from.
export type HallView = { W: number; D: number; k: number; yaw: number; pitch: number; cx: number; cy: number; ox: number; oy: number; eye: number; width: number; height: number; dpr: number; rise: number };

// lay puts another picture on the floor of the room that stands, and shade darkens the racks that
// the legend does not point at, by their place in the list: both leave the rest as it is built.
export type Hall = { build: (room: HallRoom) => void; lay: (plan: HTMLCanvasElement) => void; shade: (dim: boolean[]) => void; draw: (v: HallView) => void; dispose: () => void };

// How thick a wall is, and how high the part of it that is left standing: high enough to close
// the room, and low enough to look over.
const WALL = 130;
const LOW = 220;
// A cabinet's frame: the posts at its front, the bars over and under its bay, and how far its
// machines stand back from them.
const POST = 42;
const SILL = 70;
const HEAD = 95;
const BACK = 36;

// byHand is whether what draws is a program in the place of a graphics card, by the name that it gives itself.
export const byHand = (renderer: string) => /swiftshader|llvmpipe|softpipe|software|basic render/i.test(renderer);

// hasCard is whether the browser draws with a graphics card. Newer versions of Chromium draw without one and do not say
// so: the name of what draws does. It is asked for on a canvas that is on no page, as one whose drawing was given up
// is white.
let card: boolean | undefined;
function hasCard() {
  if (card === undefined) {
    const gl = document.createElement("canvas").getContext("webgl2", { failIfMajorPerformanceCaveat: true });
    const named = gl?.getExtension("WEBGL_debug_renderer_info");
    card = !!gl && !byHand(String(gl.getParameter(named ? named.UNMASKED_RENDERER_WEBGL : gl.RENDERER)));
    gl?.getExtension("WEBGL_lose_context")?.loseContext();
  }
  return card;
}

// openHall makes a hall on a canvas, or null where the browser has no WebGL or would do it without
// a graphics card: there the plain drawing is faster, and a server room is often looked at from a
// remote desktop.
export function openHall(canvas: HTMLCanvasElement, anyway = false): Hall | null {
  if (!anyway && !hasCard()) return null;
  let gl: WebGLRenderer;
  try {
    const context = canvas.getContext("webgl2", { alpha: true, antialias: true, premultipliedAlpha: true, powerPreference: "low-power", failIfMajorPerformanceCaveat: !anyway });
    if (!context) return null;
    gl = new WebGLRenderer({ canvas, context, alpha: true, antialias: true });
  } catch {
    return null;
  }
  gl.outputColorSpace = SRGBColorSpace;
  gl.shadowMap.enabled = true;
  gl.shadowMap.type = PCFSoftShadowMap;
  gl.shadowMap.autoUpdate = false;

  const scene = new Scene();
  const camera = new PerspectiveCamera();
  camera.matrixAutoUpdate = false;
  camera.matrixWorldAutoUpdate = false;
  // What is built anew with the room, and the part of it that rises from the floor.
  let world = new Group();
  let standing = new Group();
  scene.add(world);

  const sun = new DirectionalLight(0xffffff, 1);
  sun.castShadow = true;
  sun.shadow.mapSize.set(2048, 2048);
  sun.shadow.radius = 5;
  sun.shadow.bias = -0.0004;
  sun.shadow.normalBias = 0.02;
  const sky = new HemisphereLight(0xffffff, 0x3a3a3a, 1);
  const air = new AmbientLight(0xffffff, 0.2);
  scene.add(sun, sun.target, sky, air);

  const unit = new BoxGeometry(1, 1, 1);
  const round = new CylinderGeometry(0.5, 0.5, 1, 40);
  // What has to be let go of when the room is built again.
  let held: { dispose: () => void }[] = [];
  const keep = <T extends { dispose: () => void }>(v: T): T => {
    held.push(v);
    return v;
  };

  const colourOf = (c: RGBA) => new Color().setRGB(c[0] / 255, c[1] / 255, c[2] / 255, SRGBColorSpace);

  // many draws all boxes of one material as one: a hall has tens of thousands.
  // rack and share are whose it is, and how far it goes to black when that rack is not meant.
  type One = Cuboid & { colour?: Color; rack?: number; share?: number };
  const BAY = new Color("#0b0b0c");
  let tinted: { mesh: InstancedMesh; i: number; rack: number; colour: Color; share: number }[] = [];
  const many = (list: One[], material: Material, o: { cast?: boolean; receive?: boolean; into?: Group; shape?: BufferGeometry } = {}) => {
    if (!list.length) return;
    const mesh = new InstancedMesh(o.shape ?? unit, material, list.length);
    const m = new Matrix4();
    const at = new Vector3();
    const size = new Vector3();
    list.forEach((b, i) => {
      size.set(Math.max(1, b.x1 - b.x0) / 1000, Math.max(1, b.z1 - b.z0) / 1000, Math.max(1, b.y1 - b.y0) / 1000);
      at.set((b.x0 + b.x1) / 2000, (b.z0 + b.z1) / 2000, (b.y0 + b.y1) / 2000);
      m.makeScale(size.x, size.y, size.z).setPosition(at);
      mesh.setMatrixAt(i, m);
      if (b.colour) mesh.setColorAt(i, b.colour);
      if (b.colour && b.rack !== undefined) tinted.push({ mesh, i, rack: b.rack, colour: b.colour, share: b.share ?? 0.82 });
    });
    mesh.castShadow = !!o.cast;
    mesh.receiveShadow = !!o.receive;
    mesh.frustumCulled = false;
    keep(mesh);
    (o.into ?? standing).add(mesh);
  };

  // edges are the twelve edges of each box, as thin lines: what tells two dark cabinets apart.
  const edges = (list: Cuboid[], colour: number, opacity: number) => {
    if (!list.length) return;
    const v: number[] = [];
    for (const b of list) {
      const p = (x: number, y: number, z: number) => v.push(x / 1000, z / 1000, y / 1000);
      for (const z of [b.z0, b.z1]) {
        p(b.x0, b.y0, z), p(b.x1, b.y0, z), p(b.x1, b.y0, z), p(b.x1, b.y1, z), p(b.x1, b.y1, z), p(b.x0, b.y1, z), p(b.x0, b.y1, z), p(b.x0, b.y0, z);
      }
      for (const [x, y] of [[b.x0, b.y0], [b.x1, b.y0], [b.x1, b.y1], [b.x0, b.y1]] as const) p(x, y, b.z0), p(x, y, b.z1);
    }
    const g = keep(new BufferGeometry());
    g.setAttribute("position", new Float32BufferAttribute(v, 3));
    const lines = new LineSegments(g, keep(new LineBasicMaterial({ color: colour, transparent: true, opacity, depthWrite: false })));
    lines.frustumCulled = false;
    standing.add(lines);
  };

  const solid = (colour: string | Color, rough = 0.62) => keep(new MeshStandardMaterial({ color: colour, roughness: rough, metalness: 0 }));

  // The floor and the picture on it, which is changed alone when the room is seen from its other
  // side: building all of a large hall again for it stopped the turn for a sixth of a second.
  let ground: MeshStandardMaterial | null = null;
  let picture: CanvasTexture | null = null;
  function lay(plan: HTMLCanvasElement) {
    if (!ground) return;
    picture?.dispose();
    picture = new CanvasTexture(plan);
    picture.colorSpace = SRGBColorSpace;
    picture.anisotropy = Math.min(8, gl.capabilities.getMaxAnisotropy());
    ground.map = picture;
  }

  function shade(dim: boolean[]) {
    const c = new Color();
    for (const o of tinted) {
      c.copy(o.colour);
      if (dim[o.rack]) c.lerp(BAY, o.share);
      o.mesh.setColorAt(o.i, c);
      o.mesh.instanceColor!.needsUpdate = true;
    }
  }

  function build(r: HallRoom) {
    for (const h of held) h.dispose();
    held = [];
    tinted = [];
    scene.remove(world);
    world = new Group();
    standing = new Group();
    world.add(standing);
    scene.add(world);

    // The light stands at the upper left in front of the room, as on the drawing, whose shadows
    // fall to the lower right.
    const reach = Math.hypot(r.W, r.D) / 2000 + 1;
    sun.position.set(r.W / 2000 - reach * 0.75, reach * 1.9, r.D / 2000 - reach * 0.35);
    sun.target.position.set(r.W / 2000, 0, r.D / 2000);
    sun.target.updateMatrixWorld();
    const s = sun.shadow.camera;
    [s.left, s.right, s.top, s.bottom, s.near, s.far] = [-reach * 1.15, reach * 1.15, reach * 1.15, -reach * 1.15, 0.1, reach * 5];
    s.updateProjectionMatrix();
    // In the light theme just so much that the floor comes out in the grey it has on the drawing:
    // with more it was burnt to white, and the tiles and the words on it went with it.
    sun.intensity = r.dark ? 2.1 : 1.15;
    sky.intensity = r.dark ? 1.5 : 1.25;
    air.intensity = r.dark ? 0.35 : 0.75;

    // The floor, with what is marked on it.
    ground = keep(new MeshStandardMaterial({ roughness: 0.95, metalness: 0 }));
    lay(r.plan);
    const sheet = new Mesh(keep(new PlaneGeometry(r.W / 1000, r.D / 1000)), ground);
    sheet.rotation.x = -Math.PI / 2;
    sheet.position.set(r.W / 2000, 0, r.D / 2000);
    sheet.receiveShadow = true;
    world.add(sheet);
    // The slab under it.
    many([{ x0: -WALL, y0: -WALL, z0: -140, x1: r.W + WALL, y1: r.D + WALL, z1: -2 }], solid(colourOf(r.floor).multiplyScalar(0.7), 0.95), { into: world });

    // The walls, cut where there is a door.
    const walls: One[] = [];
    const run = (from: number, to: number, holes: [number, number][], put: (a: number, b: number) => void) => {
      let a = from;
      for (const [h0, h1] of holes.sort((p, q) => p[0] - q[0])) {
        if (h0 > a) put(a, h0);
        a = Math.max(a, h1);
      }
      if (to > a) put(a, to);
    };
    const along = (f: (o: HallRoom["openings"][number]) => boolean, x: boolean) => r.openings.filter(f).map((o): [number, number] => (x ? [o.x0, o.x1] : [o.y0, o.y1]));
    run(-WALL, r.W + WALL, along((o) => o.y1 <= 1, true), (a, b) => walls.push({ x0: a, x1: b, y0: -WALL, y1: 0, z0: -2, z1: LOW }));
    run(-WALL, r.W + WALL, along((o) => o.y0 >= r.D - 1, true), (a, b) => walls.push({ x0: a, x1: b, y0: r.D, y1: r.D + WALL, z0: -2, z1: LOW }));
    run(0, r.D, along((o) => o.x1 <= 1, false), (a, b) => walls.push({ x0: -WALL, x1: 0, y0: a, y1: b, z0: -2, z1: LOW }));
    run(0, r.D, along((o) => o.x0 >= r.W - 1, false), (a, b) => walls.push({ x0: r.W, x1: r.W + WALL, y0: a, y1: b, z0: -2, z1: LOW }));
    many(walls, solid(colourOf(r.mass), 0.9), { into: world, receive: true });

    // The racks. Every part of them is a box in the rack's own measure: u across its front from
    // the left as one faces it, v from the front to the back, z up.
    const skin: One[] = [];
    const frame: One[] = [];
    const bays: One[] = [];
    const lit: One[] = [];
    const glass: One[] = [];
    const shells: Cuboid[] = [];
    const ghosts: Cuboid[] = [];
    const [BODY, TOP] = [new Color("#2e2e30"), new Color("#39393b")];
    for (const [rack, k] of r.racks.entries()) {
      const turned = k.front === "x0" || k.front === "x1";
      const wide = turned ? k.y1 - k.y0 : k.x1 - k.x0;
      const deep = turned ? k.x1 - k.x0 : k.y1 - k.y0;
      const put = (u0: number, u1: number, v0: number, v1: number, z0: number, z1: number): Cuboid => {
        switch (k.front) {
          case "y1":
            return { x0: k.x0 + u0, x1: k.x0 + u1, y0: k.y1 - v1, y1: k.y1 - v0, z0, z1 };
          case "y0":
            return { x0: k.x1 - u1, x1: k.x1 - u0, y0: k.y0 + v0, y1: k.y0 + v1, z0, z1 };
          case "x1":
            return { x0: k.x1 - v1, x1: k.x1 - v0, y0: k.y1 - u1, y1: k.y1 - u0, z0, z1 };
          case "x0":
            return { x0: k.x0 + v0, x1: k.x0 + v1, y0: k.y0 + u0, y1: k.y0 + u1, z0, z1 };
        }
      };
      // A hair between two cabinets side by side.
      const gap = 5;
      if (k.ghost) {
        const b = put(gap, wide - gap, gap, deep - gap, 0, k.h);
        glass.push(b);
        ghosts.push(b);
        continue;
      }
      const body = { colour: BODY, rack, share: 0.6 };
      const [z0, z1] = [SILL, k.h - HEAD];
      skin.push({ ...put(gap, wide - gap, BACK, deep - BACK, 0, k.h - 14), ...body });
      for (const [a, b] of [[gap, POST], [wide - POST, wide - gap]] as const) {
        frame.push({ ...put(a, b, 0, BACK, 0, k.h - 14), ...body }, { ...put(a, b, deep - BACK, deep, 0, k.h - 14), ...body });
      }
      for (const [a, b] of [[0, BACK], [deep - BACK, deep]] as const) {
        frame.push({ ...put(POST, wide - POST, a, b, 0, z0), ...body }, { ...put(POST, wide - POST, a, b, z1, k.h - 14), ...body });
        // The bay is what is seen between the posts.
        bays.push(put(POST, wide - POST, a === 0 ? BACK - 3 : a, a === 0 ? b : a + 3, z0, z1));
      }
      frame.push({ ...put(gap, wide - gap, 0, deep, k.h - 14, k.h), colour: TOP, rack, share: 0.6 });
      shells.push(put(gap, wide - gap, 0, deep, 0, k.h));

      // Its light: a bar over the bay, and the front of the top with it where that is trouble.
      if (k.light) {
        const on = colourOf(k.light);
        // Whole, in two halves, or in three dashes: from where to where, and in which colour.
        const parts: [number, number, Color][] = k.dashes
          ? [0, 2, 4].map((n) => [gap + ((wide - 2 * gap) * n) / 5, gap + ((wide - 2 * gap) * (n + 1)) / 5, on])
          : k.half
            ? [[gap, wide / 2, on], [wide / 2, wide - gap, colourOf(k.half)]]
            : [[gap, wide - gap, on]];
        const [low, top] = k.ring ? [z1 + 8, k.h - 14] : [k.h - 52, k.h - 22];
        const far = k.ring ? deep * 0.2 : 46;
        for (const [from, to, colour] of parts) lit.push({ ...put(from, to, -4, 0, low, top), colour, rack }, { ...put(from, to, 0, far, k.h, k.h + 3), colour, rack });
      }

      // Its machines, each at its place: in their colours at the front, darker from behind.
      const [inner, high] = [wide - 2 * POST, z1 - z0];
      const slat = (d: HallSlat, rear: boolean, odd: boolean) => {
        const a = POST + d.x * inner + (d.w < 1 ? 3 : 0);
        const b = POST + (d.x + d.w) * inner - (d.w < 1 ? 3 : 0);
        const [v0, v1] = rear ? [deep - BACK, deep - BACK + 12] : [BACK - 20, BACK - 2];
        // Not so dark from behind that its colour is another one: a warning's yellow went to brown.
        const colour = colourOf(d.colour).lerp(BAY, (rear ? (d.behind ? 0.72 : 0.22) : d.behind ? 0.62 : 0) + (odd ? 0.14 : 0));
        // Seen from behind, its left is at the right.
        const [l, w] = rear ? [wide - b, wide - a] : [a, b];
        lit.push({ ...put(l, w, v0, v1, z0 + d.lo * high + 5, z0 + d.hi * high - 5), colour, rack });
      };
      // Every other one a step darker, so that a block of the same colour is read as machines.
      const step = (list: HallSlat[], rear: boolean) => [...list].sort((a, b) => a.lo - b.lo).forEach((d, n) => slat(d, rear, n % 2 === 1));
      step(k.slats.front, false);
      step(k.slats.rear, true);
    }
    const plate = keep(new MeshStandardMaterial({ roughness: 0.5, metalness: 0.15 }));
    many(skin, plate, { cast: true, receive: true });
    many(frame, plate, { cast: true, receive: true });
    many(bays, keep(new MeshBasicMaterial({ color: BAY })));
    // What is a colour with a meaning has no light or shadow on it: it is the one of the legend.
    many(lit, keep(new MeshBasicMaterial({ toneMapped: false })));
    many(glass, keep(new MeshStandardMaterial({ color: r.dark ? "#cfd3d6" : "#5c6064", transparent: true, opacity: 0.13, depthWrite: false, roughness: 0.4 })));
    edges(shells, 0xffffff, 0.16);
    edges(ghosts, r.dark ? 0xd5d5d5 : 0x55585c, 0.75);

    // The units, as tall as they are, with what one knows each by on top.
    const blocks: One[] = [];
    const clear: One[] = [];
    const seams: One[] = [];
    const rings: One[] = [];
    const hubs: One[] = [];
    const drums: One[] = [];
    const unitInk = new Color(r.dark ? "#4a4a4d" : "#dcdcde");
    const dark = new Color(r.dark ? "#1b1b1c" : "#8e8e92");
    const hub = new Color(r.dark ? "#7d7d80" : "#f4f4f5");
    for (const i of r.things) {
      if (i.clear) {
        clear.push(i);
        continue;
      }
      if (i.kind === "fan" || i.kind === "sensor") {
        drums.push({ ...i, colour: unitInk });
        if (i.kind === "fan") hubs.push(inset(i, 0.36, i.z1, i.z1 + 14, hub));
        continue;
      }
      blocks.push({ ...i, colour: unitInk });
      const [w, d] = [i.x1 - i.x0, i.y1 - i.y0];
      const across = w >= d;
      const [far, near] = across ? [w, d] : [d, w];
      if (i.kind === "cooling") {
        // The same fans as on the drawing.
        const n = Math.max(1, Math.min(6, Math.round(far / (near * 0.95))));
        const R = Math.min(near * 0.36, (far / n) * 0.4);
        for (let k = 0; k < n; k++) {
          const at = (far * (k + 0.5)) / n;
          const [x, y] = across ? [i.x0 + at, (i.y0 + i.y1) / 2] : [(i.x0 + i.x1) / 2, i.y0 + at];
          rings.push({ x0: x - R, x1: x + R, y0: y - R, y1: y + R, z0: i.z1, z1: i.z1 + 10, colour: dark });
          hubs.push({ x0: x - R * 0.26, x1: x + R * 0.26, y0: y - R * 0.26, y1: y + R * 0.26, z0: i.z1 + 6, z1: i.z1 + 22, colour: hub });
        }
      } else if (i.kind === "ups" || i.kind === "panel") {
        // Its doors: a seam between each two, over the top and down both long sides.
        const n = Math.max(2, Math.min(8, Math.round(far / (near * 0.42))));
        for (let k = 1; k < n; k++) {
          const at = (far * k) / n;
          seams.push(across ? { x0: i.x0 + at - 6, x1: i.x0 + at + 6, y0: i.y0 - 2, y1: i.y1 + 2, z0: 60, z1: i.z1 + 2, colour: dark } : { x0: i.x0 - 2, x1: i.x1 + 2, y0: i.y0 + at - 6, y1: i.y0 + at + 6, z0: 60, z1: i.z1 + 2, colour: dark });
        }
      }
    }
    const matt = keep(new MeshStandardMaterial({ roughness: 0.8, metalness: 0 }));
    many(blocks, matt, { cast: true, receive: true });
    many(seams, matt, { receive: true });
    many(drums, matt, { cast: true, receive: true, shape: round });
    many(rings, matt, { receive: true, shape: round });
    many(hubs, matt, { receive: true, shape: round });
    many(clear, keep(new MeshStandardMaterial({ color: colourOf(r.mass), transparent: true, opacity: 0.34, depthWrite: false, roughness: 0.9 })));
    edges(blocks, r.dark ? 0xffffff : 0x000000, 0.2);
    edges(clear, r.dark ? 0xffffff : 0x000000, 0.3);

    // The trays over the racks: two rails and the rungs between them.
    const steel: One[] = [];
    for (const y of r.trays) {
      const across = y.x1 - y.x0 >= y.y1 - y.y0;
      const [w, d] = [y.x1 - y.x0, y.y1 - y.y0];
      if (across) steel.push({ ...y, y1: y.y0 + 18 }, { ...y, y0: y.y1 - 18 });
      else steel.push({ ...y, x1: y.x0 + 18 }, { ...y, x0: y.x1 - 18 });
      for (let v = 150; v < (across ? w : d); v += 300) steel.push(across ? { ...y, x0: y.x0 + v, x1: y.x0 + v + 22, z1: y.z0 + 22 } : { ...y, y0: y.y0 + v, y1: y.y0 + v + 22, z1: y.z0 + 22 });
    }
    many(steel, solid(r.dark ? "#8b8b8f" : "#6f6f73", 0.5), { cast: true });
    fresh = true;
  }

  // fresh is whether the shadows are still to be worked out for what was built, and stood how far
  // the racks had risen when they were.
  let fresh = true;
  let stood = -1;

  function draw(v: HallView) {
    const [w, h] = [Math.round(v.width * v.dpr), Math.round(v.height * v.dpr)];
    if (canvas.width !== w || canvas.height !== h) gl.setSize(w, h, false);
    // The lens of lib/scene.ts as two matrices, so that the names and what is under the pointer,
    // which are found with that lens, lie on what is drawn here to the pixel.
    const a = (v.yaw * Math.PI) / 180;
    const b = (v.pitch * Math.PI) / 180;
    const [ca, sa, cb, sb] = [Math.cos(a), Math.sin(a), Math.cos(b), Math.sin(b)];
    const k = v.k * 1000;
    const [mx, mz] = [v.W / 2000, v.D / 2000];
    const [dx, dy] = [v.cx - v.ox, v.cy - v.oy];
    // Rows: to the right, up, and toward the eye, which is the origin.
    camera.matrixWorldInverse.set(
      k * ca, 0, -k * sa, -k * (ca * mx - sa * mz) + dx,
      -k * sa * cb, k * sb, -k * ca * cb, k * cb * (sa * mx + ca * mz) - dy,
      k * sa * sb, k * cb, k * ca * sb, -k * sb * (sa * mx + ca * mz) - v.eye,
      0, 0, 0, 1,
    );
    camera.matrixWorld.copy(camera.matrixWorldInverse).invert();
    const [near, far] = [v.eye * 0.05, v.eye * 4];
    camera.projectionMatrix.set(
      (2 * v.eye) / v.width, 0, 1 - (2 * v.ox) / v.width, 0,
      0, (2 * v.eye) / v.height, (2 * v.oy) / v.height - 1, 0,
      0, 0, -(far + near) / (far - near), (-2 * far * near) / (far - near),
      0, 0, -1, 0,
    );
    camera.projectionMatrixInverse.copy(camera.projectionMatrix).invert();
    standing.scale.y = Math.max(0.001, v.rise);
    if (fresh || stood !== v.rise) {
      gl.shadowMap.needsUpdate = true;
      [fresh, stood] = [false, v.rise];
    }
    gl.render(scene, camera);
  }

  return {
    build,
    lay,
    shade,
    draw,
    dispose() {
      for (const h of held) h.dispose();
      picture?.dispose();
      unit.dispose();
      round.dispose();
      sun.dispose();
      gl.dispose();
    },
  };
}

// inset is a share of a box's middle, between two heights.
function inset(b: Cuboid, share: number, z0: number, z1: number, colour: Color): Cuboid & { colour: Color } {
  const [w, d] = [((b.x1 - b.x0) * (1 - share)) / 2, ((b.y1 - b.y0) * (1 - share)) / 2];
  return { x0: b.x0 + w, x1: b.x1 - w, y0: b.y0 + d, y1: b.y1 - d, z0, z1, colour };
}
