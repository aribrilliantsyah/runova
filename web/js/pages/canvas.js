import * as api from "/assets/js/api.js";
import { h, icon, fmtMB, fmtSize } from "/assets/js/dom.js";
import { statusOf } from "/assets/js/kinds.js";
import { ctx } from "/assets/js/ctx.js";
import * as session from "/assets/js/session.js";
import { dialog } from "/assets/js/components/dialog.js";

const width = 216;
const height = 90;
const row = 122;
const svgNS = "http://www.w3.org/2000/svg";

function diagram(apps, databases, pgDown, projectID) {
  const key = `runova.canvas.${session.current().id}${projectID ? "." + projectID : ""}`;
  let saved;
  try { saved = JSON.parse(localStorage.getItem(key)); } catch { /* Layout is optional. */ }
  const lines = document.createElementNS(svgNS, "svg");
  lines.setAttribute("aria-hidden", "true");
  const stage = h("div", { class: "canvas-stage" }, lines);
  const viewport = h("div", { class: "canvas-viewport", tabindex: 0, role: "region", "aria-label": "Peta layanan, gulir untuk menjelajah" }, stage);
  const nodes = [];
  const edges = [];
  const groups = new Map(databases.map(db => [db.id, []]));
  const standalone = [];
  for (const app of apps) (groups.get(app.database_id) || standalone).push(app);

  function node(id, x, y, name, type, symbol, detail, href) {
    const start = saved?.[id];
    const valid = Array.isArray(start) && start.length === 2 && start.every(v => Number.isFinite(v) && v >= 0 && v <= 100000);
    const el = h("a", { class: "canvas-node", href, draggable: "false" },
      h("small", {}, icon(symbol), type), h("strong", { title: name }, name), h("span", { class: "sub" }, detail));
    const n = { id, x: valid ? start[0] : x, y: valid ? start[1] : y, home: [x, y], el };
    nodes.push(n);
    stage.append(el);
    let drag;
    let moved = false;
    el.addEventListener("pointerdown", e => {
      if (e.button !== 0 || !e.isPrimary) return;
      moved = false;
      drag = { x: e.clientX, y: e.clientY, left: n.x, top: n.y, pointer: e.pointerId };
      el.setPointerCapture(e.pointerId);
    });
    el.addEventListener("pointermove", e => {
      if (drag?.pointer !== e.pointerId) return;
      const dx = e.clientX - drag.x, dy = e.clientY - drag.y;
      if (!moved && Math.hypot(dx, dy) < 5) return;
      moved = true;
      n.x = Math.max(0, drag.left + dx / scale);
      n.y = Math.max(0, drag.top + dy / scale);
      paint();
    });
    el.addEventListener("lostpointercapture", () => {
      if (drag && moved) persist();
      drag = null;
    });
    el.addEventListener("click", e => { if (moved && e.detail) e.preventDefault(); });
    return n;
  }

  function appNode(app, index, db) {
    const detail = statusOf(app.status)[1] + " · " + fmtMB(app.memory_mb);
    const n = node("app-" + app.id, 24, 24 + index * row, app.name, "Aplikasi", "package", detail, "#/apps/" + app.id);
    if (db) n.el.setAttribute("aria-label", `${app.name}, ${detail}, terhubung ke ${db.name}`);
    return n;
  }
  let index = 0;
  for (const db of databases) {
    const members = groups.get(db.id);
    const count = Math.max(1, members.length);
    const detail = pgDown ? "PostgreSQL tidak tersedia" : fmtSize(db.size_bytes);
    const dest = node("db-" + db.id, members.length ? 324 : 24, 24 + (index + (count - 1) / 2) * row, db.name, "PostgreSQL", "database", detail, "#/databases?id=" + db.id);
    members.forEach((app, i) => {
      const line = document.createElementNS(svgNS, "path");
      lines.append(line);
      edges.push({ from: appNode(app, index + i, db), to: dest, line });
    });
    index += count;
  }
  for (const app of standalone) appNode(app, index++);

  let scale = 1;
  function persist() {
    try { localStorage.setItem(key, JSON.stringify(Object.fromEntries(nodes.map(n => [n.id, [n.x, n.y]])))); } catch { /* Works without storage. */ }
  }
  function paint() {
    let right = 0, bottom = 0;
    for (const n of nodes) {
      n.el.style.transform = `translate(${n.x}px,${n.y}px)`;
      right = Math.max(right, n.x + width);
      bottom = Math.max(bottom, n.y + height);
    }
    stage.style.width = (right + 24) + "px";
    stage.style.height = (bottom + 24) + "px";
    for (const { from, to, line } of edges) {
      const x = from.x + width, y = from.y + height / 2, end = to.y + height / 2;
      const mid = (x + to.x) / 2;
      line.setAttribute("d", `M${x} ${y} C${mid} ${y},${mid} ${end},${to.x} ${end}`);
    }
  }
  const zoom = h("select", { class: "f", "aria-label": "Zoom canvas" },
    [50, 75, 100, 125, 150].map(v => h("option", { value: v, selected: v === 100 }, v + "%")));
  zoom.addEventListener("change", () => { scale = Number(zoom.value) / 100; stage.style.zoom = String(scale); });
  const reset = h("button", { class: "btn sm", type: "button", onclick: () => {
    for (const n of nodes) [n.x, n.y] = n.home;
    persist();
    paint();
    viewport.scrollTo(0, 0);
  } }, icon("layout-grid"), "Susun otomatis");
  paint();
  return [h("div", { class: "canvas-tools" }, h("span", {}, apps.length + " aplikasi · " + databases.length + " database"), zoom, reset), viewport];
}

export async function renderCanvas(page, id) {
  const project = await api.get("/api/projects/" + encodeURIComponent(id));
  if (!page.isConnected) return;
  const projectID = project.id;
  const title = project.name;
  const deployURL = "#/projects/" + projectID + "/deploy";
  ctx.shell.setCrumb([["network", "Proyek", "/projects"], [null, title, "/projects/" + projectID]]);
  const body = h("div", { class: "pb" });
  const refresh = h("button", { class: "ibtn", type: "button", title: "Muat ulang canvas", "aria-label": "Muat ulang canvas", onclick: load }, icon("refresh-cw"));
  const addDB = h("button", { class: "btn", type: "button", disabled: true, onclick: createDatabase }, icon("database"), "Tambah database");
  const actions = h("div", { class: "acts" }, refresh, addDB, h("a", { class: "btn pri", href: deployURL }, icon("plus"), "Deploy aplikasi"));
  page.append(h("div", { class: "ph" }, h("div", { class: "project-crumb" }, h("h1", {}, title), h("p", {}, "Canvas layanan")), actions), body);
  async function createDatabase() {
    const input = h("input", { class: "f", id: "project-database-name", autocomplete: "off", required: true });
    const created = await dialog({
      title: "Tambah PostgreSQL",
      submit: "Buat database",
      body: h("div", { class: "fld" }, h("label", { for: input.id }, "Nama database"), input),
      onSubmit: () => api.post("/api/databases", { suffix: input.value.trim(), project_id: projectID }),
    });
    if (created?.id && page.isConnected) await load();
  }
  async function load() {
    refresh.disabled = true;
    addDB.disabled = true;
    actions.querySelector('a[href="#/dbx"]')?.remove();
    body.replaceChildren(h("div", { class: "loading", role: "status" }, "Memuat layanan…"));
    try {
      const [a, d, info] = await Promise.all([api.get("/api/apps"), api.get("/api/databases"), api.get("/api/info")]);
      if (!page.isConnected) return;
      ctx.shell.showAppUsage(a);
      ctx.shell.showDatabaseCount(d);
      const apps = a.apps.filter(app => (app.project_id ?? null) === projectID);
      const linked = new Set(apps.map(app => app.database_id));
      const databases = d.databases.filter(db => (db.project_id ?? null) === projectID || linked.has(db.id));
      addDB.disabled = d.create_disabled || d.pg_down || d.used >= d.limit;
      addDB.title = d.create_disabled ? "Pembuatan database dinonaktifkan admin" : d.pg_down ? "PostgreSQL tidak tersedia" : d.used >= d.limit ? "Kuota database habis" : "";
      if (info.dbx_enabled && databases.length && !d.pg_down) {
        actions.prepend(h("a", { class: "btn", href: "#/dbx", target: "_blank", rel: "noopener", title: "Buka semua database milikmu di DBX" }, "Buka DBX", icon("external-link")));
      }
      if (apps.length || databases.length) body.replaceChildren(...diagram(apps, databases, d.pg_down, projectID));
      else body.replaceChildren(h("div", { class: "empty" }, h("span", { class: "ic" }, icon("network")), h("b", {}, "Canvas masih kosong"), h("span", {}, "Deploy aplikasi atau tambahkan database untuk mulai.")));
    } catch (e) {
      body.replaceChildren(h("div", { class: "err", role: "alert" }, e.message), h("button", { class: "btn", type: "button", onclick: load }, "Coba lagi"));
    } finally {
      refresh.disabled = false;
    }
  }
  await load();
}
