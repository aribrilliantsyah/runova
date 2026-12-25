import { check, chromium, login, startRunova } from "./lib.mjs";

const srv = await startRunova();
const browser = await chromium.launch();
try {
  const page = await browser.newPage({ viewport: { width: 1280, height: 820 } });
  await login(page, srv.url, "admin", srv.adminPassword);
  await page.goto(srv.url + "/#/server");
  await page.getByRole("link", { name: "Katalog runtime", exact: true }).click();
  const java = page.locator("#rtlist .rtitem").filter({ hasText: "Java 21" });
  check(await java.locator("img").evaluate(async el => { await el.decode(); return el.naturalWidth > 0; }), "Java logo loads");
  await page.getByRole("link", { name: "Database", exact: true }).last().click();
  const pg = page.getByRole("switch", { name: "Izinkan database PostgreSQL baru" });
  await pg.click();
  await page.waitForSelector('[aria-label="Izinkan database PostgreSQL baru"][aria-checked=false]');
  const db = await page.request.post(srv.url + "/api/databases", { data: { suffix: "blocked" } });
  check(db.status() === 400, "admin toggle is enforced by API");
  await page.goto(srv.url + "/#/databases");
  await page.waitForSelector("#dbNewBtn:disabled");
  await page.goto(srv.url + "/#/server/database");
  await pg.click();
  await page.waitForSelector('[aria-label="Izinkan database PostgreSQL baru"][aria-checked=true]');
  check((await page.request.post(srv.url + "/api/databases", { data: { suffix: "allowed" } })).status() === 201, "enable restores user provisioning");

  let setupEngine;
  let ready = false;
  await page.route("**/api/server/database-engines", route => {
    const req = route.request();
    if (req.method() === "POST") {
      setupEngine = req.postDataJSON().engine;
      ready = true;
      return route.fulfill({ status: 202, json: { state: "running", engine: setupEngine } });
    }
    return route.fulfill({ json: { engines: [
      { id: "mariadb", name: "MariaDB", image: "docker.io/library/mariadb:11.4", ready },
      { id: "mysql", name: "MySQL", image: "docker.io/library/mysql:8.4", ready: false },
    ], setup: {} } });
  });
  await page.reload();
  const catalog = page.locator(".engine-catalog");
  for (const name of ["MariaDB", "MySQL"]) {
    const mark = catalog.locator(".rtitem").filter({ hasText: name }).locator("img");
    check(await mark.evaluate(async el => { await el.decode(); return el.naturalWidth > 0; }), `${name} logo loads`);
  }
  await catalog.locator(".rtitem").filter({ hasText: "MariaDB" }).getByRole("button", { name: "Setup", exact: true }).click();
  await page.getByRole("button", { name: "Setup engine", exact: true }).click();
  await page.getByRole("button", { name: "Menyiapkan…", exact: true }).waitFor();
  check(setupEngine === "mariadb", "setup starts the selected engine");
  await page.reload();
  const mysqlSwitch = page.getByRole("switch", { name: "Izinkan database MariaDB", exact: true });
  await mysqlSwitch.click();
  await page.locator('[aria-label="Izinkan database MariaDB"][aria-checked=true]').waitFor();

  const databases = Array.from({ length: 26 }, (_, i) => ({ id: i + 1, name: "admin_db" + String(i + 1).padStart(2, "0"), owner: "admin" }));
  let selected;
  await page.route("**/api/server/postgres-copy*", route => {
    const req = route.request();
    if (req.method() === "POST") {
      selected = req.postDataJSON().database_ids;
      return route.fulfill({ status: 202, json: { queued: selected.length } });
    }
    const params = new URL(req.url()).searchParams;
    const q = params.get("q") || "";
    const found = databases.filter(db => db.name.includes(q) || db.owner.includes(q));
    const offset = Number(params.get("offset"));
    const limit = Number(params.get("limit"));
    const jobs = (selected || []).map(id => ({ database_id: id, state: "ready", container: "copy-" + id }));
    return route.fulfill({ json: { databases: found.slice(offset, offset + limit), total: found.length, running: false, jobs } });
  });
  await page.getByRole("link", { name: "Migrasi", exact: true }).click();
  const table = page.getByRole("table", { name: "Database yang bisa disalin" });
  await table.waitFor();
  check(await table.locator("tbody tr").count() === 25, "first page");
  await page.getByRole("checkbox", { name: "Pilih admin_db01", exact: true }).check();
  await page.getByRole("button", { name: "Halaman berikutnya" }).click();
  await page.getByRole("checkbox", { name: "Pilih admin_db26", exact: true }).check();
  await page.getByRole("searchbox", { name: "Cari database atau pemilik" }).fill("db26");
  await page.waitForFunction(() => document.querySelector(".pg-info").textContent.includes("dari 1 database"));
  await page.getByRole("button", { name: "Migrasi terpilih (2/25)" }).click();
  await page.getByRole("button", { name: "Salin 2 database" }).click();
  await table.getByText("copy-26", { exact: true }).waitFor();
  check(JSON.stringify(selected) === "[1,26]", "selection persists across pages");
  await page.setViewportSize({ width: 360, height: 800 });
  check(await page.evaluate(() => {
    const sheet = document.querySelector(".sheet");
    return document.documentElement.scrollWidth <= innerWidth && sheet.scrollWidth <= sheet.clientWidth;
  }), "migration layout fits a phone");
  console.log("smoke-server-catalog: ok");
} finally {
  await browser.close();
  await srv.stop();
}
