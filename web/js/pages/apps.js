import * as api from "/assets/js/api.js";
import { h, icon, poll, debounce } from "/assets/js/dom.js";
import { appCard } from "/assets/js/components/appcard.js";
import { quotaStats } from "/assets/js/components/quota.js";
import * as session from "/assets/js/session.js";

const POLL_MS = 5000;
const FILTERS = [
  ["all", "Semua", () => true],
  ["running", "Berjalan", (a) => a.status === "running" || a.status === "starting" || a.status === "deploying"],
  ["problem", "Bermasalah", (a) => a.status === "failed"],
  ["stopped", "Berhenti", (a) => a.status === "stopped"],
];

export async function renderApps(root) {
  const u = session.current();
  let data = null;
  let info;
  let infoUpdated = 0;
  let request = 0;
  let filter = "all";
  let text = "";
  let showAll = false;

  const intro = h("p", {}, `Aplikasi milik ${u.username}. Pengguna lain tidak bisa melihat atau mengubahnya.`);
  const heading = h("div", {}, h("h1", {}, "Aplikasi"), intro);
  const deployBtn = h("a", { class: "btn pri", href: "#/deploy" }, icon("plus"), "Deploy aplikasi");
  const body = h("div", { class: "pb" }, h("div", { class: "loading" }, "Memuat…"));
  root.append(h("section", {}, h("div", { class: "ph" }, heading, h("div", { class: "acts" }, deployBtn)), appSections("apps"), body));

  async function load() {
    const current = ++request;
    const refreshInfo = Date.now() - infoUpdated >= 60000;
    const [apps, inf] = await Promise.all([
      api.get(`/api/apps${showAll ? "?all=1" : ""}`),
      refreshInfo ? api.get("/api/info") : info,
    ]);
    if (current !== request) return;
    if (refreshInfo) infoUpdated = Date.now();
    data = apps;
    info = inf;
    render();
  }

  function render() {
    const hadFocus = document.activeElement?.matches?.("input[type=search]") && body.contains(document.activeElement);
    paint();
    if (hadFocus) {
      const el = body.querySelector("input[type=search]");
      el?.focus();
      el?.setSelectionRange(el.value.length, el.value.length);
    }
  }

  function paint() {
    const apps = data.apps;
    if (!apps.length && !showAll) {
      body.replaceChildren(
        quotaStats(data.usage),
        h(
          "div",
          { class: "empty" },
          h("span", { class: "ic" }, icon("cloud-upload")),
          h("b", {}, "Belum ada aplikasi"),
          h("span", {}, "Mulai dengan JAR, binary Linux, atau image container."),
          h("div", { class: "rowflex" },
            h("a", { class: "btn pri", href: "#/deploy" }, icon("rocket"), "Deploy aplikasi pertama"),
            u.role === "admin" ? h("button", { class: "btn", type: "button", id: "allusers", "aria-pressed": "false", onclick: async () => { showAll = true; await load(); } }, icon("users"), "Lihat aplikasi semua pengguna") : null),
        ),
      );
      return;
    }
    const counts = Object.fromEntries(FILTERS.map(([k, , fn]) => [k, apps.filter(fn).length]));
    const fn = FILTERS.find(([k]) => k === filter)[2];
    const shown = apps.filter((a) => fn(a) && (a.name.includes(text) || (showAll && (data.owners?.[a.id] || "").includes(text))));

    const input = h("input", { class: "f", type: "search", placeholder: "Filter aplikasi", "aria-label": "Filter aplikasi", value: text });
    input.addEventListener(
      "input",
      debounce(() => {
        text = input.value.trim().toLowerCase();
        render();
      }, 120),
    );
    const seg = h(
      "div",
      { class: "seg", role: "group", "aria-label": "Status" },
      FILTERS.filter(([k]) => k !== "stopped" || counts.stopped > 0).map(([k, label]) =>
        h("button", { type: "button", "aria-pressed": String(filter === k), onclick: () => { filter = k; render(); } }, label, " ", h("span", { class: "faint" }, String(counts[k]))),
      ),
    );
    const adminToggle = u.role === "admin"
      ? h("button", { class: "btn sm", type: "button", id: "allusers", "aria-pressed": String(showAll), onclick: async () => { showAll = !showAll; await load(); } }, icon("users"), "Semua pengguna")
      : null;
    intro.textContent = showAll ? "Aplikasi semua pengguna. Aplikasi milik orang lain bisa kamu lihat dan jalankan; mengubahnya hanya pemiliknya." : `Aplikasi milik ${u.username}. Pengguna lain tidak bisa melihat atau mengubahnya.`;

    const grid = shown.length
      ? h("div", { class: "apps", id: "apps" }, shown.map((a) => appCard(a, data.summary[a.id], info, showAll && a.user_id !== u.id ? data.owners?.[a.id] : "")))
      : h("div", { class: "empty" }, h("b", {}, "Tidak ada aplikasi yang cocok"), h("span", {}, "Ubah filter atau kata kunci."));

    body.replaceChildren(
      quotaStats(data.usage),
      h("div", { class: "toolbar" }, h("div", { class: "filter" }, icon("search"), input), seg, h("div", { class: "r" }, adminToggle)),
      grid,
    );
  }

  await load().catch((e) => body.replaceChildren(h("div", { class: "err", role: "alert" }, icon("circle-alert"), h("span", {}, e.message))));
  const stop = poll(() => load(), POLL_MS);
  return stop;
}

export function appSections(active) {
  return h("nav", { class: "section-nav", "aria-label": "Bagian Aplikasi" },
    h("a", { href: "#/apps", "aria-current": active === "apps" ? "page" : null }, "Semua aplikasi"),
    h("a", { href: "#/projects", "aria-current": active === "projects" ? "page" : null }, "Proyek"),
  );
}
