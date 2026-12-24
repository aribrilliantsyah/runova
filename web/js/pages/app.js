import * as api from "/assets/js/api.js";
import { h, icon, poll, fill } from "/assets/js/dom.js";
import { ctx } from "/assets/js/ctx.js";
import { emptyState } from "/assets/js/components/list.js";
import * as session from "/assets/js/session.js";
import { kindLogo, runtimeLabel, runtimeSub, artifactName } from "/assets/js/kinds.js";
import { appState } from "/assets/js/components/deploytrace.js";
import { ipHost } from "/assets/js/components/iphost.js";
import { renderGeneral } from "/assets/js/pages/app/general.js";
import { renderDeployments } from "/assets/js/pages/app/deployments.js";
import { renderDomains } from "/assets/js/pages/app/domains.js";
import { renderEnv } from "/assets/js/pages/app/env.js";
import { renderLogs } from "/assets/js/pages/app/logs.js";
import { renderMonitor } from "/assets/js/pages/app/monitor.js";
import { renderAdvanced } from "/assets/js/pages/app/advanced.js";
import { renderFiles } from "/assets/js/pages/app/files.js";

const POLL_MS = 5000;
const HISTORY = 60;

const TABS = [
  ["general", "", "Umum", renderGeneral],
  ["env", "env", "Environment", renderEnv],
  ["domains", "domains", "Domain", renderDomains],
  ["deployments", "deployments", "Deployment", renderDeployments],
  ["logs", "logs", "Log", renderLogs],
  ["monitor", "monitor", "Monitoring", renderMonitor],
  ["files", "files", "File", renderFiles],
  ["advanced", "advanced", "Lanjutan", renderAdvanced],
];

export const tabFromSlug = (slug) => TABS.find((t) => t[1] === (slug || ""));

export async function renderApp(root, params) {
  const id = Number(params.id);
  const me = session.current();
  let detail, info;
  try {
    [detail, info] = await Promise.all([api.get(`/api/apps/${id}`), api.get("/api/info")]);
  } catch (e) {
    // Another user's app looks exactly like one that does not exist (404).
    root.append(h("section", { id: "v-noapp" }, h("div", { class: "pb" }, emptyState("circle-alert", e.status === 404 ? "Aplikasi tidak ditemukan" : "Aplikasi tidak bisa dimuat", e.status === 404 ? "Aplikasi ini tidak ada atau bukan milikmu." : e.message, h("a", { class: "btn", href: "#/apps" }, icon("arrow-left"), "Kembali ke Aplikasi")))));
    return null;
  }

  // page is what the tabs share: the latest detail, a few samples of usage, and helpers.
  const page = {
    id,
    me,
    info,
    state: detail, // {app, owner, env, deployment, latest, stats, busy}
    sub: params.sub || null, // the tab's own sub-path, e.g. a deployment ID
    history: { mem: [], cpu: [] },
    get app() {
      return this.state.app;
    },
    get mine() {
      return this.state.app.user_id === me.id;
    },
    path: (tab) => `#/apps/${id}${tab ? `/${tab}` : ""}`,
    async reload() {
      this.state = await api.get(`/api/apps/${id}`);
      sample();
      paintHeader();
      current?.update?.();
      ctx.shell.refresh();
    },
  };

  function sample() {
    const s = page.state.stats;
    if (!s) return;
    const { mem, cpu } = page.history;
    mem.push(s.memory_bytes);
    cpu.push(s.cpu_percent);
    if (mem.length > HISTORY) mem.shift();
    if (cpu.length > HISTORY) cpu.shift();
  }
  sample();

  // Header
  const title = h("h1", { style: { display: "flex", "align-items": "center", gap: "8px", "flex-wrap": "wrap" } });
  const subline = h("p", { class: "mono" });
  const logoBox = h("span", { class: "lgbox" });
  const deleteHeader = page.mine ? h("a", { class: "btn sm ghost danger", href: page.path("advanced"), "aria-label": "Hapus aplikasi" }, icon("trash-2")) : null;
  const links = h("div", { class: "links" });
  const why = h("div", { class: "appwhy", role: "status", "aria-live": "polite", hidden: true });
  const canvasLink = page.mine && page.app.project_id
    ? h("a", { class: "btn sm", href: `#/projects/${page.app.project_id}` }, icon("network"), "Canvas proyek")
    : null;
  const head = h("div", { class: "ph" }, h("div", { class: "dhead" }, logoBox, h("div", {}, title, subline)), h("div", { class: "acts" }, canvasLink, deleteHeader));

  const tabsEl = h(
    "div",
    { class: "tabs", role: "tablist", "aria-label": "Bagian aplikasi" },
    TABS.map(([key, slug, label]) => h("a", { role: "tab", href: page.path(slug), "data-tab": key, "aria-selected": "false" }, label)),
  );
  const panel = h("div", { class: "tab", role: "tabpanel" });
  // An admin in someone else's app: whose it is, and what the admin may do here.
  const asAdmin = page.mine
    ? null
    : h(
        "div",
        { class: "banner info adminview", id: "adminview", role: "note" },
        icon("shield-user"),
        h("span", {}, h("b", {}, `Milik ${detail.owner}`), " — kamu melihat sebagai admin. Kamu bisa melihat semuanya, restart, stop, jalankan, dan mengatur domain; pemilik diberi tahu. Deploy, pengaturan, environment, file, dan terminal hanya untuk pemilik."),
        h("div", { class: "r" }, h("a", { class: "btn sm", href: `#/users/${detail.app.user_id}` }, icon("user"), `Pengguna ${detail.owner}`)),
      );
  root.append(h("section", { id: "v-app" }, asAdmin, head, why, links, tabsEl, panel));

  let domainsCache = [];
  function paintHeader() {
    const { app, deployment, owner } = page.state;
    const st = appState(page.state);
    const language = deployment?.report?.language;
    logoBox.replaceChildren(kindLogo(app.kind, language));
    const busyOther = page.state.busy && !st.live;
    fill(title, app.name, " ", h("span", { class: `chip ${st.cls}`, id: "appstatus" }, h("span", { class: `dot ${st.cls}` }), busyOther ? "Sedang diproses" : st.label), app.disk_level === "full" ? h("a", { class: "chip err", id: "diskfull", href: page.path("files"), title: "Deploy baru ditolak sampai ada file yang dihapus atau ukuran disk dinaikkan" }, "Disk penuh") : null);
    why.hidden = !st.line;
    if (st.line) {
      const tone = st.live ? "warn" : st.warn ? "warn" : st.cls === "err" ? "err" : "";
      why.className = "appwhy";
      why.dataset.tone = tone;
      fill(
        why,
        icon(st.live ? "loader-circle" : tone === "err" ? "circle-alert" : tone === "warn" ? "triangle-alert" : "info", st.live ? "spin" : ""),
        h("span", { class: "t" }, st.line),
        st.deployment ? h("a", { class: "btn sm ghost", href: page.path(`deployments/${st.deployment.id}`) }, st.live ? "Lihat progres" : "Lihat detail", icon("arrow-right")) : null,
      );
    }
    subline.textContent = deployment ? `v${deployment.number} · ${artifactName(deployment)} · ${runtimeSub(app, language)}` : `${runtimeLabel(app)} · belum ada deployment aktif`;
    if (!page.mine) subline.textContent += ` · milik ${owner}`;
    const ip = ipHost(info);
    fill(links,
      ...domainsCache.map((d) => h("a", { class: "link", href: `https://${d.host}`, target: "_blank", rel: "noopener noreferrer" }, icon("lock"), d.host, icon("external-link"))),
      h(
        app.ip_access ? "a" : "span",
        { class: `link ${app.ip_access ? "" : "off"}`, ...(app.ip_access ? { href: `http://${ip.host}:${app.ip_port}`, target: "_blank", rel: "noopener noreferrer", title: ip.title } : { title: "Akses IP ditutup" }) },
        icon("network"),
        `${ip.host}:${app.ip_port}`,
        ip.local ? h("span", { class: "lan" }, "LAN") : null,
        icon("external-link"),
      ),
    );
    ctx.shell.setCrumb(page.mine
      ? [app.project_id ? ["network", "Canvas proyek", `/projects/${app.project_id}`] : ["package", "Aplikasi", "/apps"], [kindLogo(app.kind, language), app.name, `/apps/${id}`]]
      : [["users", "Pengguna", "/users"], ["user", owner, `/users/${app.user_id}`], [kindLogo(app.kind, language), app.name, `/apps/${id}`]]);
  }
  page.setDomains = (list) => {
    domainsCache = list;
    paintHeader();
  };
  api.get(`/api/apps/${id}/domains`).then((r) => page.setDomains(r.domains)).catch(() => {});
  paintHeader();

  // Tabs
  let current = null;
  let currentKey = null;
  function show(slug) {
    const entry = tabFromSlug(slug) || TABS[0];
    const [key, , , render] = entry;
    if (key === currentKey) {
      current?.sub?.(page.sub);
      return;
    }
    current?.cleanup?.();
    currentKey = key;
    for (const a of tabsEl.children) a.setAttribute("aria-selected", String(a.dataset.tab === key));
    panel.replaceChildren();
    panel.id = `t-${key}`;
    current = render(page);
    panel.append(current.node);
    document.title = `${entry[2]} · ${page.app.name} · Runova`;
  }
  show(params.tab);

  const stop = poll(async () => {
    await page.reload();
  }, POLL_MS);
  // A deploy in progress refreshes faster, so its steps move as they happen.
  let fast = 0;
  const quick = () => {
    fast = setTimeout(async () => {
      if (appState(page.state).live && document.visibilityState === "visible") await page.reload().catch(() => {});
      quick();
    }, 1500);
  };
  quick();

  return {
    cleanup() {
      clearTimeout(fast);
      stop();
      current?.cleanup?.();
    },
    update(p) {
      if (Number(p.id) !== id) return false;
      page.sub = p.sub || null;
      show(p.tab);
      return true;
    },
  };
}
