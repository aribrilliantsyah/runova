import * as api from "/assets/js/api.js";
import { h, icon } from "/assets/js/dom.js";
import { route, start, go } from "/assets/js/router.js";
import * as session from "/assets/js/session.js";
import { renderLogin } from "/assets/js/pages/login.js";
import { buildShell } from "/assets/js/shell.js";
import { ctx } from "/assets/js/ctx.js";
import { closeAllDialogs } from "/assets/js/components/dialog.js";
import { closeTerminal } from "/assets/js/components/terminal.js";
import { renderApps } from "/assets/js/pages/apps.js";
import { renderDeploy } from "/assets/js/pages/deploy.js";
import { renderApp } from "/assets/js/pages/app.js";
import { renderDatabases } from "/assets/js/pages/databases.js";
import { renderDBX } from "/assets/js/pages/dbx.js";
import { renderActivity } from "/assets/js/pages/activity.js";
import { renderUsers } from "/assets/js/pages/users.js";
import { renderUser, renderAccount } from "/assets/js/pages/user.js";
import { renderTelegram } from "/assets/js/pages/telegram.js";
import { renderServer } from "/assets/js/pages/server.js";
import { renderMCP } from "/assets/js/pages/mcp.js";
import { renderDashboard } from "/assets/js/pages/dashboard.js";

const root = document.getElementById("root");
const DEFAULT_ROUTE = "/dashboard";
const SESSION_ENDED = "Sesi berakhir, silakan masuk lagi";

// view: which sidebar entry is current and which mobile chrome applies.
route("/", () => {}, { redirect: DEFAULT_ROUTE });
route("/projects/:id?", () => {}, { redirect: "/apps" });
route("/canvas", () => {}, { redirect: "/apps" });
route("/projects/:id/deploy", () => {}, { redirect: "/deploy" });
route("/apps", renderApps, { view: "apps", crumb: [["package", "Aplikasi", "/apps"]] });
route("/dashboard", renderDashboard, { view: "dashboard", crumb: [["activity", "Dashboard", "/dashboard"]] });
route("/apps/:id/:tab?/:sub?", renderApp, { view: "app" });
route("/account", renderAccount, { view: "account", crumb: [["container", "Registry", "/account"]] });
route("/telegram", renderTelegram, { view: "account", crumb: [["bell", "Notifikasi Telegram", "/telegram"]] });
route("/mcp", renderMCP, { view: "account", crumb: [["key-round", "MCP", "/mcp"]] });
route("/deploy", renderDeploy, { view: "new", crumb: [["package", "Aplikasi", "/apps"], ["cloud-upload", "Deploy baru", "/deploy"]] });
route("/databases", renderDatabases, { view: "db", crumb: [["database", "Database", "/databases"]] });
route("/dbx", renderDBX, { view: "db", crumb: [["database", "Database", "/databases"]] });
route("/activity", renderActivity, { view: "activity", crumb: [["history", "Aktivitas", "/activity"]] });
route("/users", renderUsers, { view: "users", admin: true, crumb: [["users", "Pengguna", "/users"]] });
route("/users/:id", renderUser, { view: "user", admin: true, crumb: [["users", "Pengguna", "/users"]] });
route("/server/:section?", renderServer, { view: "server", admin: true, crumb: [["server", "Server", "/server"]] });

let shell = null;
let stopRouter = null;

function teardown() {
  closeAllDialogs();
  closeTerminal();
  stopRouter?.();
  shell?.destroy();
  stopRouter = shell = ctx.shell = null;
}

function showLogin(message = "") {
  teardown();
  renderLogin(root, {
    message,
    onLogin: async (user) => {
      session.setUser(user);
      const back = sessionStorage.getItem(api.RETURN_KEY);
      sessionStorage.removeItem(api.RETURN_KEY);
      history.replaceState(history.state, "", back?.startsWith("#/") ? back : "#" + DEFAULT_ROUTE);
      showApp();
    },
  });
}

function showApp() {
  teardown();
  shell = ctx.shell = buildShell({ onLogout });
  root.replaceChildren(shell.root);
  stopRouter = start(shell.content, {
    before(meta) {
      if (meta.redirect) return meta.redirect;
      if (meta.admin && !session.isAdmin()) return "/apps";
      return null;
    },
    shown(meta) {
      shell.setView(meta.view);
      if (meta.crumb) shell.setCrumb(meta.crumb);
      shell.refresh();
    },
    notFound() {
      go(DEFAULT_ROUTE, { replace: true });
    },
  });
}

async function onLogout() {
  await session.logout();
  showLogin();
}

addEventListener(api.UNAUTHORIZED, () => {
  if (!shell) return;
  session.setUser(null);
  showLogin(SESSION_ENDED);
});

(async function boot() {
  try {
    const user = await session.me({ refresh: true });
    if (user) showApp();
    else showLogin();
  } catch (e) {
    root.replaceChildren(h("div", { class: "login" }, h("div", { class: "card err" }, icon("circle-alert"), h("span", {}, e.message))));
  }
})();
