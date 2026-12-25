import * as api from "/assets/js/api.js";
import { h, icon, copyText, fmtDateTime } from "/assets/js/dom.js";
import { dialog, confirm } from "/assets/js/components/dialog.js";
import { toast } from "/assets/js/toast.js";

const path = "/api/me/mcp-keys";

export async function renderMCP(root) {
  let security = {};
  const body = h("div", { class: "pb mcp-page" });
  const list = h("div", { class: "bd" });
  const create = h("button", { type: "button", class: "btn pri", disabled: true, onclick: createKey }, icon("plus"), "Buat key");
  const endpoint = location.origin + "/mcp";
  const copyEndpoint = h("button", { type: "button", class: "btn sm", onclick: async () => {
    if (await copyText(endpoint)) toast("Alamat MCP disalin");
  } }, icon("copy"), "Salin alamat");
  const page = h("section", {},
    h("header", { class: "ph" }, h("div", {}, h("h1", {}, "MCP"), h("p", {}, "Berikan klien akses baca ke inventaris akunmu.")),
      h("div", { class: "acts" }, create)), body);
  body.append(h("section", { class: "card" },
    h("header", {}, h("h3", {}, "Hubungkan klien")),
    h("div", { class: "bd" },
      h("div", { class: "rowflex" }, h("code", { class: "mono mcp-endpoint" }, endpoint), copyEndpoint),
      h("p", { class: "hint" }, "Gunakan Streamable HTTP dan kirim key melalui header ", h("code", {}, "Authorization: Bearer <key>"), "."),
    )), h("section", { class: "card" }, h("header", {}, h("h3", {}, "Key aktif")), list));
  root.append(page);

  async function load() {
    list.setAttribute("aria-busy", "true");
    try {
      security = await api.get(path);
      if (!page.isConnected) return;
      const keys = security.keys || [];
      create.disabled = false;
      list.replaceChildren(keys.length ? h("ul", { class: "reglist" }, keys.map(key => h("li", {},
        h("div", { class: "regwho" }, h("strong", {}, key.name), h("span", { class: "muted" }, "Berlaku sampai " + fmtDateTime(key.expires * 1000))),
        h("button", { type: "button", class: "btn sm danger", "aria-label": "Cabut key " + key.name, onclick: () => revoke(key.name) }, "Cabut"),
      ))) : h("p", { class: "muted" }, "Belum ada key aktif."));
    } catch (e) {
      list.replaceChildren(h("p", { class: "err", role: "alert" }, e.message),
        h("button", { type: "button", class: "btn", onclick: load }, "Coba lagi"));
    } finally {
      list.removeAttribute("aria-busy");
    }
  }

  function revoke(name) {
    return confirm({
      title: "Cabut key " + name + "?",
      message: "Klien yang memakai key ini akan kehilangan akses.",
      submit: "Cabut key",
      danger: true,
      onSubmit: async () => {
        await api.del(path + "/" + encodeURIComponent(name));
        await load();
      },
    });
  }

  async function createKey() {
    const field = (label, input) => h("div", { class: "fld" }, h("label", { for: input.id }, label), input);
    const password = h("input", { class: "f", id: "mcp-password", type: "password", autocomplete: "current-password", required: true });
    const name = h("input", { class: "f", id: "mcp-name", maxlength: 48, pattern: "[A-Za-z0-9_\\-]+", placeholder: "laptop", required: true });
    const code = h("input", { class: "f", id: "mcp-code", maxlength: 6, inputmode: "numeric", autocomplete: "one-time-code", required: true });
    const result = await dialog({
      title: "Buat key MCP", submit: "Buat key",
      body: [field("Nama koneksi", name), field("Password saat ini", password),
        security.totp_enabled ? field("Kode Authenticator", code) : null],
      onSubmit: () => {
        for (const input of security.totp_enabled ? [name, password, code] : [name, password]) {
          if (!input.reportValidity()) throw new Error(input.validationMessage);
        }
        return api.post(path, { name: name.value, password: password.value, code: code.value });
      },
    });
    password.value = "";
    code.value = "";
    if (!result || !page.isConnected) return;
    const key = h("input", { class: "f mono", id: "new-mcp-key", value: result.key, readonly: true });
    const copy = h("button", { type: "button", class: "btn", onclick: async () => {
      if (await copyText(result.key)) toast("Key disalin");
      else key.select();
    } }, icon("copy"), "Salin key");
    void load();
    await dialog({
      title: "Simpan key MCP", submit: "Selesai", hideCancel: true,
      body: [h("p", {}, "Key ini hanya ditampilkan sekali dan berlaku 90 hari."), field("Key baru", key), copy],
    });
  }
  await load();
}
