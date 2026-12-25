import * as api from "/assets/js/api.js";
import { h, icon, fmtTime, fill } from "/assets/js/dom.js";
import * as session from "/assets/js/session.js";
import { act } from "/assets/js/components/act.js";
import { confirm } from "/assets/js/components/dialog.js";
import { toast } from "/assets/js/toast.js";

const POLL_MS = 2000;
const POLL_FOR_MS = 10 * 60 * 1000; // as long as a link works

/** #/telegram: the signed-in user connects their own Telegram account to get their notifications there. */
export async function renderTelegram(root) {
  const body = h("div", { class: "bd", id: "tg" });
  root.append(
    h(
      "section",
      { id: "v-telegram" },
      h("div", { class: "ph" }, h("div", {}, h("h1", {}, "Notifikasi Telegram"), h("p", {}, "Isi lonceng di panel juga dikirim ke Telegram-mu: deploy gagal, aplikasi mati, disk penuh, dan lainnya."))),
      h("div", { class: "pb" }, h("section", { class: "card" }, h("header", {}, h("div", {}, h("h3", {}, "Akun Telegram"), h("p", {}, "Hanya notifikasi milikmu. Bot tidak menerima perintah."))), body)),
    ),
  );
  let state = null;
  let link = null; // {url, until} while waiting for Start
  let timer = null;
  let closed = false;

  function paint() {
    if (!state.bot) {
      return fill(body, h("p", { class: "muted" }, "Bot Telegram belum dipasang di server ini. ", session.isAdmin() ? h("a", { class: "link", href: "#/server/integrations" }, "Pasang di halaman Server.") : "Minta admin memasangnya di halaman Server."));
    }
    if (state.chat) {
      const off = h("button", { class: "btn", id: "tg-off", type: "button" }, "Putuskan");
      off.addEventListener("click", () => act(off, async () => { await api.del("/api/telegram/link"); await load(); }, "Telegram diputuskan"));
      return fill(body, h("div", { class: "setting" }, h("div", {}, h("b", {}, state.chat.name), h("div", { class: "d" }, `Terhubung lewat @${state.bot} sejak ${fmtTime(state.chat.linked_at)}. Bila bukan akunmu, putuskan sekarang.`)), h("div", { class: "ctl" }, off)));
    }
    const start = h("button", { class: `btn ${link ? "" : "pri"}`, id: "tg-link", type: "button" }, icon("link"), link ? "Buat link baru" : "Hubungkan");
    start.addEventListener("click", () =>
      act(start, async () => {
        const { url } = await api.post("/api/telegram/link");
        link = { url, until: Date.now() + POLL_FOR_MS };
        paint();
        wait();
      }),
    );
    fill(
      body,
      link
        ? h("div", { class: "fld" }, h("p", {}, "Buka link ini di perangkat yang ada Telegram-nya, lalu tekan ", h("b", {}, "Start"), ". Jangan bagikan: siapa pun yang membukanya akan menerima notifikasimu. Berlaku 10 menit, sekali pakai."), h("p", {}, h("a", { class: "btn pri", id: "tg-open", href: link.url, target: "_blank", rel: "noopener noreferrer" }, `Buka @${state.bot}`, icon("external-link"))), h("div", { class: "hint", role: "status" }, "Menunggu kamu menekan Start…"))
        : h("p", { class: "muted" }, "Belum terhubung."),
      state.error ? h("div", { class: "gnote" }, icon("triangle-alert"), h("span", {}, state.error)) : null,
      h("div", {}, start),
    );
  }

  async function load() {
    const was = state;
    state = await api.get("/api/telegram");
    if (state.chat && link) {
      link = null;
      toast("Telegram terhubung");
    }
    if (JSON.stringify(was) !== JSON.stringify(state)) paint();
  }

  function wait() {
    clearTimeout(timer);
    timer = setTimeout(async () => {
      await load().catch(() => {});
      if (closed || !link) return;
      if (Date.now() < link.until) return wait();
      link = null;
      paint();
    }, POLL_MS);
  }

  await load();
  return () => {
    closed = true;
    clearTimeout(timer);
  };
}

/** telegramCard() → {node, reload()}: the admin's bot for the whole server. The token is sent once and never shown again. */
export function telegramCard() {
  const body = h("div", { class: "bd" });
  const node = h("section", { class: "card", id: "tgcard" }, h("header", {}, h("div", {}, h("h3", {}, "Bot Telegram"), h("p", {}, "Satu bot untuk seluruh server. Tiap pengguna menghubungkan akunnya sendiri lewat menu akun."))), body);
  const token = h("input", { class: "f mono", id: "tg-token", type: "password", "aria-label": "Token bot", placeholder: "123456789:AA…", autocomplete: "new-password", spellcheck: "false" });
  const saveBtn = h("button", { class: "btn dark", id: "tg-save", type: "button" }, "Simpan bot");
  saveBtn.addEventListener("click", () =>
    act(saveBtn, async () => {
      await api.put("/api/telegram/bot", { token: token.value.trim() });
      token.value = "";
      await reload();
    }, "Bot Telegram dipasang"),
  );
  const remove = h("button", { class: "btn sm ghost", id: "tg-remove", type: "button" }, icon("trash-2"), "Lepas bot");
  remove.addEventListener("click", () =>
    confirm({
      title: "Lepas bot Telegram?",
      message: "Semua pengguna berhenti menerima notifikasi di Telegram dan harus menghubungkan akunnya lagi bila bot dipasang kembali.",
      submit: "Lepas bot",
      danger: true,
      onSubmit: async () => {
        await api.del("/api/telegram/bot");
        toast("Bot Telegram dilepas");
        await reload();
      },
    }),
  );

  async function reload() {
    const st = await api.get("/api/telegram").catch(() => null);
    if (!st || node.contains(document.activeElement) && document.activeElement === token) return;
    fill(
      body,
      st.bot ? h("div", { class: "setting", id: "tg-bot" }, h("div", {}, h("b", { class: "mono" }, `@${st.bot}`), h("div", { class: "d" }, `${st.linked} pengguna terhubung`)), h("div", { class: "ctl" }, remove)) : null,
      st.error ? h("div", { class: "gnote" }, icon("triangle-alert"), h("span", {}, st.error)) : null,
      h("div", { class: "fld" }, h("label", { for: "tg-token" }, st.bot ? "Ganti token" : "Token bot"), h("div", { class: "rowflex" }, token, saveBtn), h("div", { class: "hint" }, "Buat bot khusus Runova lewat @BotFather di Telegram (/newbot), lalu tempel tokennya. Token disimpan terenkripsi. Judul dan isi notifikasi, termasuk nama aplikasi, akan melewati server Telegram.")),
    );
  }
  return { node, reload };
}
