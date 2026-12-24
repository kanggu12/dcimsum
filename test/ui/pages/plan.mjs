// The floor plan and the rack's page. Hall A gets a second row of racks facing the first across
// a cold aisle, cooling units on the far wall, UPS cabinets behind a partition, a door, a column
// and labels, as a real hall has; one rack gets devices that overlap, half-width devices and a
// vertical PDU, so the elevation shows each case.
let extra = {};

export async function seed({ api, ids }) {
  const hall = ids.hall;
  const rackB = [];
  for (let i = 0; i < 8; i++) {
    rackB.push(
      await api("POST", "/racks", {
        room_id: hall,
        name: `B${String(i + 1).padStart(2, "0")}`,
        row_label: "B",
        x_mm: 1200 + i * 600,
        y_mm: 4200,
        // Turned to face row A across the cold aisle.
        rotation: 180,
        width_mm: 600,
        depth_mm: 1200,
        height_u: 42,
        status: i >= 6 ? "planned" : "active",
      }),
    );
  }
  const objects = [
    { kind: "zone", label: "Cold aisle", x_mm: 1200, y_mm: 3000, w_mm: 4800, d_mm: 1200 },
    { kind: "cooling", label: "CRAC-1", x_mm: 10500, y_mm: 1200, w_mm: 900, d_mm: 1800 },
    { kind: "cooling", label: "CRAC-2", x_mm: 10500, y_mm: 4500, w_mm: 900, d_mm: 1800 },
    { kind: "wall", label: "", x_mm: 0, y_mm: 6900, w_mm: 4800, d_mm: 150 },
    { kind: "ups", label: "UPS-1", x_mm: 600, y_mm: 7500, w_mm: 1200, d_mm: 800 },
    { kind: "ups", label: "UPS-2", x_mm: 2100, y_mm: 7500, w_mm: 1200, d_mm: 800 },
    { kind: "door", label: "Door", x_mm: 7800, y_mm: 8100, w_mm: 900, d_mm: 900 },
    { kind: "column", label: "", x_mm: 7200, y_mm: 3300, w_mm: 600, d_mm: 600 },
    { kind: "label", label: "Row A", x_mm: 1200, y_mm: 1200, w_mm: 1800, d_mm: 500 },
    { kind: "label", label: "Row B", x_mm: 1200, y_mm: 5500, w_mm: 1800, d_mm: 500 },
    // What else stands, hangs and lies in a room: the cold air's tiles, a tray over the racks to
    // the wall, the power panel they are fed from, a circulator, a sensor, the ramp to the door.
    { kind: "tile", label: "", x_mm: 2400, y_mm: 3000, w_mm: 600, d_mm: 600 },
    { kind: "tile", label: "", x_mm: 3600, y_mm: 3600, w_mm: 600, d_mm: 600 },
    { kind: "tray", label: "Tray 1", x_mm: 1200, y_mm: 2550, w_mm: 8400, d_mm: 300 },
    { kind: "panel", label: "PDB-1", x_mm: 4200, y_mm: 7050, w_mm: 800, d_mm: 300 },
    { kind: "fan", label: "Fan", x_mm: 9300, y_mm: 3300, w_mm: 500, d_mm: 500 },
    { kind: "sensor", label: "T-1", x_mm: 3300, y_mm: 3450, w_mm: 300, d_mm: 300 },
    { kind: "ramp", label: "Ramp", x_mm: 7800, y_mm: 6600, w_mm: 900, d_mm: 1500 },
    { kind: "arrow", label: "Air", x_mm: 9000, y_mm: 2100, w_mm: 1500, d_mm: 300, rotation: 180 },
  ];
  for (const o of objects) await api("POST", "/room-objects", { room_id: hall, rotation: 0, ...o });

  // Roles get colours for the plan.
  const roles = (await api("GET", "/roles")).items;
  const colours = { Compute: "#5b7fd6", GPU: "#9a6bd1", Storage: "#3f9f8f", Network: "#c27c3a", Management: "#7d8794" };
  for (const r of roles) {
    if (colours[r.name]) await api("PUT", `/roles/${r.id}`, { name: r.name, color: colours[r.name], description: "" }, { "If-Match": `"${r.version}"` });
  }

  // A02: an overlap placed on purpose, two half-width devices, a shallow patch panel at the
  // rear, and a vertical PDU in no unit.
  const a02 = ids.racks[1];
  const base = { kind: "server", status: "active", ssh_port: 22, bmc_protocol: "auto", bmc_tls: "pin", collect_enabled: false, tags: [] };
  await api("POST", "/devices?force=true", { ...base, name: "cn-legacy-12", rack_id: a02, position_u: 12, height_u: 1, face: "front", full_depth: true, bays: 1, bay: 1, recorded_model: "PowerEdge R650" });
  await api("POST", "/devices", { ...base, name: "kvm-a02", kind: "other", rack_id: a02, position_u: 40, height_u: 1, face: "front", full_depth: false, bays: 2, bay: 1 });
  await api("POST", "/devices", { ...base, name: "console-a02", kind: "other", rack_id: a02, position_u: 40, height_u: 1, face: "front", full_depth: false, bays: 2, bay: 2 });
  await api("POST", "/devices", { ...base, name: "pp-a02-rear", kind: "patch_panel", rack_id: a02, position_u: 41, height_u: 1, face: "rear", full_depth: false, bays: 1, bay: 1 });
  await api("POST", "/devices", { ...base, name: "pdu-a02-l", kind: "pdu", rack_id: a02, position_u: null, height_u: 0, face: "rear", full_depth: false, bays: 1, bay: 1 });

  // B01-B03 get a few storage devices, so row B is not all empty.
  for (const [n, rack] of rackB.slice(0, 3).entries()) {
    for (let u = 1; u <= 13; u += 4) {
      await api("POST", "/devices", {
        ...base,
        kind: "storage",
        status: n === 2 && u === 9 ? "decommissioning" : "active",
        role_id: ids.roles.Storage,
        name: `st-b${n + 1}-${u}`,
        rack_id: rack.id,
        position_u: u,
        height_u: 4,
        face: "front",
        full_depth: true,
        bays: 1,
        bay: 1,
        recorded_model: "ME5084",
      });
    }
  }
  // Cables from the storage of B01 to the racks of row A, for the lines of a picked rack.
  const all = (await api("GET", "/devices?limit=500")).items;
  const in_ = (rack) => all.filter((d) => d.rack_id === rack && d.kind !== "pdu");
  const b01 = in_(rackB[0].id);
  for (const [n, rack] of ids.racks.slice(0, 4).entries()) {
    for (let k = 0; k <= n && in_(rack)[k]; k++) {
      await api("POST", "/cables", { kind: k === 1 ? "copper" : "fiber", status: n === 3 ? "planned" : "connected", a: { device_id: b01[k].id, port: `plan-${n}${k}` }, b: { device_id: in_(rack)[k].id, port: `plan-${n}${k}` } });
    }
  }
  // A budget on A01, shown in its rack's head and the plan's panel.
  const a01 = await api("GET", `/racks/${ids.racks[0]}`);
  const { id, version, created_at, updated_at, room_name, used_u, weight_kg, unweighed, devices, worst_status, worst_health, own_health, own_issues, reservations, reserved_u, reserved_w, reserved_kg, pdu_power_w, team, ...input } = a01;
  await api("PUT", `/racks/${id}`, { ...input, power_budget_w: 12000 }, { "If-Match": `"${version}"` });
  extra = { a02, a03: ids.racks[2], b01: rackB[0].id };
}

export async function run({ page, base, ids, width, ko, shot }) {
  const wide = width >= 1000;

  // The first room, as someone meets it before any room exists: the lists are answered empty.
  await page.route("**/api/v1/rooms", (r) => r.fulfill({ json: { items: [], total: 0 } }));
  await page.route("**/api/v1/sites", (r) => r.fulfill({ json: { items: [], total: 0 } }));
  await page.route("**/api/v1/racks", (r) => r.fulfill({ json: { items: [], total: 0 } }));
  await page.goto(base + "/plan");
  await page.locator("main form").waitFor();
  await shot("plan-first");
  await page.unrouteAll();

  await page.goto(base + "/plan");
  await page.locator("main ul li a").first().waitFor();
  await shot("plan-rooms", true);

  await page.goto(`${base}/plan/${ids.hall}`);
  const rackA03 = page.locator(`[data-key="rack:${extra.a03}"]`);
  await rackA03.waitFor();
  await shot("plan-hall");

  await rackA03.click();
  await page.locator("aside").getByRole("link", { name: ko ? "랙 열기" : "Open rack" }).waitFor();
  await shot("plan-rack");

  // A rack with cables: their lines, and the racks they go to in the panel.
  await page.locator(`[data-key="rack:${extra.b01}"]`).click();
  await page.locator("[data-links]").waitFor();
  await shot("plan-cables");
  // Back to A03, whose name the 3D view keeps on a phone as the one picked. The card is not for
  // what is picked, so it is looked at on the rack beside it.
  if (!wide) await page.keyboard.press("Escape");
  await rackA03.click();
  if (wide) {
    // The card of a rack under a resting pointer, and the menu of the right button.
    await page.mouse.move(5, 5);
    await page.locator(`[data-key="rack:${extra.a02}"]`).hover();
    await page.locator("[data-hover-card]").waitFor();
    await shot("plan-card");
    await page.mouse.move(5, 5);
    await rackA03.click({ button: "right" });
    await page.locator("[data-plan-menu]").waitFor();
    await shot("plan-menu");
    await page.keyboard.press("Escape");
  }
  if (wide) {
    // Painted by units used.
    await page.getByRole("button", { name: ko ? "진단" : "Health" }).click();
    await page.getByRole("option", { name: ko ? "공간 사용률" : "Space used" }).click();
    await shot("plan-paint-fill");
    await page.getByRole("button", { name: ko ? "공간 사용률" : "Space used" }).click();
    await page.getByRole("option", { name: ko ? "진단" : "Health" }).click();
  }

  // The 3D view: the racks standing, then one picked by a click on its top; back to 2D after.
  await page.getByRole("button", { name: "3D", exact: true }).click();
  const top3 = page.locator(`[data-drawing] [data-key="rack:${extra.a03}"]`);
  await top3.waitFor();
  await shot("plan-3d");
  const tb = await top3.boundingBox();
  if (tb) await page.mouse.click(tb.x + tb.width / 2, tb.y + tb.height / 2);
  await page.locator("aside").getByRole("link", { name: ko ? "랙 열기" : "Open rack" }).waitFor();
  await shot("plan-3d-rack");
  await page.getByRole("button", { name: "2D", exact: true }).click();
  await rackA03.waitFor();

  // Editing: two racks moved, so the panel's head holds the save.
  await page.getByRole("button", { name: ko ? "도면 편집" : "Edit plan" }).click();
  const box = await rackA03.boundingBox();
  if (box) {
    await page.mouse.move(box.x + box.width / 2, box.y + box.height / 2);
    await page.mouse.down();
    await page.mouse.move(box.x + box.width / 2 + 30, box.y + box.height / 2 + 60, { steps: 6 });
    await page.mouse.move(box.x + box.width / 2 + 60, box.y + box.height / 2 + 120, { steps: 6 });
    await page.mouse.up();
  }
  await page.keyboard.press("r");
  await shot("plan-editing");
  // The tools: two rows of racks under the pointer, and the same put down; a cooling unit picked,
  // with its handles and the distances to what stands around it; a whole row picked.
  const floor = async (x, y) => {
    const p = await page.locator("[data-paper]").boundingBox();
    const s = p.width / 12000;
    return [p.x + x * s, p.y + y * s];
  };
  const tool = (en, k) => page.getByRole("group", { name: ko ? "그리기 도구" : "Drawing tools" }).getByRole("button", { name: ko ? k : en }).click();
  await tool("Racks", "랙");
  await page.mouse.move(...(await floor(6900, 900)));
  await page.mouse.down();
  await page.mouse.move(...(await floor(9300, 2500)), { steps: 8 });
  await shot("plan-drawing");
  await page.mouse.up();
  await shot("plan-drawn");
  await tool("Measure", "거리 측정");
  await page.mouse.move(...(await floor(6000, 5000)));
  await page.mouse.down();
  await page.mouse.move(...(await floor(10500, 5000)), { steps: 8 });
  await page.mouse.up();
  await shot("plan-measure");
  await tool("Select", "선택");
  await page.mouse.click(...(await floor(10950, 5400)));
  await shot("plan-object");
  if (wide) {
    await page.mouse.dblclick(...(await floor(1500, 4800)));
    await shot("plan-row");
  }
  if (wide) {
    // Every shortcut of the mode, in the list that "?" opens; Escape closes it and nothing else.
    await page.keyboard.press("?");
    const list = page.getByRole("alertdialog", { name: ko ? "단축키" : "Shortcuts" });
    await list.waitFor();
    await shot("plan-keys");
    await page.keyboard.press("Escape");
    await list.waitFor({ state: "detached" });
  }

  // What was drawn is taken off again without a question; what holds devices stays and says so.
  await page.keyboard.press("Delete");
  if (wide) await page.getByText(ko ? /먼저 이동하세요/ : /out first/).first().waitFor();
  await shot("plan-delete");
  // Leaving editing with a drawing not saved asks whether to save it; it is dropped here.
  await page.getByRole("button", { name: ko ? "완료" : "Done" }).click();
  await page.getByRole("alertdialog").getByRole("button", { name: ko ? "버리기" : "Discard" }).click();

  if (wide) await conflict({ page, base, ids, ko, shot });
  await around({ page, base, ids, ko, shot });

  // Opened at a rack from a link: centred on it, close up, with the minimap to find the way.
  await page.goto(`${base}/plan/${ids.hall}?rack=${extra.a02}`);
  await page.locator(`[data-key="rack:${extra.a02}"]`).waitFor();
  await page.locator("aside").getByRole("link", { name: ko ? "랙 열기" : "Open rack" }).waitFor();
  await shot("plan-linked");

  await page.goto(`${base}/racks/${extra.a02}`);
  await page.locator("main h1").waitFor();
  await page.getByText("cn-legacy-12").first().waitFor();
  await shot("rack", true);
  if (!wide) {
    // Below the width where the two faces stand side by side, the long runs of free units are
    // a line each; pressing one opens it. B01 is filled to U16 and free above.
    await page.goto(`${base}/racks/${extra.b01}`);
    await page.getByText("st-b1-13").first().waitFor();
    await shot("rack-folded", true);
    await page.getByTitle(ko ? "빈 공간 펼치기" : "Show the empty units").first().click();
    await shot("rack-unfolded", true);
    return;
  }

  await page.getByRole("button", { name: ko ? "U39에 장비 추가" : "Add a device at U39" }).first().click();
  await page.getByRole("dialog").waitFor();
  await shot("rack-add");
  await page.keyboard.press("Escape");

  await page.getByRole("button", { name: ko ? "랙 편집" : "Edit rack" }).click();
  await page.getByRole("dialog").waitFor();
  await shot("rack-edit");
  await page.getByRole("dialog").getByRole("button", { name: ko ? "삭제" : "Delete" }).click();
  await page.getByRole("alertdialog").waitFor();
  // A rack that still has devices is not asked about: the dialog names what is in it.
  await page.getByRole("alertdialog").getByText("cn013").waitFor();
  await shot("rack-delete-refused");
  await page.keyboard.press("Escape");
  await page.keyboard.press("Escape");
}

// around is the plan with what is not drawn on it: who else has it open, the ways to take it along,
// and a picture under it, with the tool that moves it. The picture is taken away afterwards.
async function around({ page, base, ids, ko, shot }) {
  const since = new Date().toISOString();
  await page.route("**/api/v1/rooms/*/presence", (r) =>
    r.request().method() === "PUT" ? r.fulfill({ json: { items: ["Mina Park", "Jonas Weber"].map((name, i) => ({ room_id: ids.hall, user_id: 90 + i, name, editing: i === 0, since })) } }) : r.continue(),
  );
  await page.goto(`${base}/plan/${ids.hall}`);
  await page.locator("button:has([data-here])").click();
  await shot("plan-here");
  await page.keyboard.press("Escape");
  await page.getByRole("button", { name: ko ? "내보내기" : "Export", exact: true }).click();
  await shot("plan-export");
  await page.keyboard.press("Escape");
  await page.unrouteAll();

  // A drawing of the hall as an architect's program writes one: black lines on white paper.
  const file = await page.evaluate(() => {
    const c = document.createElement("canvas");
    [c.width, c.height] = [1300, 1000];
    const g = c.getContext("2d");
    g.fillStyle = "#fff";
    g.fillRect(0, 0, 1300, 1000);
    g.lineWidth = 14;
    g.strokeRect(50, 50, 1200, 900);
    g.lineWidth = 3;
    for (let x = 170; x < 1250; x += 120) g.strokeRect(x - 12, 38, 24, 24);
    g.strokeRect(700, 600, 400, 350);
    g.font = "36px sans-serif";
    g.fillStyle = "#000";
    g.fillText("ELEC. ROOM 2-14", 730, 780);
    return c.toDataURL("image/png").split(",")[1];
  });
  const me = await (await page.request.get(base + "/api/v1/auth/me")).json();
  const headers = { "X-CSRF-Token": me.csrf, "Content-Type": "application/json" };
  const at = `${base}/api/v1/rooms/${ids.hall}/picture`;
  const put = await page.request.put(at, { headers, data: { file } });
  if (!put.ok()) throw new Error(`the picture: ${put.status()} ${await put.text()}`);
  await page.goto(`${base}/plan/${ids.hall}?edit=1`);
  await page.locator("image[data-picture]").waitFor();
  await page.getByRole("group", { name: ko ? "그리기 도구" : "Drawing tools" }).getByRole("button", { name: ko ? "배경 이미지" : "Background" }).click();
  await shot("plan-picture");
  const { version } = await put.json();
  await page.request.delete(at, { headers: { ...headers, "If-Match": `"${version}"` } });
}

// conflict saves a move after someone else moved the same rack: the save is refused whole, the
// dialog names who moved it, and keeping one's own place saves it over theirs. The rack is put
// back where it was afterwards, so the next run starts from the same plan.
async function conflict({ page, base, ids, ko, shot }) {
  const me = await (await page.request.get(base + "/api/v1/auth/me")).json();
  const call = async (method, path, body) => {
    const r = await page.request.fetch(base + "/api/v1" + path, { method, headers: { "X-CSRF-Token": me.csrf, "Content-Type": "application/json" }, data: body });
    if (!r.ok()) throw new Error(`${method} ${path}: ${r.status()} ${await r.text()}`);
    return r.json();
  };
  const id = ids.racks[7];
  const was = await call("GET", `/racks/${id}`);
  const moveTo = async (x) => {
    const now = await call("GET", `/racks/${id}`);
    await call("POST", `/rooms/${ids.hall}/layout`, { moves: [{ entity: "rack", id, version: now.version, x_mm: x, y_mm: was.y_mm, rotation: was.rotation ?? 0 }] });
  };

  await page.goto(`${base}/plan/${ids.hall}?edit=1&rack=${id}`);
  await page.locator(`[data-key="rack:${id}"]`).waitFor();
  await page.keyboard.press("ArrowRight");
  await page.keyboard.press("ArrowRight");
  // Someone else moves the same rack meanwhile.
  await moveTo(was.x_mm + 1200);
  await page.keyboard.press("Control+s");
  await page.getByRole("alertdialog").getByText(ko ? "상대방 변경 적용" : "Apply their changes", { exact: true }).first().waitFor();
  await page.getByRole("alertdialog").getByText(/\d\d:\d\d/).waitFor();
  await shot("plan-conflict");
  await page.getByRole("alertdialog").getByRole("button", { name: ko ? "내 변경으로 덮어쓰기" : "Overwrite with mine" }).click();
  await page.getByText(ko ? "변경 1건을 저장했습니다." : "Saved 1 change.").waitFor();
  const after = await call("GET", `/racks/${id}`);
  if (after.x_mm !== was.x_mm + 600) throw new Error(`kept move not saved: x ${after.x_mm}, want ${was.x_mm + 600}`);
  await moveTo(was.x_mm);
}
