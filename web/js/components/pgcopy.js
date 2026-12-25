import * as api from "/assets/js/api.js";
import { h, icon, poll } from "/assets/js/dom.js";
import { dialog } from "/assets/js/components/dialog.js";
import { dataTable, pager, searchBox } from "/assets/js/components/list.js";

export function postgresCopy() {
  const path = "/api/server/postgres-copy";
  const selected = new Map();
  const results = new Map();
  let query = "", offset = 0, limit = 25, request = 0;
  let running = false, destroyed = false, stop = null;

  const status = h("p", { class: "muted", role: "status" }, "Memuat database…");
  const message = h("p", { class: "err", role: "alert", hidden: true });
  const refresh = h("button", { class: "btn", type: "button", onclick: reload, "aria-label": "Muat ulang daftar database" }, icon("refresh-cw"));
  const batch = h("button", { class: "btn pri", type: "button", disabled: true, onclick: () => choose([...selected.values()]) });
  const search = term => { query = term.trim(); offset = 0; void reload(); };
  const { el: searchControl } = searchBox({ label: "Cari database atau pemilik", placeholder: "Cari database atau pemilik", onInput: search });
  const pages = pager({
    unit: "database",
    onPage(value) { offset = value; void reload(); },
    onSize(value) { limit = value; offset = 0; void reload(); },
  });
  pages.el.hidden = true;
  const table = dataTable({
    label: "Database yang bisa disalin",
    columns: [
      { key: "select", label: "Pilih", cell: db => h("input", {
        type: "checkbox", "aria-label": "Pilih " + db.name, checked: selected.has(db.id),
        disabled: running || selected.size >= 25 && !selected.has(db.id),
        onchange: e => {
          if (e.target.checked) selected.set(db.id, db);
          else selected.delete(db.id);
          paintRows();
          table.tbody.querySelector(`tr[data-id="${db.id}"] input`)?.focus();
        },
      }) },
      { key: "name", label: "Database", cell: db => h("span", { class: "mono" }, db.name) },
      { key: "owner", label: "Pemilik", cell: db => db.owner },
      { key: "status", label: "Status", cell: db => {
        const job = results.get(db.id);
        if (job?.state === "ready") return h("div", {}, "Salinan siap", h("div", { class: "mono muted pg-copy-target" }, job.container));
        if (job?.state === "failed") return h("span", { class: "errtext" }, job.error);
        return job?.state === "running" ? "Menyalin…" : job?.state === "queued" ? "Mengantre" : "Siap disalin";
      } },
      { key: "action", label: "Tindakan", cell: db => h("button", {
        class: "btn sm", type: "button", disabled: running, "aria-label": `Migrasi ${db.name}`, onclick: () => choose([db]),
      }, "Migrasi") },
    ],
    rowAttrs: db => ({ "data-id": db.id }),
  });
  table.el.hidden = true;
  let rows = [];
  const node = h("section", { class: "card" },
    h("header", {}, h("div", {}, h("h3", {}, "Migrasi PostgreSQL ke Docker"),
      h("p", {}, "Buat salinan dari database yang tercatat di Runova."))),
    h("div", { class: "bd migration-list" }, h("div", { class: "toolbar" }, searchControl, refresh, batch),
      message, status, table.el, pages.el));

  function paintRows() {
    batch.textContent = selected.size ? `Migrasi terpilih (${selected.size}/25)` : "Migrasi terpilih";
    batch.disabled = running || selected.size === 0;
    table.set(rows);
    table.el.hidden = rows.length === 0;
  }
  paintRows();

  async function reload() {
    if (destroyed) return;
    const current = ++request;
    try {
      const data = await api.get(path + "?" + new URLSearchParams({ q: query, offset, limit }));
      if (destroyed || current !== request) return;
      if (offset && offset >= data.total) {
        offset = Math.max(0, Math.floor((data.total - 1) / limit) * limit);
        return reload();
      }
      message.hidden = true;
      running = data.running;
      for (const job of data.jobs || []) results.set(job.database_id, job);
      rows = data.databases;
      status.textContent = running ? "Migrasi berjalan satu per satu di latar belakang."
        : !rows.length ? query ? "Tidak ada database yang cocok." : "Belum ada database yang dapat disalin." : "";
      pages.set({ total: data.total, offset, limit });
      paintRows();
      if (running && !stop) stop = poll(reload, 3000);
      if (!running && stop) { stop(); stop = null; }
    } catch (e) {
      if (destroyed || current !== request) return;
      status.textContent = "";
      message.textContent = e.status === 404 ? "Migrasi Docker tidak tersedia di server ini." : e.message;
      message.hidden = false;
    }
  }

  async function choose(databases) {
    await dialog({
      title: "Migrasi PostgreSQL ke Docker",
      submit: databases.length === 1 ? "Buat salinan" : `Salin ${databases.length} database`,
      body: [
        h("ul", { class: "migration-selection" }, databases.map(d => h("li", { class: "mono" }, d.name))),
        h("p", {}, "Salinan dibuat di volume baru. Aplikasi tetap memakai database sumber."),
      ],
      onSubmit: async () => {
        await api.post(path, { database_ids: databases.map(db => db.id) });
        selected.clear();
        await reload();
      },
    });
  }

  return { node, reload, destroy() { destroyed = true; stop?.(); } };
}
