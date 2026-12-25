import fs from "node:fs";
import path from "node:path";
import { chromium, startRunova, login, buildSampleJar, check } from "./lib.mjs";

const srv = await startRunova();
const browser = await chromium.launch();
try {
  const page = await browser.newPage({ viewport: { width: 1280, height: 800 } });
  await login(page, srv.url, "admin", srv.adminPassword);
  await page.getByRole("link", { name: "Proyek", exact: true }).first().click();
  await page.getByRole("button", { name: "Buat proyek", exact: true }).click();
  await page.getByLabel("Nama proyek").fill("Billing");
  await page.locator(".dlg button[type=submit]").click();
  await page.getByText("Canvas masih kosong").waitFor();
  const projectPath = new URL(page.url()).hash;
  const projectId = Number(projectPath.split("/").at(-1));
  check(projectId > 0, "project created");
  const api = page.request;
  const db = await api.post(srv.url + "/api/databases", { data: { suffix: "billing", project_id: projectId } });
  const { id, name } = await db.json();
  await page.getByRole("button", { name: "Tambah database" }).click();
  await page.getByLabel("Nama database", { exact: true }).fill("archive");
  await page.locator(".dlg button[type=submit]").click();
  await page.getByTitle("admin_archive", { exact: true }).waitFor();
  await api.post(srv.url + "/api/databases", { data: { suffix: "unassigned" } });
  const jar = buildSampleJar(srv.data);
  const upload = await api.post(srv.url + "/api/uploads", { multipart: {
    file: { name: "billing.jar", mimeType: "application/java-archive", buffer: fs.readFileSync(jar) },
  } });
  const created = await api.post(srv.url + "/api/apps", { data: {
    upload_id: (await upload.json()).id, name: "billing-api", java_version: 21, memory_mb: 512, database_id: id, project_id: projectId,
  } });
  check(created.status() === 201, "create linked app");
  await page.getByRole("button", { name: "Muat ulang canvas" }).click();
  const app = page.locator(".canvas-node").filter({ hasText: "billing-api" });
  await app.waitFor();
  check(await page.locator(".canvas-stage path").count() === 1, "one configured database link");
  check(await page.locator(".canvas-node").count() === 3, "unattached database also visible");
  check(await page.getByRole("link", { name: "Buka DBX" }).count() === 0, "DBX disabled");
  if (process.env.RUNOVA_SHOTS) await page.screenshot({ path: path.join(process.env.RUNOVA_SHOTS, "runova-canvas.png") });
  check(await page.locator('[data-count="apps"]').innerText() === "1", "sidebar count follows refreshed canvas");
  const before = await app.boundingBox();
  await page.mouse.move(before.x + 30, before.y + 30);
  await page.mouse.down();
  await page.mouse.move(before.x + 80, before.y + 50, { steps: 5 });
  await page.mouse.up();
  await page.reload();
  await app.waitFor();
  check(Math.round((await app.boundingBox()).x - before.x) === 50, "card position saved");
  await page.getByRole("button", { name: "Susun otomatis" }).click();
  check(Math.round((await app.boundingBox()).x - before.x) === 0, "reset layout");
  await page.getByLabel("Zoom canvas").selectOption("75");
  check((await app.boundingBox()).width < before.width, "zoom");
  await page.locator('.canvas-node[href="#/databases?id=' + id + '"]').click();
  await page.waitForSelector("#dbNewBtn");
  await page.locator("#connCard").getByText(name, { exact: true }).first().waitFor();
  await page.goto(srv.url + "/#/server/database");
  await page.click("#dbx-sw");
  await page.waitForSelector("#dbxcard .chip:has-text('Siap')");
  await page.setViewportSize({ width: 360, height: 800 });
  await page.getByRole("navigation", { name: "Navigasi bawah" }).getByRole("link", { name: "Aplikasi" }).click();
  await page.getByRole("link", { name: "Proyek", exact: true }).click();
  await page.getByRole("link", { name: "Billing", exact: true }).click();
  await page.getByTitle(name, { exact: true }).waitFor();
  check(await page.evaluate(() => {
    const sheet = document.querySelector(".sheet");
    return document.documentElement.scrollWidth <= innerWidth && sheet.scrollWidth <= sheet.clientWidth;
  }), "canvas fits phone");
  const [dbx] = await Promise.all([page.context().waitForEvent("page"), page.getByRole("link", { name: "Buka DBX" }).click()]);
  await dbx.waitForURL(/\/dbx\/[0-9a-f]{32}\/$/);
  check((await dbx.innerText("body")).includes("DBX tiruan"), "existing DBX session flow opens");
  await dbx.close();

  await page.setViewportSize({ width: 1280, height: 800 });
  const projects = page.locator('.side a[href="#/apps"]');
  const deploy = page.locator('.side a[href="#/deploy"]');
  await deploy.hover();
  const appearance = link => link.evaluate(el => {
    const style = getComputedStyle(el);
    return [style.borderRadius, style.backgroundColor];
  });
  check(JSON.stringify(await appearance(projects)) === JSON.stringify(await appearance(deploy)), "active and hover share rounded treatment");
  await page.getByRole("link", { name: "Deploy aplikasi", exact: true }).click();
  await page.setInputFiles("#upload-file", jar);
  await page.waitForSelector(".fileok");
  check(await page.locator(".deploy-steps [aria-current=step]").innerText() === "Konfigurasi", "upload advances to configuration");
  await page.fill("#nm", "billing-worker");
  await page.fill("[data-env='JWT_SECRET'] input", "test-secret");
  await page.locator(`.dbopt[data-db="${id}"]`).click();
  await page.getByRole("button", { name: "Tinjau deploy", exact: true }).click();
  await page.getByRole("heading", { name: "Tinjau deploy", exact: true }).waitFor();
  await page.getByRole("button", { name: "Mulai deploy", exact: true }).click();
  await page.waitForURL(/#\/apps\/\d+\/deployments\/\d+/);
  const apps = await (await api.get(srv.url + "/api/apps")).json();
  const worker = apps.apps.find(app => app.name === "billing-worker");
  check(worker.project_id === projectId && worker.database_id === id, "wizard persists project and database");
  await page.locator(".ph").getByRole("link", { name: "Canvas proyek", exact: true }).click();
  await page.waitForURL(url => url.hash === projectPath);
  await page.getByTitle("billing-worker", { exact: true }).waitFor();
  console.log("smoke-canvas: ok");
} finally {
  await browser.close();
  await srv.stop();
}
