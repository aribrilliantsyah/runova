import * as api from "/assets/js/api.js";
import { h, icon } from "/assets/js/dom.js";

/**
 * "#/dbx" is the new tab the Database page opens: it starts the user's DBX and then becomes it.
 * The tab opens on the click itself; opening it after the request would be blocked as a popup.
 */
export async function renderDBX(root) {
  const body = h("div", { class: "pb", id: "dbxopen", role: "status" });
  root.append(h("section", {}, h("div", { class: "ph" }, h("div", {}, h("h1", {}, "DBX"), h("p", {}, "Membuka semua database milikmu."))), body));

  async function open() {
    body.replaceChildren(h("div", { class: "loading" }, "Menyiapkan DBX…"));
    try {
      const { url } = await api.post("/api/dbx");
      location.replace(url);
    } catch (e) {
      body.replaceChildren(h("div", { class: "gnote" }, icon("triangle-alert"), h("span", {}, e.message)), h("button", { class: "btn", type: "button", onclick: open }, icon("rotate-cw"), "Coba lagi"));
    }
  }
  await open();
}
