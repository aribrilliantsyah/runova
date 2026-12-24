import * as api from "/assets/js/api.js";
import { h, icon, fmtBytes, poll } from "/assets/js/dom.js";
import { kindLogo } from "/assets/js/kinds.js";

const POLL_MS = 700;

/** The registry an image reference names: the first part when it looks like a host, else Docker Hub. */
export function registryHost(ref) {
  const parts = ref.trim().replace(/^https?:\/\//i, "").split("/");
  const first = parts[0].toLowerCase();
  return parts.length > 1 && (/[.:]/.test(first) || first === "localhost") ? first : "docker.io";
}

/**
 * imagePick({credentials, ref, credentialId, onDone, onClear}) → {node, current, credentialId, release, discard}.
 * The Image counterpart of the file uploader: a reference and, for a private image, one of the user's
 * registry credentials. "Periksa image" asks the server to pull and read it (with the pull's progress)
 * and onDone(result) gets the same {id, report, ...} an upload gives. "Ganti image" drops the check.
 */
export function imagePick({ credentials, ref = "", credentialId = null, onDone, onClear }) {
  let result = null;
  let usedCred = null;
  let checking = false;
  const box = h("div", { class: "upl imgpick" });
  const input = h("input", { class: "f mono", id: "img-ref", "aria-label": "Image", placeholder: "ghcr.io/perusahaan/aplikasi:1.0.0", value: ref, autocomplete: "off", spellcheck: "false" });
  const cred = h("select", { class: "f", id: "img-cred", "aria-label": "Kredensial registry" });
  const check = h("button", { class: "btn dark", id: "img-check", type: "button", disabled: !ref.trim() }, icon("search"), "Periksa image");
  const error = h("div", { class: "err", role: "alert", hidden: true });

  const showError = (msg) => {
    error.replaceChildren(icon("circle-alert"), h("span", {}, msg));
    error.hidden = !msg;
  };

  // Only the logins for the registry the reference names are offered: a token never goes elsewhere.
  function paintCreds(want = cred.value || String(credentialId ?? "")) {
    const host = registryHost(input.value);
    const mine = credentials.filter((c) => c.host === host);
    cred.replaceChildren(h("option", { value: "" }, "Tanpa login (image publik)"), ...mine.map((c) => h("option", { value: String(c.id) }, `${c.host} · ${c.username}`)));
    cred.value = mine.some((c) => String(c.id) === want) ? want : "";
  }

  function idle() {
    box.replaceChildren(
      h("div", { class: "fld" }, h("label", { for: "img-ref" }, "Image di registry"), input, h("div", { class: "hint" }, "Tulis lengkap dengan tag, misalnya ghcr.io/perusahaan/aplikasi:1.0.0. Tanpa tag dianggap :latest.")),
      h("div", { class: "fld" }, h("label", { for: "img-cred" }, "Login registry"), cred, h("div", { class: "hint" }, "Image privat butuh login. Tambahkan di ", h("a", { href: "#/account" }, "Akun → Registry"), ".")),
      h("div", { class: "imgact" }, check),
      error,
    );
    paintCreds();
  }

  function done() {
    const rep = result.report;
    const replace = h("button", { class: "btn sm ghost", type: "button" }, icon("x"), "Ganti image");
    replace.addEventListener("click", async () => {
      const id = result.id;
      result = null;
      idle();
      onClear();
      try {
        await api.del(`/api/uploads/${id}`);
      } catch {
        // the server replaces and removes unclaimed image checks itself
      }
    });
    box.replaceChildren(
      h(
        "div",
        { class: "fileok" },
        h("span", { class: "lgbox lg" }, kindLogo("image")),
        h("div", {}, h("b", { class: "mono" }, rep.image_ref), h("div", { class: "muted", style: { "font-size": "12px" } }, `${fmtBytes(rep.size)} · ${rep.digest.slice(0, 19)}… · selesai diperiksa`)),
        h("div", { class: "r" }, replace),
      ),
    );
  }

  async function run() {
    if (checking || !input.value.trim()) return;
    checking = true;
    showError("");
    const body = { ref: input.value.trim() };
    if (cred.value) body.credential_id = Number(cred.value);
    const text = h("span", {}, "Menghubungi registry…");
    const bar = h("i");
    bar.style.setProperty("width", "0%");
    box.replaceChildren(
      h("div", { class: "progress", role: "group", "aria-label": "Memeriksa image" }, h("div", { class: "t" }, h("b", { class: "mono" }, body.ref)), h("div", { class: "bar", role: "progressbar", "aria-valuemin": "0", "aria-valuemax": "100" }, bar), text),
      error,
    );
    const stop = poll(async () => {
      const p = await api.get("/api/images/inspect/progress");
      if (!p.active || !p.total) return;
      const pc = Math.min(100, Math.round((p.done / p.total) * 100));
      bar.style.setProperty("width", `${pc}%`);
      text.textContent = `Mengunduh image… ${fmtBytes(p.done)} dari ${fmtBytes(p.total)}`;
    }, POLL_MS);
    try {
      result = await api.post("/api/images/inspect", body);
      usedCred = body.credential_id ?? null;
      done();
      onDone(result);
    } catch (e) {
      idle();
      showError(e.message);
    } finally {
      stop();
      checking = false;
    }
  }

  input.addEventListener("input", () => {
    check.disabled = !input.value.trim();
    paintCreds();
  });
  input.addEventListener("keydown", (e) => {
    if (e.key === "Enter") {
      e.preventDefault();
      run();
    }
  });
  check.addEventListener("click", run);
  idle();

  return {
    node: box,
    current: () => result,
    /** The login the checked image was pulled with, for the app that will keep pulling with it. */
    credentialId: () => usedCred,
    /** The server consumed the check (an app or version was made from it). */
    release() {
      result = null;
    },
    /** Drops a check nobody used, so the server does not keep its image for a day. */
    async discard() {
      if (!result) return;
      const id = result.id;
      result = null;
      try {
        await api.del(`/api/uploads/${id}`);
      } catch {
        // already gone
      }
    },
  };
}
