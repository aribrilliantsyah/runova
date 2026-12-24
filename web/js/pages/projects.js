import * as api from "/assets/js/api.js";
import { h, icon } from "/assets/js/dom.js";
import { dialog } from "/assets/js/components/dialog.js";

export async function renderProjects(root) {
  const body = h("div", { class: "pb" });
  const create = h("button", { class: "btn pri", id: "new-project", type: "button", onclick: createProject }, icon("plus"), "Buat proyek");
  const page = h("section", {},
    h("header", { class: "ph" }, h("h1", {}, "Proyek"), h("div", { class: "acts" }, create)), body);
  root.append(page);

  async function createProject() {
    const name = h("input", { class: "f", id: "project-name", maxlength: 64, required: true, autocomplete: "off" });
    const project = await dialog({
      title: "Buat proyek",
      body: h("div", { class: "fld" }, h("label", { for: name.id }, "Nama proyek"), name),
      submit: "Buat proyek",
      onSubmit: () => api.post("/api/projects", { name: name.value.trim() }),
    });
    if (project?.id && page.isConnected) location.hash = `#/projects/${project.id}`;
  }

  async function load() {
    body.replaceChildren(h("p", { class: "loading", role: "status" }, "Memuat proyek…"));
    try {
      const projects = await api.get("/api/projects");
      body.replaceChildren(h("div", { class: "project-list" },
        ...projects.map(p => projectLink(p.name, "#/projects/" + p.id)),
        projectLink("Aplikasi yang sudah ada", "#/apps", "package"),
        projectLink("Kelola database", "#/databases", "database"),
      ));
    } catch (e) {
      body.replaceChildren(h("p", { class: "err", role: "alert" }, e.message),
        h("button", { class: "btn", type: "button", onclick: load }, "Coba lagi"));
    }
  }

  function projectLink(name, href, symbol = "network") {
    return h("a", { class: "project-link", href }, icon(symbol), h("strong", {}, name), icon("chevron-right"));
  }
  await load();
}
