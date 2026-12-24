import * as api from "/assets/js/api.js";
import { h, icon, poll } from "/assets/js/dom.js";
import { dialog } from "/assets/js/components/dialog.js";
import { toast } from "/assets/js/toast.js";

export function postgresCopy() {
  const path = "/api/server/postgres-copy";
  const status = h("p", { class: "muted", role: "status" }, "Memuat status…");
  const open = h("button", { class: "btn", type: "button", disabled: true, onclick: choose }, icon("database"), "Migrasi ke Docker");
  const node = h("section", { class: "card", hidden: true },
    h("header", {}, h("h3", {}, "Migrasi PostgreSQL")),
    h("div", { class: "bd" }, status, open));
  let data;
  let stop;
  let destroyed = false;
  async function reload() {
    try {
      const result = await api.get(path);
      if (destroyed) return;
      data = result;
      node.hidden = false;
      const { state, database, container, error } = data.job;
      open.disabled = state === "running" || !data.databases?.length;
      status.textContent = state === "running" ? `Menyalin ${database} ke PostgreSQL Docker…`
        : state === "ready" ? `Salinan ${database} siap. Container dan volume: ${container}.`
        : state === "failed" ? error
        : data.databases?.length ? "Buat salinan database pada PostgreSQL 18 di Docker." : "Belum ada database yang dapat disalin.";
      if (state === "running" && !stop) stop = poll(reload, 3000);
      if (state !== "running" && stop) {
        stop();
        stop = null;
      }
    } catch (e) {
      if (e.status === 404) return;
      node.hidden = false;
      status.textContent = e.message;
    }
  }
  async function choose() {
    const select = h("select", { class: "f", id: "pg-copy-db" }, data.databases.map(d => h("option", { value: d.id }, d.name)));
    await dialog({
      title: "Migrasi PostgreSQL ke Docker",
      submit: "Buat salinan",
      body: [
        h("div", { class: "fld" }, h("label", { for: select.id }, "Database sumber"), select),
        h("p", {}, "Runova akan menyalin data ke volume baru. Aplikasi tetap memakai database lama. Perubahan setelah proses penyalinan dimulai tidak ikut tersalin."),
      ],
      onSubmit: async () => {
        await api.post(path, { database_id: Number(select.value) });
        await reload();
        toast("Penyalinan PostgreSQL dimulai");
      },
    });
  }
  return { node, reload, destroy() { destroyed = true; stop?.(); } };
}
